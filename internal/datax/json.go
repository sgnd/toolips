package datax

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ParseJSON reads one JSON value. Numbers keep their text.
func ParseJSON(b []byte) (*Value, error) {
	if err := invalidUTF8(b); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	p := jsonParser{dec: dec, src: b}
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, p.at(int(dec.InputOffset()), "more data after the first value")
		}
		return nil, p.wrap(err)
	}
	return v, nil
}

// CheckJSON says whether b is one valid JSON value within the limits.
func CheckJSON(b []byte) error {
	_, err := ParseJSON(b)
	return err
}

type jsonParser struct {
	dec *json.Decoder
	src []byte
}

func (p jsonParser) at(off int, msg string) error {
	line, col := lineCol(p.src, off)
	return &SyntaxError{Line: line, Column: col, Msg: msg}
}

// wrap turns an error of the decoder into a SyntaxError at its place.
func (p jsonParser) wrap(err error) error {
	var se *json.SyntaxError
	switch {
	case errors.As(err, &se):
		// Offset is just past the byte that failed.
		return p.at(int(se.Offset)-1, se.Error())
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return p.at(len(p.src), "the input ends before the value is complete")
	}
	return p.at(int(p.dec.InputOffset()), err.Error())
}

func (p jsonParser) value(depth int) (*Value, error) {
	tok, err := p.dec.Token()
	if err != nil {
		return nil, p.wrap(err)
	}
	switch t := tok.(type) {
	case json.Delim:
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
		}
		if t == '[' {
			return p.array(depth + 1)
		}
		return p.object(depth + 1)
	case json.Number:
		return &Value{Kind: Number, Text: string(t)}, nil
	case string:
		return &Value{Kind: String, Text: t}, nil
	case bool:
		return &Value{Kind: Bool, True: t}, nil
	case nil:
		return &Value{Kind: Null}, nil
	}
	return nil, p.at(int(p.dec.InputOffset()), "unexpected token")
}

func (p jsonParser) array(depth int) (*Value, error) {
	v := &Value{Kind: Array, Items: []*Value{}}
	for p.dec.More() {
		item, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, item)
	}
	if _, err := p.dec.Token(); err != nil { // ]
		return nil, p.wrap(err)
	}
	return v, nil
}

func (p jsonParser) object(depth int) (*Value, error) {
	v := &Value{Kind: Object}
	for p.dec.More() {
		tok, err := p.dec.Token()
		if err != nil {
			return nil, p.wrap(err)
		}
		key, ok := tok.(string)
		if !ok {
			return nil, p.at(int(p.dec.InputOffset()), "an object key must be a string")
		}
		if v.has(key) {
			return nil, p.at(int(p.dec.InputOffset())-1, fmt.Sprintf("the key %q is written twice in one object", key))
		}
		item, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		v.set(key, item)
	}
	if _, err := p.dec.Token(); err != nil { // }
		return nil, p.wrap(err)
	}
	return v, nil
}

// Style is how FormatJSON writes: Indent spaces per level, or one line
// when Minify is set or Indent is 0; SortKeys orders keys at every level.
type Style struct {
	Indent   int
	Minify   bool
	SortKeys bool
}

// FormatJSON writes v as JSON, ending with a line break.
func FormatJSON(v *Value, s Style) []byte {
	var buf bytes.Buffer
	w := jsonWriter{buf: &buf, style: s}
	if s.Minify {
		w.style.Indent = 0
	}
	w.value(v, 0)
	buf.WriteByte('\n')
	return buf.Bytes()
}

// compactJSON is v on one line, without a line break.
func compactJSON(v *Value) string {
	return strings.TrimSuffix(string(FormatJSON(v, Style{Minify: true})), "\n")
}

type jsonWriter struct {
	buf   *bytes.Buffer
	style Style
}

func (w jsonWriter) newline(depth int) {
	if w.style.Indent <= 0 {
		return
	}
	w.buf.WriteByte('\n')
	w.buf.WriteString(strings.Repeat(" ", depth*w.style.Indent))
}

func (w jsonWriter) value(v *Value, depth int) {
	switch v.Kind {
	case Null:
		w.buf.WriteString("null")
	case Bool:
		if v.True {
			w.buf.WriteString("true")
		} else {
			w.buf.WriteString("false")
		}
	case Number:
		w.buf.WriteString(v.Text)
	case String:
		writeString(w.buf, v.Text)
	case Array:
		if len(v.Items) == 0 {
			w.buf.WriteString("[]")
			return
		}
		w.buf.WriteByte('[')
		for i, item := range v.Items {
			if i > 0 {
				w.buf.WriteByte(',')
			}
			w.newline(depth + 1)
			w.value(item, depth+1)
		}
		w.newline(depth)
		w.buf.WriteByte(']')
	case Object:
		if len(v.Keys) == 0 {
			w.buf.WriteString("{}")
			return
		}
		w.buf.WriteByte('{')
		for n, i := range sortedKeys(v, w.style.SortKeys) {
			if n > 0 {
				w.buf.WriteByte(',')
			}
			w.newline(depth + 1)
			writeString(w.buf, v.Keys[i])
			w.buf.WriteByte(':')
			if w.style.Indent > 0 {
				w.buf.WriteByte(' ')
			}
			w.value(v.Vals[i], depth+1)
		}
		w.newline(depth)
		w.buf.WriteByte('}')
	}
}
