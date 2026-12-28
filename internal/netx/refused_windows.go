package netx

import (
	"errors"

	"golang.org/x/sys/windows"
)

// refused says whether a connection was refused by the far side.
func refused(err error) bool { return errors.Is(err, windows.WSAECONNREFUSED) }
