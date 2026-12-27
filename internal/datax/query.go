package datax

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/theory/jsonpath"
	"github.com/theory/jsonpath/spec"
)

// ErrQuery is a query that cannot be read.
var ErrQuery = errors.New("the query is not valid")

// Match is one value a query selected, with its normalized path.
type Match struct {
	Path  string
	Value *Value
}

// QueryJSON selects from v with a JSONPath query (RFC 9535). The matches
// are the values of v itself, so keys keep their order and numbers their
// digits.
func QueryJSON(v *Value, query string) ([]Match, error) {
	p, err := jsonpath.Parse(query)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrQuery, err)
	}
	found := p.SelectLocated(plain(v))
	matches := make([]Match, 0, len(found))
	for _, n := range found {
		m, ok := at(v, n.Path)
		if !ok {
			return nil, fmt.Errorf("the match %s is not in the input", n.Path)
		}
		matches = append(matches, Match{Path: n.Path.String(), Value: m})
	}
	return matches, nil
}

// plain is v as the types the jsonpath package reads.
func plain(v *Value) any {
	switch v.Kind {
	case Bool:
		return v.True
	case Number:
		return json.Number(v.Text)
	case String:
		return v.Text
	case Array:
		a := make([]any, len(v.Items))
		for i, item := range v.Items {
			a[i] = plain(item)
		}
		return a
	case Object:
		m := make(map[string]any, len(v.Keys))
		for i, k := range v.Keys {
			m[k] = plain(v.Vals[i])
		}
		return m
	}
	return nil
}

// at follows a normalized path down v.
func at(v *Value, path spec.NormalizedPath) (*Value, bool) {
	for _, sel := range path {
		switch s := sel.(type) {
		case spec.Name:
			i, ok := v.index[string(s)]
			if v.Kind != Object || !ok {
				return nil, false
			}
			v = v.Vals[i]
		case spec.Index:
			if v.Kind != Array || int(s) < 0 || int(s) >= len(v.Items) {
				return nil, false
			}
			v = v.Items[s]
		default:
			return nil, false
		}
	}
	return v, true
}
