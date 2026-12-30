package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// formula runs scripts/homebrew-formula.sh with tag and a checksums.txt
// that holds text.
func formula(t *testing.T, tag, text string) (string, error) {
	t.Helper()
	skipWithoutShell(t)
	f := filepath.Join(t.TempDir(), "checksums.txt")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("sh", script("homebrew-formula.sh"), tag, f).CombinedOutput()
	return string(b), err
}

// The formula names each macOS and Linux archive of the tag with the
// SHA-256 that checksums.txt gives it, and nothing else.
func TestTheFormulaTakesEachSumFromChecksums(t *testing.T) {
	out, err := formula(t, "v1.2.3", scoopSums)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	base := `url "https://github.com/sgnd/toolips/releases/download/v1.2.3/`
	for _, want := range []string{
		base + `toolips_darwin_arm64.tar.gz"` + "\n      sha256 \"" + strings.Repeat("2", 64) + `"`,
		base + `toolips_darwin_amd64.tar.gz"` + "\n      sha256 \"" + strings.Repeat("1", 64) + `"`,
		base + `toolips_linux_arm64.tar.gz"` + "\n      sha256 \"" + strings.Repeat("4", 64) + `"`,
		base + `toolips_linux_amd64.tar.gz"` + "\n      sha256 \"" + strings.Repeat("3", 64) + `"`,
		`class Toolips < Formula`,
		`bin.install "toolips"`,
		`assert_match "v#{version}", shell_output("#{bin}/toolips version")`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the formula lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "sha256 \""); n != 4 {
		t.Errorf("%d sha256 lines, want 4", n)
	}
}

// A tag that is not vX.Y.Z, or a checksums.txt without one good sum for
// each of the four archives, writes no formula. An archive named twice has
// no single sum.
func TestTheFormulaRefusesABadTagOrAMissingSum(t *testing.T) {
	for _, tag := range []string{"v1.2.3;rm", `v1.2.3"`, "v1.2.3\nv1.2.4"} {
		if out, err := formula(t, tag, scoopSums); err == nil || strings.Contains(out, "class Toolips") {
			t.Errorf("the tag %q gave a formula:\n%s", tag, out)
		}
	}
	for name, text := range map[string]string{
		"a missing sum":                    strings.Replace(scoopSums, "toolips_linux_arm64.tar.gz", "other.tar.gz", 1),
		"a sum not hex":                    strings.Replace(scoopSums, strings.Repeat("4", 64), strings.Repeat("4", 63)+"z", 1),
		"a sum that is short":              strings.Replace(scoopSums, strings.Repeat("3", 64), "333", 1),
		"a sum of 65 hex characters":       strings.Replace(scoopSums, strings.Repeat("4", 64), strings.Repeat("4", 65), 1),
		"an upper-case sum":                strings.Replace(scoopSums, strings.Repeat("4", 64), strings.Repeat("4", 63)+"A", 1),
		"an archive named twice":           scoopSums + strings.Repeat("8", 64) + "  toolips_linux_arm64.tar.gz\n",
		"an archive named twice, same sum": scoopSums + strings.Repeat("4", 64) + "  toolips_linux_arm64.tar.gz\n",
	} {
		if text == scoopSums {
			t.Fatalf("%s: the case changed nothing", name)
		}
		if out, err := formula(t, "v1.2.3", text); err == nil || strings.Contains(out, "class Toolips") {
			t.Errorf("%s gave a formula:\n%s", name, out)
		}
	}
}

// tapCheck writes text to Formula/<name>.rb and runs the tap's check on it.
func tapCheck(t *testing.T, name, text string) (string, error) {
	t.Helper()
	skipWithoutShell(t)
	if _, err := exec.LookPath("ruby"); err != nil {
		t.Skip("no ruby")
	}
	dir := filepath.Join(t.TempDir(), "Formula")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, name+".rb")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("sh", script("homebrew-tap-check.sh"), f).CombinedOutput()
	return string(b), err
}

// The formula the script writes passes the tap's check, and the check
// refuses a formula that is not Ruby, names another url, or lacks a sum.
func TestTheTapCheck(t *testing.T) {
	good, err := formula(t, "v1.2.3", scoopSums)
	if err != nil {
		t.Fatalf("%v: %s", err, good)
	}
	if out, err := tapCheck(t, "toolips", good); err != nil {
		t.Errorf("the written formula fails the tap check: %v: %s", err, out)
	}
	for name, c := range map[string]struct{ file, text string }{
		"another tool's name": {"cuwan", good},
		"not Ruby":            {"toolips", strings.Replace(good, "  end\nend\n", "  end\n", 1)},
		"a url elsewhere":     {"toolips", strings.Replace(good, "https://github.com/sgnd/toolips/releases/download/v1.2.3/toolips_linux_amd64", "https://example.com/toolips_linux_amd64", 1)},
		"a url to a branch":   {"toolips", strings.Replace(good, "download/v1.2.3/toolips_darwin_arm64", "download/main/toolips_darwin_arm64", 1)},
		"a missing sum":       {"toolips", strings.Replace(good, "      sha256 \""+strings.Repeat("4", 64)+"\"\n", "", 1)},
		"an upper-case sum":   {"toolips", strings.Replace(good, strings.Repeat("1", 64), strings.Repeat("1", 63)+"A", 1)},
	} {
		if c.text == good && c.file == "toolips" {
			t.Fatalf("%s: the case changed nothing", name)
		}
		if out, err := tapCheck(t, c.file, c.text); err == nil {
			t.Errorf("%s passed the tap check: %s", name, out)
		}
	}
}

// tapRun is one run of the Homebrew step: the ruby the tap check uses,
// how many clones and pushes fail before one works, whether a tap folder
// from an earlier try is already there, whether the tap already holds the
// formula, whether the deploy key secret is unset, and the tags git knows
// (none means only v1.2.3, the tag of the run).
type tapRun struct {
	ruby                  string
	cloneFails, pushFails int
	stale, current, noKey bool
	tags                  string
}

// runHomebrewStep runs the step "Update the Homebrew formula" with the
// shell options GitHub uses, a fake git that, like the real one, refuses
// to clone into a folder that exists, and fake ssh, sleep and ruby.
func runHomebrewStep(t *testing.T, c tapRun) stepResult {
	t.Helper()
	skipWithoutShell(t)
	work, bin, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Symlink(filepath.Dir(script("x")), filepath.Join(work, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "dist"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "dist", "checksums.txt"), []byte(scoopSums), 0o600); err != nil {
		t.Fatal(err)
	}
	if c.stale {
		if err := os.MkdirAll(filepath.Join(tmp, "tap", "Formula"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tags := c.tags
	if tags == "" {
		tags = "v1.2.3\n"
	}
	tagFile := filepath.Join(bin, "tags.txt")
	if err := os.WriteFile(tagFile, []byte(tags), 0o600); err != nil {
		t.Fatal(err)
	}
	log, sleeps := filepath.Join(bin, "git.log"), filepath.Join(bin, "sleep.log")
	diff := "exit 1" // diff --cached --quiet: the formula changed
	if c.current {
		diff = "exit 0"
	}
	// git tag --list prints the tags sorted like --sort=-v:refname; the
	// tag lookup is not logged, so the log holds only the tap's commands
	fakeGit := "#!/bin/sh\n" +
		"[ \"$1\" = tag ] && { sort -r -V \"" + tagFile + "\"; exit 0; }\n" +
		"echo \"$*\" >>" + log + "\n" +
		"count() { n=$(( $(cat \"" + bin + "/$1\" 2>/dev/null || echo 0) + 1 )); echo $n >\"" + bin + "/$1\"; echo $n; }\n" +
		"[ \"$1\" = -C ] && shift 2\n" +
		"case \"$1\" in\n" +
		"clone) [ -e \"$5\" ] && { echo \"fatal: destination path '$5' already exists\" >&2; exit 128; }\n" +
		"  [ \"$(count clones)\" -le " + strconv.Itoa(c.cloneFails) + " ] && { echo 'fatal: could not read from remote' >&2; exit 128; }\n" +
		"  mkdir -p \"$5\" ;;\n" +
		"diff) " + diff + " ;;\n" +
		"push) [ \"$(count pushes)\" -le " + strconv.Itoa(c.pushFails) + " ] && exit 1 ;;\n" +
		"esac\nexit 0\n"
	for name, text := range map[string]string{
		"git":   fakeGit,
		"ruby":  c.ruby,
		"ssh":   "#!/bin/sh\nexit 1\n",
		"sleep": "#!/bin/sh\necho \"$1\" >>" + sleeps + "\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", stepScript(t, "release.yml", "Update the Homebrew formula"))
	cmd.Dir = work
	key := "made-up"
	if c.noKey {
		key = "" // GitHub passes an unset secret as an empty string
	}
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_REF_NAME=v1.2.3", "RUNNER_TEMP="+tmp, "DEPLOY_KEY="+key)
	b, err := cmd.CombinedOutput()
	g, _ := os.ReadFile(log)
	s, _ := os.ReadFile(sleeps)
	if _, statErr := os.Stat(filepath.Join(tmp, "tap-key")); statErr == nil {
		t.Errorf("the step left the deploy key on disk: %s", b)
	}
	return stepResult{git: string(g), sleeps: string(s), out: string(b), failed: err != nil}
}

const rubyPasses = "#!/bin/sh\nexit 0\n"

// The release step pushes the formula only after it passes the tap's
// check: a formula the check refuses is never committed or pushed.
func TestTheFormulaIsCheckedBeforeThePush(t *testing.T) {
	r := runHomebrewStep(t, tapRun{ruby: rubyPasses})
	if r.failed || strings.Count(r.git, "push origin HEAD:main") != 1 {
		t.Errorf("a formula that passes the check was not pushed once (failed %v):\n%s\n%s", r.failed, r.git, r.out)
	}
	if !strings.Contains(r.git, "clone --depth 1 git@github.com:sgnd/homebrew-tap.git") || !strings.Contains(r.git, "add Formula/toolips.rb") {
		t.Errorf("the step did not write Formula/toolips.rb in a clone of sgnd/homebrew-tap:\n%s", r.git)
	}
	r = runHomebrewStep(t, tapRun{ruby: "#!/bin/sh\necho 'syntax error' >&2\nexit 1\n"})
	if !r.failed {
		t.Error("the step went on after the tap check failed")
	}
	if strings.Contains(r.git, "push") || strings.Contains(r.git, "commit") {
		t.Errorf("a formula that fails the check was committed or pushed:\n%s", r.git)
	}
}

// A clone or a push that fails is tried again from a fresh clone, three
// tries in all, with a pause between two tries and none after the last;
// when the third fails too, the step fails and points to CONTRIBUTING.
func TestTheTapCloneAndPushAreTriedThreeTimes(t *testing.T) {
	for name, c := range map[string]struct {
		run            tapRun
		clones, pushes int
		sleeps         string
		failed         bool
	}{
		"push refused once":        {tapRun{ruby: rubyPasses, pushFails: 1}, 2, 2, "10\n", false},
		"push refused three times": {tapRun{ruby: rubyPasses, pushFails: 3}, 3, 3, "10\n20\n", true},
		"clone fails once":         {tapRun{ruby: rubyPasses, cloneFails: 1}, 2, 1, "10\n", false},
		"clone fails three times":  {tapRun{ruby: rubyPasses, cloneFails: 3}, 3, 0, "10\n20\n", true},
		"a stale tap folder":       {tapRun{ruby: rubyPasses, stale: true}, 1, 1, "", false},
	} {
		r := runHomebrewStep(t, c.run)
		if r.failed != c.failed {
			t.Errorf("%s: failed = %v, want %v:\n%s", name, r.failed, c.failed, r.out)
		}
		if n := strings.Count(r.git, "clone "); n != c.clones {
			t.Errorf("%s: clones = %d, want %d:\n%s", name, n, c.clones, r.git)
		}
		if n := strings.Count(r.git, "push origin HEAD:main"); n != c.pushes {
			t.Errorf("%s: pushes = %d, want %d:\n%s", name, n, c.pushes, r.git)
		}
		if r.sleeps != c.sleeps {
			t.Errorf("%s: sleeps %q, want %q", name, r.sleeps, c.sleeps)
		}
		if c.failed && !strings.Contains(r.out, `see CONTRIBUTING.md, "The Homebrew formula"`) {
			t.Errorf("%s: the error does not point to CONTRIBUTING:\n%s", name, r.out)
		}
	}
}

// A tap that already holds this formula gets no commit and no push.
func TestAFormulaAlreadyInTheTapIsNotPushed(t *testing.T) {
	r := runHomebrewStep(t, tapRun{ruby: rubyPasses, current: true})
	if r.failed || !strings.Contains(r.out, "the formula is already v1.2.3") {
		t.Errorf("the step failed or did not say the formula is current (failed %v):\n%s", r.failed, r.out)
	}
	if strings.Contains(r.git, "commit") || strings.Contains(r.git, "push") {
		t.Errorf("a formula already in the tap was committed or pushed:\n%s", r.git)
	}
}

// Only the highest vX.Y.Z tag writes the formula: a release below a higher
// tag passes without touching the tap. Other tags do not count.
func TestOnlyTheHighestVersionWritesTheFormula(t *testing.T) {
	r := runHomebrewStep(t, tapRun{ruby: rubyPasses, tags: "v1.2.3\nv1.10.0\n"})
	if r.failed || r.git != "" || !strings.Contains(r.out, "is not the highest version (v1.10.0)") {
		t.Errorf("a release below v1.10.0 touched the tap or failed (failed %v):\n%s\n%s", r.failed, r.git, r.out)
	}
	r = runHomebrewStep(t, tapRun{ruby: rubyPasses, tags: "v1.2.2\nv1.2.3\nv9.0.0-rc.1\nvnext\n"})
	if r.failed || !strings.Contains(r.git, "push origin HEAD:main") {
		t.Errorf("the highest vX.Y.Z tag did not write the formula (failed %v):\n%s\n%s", r.failed, r.git, r.out)
	}
}

// Until the secret HOMEBREW_TAP_DEPLOY_KEY exists, the step warns and
// passes without a clone, a commit or a push, so a release is not marked
// failed for a key nobody has made yet.
func TestTheHomebrewStepIsIdleWithoutItsKey(t *testing.T) {
	r := runHomebrewStep(t, tapRun{ruby: rubyPasses, noKey: true})
	if r.failed || !strings.Contains(r.out, "::warning::the secret HOMEBREW_TAP_DEPLOY_KEY is not set") {
		t.Errorf("without the key the step failed or gave no warning (failed %v):\n%s", r.failed, r.out)
	}
	if r.git != "" {
		t.Errorf("without the key the step ran git:\n%s", r.git)
	}
}

// The Homebrew step comes after the Scoop step and runs also when that
// step failed (only !cancelled()), so neither channel holds the other back,
// and it gets its own deploy key.
func TestTheHomebrewStepFollowsTheScoopStep(t *testing.T) {
	yml := releaseYML(t)
	scoop := strings.Index(yml, "- name: Update the Scoop manifest")
	brew := strings.Index(yml, "- name: Update the Homebrew formula")
	if scoop < 0 || brew < scoop {
		t.Fatalf("the Homebrew step is missing or before the Scoop step (%d, %d)", scoop, brew)
	}
	head := yml[brew:]
	head = head[:strings.Index(head, "run: |")]
	if !strings.Contains(head, "if: ${{ !cancelled() }}\n") || strings.Count(head, "if:") != 1 {
		t.Errorf("the Homebrew step does not run on a failed Scoop step:\n%s", head)
	}
	if !strings.Contains(head, "DEPLOY_KEY: ${{ secrets.HOMEBREW_TAP_DEPLOY_KEY }}") {
		t.Errorf("the Homebrew step lacks its deploy key:\n%s", head)
	}
}

// When the step gives up, CONTRIBUTING's recovery writes the formula where
// the tap reads it: Formula/toolips.rb in a clone of sgnd/homebrew-tap.
func TestTheRecoveryWritesTheTapsFormula(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "CONTRIBUTING.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "## The Homebrew formula")
	if i < 0 {
		t.Fatal("CONTRIBUTING.md has no section The Homebrew formula")
	}
	sec := s[i+3:]
	if j := strings.Index(sec, "\n## "); j >= 0 {
		sec = sec[:j]
	}
	sec = strings.Join(strings.Fields(sec), " ")
	if !strings.Contains(sec, "`scripts/homebrew-formula.sh vX.Y.Z checksums.txt >Formula/toolips.rb`") {
		t.Errorf("the recovery does not write Formula/toolips.rb:\n%s", sec)
	}
}

// The environment release takes only v* tags, so tap-key-check run from
// main is refused before it starts: the workflow and CONTRIBUTING name the
// run on a release tag.
func TestTheTapKeyCheckRunsOnATag(t *testing.T) {
	const want = "gh workflow run tap-key-check.yml --ref vX.Y.Z"
	for _, f := range [][]string{{".github", "workflows", "tap-key-check.yml"}, {"CONTRIBUTING.md"}} {
		b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, f...)...))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s does not say %q", filepath.Join(f...), want)
		}
	}
}
