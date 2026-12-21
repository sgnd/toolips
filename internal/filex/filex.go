// Package filex writes output files and folders so that a write that fails
// part of the way leaves nothing behind.
package filex

import (
	"crypto/rand"
	"encoding/hex"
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

// StageDir writes the files of outDir through write, which writes them into
// the folder it is given: a new folder beside outDir. Only when write returns
// without an error do the files reach outDir: the new folder is renamed to
// outDir when outDir does not exist, or each file is moved into outDir when
// it does (a run with --overwrite). A write that fails or panics part of the
// way leaves outDir as it was. The staging folder is made with the mode of a
// folder that os.MkdirAll would make, less the user's umask.
func StageDir(outDir string, write func(dir string) error) error {
	if err := ensureParent(outDir); err != nil {
		return err
	}
	dir, err := mkdirBeside(outDir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := write(dir); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) && strings.HasPrefix(pe.Path, dir) {
			return &fs.PathError{Op: pe.Op, Path: outDir, Err: pe.Err}
		}
		return err
	}
	if _, err := os.Lstat(outDir); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(dir, outDir)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if err := os.Rename(filepath.Join(dir, e.Name()), filepath.Join(outDir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// mkdirBeside makes a new, empty folder with a random name beside path.
func mkdirBeside(path string) (string, error) {
	for range 10 {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		dir := filepath.Join(filepath.Dir(path), ".toolips-"+hex.EncodeToString(b))
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", &fs.PathError{Op: "write", Path: path, Err: errors.Unwrap(err)}
		}
	}
	return "", &fs.PathError{Op: "write", Path: path, Err: fs.ErrExist}
}
