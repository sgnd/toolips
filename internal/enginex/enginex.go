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
	// Format is how the archive is unpacked: "" a zip that holds the
	// program, "dmg" a macOS disk image that holds an app folder, "debs" a
	// tar.gz of Debian packages whose files are taken without installing.
	Format string
	// Member is the path of the program inside a zip, the app folder inside
	// a dmg, or the folder prefix taken from the packages of "debs".
	Member string
	// Run is the program's path inside the installed folder; "" is the
	// program's file name.
	Run string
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
	// VersionArgs make the program print its version, for `engine test`.
	VersionArgs []string
	Builds      []Build
}

// rieldBase is the release folder of the macOS and Linux builds of
// ffmpeg 9.1 by Martin Riedl, which publishes a .sha256 beside each archive.
const rieldBase = "https://ffmpeg.martin-riedl.de/download/"

// Catalogue is every engine Toolips can install. Tests replace it.
var Catalogue = []Engine{{
	Name:        "ffmpeg",
	Version:     "9.1",
	Licence:     "GPL-3.0-or-later",
	Source:      "ffmpeg.martin-riedl.de (macOS, Linux), gyan.dev on GitHub (Windows)",
	Program:     "ffmpeg",
	VersionArgs: []string{"-hide_banner", "-version"},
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
}, {
	Name:        "libreoffice",
	Version:     "26.8.4",
	Licence:     "MPL-2.0",
	Source:      "The Document Foundation (downloadarchive.documentfoundation.org)",
	Program:     "soffice",
	VersionArgs: []string{"--version"},
	Builds: []Build{
		{OS: "darwin", Arch: "arm64", URL: tdfBase + "mac/aarch64/LibreOffice_26.8.4.1_MacOS_aarch64.dmg", Size: 301958954,
			SHA256: "1629464ee5531ffc20f22a9136ec0161931de99d79ca0013e5cab547117dcf5d", Format: "dmg", Member: "LibreOffice.app", Run: tdfMacRun},
		{OS: "darwin", Arch: "amd64", URL: tdfBase + "mac/x86_64/LibreOffice_26.8.4.1_MacOS_x86-64.dmg", Size: 310531298,
			SHA256: "3d441e6f88cbbd2117343617172c48c1b0c5804346c078ec1934fbb73fbe401d", Format: "dmg", Member: "LibreOffice.app", Run: tdfMacRun},
		{OS: "linux", Arch: "amd64", URL: tdfBase + "deb/x86_64/LibreOffice_26.8.4.1_Linux_x86-64_deb.tar.gz", Size: 222768289,
			SHA256: "85f94dd96f82406b84270e3818666ef3a906a5963105fcf4c8e7724d3e6bff75", Format: "debs", Member: tdfDebDir, Run: tdfDebRun},
		{OS: "linux", Arch: "arm64", URL: tdfBase + "deb/aarch64/LibreOffice_26.8.4.1_Linux_aarch64_deb.tar.gz", Size: 210465428,
			SHA256: "8e9b795a09cd27ada8c588e2427485b6fa69d2bd672a733f0811e798b949bc86", Format: "debs", Member: tdfDebDir, Run: tdfDebRun},
	},
}}

// tdfBase is the archive folder of LibreOffice 26.8.4 at The Document
// Foundation, which serves each file itself (no mirror redirect). The Linux
// SHA-256 sums are the .sha256 files TDF publishes for the same release;
// TDF publishes only .asc signatures for the macOS disk images, so their
// sums were taken from one checked download of each (2026-12-29). The
// sizes are the archive host's.
const (
	tdfBase   = "https://downloadarchive.documentfoundation.org/libreoffice/old/26.8.4.1/"
	tdfMacRun = "LibreOffice.app/Contents/MacOS/soffice"
	tdfDebDir = "opt/libreoffice26.8/"
	tdfDebRun = tdfDebDir + "program/soffice"
)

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

// RunPath is the program's path inside the installed folder of e.
func (e Engine) RunPath() string {
	if b, ok := e.BuildFor(); ok && b.Run != "" {
		return filepath.FromSlash(b.Run)
	}
	return e.FileName()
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
	p := filepath.Join(root, e.Name, e.RunPath())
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
