package datax

import (
	"strconv"
	"strings"
)

// Change is one difference between two values. Path is a normalized
// JSONPath (RFC 9535, section 2.7) such as $['a'][0]. Old is nil for an
// added value, New for a removed one.
type Change struct {
	Path string
	Kind string // added, removed or changed
	Old  *Value
	New  *Value
}

// Compare lists the differences from a to b. The order of keys in an
// object does not count; the order of items in a list does. Numbers are
// equal when their values are (1.0 and 1), at any size.
func Compare(a, b *Value) []Change {
	var out []Change
	compareAt(a, b, "$", &out)
	return out
}

func compareAt(a, b *Value, path string, out *[]Change) {
	switch {
	case a.Kind == Object && b.Kind == Object:
		for i, k := range a.Keys {
			p := path + pathName(k)
			if j, ok := b.index[k]; ok {
				compareAt(a.Vals[i], b.Vals[j], p, out)
			} else {
				*out = append(*out, Change{Path: p, Kind: "removed", Old: a.Vals[i]})
			}
		}
		for j, k := range b.Keys {
			if !a.has(k) {
				*out = append(*out, Change{Path: path + pathName(k), Kind: "added", New: b.Vals[j]})
			}
		}
	case a.Kind == Array && b.Kind == Array:
		for i := 0; i < max(len(a.Items), len(b.Items)); i++ {
			p := path + "[" + strconv.Itoa(i) + "]"
			switch {
			case i >= len(b.Items):
				*out = append(*out, Change{Path: p, Kind: "removed", Old: a.Items[i]})
			case i >= len(a.Items):
				*out = append(*out, Change{Path: p, Kind: "added", New: b.Items[i]})
			default:
				compareAt(a.Items[i], b.Items[i], p, out)
			}
		}
	case !sameScalar(a, b):
		*out = append(*out, Change{Path: path, Kind: "changed", Old: a, New: b})
	}
}

func sameScalar(a, b *Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case Null:
		return true
	case Bool:
		return a.True == b.True
	case String:
		return a.Text == b.Text
	case Number:
		if a.Text == b.Text {
			return true
		}
		x, okA := numberKey(a.Text)
		y, okB := numberKey(b.Text)
		return okA && okB && x == y
	}
	return false // two lists or objects are compared by compareAt
}

// pathName is the normalized JSONPath selector of an object key.
func pathName(k string) string {
	var b strings.Builder
	b.WriteString("['")
	for _, r := range k {
		switch {
		case r == '\'':
			b.WriteString(`\'`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteString(strconv.FormatInt(int64(r)>>4, 16))
			b.WriteString(strconv.FormatInt(int64(r)&0xf, 16))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("']")
	return b.String()
}

// numberKey is one text for every way of writing the same JSON number:
// the sign, the digits without leading or trailing zeros, and the exponent
// of the first digit. It does no arithmetic, so 1e999999999 costs nothing.
// ok is false for text that is not a JSON number or an exponent too large
// for int64; such numbers are equal only when written the same.
func numberKey(s string) (key string, ok bool) {
	if !jsonNumber.MatchString(s) {
		return "", false
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	exp := int64(0)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.ParseInt(strings.TrimPrefix(s[i+1:], "+"), 10, 64)
		if err != nil || e > 1<<60 || e < -(1<<60) {
			return "", false
		}
		exp, s = e, s[:i]
	}
	intPart, frac, _ := strings.Cut(s, ".")
	digits := intPart + frac
	exp += int64(len(intPart))
	trimmed := strings.TrimLeft(digits, "0")
	exp -= int64(len(digits) - len(trimmed))
	trimmed = strings.TrimRight(trimmed, "0")
	if trimmed == "" {
		return "0", true // -0 and 0.000 are 0
	}
	sign := ""
	if neg {
		sign = "-"
	}
	return sign + trimmed + "e" + strconv.FormatInt(exp, 10), true
}
