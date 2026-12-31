package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeIn(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFileShow(t *testing.T) {
	d := t.TempDir()
	png := writeIn(t, d, "photo.txt", "\x89PNG\r\n\x1a\nrest")
	code, env := runFailure(t, []string{"file", "show", png, filepath.Join(d, "none"), "-o", "json"})
	if code != 3 {
		t.Fatalf("exit %d %v", code, env)
	}
	files, _ := dataOf(env)["files"].([]any)
	f, _ := files[0].(map[string]any)
	if len(files) != 1 || f["kind"] != "png" || f["type"] != "file" || f["bytes"] != float64(12) {
		t.Fatalf("%v", dataOf(env))
	}
	link := filepath.Join(d, "l")
	if os.Symlink(png, link) == nil {
		_, env = runFailure(t, []string{"file", "show", link, "-o", "json"})
		f = dataOf(env)["files"].([]any)[0].(map[string]any)
		if f["type"] != "symlink" || f["link"] != png || f["kind"] != nil {
			t.Fatalf("link: %v", f)
		}
	}
}

func TestFileList(t *testing.T) {
	d := t.TempDir()
	writeIn(t, d, "a.txt", "same")
	writeIn(t, d, "sub/b.txt", "same")
	writeIn(t, d, "sub/c.txt", "diff")
	writeIn(t, d, ".hidden/d.txt", "same")
	_, env := runFailure(t, []string{"file", "list", d, "-o", "json"})
	if dataOf(env)["count"] != float64(2) {
		t.Fatalf("top level: %v", dataOf(env))
	}
	_, env = runFailure(t, []string{"file", "list", d, "--recursive", "-o", "json"})
	if dataOf(env)["count"] != float64(4) {
		t.Fatalf("recursive: %v", dataOf(env))
	}
	_, env = runFailure(t, []string{"file", "list", d, "--recursive", "--all", "--duplicates", "-o", "json"})
	g, _ := dataOf(env)["duplicates"].([]any)
	if len(g) != 1 || len(g[0].(map[string]any)["files"].([]any)) != 3 {
		t.Fatalf("duplicates: %v", dataOf(env))
	}
	link := filepath.Join(t.TempDir(), "link")
	if os.Symlink(d, link) == nil {
		_, env = runFailure(t, []string{"file", "list", link, "--recursive", "-o", "json"})
		if dataOf(env)["count"] != float64(4) {
			t.Fatalf("a link to the folder: %v", dataOf(env))
		}
		_, env = runFailure(t, []string{"file", "list", link, "--recursive", "--duplicates", "-o", "json"})
		if g, _ := dataOf(env)["duplicates"].([]any); len(g) != 1 {
			t.Fatalf("duplicates through a link: %v", dataOf(env))
		}
	}
	if code, env := runFailure(t, []string{"file", "list", filepath.Join(d, "a.txt"), "-o", "json"}); code != 2 || errOf(env)["code"] != "USAGE" {
		t.Fatalf("a file: exit %d %v", code, env)
	}
}

// The text of file list says how many hidden entries it left out, a hidden
// folder as one, and nothing when there are none or --all lists them.
func TestFileListSaysWhatIsHidden(t *testing.T) {
	d := t.TempDir()
	writeIn(t, d, "a.txt", "same")
	writeIn(t, d, "sub/b.txt", "same")
	writeIn(t, d, "sub/.c.txt", "same")
	writeIn(t, d, ".hidden/d.txt", "same")
	writeIn(t, d, ".hidden/e.txt", "same")
	for _, c := range []struct {
		flags []string
		want  string
	}{
		{nil, "  1 hidden left out (--all lists them too)\n"},
		{[]string{"--recursive"}, "  2 hidden left out (--all lists them too)\n"},
		{[]string{"--recursive", "--duplicates"}, "  2 hidden left out (--all lists them too)\n"},
		{[]string{"--recursive", "--all"}, ""},
	} {
		code, so, _ := runTextErr(t, append([]string{"file", "list", d}, c.flags...))
		if code != 0 || (c.want == "" && strings.Contains(so, "left out")) || !strings.HasSuffix(so, c.want) {
			t.Errorf("%v: exit %d, no %q at the end of:\n%s", c.flags, code, c.want, so)
		}
	}
	if _, so, _ := runTextErr(t, []string{"file", "list", filepath.Join(d, ".hidden")}); strings.Contains(so, "left out") {
		t.Errorf("a folder without hidden entries:\n%s", so)
	}
	// Both helps say what the command does with hidden files.
	for _, name := range []string{"list", "hash"} {
		leaf, _, err := newRoot().Find([]string{"file", name})
		if err != nil || !strings.Contains(strings.ToLower(leaf.Long), "hidden files") {
			t.Errorf("file %s help does not name hidden files (%v)", name, err)
		}
	}
}

func TestFileCompare(t *testing.T) {
	d := t.TempDir()
	a, b, c := writeIn(t, d, "a", "hello"), writeIn(t, d, "b", "hello"), writeIn(t, d, "c", "help!")
	short := writeIn(t, d, "s", "hel")
	for _, tc := range []struct {
		x, y string
		same bool
		diff any
	}{
		{a, b, true, nil},
		{a, c, false, float64(3)},
		{a, short, false, float64(3)},
	} {
		code, env := runFailure(t, []string{"file", "compare", tc.x, tc.y, "-o", "json"})
		if code != 0 || dataOf(env)["same"] != tc.same || dataOf(env)["first_difference"] != tc.diff {
			t.Errorf("%s %s: exit %d %v", tc.x, tc.y, code, dataOf(env))
		}
	}
	big1, big2 := make([]byte, 200_000), make([]byte, 200_000)
	big2[150_001] = 1
	p1, p2 := writeIn(t, d, "big1", string(big1)), writeIn(t, d, "big2", string(big2))
	if _, env := runFailure(t, []string{"file", "compare", p1, p2, "-o", "json"}); dataOf(env)["first_difference"] != float64(150_001) {
		t.Errorf("across chunks: %v", dataOf(env))
	}
}

func TestFileMove(t *testing.T) {
	d := t.TempDir()
	a := writeIn(t, d, "a.txt", "a")
	b := writeIn(t, d, "b.txt", "b")
	code, env := runFailure(t, []string{"file", "move", a, b, "-o", "json"})
	if code != 8 || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Fatalf("onto a file: exit %d %v", code, env)
	}
	if got, _ := os.ReadFile(b); string(got) != "b" {
		t.Fatal("b was replaced")
	}
	c := filepath.Join(d, "c.txt")
	if code, _ := runFailure(t, []string{"file", "move", a, c, "--dry-run", "-o", "json"}); code != 0 {
		t.Fatalf("dry run exit %d", code)
	}
	if _, err := os.Stat(c); !os.IsNotExist(err) {
		t.Fatal("a dry run moved the file")
	}
	if code, env := runFailure(t, []string{"file", "move", a, c, "-o", "json"}); code != 0 || env["command"] != "file.move" {
		t.Fatalf("move: exit %d %v", code, env)
	}
	if got, _ := os.ReadFile(c); string(got) != "a" {
		t.Fatal("c does not hold a")
	}
	if code, env := runFailure(t, []string{"file", "move", a, filepath.Join(d, "x"), "-o", "json"}); code != 3 || errOf(env)["code"] != "INPUT_NOT_FOUND" {
		t.Fatalf("gone: exit %d %v", code, env)
	}
}

// A move to a folder that does not exist, or of a folder into itself, says
// so in plain words, also in a dry run, and does not blame write access.
func TestFileMoveSaysWhyItCannot(t *testing.T) {
	dir := t.TempDir()
	f := writeIn(t, dir, "f.txt", "x")
	d := filepath.Join(dir, "d")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		from, to, want string
	}{
		{f, filepath.Join(dir, "nodir", "f.txt"), "does not exist"},
		{d, filepath.Join(d, "sub"), "into itself"},
	}
	for _, c := range cases {
		for _, dry := range []bool{false, true} {
			args := []string{"file", "move", c.from, c.to, "-o", "json"}
			if dry {
				args = append(args, "--dry-run")
			}
			code, env := runFailure(t, args)
			e := errOf(env)
			msg, _ := e["message"].(string)
			hint, _ := e["hint"].(string)
			if code != 1 || !strings.Contains(msg, c.want) || strings.Contains(hint, "may write") {
				t.Errorf("%s -> %s (dry run %v): exit %d, error %v; want WRITE_FAILED saying %q", c.from, c.to, dry, code, e, c.want)
			}
		}
	}
}
