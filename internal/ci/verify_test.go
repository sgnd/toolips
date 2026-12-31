package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// runVerifyStep runs a step of verify-release.yml for the tag v1.10.0 with
// the shell options GitHub uses and the given stand-in programs, each a
// shell script, in front of the PATH; one named go-bin/NAME is in that folder
// of RUNNER_TEMP instead. It returns the output and whether the step failed.
func runVerifyStep(t *testing.T, step string, programs map[string]string) (string, bool) {
	t.Helper()
	skipWithoutShell(t)
	bin, tmp := t.TempDir(), t.TempDir()
	for _, dir := range []string{"fresh-bin", "go-bin"} {
		if err := os.Mkdir(filepath.Join(tmp, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range programs {
		dir := bin
		if strings.HasPrefix(name, "go-bin/") {
			dir = tmp
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "-e", "-c", stepScript(t, "verify-release.yml", step))
	cmd.Dir = tmp
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TAG=v1.10.0", "GH_REPO=sgnd/toolips", "RUNNER_TEMP="+tmp)
	b, err := cmd.CombinedOutput()
	return string(b), err != nil
}

// fakeInstaller is a curl that prints an install.sh. That one writes a
// toolips of the version asked for, or of the version in says.
func fakeInstaller(says string) string {
	if says == "" {
		says = "$TOOLIPS_VERSION"
	}
	return "cat <<'EOF'\n" +
		"printf '#!/bin/sh\\necho \"toolips %s (go1 linux/amd64)\"\\n' \"" + says + "\" >\"$TOOLIPS_INSTALL_DIR/toolips\"\n" +
		"chmod +x \"$TOOLIPS_INSTALL_DIR/toolips\"\n" +
		"EOF"
}

// The rollback check installs the highest published release below the tag,
// by version and not by text or date, and fails when there is none, when
// the releases cannot be read, or when another version runs afterwards.
func TestVerifyGoesBackToTheReleaseBefore(t *testing.T) {
	for _, c := range []struct {
		name, gh, says string
		failed         bool
		want           string
	}{
		{"by version", "printf 'v1.11.0\\nv1.10.0\\nv1.2.0\\nv1.9.1\\nv1.9.0\\n'", "", false, "went back from v1.10.0 to v1.9.1"},
		{"other tags do not count", "printf 'v1.10.0\\nv1.9.5-rc.1\\nnightly\\nv1.8.0\\n'", "", false, "went back from v1.10.0 to v1.8.0"},
		{"no release before", "printf 'v1.11.0\\nv1.10.0\\n'", "", true, "no published release before v1.10.0"},
		{"releases cannot be read", "echo 'no answer' >&2; exit 1", "", true, "no answer"},
		{"another version runs", "printf 'v1.10.0\\nv1.9.0\\n'", "v1.10.0", true, "toolips version says: toolips v1.10.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, failed := runVerifyStep(t, "Go back to the release before", map[string]string{"gh": c.gh, "curl": fakeInstaller(c.says)})
			if failed != c.failed || !strings.Contains(out, c.want) {
				t.Errorf("failed %v, want %v with %q:\n%s", failed, c.failed, c.want, out)
			}
		})
	}
}

// go install is tried five times, a minute apart, for the tag; the version
// line of its binary must name the tag, which a binary with no version
// ("dev") does not.
func TestVerifyChecksTheGoInstallBinary(t *testing.T) {
	const install = "Install with go install"
	fakes := map[string]string{
		"go":    `[ "$*" = "install github.com/sgnd/toolips/cmd/toolips@v1.10.0" ] && [ -n "$GOBIN" ] && echo "asked"; exit 1`,
		"sleep": `echo "slept $1"`,
	}
	out, failed := runVerifyStep(t, install, fakes)
	if !failed || strings.Count(out, "asked") != 5 || strings.Count(out, "slept 60") != 4 {
		t.Errorf("a go install that never works: failed %v:\n%s", failed, out)
	}
	fakes["go"] = "echo asked"
	if out, failed := runVerifyStep(t, install, fakes); failed || strings.Count(out, "asked") != 1 {
		t.Errorf("a go install that works: failed %v:\n%s", failed, out)
	}
	for line, want := range map[string]bool{
		"toolips v1.10.0 (go1.27.5 linux/amd64)": false,
		"toolips dev (go1.27.5 linux/amd64)":     true,
		"toolips v1.9.0 (go1.27.5 linux/amd64)":  true,
	} {
		out, failed := runVerifyStep(t, "The binary of go install names the tag", map[string]string{"go-bin/toolips": "echo '" + line + "'"})
		if failed != want {
			t.Errorf("%q: failed %v, want %v:\n%s", line, failed, want, out)
		}
	}
}

// The Scoop installer that the Windows job runs is one fixed commit, not
// whatever its site serves that day.
func TestVerifyPinsTheScoopInstaller(t *testing.T) {
	step := stepScript(t, "verify-release.yml", "Install Scoop")
	if !regexp.MustCompile(`-Uri https://raw\.githubusercontent\.com/ScoopInstaller/Install/[0-9a-f]{40}/install\.ps1 `).MatchString(step) {
		t.Errorf("the Scoop installer is not fetched at a commit:\n%s", step)
	}
}
