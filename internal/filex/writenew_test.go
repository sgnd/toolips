package filex

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func writeText(s string) func(io.Writer) error {
	return func(w io.Writer) error { _, err := io.WriteString(w, s); return err }
}

func TestWriteNewKeepsAFileThatAppears(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	defer func(f func()) { BeforePlace = f }(BeforePlace)
	BeforePlace = func() { _ = os.WriteFile(out, []byte("theirs"), 0o600) }
	if err := WriteNew(out, 0o600, writeText("ours")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(out); string(b) != "theirs" {
		t.Fatalf("replaced: %q", b)
	}
	if ents, _ := os.ReadDir(filepath.Dir(out)); len(ents) != 1 {
		t.Fatalf("left %v", ents)
	}
}

// On a drive whose rename cannot refuse, a hard link places the file; the
// link refuses an existing file too; with neither the error says so.
func TestWriteNewFallsBackToALink(t *testing.T) {
	defer func(m func(string, string) error, l func(string, string) error) { moveNew, linkNew = m, l }(moveNew, linkNew)
	moveNew = func(string, string) error { return &os.LinkError{Op: "move", Err: syscall.EINVAL} }
	d := t.TempDir()
	out := filepath.Join(d, "out")
	if err := WriteNew(out, 0o600, writeText("ours")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "ours" {
		t.Fatalf("got %q", b)
	}
	if ents, _ := os.ReadDir(d); len(ents) != 1 {
		t.Fatalf("left %v", ents)
	}
	if err := WriteNew(out, 0o600, writeText("again")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("link onto a file: %v", err)
	}
	linkNew = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EPERM} }
	other := filepath.Join(d, "other")
	if err := WriteNew(other, 0o600, writeText("x")); !errors.Is(err, ErrNoSafePlace) {
		t.Fatalf("neither: %v", err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatal("wrote with no safe way to place it")
	}
}

// The file WriteNew writes is known to the Ctrl-C clean-up: a stop in the
// middle leaves no part of it behind.
func TestCancelRemovesAWriteNewFile(t *testing.T) {
	parent := t.TempDir()
	inWrite, goOn := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- WriteNew(filepath.Join(parent, "out"), 0o600, func(w io.Writer) error {
			if _, err := io.WriteString(w, "half of the plaintext"); err != nil {
				return err
			}
			close(inWrite)
			<-goOn
			_, err := io.WriteString(w, " and the rest")
			return err
		})
	}()
	<-inWrite
	if left := cancelNow(); len(left) != 0 {
		t.Errorf("folders left: %v", left)
	}
	close(goOn)
	if err := <-result; !errors.Is(err, os.ErrClosed) {
		t.Errorf("the write gave %v, want os.ErrClosed", err)
	}
	if ents, _ := os.ReadDir(parent); len(ents) != 0 {
		t.Errorf("left %v", ents)
	}
}
