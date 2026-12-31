package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/hashx"
	"github.com/sgnd/toolips/internal/out"
)

func fileHash() *cobra.Command {
	var algo, keyFile string
	cmd := &cobra.Command{
		Long: `Print the checksum of files (SHA-256 by default), or their HMAC with
--key-file.

Takes several files, a folder (one level deep) or a quoted glob; a file
that exists is taken as named, also when its name holds *, ? or [, and
so is the folder of a glob. A folder gives every file in it, hidden files
(names that start with a dot) too, and a symlink to a file is hashed as the
file it points to; "file list" differs: it leaves hidden files out without
--all and shows a symlink as a link. Text output is in the sha256sum format,
so it can be saved and checked later with
"toolips file check --sum-file FILE".
Saved with "> FILE", the output is JSON (not a terminal, so -o auto gives
JSON); "file check" reads that too. Add -o text for a sha256sum file other
tools read.
A control character in a file name is written escaped, as a\x01b, so it
cannot act on the terminal; such a line does not match the file in
"file check". -o json keeps the exact name.
sha1 and md5 are for checking old sums only; they are not safe for
security use.`,
		Example: `  toolips file hash release.tar.gz
  toolips file hash "dist/*.tar.gz" --algo sha512 -o text`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(hashx.Algos, algo) {
				return out.Usage("--algo must be one of %s", strings.Join(hashx.Algos, ", "))
			}
			key, err := readKey(cmd, keyFile)
			if err != nil {
				return err
			}
			ins := expandInputs(args, anyFile, "files", "check the file paths")
			rs := newResults(cmd, paths(ins))
			res := sumOut{Algo: algo, HMAC: key != nil, Files: []sumLine{}}
			for i, in := range ins {
				if in.err != nil {
					rs[i].Error = in.err
					continue
				}
				s, err := hashx.SumFile(in.path, algo, key)
				if err != nil {
					rs[i].Error = out.E(out.CodeReadFailed, "check that the file can be read", "%s: %v", in.path, err)
					continue
				}
				rs[i].OK = true
				res.Files = append(res.Files, sumLine{File: in.path, Sum: s})
			}
			res.Results = rs
			return finish(cmd, res, rs)
		},
	}
	cmd.Flags().StringVar(&algo, "algo", "sha256", "sha256, sha512, sha1 or md5")
	cmd.Flags().StringVar(&keyFile, "key-file", "", flagDict["key-file"].usage)
	return cmd
}

type sumLine struct {
	File string `json:"file"`
	Sum  string `json:"sum"`
}

type sumOut struct {
	Algo    string        `json:"algo"`
	HMAC    bool          `json:"hmac"`
	Files   []sumLine     `json:"files"`
	Results []inputResult `json:"results"`
}

// Text is in the sha256sum format, so it can be checked later; a file that
// could not be read is a line that starts with "failed", which a checker
// refuses.
func (s sumOut) Text() string {
	var b strings.Builder
	sums := map[string]string{}
	for _, f := range s.Files {
		sums[f.File] = f.Sum
	}
	for _, r := range s.Results {
		if r.Error != nil {
			fmt.Fprintf(&b, "failed  %s  %s: %s\n", out.SafeText(r.Input), r.Error.Code, out.SafeText(r.Error.Message))
			continue
		}
		fmt.Fprintf(&b, "%s  %s\n", sums[r.Input], out.SafeText(r.Input))
	}
	return b.String()
}

func fileCheck() *cobra.Command {
	var sumFile string
	cmd := &cobra.Command{
		Long: `Check files against a sha256sum-style list, such as a release's checksums.txt.

Each line is "<checksum>  <file>" ("<checksum> *<file>" too), or the list
is the JSON answer of "toolips file hash", with file names relative to the
list's folder; a first line "toolips-release TAG DAY",
as in the checksums.txt of a Toolips release, is skipped. The algorithm
follows from the checksum length (SHA-256, SHA-512, SHA-1 or MD5).

With no FILE, every file of the list is checked. With FILEs, only those are
checked, each at the path given: use this for the one file you downloaded.
A FILE is found in the list as the same file, by its path as the list
writes it, or by its name when one line has that name.

Every file is reported as ok, mismatch, missing or unlisted (a FILE the list
does not hold); the command fails (HASH_MISMATCH, exit 1) when any file is
not ok. A list with no checksum, or one saved from "file hash --key-file"
(HMACs, not checksums), is SUM_FILE_INVALID (exit 2).`,
		Example: `  toolips file check toolips_darwin_arm64.tar.gz --sum-file checksums.txt   # the archive you downloaded
  toolips file check --sum-file checksums.txt                                # every file of the list`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if sumFile == "" {
				return out.Usage("--sum-file is required")
			}
			if err := requireFiles([]string{sumFile}); err != nil {
				return err
			}
			results, err := hashx.Verify(sumFile, args)
			if err != nil {
				if e, ok := classify(err, sumFile); ok {
					return e
				}
				if errors.Is(err, hashx.ErrKeyed) {
					return out.E(out.CodeSumFileInvalid, "file check compares plain checksums: make the list with `toolips file hash` without --key-file", "%v", err)
				}
				return out.E(out.CodeSumFileInvalid, "check that the list is in the sha256sum format", "%v", err)
			}
			res := verifyOut{Files: results}
			for _, r := range results {
				if r.Status == hashx.StatusOK {
					res.OK++
				} else {
					res.Failed++
				}
			}
			if res.Failed > 0 {
				e := out.E(out.CodeHashMismatch, "download the files that are not ok again, or check that the list is theirs, and run "+rerun()+" once more", "%d of %d files are not ok: %s", res.Failed, len(results), notOK(results))
				return softFail(cmd, res, e)
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&sumFile, "sum-file", "", flagDict["sum-file"].usage)
	return cmd
}

// notOK counts the files that are not ok by their state, such as
// "1 mismatch, 2 missing".
func notOK(results []hashx.Result) string {
	n := map[string]int{}
	for _, r := range results {
		n[r.Status]++
	}
	var parts []string
	for _, s := range []string{hashx.StatusMismatch, hashx.StatusMissing, hashx.StatusUnlisted} {
		if n[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[s], s))
		}
	}
	return strings.Join(parts, ", ")
}

type verifyOut struct {
	Files  []hashx.Result `json:"files"`
	OK     int            `json:"ok"`
	Failed int            `json:"failed"`
}

func (v verifyOut) Text() string {
	var b strings.Builder
	for _, f := range v.Files {
		fmt.Fprintf(&b, "%-8s  %s\n", f.Status, out.SafeText(f.File))
	}
	fmt.Fprintf(&b, "%d ok, %d failed\n", v.OK, v.Failed)
	return b.String()
}
