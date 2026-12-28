package imgx

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Color is a colour in 8-bit sRGB with an alpha from 0 to 1.
type Color struct {
	R, G, B uint8
	A       float64
}

// MaxColorText is the longest colour text ParseColor reads.
const MaxColorText = 128

// ErrColor is a colour text ParseColor cannot read.
var ErrColor = errors.New("not a colour")

// ParseColor reads a colour written as hex (#rgb, #rgba, #rrggbb,
// #rrggbbaa, the # may be left out), rgb() or rgba(), hsl() or hsla(), or
// cmyk(). Commas or spaces separate the values; a percent sign is allowed
// where CSS allows it.
func ParseColor(s string) (Color, error) {
	if len(s) > MaxColorText {
		return Color{}, fmt.Errorf("%w: longer than %d bytes", ErrColor, MaxColorText)
	}
	s = strings.ToLower(strings.TrimSpace(s))
	name, args, isFunc := strings.Cut(s, "(")
	if !isFunc {
		return parseHex(s)
	}
	if !strings.HasSuffix(args, ")") {
		return Color{}, fmt.Errorf("%w: %q has no closing )", ErrColor, s)
	}
	parts := strings.FieldsFunc(strings.TrimSuffix(args, ")"), func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	name = strings.TrimSpace(name)
	switch name {
	case "rgb", "rgba":
		return parseRGB(parts)
	case "hsl", "hsla":
		return parseHSL(parts)
	case "cmyk":
		return parseCMYK(parts)
	}
	return Color{}, fmt.Errorf("%w: %q is not rgb, rgba, hsl, hsla or cmyk", ErrColor, name)
}

func parseHex(s string) (Color, error) {
	h := strings.TrimPrefix(s, "#")
	for _, r := range h {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return Color{}, fmt.Errorf("%w: %q is not hex, rgb(), hsl() or cmyk()", ErrColor, s)
		}
	}
	if len(h) == 3 || len(h) == 4 {
		var b strings.Builder
		for _, r := range h {
			b.WriteRune(r)
			b.WriteRune(r)
		}
		h = b.String()
	}
	if len(h) != 6 && len(h) != 8 {
		return Color{}, fmt.Errorf("%w: hex needs 3, 4, 6 or 8 digits, %q has %d", ErrColor, s, len(strings.TrimPrefix(s, "#")))
	}
	v, _ := strconv.ParseUint(h, 16, 32) // only hex digits, at most 8
	c := Color{A: 1}
	if len(h) == 8 {
		c.A = float64(v&0xff) / 255
		v >>= 8
	}
	c.R, c.G, c.B = uint8(v>>16), uint8(v>>8), uint8(v)
	return c, nil
}

// number reads one value. With a percent sign it is scaled to max; without
// one it is taken as it is. It must lie in [0, max].
func number(s string, max float64, what string) (float64, error) {
	pct := strings.HasSuffix(s, "%")
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%w: %s %q is not a number", ErrColor, what, s)
	}
	if pct {
		v = v / 100 * max
	}
	if v < 0 || v > max {
		return 0, fmt.Errorf("%w: %s %q is outside 0 to %g", ErrColor, what, s, max)
	}
	return v, nil
}

func alpha(parts []string, n int) (float64, error) {
	switch len(parts) {
	case n:
		return 1, nil
	case n + 1:
		return number(parts[n], 1, "alpha")
	}
	return 0, fmt.Errorf("%w: %d values, want %d or %d", ErrColor, len(parts), n, n+1)
}

func parseRGB(parts []string) (Color, error) {
	a, err := alpha(parts, 3)
	if err != nil {
		return Color{}, err
	}
	var v [3]float64
	for i, what := range []string{"red", "green", "blue"} {
		if v[i], err = number(parts[i], 255, what); err != nil {
			return Color{}, err
		}
	}
	return Color{to8(v[0] / 255), to8(v[1] / 255), to8(v[2] / 255), a}, nil
}

func parseHSL(parts []string) (Color, error) {
	a, err := alpha(parts, 3)
	if err != nil {
		return Color{}, err
	}
	hs := strings.TrimSuffix(parts[0], "deg")
	h, err := strconv.ParseFloat(hs, 64)
	if err != nil || math.IsNaN(h) || math.IsInf(h, 0) {
		return Color{}, fmt.Errorf("%w: hue %q is not a number", ErrColor, parts[0])
	}
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	if !strings.HasSuffix(parts[1], "%") || !strings.HasSuffix(parts[2], "%") {
		return Color{}, fmt.Errorf("%w: saturation and lightness are percentages, such as hsl(32, 100%%, 50%%)", ErrColor)
	}
	s, err := number(parts[1], 1, "saturation")
	if err != nil {
		return Color{}, err
	}
	l, err := number(parts[2], 1, "lightness")
	if err != nil {
		return Color{}, err
	}
	r, g, b := hslToRGB(h, s, l)
	return Color{to8(r), to8(g), to8(b), a}, nil
}

func parseCMYK(parts []string) (Color, error) {
	if len(parts) != 4 {
		return Color{}, fmt.Errorf("%w: cmyk takes 4 values, got %d", ErrColor, len(parts))
	}
	var v [4]float64
	for i, what := range []string{"cyan", "magenta", "yellow", "black"} {
		p := parts[i]
		if !strings.HasSuffix(p, "%") {
			p += "%" // cmyk values are percentages, with or without the sign
		}
		var err error
		if v[i], err = number(p, 1, what); err != nil {
			return Color{}, err
		}
	}
	k := 1 - v[3]
	return Color{to8((1 - v[0]) * k), to8((1 - v[1]) * k), to8((1 - v[2]) * k), 1}, nil
}

func to8(v float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255)) }

func hslToRGB(h, s, l float64) (r, g, b float64) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return r + m, g + m, b + m
}

// Hex is the colour as #rrggbb, or #rrggbbaa when it is not opaque.
func (c Color) Hex() string {
	if c.A < 1 {
		return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, uint8(math.Round(c.A*255)))
	}
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// HSL is the hue in degrees and the saturation and lightness in percent,
// each rounded to a whole number.
func (c Color) HSL() (h, s, l int) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	d := mx - mn
	lf := (mx + mn) / 2
	var hf, sf float64
	if d > 0 {
		sf = d / (1 - math.Abs(2*lf-1))
		switch mx {
		case r:
			hf = 60 * math.Mod((g-b)/d, 6)
		case g:
			hf = 60 * ((b-r)/d + 2)
		default:
			hf = 60 * ((r-g)/d + 4)
		}
		if hf < 0 {
			hf += 360
		}
	}
	h = int(math.Round(hf)) % 360
	return h, int(math.Round(sf * 100)), int(math.Round(lf * 100))
}

// CMYK is the colour as cyan, magenta, yellow and black in percent, each
// rounded to a whole number. It is the plain formula, with no printer
// profile: a print shop's numbers for the same colour differ.
func (c Color) CMYK() (cy, m, y, k int) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	kf := 1 - math.Max(r, math.Max(g, b))
	if kf >= 1 {
		return 0, 0, 0, 100
	}
	p := func(v float64) int { return int(math.Round((1 - v - kf) / (1 - kf) * 100)) }
	return p(r), p(g), p(b), int(math.Round(kf * 100))
}
