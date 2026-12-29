package fsx

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Without MOVEFILE_REPLACE_EXISTING, MoveFileEx fails when to exists.
func move(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return wrap(from, to, err)
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return wrap(from, to, err)
	}
	return wrap(from, to, windows.MoveFileEx(f, t, 0))
}

func crossDevice(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }
