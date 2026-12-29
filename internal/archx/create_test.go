package archx

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// What Create packs, Extract unpacks the same, in every format.
func TestRoundTrip(t *testing.T) {
	src := t.TempDir()
	tree := filepath.Join(src, "site")
	if err := os.MkdirAll(filepath.Join(tree, "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "css", "a.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "run.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("run.sh", filepath.Join(tree, "link")); err != nil {
		t.Skip(err)
	}
	for _, f := range []string{Zip, Tar, TarGz} {
		t.Run(f, func(t *testing.T) {
			var buf bytes.Buffer
			n, skipped, err := Create(&buf, f, []string{tree, filepath.Join(src, "run.sh")})
			if err != nil {
				t.Fatal(err)
			}
			if n != 4 || !slices.Equal(skipped, []string{"site/link"}) {
				t.Fatalf("entries %d skipped %v", n, skipped)
			}
			arc := filepath.Join(t.TempDir(), "a."+f)
			if err := os.WriteFile(arc, buf.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			files, _, err := Extract(arc, out)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(files, []string{"site/css/a.css", "run.sh"}) {
				t.Fatalf("files %v", files)
			}
			b, err := os.ReadFile(filepath.Join(out, "site", "css", "a.css"))
			if err != nil || string(b) != "body{}" {
				t.Fatalf("%q %v", b, err)
			}
			if fi, err := os.Stat(filepath.Join(out, "run.sh")); err != nil || fi.Mode()&0o100 == 0 && os.PathSeparator == '/' {
				t.Fatalf("run.sh lost its exec bit: %v %v", fi, err)
			}
		})
	}
}

func TestCreateRefusesNamesThatClash(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		if err := os.WriteFile(filepath.Join(d, "x"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := Create(io.Discard, Zip, []string{filepath.Join(a, "x"), filepath.Join(b, "x")}); !errors.Is(err, ErrSameName) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := Create(io.Discard, Tar, []string{"."}); !errors.Is(err, ErrNoName) {
		t.Fatalf("err = %v", err)
	}
}

// Convert writes the same files in each format, and the result reads back.
func TestConvertRoundTrip(t *testing.T) {
	src := tarOf(t, true, tar.Header{Name: "d/", Typeflag: tar.TypeDir}, tar.Header{Name: "d/run", Typeflag: tar.TypeReg, Mode: 0o755}, tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "d/run"})
	for _, f := range []string{Zip, Tar, TarGz} {
		var buf bytes.Buffer
		n, skipped, err := Convert(src, &buf, f)
		if err != nil || n != 2 || !slices.Equal(skipped, []string{"l"}) {
			t.Fatalf("%s: %d %v %v", f, n, skipped, err)
		}
		out := filepath.Join(t.TempDir(), "a")
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		var got []string
		if err := readAllNamed(out, &got); err != nil || !slices.Equal(got, []string{"d/", "d/run"}) {
			t.Fatalf("%s: %v %v", f, got, err)
		}
	}
}

func readAllNamed(file string, names *[]string) error {
	return Walk(file, func(e Entry, r io.Reader) error {
		n := e.Name
		if e.Type == "folder" && n[len(n)-1] != '/' {
			n += "/"
		}
		*names = append(*names, n)
		_, err := io.Copy(io.Discard, r)
		return err
	})
}

// An unsafe archive is not converted, and nothing is written.
func TestConvertRefusesUnsafe(t *testing.T) {
	var buf bytes.Buffer
	if _, _, err := Convert(zipOf(t, "ok", "../evil"), &buf, Tar); !errors.Is(err, ErrUnsafe) || buf.Len() != 0 {
		t.Fatalf("err %v, %d bytes", err, buf.Len())
	}
}

func TestSevenZipNeedsTheEngine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.7z")
	if err := os.WriteFile(p, []byte("7z\xbc\xaf\x27\x1c\x00\x04"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Walk(p, func(Entry, io.Reader) error { return nil }); !errors.Is(err, ErrNeedsEngine) {
		t.Fatalf("err %v", err)
	}
}

// create leaves out names its own check would refuse, with what is under them.
func TestCreateSkipsUnsafeNames(t *testing.T) {
	d := t.TempDir()
	names := []string{"CON/x.txt", "a:b", "ok.txt"}
	want := []string{"in/CON", "in/a:b"}
	if runtime.GOOS == "windows" {
		// NTFS writes "a:b" as a stream of the file "a", and CON is a
		// device: neither can be made here, so only ok.txt is left.
		names, want = []string{"ok.txt"}, nil
	}
	for _, p := range names {
		full := filepath.Join(d, "in", filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o600); err != nil {
			t.Skip(err) // a name this system cannot hold
		}
	}
	var buf bytes.Buffer
	n, skipped, err := Create(&buf, Zip, []string{filepath.Join(d, "in")})
	if err != nil || n != 2 || !slices.Equal(skipped, want) {
		t.Fatalf("%d %v %v", n, skipped, err)
	}
}
