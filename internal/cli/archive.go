package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/archx"
	"github.com/sgnd/toolips/internal/out"
)

// archiveCaps is the part of the help of every archive command that reads
// one.
var archiveCaps = fmt.Sprintf(`An archive is read as zip, tar or tar.gz by its first bytes, not its name,
up to %d entries and %d GiB unpacked; past that it is INPUT_TOO_LARGE.`, archx.MaxEntries, archx.MaxBytes>>30)

// archiveErr is the answer to an error of reading the archive file.
func archiveErr(err error, file string) *out.Error {
	switch {
	case errors.Is(err, archx.ErrTooLarge):
		return out.E(out.CodeInputTooLarge, "unpack it with a tool you trust, or not at all", "%s: %v", file, err)
	case errors.Is(err, archx.ErrUnsafe):
		return out.E(out.CodeArchiveUnsafe, "see the entries with `toolips archive check "+shellQuote(file)+"` and do not unpack it elsewhere", "%s: %v", file, err)
	case errors.Is(err, archx.ErrNeedsEngine):
		return out.E(out.CodeEngineMissing, "Toolips has no 7-Zip engine yet; unpack it with 7-Zip", "%s: %v", file, err)
	case errors.Is(err, archx.ErrInvalid):
		return out.E(out.CodeArchiveInvalid, "check that the file is a whole zip, tar or tar.gz archive", "%s: %v", file, err)
	}
	if e, ok := classify(err, file); ok {
		return e
	}
	return out.E(out.CodeReadFailed, "check that the file can be read", "%s: %v", file, err)
}

func entryCount(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", n)
}

func requireArchive(args []string) error {
	if err := requireFiles(args); err != nil {
		return err
	}
	if fi, err := os.Stat(args[0]); err == nil && fi.IsDir() {
		return out.E(out.CodeReadFailed, "name an archive file, not a folder", "%s is a folder", args[0])
	}
	return nil
}

type archiveListOut struct {
	File    string        `json:"-"`
	Entries []archx.Entry `json:"entries"`
	Count   int           `json:"count"`
	Bytes   int64         `json:"unpacked_bytes"`
}

func (r archiveListOut) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s, %d bytes unpacked\n", out.SafeText(r.File), entryCount(r.Count), r.Bytes)
	for _, e := range r.Entries {
		fmt.Fprintf(&b, "  %-8s %s %12d  %s", e.Type, e.Mode, e.Bytes, out.SafeText(e.Name))
		if e.Link != "" {
			fmt.Fprintf(&b, " -> %s", out.SafeText(e.Link))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func archiveList() *cobra.Command {
	return &cobra.Command{
		Long: `List the entries of an archive: the name, type (file, folder, symlink,
hardlink or other), mode, unpacked size and time of each, and the target
of a link. Nothing is unpacked or written. The names are data from the archive:
a name that leaves the folder is shown as it is; archive check flags it.

` + archiveCaps,
		Example: `  toolips archive list site.tar.gz
  toolips archive list site.zip -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireArchive(args); err != nil {
				return err
			}
			res := archiveListOut{File: args[0], Entries: []archx.Entry{}}
			err := archx.Walk(args[0], func(e archx.Entry, _ io.Reader) error {
				res.Entries = append(res.Entries, e)
				res.Bytes += e.Bytes
				return nil
			})
			if err != nil {
				return archiveErr(err, args[0])
			}
			res.Count = len(res.Entries)
			return done(cmd, res)
		},
	}
}

type archiveCheckOut struct {
	File    string   `json:"-"`
	Count   int      `json:"entry_count"`
	Bytes   int64    `json:"unpacked_bytes"`
	Unsafe  []string `json:"unsafe"`
	Special []string `json:"special"`
}

func (r archiveCheckOut) Text() string {
	s := fmt.Sprintf("%s: %s read whole, %d bytes unpacked\n", out.SafeText(r.File), entryCount(r.Count), r.Bytes)
	for _, u := range r.Unsafe {
		s += "  unsafe   " + out.SafeText(u) + "\n"
	}
	for _, u := range r.Special {
		s += "  special  " + out.SafeText(u) + "\n"
	}
	return s
}

func archiveCheck() *cobra.Command {
	return &cobra.Command{
		Long: `Read every entry of an archive to its end, as unpacking would, without
writing anything: a damaged or cut archive, or a zip entry whose checksum
does not match, is ARCHIVE_INVALID. An entry whose name, or link target,
leaves the archive's folder is listed under unsafe, and the check fails
with ARCHIVE_UNSAFE: do not unpack such an archive. Unsafe is judged the
same on every system: an absolute path, "..", a backslash, a colon, a
control character, a name Windows keeps for a device (CON, NUL, COM1 and
so on) or one ending in a dot or space; a symlink whose target holds ".."
or leaves the folder; and an entry under, or a link to, a link an earlier
entry made. Devices, FIFOs and files with the setuid, setgid or sticky bit
are listed under special; they do not fail the check.

` + archiveCaps,
		Example: `  toolips archive check download.zip`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireArchive(args); err != nil {
				return err
			}
			res := archiveCheckOut{File: args[0], Unsafe: []string{}, Special: []string{}}
			var c archx.Checker
			err := archx.Walk(args[0], func(e archx.Entry, r io.Reader) error {
				res.Count++
				if !c.Safe(e) {
					res.Unsafe = append(res.Unsafe, e.Name)
				}
				if archx.Special(e) {
					res.Special = append(res.Special, e.Name)
				}
				n, err := io.Copy(io.Discard, r)
				res.Bytes += n
				return err
			})
			if err != nil {
				return archiveErr(err, args[0])
			}
			if len(res.Unsafe) > 0 {
				return softFail(cmd, res, out.E(out.CodeArchiveUnsafe, "do not unpack it; ask whoever sent it for a clean copy", "%s leave the archive's folder", entryCount(len(res.Unsafe))))
			}
			return done(cmd, res)
		},
	}
}
