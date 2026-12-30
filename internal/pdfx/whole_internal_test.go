package pdfx

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// failAt reads from r, but returns errRead for a read at an offset that
// fail picks.
type failAt struct {
	r    *bytes.Reader
	fail func(off int64) bool
}

var errRead = errors.New("read failed")

func (f failAt) ReadAt(p []byte, off int64) (int, error) {
	if f.fail(off) {
		return 0, errRead
	}
	return f.r.ReadAt(p, off)
}

// A long PDF: its head and tail are two different reads.
var longPDF = []byte("%PDF-1.7\n" + strings.Repeat("x", 3000) + "\n%%EOF\n")

func TestWholeGivesBackAHeadReadError(t *testing.T) {
	r := failAt{bytes.NewReader(longPDF), func(off int64) bool { return off == 0 }}
	if err := wholeAt(r, int64(len(longPDF))); !errors.Is(err, errRead) {
		t.Errorf("got %v, want the head read error", err)
	}
}

func TestWholeGivesBackATailReadError(t *testing.T) {
	r := failAt{bytes.NewReader(longPDF), func(off int64) bool { return off > 0 }}
	if err := wholeAt(r, int64(len(longPDF))); !errors.Is(err, errRead) {
		t.Errorf("got %v, want the tail read error", err)
	}
}

func TestWholeJudgesTheEndOfThePDF(t *testing.T) {
	for _, c := range []struct {
		name string
		body string
		want error
	}{
		{"a whole long PDF", string(longPDF), nil},
		{"a whole short PDF", "%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n", nil},
		{"a PDF cut short", "%PDF-1.7\n" + strings.Repeat("x", 3000), ErrCut},
		{"a short PDF with no end marker", "%PDF-1.7\n1 0 obj\n", ErrCut},
		{"a file that is not a PDF", "hello", nil},
		{"an empty file", "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := []byte(c.body)
			if err := wholeAt(bytes.NewReader(b), int64(len(b))); !errors.Is(err, c.want) {
				t.Errorf("got %v, want %v", err, c.want)
			}
		})
	}
}
