package filex

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestWriteWritesTheWholeFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "out.txt")
	if err := Write(p, Mode, func(w io.Writer) error { _, err := io.WriteString(w, "done"); return err }); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "done" {
		t.Errorf("%q, %v", b, err)
	}
}

// A write that fails part of the way leaves nothing in the folder.
func TestWriteThatFailsLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	boom := errors.New("boom")
	err := Write(filepath.Join(dir, "out.txt"), Mode, func(w io.Writer) error {
		_, _ = io.WriteString(w, "half")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("got %v, want the write's error", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("left %v", ents)
	}
}

// An error on the temporary file names the file that was meant.
func TestStageNamesTheOutputInAnError(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.txt")
	err := Stage(out, func(tmp string) error {
		return &fs.PathError{Op: "open", Path: tmp, Err: fs.ErrPermission}
	})
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Path != out {
		t.Errorf("got %v, want an error on %s", err, out)
	}
}

// dirState is the files of dir and their text, a folder as "<folder>".
func dirState(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() {
			got[e.Name()] = "<folder>"
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = string(b)
	}
	return got
}

// filledDir is a folder out in a new temporary folder holding files.
func filledDir(t *testing.T, files map[string]string) (parent, out string) {
	t.Helper()
	parent = t.TempDir()
	out = filepath.Join(parent, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if body == "<folder>" {
			if err := os.MkdirAll(filepath.Join(out, name, "inside"), 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return parent, out
}

// writeFiles is a write for StageDir that writes files.
func writeFiles(files map[string]string) func(string) error {
	return func(dir string) error {
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				return err
			}
		}
		return nil
	}
}

func sameState(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %v, want %v", what, got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %v, want %v", what, got, want)
			return
		}
	}
}

// Into a folder that exists, the new files replace the files of the same
// name; the other files stay, and nothing is left beside the folder.
func TestStageDirIntoAFilledFolder(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b"})); err != nil {
		t.Fatal(err)
	}
	sameState(t, "the folder", dirState(t, out), map[string]string{"a.txt": "new a", "b.txt": "new b", "keep.txt": "keep"})
	sameState(t, "beside the folder", dirState(t, parent), map[string]string{"out": "<folder>"})
}

// A file whose name is a folder in the output folder stops the write before
// any file is moved.
func TestStageDirRefusesToReplaceAFolder(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "b.txt": "<folder>", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b"})); err == nil {
		t.Fatal("a file replaced a folder")
	}
	sameState(t, "the folder", dirState(t, out), before)
	sameState(t, "beside the folder", dirState(t, parent), map[string]string{"out": "<folder>"})
}

// A move that fails part of the way puts back the files it replaced.
func TestStageDirMoveThatFailsLeavesTheFolderAsItWas(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "b.txt": "old b", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	boom := errors.New("boom")
	rename = func(from, to string) error {
		if to == filepath.Join(out, "b.txt") {
			return boom
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b", "c.txt": "new c"})); !errors.Is(err, boom) {
		t.Fatalf("got %v, want the move's error", err)
	}
	sameState(t, "the folder", dirState(t, out), before)
	sameState(t, "beside the folder", dirState(t, parent), map[string]string{"out": "<folder>"})
}

// lockParent makes parent not writable for the rest of the test, as a home
// folder or the root of a mounted volume is. Windows does not take a folder's
// write bit from os.Chmod, and a user that writes anywhere (root) ignores it:
// the test is skipped there.
func lockParent(t *testing.T, parent string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("os.Chmod does not make a folder read-only on Windows")
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	probe := filepath.Join(parent, "probe")
	if err := os.Mkdir(probe, 0o755); err == nil {
		_ = os.Remove(probe)
		t.Skip("this user writes into a read-only folder")
	}
}

// Into a folder that exists under a parent that is not writable, the new
// files are written; nothing is left in the folder but the files.
func TestStageDirUnderAReadOnlyParent(t *testing.T) {
	parent, out := filledDir(t, map[string]string{"keep.txt": "keep"})
	lockParent(t, parent)
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a"})); err != nil {
		t.Fatal(err)
	}
	sameState(t, "the folder", dirState(t, out), map[string]string{"a.txt": "new a", "keep.txt": "keep"})
}

// With --overwrite into a folder under a parent that is not writable, the
// new files replace the files of the same name and the other files stay.
func TestStageDirOverwriteUnderAReadOnlyParent(t *testing.T) {
	parent, out := filledDir(t, map[string]string{"a.txt": "old a", "keep.txt": "keep"})
	lockParent(t, parent)
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b"})); err != nil {
		t.Fatal(err)
	}
	sameState(t, "the folder", dirState(t, out), map[string]string{"a.txt": "new a", "b.txt": "new b", "keep.txt": "keep"})
}

// An output folder that is a link to a folder elsewhere (another volume) is
// written through the link: the files are staged in the real folder, so no
// move leaves it, and nothing is left beside the link.
func TestStageDirThroughALink(t *testing.T) {
	_, real := filledDir(t, map[string]string{"a.txt": "old a", "keep.txt": "keep"})
	parent := t.TempDir()
	link := filepath.Join(parent, "out")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot make a link here: %v", err)
	}
	realDir, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	err = StageDir(link, func(dir string) error {
		where, err := filepath.EvalSymlinks(filepath.Dir(dir))
		if err != nil {
			return err
		}
		if where != realDir {
			t.Errorf("staged in %s, want a folder in %s", where, realDir)
		}
		return writeFiles(map[string]string{"a.txt": "new a"})(dir)
	})
	if err != nil {
		t.Fatal(err)
	}
	sameState(t, "the folder", dirState(t, real), map[string]string{"a.txt": "new a", "keep.txt": "keep"})
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link is gone or replaced: %v", err)
	}
	if ents, _ := os.ReadDir(parent); len(ents) != 1 {
		t.Errorf("beside the link: %v", ents)
	}
}

// A move that fails part of the way, under a parent that is not writable,
// leaves the folder as it was and no staging folder in it.
func TestStageDirMoveThatFailsUnderAReadOnlyParent(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "b.txt": "old b", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	lockParent(t, parent)
	boom := errors.New("boom")
	rename = func(from, to string) error {
		if to == filepath.Join(out, "b.txt") {
			return boom
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := StageDir(out, writeFiles(map[string]string{"a.txt": "new a", "b.txt": "new b", "c.txt": "new c"})); !errors.Is(err, boom) {
		t.Fatalf("got %v, want the move's error", err)
	}
	sameState(t, "the folder", dirState(t, out), before)
}

// A write that panics part of the way, under a parent that is not writable,
// leaves the folder as it was and no staging folder in it.
func TestStageDirWriteThatPanicsUnderAReadOnlyParent(t *testing.T) {
	before := map[string]string{"a.txt": "old a", "keep.txt": "keep"}
	parent, out := filledDir(t, before)
	lockParent(t, parent)
	defer func() {
		if recover() == nil {
			t.Error("the panic did not pass through")
		}
		sameState(t, "the folder", dirState(t, out), before)
	}()
	_ = StageDir(out, func(dir string) error {
		if err := writeFiles(map[string]string{"a.txt": "half"})(dir); err != nil {
			return err
		}
		panic("boom")
	})
}

// old makes the folder parent/name, with a file in it, last changed two
// hours ago.
func old(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "half.png"), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(dir, then, then); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A write sweeps the staging folders that a killed run left in the folder
// it writes to: an old folder named as toolips names them. It leaves a
// young one (a run may still use it), a folder of replaced files, any other
// name, a link, and other folders.
func TestAWriteSweepsOldStagingFolders(t *testing.T) {
	parent, other := t.TempDir(), t.TempDir()
	stale := old(t, parent, stagePrefix+"0123456789abcdef")
	young := filepath.Join(parent, stagePrefix+"fedcba9876543210")
	if err := os.Mkdir(young, 0o755); err != nil {
		t.Fatal(err)
	}
	kept := []string{
		young,
		old(t, parent, asidePrefix+"0123456789abcdef"),
		old(t, parent, stagePrefix+"0123456789ABCDEE"), // upper case: not a name toolips makes
		old(t, parent, stagePrefix+"notes"),
		old(t, parent, ".toolips-0123456789abcdef"),
		old(t, other, stagePrefix+"0123456789abcdef"),
	}
	target := old(t, other, "target")
	link := filepath.Join(parent, stagePrefix+"aaaaaaaaaaaaaaaa")
	if err := os.Symlink(target, link); err == nil {
		kept = append(kept, link, filepath.Join(target, "half.png"))
	}
	if err := Write(filepath.Join(parent, "out.txt"), Mode, func(w io.Writer) error { _, err := io.WriteString(w, "x"); return err }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(stale); err == nil {
		t.Errorf("%s was left", filepath.Base(stale))
	}
	for _, p := range kept {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
}

// The names of the staging folders are the ones the sweep takes.
func TestStagingFoldersHaveTheSweptName(t *testing.T) {
	parent := t.TempDir()
	var seen []string
	err := Stage(filepath.Join(parent, "a.txt"), func(tmp string) error {
		seen = append(seen, filepath.Base(filepath.Dir(tmp)))
		return os.WriteFile(tmp, []byte("a"), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = StageDir(filepath.Join(parent, "out"), func(dir string) error {
		seen = append(seen, filepath.Base(dir))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dir, remove, err := Scratch(filepath.Join(parent, "b.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	seen = append(seen, filepath.Base(dir))
	remove()
	for _, name := range seen {
		if !isStageName(name) {
			t.Errorf("staging folder %q does not have the swept name", name)
		}
	}
	if len(seen) != 3 {
		t.Errorf("saw %d staging folders, want 3", len(seen))
	}
}

// cancelNow is Cancel for a test: it removes the staging folders and lets
// go of the lock again, so the test can go on.
func cancelNow() []string {
	mu.Lock()
	defer mu.Unlock()
	return removeStaging()
}

// A stop closes the file that Write holds open before it removes its
// staging folder, so the removal works also where an open file cannot be
// removed (Windows). The write then fails and leaves no output.
func TestCancelClosesTheOpenFileAndRemovesItsFolder(t *testing.T) {
	parent := t.TempDir()
	inWrite, goOn := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- Write(filepath.Join(parent, "out.txt"), Mode, func(w io.Writer) error {
			if _, err := io.WriteString(w, "half"); err != nil {
				return err
			}
			close(inWrite)
			<-goOn
			_, err := io.WriteString(w, " and the rest")
			return err
		})
	}()
	<-inWrite
	if left := cancelNow(); len(left) != 0 {
		t.Errorf("folders left: %v", left)
	}
	close(goOn)
	if err := <-result; !errors.Is(err, os.ErrClosed) {
		t.Errorf("the write gave %v, want os.ErrClosed", err)
	}
	if ents, _ := os.ReadDir(parent); len(ents) != 0 {
		t.Errorf("left %v", ents)
	}
}

// A staging folder that cannot be removed is named in what Cancel returns.
func TestCancelNamesTheFoldersItCannotRemove(t *testing.T) {
	parent := t.TempDir()
	dir, remove, err := Scratch(filepath.Join(parent, "a.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	removeAll = func(string) error { return fs.ErrPermission }
	t.Cleanup(func() { removeAll = os.RemoveAll })
	if left := cancelNow(); len(left) != 1 || left[0] != dir {
		t.Errorf("left %v, want [%s]", left, dir)
	}
	removeAll = os.RemoveAll
	if left := cancelNow(); len(left) != 0 {
		t.Errorf("left %v after a removal that works", left)
	}
}

// A folder of the output that is missing and cannot be made is named as
// missing; a missing folder that can be made is made.
func TestStageSaysTheFolderIsMissing(t *testing.T) {
	parent := t.TempDir()
	lockParent(t, parent)
	err := Stage(filepath.Join(parent, "new", "out.txt"), func(tmp string) error { return os.WriteFile(tmp, []byte("x"), 0o644) })
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Path != filepath.Join(parent, "new") || !strings.Contains(pe.Err.Error(), "the folder does not exist and could not be made") {
		t.Errorf("error %v", err)
	}
	deep := filepath.Join(t.TempDir(), "a", "b", "out.txt")
	if err := Stage(deep, func(tmp string) error { return os.WriteFile(tmp, []byte("x"), 0o644) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(deep); err != nil {
		t.Error(err)
	}
}
