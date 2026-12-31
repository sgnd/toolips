package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeToolips writes a stand-in for toolips that writes "x" to the file
// after --to, as merge and compress do. With wrote false it writes nothing.
func fakeToolips(t *testing.T, wrote bool) string {
	t.Helper()
	body := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --to ]; then printf x >\"$2\"; fi; shift; done\n"
	if !wrote {
		body = "#!/bin/sh\nexit 0\n"
	}
	p := filepath.Join(t.TempDir(), "toolips")
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeBins makes a folder as `make bins` writes it, with one binary of
// size bytes for each platform.
func fakeBins(t *testing.T, size int64, platforms ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, p := range platforms {
		exe := "toolips"
		if strings.HasPrefix(p, "windows_") {
			exe = "toolips.exe"
		}
		if err := os.MkdirAll(filepath.Join(dir, "toolips_"+p), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "toolips_"+p, exe))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	return dir
}

// measure runs scripts/measure.sh and returns its exit code, stdout and
// stderr. The start budget is out of reach unless env sets it, so a busy
// computer fails no test about another budget.
func measure(t *testing.T, bin, bins string, env ...string) (int, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	for _, tool := range []string{"python3", "/usr/bin/time"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is missing", tool)
		}
	}
	cmd := exec.Command("sh", filepath.Join("..", "..", "scripts", "measure.sh"), bin, bins)
	cmd.Env = append(append(os.Environ(), "MAX_START_MS=60000"), env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, stdout.String(), stderr.String()
}

const mib = 1 << 20

// A binary at its budget passes and one byte over fails; so does a peak
// memory over its budget, a platform with no budget, and a run that wrote
// nothing.
func TestMeasureHoldsTheBudgets(t *testing.T) {
	ok := fakeToolips(t, true)
	cases := []struct {
		name    string
		bin     string
		bins    string
		env     []string
		code    int
		message string
	}{
		{"size at the budget", ok, fakeBins(t, mib, "linux_amd64"), []string{"MAX_SIZE_MB=1"}, 0, ""},
		{"size one byte over", ok, fakeBins(t, mib+1, "linux_amd64"), []string{"MAX_SIZE_MB=1"}, 1, "linux_amd64 binary is 1.0 MiB, over its budget of 1 MiB"},
		// -1 is under every peak, also one of the small stand-in that
		// rounds down to 0 MiB, which a budget of 0 would let pass
		{"memory over", ok, fakeBins(t, mib, "linux_arm64"), []string{"MAX_MEMORY_MB=-1"}, 1, "over its budget of -1 MiB"},
		{"platform with no budget", ok, fakeBins(t, mib, "plan9_amd64"), nil, 1, "no size budget for plan9_amd64"},
		{"no binaries", ok, t.TempDir(), nil, 1, "run make bins first"},
		{"wrote nothing", fakeToolips(t, false), fakeBins(t, mib, "darwin_arm64"), nil, 1, "wrote nothing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, stdout, stderr := measure(t, c.bin, c.bins, c.env...)
			if code != c.code || !strings.Contains(stderr, c.message) {
				t.Errorf("exit %d, stderr %q; want exit %d and %q\nstdout:\n%s", code, stderr, c.code, c.message, stdout)
			}
		})
	}
}

// The real budgets hold the six platforms of `make bins`.
func TestMeasureHasABudgetForEveryPlatform(t *testing.T) {
	bins := fakeBins(t, mib, "darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64", "windows_arm64")
	code, stdout, stderr := measure(t, fakeToolips(t, true), bins)
	if code != 0 || strings.Count(stdout, "| Binary ") != 6 {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}
}

// fakeVersion writes a stand-in for toolips that runs body on `version` and
// writes the output of every other command.
func fakeVersion(t *testing.T, body string) string {
	t.Helper()
	p := fakeToolips(t, true)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "#!/bin/sh\n", "#!/bin/sh\nif [ \"$1\" = version ]; then\n"+body+"\nfi\n", 1)
	if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// A start that is slow every time fails; one that is slow once does not,
// because the fastest start counts. A version that fails is no fast start.
func TestMeasureHoldsTheStartTime(t *testing.T) {
	once := filepath.Join(t.TempDir(), "once")
	cases := []struct {
		name    string
		version string
		budget  string // empty: the script's own
		code    int
		message string
	}{
		{"slow every time", "sleep 0.2; exit 0", "", 1, "over its budget of 50 ms"},
		{"slow once", "[ -e '" + once + "' ] || { touch '" + once + "'; sleep 6; }; exit 0", "5000", 0, ""},
		{"fails", "exit 1", "60000", 1, "toolips version did not run"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, stdout, stderr := measure(t, fakeVersion(t, c.version), fakeBins(t, mib, "linux_amd64"), "MAX_START_MS="+c.budget)
			if code != c.code || !strings.Contains(stderr, c.message) {
				t.Errorf("exit %d, stderr %q; want exit %d and %q\nstdout:\n%s", code, stderr, c.code, c.message, stdout)
			}
			if c.version != "exit 1" && !strings.Contains(stdout, "| `toolips version`, fastest of 10 starts") {
				t.Errorf("no row for the start time in:\n%s", stdout)
			}
		})
	}
}

// With BASE_BINS the summary gets a growth table: each platform built on
// both sides, with its base size, its size here and the difference. A
// platform the base did not build has no row in it.
func TestMeasureShowsGrowthOverTheBase(t *testing.T) {
	head := fakeBins(t, 3*mib/2, "linux_amd64", "darwin_arm64")
	base := fakeBins(t, mib, "linux_amd64")
	code, stdout, stderr := measure(t, fakeToolips(t, true), head, "BASE_BINS="+base)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "| Binary linux_amd64 | 1.0 MiB | 1.5 MiB | +0.50 MiB |") {
		t.Errorf("no growth row for linux_amd64 in:\n%s", stdout)
	}
	if strings.Contains(stdout, "| Binary darwin_arm64 | 1.0 MiB") || strings.Count(stdout, "| Binary darwin_arm64 |") != 1 {
		t.Errorf("darwin_arm64 has a growth row without a base build:\n%s", stdout)
	}
	// Without BASE_BINS there is no growth table.
	if _, stdout, _ := measure(t, fakeToolips(t, true), head); strings.Contains(stdout, "Growth") {
		t.Errorf("growth table without BASE_BINS:\n%s", stdout)
	}
}

// stepScript returns the run block of the step named name in the workflow
// file.
func stepScript(t *testing.T, workflow, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", workflow))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	var out []string
	found, in := false, false
	indent := ""
	for _, l := range lines {
		switch {
		case !found:
			found = strings.TrimSpace(l) == "- name: "+name
		case !in:
			if strings.TrimSpace(l) == "run: |" {
				in = true
				indent = l[:strings.Index(l, "run")] + "  "
			}
		case strings.TrimSpace(l) != "" && !strings.HasPrefix(l, indent):
			return strings.Join(out, "\n")
		default:
			out = append(out, strings.TrimPrefix(l, indent))
		}
	}
	if len(out) == 0 {
		t.Fatalf("no run block for step %q in %s", name, workflow)
	}
	return strings.Join(out, "\n")
}

// The Measure step fails the job when the script fails, and the table
// reaches the run's summary either way.
func TestMeasureStepFailsTheJob(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	script := stepScript(t, "ci.yml", "Measure")
	for _, exit := range []int{0, 1} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		fake := "#!/bin/sh\necho '| table |'\nexit " + string(rune('0'+exit)) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "scripts", "measure.sh"), []byte(fake), 0o700); err != nil {
			t.Fatal(err)
		}
		summary := filepath.Join(dir, "summary.md")
		// GitHub's default shell for a run step: bash -e {0}.
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GITHUB_STEP_SUMMARY="+summary)
		err := cmd.Run()
		if (err != nil) != (exit != 0) {
			t.Errorf("script exit %d: step error %v", exit, err)
		}
		if b, _ := os.ReadFile(summary); !strings.Contains(string(b), "| table |") {
			t.Errorf("script exit %d: summary %q holds no table", exit, b)
		}
	}
}
