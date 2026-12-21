//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Written files get the mode that the user's umask leaves of 0644.
func TestWritesHonourTheUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	asCaller(t, false)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	qr := filepath.Join(dir, "q.png")
	for _, args := range [][]string{
		{"agent", "skill", "install"},
		{"image", "qr", "create", "x", "--to", qr},
	} {
		if code := runCaptured(t, append(args, "-o", "json")); code != 0 {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
	for _, p := range append(skillPaths(dir), qr) {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Errorf("%s: mode %o under umask 077; want 600", p, got)
		}
	}
}
