package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
)

// The CSV commands of batch 2.

const csvFixture = "id;name;city\n1;ann;\"New\nYork\"\n2;bob;\"Oslo\"\n"

// Golden text output of each command.
func TestCSVText(t *testing.T) {
	semi := writeText(t, "semi.csv", csvFixture)
	a := writeText(t, "a.csv", "id,name,age\n1,ann,30\n2,bob,40\n3,cy,50\n")
	b := writeText(t, "b.csv", "id,name,city\n2,bobby,Oslo\n1,ann,Rome\n4,di,Lima\n")
	schema := writeText(t, "s.json", `{"type":"object","properties":{"id":{"const":7},"tag":{"enum":["x"]}}}`)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"data", "csv", "format", semi, "--delimiter", ";", "--to-delimiter", ","}, "id,name,city\n1,ann,\"New\nYork\"\n2,bob,Oslo\n"},
		{[]string{"data", "csv", "check", semi, "--delimiter", ";"}, "valid CSV: 2 rows, 3 columns\n"},
		{[]string{"data", "csv", "edit", a, "--columns", "name,id", "--rename", "name=who"}, "who,id\nann,1\nbob,2\ncy,3\n"},
		{[]string{"data", "csv", "edit", a, "--drop", "age", "--to-delimiter", "tab"}, "id\tname\n1\tann\n2\tbob\n3\tcy\n"},
		{[]string{"data", "csv", "edit", a, "--no-header", "--columns", "3,1"}, "age,id\n30,1\n40,2\n50,3\n"},
		{[]string{"data", "csv", "compare", a, a}, "same\n"},
		{[]string{"data", "csv", "compare", a, b, "--key", "id"}, "removed column age\nadded column city\nchanged row 2, name: \"bob\" -> \"bobby\"\nremoved row 3\nadded row 4\n"},
		{[]string{"data", "csv", "compare", a, b}, "removed column age\nadded column city\nchanged row 1, id: \"1\" -> \"2\"\nchanged row 1, name: \"ann\" -> \"bobby\"\nchanged row 2, id: \"2\" -> \"1\"\nchanged row 2, name: \"bob\" -> \"ann\"\nchanged row 3, id: \"3\" -> \"4\"\nchanged row 3, name: \"cy\" -> \"di\"\n"},
		{[]string{"data", "csv", "create", schema, "--count", "2", "--seed", "1"}, "id,tag\n7,x\n7,x\n"},
		{[]string{"data", "csv", "create", schema, "--count", "1", "--no-header", "--delimiter", ";"}, "7;x\n"},
	} {
		code, s := runText(t, c.args)
		if code != 0 || s != c.want {
			t.Errorf("%v: exit %d\ngot  %q\nwant %q", c.args, code, s, c.want)
		}
	}
}

// check lists every bad row with its row, line and column, and still gives
// the data with CSV_INVALID.
func TestCSVCheckBadRows(t *testing.T) {
	bad := writeText(t, "bad.csv", "id,id\n1,2\n3,4,5\n6\n\"a\"b,1\n7,8\n")
	code, env := runFailure(t, []string{"data", "csv", "check", bad, "-o", "json"})
	if code != 2 || errOf(env)["code"] != "CSV_INVALID" {
		t.Fatalf("exit %d, %v", code, env)
	}
	d := dataOf(env)
	rows, _ := d["bad_rows"].([]any)
	want := [][3]float64{{1, 1, 2}, {3, 3, 3}, {4, 4, 2}, {5, 5, 3}}
	if d["bad_row_count"] != float64(4) || len(rows) != len(want) || d["rows"] != float64(2) {
		t.Fatalf("data %v", d)
	}
	for i, w := range want {
		r := rows[i].(map[string]any)
		if r["row"] != w[0] || r["line"] != w[1] || r["column"] != w[2] {
			t.Errorf("bad row %d: %v, want row, line, column %v", i, r, w)
		}
	}
	code, env = runFailure(t, []string{"data", "csv", "check", bad, "--limit", "1", "-o", "json"})
	if d := dataOf(env); code != 2 || len(d["bad_rows"].([]any)) != 1 || d["truncated"] != true {
		t.Fatalf("--limit 1: exit %d, %v", code, d)
	}
	if _, s := runText(t, []string{"data", "csv", "check", bad, "--limit", "1"}); !strings.Contains(s, "row 1 (line 1), column 2: the column name \"id\" appears twice") || !strings.Contains(s, "3 more bad rows") {
		t.Errorf("text: %q", s)
	}
}

func TestCSVErrors(t *testing.T) {
	a := writeText(t, "a.csv", "id,name\n1,ann\n")
	dup := writeText(t, "dup.csv", "id,name\n1,ann\n1,bob\n")
	ragged := writeText(t, "r.csv", "id,name\n1\n")
	arr := writeText(t, "arr.json", `{"type":"array"}`)
	for _, c := range []struct {
		args []string
		code string
		msg  string
	}{
		{[]string{"data", "csv", "format", ragged}, "CSV_INVALID", "row 2 (line 2), column 2"},
		{[]string{"data", "csv", "format", a, "--to-delimiter", "ab"}, "USAGE", "--to-delimiter"},
		{[]string{"data", "csv", "check", a, "--limit", "-1"}, "USAGE", "--limit"},
		{[]string{"data", "csv", "edit", a}, "USAGE", "say what to change"},
		{[]string{"data", "csv", "edit", a, "--columns", "nope"}, "USAGE", "no column \"nope\""},
		{[]string{"data", "csv", "edit", a, "--drop", "id,name"}, "USAGE", "no column would be left"},
		{[]string{"data", "csv", "edit", a, "--rename", "id"}, "USAGE", "OLD=NEW"},
		{[]string{"data", "csv", "edit", a, "--rename", "x=y"}, "USAGE", "no column \"x\""},
		{[]string{"data", "csv", "edit", a, "--rename", "id=name"}, "USAGE", "twice"},
		{[]string{"data", "csv", "edit", a, "--no-header", "--columns", "9"}, "USAGE", "1 to 2"},
		{[]string{"data", "csv", "split", a, "--rows", "1"}, "USAGE", "--to-dir"},
		{[]string{"data", "csv", "split", a, "--to-dir", t.TempDir()}, "USAGE", "--rows"},
		{[]string{"data", "csv", "split", ragged, "--rows", "1", "--to-dir", t.TempDir()}, "CSV_INVALID", "row 2"},
		{[]string{"data", "csv", "compare", "-", "-"}, "USAGE", "only one"},
		{[]string{"data", "csv", "compare", a, dup, "--key", "id"}, "CSV_INVALID", "appears twice"},
		{[]string{"data", "csv", "compare", a, a, "--key", "age"}, "DATA_UNSUPPORTED", "not in both"},
		{[]string{"data", "csv", "compare", a, a, "--key", "id", "--no-header"}, "USAGE", "--key"},
		{[]string{"data", "csv", "compare", a, filepath.Join(t.TempDir(), "none.csv")}, "INPUT_NOT_FOUND", ""},
		{[]string{"data", "csv", "create", arr}, "DATA_UNSUPPORTED", "not an object"},
		{[]string{"data", "csv", "create", arr, "--count", "0"}, "USAGE", "--count"},
	} {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		if e["code"] != c.code || code != exitOf(c.code) || !strings.Contains(msg, c.msg) {
			t.Errorf("%v: exit %d, %v; want %s with %q", c.args, code, e, c.code, c.msg)
		}
	}
}

// A printed result keeps the size limit; --to streams without it.
func TestCSVPrintedLimit(t *testing.T) {
	old := maxTextInput
	maxTextInput = 8
	defer func() { maxTextInput = old }()
	a := writeText(t, "a.csv", "id,name\n1,ann\n2,bob\n")
	wantCode(t, []string{"data", "csv", "format", a}, "INPUT_TOO_LARGE")
	dst := filepath.Join(t.TempDir(), "b.csv")
	if code, env := runFailure(t, []string{"data", "csv", "format", a, "--to", dst, "-o", "json"}); code != 0 || !fileExists(dst) {
		t.Fatalf("--to: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"data", "csv", "check", a, "-o", "json"}); code != 0 {
		t.Fatalf("check has no size limit: exit %d, %v", code, env)
	}
}

func TestCSVWrite(t *testing.T) {
	a := writeText(t, "a.csv", "id,name\n1,ann\n")
	dst := filepath.Join(t.TempDir(), "out.csv")
	if code, env := runFailure(t, []string{"data", "csv", "edit", a, "--drop", "name", "--to", dst, "--dry-run", "-o", "json"}); code != 0 || fileExists(dst) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"data", "csv", "edit", a, "--drop", "name", "--to", dst, "-o", "json"}); code != 0 {
		t.Fatalf("to: exit %d, %v", code, env)
	}
	if b, _ := os.ReadFile(dst); string(b) != "id\n1\n" {
		t.Fatalf("written %q", b)
	}
	wantCode(t, []string{"data", "csv", "edit", a, "--drop", "name", "--to", dst}, "OUTPUT_EXISTS")
	wantCode(t, []string{"data", "csv", "format", a, "--to", a, "--overwrite"}, "USAGE") // the input is never replaced
	// --crlf ends each line in \r\n; the standard writer does so inside a
	// quoted field too.
	crlf := filepath.Join(t.TempDir(), "crlf.csv")
	if code, env := runFailure(t, []string{"data", "csv", "format", a, "--crlf", "--to", crlf, "-o", "json"}); code != 0 {
		t.Fatalf("crlf: exit %d, %v", code, env)
	}
	if b, _ := os.ReadFile(crlf); string(b) != "id,name\r\n1,ann\r\n" {
		t.Fatalf("crlf written %q", b)
	}
	// A bad row leaves no file behind.
	bad := writeText(t, "bad.csv", "id,name\n1\n")
	dst2 := filepath.Join(t.TempDir(), "never.csv")
	wantCode(t, []string{"data", "csv", "format", bad, "--to", dst2}, "CSV_INVALID")
	if fileExists(dst2) {
		t.Fatal("a failed format left its file")
	}
}

// split writes N files, each with the header, and refuses to replace any
// before it writes one.
func TestCSVSplit(t *testing.T) {
	in := writeText(t, "users.csv", "id,name\n1,a\n2,b\n3,c\n4,d\n5,e\n")
	dir := filepath.Join(t.TempDir(), "parts")
	if code, env := runFailure(t, []string{"data", "csv", "split", in, "--rows", "2", "--to-dir", dir, "--dry-run", "-o", "json"}); code != 0 || fileExists(dir) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	code, env := runFailure(t, []string{"data", "csv", "split", in, "--rows", "2", "--to-dir", dir, "-o", "json"})
	if code != 0 || dataOf(env)["part_count"] != float64(3) || dataOf(env)["rows"] != float64(5) {
		t.Fatalf("split: exit %d, %v", code, env)
	}
	for name, want := range map[string]string{"users-001.csv": "id,name\n1,a\n2,b\n", "users-002.csv": "id,name\n3,c\n4,d\n", "users-003.csv": "id,name\n5,e\n"} {
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
			t.Errorf("%s: %q, want %q", name, b, want)
		}
	}
	// Only the third file exists in a fresh folder: nothing is written.
	dir2 := filepath.Join(t.TempDir(), "p2")
	_ = os.MkdirAll(dir2, 0o755)
	_ = os.WriteFile(filepath.Join(dir2, "users-003.csv"), []byte("keep"), 0o644)
	wantCode(t, []string{"data", "csv", "split", in, "--rows", "2", "--to-dir", dir2}, "OUTPUT_EXISTS")
	if fileExists(filepath.Join(dir2, "users-001.csv")) {
		t.Fatal("split wrote a file before it refused")
	}
	// Stdin, no header.
	dir3 := filepath.Join(t.TempDir(), "p3")
	code, env = runIn(t, "1\n2\n3\n", []string{"data", "csv", "split", "--rows", "2", "--no-header", "--to-dir", dir3, "-o", "json"})
	if b, _ := os.ReadFile(filepath.Join(dir3, "part-002.csv")); code != 0 || string(b) != "3\n" {
		t.Fatalf("stdin: exit %d, %v, %q", code, env, b)
	}
}

// time convert says when a local time is skipped or repeated by a change
// of the clock, in text and in JSON; the cron error says "an hour".
func TestTimeConvertClockChangeNote(t *testing.T) {
	_, s := runText(t, []string{"time", "convert", "2026-03-08 02:30", "--in", "America/New_York", "--zone", "UTC"})
	if s != "2026-03-08T07:30:00Z\nnote: 2026-03-08 02:30:00 does not exist in America/New_York: the clock skips it; read with the offset before the change, as 03:30:00 EDT\n" {
		t.Errorf("skipped: %q", s)
	}
	code, env := runFailure(t, []string{"time", "convert", "2026-11-01 01:30", "--in", "America/New_York", "--zone", "UTC", "-o", "json"})
	note, _ := dataOf(env)["note"].(string)
	if code != 0 || !strings.Contains(note, "happens twice") || !strings.Contains(note, "earlier") {
		t.Errorf("repeated: exit %d, %v", code, env)
	}
	if _, env := runFailure(t, []string{"time", "convert", "2026-07-01 12:00", "--in", "America/New_York", "-o", "json"}); dataOf(env)["note"] != nil {
		t.Errorf("a plain time has a note: %v", env)
	}
	if !strings.Contains(timeConvert().Long, "earlier of the two") {
		t.Error("the help of time convert does not say it")
	}
	code, env = runFailure(t, []string{"time", "cron", "show", "0 24 * * *", "-o", "json"})
	if msg, _ := errOf(env)["message"].(string); code != 2 || !strings.Contains(msg, "is not an hour") {
		t.Errorf("cron: exit %d, %v", code, env)
	}
}

// An input that changes between the two passes of split stops the run with
// READ_FAILED, and no file reaches --to-dir: neither the first parts nor a
// part without the rows the first pass did not see.
func TestCSVSplitInputChanged(t *testing.T) {
	for name, change := range map[string]string{
		"rows added":   "id,name\n1,a\n2,b\n3,c\n4,d\n5,e\n6,f\n7,g\n",
		"rows removed": "id,name\n1,a\n",
	} {
		in := writeText(t, "users.csv", "id,name\n1,a\n2,b\n3,c\n4,d\n5,e\n")
		csvSplitBetween = func() {
			if err := os.WriteFile(in, []byte(change), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dir := filepath.Join(t.TempDir(), "parts")
		code, env := runFailure(t, []string{"data", "csv", "split", in, "--rows", "2", "--to-dir", dir, "-o", "json"})
		csvSplitBetween = func() {}
		msg, _ := errOf(env)["message"].(string)
		if code != out.ExitFailed || errOf(env)["code"] != "READ_FAILED" || !strings.Contains(msg, "changed while it was split") {
			t.Errorf("%s: exit %d, %v", name, code, env)
		}
		if fileExists(dir) {
			t.Errorf("%s: the split left %s", name, dir)
		}
	}
	// Into a folder that exists, with --overwrite: its files stay as they were.
	in := writeText(t, "users.csv", "id,name\n1,a\n2,b\n3,c\n")
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "users-001.csv"), []byte("keep"), 0o644)
	csvSplitBetween = func() { _ = os.WriteFile(in, []byte("id,name\n1,a\n2,b\n3,c\n4,d\n"), 0o644) }
	defer func() { csvSplitBetween = func() {} }()
	wantCode(t, []string{"data", "csv", "split", in, "--rows", "2", "--to-dir", dir, "--overwrite"}, "READ_FAILED")
	ents, _ := os.ReadDir(dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "users-001.csv")); string(b) != "keep" || len(ents) != 1 {
		t.Errorf("the folder changed: %q, %d entries", b, len(ents))
	}
}

// Every line of every command's help fits 80 columns, as a terminal shows
// it; the help of data csv format had one longer line.
func TestHelpLinesFit(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Name() == "completion" {
			return // cobra writes this help
		}
		for _, l := range strings.Split(c.Long, "\n") {
			if n := utf8.RuneCountInString(l); n > 80 {
				t.Errorf("%s: a help line of %d columns: %q", c.CommandPath(), n, l)
			}
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(newRoot())
}
