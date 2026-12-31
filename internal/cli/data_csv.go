package cli

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/datax"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

// The batch 2 CSV commands: format, check, edit, split, compare and create.
// All but compare and create read one row at a time, so a file larger than
// memory can be checked, or formatted, edited and split into files.

const csvStreamHelp = `The input is FILE, or stdin when FILE is left out or is "-". It is read
one row at a time: a printed result needs an input of at most 16 MiB, a
result written to --to has no size limit. One row may be at most 1 MiB
(INPUT_TOO_LARGE, exit 2). A leading byte order mark is dropped. Every row
must have as many fields as the first, and the input must be UTF-8; a row
that is not valid is CSV_INVALID (exit 2), with its row, line and column.`

const csvColumnsHelp = `Columns are named by the header row, or by number from 1 with --no-header.`

// errInputLarge is the size limit of a printed result.
var errInputLarge = errors.New("input over the limit")

// limitReader fails with errInputLarge past n bytes.
type limitReader struct {
	r io.Reader
	n int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n < 0 {
		return 0, errInputLarge
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	if l.n < 0 {
		return n, errInputLarge
	}
	return n, err
}

// openCSV opens FILE or stdin. capped holds it to maxTextInput bytes.
func openCSV(cmd *cobra.Command, file string, capped bool) (io.Reader, func(), error) {
	var r io.Reader = cmd.InOrStdin()
	closer := func() {}
	if file != "" && file != "-" {
		f, err := os.Open(file)
		if err != nil {
			if e, ok := classify(err, file); ok {
				return nil, nil, e
			}
			return nil, nil, out.E(out.CodeReadFailed, "check that the file can be read", "cannot read %s", file)
		}
		r, closer = f, func() { _ = f.Close() }
	}
	if capped {
		r = &limitReader{r: r, n: maxTextInput}
	}
	return r, closer, nil
}

// csvError is the answer for an error while reading or writing CSV.
func csvError(err error) error {
	var re *datax.RowError
	var oe *out.Error
	switch {
	case errors.As(err, &oe):
		return oe
	case errors.As(err, &re):
		return out.E(out.CodeCSVInvalid, "fix the row the message names, or run `toolips data csv check` to list every bad row", "the input is not valid CSV: %s", re.Error())
	case errors.Is(err, datax.ErrRecordTooLarge):
		return out.E(out.CodeInputTooLarge, "check for a quote that is never closed", "%v", err)
	case errors.Is(err, errInputLarge):
		return out.E(out.CodeInputTooLarge, "write the result to a file with --to, which has no size limit", "the input is over %d bytes", maxTextInput)
	case errors.Is(err, datax.ErrUnsupported):
		return out.E(out.CodeDataUnsupp, "change the data to a shape CSV takes", "%v", err)
	}
	if e, ok := classify(err); ok {
		return e
	}
	return out.E(out.CodeReadFailed, "check that the input can be read", "cannot read the input: %v", err)
}

// csvStream runs copy from the input to the result: printed (the input
// capped), or written to --to as it is read.
func csvStream(cmd *cobra.Command, args []string, copy func(r io.Reader, w io.Writer) error) error {
	to, _ := outTarget(cmd)
	in, closeIn, err := openCSV(cmd, fileArg(args), to == "")
	if err != nil {
		return err
	}
	defer closeIn()
	if to == "" {
		var buf bytes.Buffer
		if err := copy(in, &buf); err != nil {
			return csvError(err)
		}
		return dataResult(cmd, "", "csv", buf.Bytes())
	}
	if err := refuseOverwrite(cmd, to); err != nil {
		return err
	}
	cw := &countWriter{}
	if g.dryRun {
		cw.w = io.Discard
		if err := copy(in, cw); err != nil {
			return csvError(err)
		}
		return done(cmd, dataOut{Format: "csv", Bytes: int(cw.n), Note: "would write " + to})
	}
	var copyErr error
	if err := filex.Write(to, filex.Mode, func(w io.Writer) error {
		cw.w = w
		copyErr = copy(in, cw)
		return copyErr
	}); err != nil {
		if copyErr != nil {
			return csvError(copyErr)
		}
		if e, ok := classify(err); ok {
			return e
		}
		return writeFailed(to, err)
	}
	return done(cmd, dataOut{Format: "csv", Bytes: int(cw.n), Files: []string{to}})
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// csvFlags are the flags the CSV commands share.
type csvFlags struct {
	delimiter, toDelimiter string
	noHeader, crlf         bool
}

func (f *csvFlags) commas() (rune, rune, error) {
	in, err := parseDelimiter(f.delimiter)
	if err != nil {
		return 0, 0, err
	}
	if f.toDelimiter == "" {
		return in, in, nil
	}
	o, err := parseDelimiterFlag("to-delimiter", f.toDelimiter)
	if err != nil {
		return 0, 0, err
	}
	return in, o, nil
}

func addCSVRead(cmd *cobra.Command, f *csvFlags, header bool) {
	cmd.Flags().StringVar(&f.delimiter, "delimiter", ",", flagDict["delimiter"].usage)
	if header {
		cmd.Flags().BoolVar(&f.noHeader, "no-header", false, flagDict["no-header"].usage)
	}
}

func addCSVWrite(cmd *cobra.Command, f *csvFlags) {
	cmd.Flags().StringVar(&f.toDelimiter, "to-delimiter", "", flagDict["to-delimiter"].usage+"; the input's unless given")
	cmd.Flags().BoolVar(&f.crlf, "crlf", false, flagDict["crlf"].usage)
}

// --- format ---

func dataCSVFormat() *cobra.Command {
	var f csvFlags
	cmd := &cobra.Command{
		Long: `Write CSV again in one layout: a field is quoted only where it must be
(it holds the separator, a quote or a line break), a quote inside one is
doubled, and lines end in \n (--crlf writes \r\n, also inside a quoted
field). --to-delimiter writes another separator, such as a semicolon file
to commas. Cells are kept as they are, spaces included.

` + csvStreamHelp + `

The result is printed, or written to --to.`,
		Example: `  toolips data csv format export.csv
  toolips data csv format excel.csv --delimiter ";" --to-delimiter "," --to clean.csv
  toolips data csv format big.tsv --delimiter tab --to-delimiter "," --crlf --to big.csv`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in, o, err := f.commas()
			if err != nil {
				return err
			}
			return csvStream(cmd, args, func(r io.Reader, w io.Writer) error {
				return datax.CopyCSV(datax.NewCSVReader(r, in), datax.CSVWriter(w, o, f.crlf), nil)
			})
		},
	}
	addCSVRead(cmd, &f, false)
	addCSVWrite(cmd, &f)
	addWriteFlags(cmd)
	return cmd
}

// --- check ---

type csvBadRow struct {
	Row     int    `json:"row"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

type csvCheckOut struct {
	Format      string      `json:"format"`
	Valid       bool        `json:"valid"`
	Bytes       int64       `json:"bytes"`
	Rows        int         `json:"rows"`
	Columns     int         `json:"columns"`
	BadRowCount int         `json:"bad_row_count"`
	BadRows     []csvBadRow `json:"bad_rows"`
	Truncated   bool        `json:"truncated,omitempty"`
}

func (d csvCheckOut) Text() string {
	if d.Valid {
		return fmt.Sprintf("valid CSV: %d rows, %d columns\n", d.Rows, d.Columns)
	}
	var b strings.Builder
	for _, r := range d.BadRows {
		fmt.Fprintf(&b, "row %d (line %d), column %d: %s\n", r.Row, r.Line, r.Column, out.SafeText(r.Message))
	}
	if d.Truncated {
		fmt.Fprintf(&b, "... %d more bad rows not shown (--limit)\n", d.BadRowCount-len(d.BadRows))
	}
	return b.String()
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func dataCSVCheck() *cobra.Command {
	var f csvFlags
	var limit int
	cmd := &cobra.Command{
		Long: `Check that the input is valid CSV, and change nothing. Unlike the other
checks it does not stop at the first mistake: it lists every bad row with
its row (counted from 1, the header too), its first line in the input and
its column (the field, or for a quote the character), up to --limit (100
unless given; 0 lists all). A bad row is an open or stray quote, a row with
more or fewer fields than the first, or a field that is not UTF-8. With a
header row (unless --no-header), a column name used twice is a bad row 1.

The input is FILE, or stdin when FILE is left out or is "-". It is read one
row at a time, so a file of any size is checked in little memory. One row
may be at most 1 MiB (INPUT_TOO_LARGE, exit 2). A leading byte order mark
is dropped.

Valid input answers valid: true with the number of rows (the header not
counted) and columns. Input with bad rows, and empty input (0 bytes), is
CSV_INVALID (exit 2); -o json still gives data.bad_rows.`,
		Example: `  toolips data csv check export.csv
  toolips data csv check data.tsv --delimiter tab --limit 0 -o json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 0 {
				return out.Usage("--limit must be 0 or more (got %d)", limit)
			}
			in, _, err := f.commas()
			if err != nil {
				return err
			}
			src, closeIn, err := openCSV(cmd, fileArg(args), false)
			if err != nil {
				return err
			}
			defer closeIn()
			cr := &countReader{r: src}
			r := datax.NewCSVReader(cr, in)
			d := csvCheckOut{Format: "csv", BadRows: []csvBadRow{}}
			bad := func(re *datax.RowError) {
				d.BadRowCount++
				if limit == 0 || len(d.BadRows) < limit {
					d.BadRows = append(d.BadRows, csvBadRow{Row: re.Row, Line: re.Line, Column: re.Column, Message: re.Msg})
				} else {
					d.Truncated = true
				}
			}
			for {
				rec, err := r.Read()
				if errors.Is(err, io.EOF) {
					break
				}
				var re *datax.RowError
				if errors.As(err, &re) {
					bad(re)
					continue
				}
				if err != nil {
					return csvError(err)
				}
				if r.Rows() == 1 && !f.noHeader {
					if err := datax.CheckHeader(rec); errors.As(err, &re) {
						bad(re)
					}
					continue
				}
				d.Rows++
			}
			d.Bytes, d.Columns = cr.n, r.Width()
			if d.Bytes == 0 {
				// 0 bytes is how a failed download or export looks; data
				// json check and xml check refuse it too.
				return softFail(cmd, d, out.E(out.CodeCSVInvalid, "check that the file was written in full: a failed download or export leaves it empty",
					"the input is empty: 0 bytes, no rows"))
			}
			if d.BadRowCount > 0 {
				first := d.BadRows[0]
				e := out.E(out.CodeCSVInvalid, "fix the rows listed, then check again",
					"%d rows are not valid CSV; the first is row %d (line %d), column %d: %s", d.BadRowCount, first.Row, first.Line, first.Column, first.Message)
				return softFail(cmd, d, e)
			}
			d.Valid = true
			return done(cmd, d)
		},
	}
	addCSVRead(cmd, &f, true)
	cmd.Flags().IntVar(&limit, "limit", 100, flagDict["limit"].usage+"; 100 unless given")
	return cmd
}

// --- edit ---

func dataCSVEdit() *cobra.Command {
	var f csvFlags
	var columns, drop string
	var renames []string
	cmd := &cobra.Command{
		Long: `Change the columns of CSV:

  --columns a,c,b    keep these columns, in this order
  --drop b,d         leave these columns out
  --rename old=new   rename a column of the header (more than once)

They apply in that order: --columns, then --drop, then --rename. A column
that is not there is USAGE (exit 2).
` + csvColumnsHelp + `
--to-delimiter and --crlf change the separator and line ends as
` + "`data csv format`" + ` does.

` + csvStreamHelp + `

The result is printed, or written to --to.`,
		Example: `  toolips data csv edit users.csv --columns email,name
  toolips data csv edit users.csv --drop password_hash --to users-public.csv
  toolips data csv edit export.csv --rename "E-mail=email" --to-delimiter ";"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if columns == "" && drop == "" && len(renames) == 0 && f.toDelimiter == "" && !f.crlf {
				return out.Usage("say what to change: --columns, --drop, --rename, --to-delimiter or --crlf")
			}
			rn := map[string]string{}
			for _, s := range renames {
				old, nw, ok := strings.Cut(s, "=")
				if !ok || old == "" || nw == "" {
					return out.Usage("--rename takes OLD=NEW (got %q)", s)
				}
				if f.noHeader {
					return out.Usage("--rename needs a header row; leave out --no-header")
				}
				rn[old] = nw
			}
			in, o, err := f.commas()
			if err != nil {
				return err
			}
			return csvStream(cmd, args, func(r io.Reader, w io.Writer) error {
				var pick []int
				edit := func(row int, rec []string) ([]string, error) {
					if row == 1 {
						if !f.noHeader {
							if err := datax.CheckHeader(rec); err != nil {
								return nil, err
							}
						}
						var err error
						if pick, err = csvPick(rec, f.noHeader, columns, drop); err != nil {
							return nil, err
						}
					}
					res := make([]string, len(pick))
					for i, p := range pick {
						res[i] = rec[p]
					}
					if row == 1 && !f.noHeader {
						for old := range rn {
							if !slices.Contains(res, old) {
								return nil, out.Usage("--rename: there is no column %q", old)
							}
						}
						for i, h := range res {
							if nw, ok := rn[h]; ok {
								res[i] = nw
							}
						}
						if err := datax.CheckHeader(res); err != nil {
							return nil, out.Usage("--rename would name a column twice: %s", strings.TrimPrefix(err.Error(), "row 1 (line 1), "))
						}
					}
					return res, nil
				}
				return datax.CopyCSV(datax.NewCSVReader(r, in), datax.CSVWriter(w, o, f.crlf), edit)
			})
		},
	}
	addCSVRead(cmd, &f, true)
	cmd.Flags().StringVar(&columns, "columns", "", flagDict["columns"].usage)
	cmd.Flags().StringVar(&drop, "drop", "", flagDict["drop"].usage)
	cmd.Flags().StringArrayVar(&renames, "rename", nil, flagDict["rename"].usage)
	addCSVWrite(cmd, &f)
	addWriteFlags(cmd)
	return cmd
}

// csvPick is the indexes of the columns to write, from the first row.
func csvPick(first []string, noHeader bool, columns, drop string) ([]int, error) {
	find := func(name string) (int, error) {
		if noHeader {
			n, err := strconv.Atoi(name)
			if err != nil || n < 1 || n > len(first) {
				return 0, out.Usage("there is no column %s: with --no-header name columns by number, 1 to %d", strconv.Quote(name), len(first))
			}
			return n - 1, nil
		}
		i := slices.Index(first, name)
		if i < 0 {
			return 0, out.Usage("there is no column %q; the columns are %s", name, strings.Join(first, ", "))
		}
		return i, nil
	}
	var pick []int
	if columns == "" {
		for i := range first {
			pick = append(pick, i)
		}
	} else {
		for _, c := range strings.Split(columns, ",") {
			i, err := find(c)
			if err != nil {
				return nil, err
			}
			pick = append(pick, i)
		}
	}
	if drop != "" {
		for _, c := range strings.Split(drop, ",") {
			i, err := find(c)
			if err != nil {
				return nil, err
			}
			pick = slices.DeleteFunc(pick, func(p int) bool { return p == i })
		}
	}
	if len(pick) == 0 {
		return nil, out.Usage("no column would be left")
	}
	return pick, nil
}

// --- split ---

type csvSplitOut struct {
	Rows      int      `json:"rows"`
	PartCount int      `json:"part_count"`
	Files     []string `json:"files"`
	Note      string   `json:"note,omitempty"`
}

func (d csvSplitOut) Text() string { return newFilesOut(d.Files, d.Note).Text() }

func dataCSVSplit() *cobra.Command {
	var f csvFlags
	var rows int
	cmd := &cobra.Command{
		Long: `Split CSV into files of --rows N data rows each, written to --to-dir. Each
file starts with the header row, unless --no-header. Files are named after
the input with their number (users-001.csv, users-002.csv, ...), or
part-001.csv for stdin. One split makes at most 10000 files.

The input is read twice, one row at a time: once to check it and count
the files, then to write them, so a file of any size is split in little
memory (stdin is held, at most 16 MiB). A bad row is CSV_INVALID (exit 2)
and nothing is written. The files are written to a staging folder first and
moved into --to-dir only when every row was written: an input that changes
between the two passes is READ_FAILED (exit 1), and nothing is written. A
file that exists stops the run with OUTPUT_EXISTS (exit 8) before anything
is written, unless --overwrite; replacing more than three files needs --yes
from an agent.`,
		Example: `  toolips data csv split users.csv --rows 1000 --to-dir parts
  cat big.csv | toolips data csv split --rows 50000 --to-dir chunks`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if rows < 1 {
				return out.Usage("--rows must be 1 or more (got %d)", rows)
			}
			_, dir := outTarget(cmd)
			if dir == "" {
				return out.Usage("name the folder for the files with --to-dir")
			}
			in, _, err := f.commas()
			if err != nil {
				return err
			}
			file := fileArg(args)
			open := func() (io.Reader, func(), error) { return openCSV(cmd, file, false) }
			if file == "-" {
				b, err := readDataBytes(cmd, nil)
				if err != nil {
					return err
				}
				open = func() (io.Reader, func(), error) { return bytes.NewReader(b), func() {}, nil }
			}
			// The first pass checks every row and counts them.
			before := statOf(file)
			src, closeIn, err := open()
			if err != nil {
				return err
			}
			r := datax.NewCSVReader(src, in)
			total := 0
			for {
				rec, err := r.Read()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					closeIn()
					return csvError(err)
				}
				if r.Rows() == 1 && !f.noHeader {
					if err := datax.CheckHeader(rec); err != nil {
						closeIn()
						return csvError(err)
					}
					continue
				}
				total++
			}
			closeIn()
			csvSplitBetween()
			parts := (total + rows - 1) / rows
			if parts > maxSplitParts {
				return out.Usage("the split would make more than %d files: choose a larger --rows", maxSplitParts)
			}
			names, note, err := csvPartNames(cmd, dir, file, parts)
			if err != nil || note != "" {
				if err != nil {
					return err
				}
				return done(cmd, csvSplitOut{Rows: total, PartCount: parts, Files: []string{}, Note: note})
			}
			// The second pass writes them into a staging folder; they reach
			// --to-dir only when every row of the first pass was written
			// again and the input did not change in between.
			src, closeIn, err = open()
			if err != nil {
				return err
			}
			defer closeIn()
			r = datax.NewCSVReader(src, in)
			var header []string
			if !f.noHeader {
				rec, err := r.Read()
				if err != nil && !errors.Is(err, io.EOF) {
					return csvError(err)
				}
				header = append([]string(nil), rec...)
			}
			var copyErr error
			err = filex.StageDir(dir, func(stage string) error {
				written := 0
				for _, name := range names {
					err := filex.Write(filepath.Join(stage, filepath.Base(name)), filex.Mode, func(w io.Writer) error {
						n, err := csvWritePart(r, datax.CSVWriter(w, in, false), header, rows)
						written += n
						copyErr = err
						return err
					})
					if err != nil {
						return err
					}
				}
				if _, err := r.Read(); !errors.Is(err, io.EOF) || written != total || !before.same(file) {
					copyErr = errInputChanged
					return copyErr
				}
				return nil
			})
			switch {
			case errors.Is(copyErr, errInputChanged):
				return out.E(out.CodeReadFailed, "run the split again once nothing writes to the input",
					"%s changed while it was split; nothing was written", file)
			case copyErr != nil:
				return csvError(copyErr)
			case err != nil:
				if e, ok := classify(err); ok {
					return e
				}
				return writeFailed(dir, err)
			}
			return done(cmd, csvSplitOut{Rows: total, PartCount: parts, Files: names})
		},
	}
	addCSVRead(cmd, &f, true)
	cmd.Flags().IntVar(&rows, "rows", 0, flagDict["rows"].usage)
	addDirFlags(cmd)
	return cmd
}

// csvWritePart writes the header and up to rows rows of r, and says how
// many rows it wrote.
func csvWritePart(r *datax.CSVReader, w *csv.Writer, header []string, rows int) (int, error) {
	if header != nil {
		if err := w.Write(header); err != nil {
			return 0, err
		}
	}
	n := 0
	for range rows {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return n, err
		}
		if err := w.Write(rec); err != nil {
			return n, err
		}
		n++
	}
	w.Flush()
	return n, w.Error()
}

// csvSplitBetween runs between the two passes of `data csv split`; a test
// changes the input there.
var csvSplitBetween = func() {}

// errInputChanged is an input of `data csv split` that changed between its
// two passes.
var errInputChanged = errors.New("the input changed between the two passes")

// fileStat is the size and the time of change of an input file; the zero
// value stands for stdin, which is held in memory and cannot change.
type fileStat struct {
	ok   bool
	size int64
	mod  time.Time
}

func statOf(file string) fileStat {
	if file == "" || file == "-" {
		return fileStat{}
	}
	fi, err := os.Stat(file)
	if err != nil {
		return fileStat{}
	}
	return fileStat{ok: true, size: fi.Size(), mod: fi.ModTime()}
}

// same says whether file still has the size and time of change of s.
func (s fileStat) same(file string) bool {
	if !s.ok {
		return true
	}
	now := statOf(file)
	return now.ok && now.size == s.size && now.mod.Equal(s.mod)
}

// csvPartNames names the files of a split and refuses, before any is
// written, a file that exists without --overwrite. With --dry-run it gives
// the note instead. It makes no folder: the split makes --to-dir when it
// moves the files in.
func csvPartNames(cmd *cobra.Command, dir, input string, parts int) ([]string, string, error) {
	base := "part"
	if input != "" && input != "-" {
		base = strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	}
	width := max(3, len(strconv.Itoa(parts)))
	names := make([]string, parts)
	replaced := 0
	for i := range names {
		names[i] = filepath.Join(dir, fmt.Sprintf("%s-%0*d.csv", base, width, i+1))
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
		return nil, fmt.Sprintf("would write %d files in %s", parts, dir), nil
	}
	return names, "", nil
}

// --- compare ---

type csvChangeOut struct {
	Row    string  `json:"row,omitempty"`
	Column string  `json:"column,omitempty"`
	Change string  `json:"change"`
	Old    *string `json:"old,omitempty"`
	New    *string `json:"new,omitempty"`
}

type csvCompareOut struct {
	Format      string         `json:"format"`
	Key         string         `json:"key,omitempty"`
	Same        bool           `json:"same"`
	ChangeCount int            `json:"change_count"`
	Changes     []csvChangeOut `json:"changes"`
}

func (d csvCompareOut) Text() string {
	if d.Same {
		return "same\n"
	}
	var b strings.Builder
	for _, c := range d.Changes {
		var line string
		switch {
		case c.Row == "":
			line = c.Change + " column " + c.Column
		case c.Column == "":
			line = c.Change + " row " + c.Row
		default:
			line = c.Change + " row " + c.Row + ", " + c.Column + ": " + strconv.Quote(*c.Old) + " -> " + strconv.Quote(*c.New)
		}
		b.WriteString(out.SafeText(line) + "\n")
	}
	return b.String()
}

func dataCSVCompare() *cobra.Command {
	var f csvFlags
	var key string
	cmd := &cobra.Command{
		Long: `List the differences between two CSV files: columns added or removed, rows
added or removed, and each cell that changed.

Columns are matched by the header row, so their order does not count; with
--no-header by position (1, 2, 3...). Rows are matched by position (row 1
is the first row after the header), or with --key COLUMN by the value in
that column, so their order does not count. A key that is not in both
files is DATA_UNSUPPORTED (exit 2); a key value used twice in one file is
CSV_INVALID (exit 2).

Equal files answer same: true. Files that differ are not an error either:
the exit code is 0, and same is false with the changes listed. Either FILE
may be "-" for stdin, but not both. Each file may be at most 16 MiB, as it
is held in memory; a file that is not valid CSV is CSV_INVALID (exit 2).`,
		Example: `  toolips data csv compare old.csv new.csv
  toolips data csv compare jan.csv feb.csv --key id -o json`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] == "-" && args[1] == "-" {
				return out.Usage("only one FILE may be - (stdin)")
			}
			if key != "" && f.noHeader {
				return out.Usage("--key names a column of the header; leave out --no-header")
			}
			in, _, err := f.commas()
			if err != nil {
				return err
			}
			var sides [2][][]string
			for i, file := range args {
				src, closeIn, err := openCSV(cmd, file, true)
				if err != nil {
					return err
				}
				rows, err := datax.ReadAllCSV(datax.NewCSVReader(src, in))
				closeIn()
				if err == nil && !f.noHeader && len(rows) > 0 {
					err = datax.CheckHeader(rows[0])
				}
				if errors.Is(err, errInputLarge) {
					return out.E(out.CodeInputTooLarge, "compare smaller files", "%s is over %d bytes", file, maxTextInput)
				}
				if err != nil {
					return csvError(fmt.Errorf("%s: %w", file, err))
				}
				sides[i] = rows
			}
			changes, err := datax.CompareCSV(sides[0], sides[1], !f.noHeader, key)
			if err != nil {
				return csvError(err)
			}
			d := csvCompareOut{Format: "csv", Key: key, Same: len(changes) == 0, ChangeCount: len(changes), Changes: []csvChangeOut{}}
			for _, c := range changes {
				d.Changes = append(d.Changes, csvChangeOut{Row: c.Row, Column: c.Column, Change: c.Kind, Old: c.Old, New: c.New})
			}
			return done(cmd, d)
		},
	}
	addCSVRead(cmd, &f, true)
	cmd.Flags().StringVar(&key, "key", "", flagDict["key"].usage)
	return cmd
}

// --- create ---

func dataCSVCreate() *cobra.Command {
	var f csvFlags
	var count int
	var seed string
	cmd := &cobra.Command{
		Long: `Make sample CSV from a JSON Schema of one row: an object whose properties
are the columns, in the order written. Each value is made as ` + "`data json create`" + `
makes it (type, enum, ranges, formats such as email and uuid); a list or
object in a cell is written as JSON. A schema that does not make an object
is DATA_UNSUPPORTED (exit 2).

--count N rows (1 to 1000, 10 unless given). The values are random but not
secret. --seed makes the same rows again; data.seed says the seed of each
run. --delimiter sets the separator; --no-header leaves out the header row.

` + dataInputHelp + `

The result is printed, or written to --to. Cells are written as they are:
a cell that starts with = may run as a formula when a spreadsheet opens it.`,
		Example: `  toolips data csv create user.schema.json
  toolips data csv create user.schema.json --count 500 --seed 7 --to users.csv`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if count < 1 || count > 1000 {
				return out.Usage("--count must be 1 to 1000 (got %d)", count)
			}
			s, err := parseSeed(seed)
			if err != nil {
				return err
			}
			comma, err := parseDelimiter(f.delimiter)
			if err != nil {
				return err
			}
			schema, err := readValue(cmd, "json", fileArg(args))
			if err != nil {
				return err
			}
			m := datax.NewMocker(s)
			v := &datax.Value{Kind: datax.Array}
			for range count {
				item, err := m.Make(schema)
				if err != nil {
					return dataError(err, "json")
				}
				if item.Kind != datax.Object {
					return out.E(out.CodeDataUnsupp, "give a schema with \"type\": \"object\" and its properties", "the schema makes a %s, not an object: a row needs named columns", kindName(item.Kind))
				}
				v.Items = append(v.Items, item)
			}
			res, err := datax.FormatCSV(v, datax.CSVOptions{Comma: comma, NoHeader: f.noHeader})
			if err != nil {
				return dataError(err, "csv")
			}
			seedText := strconv.FormatUint(s, 10)
			return writeOrPrint(cmd, res, func(files []string, note string) any {
				d := dataCreateOut{dataOut: dataOut{Format: "csv", Bytes: len(res), Files: files, Note: note}, Seed: seedText}
				if files == nil && note == "" {
					d.Result = string(res)
				}
				return d
			})
		},
	}
	cmd.Flags().IntVar(&count, "count", 10, flagDict["count"].usage+"; 10 unless given")
	cmd.Flags().StringVar(&seed, "seed", "", flagDict["seed"].usage)
	addCSVRead(cmd, &f, true)
	addWriteFlags(cmd)
	return cmd
}

func kindName(k datax.Kind) string {
	switch k {
	case datax.Array:
		return "list"
	case datax.String:
		return "text"
	case datax.Number:
		return "number"
	case datax.Bool:
		return "true or false"
	}
	return "null"
}
