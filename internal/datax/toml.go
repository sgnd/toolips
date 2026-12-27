package datax

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// readTOML decodes b into a tree of maps, after checking the nesting of
// its arrays and inline tables, which the decoder reads by recursion.
func readTOML(b []byte) (map[string]any, error) {
	if err := invalidUTF8(b); err != nil {
		return nil, err
	}
	if tomlDepth(b) > MaxDepth {
		return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
	}
	var m map[string]any
	if err := toml.Unmarshal(b, &m); err != nil {
		var de *toml.DecodeError
		if errors.As(err, &de) {
			line, col := de.Position()
			return nil, &SyntaxError{Line: line, Column: col, Msg: de.Error()}
		}
		return nil, &SyntaxError{Msg: err.Error()}
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// tomlDepth is the deepest nesting of [ and { outside strings and
// comments. A table header ([a] or [[a]]) opens no level that stays open.
func tomlDepth(b []byte) int {
	depth, deepest := 0, 0
	for i := 0; i < len(b); i++ {
		switch c := b[i]; c {
		case '#':
			for i < len(b) && b[i] != '\n' {
				i++
			}
		case '"', '\'':
			i = skipTOMLString(b, i)
		case '[', '{':
			depth++
			deepest = max(deepest, depth)
		case ']', '}':
			if depth > 0 {
				depth--
			}
		}
	}
	return deepest
}

// skipTOMLString returns the index of the last byte of the string that
// starts at b[i]: basic or literal, on one line or in three quotes.
func skipTOMLString(b []byte, i int) int {
	q := b[i]
	if bytes.HasPrefix(b[i:], []byte{q, q, q}) {
		end := bytes.Index(b[i+3:], []byte{q, q, q})
		for end >= 0 && q == '"' && escaped(b, i+3+end) {
			next := bytes.Index(b[i+3+end+1:], []byte{q, q, q})
			if next < 0 {
				end = -1
				break
			}
			end += 1 + next
		}
		if end < 0 {
			return len(b)
		}
		return i + 3 + end + 2
	}
	for j := i + 1; j < len(b); j++ {
		switch {
		case b[j] == '\n':
			return j
		case b[j] == q && (q == '\'' || !escaped(b, j)):
			return j
		}
	}
	return len(b)
}

// escaped says whether b[j] follows an odd number of backslashes.
func escaped(b []byte, j int) bool {
	n := 0
	for k := j - 1; k >= 0 && b[k] == '\\'; k-- {
		n++
	}
	return n%2 == 1
}

// CheckTOML says whether b is one valid TOML document within the limits.
func CheckTOML(b []byte) error {
	_, err := readTOML(b)
	return err
}

// FormatTOML writes the document again: keys sorted, sub-tables indented
// by indent spaces. Comments are not kept.
func FormatTOML(b []byte, indent int) ([]byte, error) {
	m, err := readTOML(b)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.SetIndentSymbol(strings.Repeat(" ", indent))
	enc.SetIndentTables(indent > 0)
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return buf.Bytes(), nil
}

// ParseTOML reads a TOML document as a value. Keys are sorted (the
// decoder keeps no order); dates and times become their TOML text.
// Infinity and NaN have no JSON form and are ErrUnsupported.
func ParseTOML(b []byte) (*Value, error) {
	m, err := readTOML(b)
	if err != nil {
		return nil, err
	}
	return tomlValue(m, 0)
}

func tomlValue(x any, depth int) (*Value, error) {
	switch t := x.(type) {
	case map[string]any:
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		v := &Value{Kind: Object}
		for _, k := range keys {
			item, err := tomlValue(t[k], depth+1)
			if err != nil {
				return nil, err
			}
			v.set(k, item)
		}
		return v, nil
	case []any:
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
		}
		v := &Value{Kind: Array, Items: make([]*Value, 0, len(t))}
		for _, e := range t {
			item, err := tomlValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			v.Items = append(v.Items, item)
		}
		return v, nil
	case string:
		return &Value{Kind: String, Text: t}, nil
	case bool:
		return &Value{Kind: Bool, True: t}, nil
	case int64:
		return &Value{Kind: Number, Text: strconv.FormatInt(t, 10)}, nil
	case float64:
		if math.IsInf(t, 0) || math.IsNaN(t) {
			return nil, fmt.Errorf("%w: %v has no JSON form", ErrUnsupported, t)
		}
		return &Value{Kind: Number, Text: strconv.FormatFloat(t, 'g', -1, 64)}, nil
	case time.Time:
		return &Value{Kind: String, Text: t.Format(time.RFC3339Nano)}, nil
	case fmt.Stringer: // LocalDate, LocalTime, LocalDateTime
		return &Value{Kind: String, Text: t.String()}, nil
	}
	return nil, fmt.Errorf("%w: a TOML value of type %T", ErrUnsupported, x)
}
