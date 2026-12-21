// Package filex writes output files and folders so that a write that fails
// part of the way leaves nothing behind.
package filex

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Mode is the mode of a written file before the user's umask.
const Mode fs.FileMode = 0o644

// ensureParent makes the folder that path goes in.
func ensureParent(path string) error {
	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}

// Stage writes outFile through write, which writes the whole file to the path
// it is given: a file in a new private folder beside outFile. Only when write
// returns without an error is that file renamed to outFile, so a write that
// fails or panics part of the way leaves no output. The folder is removed in
// every case, also while a panic passes through. An error on a path inside
// the folder names outFile, the file that was meant.
func Stage(outFile string, write func(tmp string) error) error {
	if err := ensureParent(outFile); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(outFile), ".toolips-")
	if err != nil {
		return &fs.PathError{Op: "write", Path: outFile, Err: errors.Unwrap(err)}
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, filepath.Base(outFile))
	if err := write(tmp); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) && strings.HasPrefix(pe.Path, dir) {
			return &fs.PathError{Op: pe.Op, Path: outFile, Err: pe.Err}
		}
		return err
	}
	return os.Rename(tmp, outFile)
}

// Write is Stage for a writer: write puts the whole file into w. The file
// is created with perm, less the user's umask.
func Write(outFile string, perm fs.FileMode, write func(w io.Writer) error) error {
	return Stage(outFile, func(tmp string) error {
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err != nil {
			return err
		}
		err = write(f)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	})
}
