//go:build unix

package filex

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A written folder and file get the mode that the user's umask leaves.
func TestStageDirHonoursTheUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	out := filepath.Join(t.TempDir(), "out")
	err := StageDir(out, func(dir string) error {
		return Write(filepath.Join(dir, "a.txt"), Mode, func(w io.Writer) error { return nil })
	})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{out: 0o700, filepath.Join(out, "a.txt"): 0o600} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o under umask 077; want %o", p, got, want)
		}
	}
}
