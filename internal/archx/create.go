package archx

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrSameName is two inputs with the same last name: both would be the
// same entry.
var ErrSameName = errors.New("two inputs have the same name")

// ErrNoName is an input such as "." or "/", which has no name to be its
// entry: name the folder itself.
var ErrNoName = errors.New("the input has no name of its own")

// writer adds entries to an archive of one format. Every entry gets mode
// 0644, 0755 for a folder or a file the owner may run, and no owner.
type writer struct {
	add   func(name string, dir, exec bool, size int64, mod time.Time, body io.Reader) error
	close func() error
}

func newWriter(w io.Writer, format string) (*writer, error) {
	perm := func(dir, exec bool) int64 {
		if dir || exec {
			return 0o755
		}
		return 0o644
	}
	switch format {
	case Zip:
		zw := zip.NewWriter(w)
		return &writer{close: zw.Close, add: func(name string, dir, exec bool, _ int64, mod time.Time, body io.Reader) error {
			h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod}
			h.SetMode(fs.FileMode(perm(dir, exec)))
			if dir {
				h.Name, h.Method = name+"/", zip.Store
				h.SetMode(fs.ModeDir | 0o755)
			}
			dst, err := zw.CreateHeader(h)
			if err != nil || dir {
				return err
			}
			_, err = io.Copy(dst, body)
			return err
		}}, nil
	case Tar, TarGz:
		var gz *gzip.Writer
		if format == TarGz {
			gz = gzip.NewWriter(w)
			w = gz
		}
		tw := tar.NewWriter(w)
		closeAll := tw.Close
		if gz != nil {
			closeAll = func() error { return errors.Join(tw.Close(), gz.Close()) }
		}
		return &writer{close: closeAll, add: func(name string, dir, exec bool, size int64, mod time.Time, body io.Reader) error {
			h := &tar.Header{Name: name, Typeflag: tar.TypeReg, Size: size, Mode: perm(dir, exec), ModTime: mod, Format: tar.FormatPAX}
			if dir {
				h.Name, h.Typeflag, h.Size = name+"/", tar.TypeDir, 0
			}
			if err := tw.WriteHeader(h); err != nil || dir {
				return err
			}
			_, err := io.Copy(tw, body)
			return err
		}}, nil
	}
	return nil, fmt.Errorf("unknown archive format %q", format)
}

// Create writes the files and folders of inputs into w as an archive of
// format. Each input is an entry under its last name; a folder brings
// everything under it, in name order. A symlink is not followed and not
// packed, nor is anything that is not a file or a folder, nor a name that
// Safe refuses on some system: skipped names them. So no name holds ".." or starts with "/". The archive must not be
// written inside an input folder; the caller checks that.
func Create(w io.Writer, format string, inputs []string) (entries int, skipped []string, err error) {
	seen := map[string]bool{}
	for _, in := range inputs {
		b := filepath.Base(filepath.Clean(in))
		if b == "." || b == ".." || b == string(filepath.Separator) {
			return 0, nil, fmt.Errorf("%w: %s", ErrNoName, in)
		}
		if seen[b] {
			return 0, nil, fmt.Errorf("%w: %s", ErrSameName, b)
		}
		seen[b] = true
	}
	aw, err := newWriter(w, format)
	if err != nil {
		return 0, nil, err
	}
	for _, in := range inputs {
		base := filepath.Dir(filepath.Clean(in))
		err := filepath.WalkDir(in, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := os.Lstat(p)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(base, p)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if !fi.Mode().IsRegular() && !fi.IsDir() {
				skipped = append(skipped, name)
				return nil
			}
			// A name that archive check calls unsafe on some system (CON,
			// a:b) is left out, with what is under it.
			if !Safe(Entry{Name: name, Type: "file"}) {
				skipped = append(skipped, name)
				if fi.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entries++; entries > MaxEntries {
				return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
			}
			if fi.IsDir() {
				return aw.add(name, true, false, 0, fi.ModTime(), nil)
			}
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			// A file that grows while it is packed is cut at its size.
			return aw.add(name, false, fi.Mode()&0o100 != 0, fi.Size(), fi.ModTime(), io.LimitReader(f, fi.Size()))
		})
		if err != nil {
			return entries, skipped, err
		}
	}
	return entries, skipped, aw.close()
}

// Convert writes the archive at file into w in format. Every entry is
// checked first, as Extract does: one that leaves the folder is ErrUnsafe
// and nothing is written. Links and special entries are left out: skipped
// names them. The caps of Walk hold.
func Convert(file string, w io.Writer, format string) (entries int, skipped []string, err error) {
	if err := CheckAll(file); err != nil {
		return 0, nil, err
	}
	aw, err := newWriter(w, format)
	if err != nil {
		return 0, nil, err
	}
	// The second pass checks again, so a file swapped between the passes
	// is caught too.
	var c Checker
	err = Walk(file, func(e Entry, r io.Reader) error {
		if !c.Safe(e) {
			return fmt.Errorf("%w: %q", ErrUnsafe, e.Name)
		}
		name := strings.TrimSuffix(e.Name, "/")
		switch e.Type {
		case "folder":
			entries++
			return aw.add(name, true, false, 0, e.Modified, nil)
		case "file":
			entries++
			// archive/zip fails an entry whose content is not the size it
			// states, and a tar entry is the size of its header, so the size
			// written is the size read.
			return aw.add(name, false, e.Mode&0o100 != 0, e.Bytes, e.Modified, r)
		}
		skipped = append(skipped, e.Name)
		return nil
	})
	if err != nil {
		return entries, skipped, err
	}
	return entries, skipped, aw.close()
}
