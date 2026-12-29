package fsx

import (
	"errors"

	"golang.org/x/sys/unix"
)

func move(from, to string) error {
	return wrap(from, to, unix.RenamexNp(from, to, unix.RENAME_EXCL))
}

func crossDevice(err error) bool { return errors.Is(err, unix.EXDEV) }
