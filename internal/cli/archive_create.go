package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/archx"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

func archiveCreate() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Pack files and folders into one archive (--to; its extension .zip, .tar,
.tar.gz or .tgz picks the format). Each input is an entry under its own
name, and a folder brings everything under it in name order, so no entry
name holds ".." or starts with "/". Symlinks are not followed and not
packed, nor are devices and the like; the answer names them in its note.
Each entry keeps its time and gets mode 644, or 755 for a folder or a file
you may run; no owner is written. The archive is not written inside a
folder it packs.`,
		Example: `  toolips archive create report.pdf pictures --to report.zip`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := outTarget(cmd)
			format := archx.FormatOf(to)
			if format == "" {
				return out.Usage("--to must end in .zip, .tar, .tar.gz or .tgz")
			}
			if err := requireFiles(args); err != nil {
				return err
			}
			if in := insideInput(to, args); in != "" {
				return out.Usage("--to %s is inside %s, which it would pack; write it elsewhere", to, in)
			}
			if err := refuseOverwrite(cmd, to); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{to}, "would pack the inputs into "+to))
			}
			var n int
			var skipped []string
			err := filex.Write(to, filex.Mode, func(w io.Writer) error {
				var err error
				n, skipped, err = archx.Create(w, format, args)
				return err
			})
			switch {
			case errors.Is(err, archx.ErrSameName), errors.Is(err, archx.ErrNoName):
				return out.Usage("%v: each input becomes an entry under its own name", err)
			case errors.Is(err, archx.ErrTooLarge):
				return out.E(out.CodeInputTooLarge, "pack fewer files in each archive", "%v", err)
			case err != nil:
				if e, ok := classify(err, args...); ok {
					return e
				}
				return writeFailed(to, err)
			}
			note := fmt.Sprintf("packed %s", entryCount(n))
			if len(skipped) > 0 {
				note += "; not packed (links and special files): " + strings.Join(skipped, ", ")
			}
			return done(cmd, newFilesOut([]string{to}, note))
		},
	}
	addTo(cmd)
	addOverwrite(cmd)
	return cmd
}

// insideInput is the input folder that holds the file to, or "". It walks
// up from the folder of to and compares each folder with each input as the
// same file, so another spelling (case on macOS and Windows, a symlink)
// is caught too.
func insideInput(to string, inputs []string) string {
	var ins []os.FileInfo
	for _, in := range inputs {
		fi, err := os.Stat(in)
		if err != nil || !fi.IsDir() {
			fi = nil
		}
		ins = append(ins, fi)
	}
	dir, err := filepath.Abs(filepath.Dir(to))
	if err != nil {
		return ""
	}
	for {
		if fi, err := os.Stat(dir); err == nil {
			for i, in := range ins {
				if in != nil && os.SameFile(fi, in) {
					return inputs[i]
				}
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

func archiveConvert() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Write an archive again in another format (--to; its extension .zip, .tar,
.tar.gz or .tgz picks it). Every entry is checked first, as archive extract
does: an archive with an entry whose name or link leaves its folder is
ARCHIVE_UNSAFE, and nothing is written. Links and special entries are left
out, and the answer names them. Each entry keeps its name and time, and gets
mode 644, or 755 for a folder or a file marked to run. A 7z or rar archive
is ENGINE_MISSING: Toolips has no 7-Zip engine yet.

` + archiveCaps,
		Example: `  toolips archive convert site.zip --to site.tar.gz`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := outTarget(cmd)
			format := archx.FormatOf(to)
			if format == "" {
				return out.Usage("--to must end in .zip, .tar, .tar.gz or .tgz")
			}
			if err := requireArchive(args); err != nil {
				return err
			}
			if err := refuseOverwrite(cmd, to); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{to}, "would write the archive again as "+to))
			}
			var n int
			var skipped []string
			err := filex.Write(to, filex.Mode, func(w io.Writer) error {
				var err error
				n, skipped, err = archx.Convert(args[0], w, format)
				return err
			})
			if err != nil {
				if errors.Is(err, archx.ErrInvalid) || errors.Is(err, archx.ErrUnsafe) || errors.Is(err, archx.ErrTooLarge) || errors.Is(err, archx.ErrNeedsEngine) {
					return archiveErr(err, args[0])
				}
				if e, ok := classify(err, args[0]); ok {
					return e
				}
				return writeFailed(to, err)
			}
			note := fmt.Sprintf("wrote %s", entryCount(n))
			if len(skipped) > 0 {
				note += "; left out (links and special entries): " + strings.Join(skipped, ", ")
			}
			return done(cmd, newFilesOut([]string{to}, note))
		},
	}
	addTo(cmd)
	addOverwrite(cmd)
	return cmd
}
