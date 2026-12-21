// Package filex writes output files and folders so that a write that fails
// part of the way leaves nothing behind.
package filex

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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
// the folder it is given. Only when write returns without an error do the
// files reach outDir. When outDir does not exist, write gets a new folder
// beside it, which is then renamed to outDir. When it exists (a run with
// --overwrite, or a link to a folder elsewhere), write gets a new hidden
// folder inside it, and its files replace the files of the same name in
// outDir (see replaceFiles): every move stays inside outDir, so its parent
// need not be writable and no move crosses a volume. A write or a move that
// fails or panics part of the way leaves outDir as it was, without the
// staging folder. The staging folder is made with the mode of a folder that
// os.MkdirAll would make, less the user's umask.
func StageDir(outDir string, write func(dir string) error) error {
	if err := ensureParent(outDir); err != nil {
		return err
	}
	_, err := os.Lstat(outDir)
	fresh := errors.Is(err, fs.ErrNotExist)
	if err != nil && !fresh {
		return err
	}
	where := outDir
	if fresh {
		where = filepath.Dir(outDir)
	}
	dir, err := mkdirIn(where, outDir)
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
	if fresh {
		return os.Rename(dir, outDir)
	}
	return replaceFiles(dir, outDir)
}

// errFolderInTheWay is the error for a file whose name is a folder in the
// output folder.
var errFolderInTheWay = errors.New("a folder has this name")

// replaceFiles moves the files of dir into outDir. Before the first move it
// checks that no file would replace a folder. A file of outDir with the same
// name as a new one is moved aside into a new hidden folder in outDir first,
// and removed once every new file is in place; the other files of outDir
// stay. When a move fails, the new files are taken out and the files moved
// aside are put back, also while a panic passes through. Should putting one
// back fail too, the folder they wait in is kept, and the error names it.
func replaceFiles(dir, outDir string) (err error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		dst := filepath.Join(outDir, e.Name())
		fi, err := os.Lstat(dst)
		if err == nil && fi.IsDir() {
			return &fs.PathError{Op: "write", Path: dst, Err: errFolderInTheWay}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	aside, err := mkdirIn(outDir, outDir)
	if err != nil {
		return err
	}
	var movedAside, placed []string
	done := false
	defer func() {
		if !done {
			for _, name := range placed {
				_ = os.Remove(filepath.Join(outDir, name))
			}
			kept := false
			for _, name := range movedAside {
				if os.Rename(filepath.Join(aside, name), filepath.Join(outDir, name)) != nil {
					kept = true
				}
			}
			if kept {
				if err != nil {
					err = fmt.Errorf("%w; the files it replaced are in %s", err, aside)
				}
				return
			}
		}
		_ = os.RemoveAll(aside)
	}()
	for _, e := range ents {
		name := e.Name()
		dst := filepath.Join(outDir, name)
		if _, err := os.Lstat(dst); err == nil {
			if err := rename(dst, filepath.Join(aside, name)); err != nil {
				return err
			}
			movedAside = append(movedAside, name)
		}
		if err := rename(filepath.Join(dir, name), dst); err != nil {
			return err
		}
		placed = append(placed, name)
	}
	done = true
	return nil
}

// rename is os.Rename; tests replace it to make a move fail.
var rename = os.Rename

// mkdirIn makes a new, empty folder with a random hidden name in parent. An
// error names meant, the output the folder is for.
func mkdirIn(parent, meant string) (string, error) {
	for range 10 {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		dir := filepath.Join(parent, ".toolips-"+hex.EncodeToString(b))
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", &fs.PathError{Op: "write", Path: meant, Err: errors.Unwrap(err)}
		}
	}
	return "", &fs.PathError{Op: "write", Path: meant, Err: fs.ErrExist}
}
