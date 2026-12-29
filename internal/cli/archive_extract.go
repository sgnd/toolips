package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/archx"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

func archiveExtract() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Unpack an archive into a folder (--to-dir, the archive's name without its
extension beside it unless given).

Every entry is checked before anything is written: an archive with an entry
whose name or link leaves the folder is ARCHIVE_UNSAFE, and nothing is
written. Files and folders are written; links, devices and the like are not,
and the answer names them in its note. Files get mode 644, or 755 when the
archive marks them executable, less your umask. The files reach the folder
only when every one is written. A target folder that is a symlink is
refused. A folder that holds files is not touched without --overwrite;
with it, files at the top of the folder are replaced, and a folder of the
archive that the target already has stops the run.

` + archiveCaps,
		Example: `  toolips archive extract site.tar.gz --to-dir site`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireArchive(args); err != nil {
				return err
			}
			_, outDir := outTarget(cmd)
			if outDir == "" {
				outDir = trimArchiveExt(args[0])
			}
			if fi, err := os.Lstat(outDir); err == nil && fi.Mode()&os.ModeSymlink != 0 {
				return out.Usage("%s is a symlink; name the folder it points to with --to-dir", outDir)
			}
			if err := refuseFilledDir(cmd, outDir); err != nil {
				return err
			}
			if g.dryRun {
				if err := archx.CheckAll(args[0]); err != nil {
					return archiveErr(err, args[0])
				}
				return done(cmd, newFilesOut([]string{outDir}, "would unpack the archive into "+outDir))
			}
			var files, skipped []string
			err := filex.StageDir(outDir, func(dir string) error {
				var err error
				files, skipped, err = archx.Extract(args[0], dir)
				return err
			})
			if err != nil {
				if errors.Is(err, archx.ErrInvalid) || errors.Is(err, archx.ErrUnsafe) || errors.Is(err, archx.ErrTooLarge) || errors.Is(err, archx.ErrNeedsEngine) {
					return archiveErr(err, args[0])
				}
				if e, ok := classify(err, args[0]); ok {
					return e
				}
				return writeFailed(outDir, err)
			}
			paths := make([]string, len(files))
			for i, f := range files {
				paths[i] = filepath.Join(outDir, filepath.FromSlash(f))
			}
			note := ""
			if len(skipped) > 0 {
				note = fmt.Sprintf("not written (links and special entries): %s", strings.Join(skipped, ", "))
			}
			return done(cmd, newFilesOut(paths, note))
		},
	}
	addDirFlags(cmd)
	return cmd
}

// trimArchiveExt is the archive's path without .zip, .tar, .tar.gz or
// .tgz, or with "_files" added when it has none of them.
func trimArchiveExt(p string) string {
	l := strings.ToLower(p)
	for _, ext := range []string{".tar.gz", ".tgz", ".zip", ".tar"} {
		if strings.HasSuffix(l, ext) {
			return p[:len(p)-len(ext)]
		}
	}
	return p + "_files"
}
