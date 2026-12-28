package confx

import (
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
