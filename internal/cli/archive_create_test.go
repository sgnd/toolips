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
