package fsx

import "os"

func wrap(from, to string, err error) error {
	if err == nil {
		return nil
	}
	return &os.LinkError{Op: "move", Old: from, New: to, Err: err}
}
