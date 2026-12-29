package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeZip writes a zip of the names, each holding its own name.
func writeZip(t *testing.T, names ...string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(n)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "in.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// writeTarGz writes a tar.gz of the entries in name order; a name that ends
// in / is a folder.
func writeTarGz(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, n := range slices.Sorted(maps.Keys(entries)) {
		h := &tar.Header{Name: n, Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(entries[n]))}
		if strings.HasSuffix(n, "/") {
			h.Typeflag, h.Mode, h.Size = tar.TypeDir, 0o755, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(entries[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "in.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestArchiveListCheck(t *testing.T) {
	arc := writeTarGz(t, map[string]string{"docs/": "", "docs/sub/": "", "docs/sub/a.txt": "hi"})
	code, env := runFailure(t, []string{"archive", "list", arc, "-o", "json"})
	if env["command"] != "archive.list" {
		t.Fatalf("command %v", env["command"])
	}
	if code != 0 || dataOf(env)["count"] != float64(3) || dataOf(env)["unpacked_bytes"] != float64(2) {
		t.Fatalf("list: exit %d %v", code, env)
	}
	if in, _ := dataOf(env)["archive"].([]any); len(in) != 1 || in[0] != arc {
		t.Fatalf("input field: %v", dataOf(env))
	}
	code, env = runFailure(t, []string{"archive", "check", arc, "-o", "json"})
	if code != 0 || dataOf(env)["entry_count"] != float64(3) {
		t.Fatalf("check: exit %d %v", code, env)
	}
}

// check names the entry that leaves the folder, and fails.
func TestArchiveCheckUnsafe(t *testing.T) {
	arc := writeZip(t, "good.txt", "../../evil.txt")
	code, env := runFailure(t, []string{"archive", "check", arc, "-o", "json"})
	if code != 2 || errOf(env)["code"] != "ARCHIVE_UNSAFE" {
		t.Fatalf("check: exit %d %v", code, env)
	}
	if u, _ := dataOf(env)["unsafe"].([]any); len(u) != 1 || u[0] != "../../evil.txt" {
		t.Fatalf("unsafe: %v", dataOf(env))
	}
}

func TestArchiveErrors(t *testing.T) {
	d := t.TempDir()
	text := filepath.Join(d, "notes.zip")
	if err := os.WriteFile(text, []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		exit int
		args []string
	}{
		{"ARCHIVE_INVALID", 2, []string{"archive", "list", text}},
		{"INPUT_NOT_FOUND", 3, []string{"archive", "list", filepath.Join(d, "none.zip")}},
		{"READ_FAILED", 1, []string{"archive", "check", d}},
	} {
		code, env := runFailure(t, append(tc.args, "-o", "json"))
		if code != tc.exit || errOf(env)["code"] != tc.code {
			t.Errorf("%v: exit %d %v, want %s", tc.args, code, errOf(env), tc.code)
		}
	}
}
