package cli

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// flagDef is one row of the flag dictionary: a flag has one type and one
// meaning in every command. TestFlagsFollowTheDictionary checks it.
type flagDef struct {
	typ   string
	usage string
}

var flagDict = map[string]flagDef{
	"to":              {"string", "the file to write; its extension names the format where the command writes several; missing folders are made"},
	"to-dir":          {"string", "the folder for many results; each takes its input's name"},
	"format":          {"string", "the format to write where --to does not say it"},
	"overwrite":       {"bool", "replace an output file that exists; the input is never replaced"},
	"yes":             {"bool", "a person said yes; an agent never adds it on its own"},
	"pages":           {"string", "page selection such as 1-3,5, even, odd or l for the last page"},
	"password-file":   {"string", "file holding the password, or - for standard input"},
	"sum-file":        {"string", "sha256sum-style list of checksums to compare with"},
	"after":           {"int", "put the pages just after this page number of the input; 0 puts them first"},
	"degrees":         {"int", "clockwise rotation in degrees, a multiple of 90 (90, 180, 270; -90 turns left)"},
	"timeout":         {"duration", "how long the command may run"},
	"file":            {"string", "read the input from this file instead of TEXT or stdin"},
	"key-file":        {"string", "file holding the HMAC key (first line), or - for standard input; the key is never printed"},
	"encoding":        {"string", "the text encoding: "},
	"count":           {"int", "how many to make, 1 to 1000"},
	"indent":          {"int", "spaces per level"},
	"minify":          {"bool", "write the result on one line"},
	"seed":            {"string", "start the random values from this whole number, to make the same data again"},
	"sort-keys":       {"bool", "sort the keys of every JSON object"},
	"delimiter":       {"string", "the character between CSV fields: one character, or tab"},
	"no-header":       {"bool", "the CSV has no header row: rows are lists, not objects"},
	"replace":         {"string", "a regular expression (RE2) whose matches are replaced"},
	"with":            {"string", "the text that replaces each match"},
	"limit":           {"int", "the most items to show; 0 is no limit"},
	"recursive":       {"bool", "include everything under a folder"},
	"passphrase-file": {"string", "file holding the passphrase (first line), or - for standard input; never an argument"},
	"recipient-file":  {"stringArray", "file of age1pq1... recipients, one a line; more than once for several"},
	"identity-file":   {"string", "file of age secret keys to try"},
	"all":             {"bool", "also what is normally left out"},
	"zone":            {"stringArray", "a time zone: an IANA name such as Asia/Jakarta, UTC, local or an offset such as +07:00"},
	"in":              {"string", "the time zone a time without an offset is read in"},
	"to-delimiter":    {"string", "the character between CSV fields in the result: one character, or tab"},
	"crlf":            {"bool", "end each CSV line with \\r\\n instead of \\n"},
	"columns":         {"string", "the CSV columns to keep, in order, separated by commas"},
	"drop":            {"string", "the CSV columns to leave out, separated by commas"},
	"rename":          {"stringArray", "rename a CSV column: OLD=NEW"},
	"rows":            {"int", "the data rows in each file"},
	"key":             {"string", "the CSV column that names each row, to match rows by it"},
	"private-key":     {"string", "file holding the private key (PEM or DER) to match with the first certificate"},
	"step":            {"stringArray", "one command of the snippet, as typed after toolips; give it once per step, in order"},
	"description":     {"string", "a line that says what the snippet is for"},
	"wait":            {"duration", "how long the command waits for a long run before it answers with the run's ID"},
	"attach":          {"string", "come back to the long run with this ID: wait for it and print its answer"},
	"offset":          {"int", "with --attach: read the run's log from this byte on"},
	"stop":            {"bool", "with --attach: stop the run"},
	"remove":          {"bool", "with --attach: remove an ended run and its log"},
	"watch":           {"string", "run on each new file of this folder until Ctrl-C or --timeout"},
	"from":            {"string", "a JSON file of what to write into the input, or - for standard input"},
}

func addTo(cmd *cobra.Command)    { cmd.Flags().String("to", "", flagDict["to"].usage) }
func addToDir(cmd *cobra.Command) { cmd.Flags().String("to-dir", "", flagDict["to-dir"].usage) }
func addOverwrite(cmd *cobra.Command) {
	cmd.Flags().Bool("overwrite", false, flagDict["overwrite"].usage)
	// Replacing more than three files needs --yes from an agent.
	_ = cmd.Flags().SetAnnotation("overwrite", "tier", []string{string(tierConfirm)})
}

// addPages gives a command --pages. what says what the command does without
// it: "required", or "without it every page ...".
func addPages(cmd *cobra.Command, p *string, what string) {
	cmd.Flags().StringVar(p, "pages", "", flagDict["pages"].usage+"; "+what)
}
func addDegrees(cmd *cobra.Command, p *int) {
	cmd.Flags().IntVar(p, "degrees", 90, flagDict["degrees"].usage)
}
func addTimeout(cmd *cobra.Command, p *time.Duration) {
	cmd.Flags().DurationVar(p, "timeout", 10*time.Second, flagDict["timeout"].usage)
}

// addWriteFlags gives a command --to (one file) and --overwrite.
func addWriteFlags(cmd *cobra.Command) {
	addTo(cmd)
	addOverwrite(cmd)
}

// addBatchFlags gives a command --to, --to-dir and --overwrite.
func addBatchFlags(cmd *cobra.Command) {
	addTo(cmd)
	addToDir(cmd)
	addOverwrite(cmd)
}

// addDirFlags gives a command --to-dir and --overwrite.
func addDirFlags(cmd *cobra.Command) {
	addToDir(cmd)
	addOverwrite(cmd)
}

// checkSharedFlags refuses, before any work, the values of the shared flags
// that no command takes: "-" as --to or --to-dir, which would make a file
// or folder named "-" (standard output carries the result, so toolips does
// not write a file there), a --pages that is not a page selection, and a
// --degrees that is not a multiple of 90. A --pages that names a page the
// PDF args[0] does not have is refused here too.
func checkSharedFlags(cmd *cobra.Command, args []string) error {
	for _, name := range []string{"to", "to-dir"} {
		if v, err := cmd.Flags().GetString(name); err == nil && v == "-" {
			return out.Usage("--%s - is not taken: standard output carries the result; name a file or folder", name)
		}
	}
	if v, err := cmd.Flags().GetString("pages"); err == nil && v != "" {
		if err := pdfx.CheckPages(v); err != nil {
			return out.Usage("%v", err)
		}
		// The range check every --pages goes through, also a dry run: a
		// page the PDF does not have is USAGE, never a clipped success. A
		// file that cannot be read is left to the command.
		if len(args) > 0 {
			if err := pdfx.FitPages(context.Background(), args[0], v); errors.Is(err, pdfx.ErrPageArg) {
				return out.Usage("%v", err)
			}
		}
	}
	if v, err := cmd.Flags().GetInt("degrees"); err == nil && v%90 != 0 {
		return out.Usage("--degrees must be a multiple of 90, such as 90, 180 or 270 (got %d)", v)
	}
	return nil
}

// outTarget returns --to and --to-dir; either may be empty.
func outTarget(cmd *cobra.Command) (to, toDir string) {
	to, _ = cmd.Flags().GetString("to")
	toDir, _ = cmd.Flags().GetString("to-dir")
	return to, toDir
}

// invoked is the command line of this run, kept so a hint can name the
// exact command to run next.
var invoked []string

// shownArgs maps an argument of this run to the form the output shows, such
// as a URL without its user name and password. showArgAs fills it.
var shownArgs map[string]string

// showArgAs makes the output show the argument arg as shown: in the input
// echoed in the data and in the command a hint names.
func showArgAs(arg, shown string) {
	if arg == shown {
		return
	}
	if shownArgs == nil {
		shownArgs = map[string]string{}
	}
	shownArgs[arg] = shown
	out.P.Retry = rerun()
}

// shownInputs is args as the output shows them (see showArgAs).
func shownInputs(args []string) []string {
	shown := make([]string, len(args))
	for i, a := range args {
		if s, ok := shownArgs[a]; ok {
			a = s
		}
		shown[i] = a
	}
	return shown
}

// rerun returns the command of this run with extra flags added, as a hint
// sentence's command: `toolips image compress a.png --to b.png --overwrite`.
// --dry-run is left out, because the next step is the real run. After "--"
// every word is an input, so the extra flags go before it and the words
// after it stay as they are. A "--" or "--dry-run" that is the value of a
// flag (--watermark --) stays where it is.
func rerun(extra ...string) string {
	args := shownInputs(invoked)
	end, values := endOfFlags(invokedFlags, args)
	parts := []string{"toolips"}
	for i, a := range args[:end] {
		if values[i] && i > 0 && secretFileFlags[args[i-1]] && a != "-" {
			a = "FILE"
		} else if name, _, ok := strings.Cut(a, "="); ok && secretFileFlags[name] {
			a = name + "=FILE"
		}
		if values[i] || (a != "--dry-run" && !strings.HasPrefix(a, "--dry-run=")) {
			parts = append(parts, shellQuote(a))
		}
	}
	for _, a := range slices.Concat(extra, args[end:]) {
		parts = append(parts, shellQuote(a))
	}
	return "`" + strings.Join(parts, " ") + "`"
}

// secretFileFlags name a file that holds a secret; a hint shows their value as
// FILE, so a path typed in the wrong place is never repeated back.
var secretFileFlags = map[string]bool{"--password-file": true, "--hash-file": true, "--key-file": true}

// invokedFlags is the flag set that parsed invoked; setHintCommands sets it.
var invokedFlags *pflag.FlagSet

// endOfFlags reads args as pflag does: it returns the index of the "--" that
// ends the flags (len(args) when there is none) and which args are the
// value of the flag before them. With fs nil no flag takes a value.
func endOfFlags(fs *pflag.FlagSet, args []string) (int, map[int]bool) {
	values := map[int]bool{}
	takesValue := func(f *pflag.Flag) bool { return f != nil && f.NoOptDefVal == "" }
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return i, values
		case fs == nil || len(a) < 2 || a[0] != '-':
		case strings.HasPrefix(a, "--"):
			if !strings.Contains(a, "=") && takesValue(fs.Lookup(a[2:])) && i+1 < len(args) {
				i++
				values[i] = true
			}
		default:
			for j := 1; j < len(a); j++ {
				f := fs.ShorthandLookup(a[j : j+1])
				if f == nil || !takesValue(f) {
					continue
				}
				if j == len(a)-1 && i+1 < len(args) {
					i++
					values[i] = true
				}
				break
			}
		}
	}
	return len(args), values
}

// setHintCommands tells the printer the two commands a hint may name: this
// command's help, and this run again.
func setHintCommands(cmd *cobra.Command) {
	help := "toolips --help"
	if cmd != nil && cmd.Root() != cmd {
		help = cmd.CommandPath() + " --help"
	}
	if cmd != nil {
		invokedFlags = cmd.Flags()
	}
	out.P.Help = "`" + help + "`"
	out.P.Retry = rerun()
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`*?[]{}<>|&;()!#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// refuseOverwrite stops a write that would replace an existing file, unless
// --overwrite is set. It runs in --dry-run too, so the plan shows the stop.
func refuseOverwrite(cmd *cobra.Command, path string) error {
	if err := refuseInputAsOutput(cmd, path); err != nil {
		return err
	}
	if ow, _ := cmd.Flags().GetBool("overwrite"); ow {
		return nil
	}
	if _, err := os.Lstat(path); err == nil {
		e := out.E(out.CodeOutputExists, "to replace it, run "+rerun("--overwrite"), "%s already exists", path)
		if g.dryRun {
			e.Message += "; a dry run stops here as the real run would"
		}
		return e
	}
	return nil
}

// refuseInputAsOutput stops a write onto one of the command's own inputs;
// --overwrite does not lift it.
func refuseInputAsOutput(cmd *cobra.Command, path string) error {
	return refuseInputsAsOutput(path, cmd.Flags().Args())
}

// refuseInputsAsOutput stops a write onto one of inputs.
func refuseInputsAsOutput(path string, inputs []string) error {
	dst, err := os.Stat(path)
	if err != nil {
		return nil
	}
	for _, a := range inputs {
		if src, err := os.Stat(a); err == nil && os.SameFile(src, dst) {
			return out.E(out.CodeUsage, "choose another --to; the input is never replaced", "%s is the input and the output", path)
		}
	}
	return nil
}

// notFound is INPUT_NOT_FOUND for the input path: "PATH: what". A "-" gets
// words of its own: the commands that read standard input take it before
// they look for a file, so here it was meant as standard input.
func notFound(path, hint, what string) *out.Error {
	if path == "-" {
		return out.E(out.CodeInputNotFound, "save the input to a file and give its name (a file named - is ./-); for the arguments, run "+out.P.Help,
			"- is not read as standard input here, and there is no file of that name")
	}
	return out.E(out.CodeInputNotFound, hint, "%s: %s", path, what)
}

// requireFiles returns an INPUT_NOT_FOUND error (exit 3) for the first path
// that does not exist, so a missing input fails the same way everywhere.
func requireFiles(paths []string) *out.Error {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return notFound(p, "check the file path", "no such file")
		}
	}
	return nil
}

// requirePDFFiles is requireFiles for the commands that read PDFs: it also
// refuses a folder where a PDF is expected, with READ_FAILED (exit 1), before
// the command does any work. A folder opens, and reading one fails in a
// different way on each system (on Linux its size looks endless, which would
// read as a PDF that is too large); a dry run reads nothing and would say it
// is fine. A PDF cut short (pdfx.Whole) is PDF_INVALID (exit 2) here too:
// pdfcpu would rebuild it and read it as whole.
func requirePDFFiles(paths []string) *out.Error {
	if err := requireFiles(paths); err != nil {
		return err
	}
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return out.E(out.CodeReadFailed, "check that the file can be read", "cannot read %s: it is a folder", p)
		}
		if err := pdfx.Whole(p); errors.Is(err, pdfx.ErrCut) {
			return out.E(out.CodePDFInvalid, "get the whole file again: a download or copy may have stopped early", "%s: %v", p, err)
		}
	}
	return nil
}
