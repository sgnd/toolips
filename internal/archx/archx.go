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
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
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
	Mode     Mode      `json:"mode"` // permission and setuid, setgid, sticky bits
}

// Mode is the Unix mode bits of an entry; JSON and text show it in octal.
type Mode uint32

func (m Mode) String() string { return fmt.Sprintf("%04o", uint32(m)) }

// MarshalText writes the mode in octal, such as "0755".
func (m Mode) MarshalText() ([]byte, error) { return []byte(m.String()), nil }

// zipMode is the Unix mode bits of a zip entry's mode.
func zipMode(m fs.FileMode) Mode {
	b := uint32(m.Perm())
	if m&fs.ModeSetuid != 0 {
		b |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		b |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		b |= 0o1000
	}
	return Mode(b)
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
// in, on every system: relative, without "..", a backslash, a colon, a
// control character or a name Windows keeps for devices. A symlink's target
// must be relative and hold no "..", a hardlink's target must be a safe
// name. Safe looks at one entry; Checker also sees links that earlier
// entries made.
func Safe(e Entry) bool {
	if !local(e.Name) {
		return false
	}
	switch e.Type {
	case "symlink":
		return e.Link != "" && !path.IsAbs(e.Link) && !slices.Contains(strings.Split(e.Link, "/"), "..") && local(path.Join(path.Dir(e.Name), e.Link))
	case "hardlink":
		return local(trimDot(e.Link))
	}
	return true
}

// Checker judges the entries of one archive in order. On top of Safe, an
// entry is unsafe when a folder of its path is a link an earlier entry
// made, or when it is a link to such a link: a tool that writes links would
// follow them.
type Checker struct{ links map[string]bool }

// Safe reports whether e is safe, and records e when it is a link.
func (c *Checker) Safe(e Entry) bool {
	if c.links == nil {
		c.links = map[string]bool{}
	}
	name := strings.TrimSuffix(e.Name, "/")
	ok := Safe(e)
	for d := path.Dir(name); ok && d != "."; d = path.Dir(d) {
		ok = !c.links[d]
	}
	if e.Type == "symlink" || e.Type == "hardlink" {
		if e.Type == "symlink" && c.links[path.Join(path.Dir(name), e.Link)] {
			ok = false
		}
		c.links[name] = true
	}
	return ok
}

// Special says whether an entry is a device, a FIFO or the like, or a
// file with the setuid, setgid or sticky bit.
func Special(e Entry) bool {
	return e.Type == "other" || e.Mode&0o7000 != 0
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
	if name == "" || strings.ContainsAny(name, `\:`) || !filepath.IsLocal(filepath.FromSlash(name)) || path.Clean(name) != name {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || reserved(part) {
			return false
		}
	}
	return true
}

// reserved says whether Windows keeps the name for a device, with any
// extension: CON, PRN, AUX, NUL, COM0-9, LPT0-9.
func reserved(part string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(part), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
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

// MaxDirBytes is the largest zip central directory read. Tests lower it.
var MaxDirBytes int64 = 64 << 20

// zipDir reads the entry count and central directory size that the end
// record of a zip states (the zip64 record when it has one), so a zip past
// the caps is refused before its directory is read into memory. A zip whose
// end record is not found is left to archive/zip.
func zipDir(r io.ReaderAt, size int64) (entries, dirBytes uint64, end int64, zip64 bool, err error) {
	tail := int64(65535 + 22)
	if tail > size {
		tail = size
	}
	b := make([]byte, tail)
	if _, err := r.ReadAt(b, size-tail); err != nil && err != io.EOF {
		return 0, 0, 0, false, err
	}
	i := bytes.LastIndex(b, []byte("PK\x05\x06"))
	if i < 0 || len(b)-i < 22 {
		return 0, 0, 0, false, nil
	}
	end = size - tail + int64(i)
	entries, dirBytes = uint64(binary.LittleEndian.Uint16(b[i+10:])), uint64(binary.LittleEndian.Uint32(b[i+12:]))
	if entries != 0xffff && dirBytes != 0xffffffff || i < 20 || !bytes.HasPrefix(b[i-20:], []byte("PK\x06\x07")) {
		return entries, dirBytes, end, false, nil
	}
	off := int64(binary.LittleEndian.Uint64(b[i-20+8:]))
	rec := make([]byte, 56)
	if off < 0 || off > size-56 {
		return 0, 0, 0, false, fmt.Errorf("%w: zip64 end record out of the file", ErrInvalid)
	}
	if _, err := r.ReadAt(rec, off); err != nil || !bytes.HasPrefix(rec, []byte("PK\x06\x06")) {
		return 0, 0, 0, false, fmt.Errorf("%w: no zip64 end record", ErrInvalid)
	}
	return binary.LittleEndian.Uint64(rec[32:]), binary.LittleEndian.Uint64(rec[40:]), off, true, nil
}

// countDir counts the directory records in the dirBytes before end, up to
// MaxEntries, and checks the count against the one the end record states:
// archive/zip compares a classic count only modulo 65536, so a directory
// of a million records could pass as 16,960.
func countDir(r io.ReaderAt, stated, dirBytes uint64, end int64, zip64 bool) error {
	start := end - int64(dirBytes)
	if start < 0 {
		return fmt.Errorf("%w: the zip directory starts before the file", ErrInvalid)
	}
	br := bufio.NewReader(io.NewSectionReader(r, start, int64(dirBytes)))
	h := make([]byte, 46)
	var n uint64
	for {
		if _, err := io.ReadFull(br, h); err != nil || !bytes.HasPrefix(h, []byte("PK\x01\x02")) {
			break
		}
		if n++; n > uint64(MaxEntries) {
			return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
		}
		skip := int64(binary.LittleEndian.Uint16(h[28:])) + int64(binary.LittleEndian.Uint16(h[30:])) + int64(binary.LittleEndian.Uint16(h[32:]))
		if _, err := br.Discard(int(skip)); err != nil {
			break
		}
	}
	if zip64 && n != stated || !zip64 && n%65536 != stated || !zip64 && n != stated && stated != 0xffff {
		return fmt.Errorf("%w: the zip directory holds %d entries, its end record states %d", ErrInvalid, n, stated)
	}
	return nil
}

func walkZip(r io.ReaderAt, size int64, c *capped, fn func(Entry, io.Reader) error) error {
	n, dir, end, zip64, err := zipDir(r, size)
	if err != nil {
		return err
	}
	if n > uint64(MaxEntries) {
		return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
	}
	if dir > uint64(MaxDirBytes) {
		return fmt.Errorf("%w: a zip directory over %d MiB", ErrTooLarge, MaxDirBytes>>20)
	}
	if end > 0 {
		if err := countDir(r, n, dir, end, zip64); err != nil {
			return err
		}
	}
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
		e := Entry{Name: trimDot(zf.Name), Type: "file", Bytes: int64(zf.UncompressedSize64), Modified: zf.Modified.UTC(), Mode: zipMode(zf.Mode())}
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

// maxLink is the longest link target read.
const maxLink = 4096

// readLink reads the target of a zip symlink, which is its content.
func readLink(zf *zip.File) (string, error) {
	rc, err := zf.Open()
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrInvalid, zf.Name, err)
	}
	defer rc.Close()
	// Reading to the end checks the entry's checksum.
	b, err := io.ReadAll(io.LimitReader(rc, maxLink+1))
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrInvalid, zf.Name, err)
	}
	if len(b) > maxLink {
		return "", fmt.Errorf("%w: %s: link target longer than %d bytes", ErrInvalid, zf.Name, maxLink)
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
		e := Entry{Name: trimDot(h.Name), Type: "other", Modified: h.ModTime.UTC(), Link: h.Linkname, Mode: Mode(h.Mode & 0o7777)}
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
