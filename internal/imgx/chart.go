package imgx

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Point is one row of a chart: a label and its value.
type Point struct {
	Label string
	Value float64
}

// Chart limits: the rows, the length of a label, and the sides in pixels.
const (
	MaxChartRows  = 1000
	MaxLabelRunes = 64
	MinChartSide  = 100
	MaxChartSide  = 4000
)

// ErrChartData is chart data that cannot be drawn.
var ErrChartData = errors.New("chart data")

// ParseChartCSV reads rows of label,value. A first row whose value is not
// a number is a header and is skipped.
func ParseChartCSV(r io.Reader) ([]Point, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	var pts []Point
	for row := 1; ; row++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrChartData, err)
		}
		if len(rec) != 2 {
			return nil, fmt.Errorf("%w: row %d has %d fields; each row is label,value", ErrChartData, row, len(rec))
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(rec[1]), 64)
		if err != nil {
			if row == 1 {
				continue // a header
			}
			return nil, fmt.Errorf("%w: row %d: %q is not a number", ErrChartData, row, rec[1])
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e15 {
			return nil, fmt.Errorf("%w: row %d: %q is not a finite number up to 1e15", ErrChartData, row, rec[1])
		}
		if utf8.RuneCountInString(rec[0]) > MaxLabelRunes {
			return nil, fmt.Errorf("%w: row %d: the label is longer than %d characters", ErrChartData, row, MaxLabelRunes)
		}
		if len(pts) == MaxChartRows {
			return nil, fmt.Errorf("%w: more than %d rows", ErrChartData, MaxChartRows)
		}
		pts = append(pts, Point{Label: rec[0], Value: v})
	}
	if len(pts) == 0 {
		return nil, fmt.Errorf("%w: no rows", ErrChartData)
	}
	return pts, nil
}

// ChartSpec is what to draw.
type ChartSpec struct {
	Kind          string // bar, line or pie
	Title         string
	Width, Height int
	Points        []Point
}

// The chart is laid out once as shapes, then written as SVG or drawn.
type shape struct {
	kind   string // poly (filled), line (stroked), text
	pts    [][2]float64
	fill   color.NRGBA
	text   string
	anchor string // start, middle or end
}

var (
	chartInk   = color.NRGBA{0x33, 0x33, 0x33, 0xff}
	chartGrid  = color.NRGBA{0xdd, 0xdd, 0xdd, 0xff}
	chartWhite = color.NRGBA{0xff, 0xff, 0xff, 0xff}
	// chartColors are eight colours that stay apart for most kinds of
	// colour blindness (Okabe and Ito).
	chartColors = []color.NRGBA{
		{0x00, 0x72, 0xb2, 0xff}, {0xe6, 0x9f, 0x00, 0xff}, {0x00, 0x9e, 0x73, 0xff}, {0xcc, 0x79, 0xa7, 0xff},
		{0x56, 0xb4, 0xe9, 0xff}, {0xd5, 0x5e, 0x00, 0xff}, {0xf0, 0xe4, 0x42, 0xff}, {0x00, 0x00, 0x00, 0xff},
	}
)

const charW = 7 // the width of a character of basicfont.Face7x13

func rect(x0, y0, x1, y1 float64, c color.NRGBA) shape {
	return shape{kind: "poly", pts: [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}, fill: c}
}

func label(x, y float64, s, anchor string, c color.NRGBA) shape {
	return shape{kind: "text", pts: [][2]float64{{x, y}}, text: s, anchor: anchor, fill: c}
}

// fit cuts s to at most n characters, ending in "…" when cut.
func fit(s string, n int) string {
	if n < 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(0, n-1)]) + "…"
}

// niceStep is a step of 1, 2 or 5 times a power of ten that cuts span in
// about five parts.
func niceStep(span float64) float64 {
	raw := span / 5
	p := math.Pow(10, math.Floor(math.Log10(raw)))
	if p == 0 || math.IsInf(p, 0) || math.IsNaN(p) {
		return span // a span too small for a power of ten: one step
	}
	for _, f := range []float64{1, 2, 5, 10} {
		if f*p >= raw {
			return f * p
		}
	}
	return 10 * p
}

func formatValue(v float64) string {
	if v == 0 {
		return "0" // also -0
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}

// layout lays the chart out as shapes. Pie values must not be negative.
func layout(s ChartSpec) ([]shape, error) {
	w, h := float64(s.Width), float64(s.Height)
	shapes := []shape{rect(0, 0, w, h, chartWhite)}
	top := 16.0
	if s.Title != "" {
		shapes = append(shapes, label(w/2, 24, fit(s.Title, int(w-16)/charW), "middle", chartInk))
		top = 40
	}
	if s.Kind == "pie" {
		return layoutPie(s, shapes, top)
	}
	left, right, bottom := 64.0, w-16, h-40
	lo, hi := 0.0, 0.0
	for _, p := range s.Points {
		lo, hi = math.Min(lo, p.Value), math.Max(hi, p.Value)
	}
	if hi == lo {
		hi = 1
	}
	step := niceStep(hi - lo)
	lo, hi = math.Floor(lo/step)*step, math.Ceil(hi/step)*step
	yOf := func(v float64) float64 { return bottom - (v-lo)/(hi-lo)*(bottom-top) }
	for i := 0; i <= 12; i++ { // about five ticks; the bound guards rounding
		t := lo + float64(i)*step
		if t > hi+step/2 {
			break
		}
		y := yOf(t)
		shapes = append(shapes, rect(left, y-0.5, right, y+0.5, chartGrid), label(left-6, y+4, formatValue(t), "end", chartInk))
	}
	n := float64(len(s.Points))
	slot := (right - left) / n
	labels := slot >= 3*charW
	for i, p := range s.Points {
		cx := left + slot*(float64(i)+0.5)
		if labels {
			shapes = append(shapes, label(cx, bottom+18, fit(p.Label, int(slot)/charW-1), "middle", chartInk))
		}
		if s.Kind == "bar" {
			bw := math.Max(1, slot*0.7)
			y0, y1 := yOf(0), yOf(p.Value)
			shapes = append(shapes, rect(cx-bw/2, math.Min(y0, y1), cx+bw/2, math.Max(y0, y1), chartColors[0]))
		}
	}
	if s.Kind == "line" {
		line := shape{kind: "line", fill: chartColors[0]}
		for i, p := range s.Points {
			line.pts = append(line.pts, [2]float64{left + slot*(float64(i)+0.5), yOf(p.Value)})
		}
		shapes = append(shapes, line)
		for _, pt := range line.pts {
			shapes = append(shapes, circle(pt[0], pt[1], 3, chartColors[0]))
		}
	}
	y0 := yOf(0)
	shapes = append(shapes, rect(left, y0-0.5, right, y0+0.5, chartInk))
	return shapes, nil
}

// circle is a polygon of 16 sides.
func circle(cx, cy, r float64, c color.NRGBA) shape {
	sh := shape{kind: "poly", fill: c}
	for i := range 16 {
		a := 2 * math.Pi * float64(i) / 16
		sh.pts = append(sh.pts, [2]float64{cx + r*math.Cos(a), cy + r*math.Sin(a)})
	}
	return sh
}

func layoutPie(s ChartSpec, shapes []shape, top float64) ([]shape, error) {
	w, h := float64(s.Width), float64(s.Height)
	total := 0.0
	for i, p := range s.Points {
		if p.Value < 0 {
			return nil, fmt.Errorf("%w: row %d: a pie cannot show the negative value %s", ErrChartData, i+1, formatValue(p.Value))
		}
		total += p.Value
	}
	if total == 0 {
		return nil, fmt.Errorf("%w: a pie needs at least one value above 0", ErrChartData)
	}
	legendW := math.Min(w/2, 220)
	r := math.Max(8, math.Min((w-legendW-32)/2, (h-top-16)/2))
	cx, cy := 16+r, top+(h-top)/2
	a := -math.Pi / 2
	lx, ly := w-legendW, top+8
	for i, p := range s.Points {
		c := chartColors[i%len(chartColors)]
		share := p.Value / total
		if share > 0 {
			wedge := shape{kind: "poly", fill: c, pts: [][2]float64{{cx, cy}}}
			steps := max(1, int(math.Ceil(share*128)))
			for j := 0; j <= steps; j++ {
				t := a + 2*math.Pi*share*float64(j)/float64(steps)
				wedge.pts = append(wedge.pts, [2]float64{cx + r*math.Cos(t), cy + r*math.Sin(t)})
			}
			shapes = append(shapes, wedge)
			a += 2 * math.Pi * share
		}
		if ly+16 <= h {
			text := fmt.Sprintf("%s (%.1f%%)", p.Label, share*100)
			shapes = append(shapes, rect(lx, ly-10, lx+10, ly, c), label(lx+16, ly, fit(text, int(legendW-20)/charW), "start", chartInk))
			ly += 18
		}
	}
	return shapes, nil
}

func hexOf(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func num(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

// ChartSVG writes the chart as SVG.
func ChartSVG(s ChartSpec) ([]byte, error) {
	shapes, err := layout(s)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="sans-serif" font-size="12">`+"\n", s.Width, s.Height, s.Width, s.Height)
	if s.Title != "" {
		b.WriteString("<title>")
		_ = xml.EscapeText(&b, []byte(s.Title)) // writing to memory cannot fail
		b.WriteString("</title>\n")
	}
	for _, sh := range shapes {
		var pts []string
		for _, p := range sh.pts {
			pts = append(pts, num(p[0])+","+num(p[1]))
		}
		switch sh.kind {
		case "poly":
			fmt.Fprintf(&b, `<polygon points="%s" fill="%s"/>`+"\n", strings.Join(pts, " "), hexOf(sh.fill))
		case "line":
			fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="2"/>`+"\n", strings.Join(pts, " "), hexOf(sh.fill))
		case "text":
			fmt.Fprintf(&b, `<text x="%s" y="%s" text-anchor="%s" fill="%s">`, num(sh.pts[0][0]), num(sh.pts[0][1]), sh.anchor, hexOf(sh.fill))
			_ = xml.EscapeText(&b, []byte(sh.text))
			b.WriteString("</text>\n")
		}
	}
	b.WriteString("</svg>\n")
	return b.Bytes(), nil
}

// ChartImage draws the chart, for PNG. Text uses a built-in 7x13 pixel
// font, which has no characters outside ASCII: those are drawn as boxes.
func ChartImage(s ChartSpec) (*image.RGBA, error) {
	shapes, err := layout(s)
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, s.Width, s.Height))
	fill := func(pts [][2]float64, c color.NRGBA) {
		z := vector.NewRasterizer(s.Width, s.Height)
		z.MoveTo(float32(pts[0][0]), float32(pts[0][1]))
		for _, p := range pts[1:] {
			z.LineTo(float32(p[0]), float32(p[1]))
		}
		z.ClosePath()
		z.Draw(dst, dst.Bounds(), image.NewUniform(c), image.Point{})
	}
	for _, sh := range shapes {
		switch sh.kind {
		case "poly":
			fill(sh.pts, sh.fill)
		case "line":
			for i := 1; i < len(sh.pts); i++ {
				fill(strokeQuad(sh.pts[i-1], sh.pts[i], 1), sh.fill)
			}
		case "text":
			d := &font.Drawer{Dst: dst, Src: image.NewUniform(sh.fill), Face: basicfont.Face7x13}
			x := sh.pts[0][0]
			adv := float64(d.MeasureString(sh.text).Ceil())
			switch sh.anchor {
			case "middle":
				x -= adv / 2
			case "end":
				x -= adv
			}
			d.Dot = fixed.P(int(math.Round(x)), int(math.Round(sh.pts[0][1])))
			d.DrawString(sh.text)
		}
	}
	return dst, nil
}

// strokeQuad is the quad of a line from a to b, half wide on each side.
func strokeQuad(a, b [2]float64, half float64) [][2]float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l := math.Hypot(dx, dy)
	if l == 0 {
		return [][2]float64{a, a, a}
	}
	nx, ny := -dy/l*half, dx/l*half
	return [][2]float64{{a[0] + nx, a[1] + ny}, {b[0] + nx, b[1] + ny}, {b[0] - nx, b[1] - ny}, {a[0] - nx, a[1] - ny}}
}
