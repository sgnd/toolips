package imgx_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/imgx"
)

// Any colour ParseColor reads is written as hex that reads back the same.
func FuzzParseColor(f *testing.F) {
	for _, s := range []string{"#ff8800", "f80", "#ff880080", "rgb(1, 2, 3)", "rgba(1 2 3 / 50%)", "hsl(32, 100%, 50%)", "hsla(-30deg 10% 90% / 0.1)", "cmyk(0%, 47%, 100%, 0%)", "rgb(", "hsl(1e400, 1%, 1%)"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := imgx.ParseColor(s)
		if err != nil {
			return
		}
		back, err := imgx.ParseColor(c.Hex())
		if err != nil || back.R != c.R || back.G != c.G || back.B != c.B {
			t.Fatalf("%q gave %s, which reads back as %+v, %v", s, c.Hex(), back, err)
		}
		h, sat, l := c.HSL()
		cy, m, y, k := c.CMYK()
		for _, v := range []int{sat, l, cy, m, y, k} {
			if v < 0 || v > 100 {
				t.Fatalf("%q: a percentage %d outside 0 to 100", s, v)
			}
		}
		if h < 0 || h >= 360 {
			t.Fatalf("%q: hue %d", s, h)
		}
	})
}

// Any data ParseChartCSV takes is drawn without a panic, as SVG and PNG.
func FuzzChart(f *testing.F) {
	f.Add("label,value\na,1\nb,2\n", "bar")
	f.Add("a,-1e15\nb,1e15\n", "line")
	f.Add("a,0\nb,5e-324\n", "pie")
	f.Add("\"x,y\",3\n", "pie")
	f.Fuzz(func(t *testing.T, data, kind string) {
		pts, err := imgx.ParseChartCSV(strings.NewReader(data))
		if err != nil {
			return
		}
		if len(pts) == 0 || len(pts) > imgx.MaxChartRows {
			t.Fatalf("%d points", len(pts))
		}
		if kind != "bar" && kind != "line" {
			kind = "pie"
		}
		s := imgx.ChartSpec{Kind: kind, Title: data, Width: 120, Height: 100, Points: pts}
		svg, err := imgx.ChartSVG(s)
		if err != nil {
			return
		}
		if !bytes.HasPrefix(svg, []byte("<svg ")) {
			t.Fatal("not SVG")
		}
		if _, err := imgx.ChartImage(s); err != nil {
			t.Fatal(err)
		}
	})
}
