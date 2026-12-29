package archx

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// tarOf writes a tar (gzipped when gz) of the headers, each file holding body.
func tarOf(t *testing.T, gz bool, hs ...tar.Header) string {
	t.Helper()
	var buf bytes.Buffer
	var w io.Writer = &buf
	var g *gzip.Writer
	if gz {
		g = gzip.NewWriter(&buf)
		w = g
	}
	tw := tar.NewWriter(w)
	for _, h := range hs {
		body := []byte("body")
		if h.Typeflag == tar.TypeReg {
			if h.Size == 0 {
				h.Size = int64(len(body))
			}
			body = bytes.Repeat([]byte{0}, int(h.Size))
		}
		h.Mode |= 0o644
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if g != nil {
		if err := g.Close(); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(t.TempDir(), "a.tar")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func zipOf(t *testing.T, names ...string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("hello " + n)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func reg(name string) tar.Header { return tar.Header{Name: name, Typeflag: tar.TypeReg} }

// readAll walks the archive and reads every entry whole.
func readAll(file string) error {
	return Walk(file, func(_ Entry, r io.Reader) error { _, err := io.Copy(io.Discard, r); return err })
}

// Every entry that leaves the folder is found unsafe.
func TestUnsafeEntriesAreFound(t *testing.T) {
	cases := map[string]string{
		"dot-dot zip":   zipOf(t, "ok.txt", "../evil.txt"),
		"absolute zip":  zipOf(t, "/tmp/evil.txt"),
		"backslash zip": zipOf(t, `..\evil.txt`),
		"deep dot-dot":  tarOf(t, false, reg("a/../../evil")),
		"symlink out":   tarOf(t, false, tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "../../etc"}),
		"symlink abs":   tarOf(t, true, tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}),
		"hardlink out":  tarOf(t, false, tar.Header{Name: "h", Typeflag: tar.TypeLink, Linkname: "../x"}),
		"after a good":  tarOf(t, false, reg("good.txt"), reg("../evil")),
	}
	for name, arc := range cases {
		t.Run(name, func(t *testing.T) {
			unsafe := 0
			if err := Walk(arc, func(e Entry, _ io.Reader) error {
				if !Safe(e) {
					unsafe++
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if unsafe != 1 {
				t.Fatalf("%d unsafe entries, want 1", unsafe)
			}
		})
	}
}

// The unpacked size and the entry count are capped, also for entries that
// are skipped by reading them (tar.gz).
func TestCaps(t *testing.T) {
	defer func(e int, b int64) { MaxEntries, MaxBytes = e, b }(MaxEntries, MaxBytes)
	MaxEntries, MaxBytes = 3, 1000
	big := tarOf(t, true, tar.Header{Name: "zeros", Typeflag: tar.TypeReg, Size: 2 << 20})
	if err := readAll(big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("bomb: %v", err)
	}
	if err := Walk(big, func(Entry, io.Reader) error { return nil }); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("list of a bomb: %v", err)
	}
	many := zipOf(t, "a", "b", "c", "d")
	if err := Walk(many, func(Entry, io.Reader) error { return nil }); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("zip entries: %v", err)
	}
	manyTar := tarOf(t, false, reg("a"), reg("b"), reg("c"), reg("d"))
	if err := Walk(manyTar, func(Entry, io.Reader) error { return nil }); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("tar entries: %v", err)
	}
	// Two entries of 7 bytes each pass a cap of 10 only one at a time.
	MaxEntries, MaxBytes = 10, 10
	arc := zipOf(t, "a", "b")
	if err := readAll(arc); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("zip bytes: %v", err)
	}
}

// A tar of "." has names under "./": they are read without it.
func TestDotPrefix(t *testing.T) {
	arc := tarOf(t, false, tar.Header{Name: "./", Typeflag: tar.TypeDir}, reg("./a.txt"))
	var names []string
	if err := Walk(arc, func(e Entry, _ io.Reader) error { names = append(names, e.Name); return nil }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"a.txt"}) {
		t.Fatalf("names %v", names)
	}
}

// A damaged zip entry fails when it is read whole; a file that is no
// archive fails at once.
func TestInvalid(t *testing.T) {
	p := zipOf(t, "a.txt")
	b, _ := os.ReadFile(p)
	i := bytes.Index(b, []byte("hello a.txt"))
	if i < 0 {
		t.Skip("the entry was compressed")
	}
	b[i] ^= 1
	_ = os.WriteFile(p, b, 0o600)
	if err := readAll(p); !errors.Is(err, ErrInvalid) {
		t.Fatalf("damaged: %v", err)
	}
	q := filepath.Join(t.TempDir(), "x.zip")
	_ = os.WriteFile(q, []byte("not an archive"), 0o600)
	if err := Walk(q, func(Entry, io.Reader) error { return nil }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("text: %v", err)
	}
}

func TestSafe(t *testing.T) {
	for _, tc := range []struct {
		e    Entry
		safe bool
	}{
		{Entry{Name: "a/b.txt", Type: "file"}, true},
		{Entry{Name: "a/", Type: "folder"}, true},
		{Entry{Name: "a//b", Type: "file"}, false},
		{Entry{Name: "C:/x", Type: "file"}, false},
		{Entry{Name: "a/l", Type: "symlink", Link: "../b"}, false},
		{Entry{Name: "a/l", Type: "symlink", Link: "b/c"}, true},
		{Entry{Name: "a/l", Type: "symlink", Link: "../../b"}, false},
		{Entry{Name: "l", Type: "symlink", Link: ""}, false},
	} {
		if got := Safe(tc.e); got != tc.safe {
			t.Errorf("Safe(%+v) = %v", tc.e, got)
		}
	}
}
