package archx

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// CheckAll walks the archive and stops with ErrUnsafe at the first entry a
// Checker finds unsafe, or with the error of Walk.
func CheckAll(file string) error {
	var c Checker
	return Walk(file, func(e Entry, _ io.Reader) error {
		if !c.Safe(e) {
			return fmt.Errorf("%w: %q", ErrUnsafe, e.Name)
		}
		return nil
	})
}

// Extract unpacks the archive at file into dir, which exists, through
// os.Root so no write leaves dir. Before anything is written, every entry is
// checked: a name or a link that leaves the folder is ErrUnsafe. Links,
// devices and the like are not written; skipped names them. An entry whose
// name is already taken fails (O_EXCL).
func Extract(file, dir string) (files, skipped []string, err error) {
	if err := CheckAll(file); err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	// The second pass checks again, so a file swapped between the passes
	// is caught too.
	var c Checker
	err = Walk(file, func(e Entry, r io.Reader) error {
		if !c.Safe(e) {
			return fmt.Errorf("%w: %q", ErrUnsafe, e.Name)
		}
		name := filepath.FromSlash(strings.TrimSuffix(e.Name, "/"))
		switch e.Type {
		case "folder":
			return root.MkdirAll(name, 0o755)
		case "file":
			if d := filepath.Dir(name); d != "." {
				if err := root.MkdirAll(d, 0o755); err != nil {
					return err
				}
			}
			perm := fs.FileMode(0o644)
			if e.Mode&0o100 != 0 {
				perm = 0o755
			}
			w, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, r)
			if cerr := w.Close(); err == nil {
				err = cerr
			}
			files = append(files, e.Name)
			return err
		}
		skipped = append(skipped, e.Name)
		return nil
	})
	return files, skipped, err
}
