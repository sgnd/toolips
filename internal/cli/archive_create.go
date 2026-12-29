package cli

import (
	"errors"
	"fmt"
	"io"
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
name, and a folder brings everything under it. Symlinks are not followed
and not packed, nor are devices and the like; the answer names them in its
note. Owner names and ids are left out of a tar. The archive is not written
inside a folder it packs.`,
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
			absTo, err := filepath.Abs(to)
			if err != nil {
				return out.Usage("%v", err)
			}
			for _, in := range args {
				absIn, err := filepath.Abs(in)
				if err == nil && strings.HasPrefix(absTo, absIn+string(filepath.Separator)) {
					return out.Usage("--to %s is inside %s, which it would pack; write it elsewhere", to, in)
				}
			}
			if err := refuseOverwrite(cmd, to); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{to}, "would pack the inputs into "+to))
			}
			var n int
			var skipped []string
			err = filex.Write(to, filex.Mode, func(w io.Writer) error {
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
				note += "; not packed (links and special files): " + out.SafeText(strings.Join(skipped, ", "))
			}
			return done(cmd, newFilesOut([]string{to}, note))
		},
	}
	addTo(cmd)
	addOverwrite(cmd)
	return cmd
}
