// Package datax reads and writes JSON, YAML and CSV through one ordered
// value tree. Keys keep their order, and numbers keep the text they were
// written with, so a conversion never rounds a number. JSON and CSV use the
// standard library; YAML uses go.yaml.in/yaml/v3.
package datax

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// MaxDepth is the deepest nesting of lists and objects a parser accepts.
const MaxDepth = 512

var (
	// ErrTooComplex: the input nests deeper than MaxDepth, or its YAML
	// aliases would expand past the budget (a "billion laughs" input).
	ErrTooComplex = errors.New("the data is too complex")
	// ErrUnsupported: the data holds a value the target cannot hold, or
	// has a shape the target does not take.
	ErrUnsupported = errors.New("the data cannot be written in this format")
	// ErrUnreadable: the input holds a part the reader does not take, such
	// as an XML entity declaration. errors.Is takes it for ErrUnsupported
	// too, so it has the same error code; its message names the reading.
	ErrUnreadable error = unreadable{}
)

type unreadable struct{}

func (unreadable) Error() string        { return "the input cannot be read" }
func (unreadable) Is(target error) bool { return target == ErrUnsupported }

// SyntaxError is input that is not valid in its format. Line and Column
// start at 1; 0 means not known.
type SyntaxError struct {
	Line, Column int
	Msg          string
}

func (e *SyntaxError) Error() string {
	switch {
	case e.Line > 0 && e.Column > 0:
		return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Msg)
	case e.Line > 0:
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return e.Msg
}

// Kind is the kind of a Value.
type Kind int

const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Value is one node of the tree. Text holds a string, or a number as the
// JSON text that writes it.
type Value struct {
	Kind  Kind
	Text  string
	True  bool
	Items []*Value // Array
	Keys  []string // Object, in order
	Vals  []*Value // Object, Vals[i] belongs to Keys[i]
	index map[string]int
}

// set gives key the value v. A key that is there already keeps its place
// and takes the new value; the parsers refuse a repeated key before that.
func (o *Value) set(key string, v *Value) {
	if o.index == nil {
		o.index = map[string]int{}
	}
	if i, ok := o.index[key]; ok {
		o.Vals[i] = v
		return
	}
	o.index[key] = len(o.Keys)
	o.Keys = append(o.Keys, key)
	o.Vals = append(o.Vals, v)
}

func (o *Value) has(key string) bool {
	_, ok := o.index[key]
	return ok
}

// lineCol turns a byte offset of b into a line and a column in characters,
// both from 1.
func lineCol(b []byte, off int) (int, int) {
	off = min(max(off, 0), len(b))
	line := 1 + bytes.Count(b[:off], []byte{'\n'})
	start := bytes.LastIndexByte(b[:off], '\n') + 1
	return line, utf8.RuneCount(b[start:off]) + 1
}

// invalidUTF8 is the SyntaxError of the first byte of b that is not UTF-8,
// or nil.
func invalidUTF8(b []byte) error {
	if utf8.Valid(b) {
		return nil
	}
	off := 0
	for off < len(b) {
		r, size := utf8.DecodeRune(b[off:])
		if r == utf8.RuneError && size <= 1 {
			break
		}
		off += size
	}
	line, col := lineCol(b, off)
	return &SyntaxError{Line: line, Column: col, Msg: "the input is not UTF-8 text"}
}

// writeString writes s as a JSON string, without escaping <, > and &.
func writeString(buf *bytes.Buffer, s string) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	buf.Write(bytes.TrimSuffix(b.Bytes(), []byte{'\n'}))
}

// sortedKeys is the order to write the keys of o in.
func sortedKeys(o *Value, sortKeys bool) []int {
	order := make([]int, len(o.Keys))
	for i := range order {
		order[i] = i
	}
	if sortKeys {
		slices.SortStableFunc(order, func(a, b int) int {
			switch {
			case o.Keys[a] < o.Keys[b]:
				return -1
			case o.Keys[a] > o.Keys[b]:
				return 1
			}
			return 0
		})
	}
	return order
}
