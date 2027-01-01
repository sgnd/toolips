package cli

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
)

// input is one input of a command that takes several: a file to work on,
// or an argument that gave none, with its error.
type input struct {
	path string
	err  *out.Error
}

// expandInputs turns file arguments, quoted globs and folders into the list
// of inputs, in the order of the arguments; a glob and a folder give their
// files sorted, and folders are read one level deep. Agents often pass a
// literal "*.jpg"; shells may already expand it, so plain files are kept as
// they are. An argument that names a file or folder that exists is that file
// or folder, also when its name holds *, ? or [ (as "scan [1].jpg" does);
// only an argument that names nothing is read as a glob, and in a glob the
// longest leading folder path that exists is taken as named (see
// globFiles). An argument that
// gives no file (a missing path, a glob or a
// folder with no file that keep accepts) is one input with an
// INPUT_NOT_FOUND error, so the other inputs still run. kind names the files
// in errors ("images", "files"); hint is the next step for a missing input.
func expandInputs(args []string, keep func(string) bool, kind, hint string) []input {
	seen := make(map[string]struct{})
	var ins []input
	add := func(paths ...string) {
		for _, p := range paths {
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			ins = append(ins, input{path: p})
		}
	}
	missing := func(arg, format string, a ...any) {
		ins = append(ins, input{path: arg, err: out.E(out.CodeInputNotFound, hint, format, a...)})
	}
	for _, arg := range args {
		_, statErr := os.Lstat(arg)
		if statErr != nil && strings.ContainsAny(arg, "*?[") {
			matches, err := globFiles(arg)
			if err != nil {
				ins = append(ins, input{path: arg, err: out.Usage("%s: %v", arg, err)})
				continue
			}
			var kept []string
			for _, m := range matches {
				if st, err := os.Stat(m); err == nil && !st.IsDir() && keep(m) {
					kept = append(kept, m)
				}
			}
			if len(kept) == 0 {
				missing(arg, "no %s matched %q", kind, arg)
				continue
			}
			sort.Strings(kept)
			add(kept...)
			continue
		}
		st, err := os.Stat(arg)
		if err != nil {
			ins = append(ins, input{path: arg, err: notFound(arg, hint, "no such file")})
			continue
		}
		if !st.IsDir() {
			add(arg)
			continue
		}
		entries, err := os.ReadDir(arg)
		if err != nil {
			ins = append(ins, input{path: arg, err: out.E(out.CodeReadFailed, "check that the folder can be read", "cannot read %s: %v", arg, err)})
			continue
		}
		var kept []string
		for _, e := range entries {
			p := filepath.Join(arg, e.Name())
			if !e.IsDir() && keep(p) {
				kept = append(kept, p)
			}
		}
		if len(kept) == 0 {
			missing(arg, "no %s in folder %q", kind, arg)
			continue
		}
		sort.Strings(kept)
		add(kept...)
	}
	return ins
}

// expandGlobs is args with each argument that names nothing and holds *, ?
// or [ replaced by the files it matches, in name order, as expandInputs
// reads a glob. One that matches no file stays as it is, so the command
// reports it as missing.
func expandGlobs(args []string) []string {
	var all []string
	for _, a := range args {
		if _, err := os.Lstat(a); err != nil && strings.ContainsAny(a, "*?[") {
			matches, _ := globFiles(a)
			var files []string
			for _, m := range matches {
				if st, err := os.Stat(m); err == nil && !st.IsDir() {
					files = append(files, m)
				}
			}
			if len(files) > 0 {
				sort.Strings(files)
				all = append(all, files...)
				continue
			}
		}
		all = append(all, a)
	}
	return all
}

// globFiles is filepath.Glob, except that the longest leading folder path
// of arg that names a folder that exists is that folder, also when its
// names hold *, ? or [ ("photos [2024]/*.png", "photos [2024]/sub*/*.png").
// Only the rest is matched inside it, one part at a time, as filepath.Glob
// does; a part that names no folder is a pattern.
func globFiles(arg string) ([]string, error) {
	if _, err := filepath.Match(arg, ""); err != nil {
		return nil, err
	}
	root := filepath.Dir(arg)
	for {
		if st, err := os.Stat(root); err == nil && st.IsDir() {
			break
		}
		up := filepath.Dir(root)
		if up == root {
			return filepath.Glob(arg)
		}
		root = up
	}
	rest, err := filepath.Rel(root, arg)
	if err != nil {
		return filepath.Glob(arg)
	}
	return matchIn(root, strings.Split(rest, string(filepath.Separator))), nil
}

// matchIn matches the path parts in folder dir: each part but the last
// names folders, the last names what is matched. A folder that cannot be
// read matches nothing, as in filepath.Glob.
func matchIn(dir string, parts []string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var matches []string
	for _, e := range entries {
		if ok, _ := filepath.Match(parts[0], e.Name()); !ok {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if len(parts) == 1 {
			matches = append(matches, p)
		} else if st, err := os.Stat(p); err == nil && st.IsDir() {
			matches = append(matches, matchIn(p, parts[1:])...)
		}
	}
	return matches
}

func paths(ins []input) []string {
	p := make([]string, len(ins))
	for i, in := range ins {
		p[i] = in.path
	}
	return p
}

func anyFile(string) bool { return true }

// readSecretLine reads the first line of path, or of stdin when path is "-".
// Secrets (passwords, tokens) come this way, never as an argument, so they
// do not show in the process list or shell history. what names the secret
// in errors; hint says where to look; limit caps the bytes read.
func readSecretLine(cmd *cobra.Command, path, what, hint string, limit int64) (string, error) {
	var r io.Reader = cmd.InOrStdin()
	if path != "-" {
		// The answer names the file by its flag, never by its path, and
		// the command in the hint shows FILE in its place: a value given
		// to a secret's flag is kept out of the output and of logs.
		showArgAs(path, "FILE")
		f, err := os.Open(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return "", out.E(out.CodeInputNotFound, hint, "the %s file does not exist", what)
			}
			return "", out.E(out.CodeReadFailed, hint, "cannot read the %s file: %s", what, causeOf(err))
		}
		defer f.Close()
		r = f
	}
	// Every failure here is a read of the secret, from a file or from
	// standard input, whose error may name /dev/stdin or another path.
	line, err := bufio.NewReader(io.LimitReader(r, limit+1)).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", out.E(out.CodeReadFailed, hint, "cannot read the %s: %s", what, causeOf(err))
	}
	// A first line longer than the limit is refused, never cut short: a
	// shorter secret than the one in the file would give a wrong result.
	if int64(len(strings.TrimRight(line, "\r\n"))) > limit {
		return "", out.E(out.CodeInputTooLarge, hint, "the %s is over %d bytes", what, limit)
	}
	v := strings.TrimRight(line, "\r\n")
	if v == "" {
		if path == "-" {
			return "", out.Usage("no %s was given: standard input was empty", what).WithHint(hint)
		}
		return "", out.Usage("the %s is empty", what).WithHint(hint)
	}
	return v, nil
}

// causeOf is the error text without the path a file error names.
func causeOf(err error) string {
	if _, cause, ok := fileError(err); ok {
		return cause
	}
	return err.Error()
}
