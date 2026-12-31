//go:build unix

package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/confx"
	"github.com/sgnd/toolips/internal/enginex"
	"github.com/sgnd/toolips/internal/out"
)

// longRunSetup turns long runs on with a fake ffmpeg that writes its
// arguments to the output only once the file gate exists. The children are
// this test binary, run as toolips. The cleanup opens the gate and waits
// until every run has ended, so no process outlives the test.
func longRunSetup(t *testing.T) (gate string) {
	t.Helper()
	tempConfig(t)
	t.Setenv(runAsToolips, "1")
	old := longRuns
	longRuns = true
	t.Cleanup(func() { longRuns = old })
	bin := t.TempDir()
	gate = filepath.Join(t.TempDir(), "gate")
	script := `#!/bin/sh
for a; do last="$a"; done
echo "fake ffmpeg working" >&2
while [ ! -e '` + gate + `' ]; do [ -e '` + gate + `.fail' ] && exit 1; sleep 0.02; done
echo "$@" > "${last#file:}"
`
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		openGate(t, gate)
		waitFor(t, "every run to end", func() bool {
			runs, _ := enginex.List()
			for _, r := range runs {
				if r.Alive() {
					return false
				}
			}
			return true
		})
	})
	return gate
}

func openGate(t *testing.T, gate string) {
	t.Helper()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// waitFor waits until ok holds, for at most a minute.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func runState(t *testing.T, id string) string {
	t.Helper()
	r, err := enginex.Look(id)
	if err != nil {
		return "gone"
	}
	return r.State
}

var runID = regexp.MustCompile(`^[a-z2-7]{52}$`)

// startTimedOut starts a convert that cannot end yet and returns its ID.
func startTimedOut(t *testing.T, to string) string {
	t.Helper()
	in := writeText(t, "talk.mov", "x")
	code, env := runFailure(t, []string{"audio", "convert", in, "--to", to, "--wait", "0s", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	id, _ := data["id"].(string)
	e, _ := env["error"].(map[string]any)
	hint, _ := e["hint"].(string)
	if code != 7 || errCode(env) != "RUN_WAIT_TIMEOUT" || !runID.MatchString(id) ||
		!strings.Contains(hint, "`toolips audio convert --attach "+id+" --offset ") {
		t.Fatalf("exit %d, %v", code, env)
	}
	return id
}

// A run that ends within --wait answers as the command itself, and leaves
// no run behind.
func TestLongRunAnswersWithinWait(t *testing.T) {
	gate := longRunSetup(t)
	openGate(t, gate)
	in := writeText(t, "talk.mov", "x")
	to := filepath.Join(t.TempDir(), "talk.mp3")
	code, env := runFailure(t, []string{"audio", "convert", in, "--to", to, "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if eng, _ := data["engine"].(map[string]any); code != 0 || eng["from"] != "path" {
		t.Fatalf("exit %d, %v", code, env)
	}
	if b, err := os.ReadFile(to); err != nil || !strings.Contains(string(b), "-vn") {
		t.Fatalf("output %q, %v", b, err)
	}
	if runs, _ := enginex.List(); len(runs) != 0 {
		t.Errorf("runs left: %v", runs)
	}
}

// A run past --wait answers RUN_WAIT_TIMEOUT with its ID; status lists it;
// --attach reads the log from --offset and prints the run's own answer.
func TestLongRunAttachAfterTimeout(t *testing.T) {
	gate := longRunSetup(t)
	to := filepath.Join(t.TempDir(), "talk.mp3")
	id := startTimedOut(t, to)

	code, env := runFailure(t, []string{"status", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	runs, _ := data["runs"].([]any)
	if code != 0 || len(runs) != 1 {
		t.Fatalf("status: exit %d, %v", code, env)
	}
	if r := runs[0].(map[string]any); r["id"] != id || r["command"] != "audio convert" || r["pid"].(float64) <= 0 {
		t.Errorf("status row %v", r)
	}

	waitFor(t, "the log", func() bool {
		s, _, _ := enginex.ReadLog(id, 0)
		return strings.Contains(s, "fake ffmpeg working")
	})
	code, env = runFailure(t, []string{"audio", "convert", "--attach", id, "--offset", "5", "--wait", "0s", "-o", "json"})
	data, _ = env["data"].(map[string]any)
	if log, _ := data["log"].(string); code != 7 || strings.Contains(log, time.Now().UTC().Format("2006")) || !strings.Contains(log, "fake ffmpeg working") {
		t.Errorf("attach from offset 5: exit %d, %v", code, env)
	}

	openGate(t, gate)
	code, env = runFailure(t, []string{"audio", "convert", "--attach", id, "--wait", "1m", "-o", "json"})
	if code != 0 || env["command"] != "audio.convert" {
		t.Fatalf("attach: exit %d, %v", code, env)
	}
	if _, err := os.Stat(to); err != nil {
		t.Error(err)
	}
	if s := runState(t, id); s != "gone" {
		t.Errorf("after the attach the run is %s, want removed", s)
	}
}

// A run that a step of snippet exec started has the text form of its answer
// too. The step passes it on; a caller who attaches later gets only what the
// run would show without it.
func TestAttachedRunShowsNoStepText(t *testing.T) {
	for _, step := range []bool{true, false} {
		t.Run(fmt.Sprintf("step %v", step), func(t *testing.T) {
			gate := longRunSetup(t)
			t.Setenv(stepTextEnv, "1") // the run inherits it, as from a step
			to := filepath.Join(t.TempDir(), "talk.mp3")
			id := startTimedOut(t, to)
			openGate(t, gate)
			var so, se bytes.Buffer
			old := out.P
			out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &so, Err: &se, TextToo: step}
			defer func() { out.P = old }()
			code := executeArgs([]string{"audio", "convert", "--attach", id, "--wait", "1m", "-o", "json"})
			if code != 0 || !strings.Contains(so.String(), `"ok":true`) {
				t.Fatalf("attach: exit %d, %s", code, so.String())
			}
			_, text, marked := strings.Cut(se.String(), out.TextMark)
			if marked != step || strings.Contains(text, to) != step {
				t.Errorf("stderr %q; want the text form: %v", se.String(), step)
			}
		})
	}
}

// One engine runs at a time: a second run is queued until the first ends.
// "running" is said as soon as a run's child holds its own lock, before it
// takes the one engine place; so the test waits for the first engine to
// work, or the second run could take that place first.
func TestLongRunsQueueBehindTheHeavyOne(t *testing.T) {
	gate := longRunSetup(t)
	first := startTimedOut(t, filepath.Join(t.TempDir(), "a.mp3"))
	waitFor(t, "the first engine to work", func() bool {
		s, _, _ := enginex.ReadLog(first, 0)
		return strings.Contains(s, "fake ffmpeg working")
	})
	second := startTimedOut(t, filepath.Join(t.TempDir(), "b.mp3"))
	waitFor(t, "the second run to queue", func() bool { return runState(t, second) == enginex.StateQueued })
	openGate(t, gate)
	for _, id := range []string{first, second} {
		if code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "-o", "json"}); code != 0 {
			t.Errorf("%s: exit %d, %v", id, code, env)
		}
	}
}

// --stop ends the run, which removes its unfinished output and answers
// CANCELLED; an ended run is not stopped again.
func TestLongRunStop(t *testing.T) {
	longRunSetup(t)
	to := filepath.Join(t.TempDir(), "talk.mp3")
	id := startTimedOut(t, to)
	waitFor(t, "ffmpeg to run", func() bool {
		s, _, _ := enginex.ReadLog(id, 0)
		return strings.Contains(s, "fake ffmpeg working")
	})
	code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "--stop", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if code != 0 || data["state"] != enginex.StateFailed {
		t.Fatalf("stop: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "--stop", "-o", "json"}); code != 0 {
		t.Errorf("second stop: exit %d, %v", code, env)
	}
	code, env = runFailure(t, []string{"audio", "convert", "--attach", id, "-o", "json"})
	if code != 1 || errCode(env) != "CANCELLED" {
		t.Errorf("attach after stop: exit %d, %v", code, env)
	}
	if _, err := os.Stat(to); err == nil {
		t.Error("a stopped run left its output")
	}
}

// The stop's signal may end ffmpeg before it reaches the child's own
// handler. Forced here: the stop is recorded, and ffmpeg ends with an
// error while the child gets no signal at all. The answer is still
// CANCELLED, not ffmpeg's failure.
func TestLongRunStopWhenTheEngineEndsFirst(t *testing.T) {
	gate := longRunSetup(t)
	to := filepath.Join(t.TempDir(), "talk.mp3")
	id := startTimedOut(t, to)
	waitFor(t, "ffmpeg to run", func() bool {
		s, _, _ := enginex.ReadLog(id, 0)
		return strings.Contains(s, "fake ffmpeg working")
	})
	dir, err := confx.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs", id, "stop"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gate+".fail", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "--wait", "1m", "-o", "json"})
	if code != 1 || errCode(env) != "CANCELLED" {
		t.Errorf("exit %d, %v", code, env)
	}
	if _, err := os.Stat(to); err == nil {
		t.Error("a stopped run left its output")
	}
}

// A run whose child is killed is lost: --attach says so, and --remove
// removes it. A running run is not removed.
func TestLongRunKilledIsLost(t *testing.T) {
	longRunSetup(t)
	id := startTimedOut(t, filepath.Join(t.TempDir(), "talk.mp3"))
	waitFor(t, "the run to start", func() bool { return runState(t, id) == enginex.StateRunning })
	if code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "--remove", "-o", "json"}); code != 2 || errCode(env) != "USAGE" {
		t.Errorf("remove while running: exit %d, %v", code, env)
	}
	r, _ := enginex.Look(id)
	if err := syscall.Kill(r.PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the run to be lost", func() bool { return runState(t, id) == enginex.StateLost })
	if code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "-o", "json"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("attach to a lost run: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"audio", "convert", "--attach", id, "--remove", "-o", "json"}); code != 0 {
		t.Errorf("remove: exit %d, %v", code, env)
	}
	if s := runState(t, id); s != "gone" {
		t.Errorf("after remove the run is %s", s)
	}
}

func TestLongRunFlagsAndIDs(t *testing.T) {
	longRunSetup(t)
	in := writeText(t, "talk.mov", "x")
	for _, c := range []struct {
		args []string
		code int
		err  string
	}{
		{[]string{"audio", "convert", in, "--to", "a.mp3", "--stop"}, 2, "USAGE"},
		{[]string{"audio", "convert", in, "--to", "a.mp3", "--offset", "3"}, 2, "USAGE"},
		{[]string{"audio", "convert", in, "--to", "a.mp3", "--wait", "-1s"}, 2, "USAGE"},
		{[]string{"audio", "convert", "--attach", strings.Repeat("a", 52), "--stop", "--remove"}, 2, "USAGE"},
		{[]string{"audio", "convert", in, "--attach", strings.Repeat("a", 52)}, 2, "USAGE"},
		{[]string{"video", "show", "--attach", "../../etc"}, 3, "INPUT_NOT_FOUND"},
		{[]string{"video", "show", "--attach", strings.Repeat("A", 52)}, 3, "INPUT_NOT_FOUND"},
		{[]string{"video", "show", "--attach", strings.Repeat("a", 52)}, 3, "INPUT_NOT_FOUND"},
	} {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		if code != c.code || errCode(env) != c.err {
			t.Errorf("%v: exit %d, %v", c.args, code, env)
		}
	}
}
