package datax

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// MaxCSVRecord is the most bytes one CSV row may take. A reader holds one
// row at a time, so this bounds its memory on a file of any size; an open
// quote that never closes stops here instead of reading the rest of the
// file into one field.
var MaxCSVRecord = 1 << 20

// ErrRecordTooLarge is a row over MaxCSVRecord bytes.
var ErrRecordTooLarge = errors.New("a row is longer than 1 MiB")

// RowError is one row that is not valid CSV: Row counts every row from 1
// (the header too), Line is its first line in the input, Column the field
// (or, for a quote, the character) where it goes wrong.
type RowError struct {
	Row, Line, Column int
	Msg               string
}

func (e *RowError) Error() string {
	if e.Line == 0 {
		return fmt.Sprintf("row %d, column %d: %s", e.Row, e.Column, e.Msg)
	}
	return fmt.Sprintf("row %d (line %d), column %d: %s", e.Row, e.Line, e.Column, e.Msg)
}

// CSVReader reads CSV one row at a time with the standard library. It
// drops a leading byte order mark, needs every row to have as many fields
// as the first, and needs UTF-8.
type CSVReader struct {
	r     *csv.Reader
	cap   *capReader
	row   int
	width int
}

// NewCSVReader reads CSV from r with comma between the fields. The row it
// returns is reused by the next Read.
func NewCSVReader(r io.Reader, comma rune) *CSVReader {
	br := bufio.NewReader(r)
	if b, err := br.Peek(3); err == nil && string(b) == "\xef\xbb\xbf" {
		_, _ = br.Discard(3)
	}
	c := &capReader{r: br}
	cr := csv.NewReader(c)
	cr.Comma = comma
	cr.FieldsPerRecord = -1 // the width is checked here, so a ragged row reports its column
	cr.ReuseRecord = true
	return &CSVReader{r: cr, cap: c}
}

// Rows is how many rows Read has returned or refused.
func (c *CSVReader) Rows() int { return c.row }

// Width is the number of fields of the first row, 0 before it.
func (c *CSVReader) Width() int { return c.width }

// Read returns the next row, io.EOF at the end, a *RowError for a row that
// is not valid (reading may go on after it), or ErrRecordTooLarge (reading
// stops).
func (c *CSVReader) Read() ([]string, error) {
	rec, err := c.r.Read()
	c.cap.mark = c.r.InputOffset()
	if errors.Is(err, io.EOF) {
		return nil, io.EOF
	}
	if errors.Is(err, ErrRecordTooLarge) {
		return nil, ErrRecordTooLarge
	}
	c.row++
	if err != nil {
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			if errors.Is(pe.Err, ErrRecordTooLarge) {
				return nil, ErrRecordTooLarge
			}
			return nil, &RowError{Row: c.row, Line: pe.StartLine, Column: pe.Column, Msg: pe.Err.Error()}
		}
		return nil, err
	}
	line, _ := c.r.FieldPos(0)
	if c.width == 0 {
		c.width = len(rec)
	}
	if len(rec) != c.width {
		return nil, &RowError{Row: c.row, Line: line, Column: min(len(rec), c.width) + 1,
			Msg: fmt.Sprintf("the row has %d fields; the first row has %d", len(rec), c.width)}
	}
	for i, f := range rec {
		if !utf8.ValidString(f) {
			return nil, &RowError{Row: c.row, Line: line, Column: i + 1, Msg: "the field is not UTF-8"}
		}
	}
	return rec, nil
}

// capReader fails once a row runs past MaxCSVRecord bytes since mark, the
// input offset where the last row ended.
type capReader struct {
	r          io.Reader
	read, mark int64
}

func (c *capReader) Read(p []byte) (int, error) {
	// The csv reader buffers 4 KiB ahead of the row it parses.
	if c.read-c.mark > int64(MaxCSVRecord)+4096 {
		return 0, ErrRecordTooLarge
	}
	n, err := c.r.Read(p)
	c.read += int64(n)
	return n, err
}

// CheckHeader refuses a header row that names a column twice.
func CheckHeader(rec []string) error {
	seen := make(map[string]bool, len(rec))
	for i, h := range rec {
		if seen[h] {
			return &RowError{Row: 1, Line: 1, Column: i + 1, Msg: fmt.Sprintf("the column name %q appears twice", h)}
		}
		seen[h] = true
	}
	return nil
}

// CSVWriter writes rows with the standard library: a field is quoted only
// where it must be, and lines end in \n, or \r\n with CRLF.
func CSVWriter(w io.Writer, comma rune, crlf bool) *csv.Writer {
	cw := csv.NewWriter(w)
	cw.Comma = comma
	cw.UseCRLF = crlf
	return cw
}

// CopyCSV reads every row of r, passes it through edit (nil keeps it, and
// edit may return nil to drop the row) and writes it to w. It stops at the
// first row that is not valid.
func CopyCSV(r *CSVReader, w *csv.Writer, edit func(row int, rec []string) ([]string, error)) error {
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			w.Flush()
			return w.Error()
		}
		if err != nil {
			return err
		}
		if edit != nil {
			if rec, err = edit(r.Rows(), rec); err != nil {
				return err
			}
			if rec == nil {
				continue
			}
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
}

// ReadAllCSV reads every row, copied, for the commands that need them all
// at once (compare). The input there is held to the size limit.
func ReadAllCSV(r *CSVReader) ([][]string, error) {
	var rows [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		rows = append(rows, append([]string(nil), rec...))
	}
}
