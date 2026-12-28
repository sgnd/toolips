package cli

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/datax"
	"github.com/sgnd/toolips/internal/out"
)

const dataInputHelp = `The input is FILE, or the whole of stdin when FILE is left out or is "-".
It may be at most 16 MiB and must be UTF-8. Lists and objects may nest 512
levels deep.`

const dataNumbersHelp = `Keys keep their order and numbers keep the digits they were written with:
nothing is rounded.`

func dataJSONFormat() *cobra.Command {
	var style datax.Style
	cmd := &cobra.Command{
		Long: `Pretty-print JSON with 2 spaces per level (--indent sets 1 to 8), or write
it on one line with --minify. --sort-keys sorts the keys of every object.

` + dataInputHelp + `

` + dataNumbersHelp + `
A key written twice in one object is JSON_INVALID (exit 2).

The result is printed, or written to --to. Input that is not valid JSON is
JSON_INVALID (exit 2), with the line and column.`,
		Example: `  toolips data json format a.json
  curl -s https://example.com/api | toolips data json format --sort-keys
  toolips data json format a.json --minify --to a.min.json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if style.Indent < 1 || style.Indent > 8 {
				return out.Usage("--indent must be 1 to 8 (got %d)", style.Indent)
			}
			v, err := readJSON(cmd, args)
			if err != nil {
				return err
			}
			return dataResult(cmd, "", "json", datax.FormatJSON(v, style))
		},
	}
	cmd.Flags().IntVar(&style.Indent, "indent", 2, flagDict["indent"].usage+", 1 to 8")
	cmd.Flags().BoolVar(&style.Minify, "minify", false, flagDict["minify"].usage)
	cmd.Flags().BoolVar(&style.SortKeys, "sort-keys", false, flagDict["sort-keys"].usage)
	addWriteFlags(cmd)
	return cmd
}

func dataJSONCheck() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Check that the input is one valid JSON value, and change nothing.

` + dataInputHelp + ` Valid input answers valid: true. Input that is not
valid JSON is JSON_INVALID (exit 2), and the message names the line and
column of the first mistake. Deeper nesting is DATA_TOO_COMPLEX (exit 2).`,
		Example: `  toolips data json check a.json
  cat a.json | toolips data json check`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := readDataBytes(cmd, args)
			if err != nil {
				return err
			}
			if err := datax.CheckJSON(b); err != nil {
				return dataError(err, "json")
			}
			return done(cmd, dataCheckOut{Format: "json", Valid: true, Bytes: len(b)})
		},
	}
	return cmd
}

// convertFlags are the flags of the three convert commands.
type convertFlags struct {
	format, delimiter string
	noHeader, minify  bool
}

func addConvertFlags(cmd *cobra.Command, f *convertFlags, targets []string) {
	cmd.Flags().StringVar(&f.format, "format", "", flagDict["format"].usage+": "+strings.Join(targets, " or "))
	cmd.Flags().StringVar(&f.delimiter, "delimiter", ",", flagDict["delimiter"].usage)
	cmd.Flags().BoolVar(&f.noHeader, "no-header", false, flagDict["no-header"].usage)
	if slices.Contains(targets, "json") {
		cmd.Flags().BoolVar(&f.minify, "minify", false, flagDict["minify"].usage)
	}
	addWriteFlags(cmd)
}

const convertTargetHelp = `The target format is the extension of --to (.json, .yaml or .yml, .csv),
or --format when the result is printed.`

// treeTargetHelp is convertTargetHelp for the commands that write no CSV.
const treeTargetHelp = `The target format is the extension of --to (.json, .yaml or .yml), or
--format when the result is printed.`

const csvShapeHelp = `CSV is written from a list of objects (a header row of every key, in the
order first seen, then one row each; a missing key is an empty cell) or a
list of lists (one row each); any other shape is DATA_UNSUPPORTED (exit 2).
A list or object inside a cell is written as JSON, null as an empty cell.
--no-header leaves out the header row; --delimiter sets the separator.
Cells are written as they are: a cell that starts with = may run as a
formula when a spreadsheet opens the file.`

func dataJSONConvert() *cobra.Command {
	var f convertFlags
	cmd := &cobra.Command{
		Long: `Convert JSON to YAML or CSV.

` + dataInputHelp + `

` + dataNumbersHelp + `

` + convertTargetHelp + `

` + csvShapeHelp,
		Example: `  toolips data json convert a.json --format yaml
  toolips data json convert users.json --to users.csv
  cat a.json | toolips data json convert --format csv --delimiter ";"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConvert(cmd, args, "json", []string{"yaml", "csv"}, f)
		},
	}
	addConvertFlags(cmd, &f, []string{"yaml", "csv"})
	return cmd
}

func dataYAMLConvert() *cobra.Command {
	var f convertFlags
	cmd := &cobra.Command{
		Long: `Convert YAML to JSON or CSV. Anchors, aliases and merge keys (<<) are
expanded; an input whose aliases would expand past about a million values
(a "billion laughs" file) is DATA_TOO_COMPLEX (exit 2), as is nesting
deeper than 512 levels. The input must be one YAML document. .inf and .nan
have no JSON form and are DATA_UNSUPPORTED (exit 2). Timestamps and !!binary
values pass through as their text. A key written twice in one mapping is
YAML_INVALID (exit 2); keys that differ in YAML but are the same JSON string
(1 and "1", null and "null") are DATA_UNSUPPORTED (exit 2).

` + dataInputHelp + `

` + dataNumbersHelp + `

` + convertTargetHelp + ` JSON is written with 2 spaces per
level, or on one line with --minify.

` + csvShapeHelp,
		Example: `  toolips data yaml convert compose.yaml --format json
  toolips data yaml convert a.yaml --to a.json
  toolips data yaml convert rows.yaml --format csv`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConvert(cmd, args, "yaml", []string{"json", "csv"}, f)
		},
	}
	addConvertFlags(cmd, &f, []string{"json", "csv"})
	return cmd
}

func dataCSVConvert() *cobra.Command {
	var f convertFlags
	cmd := &cobra.Command{
		Long: `Convert CSV to JSON or YAML: a list with one object per row, keyed by the
header row, or with --no-header one list per row. Every cell stays text:
no type is guessed, so 007 stays "007". --delimiter sets the separator
(default ",", or tab). Every row must have as many fields as the header;
a ragged row, an open quote or a column name used twice is CSV_INVALID
(exit 2), with the line.

` + dataInputHelp + `

` + convertTargetHelp + ` JSON is written with 2 spaces per
level, or on one line with --minify.`,
		Example: `  toolips data csv convert users.csv --format json
  toolips data csv convert export.tsv --delimiter tab --to export.yaml
  cat a.csv | toolips data csv convert --format json --no-header`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConvert(cmd, args, "csv", []string{"json", "yaml"}, f)
		},
	}
	addConvertFlags(cmd, &f, []string{"json", "yaml"})
	return cmd
}

// runConvert reads the input as from and writes it in the target format.
func runConvert(cmd *cobra.Command, args []string, from string, targets []string, f convertFlags) error {
	to, _ := outTarget(cmd)
	target, err := convertTarget(to, f.format, from, targets)
	if err != nil {
		return err
	}
	comma, err := parseDelimiter(f.delimiter)
	if err != nil {
		return err
	}
	opts := datax.CSVOptions{Comma: comma, NoHeader: f.noHeader}
	b, err := readDataBytes(cmd, args)
	if err != nil {
		return err
	}
	var v *datax.Value
	if from == "csv" {
		if v, err = datax.ParseCSV(b, opts); err != nil {
			return dataError(err, from)
		}
	} else if v, err = parseAs(from, b); err != nil {
		return err
	}
	var res []byte
	switch target {
	case "json":
		res = datax.FormatJSON(v, datax.Style{Indent: 2, Minify: f.minify})
	case "yaml":
		res, err = datax.FormatYAML(v)
	default:
		res, err = datax.FormatCSV(v, opts)
	}
	if err != nil {
		return dataError(err, target)
	}
	return dataResult(cmd, from, target, res)
}

// dataExt maps the extension of --to to its format.
var dataExt = map[string]string{".json": "json", ".yaml": "yaml", ".yml": "yaml", ".csv": "csv"}

// convertTarget is the format to write: the extension of --to, or
// --format. A conversion to its own format, a format the command does not
// write, or --to and --format that disagree is a USAGE error.
func convertTarget(to, format, from string, targets []string) (string, error) {
	choices := strings.Join(targets, " or ")
	fromExt := ""
	if to != "" {
		fromExt = dataExt[strings.ToLower(filepath.Ext(to))]
		if fromExt == "" && format == "" {
			return "", out.Usage("%s has no extension that names %s; add one, or use --format", to, choices)
		}
	}
	switch {
	case format != "" && !slices.Contains(targets, format):
		return "", out.Usage("--format must be %s (got %q)", choices, format)
	case fromExt != "" && format != "" && fromExt != format:
		return "", out.Usage("--to %s says %s but --format says %s; use one of them", to, fromExt, format)
	case format != "":
		return format, nil
	case fromExt != "" && !slices.Contains(targets, fromExt):
		return "", out.Usage("--to %s names %s; this command writes %s", to, fromExt, choices)
	case fromExt != "":
		return fromExt, nil
	}
	return "", out.Usage("name the format to write: --format %s, or a --to file with that extension", strings.Join(targets, "|")).
		WithHint("for example `toolips data " + from + " convert FILE --format " + targets[0] + "`")
}

// parseDelimiter reads --delimiter: one character, or "tab".
func parseDelimiter(s string) (rune, error) { return parseDelimiterFlag("delimiter", s) }

// parseDelimiterFlag reads a separator given to --flag.
func parseDelimiterFlag(flag, s string) (rune, error) {
	if s == "tab" || s == `\t` {
		return '\t', nil
	}
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 || size != len(s) || r == utf8.RuneError || r == '"' || r == '\r' || r == '\n' {
		return 0, out.Usage(`--%s must be one character other than a quote or a line break, or tab (got %q)`, flag, s)
	}
	return r, nil
}

// readDataBytes reads FILE, or stdin when it is left out or is "-", within
// the limit of the text commands.
func readDataBytes(cmd *cobra.Command, args []string) ([]byte, error) {
	file := ""
	if len(args) == 1 && args[0] != "-" {
		file = args[0]
	}
	return readTextInput(cmd, nil, file)
}

func readJSON(cmd *cobra.Command, args []string) (*datax.Value, error) {
	b, err := readDataBytes(cmd, args)
	if err != nil {
		return nil, err
	}
	v, err := datax.ParseJSON(b)
	if err != nil {
		return nil, dataError(err, "json")
	}
	return v, nil
}

var invalidCode = map[string]out.Code{
	"json": out.CodeJSONInvalid, "yaml": out.CodeYAMLInvalid, "csv": out.CodeCSVInvalid,
	"xml": out.CodeXMLInvalid, "toml": out.CodeTOMLInvalid,
}

// dataError is the answer for an error of datax while reading or writing
// format.
func dataError(err error, format string) error {
	var se *datax.SyntaxError
	switch {
	case errors.As(err, &se):
		return out.E(invalidCode[format], "fix the input at the place the message names", "the input is not valid %s: %s", strings.ToUpper(format), se.Error())
	case errors.Is(err, datax.ErrTooComplex):
		return out.E(out.CodeDataComplex, "flatten the data, or split it into smaller files", "%v", err)
	case errors.Is(err, datax.ErrUnreadable):
		return out.E(out.CodeDataUnsupp, "remove the part the message names from the input", "%v", err)
	case errors.Is(err, datax.ErrUnsupported):
		return out.E(out.CodeDataUnsupp, "change the data to a shape the target takes, or choose another --format", "%v", err)
	}
	return out.E(out.CodeCommandFailed, "report it as a bug in Toolips", "%s: %v", format, err)
}

type dataCheckOut struct {
	Format string `json:"format"`
	Valid  bool   `json:"valid"`
	Bytes  int    `json:"bytes"`
}

func (d dataCheckOut) Text() string { return "valid " + strings.ToUpper(d.Format) + "\n" }

type dataOut struct {
	From   string   `json:"from,omitempty"`
	Format string   `json:"format"`
	Bytes  int      `json:"bytes"`
	Result string   `json:"text,omitempty"`
	Files  []string `json:"files,omitempty"`
	Note   string   `json:"note,omitempty"`
}

func (d dataOut) Text() string {
	if len(d.Files) > 0 || d.Note != "" {
		return newFilesOut(d.Files, d.Note).Text()
	}
	return out.SafeText(d.Result)
}

// dataResult prints b, or writes it to --to.
func dataResult(cmd *cobra.Command, from, format string, b []byte) error {
	return writeOrPrint(cmd, b, func(files []string, note string) any {
		d := dataOut{From: from, Format: format, Bytes: len(b), Files: files, Note: note}
		if files == nil && note == "" {
			d.Result = string(b)
		}
		return d
	})
}
