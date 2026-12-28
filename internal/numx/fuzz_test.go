package numx

import (
	"errors"
	"math"
	"testing"
)

// FuzzQuantity feeds any text to the quantity reader. It answers a finite
// value and a unit, or ErrInvalid, never a panic. A value converted to the
// base unit of its kind and back is the value again, within rounding.
func FuzzQuantity(f *testing.F) {
	for _, s := range []string{"5 km", "-40°C", "1.5e3 m", "98.6 F", "1 GiB", "100 km/h", ".5 fl oz", "1e999 m", "3 parsec"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, u, err := ParseQuantity(s)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("unexpected error kind: %v", err)
			}
			return
		}
		if math.IsInf(v, 0) || math.IsNaN(v) {
			t.Fatalf("%q: value %v", s, v)
		}
		base := KindUnits(u.Kind)[0]
		b, err := Convert(v, u, base)
		if err != nil {
			return // below absolute zero, or out of range
		}
		back, err := Convert(b, base, u)
		if err != nil {
			t.Fatalf("%q: back to %s: %v", s, u.Name, err)
		}
		if d := math.Abs(back - v); d > 1e-9*math.Max(1, math.Abs(v)) {
			t.Fatalf("%q: %v %s and back is %v", s, v, u.Name, back)
		}
	})
}

// FuzzNumber feeds any text to the number reader: a number it reads, written
// in base 16 and read again, is the same number.
func FuzzNumber(f *testing.F) {
	for _, s := range []string{"2026", "0xff", "-0b101", "MCMXCIV", "1_000", "zz"} {
		f.Add(s, 0)
	}
	f.Add("zz", 36)
	f.Fuzz(func(t *testing.T, s string, base int) {
		n, err := Parse(s, base)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("unexpected error kind: %v", err)
			}
			return
		}
		again, err := Parse(Text(n.Value, 16), 0)
		if err != nil || again.Value.Cmp(n.Value) != 0 {
			t.Fatalf("%q: %v written as %s reads as %v, %v", s, n.Value, Text(n.Value, 16), again.Value, err)
		}
	})
}
