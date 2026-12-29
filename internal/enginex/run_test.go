//go:build !windows

package enginex

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tempRuns(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "runs")
	old := RunsRoot
	RunsRoot = func() (string, error) { return root, nil }
	t.Cleanup(func() { RunsRoot = old })
	return root
}

func TestRunIDsAreRandomAndPathSafe(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		id := NewID()
		if !idPattern.MatchString(id) || seen[id] {
			t.Fatalf("id %q", id)
		}
		seen[id] = true
	}
}

func TestRunIDsThatAreNotIDsNameNoRun(t *testing.T) {
	tempRuns(t)
	for _, id := range []string{"", "..", "../x", "/etc/passwd", NewID() + "/..", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", NewID()} {
		if _, err := Look(id); !errors.Is(err, ErrNoRun) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestRunsFolderMustBeSafe(t *testing.T) {
	root := tempRuns(t)
	if _, err := List(); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(root); st.Mode().Perm() != 0o700 {
		t.Errorf("mode %v", st.Mode())
	}
	if err := os.Chmod(root, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := List(); !errors.Is(err, ErrUnsafeDir) {
		t.Errorf("world-writable: %v", err)
	}
	if _, _, err := Start("x", "/bin/true", nil); !errors.Is(err, ErrUnsafeDir) {
		t.Errorf("start: %v", err)
	}
	_ = os.Chmod(root, 0o700)
	_ = os.Remove(root)
	if err := os.Symlink(t.TempDir(), root); err != nil {
		t.Fatal(err)
	}
	if _, err := List(); !errors.Is(err, ErrUnsafeDir) {
		t.Errorf("symlink: %v", err)
	}
}

// A run that ended is done or failed by its exit code, lost without one,
// and removed after seven days.
func TestRunStatesAndPrune(t *testing.T) {
	root := tempRuns(t)
	mk := func(started time.Time, exit string) string {
		t.Helper()
		if _, err := runsDir(); err != nil {
			t.Fatal(err)
		}
		r := Run{ID: NewID(), Command: "video convert", Started: started}
		dir := filepath.Join(root, r.ID)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "lock"), nil, 0o600)
		if err := writeRecord(dir, r); err != nil {
			t.Fatal(err)
		}
		if exit != "" {
			_ = os.WriteFile(filepath.Join(dir, "exit"), []byte(exit), 0o600)
		}
		return r.ID
	}
	now := time.Now()
	done, failed, lost, old := mk(now, "0"), mk(now, "3"), mk(now, ""), mk(now.Add(-8*24*time.Hour), "0")
	for id, want := range map[string]string{done: StateDone, failed: StateFailed, lost: StateLost} {
		if r, err := Look(id); err != nil || r.State != want {
			t.Errorf("%s: %+v %v, want %s", id, r, err, want)
		}
	}
	runs, err := List()
	if err != nil || len(runs) != 3 {
		t.Fatalf("%v %v", runs, err)
	}
	if _, err := Look(old); !errors.Is(err, ErrNoRun) {
		t.Errorf("an eight-day-old run stays: %v", err)
	}
	if err := RemoveRun(done); err != nil {
		t.Fatal(err)
	}
	if _, err := Stop(failed); err != nil {
		t.Errorf("stop of an ended run: %v", err)
	}
}

// The child finds its record when it starts, however late the starter
// records the PID: here the starter waits until the child has ended.
func TestRunRecordIsThereBeforeTheChild(t *testing.T) {
	root := tempRuns(t)
	script := filepath.Join(t.TempDir(), "child")
	body := "#!/bin/sh\n[ -e '" + root + "'/\"$" + RunEnv + "\"/run.json ] && echo found\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	old := afterSpawn
	t.Cleanup(func() { afterSpawn = old })
	afterSpawn = func() {
		ents, _ := os.ReadDir(root)
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if len(ents) == 1 && !held(filepath.Join(root, ents[0].Name(), "lock")) {
				return
			}
			ents, _ = os.ReadDir(root)
		}
	}
	r, c, err := Start("test", script, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	stdout, _, err := Answer(r.ID)
	if err != nil || string(stdout) != "found\n" {
		t.Errorf("the child did not find its record: %q %v", stdout, err)
	}
	if got, _ := Look(r.ID); got.PID != c.Process.Pid {
		t.Errorf("record PID %d, want %d", got.PID, c.Process.Pid)
	}
}
