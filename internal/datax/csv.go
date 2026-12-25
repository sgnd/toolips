package datax

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
)

// CSVOptions: Comma separates the fields; NoHeader says the first row is
// data, not the names of the columns.
type CSVOptions struct {
	Comma    rune
	NoHeader bool
}

// ParseCSV reads CSV as a list of objects keyed by the header row, or a
// list of lists with NoHeader. Every cell is a string: no type is
// guessed. Every row must have as many fields as the first.
func ParseCSV(b []byte, o CSVOptions) (*Value, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")) // the byte order mark spreadsheets write
	if err := invalidUTF8(b); err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma = o.Comma
	var header []string
	out := &Value{Kind: Array, Items: []*Value{}}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, &SyntaxError{Line: pe.Line, Column: pe.Column, Msg: pe.Err.Error()}
			}
			return nil, &SyntaxError{Msg: err.Error()}
		}
		if o.NoHeader {
			row := &Value{Kind: Array, Items: make([]*Value, len(rec))}
			for i, f := range rec {
				row.Items[i] = &Value{Kind: String, Text: f}
			}
			out.Items = append(out.Items, row)
			continue
		}
		if header == nil {
			seen := map[string]bool{}
			for _, h := range rec {
				if seen[h] {
					return nil, &SyntaxError{Line: 1, Msg: fmt.Sprintf("the column name %q appears twice; rename it, or read the file with --no-header", h)}
				}
				seen[h] = true
			}
			header = rec
			continue
		}
		row := &Value{Kind: Object}
		for i, f := range rec {
			row.set(header[i], &Value{Kind: String, Text: f})
		}
		out.Items = append(out.Items, row)
	}
}

// FormatCSV writes a list of objects (a header of every key, in the order
// first seen, then one row each; a missing key is an empty cell) or a list
// of lists (one row each). A cell that holds a list or an object is
// written as JSON; null is an empty cell.
func FormatCSV(v *Value, o CSVOptions) ([]byte, error) {
	if v.Kind != Array {
		return nil, fmt.Errorf("%w: CSV needs a list of objects or a list of lists", ErrUnsupported)
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = o.Comma
	switch {
	case len(v.Items) == 0:
	case allKind(v.Items, Object):
		cols := &Value{Kind: Object}
		for _, row := range v.Items {
			for _, k := range row.Keys {
				cols.set(k, nil)
			}
		}
		if !o.NoHeader {
			if err := w.Write(cols.Keys); err != nil {
				return nil, err
			}
		}
		for _, row := range v.Items {
			rec := make([]string, len(cols.Keys))
			for i, k := range row.Keys {
				rec[cols.index[k]] = cell(row.Vals[i])
			}
			if err := w.Write(rec); err != nil {
				return nil, err
			}
		}
	case allKind(v.Items, Array):
		for _, row := range v.Items {
			rec := make([]string, len(row.Items))
			for i, item := range row.Items {
				rec[i] = cell(item)
			}
			if err := w.Write(rec); err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("%w: CSV needs every item of the list to be an object, or every item to be a list", ErrUnsupported)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func allKind(items []*Value, k Kind) bool {
	for _, it := range items {
		if it.Kind != k {
			return false
		}
	}
	return true
}

func cell(v *Value) string {
	switch v.Kind {
	case Null:
		return ""
	case Bool:
		if v.True {
			return "true"
		}
		return "false"
	case Number, String:
		return v.Text
	}
	return compactJSON(v)
}
