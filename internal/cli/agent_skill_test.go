package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/skills"
)

// asCaller sets who the tests say called toolips, for the length of a test.
func asCaller(t *testing.T, agent bool) {
	t.Helper()
	old := callerIsAgent
	callerIsAgent = func() bool { return agent }
	t.Cleanup(func() { callerIsAgent = old })
}

func skillPaths(base string) []string {
	return []string{
		filepath.Join(base, ".claude", "skills", "toolips", "SKILL.md"),
		filepath.Join(base, ".agents", "skills", "toolips", "SKILL.md"),
	}
}

func installActions(t *testing.T, env map[string]any) []string {
	t.Helper()
	data, _ := env["data"].(map[string]any)
	files, _ := data["files"].([]any)
	var got []string
	for _, f := range files {
		m := f.(map[string]any)
		got = append(got, m["action"].(string))
	}
	return got
}

func TestSkillInstallHome(t *testing.T) {
	asCaller(t, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	code, env := runFailure(t, []string{"agent", "skill", "install", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	if got := installActions(t, env); strings.Join(got, ",") != "created,created" {
		t.Fatalf("actions = %v", got)
	}
	for _, p := range skillPaths(home) {
		b, err := os.ReadFile(p)
		if err != nil || string(b) != skills.Toolips {
			t.Errorf("%s: err %v, content differs from the embedded skill", p, err)
		}
	}

	_, env = runFailure(t, []string{"agent", "skill", "install", "-o", "json"})
	if got := installActions(t, env); strings.Join(got, ",") != "unchanged,unchanged" {
		t.Errorf("second run actions = %v", got)
	}
}

func TestSkillInstallKeepsOldCopy(t *testing.T) {
	asCaller(t, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p := skillPaths(home)[0]
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("my own notes"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, env := runFailure(t, []string{"agent", "skill", "install", "-o", "json"})
	if got := installActions(t, env); strings.Join(got, ",") != "updated,created" {
		t.Fatalf("actions = %v", got)
	}
	if b, err := os.ReadFile(p + ".bak"); err != nil || string(b) != "my own notes" {
		t.Errorf("backup: %v %q", err, b)
	}
	if b, _ := os.ReadFile(p); string(b) != skills.Toolips {
		t.Error("skill not written over the old copy")
	}
}

func TestSkillInstallDryRunWritesNothing(t *testing.T) {
	asCaller(t, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	code, env := runFailure(t, []string{"agent", "skill", "install", "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := installActions(t, env); strings.Join(got, ",") != "created,created" {
		t.Errorf("plan = %v", got)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("dry run wrote %d entries", len(entries))
	}
}

func TestSkillInstallProject(t *testing.T) {
	asCaller(t, true) // an agent may use --project
	home, proj := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(proj)
	if code, env := runFailure(t, []string{"agent", "skill", "install", "--project", "-o", "json"}); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	for _, p := range skillPaths(proj) {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("project install missing %s", p)
		}
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Error("--project wrote into the home folder")
	}
}

func TestSkillInstallProjectRefusesLink(t *testing.T) {
	asCaller(t, false)
	proj, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(proj, ".claude")); err != nil {
		t.Skip("no symlinks here")
	}
	t.Chdir(proj)
	code, env := runFailure(t, []string{"agent", "skill", "install", "--project", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code == 0 || e["code"] != "WRITE_FAILED" {
		t.Fatalf("exit %d, error %v", code, e)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Error("wrote through the link")
	}
}

// An agent may not install for the whole computer: NEEDS_PERSON, exit 6,
// and nothing is written. A dry run goes through and says a person is needed.
func TestSkillInstallHomeNeedsAPersonForAnAgent(t *testing.T) {
	asCaller(t, true)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	code, env := runFailure(t, []string{"agent", "skill", "install", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != 6 || e["code"] != "NEEDS_PERSON" || e["hint"] == "" {
		t.Fatalf("exit %d, error %v", code, e)
	}
	// The person runs the same command; --project is what the agent may
	// run itself.
	hint, _ := e["hint"].(string)
	person := "ask the user to run `toolips agent skill install -o json` themselves"
	agent := "`toolips agent skill install -o json --project`"
	if !strings.Contains(hint, person) || !strings.Contains(hint, agent) || strings.Index(hint, agent) < strings.Index(hint, person) {
		t.Errorf("hint %q, want %q, then %s for the agent", hint, person, agent)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Error("an agent wrote into the home folder")
	}
	// --yes does not make an agent a person.
	if code, _ := runFailure(t, []string{"agent", "skill", "install", "--yes", "-o", "json"}); code != 6 {
		t.Errorf("--yes: exit %d, want 6", code)
	}
	code, env = runFailure(t, []string{"agent", "skill", "install", "--dry-run", "-o", "json"})
	meta, _ := env["meta"].(map[string]any)
	need, _ := meta["would_need"].([]any)
	if code != 0 || len(need) != 1 || need[0] != "a person" {
		t.Errorf("dry run: exit %d, meta %v", code, meta)
	}
}

// noLinksUnder refuses a path that is not under base: base's own parent,
// and a file beside base.
func TestNoLinksUnderRefusesPathsOutside(t *testing.T) {
	base := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(base, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Dir(base), filepath.Join(filepath.Dir(base), "other", "SKILL.md")} {
		if err := noLinksUnder(base, []string{p}); err == nil || !strings.Contains(err.Error(), "is not in") {
			t.Errorf("noLinksUnder(%q): got %v, want it refused as not in the project", p, err)
		}
	}
	if err := noLinksUnder(base, []string{filepath.Join(base, ".claude", "SKILL.md")}); err != nil {
		t.Errorf("a path in the project: %v", err)
	}
}
