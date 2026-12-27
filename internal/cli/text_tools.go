package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/textx"
)

// The batch 2 text commands: edit, query, split and create.

const regexHelp = `A pattern is a regular expression in Go's RE2 syntax: it runs in time
linear in the input, so no pattern can make it hang. Lookahead and
backreferences are not part of RE2. (?i) at the start ignores case.`

// compileRegex reads a pattern; a mistake is USAGE with the reason.
func compileRegex(flag, pattern string, ignoreCase bool) (*regexp.Regexp, error) {
	if ignoreCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		var se *syntax.Error
		reason := err.Error()
		if errors.As(err, &se) {
			reason = se.Code.String()
		}
		return nil, out.Usage("%s is not a valid regular expression: %s", flag, reason).
			WithHint("check the pattern; `toolips text query --help` says what a pattern takes")
	}
	return re, nil
}

// --- edit ---

type textEditOut struct {
	LinesIn       int      `json:"lines_in"`
	LinesOut      int      `json:"lines_out"`
	ReplacedCount int      `json:"replaced_count"`
	Bytes         int      `json:"bytes"`
	Result        string   `json:"text,omitempty"`
	Files         []string `json:"files,omitempty"`
	Note          string   `json:"note,omitempty"`
}

func (t textEditOut) Text() string {
	if len(t.Files) > 0 || t.Note != "" {
		return newFilesOut(t.Files, t.Note).Text()
	}
	return withEndLine(out.SafeText(t.Result))
}

// withEndLine ends s with a line break, unless it is empty or has one.
func withEndLine(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

func textEdit() *cobra.Command {
	var file, replace, with string
	var o textx.EditOptions
	cmd := &cobra.Command{
		Long: `Change a text line by line: replace what a pattern matches, tidy the
spaces, drop lines that repeat, sort the lines. Give at least one change.
They apply in this order, whatever the order of the flags:

  --replace PATTERN --with TEXT   replace every match; $1 or ${name} in
                                  TEXT names a group of the pattern
  --trim                          trim each line, make each run of spaces
                                  and tabs one space, drop blank lines at
                                  the start and end and keep one of a run
  --unique                        keep the first of lines that repeat
  --sort                          sort the lines by their bytes (A before a)

A line ends at a line break; a line break at the end stays.

` + regexHelp + `

` + textInputHelp + ` The result is printed, or written
to --to.`,
		Example: `  toolips text edit --file names.txt --trim --unique --sort
  toolips text edit "2026-12-28" --replace '(\d+)-(\d+)-(\d+)' --with '$3.$2.$1'
  cat log.txt | toolips text edit --replace 'token=\S+' --with 'token=***' --to clean.txt`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			changed := func(n string) bool { return cmd.Flags().Changed(n) }
			if !changed("replace") && !o.Trim && !o.Unique && !o.Sort {
				return out.Usage("give at least one change: --replace, --trim, --unique or --sort")
			}
			if changed("with") && !changed("replace") {
				return out.Usage("--with needs --replace, the pattern to replace")
			}
			if changed("replace") {
				re, err := compileRegex("--replace", replace, false)
				if err != nil {
					return err
				}
				o.Replace, o.With = re, with
			}
			data, err := readTextInput(cmd, args, file)
			if err != nil {
				return err
			}
			r := textx.Edit(string(data), o)
			res := []byte(r.Text)
			return writeOrPrint(cmd, res, func(files []string, note string) any {
				d := textEditOut{LinesIn: r.LinesIn, LinesOut: r.LinesOut, ReplacedCount: r.ReplacedCount, Bytes: len(res), Files: files, Note: note}
				if files == nil && note == "" {
					d.Result = r.Text
				}
				return d
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", flagDict["file"].usage)
	cmd.Flags().StringVar(&replace, "replace", "", flagDict["replace"].usage)
	cmd.Flags().StringVar(&with, "with", "", flagDict["with"].usage)
	cmd.Flags().BoolVar(&o.Trim, "trim", false, "trim each line, make runs of spaces one space, drop extra blank lines")
	cmd.Flags().BoolVar(&o.Unique, "unique", false, "keep the first of lines that repeat")
	cmd.Flags().BoolVar(&o.Sort, "sort", false, "sort the lines by their bytes")
	addWriteFlags(cmd)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}

// --- query ---

type textQueryOut struct {
	Pattern    string        `json:"pattern"`
	MatchCount int           `json:"match_count"`
	Truncated  bool          `json:"truncated"`
	Matches    []textx.Match `json:"matches"`
}

func (d textQueryOut) Text() string {
	if d.MatchCount == 0 {
		return "no match for " + out.SafeText(d.Pattern) + "\n"
	}
	var b strings.Builder
	for _, m := range d.Matches {
		b.WriteString(strconv.Itoa(m.Line) + ":" + strconv.Itoa(m.Column) + ": " + out.SafeText(m.Text) + "\n")
	}
	if d.Truncated {
		b.WriteString(fmt.Sprintf("only the first %d matches are shown: raise --limit\n", d.MatchCount))
	}
	return b.String()
}

func textQuery() *cobra.Command {
	var file string
	var ignoreCase bool
	var limit int
	cmd := &cobra.Command{
		Long: `Find what a regular expression matches in a text, and where: the line and
the column (in characters, from 1) of each match, its text and its groups.

Each match is printed as line:column: text; -o json gives data.matches,
each with line, column, text and groups (a group that took no part is "").
No match is not an error: match_count is 0. At most --limit matches are
listed (1000 unless given; 0 lists all), and data.truncated says when more
were left out. A pattern that cannot be read is USAGE (exit 2).

` + regexHelp + `

` + textInputHelp,
		Example: `  toolips text query 'TODO|FIXME' --file main.go
  toolips text query '(\w+)@example\.com' --file contacts.txt -o json
  journalctl -n 500 | toolips text query 'error' --ignore-case`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 0 {
				return out.Usage("--limit must be 0 (no limit) or more (got %d)", limit)
			}
			re, err := compileRegex("the pattern", args[0], ignoreCase)
			if err != nil {
				return err
			}
			data, err := readTextInput(cmd, args[1:], file)
			if err != nil {
				return err
			}
			found, cut := textx.Query(re, string(data), limit)
			return done(cmd, textQueryOut{Pattern: args[0], MatchCount: len(found), Truncated: cut, Matches: found})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", flagDict["file"].usage)
	cmd.Flags().BoolVar(&ignoreCase, "ignore-case", false, "match upper and lower case alike")
	cmd.Flags().IntVar(&limit, "limit", 1000, flagDict["limit"].usage)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}

// --- split ---

// maxSplitParts is the most parts one split makes.
const maxSplitParts = 10000

type textPart struct {
	Index int    `json:"index"`
	Bytes int    `json:"bytes"`
	Lines int    `json:"lines"`
	Text  string `json:"text"`
}

type textSplitOut struct {
	Mode      string     `json:"mode"`
	Size      int        `json:"size,omitempty"`
	PartCount int        `json:"part_count"`
	Parts     []textPart `json:"parts,omitempty"`
	Files     []string   `json:"files,omitempty"`
	Note      string     `json:"note,omitempty"`
}

func (d textSplitOut) Text() string {
	if len(d.Files) > 0 || d.Note != "" {
		return newFilesOut(d.Files, d.Note).Text()
	}
	if d.PartCount == 0 {
		return "the input is empty: no parts\n"
	}
	var b strings.Builder
	for _, p := range d.Parts {
		fmt.Fprintf(&b, "--- part %d: %d lines, %d bytes\n", p.Index, p.Lines, p.Bytes)
		b.WriteString(withEndLine(out.SafeText(p.Text)))
	}
	return b.String()
}

func textSplit() *cobra.Command {
	var file string
	var lines, size, tokens int
	var headings bool
	cmd := &cobra.Command{
		Long: `Cut a long text into parts, by one of:

  --lines N      N lines in each part
  --bytes N      at most N bytes in each part
  --tokens N     at most about N tokens in each part, a token taken as 4
                 characters: an estimate, as a model's own tokenizer counts
                 differently, so leave room below its limit
  --headings     a new part before each Markdown heading (# to ######),
                 except inside a fenced code block

--bytes and --tokens cut after the last line break that fits, or inside a
line when one line is longer, never inside a character. The parts joined
together are the input again. One split makes at most 10000 parts.

Without --to-dir the parts are printed; -o json gives data.parts, each with
its index, bytes, lines and text. With --to-dir each part is a file named
after the input with its number (notes-001.md, notes-002.md, ...), or
part-001.txt for TEXT or stdin. A file that exists stops the run with
OUTPUT_EXISTS (exit 8) unless --overwrite; replacing more than three files
needs --yes from an agent.

` + textInputHelp,
		Example: `  toolips text split --file notes.md --headings --to-dir notes
  toolips text split --file book.txt --tokens 2000 --to-dir chunks
  cat app.log | toolips text split --lines 1000 --to-dir log-parts`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, n, err := splitMode(cmd, lines, size, tokens, headings)
			if err != nil {
				return err
			}
			data, err := readTextInput(cmd, args, file)
			if err != nil {
				return err
			}
			parts, err := textx.Split(string(data), mode, n, maxSplitParts)
			if err != nil {
				return out.Usage("the split would make more than %d parts: choose a larger size", maxSplitParts)
			}
			res := textSplitOut{Mode: mode, Size: n, PartCount: len(parts)}
			if _, dir := outTarget(cmd); dir != "" {
				files, note, err := writeParts(cmd, dir, file, parts)
				if err != nil {
					return err
				}
				res.Files, res.Note = files, note
				return done(cmd, res)
			}
			res.Parts = make([]textPart, len(parts))
			for i, p := range parts {
				res.Parts[i] = textPart{Index: i + 1, Bytes: len(p), Lines: len(textx.Lines(p)), Text: p}
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&file, "file", "", flagDict["file"].usage)
	cmd.Flags().IntVar(&lines, "lines", 0, "lines in each part")
	cmd.Flags().IntVar(&size, "bytes", 0, "the most bytes in each part")
	cmd.Flags().IntVar(&tokens, "tokens", 0, "about the most tokens in each part, a token taken as 4 characters")
	cmd.Flags().BoolVar(&headings, "headings", false, "start a new part at each Markdown heading")
	addDirFlags(cmd)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}

// splitMode reads the one way to split that was given.
func splitMode(cmd *cobra.Command, lines, size, tokens int, headings bool) (string, int, error) {
	var mode string
	n, given := 0, 0
	for _, m := range []struct {
		flag, mode string
		n          int
	}{{"lines", textx.SplitLines, lines}, {"bytes", textx.SplitBytes, size}, {"tokens", textx.SplitTokens, tokens}} {
		if cmd.Flags().Changed(m.flag) {
			given++
			if m.n < 1 || int64(m.n) > maxTextInput {
				return "", 0, out.Usage("--%s must be 1 or more (got %d)", m.flag, m.n)
			}
			mode, n = m.mode, m.n
		}
	}
	if headings {
		given++
		mode = textx.SplitHeadings
	}
	if given != 1 {
		return "", 0, out.Usage("give one way to split: --lines, --bytes, --tokens or --headings")
	}
	return mode, n, nil
}

// writeParts writes each part into dir, named after the input file.
func writeParts(cmd *cobra.Command, dir, input string, parts []string) ([]string, string, error) {
	base, ext := "part", ".txt"
	if input != "" && input != "-" {
		ext = filepath.Ext(input)
		base = strings.TrimSuffix(filepath.Base(input), ext)
	}
	width := max(3, len(strconv.Itoa(len(parts))))
	names := make([]string, len(parts))
	replaced := 0
	for i := range parts {
		names[i] = filepath.Join(dir, fmt.Sprintf("%s-%0*d%s", base, width, i+1, ext))
		if err := refuseOverwrite(cmd, names[i]); err != nil {
			return nil, "", err
		}
		if _, err := os.Lstat(names[i]); err == nil {
			replaced++
		}
	}
	if err := confirmReplace(cmd, replaced, dir); err != nil {
		return nil, "", err
	}
	if g.dryRun {
		return nil, fmt.Sprintf("would write %d files in %s", len(parts), dir), nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", writeFailed(dir, err)
	}
	for i, p := range parts {
		if err := filex.Write(names[i], filex.Mode, func(w io.Writer) error {
			_, err := io.WriteString(w, p)
			return err
		}); err != nil {
			if e, ok := classify(err); ok {
				return nil, "", e
			}
			return nil, "", writeFailed(names[i], err)
		}
	}
	return names, "", nil
}

// --- create ---

var createKinds = []string{"lorem", "ulid"}

type textCreateOut struct {
	Kind  string   `json:"kind"`
	Words int      `json:"words,omitempty"`
	Items []string `json:"items"`
}

func (d textCreateOut) Text() string { return strings.Join(d.Items, "\n") + "\n" }

// ulidNow is the clock of ULIDs; a test sets it.
var ulidNow = time.Now

func textCreate() *cobra.Command {
	var words, count int
	cmd := &cobra.Command{
		Long: `Make a text of one kind:

  lorem   placeholder text: --words N words (50 unless given, 1 to 10000)
          of the classic "Lorem ipsum" passage, in sentences of up to eight
          words. The same --words always gives the same text.
  ulid    ULIDs: 26 characters, the time in milliseconds then 80 random
          bits from the system's secure random source, so they sort by the
          time they were made. --count makes up to 1000, one per line.

For UUIDs use ` + "`toolips security uuid create`" + `.`,
		Example: `  toolips text create lorem --words 30
  toolips text create ulid --count 5`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res := textCreateOut{Kind: args[0]}
			switch args[0] {
			case "lorem":
				if cmd.Flags().Changed("count") {
					return out.Usage("--count is for ulid; lorem takes --words")
				}
				if words < 1 || words > 10000 {
					return out.Usage("--words must be 1 to 10000 (got %d)", words)
				}
				res.Words, res.Items = words, []string{textx.Lorem(words)}
			case "ulid":
				if cmd.Flags().Changed("words") {
					return out.Usage("--words is for lorem; ulid takes --count")
				}
				if err := checkCount(count); err != nil {
					return err
				}
				for range count {
					id, err := textx.ULID(ulidNow(), nil)
					if err != nil {
						return out.E(out.CodeCommandFailed, "try again; report it as a bug in Toolips if it stays", "the random source failed")
					}
					res.Items = append(res.Items, id)
				}
			case "uuid":
				return out.Usage("text create makes lorem or ulid").WithHint("for UUIDs run `toolips security uuid create`")
			default:
				return out.Usage("text create makes %s (got %q)", strings.Join(createKinds, " or "), args[0])
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().IntVar(&words, "words", 50, "words of lorem text, 1 to 10000")
	cmd.Flags().IntVar(&count, "count", 1, flagDict["count"].usage)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}
