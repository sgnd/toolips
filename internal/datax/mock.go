package datax

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"time"
)

// Mock limits: no list longer, no text longer, and no more values in all
// than these. A schema that asks for more is ErrTooComplex.
const (
	mockMaxItems  = 1000
	mockMaxLength = 10000
	mockMaxValues = 1 << 20
)

// Mocker makes values that fit a JSON Schema. It reads type (one or a
// list), properties, items, enum, const, minimum, maximum, minLength,
// maxLength, minItems, maxItems, format and the first branch of anyOf or
// oneOf; other keywords are not read. $ref and allOf are ErrUnsupported.
type Mocker struct {
	rnd    *rand.Rand
	values int
}

// NewMocker makes a Mocker whose values follow from seed.
func NewMocker(seed uint64) *Mocker {
	return &Mocker{rnd: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))}
}

// Make returns one value that fits schema.
func (m *Mocker) Make(schema *Value) (*Value, error) {
	return m.make(schema, 0)
}

func field(s *Value, key string) *Value {
	if s.Kind != Object {
		return nil
	}
	if i, ok := s.index[key]; ok {
		return s.Vals[i]
	}
	return nil
}

func (s *Value) intField(key string, def int) (int, error) {
	v := field(s, key)
	if v == nil {
		return def, nil
	}
	if v.Kind != Number {
		return 0, fmt.Errorf("%w: %s must be a number", ErrUnsupported, key)
	}
	f, err := strconv.ParseFloat(v.Text, 64)
	if err != nil || f != math.Trunc(f) || f < -1e15 || f > 1e15 {
		return 0, fmt.Errorf("%w: %s must be a whole number (got %s)", ErrUnsupported, key, v.Text)
	}
	return int(f), nil
}

func (m *Mocker) make(s *Value, depth int) (*Value, error) {
	m.values++
	if m.values > mockMaxValues {
		return nil, fmt.Errorf("%w: the schema makes more than %d values", ErrTooComplex, mockMaxValues)
	}
	if depth > MaxDepth {
		return nil, fmt.Errorf("%w: the schema nests deeper than %d levels", ErrTooComplex, MaxDepth)
	}
	switch s.Kind {
	case Bool:
		if !s.True {
			return nil, fmt.Errorf("%w: the schema false takes no value", ErrUnsupported)
		}
		return &Value{Kind: Null}, nil
	case Object:
	default:
		return nil, fmt.Errorf("%w: a schema must be an object or true", ErrUnsupported)
	}
	for _, k := range []string{"$ref", "allOf"} {
		if field(s, k) != nil {
			return nil, fmt.Errorf("%w: %s is not read; write the schema out in full", ErrUnsupported, k)
		}
	}
	if c := field(s, "const"); c != nil {
		return c, nil
	}
	if e := field(s, "enum"); e != nil {
		if e.Kind != Array || len(e.Items) == 0 {
			return nil, fmt.Errorf("%w: enum must be a list with at least one value", ErrUnsupported)
		}
		return e.Items[m.rnd.IntN(len(e.Items))], nil
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if b := field(s, k); b != nil {
			if b.Kind != Array || len(b.Items) == 0 {
				return nil, fmt.Errorf("%w: %s must be a list with at least one schema", ErrUnsupported, k)
			}
			return m.make(b.Items[0], depth+1)
		}
	}
	typ, err := schemaType(s)
	if err != nil {
		return nil, err
	}
	switch typ {
	case "object":
		return m.object(s, depth)
	case "array":
		return m.array(s, depth)
	case "string":
		return m.str(s)
	case "integer", "number":
		return m.number(s, typ == "integer")
	case "boolean":
		return &Value{Kind: Bool, True: m.rnd.IntN(2) == 1}, nil
	}
	return &Value{Kind: Null}, nil
}

// schemaType is the type to make: the one named, the first that is not
// null in a list, or what the keywords suggest.
func schemaType(s *Value) (string, error) {
	t := field(s, "type")
	switch {
	case t == nil:
		switch {
		case field(s, "properties") != nil:
			return "object", nil
		case field(s, "items") != nil:
			return "array", nil
		}
		return "string", nil
	case t.Kind == String:
		return checkType(t.Text)
	case t.Kind == Array && len(t.Items) > 0:
		for _, item := range t.Items {
			if item.Kind == String && item.Text != "null" {
				return checkType(item.Text)
			}
		}
		return "null", nil
	}
	return "", fmt.Errorf("%w: type must be a name or a list of names", ErrUnsupported)
}

func checkType(t string) (string, error) {
	switch t {
	case "object", "array", "string", "integer", "number", "boolean", "null":
		return t, nil
	}
	return "", fmt.Errorf("%w: the type %q is not a JSON Schema type", ErrUnsupported, t)
}

func (m *Mocker) object(s *Value, depth int) (*Value, error) {
	v := &Value{Kind: Object}
	props := field(s, "properties")
	if props == nil {
		return v, nil
	}
	if props.Kind != Object {
		return nil, fmt.Errorf("%w: properties must be an object", ErrUnsupported)
	}
	for i, k := range props.Keys {
		item, err := m.make(props.Vals[i], depth+1)
		if err != nil {
			return nil, err
		}
		v.set(k, item)
	}
	return v, nil
}

// span picks a count from lo to hi, at most a few above lo when hi is not
// given, and refuses one over limit.
func (m *Mocker) span(s *Value, minKey, maxKey string, defLo, defSpread, limit int) (int, error) {
	lo, err := s.intField(minKey, defLo)
	if err != nil {
		return 0, err
	}
	hi, err := s.intField(maxKey, max(lo, defLo)+defSpread)
	if err != nil {
		return 0, err
	}
	switch {
	case lo < 0 || hi < lo:
		return 0, fmt.Errorf("%w: %s and %s give no length (%d to %d)", ErrUnsupported, minKey, maxKey, lo, hi)
	case lo > limit:
		return 0, fmt.Errorf("%w: %s is over %d", ErrTooComplex, minKey, limit)
	}
	hi = min(hi, limit)
	return lo + m.rnd.IntN(hi-lo+1), nil
}

func (m *Mocker) array(s *Value, depth int) (*Value, error) {
	n, err := m.span(s, "minItems", "maxItems", 1, 2, mockMaxItems)
	if err != nil {
		return nil, err
	}
	items := field(s, "items")
	if items == nil {
		items = &Value{Kind: Bool, True: true}
	}
	v := &Value{Kind: Array, Items: make([]*Value, 0, n)}
	for range n {
		item, err := m.make(items, depth+1)
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, item)
	}
	return v, nil
}

const mockLetters = "abcdefghijklmnopqrstuvwxyz"

func (m *Mocker) word(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = mockLetters[m.rnd.IntN(len(mockLetters))]
	}
	return string(b)
}

func (m *Mocker) str(s *Value) (*Value, error) {
	if f := field(s, "format"); f != nil && f.Kind == String {
		if t, ok := m.formatted(f.Text); ok {
			return &Value{Kind: String, Text: t}, nil
		}
	}
	n, err := m.span(s, "minLength", "maxLength", 5, 7, mockMaxLength)
	if err != nil {
		return nil, err
	}
	return &Value{Kind: String, Text: m.word(n)}, nil
}

// mockEpoch is the earliest moment a made date takes: 2020-01-01 UTC.
var mockEpoch = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// formatted is a value for a known format; ok is false for any other.
func (m *Mocker) formatted(f string) (string, bool) {
	t := mockEpoch.Add(time.Duration(m.rnd.Int64N(int64(6 * 365 * 24 * time.Hour))))
	switch f {
	case "email":
		return m.word(6) + "@example.com", true
	case "uri", "url":
		return "https://example.com/" + m.word(6), true
	case "hostname":
		return m.word(6) + ".example.com", true
	case "ipv4":
		return fmt.Sprintf("192.0.2.%d", 1+m.rnd.IntN(254)), true // TEST-NET-1
	case "ipv6":
		return fmt.Sprintf("2001:db8::%x", 1+m.rnd.IntN(0xfffe)), true // documentation range
	case "uuid":
		var b [16]byte
		for i := range b {
			b[i] = byte(m.rnd.IntN(256))
		}
		b[6] = b[6]&0x0f | 0x40
		b[8] = b[8]&0x3f | 0x80
		h := fmt.Sprintf("%x", b)
		return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
	case "date-time":
		return t.Format(time.RFC3339), true
	case "date":
		return t.Format(time.DateOnly), true
	case "time":
		return t.Format("15:04:05Z"), true
	}
	return "", false
}

func (m *Mocker) number(s *Value, integer bool) (*Value, error) {
	bound := func(key string, def float64) (float64, error) {
		v := field(s, key)
		if v == nil {
			return def, nil
		}
		f, err := strconv.ParseFloat(v.Text, 64)
		if v.Kind != Number || err != nil || math.Abs(f) > 1e15 {
			return 0, fmt.Errorf("%w: %s must be a number from -1e15 to 1e15", ErrUnsupported, key)
		}
		return f, nil
	}
	lo, err := bound("minimum", 0)
	if err != nil {
		return nil, err
	}
	hi, err := bound("maximum", max(lo, 0)+1000)
	if err != nil {
		return nil, err
	}
	if integer {
		lo, hi = math.Ceil(lo), math.Floor(hi)
	}
	if hi < lo {
		return nil, fmt.Errorf("%w: minimum and maximum hold no number", ErrUnsupported)
	}
	if integer {
		n := int64(lo) + m.rnd.Int64N(int64(hi-lo)+1)
		return &Value{Kind: Number, Text: strconv.FormatInt(n, 10)}, nil
	}
	f := lo + m.rnd.Float64()*(hi-lo)
	f = math.Max(lo, math.Min(hi, math.Round(f*100)/100))
	return &Value{Kind: Number, Text: strconv.FormatFloat(f, 'f', -1, 64)}, nil
}
