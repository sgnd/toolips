package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveExtract(t *testing.T) {
	arc := writeTarGz(t, map[string]string{"docs/": "", "docs/sub/": "", "docs/sub/a.txt": "hi"})
	dest := filepath.Join(t.TempDir(), "out")
	if code, env := runFailure(t, []string{"archive", "extract", arc, "--to-dir", dest, "--dry-run", "-o", "json"}); code != 0 {
		t.Fatalf("dry run: exit %d %v", code, env)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("a dry run wrote the folder")
	}
	code, env := runFailure(t, []string{"archive", "extract", arc, "--to-dir", dest, "-o", "json"})
	if code != 0 || env["command"] != "archive.extract" || dataOf(env)["count"] != float64(1) {
		t.Fatalf("extract: exit %d %v", code, env)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "docs", "sub", "a.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("%q %v", b, err)
	}
	// A folder that holds files is not touched without --overwrite.
	code, env = runFailure(t, []string{"archive", "extract", arc, "--to-dir", dest, "-o", "json"})
	if code != 8 || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Fatalf("again: exit %d %v", code, env)
	}
}

// With no --to-dir the folder is the archive's name without its extension.
func TestArchiveExtractDefaultFolder(t *testing.T) {
	arc := writeZip(t, "a.txt")
	if code, env := runFailure(t, []string{"archive", "extract", arc, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d %v", code, env)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(arc), "in", "a.txt")); err != nil {
		t.Fatal(err)
	}
}

// One entry that leaves the folder: nothing at all is written, also by a
// dry run, and nothing outside.
func TestArchiveExtractUnsafeWritesNothing(t *testing.T) {
	arc := writeZip(t, "good.txt", "../../evil.txt")
	dest := filepath.Join(t.TempDir(), "out")
	for _, args := range [][]string{
		{"archive", "extract", arc, "--to-dir", dest, "-o", "json"},
		{"archive", "extract", arc, "--to-dir", dest, "--dry-run", "-o", "json"},
	} {
		code, env := runFailure(t, args)
		if code != 2 || errOf(env)["code"] != "ARCHIVE_UNSAFE" {
			t.Fatalf("%v: exit %d %v", args, code, env)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("%v wrote %s", args, dest)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "..", "evil.txt")); !os.IsNotExist(err) {
		t.Fatal("evil.txt was written outside")
	}
}

func TestArchiveExtractUsage(t *testing.T) {
	code, env := runFailure(t, []string{"archive", "extract", writeZip(t, "x"), "--to-dir", "-", "-o", "json"})
	if code != 2 || errOf(env)["code"] != "USAGE" {
		t.Fatalf("exit %d %v", code, env)
	}
}

// --overwrite of a folder with more than three files needs --yes from an
// agent, and nothing is replaced without it.
func TestArchiveExtractReplaceStop(t *testing.T) {
	arc := writeZip(t, "a.txt")
	dest := t.TempDir()
	for _, n := range []string{"1", "2", "3", "4"} {
		if err := os.WriteFile(filepath.Join(dest, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, env := runFailure(t, []string{"archive", "extract", arc, "--to-dir", dest, "--overwrite", "-o", "json"})
	if code != 6 || errOf(env)["code"] != "CONFIRM_REQUIRED" {
		t.Fatalf("exit %d %v", code, env)
	}
	if _, err := os.Stat(filepath.Join(dest, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("wrote without --yes")
	}
	if code, env = runFailure(t, []string{"archive", "extract", arc, "--to-dir", dest, "--overwrite", "--yes", "-o", "json"}); code != 0 {
		t.Fatalf("with --yes: exit %d %v", code, env)
	}
}

// A target folder that is a symlink is refused, so files cannot land
// where a planted link points.
func TestArchiveExtractRefusesALinkedTarget(t *testing.T) {
	arc := writeZip(t, "a.txt")
	elsewhere := t.TempDir()
	link := filepath.Join(filepath.Dir(arc), "in")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Skip(err)
	}
	for _, args := range [][]string{
		{"archive", "extract", arc, "-o", "json"},
		{"archive", "extract", arc, "--to-dir", link, "-o", "json"},
	} {
		code, env := runFailure(t, args)
		if code != 2 || errOf(env)["code"] != "USAGE" {
			t.Fatalf("%v: exit %d %v", args, code, env)
		}
	}
	if ents, _ := os.ReadDir(elsewhere); len(ents) != 0 {
		t.Fatalf("wrote %v through the link", ents)
	}
}
