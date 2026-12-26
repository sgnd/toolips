package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pretagRepo writes the three files pre-tag-check.sh reads into a temporary repository and returns its root.
func pretagRepo(t *testing.T, newest, changelog, plan string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src, err := os.ReadFile(script("pre-tag-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write("scripts/pre-tag-check.sh", string(src))
	write("install.sh", "#!/bin/sh\nNEWEST=\""+newest+"\"\n")
	write("CHANGELOG.md", "# Changelog\n\n"+changelog+"\n")
	write("docs/plan.md", "# Plan\n\n## Works today\n\n"+plan+"\n")
	return root
}

func runPretag(t *testing.T, root string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{filepath.Join(root, "scripts", "pre-tag-check.sh")}, args...)...)
	out, err := cmd.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), string(out)
	} else if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

func TestPreTagCheckPassesWhenTheReleaseStepsAreDone(t *testing.T) {
	skipWithoutShell(t)
	root := pretagRepo(t, "v1.2.0", "## v1.2.0 - 2026-12-26", "As of v1.2.0. More text.")
	if code, out := runPretag(t, root, "v1.2.0"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
}

func TestPreTagCheckRefusesEachMissingStep(t *testing.T) {
	skipWithoutShell(t)
	for _, c := range []struct{ name, newest, changelog, plan, want string }{
		{"NEWEST", "v1.1.0", "## v1.2.0 - 2026-12-26", "As of v1.2.0. x", "install.sh NEWEST is v1.1.0"},
		{"changelog", "v1.2.0", "## Unreleased", "As of v1.2.0. x", "CHANGELOG.md has no section"},
		{"plan", "v1.2.0", "## v1.2.0 - 2026-12-26", "As of v1.1.0. x", "docs/plan.md"},
	} {
		root := pretagRepo(t, c.newest, c.changelog, c.plan)
		code, out := runPretag(t, root, "v1.2.0")
		if code != 1 || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, output %q, want exit 1 naming %q", c.name, code, out, c.want)
		}
	}
}

func TestPreTagCheckWantsAVersion(t *testing.T) {
	skipWithoutShell(t)
	root := pretagRepo(t, "v1.2.0", "## v1.2.0 - 2026-12-26", "As of v1.2.0. x")
	for _, args := range [][]string{nil, {"1.2.0"}, {"latest"}} {
		if code, _ := runPretag(t, root, args...); code != 2 {
			t.Errorf("args %v: exit %d, want 2", args, code)
		}
	}
}

// The script on main must pass for the version that NEWEST names: the repository is always ready for the release
// it says is newest, so the check never refuses a tag that the release workflow would sign.
func TestPreTagCheckPassesForTheRepositorysNewest(t *testing.T) {
	skipWithoutShell(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	var newest string
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "NEWEST=\""); ok {
			newest = strings.TrimSuffix(v, "\"")
		}
	}
	if newest == "" {
		t.Fatal("install.sh has no NEWEST line")
	}
	out, err := exec.Command("sh", script("pre-tag-check.sh"), newest).CombinedOutput()
	if err != nil {
		t.Fatalf("pre-tag-check.sh %s: %v: %s", newest, err, out)
	}
}
