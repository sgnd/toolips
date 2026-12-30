// Package filex writes output files and folders so that a write that fails
// part of the way, or a run that is stopped (see Cancel), leaves nothing
// behind.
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
	"slices"
	"strings"

	"github.com/sgnd/toolips/internal/fsx"
	"sync"
	"time"
)

// A write happens in a staging folder beside its output, named stagePrefix
// and 16 hex digits. A file that a write replaces waits in a folder named
// asidePrefix and 16 hex digits until the write is done; when it cannot be
// put back after a failure, that folder is kept and the error names it.
const (
	stagePrefix = ".toolips-stage-"
	asidePrefix = ".toolips-aside-"
)

// staleAfter is the age from which a staging folder belongs to no live run:
// one that a run left when it was killed. Tests change it.
var staleAfter = time.Hour

// mu guards staging, open and swept. It is held while a staging folder is
// made, while a file in one is opened or closed, and while files move out
// of one, so Cancel finds every staging folder and never stops a move half
// done.
var (
	mu      sync.Mutex
	staging = map[string]struct{}{}   // the staging folders of this run
	open    = map[*os.File]struct{}{} // the files Write holds open in them
	swept   = map[string]bool{}       // the folders swept in this run
)

// removeAll is os.RemoveAll; tests replace it to make a removal fail.
var removeAll = os.RemoveAll

// Cancel removes every staging folder of this run, for a run that is being
// stopped by a signal, and returns the folders it could not remove (on
// Windows a file that another part of toolips still holds open cannot be
// removed). It returns with mu held, so no staging folder is made and no
// move starts after it; the caller ends the process.
func Cancel() []string {
	mu.Lock()
	return removeStaging()
}

// removeStaging closes the files that Write holds open, so that they can be
// removed on every system, then removes every staging folder. It returns the
// folders it could not remove, sorted. mu must be held.
func removeStaging() []string {
	for f := range open {
		_ = f.Close()
		delete(open, f)
	}
	var left []string
	for dir := range staging {
		if err := removeAll(dir); err != nil {
			left = append(left, dir)
		}
	}
	slices.Sort(left)
	return left
}

// newStage makes a staging folder with mode perm in parent and records it.
// Before the first one in parent it sweeps parent (see sweep). An error
// names meant, the output the folder is for.
func newStage(parent, meant string, perm fs.FileMode) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if !swept[parent] {
		swept[parent] = true
		sweep(parent)
	}
	dir, err := mkdirIn(parent, meant, stagePrefix, perm)
	if err == nil {
		staging[dir] = struct{}{}
	}
	return dir, err
}

// dropStage removes a staging folder and forgets it.
func dropStage(dir string) {
	mu.Lock()
	defer mu.Unlock()
	delete(staging, dir)
	_ = os.RemoveAll(dir)
}

// locked runs fn with mu held: a move that Cancel must not cut in half.
func locked(fn func() error) error {
	mu.Lock()
	defer mu.Unlock()
	return fn()
}

// sweep removes the staging folders in parent that a killed run left: a
// folder (not a link) whose name is stagePrefix and 16 hex digits, last
// changed staleAfter ago or longer. A younger one may belong to a run that
// is still going. Folders of replaced files (asidePrefix) are never removed.
// Errors are ignored: the sweep only tidies.
func sweep(parent string) {
	ents, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !isStageName(e.Name()) || e.Type()&fs.ModeType != fs.ModeDir {
			continue
		}
		dir := filepath.Join(parent, e.Name())
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || time.Since(fi.ModTime()) < staleAfter {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

// isStageName says whether name is the name of a staging folder.
func isStageName(name string) bool {
	h, ok := strings.CutPrefix(name, stagePrefix)
	if !ok || len(h) != 16 {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil && strings.ToLower(h) == h
}

// Scratch makes a private staging folder beside out for files that a run
// needs only while it runs, and returns it with the function that removes
// it. Cancel removes it too.
func Scratch(out string) (string, func(), error) {
	if err := ensureParent(out); err != nil {
		return "", nil, err
	}
	dir, err := newStage(filepath.Dir(out), out, 0o700)
	if err != nil {
		return "", nil, err
	}
	return dir, func() { dropStage(dir) }, nil
}

// Mode is the mode of a written file before the user's umask.
const Mode fs.FileMode = 0o644

// ensureParent makes the folder that path goes in, with the folders above
// it that are missing. When that fails, the error says the folder is
// missing, not only why it could not be made.
func ensureParent(path string) error {
	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return nil
	}
	err := os.MkdirAll(dir, 0o755)
	var pe *fs.PathError
	if errors.As(err, &pe) {
		if _, statErr := os.Stat(pe.Path); errors.Is(statErr, fs.ErrNotExist) {
			pe.Err = fmt.Errorf("the folder does not exist and could not be made (%w)", pe.Err)
		}
	}
	return err
}

// Stage writes outFile through write, which writes the whole file to the path
// it is given: a file in a new private folder beside outFile. Only when write
// returns without an error is that file renamed to outFile, so a write that
// fails or panics part of the way leaves no output. The folder is removed in
// every case, also while a panic passes through. An error on a path inside
// the folder names outFile, the file that was meant.
func Stage(outFile string, write func(tmp string) error) error {
	return stage(outFile, write, os.Rename)
}

func stage(outFile string, write func(tmp string) error, place func(tmp, outFile string) error) error {
	if err := ensureParent(outFile); err != nil {
		return err
	}
	dir, err := newStage(filepath.Dir(outFile), outFile, 0o700)
	if err != nil {
		return err
	}
	defer dropStage(dir)
	tmp := filepath.Join(dir, filepath.Base(outFile))
	if err := write(tmp); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) && strings.HasPrefix(pe.Path, dir) {
			return &fs.PathError{Op: pe.Op, Path: outFile, Err: pe.Err}
		}
		return err
	}
	return locked(func() error { return place(tmp, outFile) })
}

// Write is Stage for a writer: write puts the whole file into w. The file
// is created with perm, less the user's umask.
func Write(outFile string, perm fs.FileMode, write func(w io.Writer) error) error {
	return Stage(outFile, func(tmp string) error {
		f, err := openTracked(tmp, perm)
		if err != nil {
			return err
		}
		err = write(f)
		if cerr := closeTracked(f); err == nil {
			err = cerr
		}
		return err
	})
}

// WriteNew is Write for an output that must not exist: the finished file
// reaches outFile only through a rename that refuses an existing file, so a
// file that appears there while write runs is kept (an error that
// errors.Is fs.ErrExist). On a drive whose rename cannot refuse (exFAT,
// some network drives) a hard link, which refuses too, is tried; when
// neither works the error is ErrNoSafePlace and nothing is written.
func WriteNew(outFile string, perm fs.FileMode, write func(w io.Writer) error) error {
	return stage(outFile, func(tmp string) error {
		f, err := openTracked(tmp, perm)
		if err != nil {
			return err
		}
		err = write(f)
		if cerr := closeTracked(f); err == nil {
			err = cerr
		}
		if err == nil {
			BeforePlace()
		}
		return err
	}, placeNew)
}

// ErrNoSafePlace is a drive on which a file can be placed only by a rename
// that would replace an existing one.
var ErrNoSafePlace = errors.New("this drive cannot place a file without the risk of replacing one; use --overwrite or another drive")

// BeforePlace runs when a WriteNew file is written and about to be placed.
// Tests make a file appear at the output there.
var BeforePlace = func() {}

// moveNew and linkNew are the two ways placeNew tries; tests replace them.
var (
	moveNew = fsx.Move
	linkNew = os.Link
)

func placeNew(tmp, outFile string) error {
	err := moveNew(tmp, outFile)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	lerr := linkNew(tmp, outFile)
	if lerr == nil {
		_ = os.Remove(tmp)
		return nil
	}
	if errors.Is(lerr, fs.ErrExist) {
		return lerr
	}
	return fmt.Errorf("%w (%s: rename: %v; link: %v)", ErrNoSafePlace, outFile, err, lerr)
}

// openTracked creates the file path for Write and records it, so Cancel can
// close it before it removes its folder.
func openTracked(path string, perm fs.FileMode) (*os.File, error) {
	mu.Lock()
	defer mu.Unlock()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err == nil {
		open[f] = struct{}{}
	}
	return f, err
}

// closeTracked closes a file of openTracked and forgets it. A file that
// Cancel closed already gives os.ErrClosed.
func closeTracked(f *os.File) error {
	mu.Lock()
	defer mu.Unlock()
	delete(open, f)
	return f.Close()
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
	dir, err := newStage(where, outDir, 0o755)
	if err != nil {
		return err
	}
	defer dropStage(dir)
	if err := write(dir); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) && strings.HasPrefix(pe.Path, dir) {
			return &fs.PathError{Op: pe.Op, Path: outDir, Err: pe.Err}
		}
		return err
	}
	return locked(func() error {
		if fresh {
			return os.Rename(dir, outDir)
		}
		return replaceFiles(dir, outDir)
	})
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
	aside, err := mkdirIn(outDir, outDir, asidePrefix, 0o755)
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

// mkdirIn makes a new, empty folder with mode perm (less the umask) in
// parent, named prefix and 16 random hex digits. An error names meant, the
// output the folder is for.
func mkdirIn(parent, meant, prefix string, perm fs.FileMode) (string, error) {
	for range 10 {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		dir := filepath.Join(parent, prefix+hex.EncodeToString(b))
		err := os.Mkdir(dir, perm)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", &fs.PathError{Op: "write", Path: meant, Err: errors.Unwrap(err)}
		}
	}
	return "", &fs.PathError{Op: "write", Path: meant, Err: fs.ErrExist}
}
