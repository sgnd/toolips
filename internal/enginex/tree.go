package enginex

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Engines that are a whole folder of files (LibreOffice) come as a macOS
// disk image or as a tar.gz of Debian packages. Both are unpacked only after
// download checked their size and SHA-256, without admin rights and without
// running an installer or a package script.

// maxTree is the most bytes all unpacked files of one engine may have.
const maxTree = 4 << 30

// ErrNeedsXZ is a Linux system without the xz program, which the packages
// of "debs" need to be unpacked.
var ErrNeedsXZ = errors.New("unpacking the packages needs the xz program on PATH")

// The macOS tools that mount a disk image and copy an app folder. They are
// called by their full path, never looked up on PATH. Tests replace them.
var (
	hdiutil = "/usr/bin/hdiutil"
	ditto   = "/usr/bin/ditto"
)

// unpackDMG mounts the disk image read-only and hidden from the Finder,
// copies the app folder member into dir, and unmounts it.
func unpackDMG(ctx context.Context, archive, member, dir string) error {
	if !safeMember(member) || strings.Contains(member, "/") {
		return fmt.Errorf("%w: %q is not an app folder name", ErrArchive, member)
	}
	mnt := filepath.Join(filepath.Dir(archive), "mount")
	if err := os.Mkdir(mnt, 0o700); err != nil {
		return err
	}
	// Noted before attach, so a signal during attach detaches it too.
	mounts.add(mnt)
	defer mounts.detach(mnt)
	attach := exec.CommandContext(ctx, hdiutil, "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mnt, archive)
	if b, err := attach.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: mounting the disk image: %v: %s", ErrArchive, err, firstLine(b))
	}
	src := filepath.Join(mnt, member)
	if st, err := os.Lstat(src); err != nil || !st.IsDir() {
		return fmt.Errorf("%w: %s is not in it as a folder", ErrArchive, member)
	}
	if b, err := exec.CommandContext(ctx, ditto, src, filepath.Join(dir, member)).CombinedOutput(); err != nil {
		return fmt.Errorf("copying %s: %v: %s", member, err, firstLine(b))
	}
	return nil
}

// mountSet is the disk images this process mounted and has not detached.
type mountSet struct {
	mu sync.Mutex
	m  map[string]bool
}

var mounts = mountSet{m: map[string]bool{}}

func (s *mountSet) add(mnt string) { s.mu.Lock(); s.m[mnt] = true; s.mu.Unlock() }

// detach unmounts mnt (forced when a plain detach fails) and forgets it.
// A folder that holds no mount fails both, which is fine.
func (s *mountSet) detach(mnt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.m[mnt] {
		return
	}
	delete(s.m, mnt)
	if exec.Command(hdiutil, "detach", "-quiet", mnt).Run() != nil {
		_ = exec.Command(hdiutil, "detach", "-quiet", "-force", mnt).Run()
	}
}

// Unmount detaches every disk image an install of this process mounted,
// for a run stopped by a signal, before its staging folder is removed.
func Unmount() {
	mounts.mu.Lock()
	var all []string
	for m := range mounts.m {
		all = append(all, m)
	}
	mounts.mu.Unlock()
	for _, m := range all {
		mounts.detach(m)
	}
}

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return s
}

// unpackDebs takes from every package in the DEBS folder of the tar.gz the
// files under prefix and writes them into dir. No package script runs.
func unpackDebs(archive, prefix, dir string) error {
	xz, err := lookPath("xz")
	if err != nil {
		return ErrNeedsXZ
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrArchive, err)
	}
	budget := int64(maxTree)
	tr := tar.NewReader(gz)
	found := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrArchive, err)
		}
		if !safeMember(h.Name) {
			return fmt.Errorf("%w: the path %q leaves its folder", ErrArchive, h.Name)
		}
		if h.Typeflag == tar.TypeReg && path.Base(path.Dir(h.Name)) == "DEBS" && strings.HasSuffix(h.Name, ".deb") {
			if err := unpackDeb(tr, xz, prefix, dir, &budget); err != nil {
				return fmt.Errorf("%s: %w", path.Base(h.Name), err)
			}
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%w: it holds no packages", ErrArchive)
	}
	return nil
}

// unpackDeb reads one Debian package (an ar archive) and writes the files
// of its data.tar.xz under prefix into dir.
func unpackDeb(r io.Reader, xz, prefix, dir string, budget *int64) error {
	magic := make([]byte, 8)
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != "!<arch>\n" {
		return fmt.Errorf("%w: not a Debian package", ErrArchive)
	}
	hdr := make([]byte, 60)
	for {
		if _, err := io.ReadFull(r, hdr); err == io.EOF {
			return fmt.Errorf("%w: the package has no data.tar.xz", ErrArchive)
		} else if err != nil {
			return fmt.Errorf("%w: %v", ErrArchive, err)
		}
		name := strings.TrimSuffix(strings.TrimSpace(string(hdr[:16])), "/")
		size, err := strconv.ParseInt(strings.TrimSpace(string(hdr[48:58])), 10, 64)
		if err != nil || size < 0 {
			return fmt.Errorf("%w: a bad package header", ErrArchive)
		}
		body := io.LimitReader(r, size)
		if name == "data.tar.xz" {
			return unxz(body, xz, func(t io.Reader) error { return unpackTar(t, prefix, dir, budget) })
		}
		if _, err := io.CopyN(io.Discard, r, size+size%2); err != nil {
			return fmt.Errorf("%w: %v", ErrArchive, err)
		}
	}
}

// capReader fails once more than *left bytes were read through it.
type capReader struct {
	r    io.Reader
	left *int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if *c.left <= 0 {
		return 0, fmt.Errorf("%w: it unpacks to more than %d bytes", ErrArchive, int64(maxTree))
	}
	if int64(len(p)) > *c.left {
		p = p[:*c.left]
	}
	n, err := c.r.Read(p)
	*c.left -= int64(n)
	return n, err
}

// maxTrailing is the most bytes read from xz after the end of a tar.
const maxTrailing = 1 << 20

// unxz runs xz -dc on in, without a shell, and hands its output to read.
func unxz(in io.Reader, xz string, read func(io.Reader) error) error {
	c := exec.Command(xz, "-dc")
	c.Stdin = in
	outp, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	rerr := read(outp)
	if rerr == nil {
		// The tar ends with padding; more than that after its end is not
		// unpacked, and xz is stopped instead of run to the end.
		if n, _ := io.CopyN(io.Discard, outp, maxTrailing+1); n > maxTrailing {
			rerr = fmt.Errorf("%w: data after the end of the package's files", ErrArchive)
		}
	}
	if rerr != nil {
		_ = c.Process.Kill()
	}
	werr := c.Wait()
	if rerr != nil {
		return rerr
	}
	if werr != nil {
		return fmt.Errorf("%w: xz: %v", ErrArchive, werr)
	}
	return nil
}

// unpackTar writes the folders, files and symlinks under prefix of a tar
// stream into dir. A path or a symlink that leaves dir, a hard link and
// more than budget bytes refuse the whole archive. Files get mode 0700 when
// the archive marks them runnable, else 0600; the archive's owners are
// ignored.
func unpackTar(r io.Reader, prefix, dir string, budget *int64) error {
	// Every byte of the stream counts against budget, kept or skipped, so a
	// skipped entry cannot make xz run without end. The other members of a
	// package are skipped without being unpacked.
	tr := tar.NewReader(&capReader{r: r, left: budget})
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrArchive, err)
		}
		name := strings.TrimPrefix(h.Name, "./")
		if name == "" || name == "." {
			continue
		}
		if !safeMember(name) {
			return fmt.Errorf("%w: the path %q leaves its folder", ErrArchive, h.Name)
		}
		if name = path.Clean(name); !strings.HasPrefix(name+"/", prefix) {
			continue
		}
		if linkOnTheWay(dir, path.Dir(name)) {
			return fmt.Errorf("%w: %q goes through a symlink", ErrArchive, h.Name)
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(dst, 0o700)
		case tar.TypeReg:
			err = writeMember(tr, h, dst, budget)
		case tar.TypeSymlink:
			if path.IsAbs(h.Linkname) || !safeMember(path.Join(path.Dir(name), h.Linkname)) {
				return fmt.Errorf("%w: the link %q points out of its folder", ErrArchive, h.Name)
			}
			if err = os.MkdirAll(filepath.Dir(dst), 0o700); err == nil {
				err = os.Symlink(h.Linkname, dst)
			}
		default:
			return fmt.Errorf("%w: %q is neither a file, a folder nor a symlink", ErrArchive, h.Name)
		}
		if err != nil {
			return err
		}
	}
}

// linkOnTheWay says whether a folder of rel inside dir is a symlink, so that
// nothing is written through a link, wherever it points.
func linkOnTheWay(dir, rel string) bool {
	p := dir
	for _, part := range strings.Split(rel, "/") {
		if part == "." {
			continue
		}
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if err != nil {
			return false // not made yet: nothing below it is either
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

func writeMember(r io.Reader, h *tar.Header, dst string, budget *int64) error {
	if h.Size > *budget {
		return fmt.Errorf("%w: it unpacks to more than %d bytes", ErrArchive, int64(maxTree))
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if h.Mode&0o111 != 0 {
		mode = 0o700
	}
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, io.LimitReader(r, h.Size))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}
