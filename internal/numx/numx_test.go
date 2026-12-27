package numx

import (
	"errors"
	"testing"
)

func TestParseAndText(t *testing.T) {
	for _, c := range []struct {
		in       string
		base     int
		dec      string
		readBase int
	}{
		{"2026", 0, "2026", 10},
		{"0xff", 0, "255", 16},
		{"0XFF", 0, "255", 16},
		{"-0b101", 0, "-5", 2},
		{"0o17", 0, "15", 8},
		{"1_000_000", 0, "1000000", 10},
		{"MCMXCIV", 0, "1994", 0},
		{"mmxxvi", 0, "2026", 0},
		{"ff", 16, "255", 16},
		{"0xff", 16, "255", 16},
		{"zz", 36, "1295", 36},
		{"123456789012345678901234567890", 0, "123456789012345678901234567890", 10},
	} {
		n, err := Parse(c.in, c.base)
		if err != nil || n.Value.String() != c.dec || n.Base != c.readBase {
			t.Errorf("Parse(%q, %d) = %v (base %d), %v; want %s in base %d", c.in, c.base, n.Value, n.Base, err, c.dec, c.readBase)
		}
	}
	n, _ := Parse("2026", 0)
	for base, want := range map[int]string{16: "0x7ea", 8: "0o3752", 2: "0b11111101010", 10: "2026"} {
		if got := Text(n.Value, base); got != want {
			t.Errorf("2026 in base %d: %s, want %s", base, got, want)
		}
	}
	n, _ = Parse("-255", 0)
	if got := Text(n.Value, 16); got != "-0xff" {
		t.Errorf("-255 in hex: %s", got)
	}
	for _, bad := range []struct {
		in   string
		base int
	}{{"", 0}, {"-", 0}, {"IIII", 0}, {"DEAD", 0}, {"12a", 0}, {"_1", 0}, {"1__0", 0}, {"-X", 0}, {"g", 16}, {"1", 37}, {"1", 1}} {
		if _, err := Parse(bad.in, bad.base); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q, %d): %v, want ErrInvalid", bad.in, bad.base, err)
		}
	}
}

func TestRoman(t *testing.T) {
	for n, want := range map[int]string{1: "I", 4: "IV", 9: "IX", 14: "XIV", 40: "XL", 90: "XC", 400: "CD", 1994: "MCMXCIV", 2026: "MMXXVI", 3999: "MMMCMXCIX"} {
		got, err := ToRoman(n)
		if err != nil || got != want {
			t.Errorf("ToRoman(%d) = %s, %v; want %s", n, got, err, want)
		}
		back, err := FromRoman(want)
		if err != nil || back != n {
			t.Errorf("FromRoman(%s) = %d, %v; want %d", want, back, err, n)
		}
	}
	for _, n := range []int{0, -1, 4000} {
		if _, err := ToRoman(n); err == nil {
			t.Errorf("ToRoman(%d) took it", n)
		}
	}
	for _, s := range []string{"IIII", "VV", "IC", "MMMM", "XM", ""} {
		if _, err := FromRoman(s); err == nil {
			t.Errorf("FromRoman(%q) took it", s)
		}
	}
}

func TestUnitConvert(t *testing.T) {
	for _, c := range []struct{ in, to, want string }{
		{"5 km", "mi", "3.10685596119"},
		{"1 mi", "m", "1609.344"},
		{"98.6F", "C", "37"},
		{"-40 °C", "F", "-40"},
		{"0 K", "C", "-273.15"},
		{"100 km/h", "m/s", "27.7777777778"},
		{"1 GiB", "B", "1073741824"},
		{"1 GB", "MiB", "953.674316406"}, // 12 significant digits
		{"8 bit", "B", "1"},
		{"1 lb", "g", "453.59237"},
		{"1 gal", "l", "3.785411784"},
		{"1 acre", "m2", "4046.8564224"},
		{"1 kWh", "J", "3600000"},
		{"1 atm", "Pa", "101325"},
		{"1.5e3 m", "km", "1.5"},
		{"2 hours", "min", "120"},
		{"1 nm", "m", "1e-09"}, // below 1e-6: an exponent
		{"1 eV", "J", "1.602176634e-19"},
		{"1 kb", "B", "1000"}, // case folded to kB
	} {
		v, from, err := ParseQuantity(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		to, err := FindUnit(c.to)
		if err != nil {
			t.Fatalf("%s: %v", c.to, err)
		}
		r, err := Convert(v, from, to)
		if err != nil || FormatValue(r) != c.want {
			t.Errorf("%s in %s = %s, %v; want %s", c.in, c.to, FormatValue(r), err, c.want)
		}
	}
	for _, c := range []struct{ in, to string }{{"5 km", "kg"}, {"-300 C", "K"}, {"5 parsec", "m"}, {"km", "m"}, {"5", "m"}} {
		v, from, err := ParseQuantity(c.in)
		if err == nil {
			var to Unit
			if to, err = FindUnit(c.to); err == nil {
				_, err = Convert(v, from, to)
			}
		}
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s in %s: %v, want ErrInvalid", c.in, c.to, err)
		}
	}
}

// Every unit name and alias names one unit only, as written.
func TestUnitNamesAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, u := range Units {
		for _, n := range append([]string{u.Name}, u.Aliases...) {
			if prev, ok := seen[n]; ok {
				t.Errorf("%q names both %s and %s", n, prev, u.Name)
			}
			seen[n] = u.Name
		}
	}
}
