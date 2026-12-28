package datax

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

func TestCSVReaderRows(t *testing.T) {
	in := "\xef\xbb\xbfa,b\n1,\"x\ny\"\n2\n\"q\"z,1\n3,\xff\n4,5\n"
	r := NewCSVReader(strings.NewReader(in), ',')
	var got []string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		var re *RowError
		if errors.As(err, &re) {
			got = append(got, fmt.Sprintf("bad %d/%d/%d", re.Row, re.Line, re.Column))
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.Join(rec, "|"))
	}
	want := "a|b;1|x\ny;bad 3/4/2;bad 4/5/3;bad 5/6/2;4|5"
	if s := strings.Join(got, ";"); s != want {
		t.Fatalf("got  %q\nwant %q", s, want)
	}
}

func TestCSVReaderRowCap(t *testing.T) {
	old := MaxCSVRecord
	MaxCSVRecord = 1 << 10
	defer func() { MaxCSVRecord = old }()
	in := "a\n\"" + strings.Repeat("x", 1<<16) + "\n"
	r := NewCSVReader(strings.NewReader(in), ',')
	if _, err := r.Read(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(); !errors.Is(err, ErrRecordTooLarge) {
		t.Fatalf("got %v, want ErrRecordTooLarge", err)
	}
}

// bigCSV makes rows rows of about 100 bytes.
func bigCSV(rows int) []byte {
	var b bytes.Buffer
	b.WriteString("id,name,mail,note\n")
	for i := range rows {
		fmt.Fprintf(&b, "%d,name %d,user%d@example.com,\"a note, with a comma and \"\"quotes\"\" %d\"\n", i, i, i, i)
	}
	return b.Bytes()
}

// Reading and writing one row at a time keeps the heap bounded however
// many rows there are: the heap is sampled every 10,000 rows while 100,000
// rows are copied, and must stay under a bound far below the input size.
func TestCSVCopyMemoryBounded(t *testing.T) {
	const rows, bound = 100000, 2 << 20
	in := bigCSV(rows)
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	peak, samples := uint64(0), 0
	r := NewCSVReader(bytes.NewReader(in), ',')
	w := CSVWriter(io.Discard, ';', false)
	n := 0
	err := CopyCSV(r, w, func(row int, rec []string) ([]string, error) {
		n++
		if row%10000 == 0 {
			samples++
			runtime.GC()
			runtime.ReadMemStats(&ms)
			if ms.HeapAlloc > base {
				peak = max(peak, ms.HeapAlloc-base)
			}
		}
		return rec, nil
	})
	if err != nil || n != rows+1 {
		t.Fatalf("%d rows: %v, %d copied", rows, err, n)
	}
	if samples < 10 {
		t.Fatalf("the heap was sampled %d times, want 10", samples)
	}
	if peak > bound {
		t.Errorf("%d rows (%d bytes): heap grew %d bytes, bound %d", rows, len(in), peak, bound)
	}
}

func TestCompareCSV(t *testing.T) {
	a := [][]string{{"id", "v"}, {"1", "a"}, {"2", "b"}}
	b := [][]string{{"v", "id"}, {"b", "2"}, {"z", "1"}, {"c", "3"}}
	ch, err := CompareCSV(a, b, true, "id")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range ch {
		s := c.Kind + " " + c.Row + " " + c.Column
		if c.Old != nil {
			s += " " + *c.Old + ">" + *c.New
		}
		got = append(got, s)
	}
	if s := strings.Join(got, ";"); s != "changed 1 v a>z;added 3 " {
		t.Fatalf("got %q", s)
	}
}

// FuzzCSV feeds any bytes to the CSV reader: it answers rows or its own
// errors, never panics, and a row it accepts reads back the same after it
// is written.
func FuzzCSV(f *testing.F) {
	for _, s := range []string{"a,b\n1,2\n", "a\n\"x\ny\"\n", "\"a\"b\n", "a,b\n1\n", "\xef\xbb\xbfa;b\r\n1;2", "\xff,1\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r := NewCSVReader(bytes.NewReader(b), ',')
		var good [][]string
		for range 10000 {
			rec, err := r.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			var re *RowError
			if errors.As(err, &re) {
				if re.Row < 1 || re.Column < 1 {
					t.Fatalf("row error without a place: %+v", re)
				}
				continue
			}
			if err != nil {
				if errors.Is(err, ErrRecordTooLarge) {
					return
				}
				t.Fatalf("unexpected error kind: %v", err)
			}
			good = append(good, append([]string(nil), rec...))
		}
		var buf bytes.Buffer
		w := CSVWriter(&buf, ',', false)
		for _, rec := range good {
			// A row of one empty field writes as an empty line, which a reader skips.
			if len(rec) == 1 && rec[0] == "" {
				continue
			}
			_ = w.Write(rec)
		}
		w.Flush()
		back := NewCSVReader(&buf, ',')
		for _, rec := range good {
			if len(rec) == 1 && rec[0] == "" {
				continue
			}
			got, err := back.Read()
			if err != nil {
				t.Fatalf("written row does not read back: %v (%q)", err, rec)
			}
			if strings.Join(got, "\x00") != strings.Join(rec, "\x00") {
				t.Fatalf("row changed: %q -> %q", rec, got)
			}
		}
	})
}
