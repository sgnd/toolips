package confx

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// useTempConfig points os.UserConfigDir at a new folder, never the real one.
func useTempConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	t.Setenv("AppData", filepath.Join(dir, "appdata"))
	got, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, dir) {
		t.Fatalf("Dir() = %s, not inside the test folder %s", got, dir)
	}
	return got
}

func TestCheckName(t *testing.T) {
	for _, ok := range []string{"a", "shrink-photos", "x_1", strings.Repeat("a", MaxName)} {
		if err := CheckName(ok); err != nil {
			t.Errorf("CheckName(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "../x", "a/b", `a\b`, ".hidden", "-flag", "Upper", "a b", "é", "a.json", strings.Repeat("a", MaxName+1), "con\x00"} {
		if err := CheckName(bad); err == nil {
			t.Errorf("CheckName(%q) took it", bad)
		}
	}
}

func TestParseSnippet(t *testing.T) {
	good := `{"version":1,"description":"shrink","steps":[["image","compress"],["file","hash"]]}`
	s, err := ParseSnippet([]byte(good))
	if err != nil || len(s.Steps) != 2 || s.Steps[1][1] != "hash" || s.Description != "shrink" {
		t.Fatalf("ParseSnippet = %+v, %v", s, err)
	}
	for name, in := range map[string]string{
		"not json":       `{`,
		"other version":  `{"version":2,"steps":[["list"]]}`,
		"no version":     `{"steps":[["list"]]}`,
		"unknown field":  `{"version":1,"steps":[["list"]],"shell":"rm -rf /"}`,
		"name field":     `{"version":1,"name":"x","steps":[["list"]]}`,
		"no steps":       `{"version":1,"steps":[]}`,
		"empty step":     `{"version":1,"steps":[[]]}`,
		"empty arg":      `{"version":1,"steps":[["list",""]]}`,
		"control":        `{"version":1,"steps":[["text","encode","a\u001b[2J"]]}`,
		"two values":     `{"version":1,"steps":[["list"]]} {}`,
		"string steps":   `{"version":1,"steps":"image compress"}`,
		"too many steps": `{"version":1,"steps":[` + strings.Repeat(`["list"],`, MaxSteps) + `["list"]]}`,
		"too large":      `{"version":1,"description":"` + strings.Repeat("a", MaxFile) + `","steps":[["list"]]}`,
	} {
		if _, err := ParseSnippet([]byte(in)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func TestParseSettings(t *testing.T) {
	s, err := ParseSettings([]byte(`{"version":1,"settings":{"output":"json","pretty":"true"}}`))
	if err != nil || s.Settings["output"] != "json" {
		t.Fatalf("ParseSettings = %+v, %v", s, err)
	}
	for name, in := range map[string]string{
		"unknown key":   `{"version":1,"settings":{"yes":"true"}}`,
		"bad value":     `{"version":1,"settings":{"output":"xml"}}`,
		"other version": `{"version":3,"settings":{}}`,
		"unknown field": `{"version":1,"settings":{},"extra":1}`,
	} {
		if _, err := ParseSettings([]byte(in)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	// --yes and --dry-run are never settings.
	for _, k := range []string{"yes", "dry-run", "overwrite"} {
		if err := CheckSetting(k, "true"); err == nil {
			t.Errorf("%s is taken as a setting", k)
		}
	}
}

// A snippet is saved with owner-only modes, read back, renamed without
// replacing another, and removed.
func TestSnippetFiles(t *testing.T) {
	dir := useTempConfig(t)
	s := &Snippet{Name: "shrink", Description: "make photos small", Steps: [][]string{{"image", "compress"}}}
	if err := SaveSnippet(s); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "snippets", "shrink.json")
	raw, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("file %s: %s %v", p, raw, err)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]fs.FileMode{p: 0o600, filepath.Dir(p): 0o700, dir: 0o700} {
			st, err := os.Stat(path)
			if err != nil || st.Mode().Perm() != want {
				t.Errorf("%s: mode %v, want %v (%v)", path, st.Mode().Perm(), want, err)
			}
		}
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Errorf("the folder holds more than the snippet: %v", ents)
	}
	got, err := LoadSnippet("shrink")
	if err != nil || got.Name != "shrink" || got.Steps[0][1] != "compress" {
		t.Fatalf("LoadSnippet = %+v, %v", got, err)
	}
	if err := SaveSnippet(&Snippet{Name: "other", Steps: [][]string{{"list"}}}); err != nil {
		t.Fatal(err)
	}
	if err := RenameSnippet("shrink", "other"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("rename onto a saved name: %v", err)
	}
	if err := RenameSnippet("shrink", "small"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSnippet("shrink"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old name is still there: %v", err)
	}
	list, bad, err := ListSnippets()
	if err != nil || len(list) != 2 || len(bad) != 0 {
		t.Errorf("ListSnippets = %d, %v, %v", len(list), bad, err)
	}
	if err := RemoveSnippet("small"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveSnippet("small"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second remove: %v", err)
	}
	if err := RemoveSnippet("../config"); err == nil {
		t.Error("a name with a path separator was taken")
	}
}

// A bad file is listed by name with its error, and hides no good one.
func TestListSnippetsKeepsGoingPastABadFile(t *testing.T) {
	dir := useTempConfig(t)
	if err := SaveSnippet(&Snippet{Name: "good", Steps: [][]string{{"list"}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "snippets", "bad.json"), []byte(`{"version":9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	list, bad, err := ListSnippets()
	if err != nil || len(list) != 1 || list[0].Name != "good" || !errors.Is(bad["bad"], ErrInvalid) {
		t.Errorf("ListSnippets = %v, %v, %v", list, bad, err)
	}
}

// A link in the snippet folder is not followed.
func TestReadFileRefusesALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	dir := useTempConfig(t)
	target := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"steps":[["list"]]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "snippets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "snippets", "link.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSnippet("link"); !errors.Is(err, ErrInvalid) {
		t.Errorf("LoadSnippet through a link: %v", err)
	}
}

func TestSettingsFile(t *testing.T) {
	useTempConfig(t)
	s, err := LoadSettings()
	if err != nil || len(s.Settings) != 0 {
		t.Fatalf("no file: %+v, %v", s, err)
	}
	s.Settings["pretty"] = "true"
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	s, err = LoadSettings()
	if err != nil || s.Settings["pretty"] != "true" {
		t.Fatalf("LoadSettings = %+v, %v", s, err)
	}
}

func TestCheckNameDigitEdges(t *testing.T) {
	for _, ok := range []string{"0", "9", "a0", "z9"} {
		if err := CheckName(ok); err != nil {
			t.Errorf("CheckName(%q) = %v", ok, err)
		}
	}
}

// snippetJSON is a snippet file of one description and the given steps.
func snippetJSON(t *testing.T, desc string, steps [][]string) []byte {
	t.Helper()
	b, err := Marshal(Snippet{Version: Version, Description: desc, Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseSnippetLimitsAreInclusive(t *testing.T) {
	many := make([][]string, MaxSteps)
	for i := range many {
		many[i] = []string{"list"}
	}
	wide := make([]string, MaxArgs)
	for i := range wide {
		wide[i] = "x"
	}
	for name, in := range map[string][]byte{
		"description at the limit": snippetJSON(t, strings.Repeat("d", MaxDescription), [][]string{{"list"}}),
		"steps at the limit":       snippetJSON(t, "", many),
		"arguments at the limit":   snippetJSON(t, "", [][]string{wide}),
		"argument at the limit":    snippetJSON(t, "", [][]string{{strings.Repeat("a", MaxArg)}}),
		"no-break space":           snippetJSON(t, "", [][]string{{"a\u00a0b"}}),
	} {
		if _, err := ParseSnippet(in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, in := range map[string][]byte{
		"description over": snippetJSON(t, strings.Repeat("d", MaxDescription+1), [][]string{{"list"}}),
		"arguments over":   snippetJSON(t, "", [][]string{append(wide, "x")}),
		"argument over":    snippetJSON(t, "", [][]string{{strings.Repeat("a", MaxArg+1)}}),
		"C1 control 0x80":  snippetJSON(t, "", [][]string{{"a\u0080"}}),
		"C1 control 0x85":  snippetJSON(t, "", [][]string{{"a\u0085"}}),
		"C1 control 0x9f":  snippetJSON(t, "", [][]string{{"a\u009f"}}),
		"delete":           snippetJSON(t, "", [][]string{{"a\u007f"}}),
	} {
		if _, err := ParseSnippet(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func TestParseSnippetNamesTheStep(t *testing.T) {
	for in, want := range map[string]string{
		`{"version":1,"steps":[[]]}`:                   "step 1 has 0 arguments; a step has 1 to 100",
		`{"version":1,"steps":[["list"],[]]}`:          "step 2 has 0 arguments",
		`{"version":1,"steps":[["list",""]]}`:          "step 1 has an argument that is empty, over 4096 bytes",
		`{"version":1,"steps":[["list"],["list",""]]}`: "step 2 has an argument",
	} {
		_, err := ParseSnippet([]byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseSnippet(%s) = %v, want %q", in, err, want)
		}
	}
}

// fileOf is a JSON file of exactly n bytes: a snippet padded with spaces.
func fileOf(t *testing.T, n int) []byte {
	t.Helper()
	b := []byte(`{"version":1,"steps":[["list"]]}`)
	return append(b, bytes.Repeat([]byte(" "), n-len(b))...)
}

func TestFileSizeLimitIsInclusive(t *testing.T) {
	if _, err := ParseSnippet(fileOf(t, MaxFile)); err != nil {
		t.Errorf("a file of MaxFile bytes: %v", err)
	}
	if _, err := ParseSnippet(fileOf(t, MaxFile+1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("a file of MaxFile+1 bytes: %v, want ErrInvalid", err)
	}
	// A JSON string marshals to its text, two quotes and a line break.
	if b, err := Marshal(strings.Repeat("a", MaxFile-3)); err != nil || len(b) != MaxFile {
		t.Errorf("Marshal at the limit = %d bytes, %v", len(b), err)
	}
	if _, err := Marshal(strings.Repeat("a", MaxFile-2)); !errors.Is(err, ErrInvalid) {
		t.Errorf("Marshal over the limit: %v, want ErrInvalid", err)
	}
	dir := t.TempDir()
	at := filepath.Join(dir, "at.json")
	over := filepath.Join(dir, "over.json")
	if err := os.WriteFile(at, fileOf(t, MaxFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(over, fileOf(t, MaxFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := ReadFile(at); err != nil || len(b) != MaxFile {
		t.Errorf("ReadFile at the limit = %d bytes, %v; want %d", len(b), err, MaxFile)
	}
	if _, err := ReadFile(over); !errors.Is(err, ErrInvalid) {
		t.Errorf("ReadFile over the limit: %v, want ErrInvalid", err)
	}
}
