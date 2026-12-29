package archx

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A chain of links that each look safe alone: the entry under them is not.
func TestCheckerSeesLinkChains(t *testing.T) {
	arc := tarOf(t, false,
		tar.Header{Name: "deep/er", Typeflag: tar.TypeSymlink, Linkname: "."},
		tar.Header{Name: "deep/er/l", Typeflag: tar.TypeSymlink, Linkname: "../.."},
		reg("deep/er/l/pwned"),
		tar.Header{Name: "a", Typeflag: tar.TypeSymlink, Linkname: "b"},
		tar.Header{Name: "b2", Typeflag: tar.TypeSymlink, Linkname: "a"},
		reg("plain.txt"),
	)
	var c Checker
	var unsafe []string
	if err := Walk(arc, func(e Entry, _ io.Reader) error {
		if !c.Safe(e) {
			unsafe = append(unsafe, e.Name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"deep/er/l", "deep/er/l/pwned", "b2"}; !slices.Equal(unsafe, want) {
		t.Fatalf("unsafe %v, want %v", unsafe, want)
	}
}

// Names are judged the same on every system.
func TestSafeIsPortable(t *testing.T) {
	for _, n := range []string{"C:x", "C:/x", "a:b", "a.txt:stream", "CON", "con.txt", "dir/NUL", "COM1.log", "lpt9", "a.", "dir/a /b", "a\x00b", "a\x1bb"} {
		if Safe(Entry{Name: n, Type: "file"}) {
			t.Errorf("%q is safe", n)
		}
	}
	for _, n := range []string{"console.txt", "com10", "a.b/c", "CONTRACT"} {
		if !Safe(Entry{Name: n, Type: "file"}) {
			t.Errorf("%q is unsafe", n)
		}
	}
}

// zipTail writes a file that starts like a zip and ends in end records
// stating entries and a directory size, with no directory: archive/zip
// would fail on it, so ErrTooLarge shows the caps came first.
func zipTail(t *testing.T, entries, dirBytes uint64, zip64 bool) string {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("PK\x03\x04")
	b.Write(make([]byte, 100))
	le := binary.LittleEndian
	if zip64 {
		off := uint64(b.Len())
		rec := make([]byte, 56)
		copy(rec, "PK\x06\x06")
		le.PutUint64(rec[32:], entries)
		le.PutUint64(rec[40:], dirBytes)
		b.Write(rec)
		loc := make([]byte, 20)
		copy(loc, "PK\x06\x07")
		le.PutUint64(loc[8:], off)
		b.Write(loc)
		entries, dirBytes = 0xffff, 0xffffffff
	}
	end := make([]byte, 22)
	copy(end, "PK\x05\x06")
	le.PutUint16(end[10:], uint16(entries))
	le.PutUint32(end[12:], uint32(dirBytes))
	b.Write(end)
	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestZipDirectoryCapsComeFirst(t *testing.T) {
	defer func(e int, d int64) { MaxEntries, MaxDirBytes = e, d }(MaxEntries, MaxDirBytes)
	MaxEntries, MaxDirBytes = 10, 1000
	none := func(Entry, io.Reader) error { return nil }
	for name, p := range map[string]string{
		"entries":       zipTail(t, 50000, 10, false),
		"zip64 entries": zipTail(t, 2_000_000, 10, true),
		"dir bytes":     zipTail(t, 5, 5000, false),
		"zip64 bytes":   zipTail(t, 5, 1<<40, true),
	} {
		if err := Walk(p, none); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := Walk(zipTail(t, 5, 10, false), none); !errors.Is(err, ErrInvalid) {
		t.Errorf("under the caps it is archive/zip's error: %v", err)
	}
}

// Devices, FIFOs and set-id files are special; the mode is read.
func TestSpecialAndMode(t *testing.T) {
	arc := tarOf(t, false,
		tar.Header{Name: "dev", Typeflag: tar.TypeChar},
		tar.Header{Name: "suid", Typeflag: tar.TypeReg, Mode: 0o4755},
		reg("plain"),
	)
	var special []string
	modes := map[string]string{}
	if err := Walk(arc, func(e Entry, _ io.Reader) error {
		modes[e.Name] = e.Mode.String()
		if Special(e) {
			special = append(special, e.Name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(special, []string{"dev", "suid"}) || modes["suid"] != "4755" || modes["plain"] != "0644" {
		t.Fatalf("special %v modes %v", special, modes)
	}
	if zipMode(fs.ModeSetgid|0o755) != 0o2755 {
		t.Fatal("zip setgid")
	}
}

// A zip symlink target longer than 4096 bytes is refused, not cut.
func TestLongZipLinkTarget(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	h := &zip.FileHeader{Name: "l"}
	h.SetMode(fs.ModeSymlink | 0o777)
	w, err := zw.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(strings.Repeat("a/", 2500))); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "l.zip")
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Walk(p, func(Entry, io.Reader) error { return nil }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err %v", err)
	}
}

// A directory whose record count wraps the 16-bit field of the end record
// is refused before archive/zip reads it, and so is one past the cap.
func TestZipCountThatWraps(t *testing.T) {
	dirOf := func(records int, stated uint16) string {
		var b bytes.Buffer
		b.WriteString("PK\x03\x04")
		b.Write(make([]byte, 26))
		start := b.Len()
		le := binary.LittleEndian
		for i := 0; i < records; i++ {
			h := make([]byte, 47)
			copy(h, "PK\x01\x02")
			le.PutUint16(h[28:], 1)
			h[46] = 'a'
			b.Write(h)
		}
		end := make([]byte, 22)
		copy(end, "PK\x05\x06")
		le.PutUint16(end[10:], stated)
		le.PutUint32(end[12:], uint32(b.Len()-start))
		b.Write(end)
		p := filepath.Join(t.TempDir(), "w.zip")
		if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	none := func(Entry, io.Reader) error { return nil }
	if err := Walk(dirOf(65537, 1), none); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrapped count: %v", err)
	}
	defer func(e int) { MaxEntries = e }(MaxEntries)
	MaxEntries = 100
	if err := Walk(dirOf(101, 101%65536), none); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("counted past the cap: %v", err)
	}
}
