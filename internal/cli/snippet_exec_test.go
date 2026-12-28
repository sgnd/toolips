//go:build unix

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The steps of a snippet run as this same binary: in a test, the test
// binary, which TestMain turns into toolips with runAsToolips.
func execSetup(t *testing.T) string {
	t.Helper()
	tempConfig(t)
	t.Setenv(runAsToolips, "1")
	return t.TempDir()
}

func TestSnippetExecRunsEachStep(t *testing.T) {
	work := execSetup(t)
	a, b := filepath.Join(work, "a.txt"), filepath.Join(work, "b.txt")
	_ = os.WriteFile(a, []byte("abc"), 0o644)
	_ = os.WriteFile(b, []byte("xyz"), 0o644)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "--step", "file hash --algo md5", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	// A snippet of steps that only look needs no --yes.
	code, env := runFailure(t, []string{"snippet", "exec", "sums", a, b, "-o", "json"})
	data := dataOf(env)
	steps, _ := data["steps"].([]any)
	if code != 0 || data["tier"] != "read" || len(steps) != 4 {
		t.Fatalf("exec: exit %d %v", code, env)
	}
	first := steps[0].(map[string]any)
	raw, _ := json.Marshal(first["data"])
	// SHA-256 of "abc", from FIPS 180-2.
	if first["ok"] != true || first["command"] != "file.hash" || !strings.Contains(string(raw), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") {
		t.Errorf("step 1: %v", first)
	}
	if args := steps[3].(map[string]any)["args"].([]any); args[len(args)-1] != b {
		t.Errorf("step 4 args %v, want the input last", args)
	}
}

// The first step that fails stops the run with its code; later steps do
// not run.
func TestSnippetExecStopsAtTheFirstFailure(t *testing.T) {
	work := execSetup(t)
	if code := runCaptured(t, []string{"snippet", "create", "two", "--step", "file hash", "--step", "time show", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	code, env := runFailure(t, []string{"snippet", "exec", "two", filepath.Join(work, "missing.txt"), "-o", "json"})
	e := errOf(env)
	steps, _ := dataOf(env)["steps"].([]any)
	if code != 3 || e["code"] != "INPUT_NOT_FOUND" || !strings.HasPrefix(e["message"].(string), "step 1 (file hash) failed") || len(steps) != 1 {
		t.Errorf("exit %d, error %v, steps %d", code, e, len(steps))
	}
}

// One --yes covers every step, and --dry-run writes nothing.
func TestSnippetExecWithYesWritesAndDryRunDoesNot(t *testing.T) {
	work := execSetup(t)
	src := filepath.Join(work, "a.png")
	writePNG(t, src, 8, 8)
	outDir := filepath.Join(work, "out")
	if code := runCaptured(t, []string{"snippet", "create", "gray", "--step", "image edit --grayscale --to-dir " + outDir, "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	code, env := runFailure(t, []string{"snippet", "exec", "gray", src, "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("dry run: exit %d %v", code, env)
	}
	if _, err := os.Stat(outDir); err == nil {
		t.Fatal("a dry run wrote the folder")
	}
	code, env = runFailure(t, []string{"snippet", "exec", "gray", src, "--yes", "-o", "json"})
	if code != 0 || dataOf(env)["tier"] != "confirm" {
		t.Fatalf("exec --yes: exit %d %v", code, env)
	}
	if ents, err := os.ReadDir(outDir); err != nil || len(ents) != 1 {
		t.Errorf("results written: %v, %v; want one picture", ents, err)
	}
}

// startWatch runs `snippet exec --watch` as a real process.
func startWatch(t *testing.T, dir string, extra ...string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"snippet", "exec", "sums", "--watch", dir, "-o", "json"}, extra...)
	c := exec.Command(self, args...)
	var stdout bytes.Buffer
	c.Stdout = &stdout
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	return c, &stdout
}

// --watch runs the snippet on a new file only, not on the files that were
// there, and ends at --timeout with its results.
func TestSnippetExecWatchRunsOnNewFiles(t *testing.T) {
	work := execSetup(t)
	inbox := filepath.Join(work, "inbox")
	_ = os.Mkdir(inbox, 0o755)
	_ = os.WriteFile(filepath.Join(inbox, "old.txt"), []byte("old"), 0o644)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	c, stdout := startWatch(t, inbox, "--timeout", "4s")
	time.Sleep(1500 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(inbox, "new.txt"), []byte("abc"), 0o644)
	if err := c.Wait(); err != nil {
		t.Fatalf("watch: %v %s", err, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	data := dataOf(env)
	steps, _ := data["steps"].([]any)
	if data["files"] != float64(1) || len(steps) != 1 || !strings.HasSuffix(steps[0].(map[string]any)["input"].(string), "new.txt") {
		t.Errorf("watch result: %v", data)
	}
}

// Ctrl-C ends a watch with CANCELLED (exit 1).
func TestSnippetExecWatchStopsOnCtrlC(t *testing.T) {
	work := execSetup(t)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	c, stdout := startWatch(t, work)
	time.Sleep(700 * time.Millisecond)
	if err := c.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	err := c.Wait()
	var env map[string]any
	_ = json.Unmarshal(stdout.Bytes(), &env)
	if c.ProcessState.ExitCode() != 1 || errOf(env)["code"] != "CANCELLED" {
		t.Errorf("exit %d (%v), answer %s", c.ProcessState.ExitCode(), err, stdout)
	}
}

// Under --watch . an input whose name starts with a dash reaches the step
// as a file path.
func TestSnippetExecWatchPassesPaths(t *testing.T) {
	work := execSetup(t)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	t.Chdir(work)
	c, stdout := startWatch(t, ".", "--timeout", "4s")
	time.Sleep(1500 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(work, "--overwrite"), []byte("abc"), 0o644)
	if err := c.Wait(); err != nil {
		t.Fatalf("watch: %v %s", err, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	steps, _ := dataOf(env)["steps"].([]any)
	if len(steps) != 1 {
		t.Fatalf("steps: %v", env)
	}
	st := steps[0].(map[string]any)
	args := st["args"].([]any)
	last, _ := args[len(args)-1].(string)
	if st["ok"] != true || !filepath.IsAbs(last) || filepath.Base(last) != "--overwrite" {
		t.Errorf("step %v", st)
	}
}

// An INPUT that starts with a dash is passed as ./NAME.
func TestSnippetExecInputWithADash(t *testing.T) {
	work := execSetup(t)
	t.Chdir(work)
	_ = os.WriteFile("-yy", []byte("abc"), 0o644)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	code, env := runFailure(t, []string{"snippet", "exec", "sums", "-o", "json", "--", "-yy"})
	steps, _ := dataOf(env)["steps"].([]any)
	if code != 0 || len(steps) != 1 {
		t.Fatalf("exit %d %v", code, env)
	}
	args := steps[0].(map[string]any)["args"].([]any)
	if args[len(args)-1] != "."+string(filepath.Separator)+"-yy" {
		t.Errorf("args %v", args)
	}
}
