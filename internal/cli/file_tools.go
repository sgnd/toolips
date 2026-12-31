package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/fsx"
	"github.com/sgnd/toolips/internal/hashx"
	"github.com/sgnd/toolips/internal/out"
)

// maxListed is the most entries file list walks.
var maxListed = 100_000

// --- show ---

type fileFacts struct {
	File     string    `json:"file"`
	Type     string    `json:"type"` // file, folder, symlink or other
	Kind     string    `json:"kind,omitempty"`
	MIME     string    `json:"mime,omitempty"`
	Bytes    int64     `json:"bytes"`
	Mode     string    `json:"mode"`
	Modified time.Time `json:"modified_at"`
	Link     string    `json:"link,omitempty"`
}

type fileShowOut struct {
	Files   []fileFacts   `json:"files"`
	Results []inputResult `json:"results"`
}

func (r fileShowOut) Text() string {
	var b strings.Builder
	for _, f := range r.Files {
		fmt.Fprintf(&b, "%s: %s", out.SafeText(f.File), f.Type)
		if f.Kind != "" {
			fmt.Fprintf(&b, ", %s (%s)", f.Kind, f.MIME)
		}
		fmt.Fprintf(&b, ", %d bytes, mode %s, %s", f.Bytes, f.Mode, f.Modified.Format(time.RFC3339))
		if f.Link != "" {
			fmt.Fprintf(&b, ", link to %s", out.SafeText(f.Link))
		}
		b.WriteString("\n")
	}
	for _, rs := range r.Results {
		if rs.Error != nil {
			fmt.Fprintf(&b, "failed  %s: %s\n", out.SafeText(rs.Input), out.SafeText(rs.Error.Message))
		}
	}
	return b.String()
}

func entryType(m fs.FileMode) string {
	switch {
	case m.IsRegular():
		return "file"
	case m.IsDir():
		return "folder"
	case m&fs.ModeSymlink != 0:
		return "symlink"
	}
	return "other"
}

func fileShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show what files are: their type (file, folder, symlink or other), what a
file holds judged by its first bytes, never by its name (pdf, png, zip,
office, elf, text and so on, with a MIME type), its size, mode and time.
A symlink is shown as the link, with its target; it is not followed.
Nothing is changed.`,
		Example: `  toolips file show download.bin`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rs := newResults(cmd, args)
			res := fileShowOut{Files: []fileFacts{}}
			for i, p := range args {
				fi, err := os.Lstat(p)
				if err != nil {
					rs[i].Error = out.E(out.CodeInputNotFound, "check the file path", "%s: no such file", p)
					continue
				}
				f := fileFacts{File: p, Type: entryType(fi.Mode()), Bytes: fi.Size(), Mode: fmt.Sprintf("%04o", fi.Mode().Perm()), Modified: fi.ModTime().UTC()}
				switch f.Type {
				case "symlink":
					f.Link, _ = os.Readlink(p)
				case "file":
					k, err := fsx.KindOf(p)
					if err != nil {
						rs[i].Error = out.E(out.CodeReadFailed, "check that the file can be read", "%s: %v", p, err)
						continue
					}
					f.Kind, f.MIME = k.Name, k.MIME
				case "folder":
					f.Bytes = 0
				}
				rs[i].OK = true
				res.Files = append(res.Files, f)
			}
			res.Results = rs
			return finish(cmd, res, rs)
		},
	}
}

// --- list ---

type listEntry struct {
	Name     string    `json:"name"`
	Type     string    `json:"type"`
	Bytes    int64     `json:"bytes"`
	Modified time.Time `json:"modified_at"`
}

type dupGroup struct {
	Bytes  int64    `json:"bytes"`
	SHA256 string   `json:"sha256"`
	Files  []string `json:"files"`
}

type fileListOut struct {
	Folder     string      `json:"-"`
	Entries    []listEntry `json:"entries"`
	Count      int         `json:"count"`
	Duplicates []dupGroup  `json:"duplicates"`
	hidden     int         // left out without --all; a folder counts as one
}

func (r fileListOut) Text() string {
	var b strings.Builder
	left := ""
	if r.hidden > 0 {
		left = fmt.Sprintf("  %d hidden left out (--all lists them too)\n", r.hidden)
	}
	if r.Duplicates != nil {
		fmt.Fprintf(&b, "%s: %d groups of the same content\n", out.SafeText(r.Folder), len(r.Duplicates))
		for _, g := range r.Duplicates {
			fmt.Fprintf(&b, "  %d bytes  %s\n", g.Bytes, g.SHA256[:12])
			for _, f := range g.Files {
				fmt.Fprintf(&b, "    %s\n", out.SafeText(f))
			}
		}
		return b.String() + left
	}
	fmt.Fprintf(&b, "%s: %d entries\n", out.SafeText(r.Folder), r.Count)
	for _, e := range r.Entries {
		fmt.Fprintf(&b, "  %-7s %12d  %s\n", e.Type, e.Bytes, out.SafeText(e.Name))
	}
	return b.String() + left
}

func fileList() *cobra.Command {
	var recursive, all, dups bool
	cmd := &cobra.Command{
		Long: fmt.Sprintf(`List the entries of a folder: name, type (file, folder, symlink or other),
size and time, in name order. --recursive goes into every folder below;
symlinks are listed, never followed; a symlink to a folder given as FOLDER
is followed, that one only. Up to %d entries.

Hidden files and folders, whose names start with a dot, are left out unless
--all is given. Text output says how many were; a hidden folder counts as
one, whatever it holds. "toolips file hash FOLDER" takes hidden files too.

--duplicates lists only groups of files with the same content: files of
the same size are compared by SHA-256. Use it with --recursive to find
copies anywhere below.`, maxListed),
		Example: `  toolips file list photos --recursive --duplicates`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := args[0]
			if fi, err := os.Stat(root); err != nil {
				return out.E(out.CodeInputNotFound, "check the folder path", "%s: no such folder", root)
			} else if !fi.IsDir() {
				return out.Usage("%s is not a folder; use `toolips file show` for a file", root)
			}
			// A symlink to a folder named as the argument is followed, that
			// once; links below are listed, never followed.
			walkRoot := root
			if fi, err := os.Lstat(root); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
				if walkRoot, err = filepath.EvalSymlinks(root); err != nil {
					return out.E(out.CodeReadFailed, "check the link", "%v", err)
				}
			}
			res := fileListOut{Folder: root, Entries: []listEntry{}}
			err := filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if p == walkRoot {
					return nil
				}
				if !all && strings.HasPrefix(d.Name(), ".") {
					res.hidden++
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				fi, err := d.Info()
				if err != nil {
					return err
				}
				if len(res.Entries) >= maxListed {
					return out.E(out.CodeInputTooLarge, "list a smaller folder", "%s holds more than %d entries", root, maxListed)
				}
				rel, _ := filepath.Rel(walkRoot, p)
				e := listEntry{Name: filepath.ToSlash(rel), Type: entryType(fi.Mode()), Bytes: fi.Size(), Modified: fi.ModTime().UTC()}
				if e.Type == "folder" {
					e.Bytes = 0
				}
				res.Entries = append(res.Entries, e)
				if d.IsDir() && !recursive {
					return filepath.SkipDir
				}
				return nil
			})
			if err != nil {
				if e, ok := classify(err, root); ok {
					return e
				}
				return out.E(out.CodeReadFailed, "check that the folder can be read", "%v", err)
			}
			res.Count = len(res.Entries)
			if dups {
				g, err := duplicates(walkRoot, res.Entries)
				if err != nil {
					return out.E(out.CodeReadFailed, "check that the files can be read", "%v", err)
				}
				res.Duplicates = g
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, flagDict["recursive"].usage)
	cmd.Flags().BoolVar(&all, "all", false, flagDict["all"].usage+": names that start with a dot")
	cmd.Flags().BoolVar(&dups, "duplicates", false, "list only groups of files with the same content")
	return cmd
}

// duplicates groups the files of entries by size, then by SHA-256, and
// keeps the groups of two or more, largest first.
func duplicates(root string, entries []listEntry) ([]dupGroup, error) {
	bySize := map[int64][]string{}
	for _, e := range entries {
		if e.Type == "file" && e.Bytes > 0 {
			bySize[e.Bytes] = append(bySize[e.Bytes], e.Name)
		}
	}
	groups := []dupGroup{}
	for size, names := range bySize {
		if len(names) < 2 {
			continue
		}
		bySum := map[string][]string{}
		for _, n := range names {
			s, err := hashx.SumFile(filepath.Join(root, filepath.FromSlash(n)), "sha256", nil)
			if err != nil {
				return nil, err
			}
			bySum[s] = append(bySum[s], n)
		}
		for s, files := range bySum {
			if len(files) > 1 {
				sort.Strings(files)
				groups = append(groups, dupGroup{Bytes: size, SHA256: s, Files: files})
			}
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Bytes != groups[j].Bytes {
			return groups[i].Bytes > groups[j].Bytes
		}
		return groups[i].Files[0] < groups[j].Files[0]
	})
	return groups, nil
}

// --- compare ---

type fileCompareOut struct {
	Same            bool   `json:"same"`
	BytesA          int64  `json:"bytes_a"`
	BytesB          int64  `json:"bytes_b"`
	FirstDifference *int64 `json:"first_difference"`
}

func (r fileCompareOut) Text() string {
	if r.Same {
		return fmt.Sprintf("same: %d bytes\n", r.BytesA)
	}
	if r.FirstDifference == nil {
		return "different\n"
	}
	return fmt.Sprintf("different from byte %d (%d and %d bytes)\n", *r.FirstDifference, r.BytesA, r.BytesB)
}

func fileCompare() *cobra.Command {
	return &cobra.Command{
		Long: `Compare two files byte by byte: whether they are the same, their sizes,
and the offset of the first byte that differs (counted from 0). When one
file is the start of the other, the first difference is the end of the
shorter. Different files are a result, not an error: the exit code is 0.`,
		Example: `  toolips file compare a.bin b.bin`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var files [2]*os.File
			res := fileCompareOut{}
			for i, p := range args {
				fi, err := os.Stat(p)
				if err != nil {
					return out.E(out.CodeInputNotFound, "check the file path", "%s: no such file", p)
				}
				if !fi.Mode().IsRegular() {
					return out.Usage("%s is not a file", p)
				}
				f, err := os.Open(p)
				if err != nil {
					return out.E(out.CodeReadFailed, "check that the file can be read", "%v", err)
				}
				defer f.Close()
				files[i] = f
				if i == 0 {
					res.BytesA = fi.Size()
				} else {
					res.BytesB = fi.Size()
				}
			}
			off, err := firstDifference(files[0], files[1])
			if err != nil {
				return out.E(out.CodeReadFailed, "check that the files can be read", "%v", err)
			}
			res.Same = off < 0
			if !res.Same {
				res.FirstDifference = &off
			}
			return done(cmd, res)
		},
	}
}

// firstDifference is the offset of the first byte where a and b differ,
// or -1 when they are the same.
func firstDifference(a, b io.Reader) (int64, error) {
	const chunk = 64 << 10
	ba, bb := make([]byte, chunk), make([]byte, chunk)
	var off int64
	for {
		na, ea := io.ReadFull(a, ba)
		nb, eb := io.ReadFull(b, bb)
		if ea != nil && ea != io.EOF && ea != io.ErrUnexpectedEOF {
			return 0, ea
		}
		if eb != nil && eb != io.EOF && eb != io.ErrUnexpectedEOF {
			return 0, eb
		}
		n := min(na, nb)
		if i := mismatch(ba[:n], bb[:n]); i >= 0 {
			return off + int64(i), nil
		}
		if na != nb {
			return off + int64(n), nil
		}
		if na < chunk {
			return -1, nil
		}
		off += int64(na)
	}
}

func mismatch(a, b []byte) int {
	if bytes.Equal(a, b) {
		return -1
	}
	for i := range a {
		if a[i] != b[i] {
			return i
		}
	}
	return -1
}

// --- move ---

// moveTargetErr says in plain words why from cannot move to to: the folder
// of to does not exist, or from is a folder and to lies inside it.
func moveTargetErr(from, to string) *out.Error {
	parent := filepath.Dir(to)
	if st, err := os.Stat(parent); err != nil || !st.IsDir() {
		return out.E(out.CodeWriteFailed, "create the folder first, or choose a path in a folder that exists", "%s: the folder of the new path does not exist", parent)
	}
	src, err1 := filepath.EvalSymlinks(from)
	dst, err2 := filepath.EvalSymlinks(parent)
	if st, err := os.Lstat(from); err == nil && st.IsDir() && err1 == nil && err2 == nil {
		if src, err1 = filepath.Abs(src); err1 == nil {
			if dst, err2 = filepath.Abs(dst); err2 == nil && (dst == src || strings.HasPrefix(dst, src+string(filepath.Separator))) {
				return out.E(out.CodeWriteFailed, "choose a new path outside "+from, "%s: a folder cannot move into itself", to)
			}
		}
	}
	return nil
}

func fileMove() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Move or rename a file or folder to a new path. The new path must not
exist: it is never replaced, and there is no --overwrite. The system call
itself refuses an existing target, so nothing that appears there in the
meantime is lost. Its folder must exist. A move to another disk is
refused: copy the file, then remove it. --dry-run shows the move and
changes nothing.`,
		Example: `  toolips file move draft.txt final.txt`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			from, to := args[0], args[1]
			if _, err := os.Lstat(from); err != nil {
				return out.E(out.CodeInputNotFound, "check the path", "%s: no such file or folder", from)
			}
			if _, err := os.Lstat(to); err == nil {
				return out.E(out.CodeOutputExists, "choose a new path; file move never replaces a file", "%s already exists", to)
			}
			if e := moveTargetErr(from, to); e != nil {
				return e
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{to}, "would move "+from+" to "+to))
			}
			if err := fsx.Move(from, to); err != nil {
				switch {
				case errors.Is(err, fs.ErrExist):
					return out.E(out.CodeOutputExists, "choose a new path; file move never replaces a file", "%s already exists", to)
				case errors.Is(err, fsx.ErrNoExclusiveRename):
					return out.E(out.CodeFormatNotSupp, "move it with your system's own tool", "%v", err)
				case fsx.CrossDevice(err):
					return out.E(out.CodeWriteFailed, "copy it to the other disk, check the copy, then remove the original", "%s and %s are on different disks", from, to)
				}
				return writeFailed(to, err)
			}
			return done(cmd, newFilesOut([]string{to}, "moved "+from+" to "+to))
		},
	}
	return cmd
}
