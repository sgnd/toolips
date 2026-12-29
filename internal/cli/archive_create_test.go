package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveCreateThenList(t *testing.T) {
	src := filepath.Join(t.TempDir(), "docs")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	arc := filepath.Join(t.TempDir(), "docs.zip")
	if code, env := runFailure(t, []string{"archive", "create", src, "--to", arc, "-o", "json"}); code != 0 || env["command"] != "archive.create" {
		t.Fatalf("create: exit %d %v", code, env)
	}
	if code, env := runFailure(t, []string{"archive", "list", arc, "-o", "json"}); code != 0 || dataOf(env)["count"] != float64(3) {
		t.Fatalf("list: exit %d %v", code, env)
	}
}

func TestArchiveCreateErrors(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "notes.txt")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		exit int
		args []string
	}{
		{"USAGE", 2, []string{"archive", "create", f, "--to", filepath.Join(d, "a.rar")}},
		{"USAGE", 2, []string{"archive", "create", d, "--to", filepath.Join(d, "self.zip")}},
		{"OUTPUT_EXISTS", 8, []string{"archive", "create", f, "--to", writeZip(t, "x")}},
	} {
		code, env := runFailure(t, append(tc.args, "-o", "json"))
		if code != tc.exit || errOf(env)["code"] != tc.code {
			t.Errorf("%v: exit %d %v, want %s", tc.args, code, errOf(env), tc.code)
		}
	}
}

func TestArchiveConvert(t *testing.T) {
	src := writeZip(t, "a.txt", "b/c.txt")
	to := filepath.Join(t.TempDir(), "out.tar.gz")
	if code, env := runFailure(t, []string{"archive", "convert", src, "--to", to, "-o", "json"}); code != 0 || env["command"] != "archive.convert" {
		t.Fatalf("exit %d %v", code, env)
	}
	if code, env := runFailure(t, []string{"archive", "list", to, "-o", "json"}); code != 0 || dataOf(env)["count"] != float64(2) {
		t.Fatalf("list: exit %d %v", code, env)
	}
	d := t.TempDir()
	sevenZ := filepath.Join(d, "a.7z")
	if err := os.WriteFile(sevenZ, []byte("7z\xbc\xaf\x27\x1c\x00\x04"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		exit int
		args []string
	}{
		{"ARCHIVE_UNSAFE", 2, []string{"archive", "convert", writeZip(t, "../evil"), "--to", filepath.Join(d, "u.tar")}},
		{"ENGINE_MISSING", 3, []string{"archive", "convert", sevenZ, "--to", filepath.Join(d, "s.zip")}},
		{"USAGE", 2, []string{"archive", "convert", src, "--to", filepath.Join(d, "s.7z")}},
		{"OUTPUT_EXISTS", 8, []string{"archive", "convert", src, "--to", to}},
	} {
		code, env := runFailure(t, append(tc.args, "-o", "json"))
		if code != tc.exit || errOf(env)["code"] != tc.code {
			t.Errorf("%v: exit %d %v, want %s", tc.args, code, errOf(env), tc.code)
		}
	}
	for _, f := range []string{"u.tar", "s.zip"} {
		if _, err := os.Stat(filepath.Join(d, f)); !os.IsNotExist(err) {
			t.Errorf("%s was written", f)
		}
	}
}
