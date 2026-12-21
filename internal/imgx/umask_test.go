//go:build unix

package imgx_test

import (
	"image"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/sgnd/toolips/internal/imgx"
)

// A written image gets the mode that the user's umask leaves of 0644.
func TestSaveHonoursTheUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	p := filepath.Join(t.TempDir(), "out.png")
	if err := imgx.Save(p, image.NewRGBA(image.Rect(0, 0, 4, 4)), imgx.FormatPNG, 0); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("mode %o under umask 077; want 600", got)
	}
}
