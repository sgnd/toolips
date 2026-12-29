// Package archx reads and writes zip, tar and tar.gz archives with the
// standard library. Every read keeps to caps (entries, unpacked bytes), so a
// small archive cannot unpack to fill the disk, and every name is checked
// before it is used: Extract writes only inside its folder, through os.Root.
package archx

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Caps of one archive. Tests lower them.
var (
	MaxEntries       = 100_000
	MaxBytes   int64 = 4 << 30 // unpacked bytes of all entries together
)

// Formats an archive can have.
const (
	Zip   = "zip"
	Tar   = "tar"
	TarGz = "tar.gz"
)

var (
	// ErrInvalid is an archive that cannot be read: damaged, cut short, or
	// not an archive.
	ErrInvalid = errors.New("not a readable archive")
	// ErrUnsafe is an entry whose name or link leaves the archive's folder.
	ErrUnsafe = errors.New("an entry leaves the archive's folder")
	// ErrNeedsEngine is a 7z or rar archive, which only the 7-Zip engine
	// reads.
	ErrNeedsEngine = errors.New("7z and rar archives need the 7-Zip engine")
	// ErrTooLarge is an archive past MaxEntries or MaxBytes.
	ErrTooLarge = errors.New("the archive is past the caps")
)

// Entry is one member of an archive.
type Entry struct {
	Name     string    `json:"name"`
	Type     string    `json:"type"` // file, folder, symlink, hardlink or other
	Bytes    int64     `json:"bytes"`
	Modified time.Time `json:"modified_at"`
	Link     string    `json:"link,omitempty"`
	exec     bool      // the owner may run it
}

// FormatOf is the format the name of an archive to write says, or "".
func FormatOf(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".zip"):
		return Zip
	case strings.HasSuffix(n, ".tar"):
		return Tar
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return TarGz
	}
	return ""
}

// Safe says whether an entry's name stays inside the folder it is unpacked
// in: relative, without "..", without a backslash or a drive name. A link's
// target must stay inside too, read from the link's own folder.
func Safe(e Entry) bool {
	if !local(e.Name) {
		return false
	}
	switch e.Type {
	case "symlink":
		return e.Link != "" && !path.IsAbs(e.Link) && local(path.Join(path.Dir(e.Name), e.Link))
	case "hardlink":
		return local(trimDot(e.Link))
	}
	return true
}

// trimDot drops the "./" that tar puts before names when it packs ".".
func trimDot(name string) string {
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	if name == "." {
		return ""
	}
	return name
}

func local(name string) bool {
	name = strings.TrimSuffix(name, "/")
	return name != "" && !strings.Contains(name, `\`) && filepath.IsLocal(filepath.FromSlash(name)) && path.Clean(name) == name
}

// Walk calls fn with each entry of the archive at file, in order, and a
// reader of its content (empty for all but files). It stops with
// ErrTooLarge past the caps, also while reading the content fn reads, and
// with ErrInvalid when the archive cannot be read.
func Walk(file string, fn func(Entry, io.Reader) error) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	c := &capped{left: MaxBytes}
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.HasPrefix(head, []byte("PK\x05\x06")):
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		return walkZip(f, fi.Size(), c, fn)
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		gz, err := gzip.NewReader(bufio.NewReader(f))
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		defer gz.Close()
		// The whole stream counts against the cap: a tar skips entries by
		// reading them, and gzip of zeros packs a thousand to one.
		return walkTar(&capped{r: gz, left: MaxBytes + 1<<20}, c, fn)
	case len(head) > 262 && string(head[257:262]) == "ustar":
		return walkTar(f, c, fn)
	case bytes.HasPrefix(head, []byte("7z\xbc\xaf\x27\x1c")), bytes.HasPrefix(head, []byte("Rar!\x1a\x07")):
		return ErrNeedsEngine
	}
	return ErrInvalid
}

func walkZip(r io.ReaderAt, size int64, c *capped, fn func(Entry, io.Reader) error) error {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(z.File) > MaxEntries {
		return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
	}
	for _, zf := range z.File {
		if trimDot(zf.Name) == "" {
			continue
		}
		e := Entry{Name: trimDot(zf.Name), Type: "file", Bytes: int64(zf.UncompressedSize64), Modified: zf.Modified.UTC(), exec: zf.Mode()&0o100 != 0}
		switch m := zf.Mode(); {
		case m.IsDir():
			e.Type, e.Bytes = "folder", 0
		case m&fs.ModeSymlink != 0:
			e.Type = "symlink"
			if e.Link, err = readLink(zf); err != nil {
				return err
			}
		case !m.IsRegular():
			e.Type = "other"
		}
		var body io.Reader = strings.NewReader("")
		if e.Type == "file" {
			rc, err := zf.Open()
			if err != nil {
				return fmt.Errorf("%w: %s: %v", ErrInvalid, zf.Name, err)
			}
			c.r = rc
			body = c
			err = fn(e, c)
			rc.Close()
			if err != nil {
				return invalid(err, zf.Name)
			}
			continue
		}
		if err := fn(e, body); err != nil {
			return err
		}
	}
	return nil
}

// readLink reads the target of a zip symlink, which is its content.
func readLink(zf *zip.File) (string, error) {
	rc, err := zf.Open()
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrInvalid, zf.Name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, 4096))
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrInvalid, zf.Name, err)
	}
	return string(b), nil
}

func walkTar(r io.Reader, c *capped, fn func(Entry, io.Reader) error) error {
	tr := tar.NewReader(r)
	for i := 0; ; i++ {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return invalid(err, "")
		}
		if i >= MaxEntries {
			return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
		}
		if trimDot(h.Name) == "" {
			continue
		}
		e := Entry{Name: trimDot(h.Name), Type: "other", Modified: h.ModTime.UTC(), Link: h.Linkname, exec: h.Mode&0o100 != 0}
		switch h.Typeflag {
		case tar.TypeReg:
			e.Type, e.Bytes = "file", h.Size
		case tar.TypeDir:
			e.Type = "folder"
		case tar.TypeSymlink:
			e.Type = "symlink"
		case tar.TypeLink:
			e.Type = "hardlink"
		}
		c.r = tr
		if err := fn(e, c); err != nil {
			return invalid(err, h.Name)
		}
	}
}

// invalid keeps the errors of this package and the caller's own, and marks
// a read error of the archive as ErrInvalid.
func invalid(err error, name string) error {
	if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrUnsafe) || errors.Is(err, ErrInvalid) {
		return err
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return err
	}
	if name != "" {
		return fmt.Errorf("%w: %s: %v", ErrInvalid, name, err)
	}
	return fmt.Errorf("%w: %v", ErrInvalid, err)
}

// capped reads r and fails with ErrTooLarge once more than left bytes came.
type capped struct {
	r    io.Reader
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if c.left -= int64(n); c.left < 0 {
		return n, fmt.Errorf("%w: more than %d MiB unpacked", ErrTooLarge, MaxBytes>>20)
	}
	return n, err
}
