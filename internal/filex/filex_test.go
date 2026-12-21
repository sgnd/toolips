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
