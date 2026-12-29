//go:build !windows

package enginex

import (
	"io/fs"
	"os"
	"syscall"
)

// ownedByMe says whether this user owns the file of st.
func ownedByMe(st fs.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(s.Uid) == os.Getuid()
}
