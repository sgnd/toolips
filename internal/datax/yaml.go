package datax

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// aliasExtra is how many values, and aliasBytes how many bytes of text,
// aliases may add beyond the document itself. An input that would expand
// further is ErrTooComplex.
const (
	aliasExtra = 1 << 20
	aliasBytes = 64 << 20
)

var (
	yamlLine   = regexp.MustCompile(`^yaml: line (\d+): (.*)$`)
	jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)
	jsonInt    = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
)

// ParseYAML reads one YAML document. Aliases and merge keys (<<) are
// expanded within a budget; a stream of several documents is
// ErrUnsupported.
func ParseYAML(b []byte) (*Value, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return &Value{Kind: Null}, nil
		}
		return nil, yamlError(err)
	}
	var next yaml.Node
	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, yamlError(err)
		}
		return nil, fmt.Errorf("%w: the input holds more than one YAML document; split it at the --- lines", ErrUnsupported)
	}
	c := yamlConv{nodes: countNodes(&doc) + aliasExtra, bytes: len(b) + aliasBytes}
	return c.node(&doc, 0)
}

func yamlError(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "exceeded max depth") {
		return fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
	}
	if m := yamlLine.FindStringSubmatch(msg); m != nil {
		line, _ := strconv.Atoi(m[1])
		return &SyntaxError{Line: line, Msg: m[2]}
	}
	return &SyntaxError{Msg: strings.TrimPrefix(msg, "yaml: ")}
}

// countNodes counts the nodes of the document as written, without
// following aliases.
func countNodes(n *yaml.Node) int {
	c := 1
	for _, ch := range n.Content {
		c += countNodes(ch)
	}
	return c
}

type yamlConv struct {
	nodes, bytes int // what is left of the budget
}

func (c *yamlConv) spend(text string) error {
	c.nodes--
	c.bytes -= len(text)
	if c.nodes < 0 || c.bytes < 0 {
		return fmt.Errorf("%w: its aliases expand to too much data", ErrTooComplex)
	}
	return nil
}

func (c *yamlConv) node(n *yaml.Node, depth int) (*Value, error) {
	if err := c.spend(n.Value); err != nil {
		return nil, err
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return &Value{Kind: Null}, nil
		}
		return c.node(n.Content[0], depth)
	case yaml.AliasNode:
		return c.node(n.Alias, depth)
	case yaml.ScalarNode:
		return scalar(n)
	case yaml.SequenceNode:
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
		}
		v := &Value{Kind: Array, Items: make([]*Value, 0, len(n.Content))}
		for _, ch := range n.Content {
			item, err := c.node(ch, depth+1)
			if err != nil {
				return nil, err
			}
			v.Items = append(v.Items, item)
		}
		return v, nil
	case yaml.MappingNode:
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
		}
		return c.mapping(n, depth+1)
	}
	return nil, fmt.Errorf("%w: a YAML node of kind %d", ErrUnsupported, n.Kind)
}

// mapping reads the keys written in n first, then the keys of its merge
// keys (<<) that n does not have: a written key wins over a merged one.
func (c *yamlConv) mapping(n *yaml.Node, depth int) (*Value, error) {
	v := &Value{Kind: Object}
	var merges []*yaml.Node
	written := map[string]*yaml.Node{} // the key node each key text came from
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, val := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			merges = append(merges, val)
			continue
		}
		key, err := keyText(k)
		if err != nil {
			return nil, err
		}
		if err := keyClash(written, key, k); err != nil {
			return nil, err
		}
		item, err := c.node(val, depth)
		if err != nil {
			return nil, err
		}
		v.set(key, item)
	}
	for _, m := range merges {
		for m.Kind == yaml.AliasNode {
			m = m.Alias
		}
		srcs := []*yaml.Node{m}
		if m.Kind == yaml.SequenceNode {
			srcs = m.Content
		}
		for _, src := range srcs {
			sv, err := c.node(src, depth-1)
			if err != nil {
				return nil, err
			}
			if sv.Kind != Object {
				return nil, fmt.Errorf("%w: a merge key (<<) must name a mapping", ErrUnsupported)
			}
			for i, k := range sv.Keys {
				if !v.has(k) {
					v.set(k, sv.Vals[i])
				}
			}
		}
	}
	return v, nil
}

// keyClash refuses a key that the mapping has already: written twice is
// not valid YAML; two keys that differ in YAML (1 and "1") but are the same
// JSON string cannot both be kept.
func keyClash(written map[string]*yaml.Node, key string, k *yaml.Node) error {
	first, ok := written[key]
	if !ok {
		written[key] = k
		return nil
	}
	if first.ShortTag() == k.ShortTag() && first.Value == k.Value {
		return &SyntaxError{Line: k.Line, Column: k.Column, Msg: fmt.Sprintf("the key %q is written twice in one mapping (first on line %d)", key, first.Line)}
	}
	return fmt.Errorf("%w: the keys on lines %d and %d are both %q as a JSON string", ErrUnsupported, first.Line, k.Line, key)
}

func keyText(k *yaml.Node) (string, error) {
	for k.Kind == yaml.AliasNode {
		k = k.Alias
	}
	if k.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("%w: a YAML key that is a list or a mapping (line %d)", ErrUnsupported, k.Line)
	}
	return k.Value, nil
}

func scalar(n *yaml.Node) (*Value, error) {
	s := n.Value
	switch n.ShortTag() {
	case "!!null":
		return &Value{Kind: Null}, nil
	case "!!bool":
		return &Value{Kind: Bool, True: strings.EqualFold(s, "true")}, nil
	case "!!int":
		if t, ok := yamlInt(s); ok {
			return &Value{Kind: Number, Text: t}, nil
		}
		return nil, fmt.Errorf("%w: %q on line %d is not a number JSON can hold", ErrUnsupported, s, n.Line)
	case "!!float":
		if t, ok := yamlFloat(s); ok {
			return &Value{Kind: Number, Text: t}, nil
		}
		return nil, fmt.Errorf("%w: %q on line %d is not a number JSON can hold", ErrUnsupported, s, n.Line)
	}
	return &Value{Kind: String, Text: s}, nil
}

// yamlInt writes a YAML integer (1_000, +5, 0x1F, 0o17, 0b101, 017) as a
// JSON integer, exactly.
func yamlInt(s string) (string, bool) {
	s = strings.TrimPrefix(strings.ReplaceAll(s, "_", ""), "+")
	if jsonInt.MatchString(s) {
		return s, true
	}
	neg := strings.HasPrefix(s, "-")
	digits := strings.TrimPrefix(s, "-")
	if strings.HasPrefix(digits, "0o") {
		digits = "0" + digits[2:] // big.Int reads 0 as the octal prefix
	}
	var n big.Int
	if _, ok := n.SetString(digits, 0); !ok {
		return "", false
	}
	if neg {
		n.Neg(&n)
	}
	return n.String(), true
}

// yamlFloat writes a YAML float (.5, 1., +1.5e3, 1_000.5) as a JSON number
// with the same digits. Infinity and NaN have no JSON form.
func yamlFloat(s string) (string, bool) {
	s = strings.TrimPrefix(strings.ReplaceAll(s, "_", ""), "+")
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	if strings.HasPrefix(s, ".") {
		s = "0" + s
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mant, exp := s[:i], s[i:]
		if strings.HasSuffix(mant, ".") {
			mant += "0"
		}
		s = mant + exp
	} else if strings.HasSuffix(s, ".") {
		s += "0"
	}
	if neg {
		s = "-" + s
	}
	if jsonInt.MatchString(s) || jsonNumber.MatchString(s) {
		return s, true
	}
	return "", false
}

// FormatYAML writes v as a YAML document with an indent of 2.
func FormatYAML(v *Value) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(yamlNode(v)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return buf.Bytes(), nil
}

func yamlNode(v *Value) *yaml.Node {
	switch v.Kind {
	case Null:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case Bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v.True)}
	case Number:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: numberTag(v.Text), Value: v.Text}
	case String:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v.Text}
	case Array:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range v.Items {
			n.Content = append(n.Content, yamlNode(item))
		}
		return n
	}
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i, k := range v.Keys {
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, yamlNode(v.Vals[i]))
	}
	return n
}

// numberTag is the tag YAML gives the plain text of a JSON number, so the
// encoder writes no tag where it can: an integer that fits 64 bits is an
// int; a longer one and any fraction or exponent read as a float. Where
// the reader would see a string (1e400), the encoder keeps the tag.
func numberTag(text string) string {
	if strings.ContainsAny(text, ".eE") {
		return "!!float"
	}
	if _, err := strconv.ParseInt(text, 10, 64); err == nil {
		return "!!int"
	}
	if _, err := strconv.ParseUint(text, 10, 64); err == nil {
		return "!!int"
	}
	return "!!float"
}

// CheckYAML says whether b is one valid YAML document within the limits
// of ParseYAML.
func CheckYAML(b []byte) error {
	_, err := ParseYAML(b)
	return err
}

// FormatYAMLText writes one YAML document again with indent spaces per
// level. Comments, anchors, aliases, tags and the order of keys are kept;
// the document must first pass ParseYAML's checks.
func FormatYAMLText(b []byte, indent int) ([]byte, error) {
	if _, err := ParseYAML(b); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(b)).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return []byte{}, nil
		}
		return nil, yamlError(err)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(indent)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return buf.Bytes(), nil
}
