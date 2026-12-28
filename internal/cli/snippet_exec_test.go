//go:build unix

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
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

// jsonPrinter sets the JSON printer for a test that calls the step runner
// directly.
func jsonPrinter(t *testing.T) {
	t.Helper()
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: io.Discard}
	t.Cleanup(func() { out.P = old })
}

// runAs makes each step run prog instead of this binary.
func runAs(t *testing.T, prog string) {
	t.Helper()
	old := selfPath
	selfPath = func() (string, error) { return prog, nil }
	t.Cleanup(func() { selfPath = old })
}

// script writes an executable shell script and returns its path.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "step.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// A snippet without INPUT files that fails answers with the error of its
// step; one that works answers ok.
func TestSnippetExecWithoutInputs(t *testing.T) {
	work := execSetup(t)
	if code := runCaptured(t, []string{"snippet", "create", "miss", "--step", "file hash " + filepath.Join(work, "none.txt"), "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	code, env := runFailure(t, []string{"snippet", "exec", "miss", "-o", "json"})
	if e := errOf(env); code != 3 || e["code"] != "INPUT_NOT_FOUND" {
		t.Errorf("failing step: exit %d %v", code, env)
	}
	if code := runCaptured(t, []string{"snippet", "create", "now", "--step", "time show", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	if code, env := runFailure(t, []string{"snippet", "exec", "now", "-o", "json"}); code != 0 || env["ok"] != true {
		t.Errorf("working step: exit %d %v", code, env)
	}
}

// With text output, the steps are shown on stderr before they run, and
// each step's result as it ends.
func TestSnippetExecTextShowsSteps(t *testing.T) {
	execSetup(t)
	if code := runCaptured(t, []string{"snippet", "create", "now", "--step", "time show", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	cmd := newRoot()
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"snippet", "exec", "now", "-o", "text"})
	old := out.P
	out.P = &out.Printer{Format: "text", Version: Version, Start: time.Now(), W: io.Discard, Err: io.Discard}
	defer func() { out.P = old }()
	_, _ = cmd.ExecuteC()
	if want := "Snippet now (tier read) runs:\n  toolips time show\nok     toolips time show\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

// A step that gives no answer is COMMAND_FAILED with exit 1, also when it
// ended with exit 0.
func TestSnippetStepWithoutAnswer(t *testing.T) {
	jsonPrinter(t)
	for _, prog := range []string{"/usr/bin/true", "/usr/bin/false"} {
		runAs(t, prog)
		r := runStep(context.Background(), []string{"time", "show"}, "", false)
		if r.OK || r.Exit != out.ExitFailed || r.Error == nil || r.Error.Code != out.CodeCommandFailed.Name {
			t.Errorf("%s: %+v", prog, r)
		}
	}
}

// A step that fails without an error names its number; a step that fails
// with exit 0 still fails the run with exit 1.
func TestSnippetFailedStepExit(t *testing.T) {
	jsonPrinter(t)
	steps := []stepInfo{{Args: []string{"time", "show"}, Command: "time show"}}
	runAs(t, script(t, `printf '%s' '{"ok":true}'; exit 3`))
	_, e := runSteps(context.Background(), &cobra.Command{}, steps, "", false)
	if e == nil || e.Message != "step 1 failed" || e.Exit != out.ExitFailed || e.Code != out.CodeCommandFailed.Name {
		t.Errorf("no error: %+v", e)
	}
	runAs(t, script(t, `printf '%s' '{"ok":false,"error":{"code":"USAGE","message":"bad"}}'`))
	_, e = runSteps(context.Background(), &cobra.Command{}, steps, "", false)
	if e == nil || e.Message != "step 1 (time show) failed: bad" || e.Exit != out.ExitFailed || e.Code != "USAGE" {
		t.Errorf("exit 0: %+v", e)
	}
}

// A signal to Toolips is passed to the step that runs and leaves the rest
// to it: a step that ignores the signal goes on.
func TestStopChildPassesTheSignal(t *testing.T) {
	for _, c := range []struct {
		name  string
		body  string
		alive bool
	}{
		{"ends on the signal", "exec sleep 30", false},
		{"ignores the signal", "trap '' TERM; sleep 30", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := exec.Command("/bin/sh", "-c", c.body)
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { _ = p.Wait(); close(done) }()
			t.Cleanup(func() { _ = p.Process.Kill(); <-done })
			time.Sleep(200 * time.Millisecond) // let the shell set its trap
			child.Store(p)
			stopChild(syscall.SIGTERM)
			child.Store(nil)
			select {
			case <-done:
				if c.alive {
					t.Error("the step ended")
				}
			case <-time.After(time.Second):
				if !c.alive {
					t.Error("the step did not end")
				}
			}
		})
	}
}

// watchRun runs the watch loop in this process for d, with each step run
// as /usr/bin/true, and calls write once the watch has started; write
// ends when ctx does.
func watchRun(t *testing.T, d time.Duration, res *execOut, write func(ctx context.Context, dir string)) {
	t.Helper()
	jsonPrinter(t)
	runAs(t, "/usr/bin/true")
	old := watchInterval
	watchInterval = 50 * time.Millisecond
	t.Cleanup(func() { watchInterval = old })
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		time.Sleep(100 * time.Millisecond)
		write(ctx, dir)
	}()
	steps := []stepInfo{{Args: []string{"file", "hash"}, Command: "file hash"}}
	e := watchFolder(ctx, &cobra.Command{}, dir, steps, false, res)
	<-wrote
	if e != nil {
		t.Fatal(e)
	}
}

// A watch runs on every file that is ready, also on two at once.
func TestWatchRunsOnEachReadyFile(t *testing.T) {
	res := &execOut{}
	watchRun(t, time.Second, res, func(_ context.Context, dir string) {
		_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644)
	})
	if res.Files != 2 || len(res.Steps) != 2 {
		t.Errorf("files %d, steps %d; want 2 and 2", res.Files, len(res.Steps))
	}
}

// A watch waits until a file stops growing.
func TestWatchWaitsForAGrowingFile(t *testing.T) {
	res := &execOut{}
	watchRun(t, time.Second, res, func(ctx context.Context, dir string) {
		f, err := os.Create(filepath.Join(dir, "grow.txt"))
		if err != nil {
			return
		}
		defer f.Close()
		for ctx.Err() == nil {
			_, _ = f.Write([]byte("x"))
			time.Sleep(10 * time.Millisecond)
		}
	})
	if res.Files != 0 {
		t.Errorf("ran on a growing file: %d", res.Files)
	}
}

// A watch keeps the last 1000 step results.
func TestWatchKeepsTheLastResults(t *testing.T) {
	res := &execOut{}
	for i := range maxWatchResults {
		res.Steps = append(res.Steps, stepRun{Command: fmt.Sprint(i)})
	}
	watchRun(t, time.Second, res, func(_ context.Context, dir string) {
		_ = os.WriteFile(filepath.Join(dir, "new.txt"), []byte("n"), 0o644)
	})
	if len(res.Steps) != maxWatchResults || res.Steps[0].Command != "1" || !strings.HasSuffix(res.Steps[len(res.Steps)-1].Input, "new.txt") {
		t.Errorf("%d results, first %q", len(res.Steps), res.Steps[0].Command)
	}
}
