// Package enginex knows the outside programs ("engines") that some commands
// run, such as ffmpeg: which build of each one Toolips may install, where an
// installed one lives, and how to find one on the machine.
//
// An engine downloads only on `toolips engine install NAME`. Each build is
// pinned here by its URL, its size and its SHA-256; Install checks both
// before the program is unpacked or made executable.
package enginex

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/sgnd/toolips/internal/confx"
)

// Build is one archive of an engine for one system.
type Build struct {
	OS, Arch string
	URL      string
	Size     int64  // bytes of the archive
	SHA256   string // hex SHA-256 of the archive
	// Member is the path of the program inside the zip archive.
	Member string
	// Hosts are the hosts a redirect may lead to, besides the host of URL.
	Hosts []string
}

// Engine is an outside program Toolips can install.
type Engine struct {
	Name    string
	Version string
	Licence string
	Source  string // who builds the archives, for the question before install
	Program string // the program's file name, without .exe
	Builds  []Build
}

// rieldBase is the release folder of the macOS and Linux builds of
// ffmpeg 9.1 by Martin Riedl, which publishes a .sha256 beside each archive.
const rieldBase = "https://ffmpeg.martin-riedl.de/download/"

// Catalogue is every engine Toolips can install. Tests replace it.
var Catalogue = []Engine{{
	Name:    "ffmpeg",
	Version: "9.1",
	Licence: "GPL-3.0-or-later",
	Source:  "ffmpeg.martin-riedl.de (macOS, Linux), gyan.dev on GitHub (Windows)",
	Program: "ffmpeg",
	Builds: []Build{
		{OS: "darwin", Arch: "arm64", URL: rieldBase + "macos/arm64/1795207104_9.1/ffmpeg.zip", Size: 28623086,
			SHA256: "1f66e9a690a7f1c9e60b012379f8869c11818d1797f45b21dbb2f2564ba61ae1", Member: "ffmpeg"},
		{OS: "darwin", Arch: "amd64", URL: rieldBase + "macos/amd64/1795212433_9.1/ffmpeg.zip", Size: 34064287,
			SHA256: "35b3d82cccc2c1d644d49d15f5e57eb913a08ef68f798042c90eecec62c51f1e", Member: "ffmpeg"},
		{OS: "linux", Arch: "amd64", URL: rieldBase + "linux/amd64/1795205506_9.1/ffmpeg.zip", Size: 33573944,
			SHA256: "707d4fa675932cc310e39e1506ac9224049786119689e345fed1c453a8a0896e", Member: "ffmpeg"},
		{OS: "linux", Arch: "arm64", URL: rieldBase + "linux/arm64/1795204341_9.1/ffmpeg.zip", Size: 29002466,
			SHA256: "e42242dd20b01cf9fe6cff1902b6e5e72be07c2b551d95abc8f332cdb0ff7d86", Member: "ffmpeg"},
		{OS: "windows", Arch: "amd64", URL: "https://github.com/GyanD/codexffmpeg/releases/download/9.1/ffmpeg-9.1-essentials_build.zip",
			Size: 119467219, SHA256: "b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd",
			Member: "ffmpeg-9.1-essentials_build/bin/ffmpeg.exe",
			Hosts:  []string{"objects.githubusercontent.com", "release-assets.githubusercontent.com"}},
	},
}}

// ErrUnknown is an engine name the catalogue does not hold.
var ErrUnknown = errors.New("no such engine")

// Lookup is the engine called name.
func Lookup(name string) (Engine, error) {
	for _, e := range Catalogue {
		if e.Name == name {
			return e, nil
		}
	}
	return Engine{}, ErrUnknown
}

// Names lists the engines of the catalogue.
func Names() []string {
	var n []string
	for _, e := range Catalogue {
		n = append(n, e.Name)
	}
	return n
}

// BuildFor is the build of e for this system, if there is one.
func (e Engine) BuildFor() (Build, bool) {
	for _, b := range e.Builds {
		if b.OS == runtime.GOOS && b.Arch == runtime.GOARCH {
			return b, true
		}
	}
	return Build{}, false
}

// FileName is the program's file name on this system.
func (e Engine) FileName() string {
	if runtime.GOOS == "windows" {
		return e.Program + ".exe"
	}
	return e.Program
}

// Root is the folder that holds the installed engines: "engines" in the
// folder of Toolips' own files. Tests replace it.
var Root = func() (string, error) {
	dir, err := confx.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "engines"), nil
}

// ErrUnsafeDir is an engines folder that is a symlink, is owned by another
// user, or that others may write to. Nothing in it is run or replaced.
var ErrUnsafeDir = errors.New("the engines folder is not safe to use")

// checkDir refuses a folder that is not a real folder owned by this user,
// or that the group or others may write to. A folder that is not there
// passes.
func checkDir(dir string) error {
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s is not a folder", ErrUnsafeDir, dir)
	}
	if !ownedByMe(st) || (runtime.GOOS != "windows" && st.Mode().Perm()&0o022 != 0) {
		return fmt.Errorf("%w: %s must be yours and writable by you only (chmod 700)", ErrUnsafeDir, dir)
	}
	return nil
}

// checkRoot checks Root() and the folder of e in it.
func checkRoot(root string, e Engine) error {
	if err := checkDir(root); err != nil {
		return err
	}
	return checkDir(filepath.Join(root, e.Name))
}

// Installed is the path of the program of e that Toolips installed, or ""
// when there is none. An unsafe engines folder is ErrUnsafeDir.
func Installed(e Engine) (string, error) {
	root, err := Root()
	if err != nil {
		return "", nil
	}
	if err := checkRoot(root, e); err != nil {
		return "", err
	}
	p := filepath.Join(root, e.Name, e.FileName())
	if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() {
		return p, nil
	}
	return "", nil
}

// lookPath finds a program on PATH. Tests replace it.
var lookPath = exec.LookPath

// Where a found engine came from.
const (
	FromInstalled = "installed" // the copy Toolips installed and checked
	FromPath      = "path"      // the machine's own, on PATH
)

// Find is the program of e to run, and where it came from: the copy
// Toolips installed and checked comes first, then one on PATH. path is ""
// when neither is there.
func Find(e Engine) (path, from string, err error) {
	if p, err := Installed(e); err != nil || p != "" {
		return p, FromInstalled, err
	}
	if p, err := lookPath(e.Program); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs, FromPath, nil
		}
	}
	return "", "", nil
}

// Remove deletes the installed copy of e. It says whether there was one.
func Remove(e Engine) (bool, error) {
	root, err := Root()
	if err != nil {
		return false, err
	}
	dir := filepath.Join(root, e.Name)
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.IsDir() {
		return false, errors.New(dir + " is not a folder; remove it by hand")
	}
	return true, os.RemoveAll(dir)
}
