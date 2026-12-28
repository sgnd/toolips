// Package numx reads and writes whole numbers in other bases and as Roman
// numerals, and converts quantities between units. Standard library only;
// the units are a table of this package.
package numx

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// ErrInvalid is a number, unit or quantity that cannot be read. The message
// says why; it is a usage mistake.
var ErrInvalid = errors.New("invalid")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// MaxDigits is the longest number read, in characters.
const MaxDigits = 4096

// Number is a whole number read from text, and how it was written.
type Number struct {
	Value *big.Int
	// Base is the base it was read in: 2 to 36, or 0 for a Roman numeral.
	Base int
}

// Parse reads a whole number. With base 0 the base follows from the text: a
// prefix 0x, 0o or 0b names it, digits alone are decimal, and letters are
// a Roman numeral (I, V, X, L, C, D, M, in either case). With base 2 to 36
// the text is read in that base; a matching prefix may stay. A sign may
// lead, and "_" may group digits.
func Parse(s string, base int) (Number, error) {
	s = strings.TrimSpace(s)
	if len(s) > MaxDigits {
		return Number{}, invalid("the number is longer than %d characters", MaxDigits)
	}
	if base != 0 && (base < 2 || base > 36) {
		return Number{}, invalid("the base must be 2 to 36 (got %d)", base)
	}
	body, neg := s, false
	if body != "" && (body[0] == '-' || body[0] == '+') {
		neg = body[0] == '-'
		body = body[1:]
	}
	if body == "" {
		return Number{}, invalid("the number is empty")
	}
	prefixes := map[string]int{"0x": 16, "0o": 8, "0b": 2}
	if len(body) > 2 {
		if b, ok := prefixes[strings.ToLower(body[:2])]; ok && (base == 0 || base == b) {
			base, body = b, body[2:]
		}
	}
	if base == 0 {
		if strings.Trim(body, "0123456789_") == "" {
			base = 10
		} else {
			v, err := FromRoman(body)
			if err != nil {
				return Number{}, invalid("cannot read %q: digits are decimal, 0x, 0o and 0b name a base, letters are a Roman numeral; use --base for another base", s)
			}
			n := big.NewInt(int64(v))
			if neg {
				return Number{}, invalid("a Roman numeral has no sign")
			}
			return Number{Value: n, Base: 0}, nil
		}
	}
	if strings.HasPrefix(body, "_") || strings.HasSuffix(body, "_") || strings.Contains(body, "__") {
		return Number{}, invalid("\"_\" may only stand between digits in %q", s)
	}
	n, ok := new(big.Int).SetString(strings.ReplaceAll(body, "_", ""), base)
	if !ok {
		return Number{}, invalid("%q is not a number in base %d", s, base)
	}
	if neg {
		n.Neg(n)
	}
	return Number{Value: n, Base: base}, nil
}

// Text writes n in base 2 to 36, with the prefix 0x, 0o or 0b for 16, 8
// and 2, and a leading "-" when negative.
func Text(n *big.Int, base int) string {
	prefix := map[int]string{16: "0x", 8: "0o", 2: "0b"}[base]
	if n.Sign() < 0 {
		return "-" + prefix + new(big.Int).Neg(n).Text(base)
	}
	return prefix + n.Text(base)
}

var romanValues = []struct {
	v int
	s string
}{{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"}, {100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"}, {10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"}}

// MaxRoman is the largest number a Roman numeral writes (MMMCMXCIX).
const MaxRoman = 3999

// ToRoman writes 1 to 3999 as a Roman numeral.
func ToRoman(n int) (string, error) {
	if n < 1 || n > MaxRoman {
		return "", invalid("a Roman numeral holds 1 to %d (got %d)", MaxRoman, n)
	}
	var b strings.Builder
	for _, r := range romanValues {
		for n >= r.v {
			b.WriteString(r.s)
			n -= r.v
		}
	}
	return b.String(), nil
}

// FromRoman reads a Roman numeral in its standard form (MCMXCIV, not
// MDCCCCLXXXXIIII), in either case.
func FromRoman(s string) (int, error) {
	u := strings.ToUpper(s)
	if u == "" || len(u) > 15 {
		return 0, invalid("%q is not a Roman numeral", s)
	}
	n, rest := 0, u
	for _, r := range romanValues {
		for strings.HasPrefix(rest, r.s) {
			n += r.v
			rest = rest[len(r.s):]
		}
	}
	if rest != "" || n == 0 || n > MaxRoman {
		return 0, invalid("%q is not a Roman numeral", s)
	}
	if back, _ := ToRoman(n); back != u {
		return 0, invalid("%q is not a Roman numeral in its standard form (%d is %s)", s, n, back)
	}
	return n, nil
}
