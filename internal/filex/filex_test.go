package filex

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteWritesTheWholeFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "out.txt")
	if err := Write(p, Mode, func(w io.Writer) error { _, err := io.WriteString(w, "done"); return err }); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "done" {
		t.Errorf("%q, %v", b, err)
	}
}

// A write that fails part of the way leaves nothing in the folder.
func TestWriteThatFailsLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	boom := errors.New("boom")
	err := Write(filepath.Join(dir, "out.txt"), Mode, func(w io.Writer) error {
		_, _ = io.WriteString(w, "half")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("got %v, want the write's error", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("left %v", ents)
	}
}

// An error on the temporary file names the file that was meant.
func TestStageNamesTheOutputInAnError(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.txt")
	err := Stage(out, func(tmp string) error {
		return &fs.PathError{Op: "open", Path: tmp, Err: fs.ErrPermission}
	})
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Path != out {
		t.Errorf("got %v, want an error on %s", err, out)
	}
}

// dirState is the files of dir and their text, a folder as "<folder>".
func dirState(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() {
			got[e.Name()] = "<folder>"
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = string(b)
	}
	return got
}

// filledDir is a folder out in a new temporary folder holding files.
func filledDir(t *testing.T, files map[string]string) (parent, out string) {
	t.Helper()
	parent = t.TempDir()
	out = filepath.Join(parent, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if body == "<folder>" {
			if err := os.MkdirAll(filepath.Join(out, name, "inside"), 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return parent, out
}

// writeFiles is a write for StageDir that writes files.
func writeFiles(files map[string]string) func(string) error {
	return func(dir string) error {
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				return err
			}
		}
		return nil
	}
}

func sameState(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %v, want %v", what, got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %v, want %v", what, got, want)
			return
		}
	}
}

// Into a folder that exists, the new files replace the files of the same
// name; the other files stay, and nothing is left beside the folder.
func TestStageDirIntoAFilledFolder(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b"})); err != nil {
		t.Fatal(err)
	}
	sameState(t, "the folder", dirState(t, out), map[string]string{"a.txt": "new a", "b.txt": "new b", "keep.txt": "keep"})
	sameState(t, "beside the folder", dirState(t, parent), map[string]string{"out": "<folder>"})
}

// A file whose name is a folder in the output folder stops the write before
// any file is moved.
func TestStageDirRefusesToReplaceAFolder(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "b.txt": "<folder>", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b"})); err == nil {
		t.Fatal("a file replaced a folder")
	}
	sameState(t, "the folder", dirState(t, out), before)
	sameState(t, "beside the folder", dirState(t, parent), map[string]string{"out": "<folder>"})
}

// A move that fails part of the way puts back the files it replaced.
func TestStageDirMoveThatFailsLeavesTheFolderAsItWas(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "b.txt": "old b", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	boom := errors.New("boom")
	rename = func(from, to string) error {
		if to == filepath.Join(out, "b.txt") {
			return boom
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b", "c.txt": "new c"})); !errors.Is(err, boom) {
		t.Fatalf("got %v, want the move's error", err)
	}
	sameState(t, "the folder", dirState(t, out), before)
	sameState(t, "beside the folder", dirState(t, parent), map[string]string{"out": "<folder>"})
}
