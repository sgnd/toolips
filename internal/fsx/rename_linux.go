package fsx

import (
	"errors"

	"golang.org/x/sys/unix"
)

func move(from, to string) error {
	return wrap(from, to, unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE))
}

func crossDevice(err error) bool { return errors.Is(err, unix.EXDEV) }
