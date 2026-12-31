//go:build unix

package cli

import (
	"bufio"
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
// there, and ends at --timeout with its results. The watch runs in text
// mode, which reports each step on stderr as it ends. A watch that starts
// late on a busy computer may take a new file for one that was there, or
// reach --timeout before a step ran: the test then writes a file with a
// new name, or runs the watch again with twice the time.
func TestSnippetExecWatchRunsOnNewFiles(t *testing.T) {
	work := execSetup(t)
	inbox := filepath.Join(work, "inbox")
	_ = os.Mkdir(inbox, 0o755)
	_ = os.WriteFile(filepath.Join(inbox, "old.txt"), []byte("old"), 0o644)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	for i, limit := 0, 5*time.Second; limit <= 40*time.Second; i, limit = i+1, limit*2 {
		name := fmt.Sprintf("new-%d.txt", i)
		stdout, stderr, ran := watchUntilTimeout(t, inbox, name, limit)
		if !ran {
			// No step, or one that --timeout cut off on a slow computer:
			// try again with a new file and twice the time.
			continue
		}
		// One file, one step: the step line is on stderr once, and stdout
		// has the step's answer and the count of that one file.
		answer := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  " + filepath.Join(inbox, name) + "\n"
		if strings.Count(stderr, " toolips file hash ") != 1 || !strings.Contains(stderr, string(filepath.Separator)+name) ||
			strings.Contains(stderr, "old.txt") || stdout != answer+"watched "+inbox+" until --timeout; ran on 1 files\n" {
			t.Errorf("watch result: stdout %q, stderr %q", stdout, stderr)
		}
		return
	}
	t.Fatal("no watch ran a step, with up to 40 s")
}

// watchUntilTimeout watches dir in text mode until limit, writes the file
// name in it once the watch has read the folder, and returns what the
// watch wrote on stdout and stderr and whether a step ran to its end
// before limit. A watch that started late may take the file as already
// there, and a step that limit cut off counts as stopped, not as run; the
// caller then tries again with a new name and more time.
func watchUntilTimeout(t *testing.T, dir, name string, limit time.Duration) (string, string, bool) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(self, "snippet", "exec", "sums", "--watch", dir, "--timeout", limit.String(), "-o", "text")
	var stdout bytes.Buffer
	c.Stdout = &stdout
	stderr, err := c.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	var lines strings.Builder
	read := make(chan struct{})
	go func() {
		defer close(read)
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			lines.WriteString(sc.Text() + "\n")
		}
	}()
	// The plan lines come before the watch reads the folder.
	time.Sleep(500 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(dir, name), []byte("abc"), 0o644)
	<-read
	if err := c.Wait(); err != nil {
		t.Fatalf("watch: %v %s", err, stdout.String())
	}
	return stdout.String(), lines.String(), strings.Contains(lines.String(), "ok     toolips file hash ")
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
// as a file path. The watch runs in text mode, which reports each step on
// stderr as it ends: the test waits for that line instead of a fixed time,
// and writes a file with a new name when the watch took an earlier one for
// a file that was already there (the watch may start late on a busy
// computer).
func TestSnippetExecWatchPassesPaths(t *testing.T) {
	work := execSetup(t)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	t.Chdir(work)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(self, "snippet", "exec", "sums", "--watch", ".", "-o", "text")
	stderr, err := c.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var step string
	deadline := time.After(time.Minute)
	for i := 0; step == ""; i++ {
		_ = os.WriteFile(filepath.Join(work, fmt.Sprintf("--overwrite-%d", i)), []byte("abc"), 0o644)
		next := time.After(3 * time.Second)
	wait:
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					t.Fatal("the watch ended")
				}
				if strings.Contains(l, " toolips file hash ") {
					step = l
					break wait
				}
			case <-next:
				break wait
			case <-deadline:
				t.Fatal("no step ran in a minute")
			}
		}
	}
	f := strings.Fields(step)
	last := f[len(f)-1]
	if f[0] != "ok" || !filepath.IsAbs(last) || !strings.HasPrefix(filepath.Base(last), "--overwrite-") {
		t.Errorf("step %q", step)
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
	if want := "Snippet now (tier read: only looks) runs:\n  toolips time show\nok     toolips time show\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

// Text output shows the answer of each step as the step prints it when run
// alone, for a step that passes and for one that fails with a result.
func TestSnippetExecTextShowsTheAnswers(t *testing.T) {
	work := execSetup(t)
	a, sums := filepath.Join(work, "a.txt"), filepath.Join(work, "sums.txt")
	_ = os.WriteFile(a, []byte("abc"), 0o644)
	// The SHA-256 of "abc" with its last digit changed.
	_ = os.WriteFile(sums, []byte("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ae  a.txt\n"), 0o644)
	if code := runCaptured(t, []string{"snippet", "create", "both", "--step", "file hash '" + a + "'", "--step", "file check --sum-file '" + sums + "'", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	code, so, se := runTextErr(t, []string{"snippet", "exec", "both"})
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  " + a + "\nmismatch  a.txt\n0 ok, 1 failed\n"
	if code != out.ExitFailed || so != want || !strings.Contains(se, "HASH_MISMATCH") {
		t.Errorf("exit %d, stdout %q, stderr %q; want stdout %q", code, so, se, want)
	}
}

// A message a step writes before its answer is not part of the answer, and
// a step that shows no text shows nothing.
func TestSnippetStepTextIsAfterTheMark(t *testing.T) {
	old := out.P
	defer func() { out.P = old }()
	steps := []stepInfo{{Args: []string{"time", "show"}, Command: "time show"}}
	for body, want := range map[string]string{
		`echo "a warning" >&2; printf '\000the answer\n' >&2; echo '{"ok":true}'`: "the answer\n",
		`echo "a warning" >&2; echo '{"ok":true}'`:                                "",
	} {
		var so bytes.Buffer
		out.P = &out.Printer{Format: "text", W: &so, Err: io.Discard, Start: time.Now()}
		runAs(t, script(t, body))
		cmd := &cobra.Command{}
		cmd.SetErr(io.Discard)
		runs, e := runSteps(context.Background(), cmd, steps, "", false)
		if e != nil || so.String() != want || len(runs) != 1 || runs[0].text != "" {
			t.Errorf("%s: shown %q, error %v, runs %+v; want %q", body, so.String(), e, runs, want)
		}
	}
}

// The text of a step is shown up to 64 KiB, cut at the end of a line, or at
// a character when it is one long line.
func TestSnippetStepTextIsBounded(t *testing.T) {
	const note = "(cut at 64 KiB; the answer in -o json holds more)\n"
	line := strings.Repeat("x", 99) + "\n"
	fits := strings.Repeat("y", 65536)
	for _, c := range []struct{ name, in, want string }{
		{"fits", fits, fits},
		{"lines", strings.Repeat(line, 700), strings.Repeat(line, 655) + note},
		{"one line", "a" + strings.Repeat("é", 40000), "a" + strings.Repeat("é", 32767) + "\n" + note},
	} {
		if got := stepText(c.in); got != c.want {
			t.Errorf("%s: %d bytes shown, want %d", c.name, len(got), len(c.want))
		}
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

// The hint of a failed step names the command as the person types it: the
// -o json the step ran with is left out.
func TestSnippetFailedStepHintWithoutJSONFlag(t *testing.T) {
	jsonPrinter(t)
	steps := []stepInfo{{Args: []string{"image", "compress"}, Command: "image compress"}}
	runAs(t, script(t, `printf '%s' '{"ok":false,"error":{"code":"OUTPUT_EXISTS","message":"x exists","hint":"to replace it, run `+"`toolips image compress x.jpg -o json --overwrite`"+`"}}'; exit 8`))
	_, e := runSteps(context.Background(), &cobra.Command{}, steps, "x.jpg", false)
	if e == nil || e.Hint != "to replace it, run `toolips image compress x.jpg --overwrite`" {
		t.Errorf("error %+v", e)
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
		{"ends on the signal", "echo ready; exec sleep 30", false},
		{"ignores the signal", "trap '' TERM; echo ready; exec sleep 30", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := exec.Command("/bin/sh", "-c", c.body)
			stdout, err := p.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			// The script prints its line once its trap is set.
			line, err := bufio.NewReader(stdout).ReadString('\n')
			if err != nil || line != "ready\n" {
				_ = p.Process.Kill()
				_ = p.Wait()
				t.Fatalf("first line %q, %v", line, err)
			}
			done := make(chan struct{})
			go func() { _ = p.Wait(); close(done) }()
			t.Cleanup(func() { _ = p.Process.Kill(); <-done })
			child.Store(p)
			stopChild(syscall.SIGTERM)
			child.Store(nil)
			wait := 10 * time.Second
			if c.alive {
				wait = time.Second
			}
			select {
			case <-done:
				if c.alive {
					t.Error("the step ended")
				}
			case <-time.After(wait):
				if !c.alive {
					t.Error("the step did not end")
				}
			}
		})
	}
}

// watchLoop is the watch loop running in this process on its own folder,
// with each step run as a script that adds the size of its input to a
// file, one line a run.
type watchLoop struct {
	dir   string
	lines string
	stop  func()
	err   *out.Error
}

// startWatchLoop starts the loop with the given tick. after is the rest of
// the step's script, run after it adds its line; without it the step
// answers ok.
func startWatchLoop(t *testing.T, tick time.Duration, res *execOut, after ...string) *watchLoop {
	t.Helper()
	jsonPrinter(t)
	w := &watchLoop{dir: t.TempDir(), lines: filepath.Join(t.TempDir(), "runs")}
	// The step adds the size of its input ($3) to the file of lines.
	answer := []string{`echo '{"ok":true,"command":"file.hash","data":{}}'`}
	if len(after) > 0 {
		answer = after
	}
	runAs(t, script(t, "wc -c < \"$3\" | tr -d ' ' >> '"+w.lines+"'\n"+strings.Join(answer, "\n")))
	old := watchInterval
	watchInterval = tick
	t.Cleanup(func() { watchInterval = old })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	steps := []stepInfo{{Args: []string{"file", "hash"}, Command: "file hash"}}
	go func() {
		defer close(done)
		w.err = watchFolder(ctx, &cobra.Command{}, w.dir, steps, false, res)
	}()
	w.stop = func() { cancel(); <-done }
	t.Cleanup(w.stop)
	return w
}

// runs is how many steps have run.
func (w *watchLoop) runs() int {
	b, _ := os.ReadFile(w.lines)
	return strings.Count(string(b), "\n")
}

// try calls write with a new attempt number until n more steps run after
// it, and returns how many ran. A file written before the loop read the
// folder, or while a step ran, is taken as already there and never run on,
// so an attempt that sees fewer than n runs is followed by another with new
// file names.
func (w *watchLoop) try(t *testing.T, n int, write func(i int)) int {
	t.Helper()
	for i := range 5 {
		before := w.runs()
		write(i)
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if got := w.runs() - before; got >= n {
				return got
			}
		}
	}
	t.Fatalf("no attempt ran %d steps", n)
	return 0
}

// A watch runs on every file that is ready, also on two at once.
func TestWatchRunsOnEachReadyFile(t *testing.T) {
	res := &execOut{}
	w := startWatchLoop(t, 50*time.Millisecond, res)
	got := w.try(t, 2, func(i int) {
		_ = os.WriteFile(filepath.Join(w.dir, fmt.Sprintf("a-%d.txt", i)), []byte("a"), 0o644)
		_ = os.WriteFile(filepath.Join(w.dir, fmt.Sprintf("b-%d.txt", i)), []byte("b"), 0o644)
	})
	w.stop()
	if total := w.runs(); got != 2 || w.err != nil || res.Files != total || len(res.Steps) != total {
		t.Errorf("ran %d, files %d, steps %d, %v; want 2 and %d", got, res.Files, len(res.Steps), w.err, total)
	}
}

// A step that fails on a watched file does not stop the watch, but the
// watch ends with that error and counts the file as failed: the run is not
// ok. The watch stops only after the failing step has ended.
func TestWatchEndsWithTheFirstFailure(t *testing.T) {
	res := &execOut{}
	ended := filepath.Join(t.TempDir(), "ended")
	w := startWatchLoop(t, 50*time.Millisecond, res, `echo '{"ok":false,"command":"file.hash","error":{"code":"READ_FAILED","message":"cannot read it","exit":1}}'`, "touch '"+ended+"'", "exit 1")
	w.try(t, 1, func(i int) {
		_ = os.WriteFile(filepath.Join(w.dir, fmt.Sprintf("bad-%d.txt", i)), []byte("a"), 0o644)
	})
	waitFor(t, "the failing step to end", exists(ended))
	w.stop()
	if w.err == nil || w.err.Code != "READ_FAILED" || res.Failed < 1 || res.Stopped+res.Failed != res.Files {
		t.Errorf("error %v, failed %d, stopped %d of %d files; want READ_FAILED", w.err, res.Failed, res.Stopped, res.Files)
	}
}

// A step that the end of the watch (--timeout) cuts off is no failure: it
// is counted as stopped, and the watch ends ok.
func TestWatchStepCutOffIsNoFailure(t *testing.T) {
	res := &execOut{}
	started := filepath.Join(t.TempDir(), "started")
	w := startWatchLoop(t, 50*time.Millisecond, res, "touch '"+started+"'", "exec sleep 30")
	// A file written before the loop read the folder is never run on, so
	// try writes new ones until a step starts.
	w.try(t, 1, func(i int) {
		_ = os.WriteFile(filepath.Join(w.dir, fmt.Sprintf("slow-%d.txt", i)), []byte("a"), 0o644)
	})
	waitFor(t, "the slow step to start", exists(started))
	w.stop()
	if w.err != nil || res.Failed != 0 || res.Stopped != 1 || res.Files != 1 {
		t.Errorf("error %v, failed %d, stopped %d of %d files; want no error and 1 stopped", w.err, res.Failed, res.Stopped, res.Files)
	}
}

// A step that the end of the watch stops after it printed its answer, while
// its process still runs, is stopped too, not failed. An answer that holds
// an error stays that error.
func TestWatchStepStoppedAfterItsAnswer(t *testing.T) {
	for _, c := range []struct {
		name, answer    string
		code            string // of the watch; empty: it ends ok
		step            string // error code of the step
		stopped, failed int
	}{
		{"ok answer", `{"ok":true,"command":"file.hash","data":{}}`, "", "CANCELLED", 1, 0},
		{"error answer", `{"ok":false,"command":"file.hash","error":{"code":"READ_FAILED","message":"cannot read it"}}`, "READ_FAILED", "READ_FAILED", 0, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := &execOut{}
			answered := filepath.Join(t.TempDir(), "answered")
			// The answer is in the pipe before the file is there, and the
			// step then runs until the watch ends it.
			w := startWatchLoop(t, 50*time.Millisecond, res, "echo '"+c.answer+"'", "touch '"+answered+"'", "exec sleep 300")
			w.try(t, 1, func(i int) {
				_ = os.WriteFile(filepath.Join(w.dir, fmt.Sprintf("late-%d.txt", i)), []byte("a"), 0o644)
			})
			waitFor(t, "the step to answer", exists(answered))
			w.stop()
			code := ""
			if w.err != nil {
				code = w.err.Code
			}
			if code != c.code || res.Stopped != c.stopped || res.Failed != c.failed || res.Files != 1 {
				t.Errorf("error %v, failed %d, stopped %d of %d files; want code %q, %d failed, %d stopped", w.err, res.Failed, res.Stopped, res.Files, c.code, c.failed, c.stopped)
			}
			if len(res.Steps) != 1 || res.Steps[0].OK || res.Steps[0].Error == nil || res.Steps[0].Error.Code != c.step {
				t.Errorf("steps %+v; want one with the error %s", res.Steps, c.step)
			}
		})
	}
}

// A step whose turn comes when the time has already ended never runs: it is
// stopped, not failed.
func TestStepAfterTheEndIsStopped(t *testing.T) {
	jsonPrinter(t)
	runAs(t, script(t, "echo '{\"ok\":true,\"command\":\"file.hash\",\"data\":{}}'"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := runStep(ctx, []string{"file", "hash"}, "", false)
	if r.OK || r.Error == nil || r.Error.Code != "CANCELLED" || r.Exit != 1 {
		t.Errorf("step %+v; want CANCELLED, exit 1", r)
	}
}

// exists says whether the file p is there.
func exists(p string) func() bool {
	return func() bool { _, err := os.Stat(p); return err == nil }
}

// A watch waits until a file stops growing, then runs on the whole file.
func TestWatchWaitsForAGrowingFile(t *testing.T) {
	res := &execOut{}
	w := startWatchLoop(t, 300*time.Millisecond, res)
	size := 0
	w.try(t, 1, func(i int) {
		f, err := os.Create(filepath.Join(w.dir, fmt.Sprintf("grow-%d.txt", i)))
		if err != nil {
			t.Fatal(err)
		}
		size = 0
		for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			n, _ := f.Write([]byte("x"))
			size += n
		}
		_ = f.Close()
	})
	w.stop()
	b, _ := os.ReadFile(w.lines)
	lines := strings.Fields(string(b))
	if len(lines) != 1 || lines[0] != fmt.Sprint(size) {
		t.Errorf("runs on sizes %v, want one run on %d bytes", lines, size)
	}
}

// A watch keeps the last 1000 step results.
func TestWatchKeepsTheLastResults(t *testing.T) {
	res := &execOut{}
	for i := range maxWatchResults {
		res.Steps = append(res.Steps, stepRun{Command: fmt.Sprint(i)})
	}
	w := startWatchLoop(t, 50*time.Millisecond, res)
	w.try(t, 1, func(i int) {
		_ = os.WriteFile(filepath.Join(w.dir, fmt.Sprintf("new-%d.txt", i)), []byte("n"), 0o644)
	})
	w.stop()
	first := fmt.Sprint(w.runs())
	if len(res.Steps) != maxWatchResults || res.Steps[0].Command != first || !strings.Contains(res.Steps[len(res.Steps)-1].Input, "new-") {
		t.Errorf("%d results, first %q; want %d, first %q", len(res.Steps), res.Steps[0].Command, maxWatchResults, first)
	}
}
