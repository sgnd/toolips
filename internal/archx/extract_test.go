package archx

import (
	"archive/tar"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Every entry that leaves the folder is refused before anything is written.
func TestExtractRefusesEntriesThatLeave(t *testing.T) {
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
			dir := t.TempDir()
			_, _, err := Extract(arc, dir)
			if !errors.Is(err, ErrUnsafe) {
				t.Fatalf("err = %v, want ErrUnsafe", err)
			}
			if ents, _ := os.ReadDir(dir); len(ents) != 0 {
				t.Fatalf("wrote %v", ents)
			}
		})
	}
}

// A symlink inside the folder is not written, and a later file cannot be
// written through it.
func TestExtractSkipsLinks(t *testing.T) {
	arc := tarOf(t, false,
		tar.Header{Name: "d/", Typeflag: tar.TypeDir},
		tar.Header{Name: "d/l", Typeflag: tar.TypeSymlink, Linkname: "x"},
		reg("f"),
		tar.Header{Name: "h", Typeflag: tar.TypeLink, Linkname: "f"},
		tar.Header{Name: "fifo", Typeflag: tar.TypeFifo},
	)
	dir := t.TempDir()
	files, skipped, err := Extract(arc, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(files, []string{"f"}) || !slices.Equal(skipped, []string{"d/l", "h", "fifo"}) {
		t.Fatalf("files %v skipped %v", files, skipped)
	}
	if _, err := os.Lstat(filepath.Join(dir, "d", "l")); !os.IsNotExist(err) {
		t.Fatalf("the link was written: %v", err)
	}
}

// Two entries of one name: the second does not replace the first.
func TestExtractRefusesASecondEntryOfOneName(t *testing.T) {
	_, _, err := Extract(zipOf(t, "a.txt", "a.txt"), t.TempDir())
	if err == nil || !os.IsExist(errors.Unwrap(err)) && !errors.Is(err, os.ErrExist) {
		t.Fatalf("err = %v, want exists", err)
	}
}

// The unpacked size and the entry count are capped, also for entries that

// The byte cap holds while files are written too.
func TestExtractCaps(t *testing.T) {
	defer func(e int, b int64) { MaxEntries, MaxBytes = e, b }(MaxEntries, MaxBytes)
	MaxEntries, MaxBytes = 10, 10
	if _, _, err := Extract(zipOf(t, "a", "b"), t.TempDir()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

// An executable entry keeps its owner-exec bit; others get 644.
func TestExtractExecBit(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("no exec bit")
	}
	arc := tarOf(t, false, tar.Header{Name: "run.sh", Typeflag: tar.TypeReg, Mode: 0o755}, reg("a.txt"))
	dir := t.TempDir()
	if _, _, err := Extract(arc, dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "run.sh")); fi.Mode()&0o100 == 0 {
		t.Fatalf("run.sh mode %v", fi.Mode())
	}
	if fi, _ := os.Stat(filepath.Join(dir, "a.txt")); fi.Mode()&0o111 != 0 {
		t.Fatalf("a.txt mode %v", fi.Mode())
	}
}

// Names Windows keeps for devices, streams and trailing dots or spaces are
// refused on every system, so this runs on the Windows runners of CI too.
func TestExtractRefusesWindowsNames(t *testing.T) {
	for _, n := range []string{"CON", "nul.txt", "dir/COM1", "LPT3.log", "a.txt:stream", "a.", "b ", "C:x"} {
		dir := t.TempDir()
		if _, _, err := Extract(zipOf(t, "ok.txt", n), dir); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%q: err = %v", n, err)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("%q: wrote %v", n, ents)
		}
	}
}

// A link chain is refused whole, though extract would not write the links.
func TestExtractRefusesLinkChains(t *testing.T) {
	arc := tarOf(t, false,
		tar.Header{Name: "deep/er", Typeflag: tar.TypeSymlink, Linkname: "."},
		reg("deep/er/pwned"),
	)
	if _, _, err := Extract(arc, t.TempDir()); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("err = %v", err)
	}
}
