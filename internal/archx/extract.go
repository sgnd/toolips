package archx

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Extract unpacks the archive at file into dir, which exists, through
// os.Root so no write leaves dir. Before anything is written, every entry is
// checked: a name or a link that leaves the folder is ErrUnsafe. Links,
// devices and the like are not written; skipped names them. An entry whose
// name is already taken fails (O_EXCL).
func Extract(file, dir string) (files, skipped []string, err error) {
	if err := Walk(file, func(e Entry, _ io.Reader) error {
		if !Safe(e) {
			return fmt.Errorf("%w: %q", ErrUnsafe, e.Name)
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	err = Walk(file, func(e Entry, r io.Reader) error {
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
			if e.exec {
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
