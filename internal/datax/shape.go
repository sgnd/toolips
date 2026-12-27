package datax

// Shape is the outline of a value: what the top is, how deep it nests,
// and how many values of each kind it holds, the top included.
type Shape struct {
	Top     string   // object, array, string, number, bool or null
	Depth   int      // 0 for a single value, 1 for a flat list or object
	Keys    []string // the keys of a top object, in order
	Length  int      // the keys of a top object, or the items of a top list
	Objects int
	Arrays  int
	Strings int
	Numbers int
	Bools   int
	Nulls   int
}

// KindName is the JSON name of a kind.
func KindName(k Kind) string {
	return [...]string{"null", "bool", "number", "string", "array", "object"}[k]
}

// ShapeOf measures v.
func ShapeOf(v *Value) Shape {
	s := Shape{Top: KindName(v.Kind)}
	switch v.Kind {
	case Object:
		s.Keys = append([]string{}, v.Keys...)
		s.Length = len(v.Keys)
	case Array:
		s.Length = len(v.Items)
	}
	s.Depth = s.walk(v)
	return s
}

// walk counts v and its children, and returns the depth below v.
func (s *Shape) walk(v *Value) int {
	var kids []*Value
	switch v.Kind {
	case Null:
		s.Nulls++
	case Bool:
		s.Bools++
	case Number:
		s.Numbers++
	case String:
		s.Strings++
	case Array:
		s.Arrays++
		kids = v.Items
	case Object:
		s.Objects++
		kids = v.Vals
	}
	if v.Kind != Array && v.Kind != Object {
		return 0
	}
	deepest := 0
	for _, k := range kids {
		deepest = max(deepest, s.walk(k))
	}
	return deepest + 1
}
