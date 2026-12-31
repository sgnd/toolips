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

// The CI step runs the check on a pull request that changes a version line,
// against the newest version of the changelog, so a line that was forgotten
// fails too. Other changes to the three files pass without it.
func TestReleaseLinesStep(t *testing.T) {
	skipWithoutShell(t)
	const (
		oldLog  = "## v1.2.0 - 2026-12-26"
		newLog  = "## v1.3.0 - 2026-12-31\n\n- x\n\n" + oldLog
		oldPlan = "As of v1.2.0. x"
		newPlan = "As of v1.3.0. x"
	)
	for _, c := range []struct {
		name, newest, changelog, plan string
		failed                        bool
		want                          string
	}{
		{"all three", "v1.3.0", newLog, newPlan, false, "v1.3.0 is ready to tag"},
		{"no version line", "v1.2.0", "## Unreleased\n\n- y\n\n" + oldLog, oldPlan, false, "no version line changed"},
		{"changelog only", "v1.2.0", newLog, oldPlan, true, "install.sh NEWEST is v1.2.0, not v1.3.0"},
		{"install.sh only", "v1.3.0", oldLog, oldPlan, true, "install.sh NEWEST is v1.3.0, not v1.2.0"},
		{"plan only", "v1.2.0", oldLog, newPlan, true, "docs/plan.md"},
		{"no version left in the changelog", "v1.3.0", "## Unreleased", newPlan, true, "give the version to tag"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := pretagRepo(t, "v1.2.0", oldLog, oldPlan)
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
				cmd.Dir = root
				if b, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, b)
				}
			}
			git("init", "-q")
			git("add", ".")
			git("commit", "-q", "-m", "base")
			next := pretagRepo(t, c.newest, c.changelog, c.plan)
			for _, f := range []string{"install.sh", "CHANGELOG.md", filepath.Join("docs", "plan.md")} {
				b, err := os.ReadFile(filepath.Join(next, f))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, f), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			git("commit", "-q", "-a", "-m", "change")
			cmd := exec.Command("bash", "-e", "-c", stepScript(t, "ci.yml", "Check the release lines"))
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "RUNNER_TEMP="+t.TempDir())
			b, err := cmd.CombinedOutput()
			if (err != nil) != c.failed || !strings.Contains(string(b), c.want) {
				t.Errorf("error %v, want a failure %v with %q:\n%s", err, c.failed, c.want, b)
			}
		})
	}
}
