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
)

// ErrSameName is two inputs with the same last name: both would be the
// same entry.
var ErrSameName = errors.New("two inputs have the same name")

// ErrNoName is an input such as "." or "/", which has no name to be its
// entry: name the folder itself.
var ErrNoName = errors.New("the input has no name of its own")

// Create writes the files and folders of inputs into w as an archive of
// format. Each input is an entry under its last name; a folder brings
// everything under it. A symlink is not followed and not packed, nor is
// anything that is not a file or a folder: skipped names them. The archive
// must not be written inside an input folder; the caller checks that.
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
	var add func(name string, fi fs.FileInfo, file string) error
	var closeAll func() error
	switch format {
	case Zip:
		zw := zip.NewWriter(w)
		closeAll = zw.Close
		add = func(name string, fi fs.FileInfo, file string) error {
			h, err := zip.FileInfoHeader(fi)
			if err != nil {
				return err
			}
			h.Name, h.Method = name, zip.Deflate
			if fi.IsDir() {
				h.Name += "/"
				h.Method = zip.Store
			}
			dst, err := zw.CreateHeader(h)
			if err != nil || fi.IsDir() {
				return err
			}
			return copyFile(dst, file)
		}
	case Tar, TarGz:
		tw := tar.NewWriter(w)
		closeAll = tw.Close
		if format == TarGz {
			gz := gzip.NewWriter(w)
			tw = tar.NewWriter(gz)
			closeAll = func() error { return errors.Join(tw.Close(), gz.Close()) }
		}
		add = func(name string, fi fs.FileInfo, file string) error {
			h, err := tar.FileInfoHeader(fi, "")
			if err != nil {
				return err
			}
			h.Name, h.Uid, h.Gid, h.Uname, h.Gname = name, 0, 0, "", ""
			if fi.IsDir() {
				h.Name += "/"
			}
			if err := tw.WriteHeader(h); err != nil || fi.IsDir() {
				return err
			}
			return copyFile(tw, file)
		}
	default:
		return 0, nil, fmt.Errorf("unknown archive format %q", format)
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
			if entries++; entries > MaxEntries {
				return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
			}
			return add(name, fi, p)
		})
		if err != nil {
			return entries, skipped, err
		}
	}
	return entries, skipped, closeAll()
}

func copyFile(w io.Writer, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}
