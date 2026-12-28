//go:build !windows

package netx

import (
	"errors"
	"syscall"
)

// refused says whether a connection was refused by the far side.
func refused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }
