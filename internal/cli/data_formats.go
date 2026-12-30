package cli

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/datax"
	"github.com/sgnd/toolips/internal/out"
)

// The batch 2 data commands: show, query, compare and create for JSON;
// format, check and compare for YAML; format, check, convert and query for
// XML; format, check and convert for TOML.

const xmlSafetyHelp = `XML is read in strict mode and must be UTF-8. Toolips reads no DTD: a
DOCTYPE that declares an entity is DATA_UNSUPPORTED (exit 2), and no
entity other than the five of XML (&amp; &lt; &gt; &quot; &apos;) and
character references is expanded, so nothing is fetched from a file or
the network.`

const tomlOrderHelp = `TOML keys come out sorted, and comments are not kept: the reader holds
no order. Numbers are read as 64-bit integers and floats.`

// parseAs reads b in format into a value.
func parseAs(format string, b []byte) (*datax.Value, error) {
	var v *datax.Value
	var err error
	switch format {
	case "json":
		v, err = datax.ParseJSON(b)
	case "yaml":
		v, err = datax.ParseYAML(b)
	case "xml":
		v, err = datax.ParseXML(b)
	default:
		v, err = datax.ParseTOML(b)
	}
	if err != nil {
		return nil, dataError(err, format)
	}
	return v, nil
}

func readValue(cmd *cobra.Command, format, file string) (*datax.Value, error) {
	b, err := readDataBytes(cmd, []string{file})
	if err != nil {
		return nil, err
	}
	return parseAs(format, b)
}

// --- show ---

type dataShowOut struct {
	Format     string         `json:"format"`
	Bytes      int            `json:"bytes"`
	Top        string         `json:"top"`
	Depth      int            `json:"depth"`
	Length     int            `json:"length"`
	Keys       []string       `json:"keys,omitempty"`
	ValueCount int            `json:"value_count"`
	KindCounts map[string]int `json:"kind_counts"`
}

// kindOrder is the order text output lists the kinds in.
var kindOrder = []string{"object", "array", "string", "number", "bool", "null"}

func (d dataShowOut) Text() string {
	var b strings.Builder
	b.WriteString("top     " + d.Top + "\n")
	b.WriteString("depth   " + strconv.Itoa(d.Depth) + "\n")
	b.WriteString("length  " + strconv.Itoa(d.Length) + "\n")
	b.WriteString("values  " + strconv.Itoa(d.ValueCount) + " (")
	var parts []string
	for _, k := range kindOrder {
		if n := d.KindCounts[k]; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+k)
		}
	}
	b.WriteString(strings.Join(parts, ", ") + ")\n")
	b.WriteString("bytes   " + strconv.Itoa(d.Bytes) + "\n")
	if len(d.Keys) > 0 {
		b.WriteString("keys    " + out.SafeText(strings.Join(d.Keys, ", ")) + "\n")
	}
	return b.String()
}

func dataJSONShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show the shape of JSON: what the top value is, how deep it nests, how
many keys or items the top holds, the keys of a top object, and how many
values of each kind there are.

` + dataInputHelp + ` Input that is not valid JSON is
JSON_INVALID (exit 2), with the line and column.`,
		Example: `  toolips data json show a.json
  curl -s https://example.com/api | toolips data json show -o json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := readDataBytes(cmd, args)
			if err != nil {
				return err
			}
			v, err := parseAs("json", b)
			if err != nil {
				return err
			}
			s := datax.ShapeOf(v)
			d := dataShowOut{
				Format: "json", Bytes: len(b), Top: s.Top, Depth: s.Depth, Length: s.Length, Keys: s.Keys,
				ValueCount: s.Objects + s.Arrays + s.Strings + s.Numbers + s.Bools + s.Nulls,
				KindCounts: map[string]int{"object": s.Objects, "array": s.Arrays, "string": s.Strings, "number": s.Numbers, "bool": s.Bools, "null": s.Nulls},
			}
			return done(cmd, d)
		},
	}
}

// --- query ---

type queryMatch struct {
	Path  string          `json:"path,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	Text  *string         `json:"text,omitempty"`
}

type dataQueryOut struct {
	Format     string       `json:"format"`
	Query      string       `json:"query"`
	MatchCount int          `json:"match_count"`
	Matches    []queryMatch `json:"matches"`
}

func (d dataQueryOut) Text() string {
	if d.MatchCount == 0 {
		return "no match for " + out.SafeText(d.Query) + "\n"
	}
	var b strings.Builder
	for _, m := range d.Matches {
		if m.Text != nil {
			b.WriteString(out.SafeText(*m.Text) + "\n")
		} else {
			b.WriteString(out.SafeText(string(m.Value)) + "\n")
		}
	}
	return b.String()
}

func queryError(err error, format string) error {
	if errors.Is(err, datax.ErrQuery) {
		return out.Usage("%v", err).WithHint("check the expression; for example `toolips data " + format + " query " + map[string]string{"json": "'$.items[*].name'", "xml": "'//item/@name'"}[format] + " FILE`")
	}
	return dataError(err, format)
}

func dataJSONQuery() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `Select values from JSON with a JSONPath query (RFC 9535), such as
$.items[*].name or $..price or $.items[?@.price < 10].

Each match is printed as JSON on its own line; -o json gives data.matches,
each with its normalized path ($['items'][0]['name']) and value. Keys keep
their order and numbers keep their digits. No match is not an error:
match_count is 0. A query that cannot be read is USAGE (exit 2).

` + queryTimeoutHelp + `

` + dataInputHelp,
		Example: `  toolips data json query '$.items[*].name' a.json
  curl -s https://example.com/api | toolips data json query '$..id'`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			v, err := readValue(cmd, "json", fileArg(args[1:]))
			if err != nil {
				return err
			}
			var found []datax.Match
			if terr := runWithTimeout(timeout, func() { found, err = datax.QueryJSON(v, args[0]) }); terr != nil {
				return terr
			}
			if err != nil {
				return queryError(err, "json")
			}
			d := dataQueryOut{Format: "json", Query: args[0], MatchCount: len(found), Matches: []queryMatch{}}
			for _, m := range found {
				d.Matches = append(d.Matches, queryMatch{Path: m.Path, Value: compact(m.Value)})
			}
			return done(cmd, d)
		},
	}
	addQueryTimeout(cmd, &timeout)
	return cmd
}

func dataXMLQuery() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `Select from XML with an XPath 1.0 expression, such as //item/@name or
/feed/entry[1]/title or count(//item).

An element matches as its XML, an attribute or text node as its text; an
expression that gives a number, a text or true/false is one match. Each
match is printed on its own line; -o json gives data.matches. No match is
not an error: match_count is 0. An expression that cannot be read is USAGE
(exit 2).

` + queryTimeoutHelp + `

` + dataInputHelp + `

` + xmlSafetyHelp,
		Example: `  toolips data xml query '//item/@name' feed.xml
  toolips data xml query 'count(//entry)' feed.xml -o json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := readDataBytes(cmd, args[1:])
			if err != nil {
				return err
			}
			var found []string
			if terr := runWithTimeout(timeout, func() { found, err = datax.QueryXML(b, args[0]) }); terr != nil {
				return terr
			}
			if err != nil {
				return queryError(err, "xml")
			}
			d := dataQueryOut{Format: "xml", Query: args[0], MatchCount: len(found), Matches: []queryMatch{}}
			for i := range found {
				d.Matches = append(d.Matches, queryMatch{Text: &found[i]})
			}
			return done(cmd, d)
		},
	}
	addQueryTimeout(cmd, &timeout)
	return cmd
}

const queryTimeoutHelp = `--timeout stops a query that runs longer, such as a filter over a large
file, with QUERY_TIMEOUT (exit 7); without it a query has no time limit.`

func addQueryTimeout(cmd *cobra.Command, p *time.Duration) {
	cmd.Flags().DurationVar(p, "timeout", 0, flagDict["timeout"].usage+"; 0 (the default) is no limit")
}

// runWithTimeout runs f, and stops waiting for it after d (0 is no limit)
// with QUERY_TIMEOUT. The query packages take no context, so f goes on
// until the command exits, which it does at once with the error.
func runWithTimeout(d time.Duration, f func()) error {
	if d <= 0 {
		f()
		return nil
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		f()
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-finished:
		return nil
	case <-timer.C:
		return out.E(out.CodeQueryTimeout, "make the query simpler, or raise --timeout", "the query ran longer than %s", d)
	}
}

func fileArg(args []string) string {
	if len(args) == 0 {
		return "-"
	}
	return args[0]
}

func compact(v *datax.Value) json.RawMessage {
	return json.RawMessage(strings.TrimSuffix(string(datax.FormatJSON(v, datax.Style{Minify: true})), "\n"))
}

// --- compare ---

type dataChange struct {
	Path   string          `json:"path"`
	Change string          `json:"change"`
	Old    json.RawMessage `json:"old,omitempty"`
	New    json.RawMessage `json:"new,omitempty"`
}

type dataCompareOut struct {
	Format      string       `json:"format"`
	Same        bool         `json:"same"`
	ChangeCount int          `json:"change_count"`
	Changes     []dataChange `json:"changes"`
}

func (d dataCompareOut) Text() string {
	if d.Same {
		return "same\n"
	}
	var b strings.Builder
	for _, c := range d.Changes {
		line := c.Change + " " + c.Path + ": "
		switch c.Change {
		case "added":
			line += string(c.New)
		case "removed":
			line += string(c.Old)
		default:
			line += string(c.Old) + " -> " + string(c.New)
		}
		b.WriteString(out.SafeText(line) + "\n")
	}
	return b.String()
}

func dataCompare(format string) *cobra.Command {
	up := strings.ToUpper(format)
	return &cobra.Command{
		Long: `List the differences between two ` + up + ` files: each value added, removed or
changed, with its path ($['a'][0], a normalized JSONPath). The order of keys
does not count; the order of items in a list does. Numbers are equal when
their values are: 1.0 and 1 are the same.

Equal files answer same: true. Files that differ are not an error either:
the exit code is 0, and same is false with the changes listed. Either FILE
may be "-" for stdin, but not both. Each file may be at most 16 MiB and
must be UTF-8; lists and objects may nest 512 levels deep. A file that is
not valid ` + up + ` is ` + up + `_INVALID (exit 2).`,
		Example: `  toolips data ` + format + ` compare old.` + format + ` new.` + format + `
  toolips data ` + format + ` compare a.` + format + ` b.` + format + ` -o json`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] == "-" && args[1] == "-" {
				return out.Usage("only one FILE may be - (stdin)")
			}
			a, err := readValue(cmd, format, args[0])
			if err != nil {
				return err
			}
			b, err := readValue(cmd, format, args[1])
			if err != nil {
				return err
			}
			changes := datax.Compare(a, b)
			d := dataCompareOut{Format: format, Same: len(changes) == 0, ChangeCount: len(changes), Changes: []dataChange{}}
			for _, c := range changes {
				dc := dataChange{Path: c.Path, Change: c.Kind}
				if c.Old != nil {
					dc.Old = compact(c.Old)
				}
				if c.New != nil {
					dc.New = compact(c.New)
				}
				d.Changes = append(d.Changes, dc)
			}
			return done(cmd, d)
		},
	}
}

func dataJSONCompare() *cobra.Command { return dataCompare("json") }
func dataYAMLCompare() *cobra.Command { return dataCompare("yaml") }

// --- create ---

func dataJSONCreate() *cobra.Command {
	var count int
	var seed string
	cmd := &cobra.Command{
		Long: `Make sample JSON that fits a JSON Schema: test data, examples, mock API
answers. The input is the schema.

It reads type (one name, or a list: the first that is not null is made),
properties (every one is made), items, enum, const, minimum, maximum,
minLength, maxLength, minItems, maxItems, the first schema of anyOf and
oneOf, and format: email, uri, hostname, ipv4, ipv6, uuid, date-time, date
and time. Addresses and hosts use example.com and the documentation ranges.
Other keywords are not read. $ref and allOf are DATA_UNSUPPORTED (exit 2):
write the schema out in full. A list is at most 1000 items, a text at most
10000 characters, and the result at most about a million values; a schema
that asks for more is DATA_TOO_COMPLEX (exit 2).

--count N (1 to 1000) makes a list of N values; without it the result is
one value. The values are random but not secret: do not use them as
passwords or keys (use ` + "`toolips security secret create`" + `). --seed makes the
same data again; data.seed says the seed of each run.

` + dataInputHelp,
		Example: `  toolips data json create user.schema.json
  toolips data json create user.schema.json --count 20 --to users.json
  toolips data json create user.schema.json --seed 42`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if count < 0 || count > 1000 {
				return out.Usage("--count must be 1 to 1000 (got %d)", count)
			}
			s, err := parseSeed(seed)
			if err != nil {
				return err
			}
			schema, err := readValue(cmd, "json", fileArg(args))
			if err != nil {
				return err
			}
			m := datax.NewMocker(s)
			var v *datax.Value
			if count == 0 {
				v, err = m.Make(schema)
			} else {
				v = &datax.Value{Kind: datax.Array}
				for range count {
					var item *datax.Value
					if item, err = m.Make(schema); err != nil {
						break
					}
					v.Items = append(v.Items, item)
				}
			}
			if err != nil {
				return dataError(err, "json")
			}
			res := datax.FormatJSON(v, datax.Style{Indent: 2})
			seedText := strconv.FormatUint(s, 10)
			return writeOrPrint(cmd, res, func(files []string, note string) any {
				d := dataCreateOut{dataOut: dataOut{Format: "json", Bytes: len(res), Files: files, Note: note}, Seed: seedText}
				if files == nil && note == "" {
					d.Result = string(res)
				}
				return d
			})
		},
	}
	cmd.Flags().IntVar(&count, "count", 0, flagDict["count"].usage+"; without it, one value")
	cmd.Flags().StringVar(&seed, "seed", "", flagDict["seed"].usage)
	addWriteFlags(cmd)
	return cmd
}

// parseSeed reads --seed, or makes a random seed when it is empty.
func parseSeed(seed string) (uint64, error) {
	if seed == "" {
		var b [8]byte
		_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
		return binary.LittleEndian.Uint64(b[:]), nil
	}
	n, err := strconv.ParseUint(seed, 10, 64)
	if err != nil {
		return 0, out.Usage("--seed must be a whole number from 0 to %d (got %q)", uint64(1<<64-1), seed)
	}
	return n, nil
}

type dataCreateOut struct {
	dataOut
	Seed string `json:"seed"`
}

// --- format and check ---

func dataYAMLFormat() *cobra.Command {
	var indent int
	cmd := &cobra.Command{
		Long: `Write YAML again with 2 spaces per level (--indent sets 2 to 8). Comments,
anchors, aliases, tags and the order of keys are kept.

` + dataInputHelp + ` The input must be one YAML document. It is checked as
` + "`data yaml check`" + ` does first: a mistake is YAML_INVALID (exit 2), with the
line; aliases that expand past about a million values are DATA_TOO_COMPLEX.

The result is printed, or written to --to.`,
		Example: `  toolips data yaml format compose.yaml
  toolips data yaml format a.yaml --indent 4 --to b.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if indent < 2 || indent > 8 {
				return out.Usage("--indent must be 2 to 8 for YAML (got %d)", indent)
			}
			b, err := readDataBytes(cmd, args)
			if err != nil {
				return err
			}
			res, err := datax.FormatYAMLText(b, indent)
			if err != nil {
				return dataError(err, "yaml")
			}
			return dataResult(cmd, "", "yaml", res)
		},
	}
	cmd.Flags().IntVar(&indent, "indent", 2, flagDict["indent"].usage+", 2 to 8")
	addWriteFlags(cmd)
	return cmd
}

func dataXMLFormat() *cobra.Command {
	var style datax.XMLStyle
	cmd := &cobra.Command{
		Long: `Indent XML with 2 spaces per level (--indent sets 1 to 8), or write it on
one line with --minify. White space between elements is dropped; an
element that holds text keeps its content as written. Attributes keep
their order; comments and processing instructions stay.

` + dataInputHelp + ` A mistake is XML_INVALID (exit 2), with the line.

` + xmlSafetyHelp + `

The result is printed, or written to --to.`,
		Example: `  toolips data xml format feed.xml
  toolips data xml format a.xml --minify --to a.min.xml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if style.Indent < 1 || style.Indent > 8 {
				return out.Usage("--indent must be 1 to 8 (got %d)", style.Indent)
			}
			b, err := readDataBytes(cmd, args)
			if err != nil {
				return err
			}
			res, err := datax.FormatXML(b, style)
			if err != nil {
				return dataError(err, "xml")
			}
			return dataResult(cmd, "", "xml", res)
		},
	}
	cmd.Flags().IntVar(&style.Indent, "indent", 2, flagDict["indent"].usage+", 1 to 8")
	cmd.Flags().BoolVar(&style.Minify, "minify", false, flagDict["minify"].usage)
	addWriteFlags(cmd)
	return cmd
}

func dataTOMLFormat() *cobra.Command {
	var indent int
	cmd := &cobra.Command{
		Long: `Write TOML again in one layout: tables in order, and the keys of a
sub-table indented by 2 spaces (--indent sets 0 to 8; 0 indents nothing).

` + tomlOrderHelp + `

` + dataInputHelp + ` A mistake is TOML_INVALID (exit 2), with the line
and column.

The result is printed, or written to --to.`,
		Example: `  toolips data toml format pyproject.toml
  toolips data toml format config.toml --indent 0 --to config.new.toml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if indent < 0 || indent > 8 {
				return out.Usage("--indent must be 0 to 8 for TOML (got %d)", indent)
			}
			b, err := readDataBytes(cmd, args)
			if err != nil {
				return err
			}
			res, err := datax.FormatTOML(b, indent)
			if err != nil {
				return dataError(err, "toml")
			}
			return dataResult(cmd, "", "toml", res)
		},
	}
	cmd.Flags().IntVar(&indent, "indent", 2, flagDict["indent"].usage+" of a sub-table, 0 to 8")
	addWriteFlags(cmd)
	return cmd
}

// emptyCode is the error code of an empty input in data yaml and toml
// check; data xml check refuses an empty input before this.
var emptyCode = map[string]out.Code{"yaml": out.CodeYAMLInvalid, "toml": out.CodeTOMLInvalid}

func dataCheck(format string, check func([]byte) error, extra string) *cobra.Command {
	up := strings.ToUpper(format)
	return &cobra.Command{
		Long: `Check that the input is one valid ` + up + ` document, and change nothing.

` + dataInputHelp + ` Valid input answers valid: true. Input that is not
valid ` + up + ` is ` + up + `_INVALID (exit 2), and the message names the line of the
first mistake. Empty input (0 bytes) is ` + up + `_INVALID too. Deeper nesting is
DATA_TOO_COMPLEX (exit 2).` + extra,
		Example: `  toolips data ` + format + ` check a.` + format + `
  cat a.` + format + ` | toolips data ` + format + ` check`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := readDataBytes(cmd, args)
			if err != nil {
				return err
			}
			if err := check(b); err != nil {
				return dataError(err, format)
			}
			if len(b) == 0 {
				// Valid by the spec, but 0 bytes is how a failed download or
				// export looks; data csv, json and xml check refuse it too.
				return softFail(cmd, dataCheckOut{Format: format, Valid: false}, out.E(emptyCode[format],
					"check that the file was written in full: a failed download or export leaves it empty", "the input is empty: 0 bytes"))
			}
			return done(cmd, dataCheckOut{Format: format, Valid: true, Bytes: len(b)})
		},
	}
}

func dataYAMLCheck() *cobra.Command {
	return dataCheck("yaml", datax.CheckYAML, `
A key written twice in one mapping is YAML_INVALID; aliases that expand
past about a million values are DATA_TOO_COMPLEX.`)
}

func dataXMLCheck() *cobra.Command {
	return dataCheck("xml", datax.CheckXML, "\n\n"+xmlSafetyHelp)
}

func dataTOMLCheck() *cobra.Command { return dataCheck("toml", datax.CheckTOML, "") }

// --- convert ---

func dataXMLConvert() *cobra.Command {
	var f convertFlags
	cmd := &cobra.Command{
		Long: `Convert XML to JSON or YAML. The root element becomes an object with one
key, its name. An element with attributes or child elements is an object:
each attribute as "@name", each child by its name (a name used more than
once becomes a list, in order) and its text as "#text". An element with
only text is that text, and an empty one is "". Every value is text: no
type is guessed. Comments, processing instructions and the DOCTYPE are
left out. Names keep their prefix as written (atom:link).

` + dataInputHelp + `

` + xmlSafetyHelp + `

` + treeTargetHelp + ` JSON is written with 2 spaces per
level, or on one line with --minify.`,
		Example: `  toolips data xml convert feed.xml --format json
  toolips data xml convert pom.xml --to pom.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConvert(cmd, args, "xml", []string{"json", "yaml"}, f)
		},
	}
	addTreeConvertFlags(cmd, &f)
	return cmd
}

func dataTOMLConvert() *cobra.Command {
	var f convertFlags
	cmd := &cobra.Command{
		Long: `Convert TOML to JSON or YAML. Dates and times become their text
(1979-05-27T07:32:00Z); inf and nan have no JSON form and are
DATA_UNSUPPORTED (exit 2).

` + tomlOrderHelp + `
A float is written with the fewest digits that read back as the same
float: 1.10 becomes 1.1.

` + dataInputHelp + `

` + treeTargetHelp + ` JSON is written with 2 spaces per
level, or on one line with --minify.`,
		Example: `  toolips data toml convert pyproject.toml --format json
  toolips data toml convert config.toml --to config.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConvert(cmd, args, "toml", []string{"json", "yaml"}, f)
		},
	}
	addTreeConvertFlags(cmd, &f)
	return cmd
}

// addTreeConvertFlags gives the XML and TOML convert commands --format,
// --minify, --to and --overwrite: they write no CSV.
func addTreeConvertFlags(cmd *cobra.Command, f *convertFlags) {
	cmd.Flags().StringVar(&f.format, "format", "", flagDict["format"].usage+": json or yaml")
	cmd.Flags().BoolVar(&f.minify, "minify", false, flagDict["minify"].usage)
	f.delimiter = ","
	addWriteFlags(cmd)
}
