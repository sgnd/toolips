package archx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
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
