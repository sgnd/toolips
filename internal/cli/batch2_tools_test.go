package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The text, subtitle, time and number commands of batch 2.

// fixClock sets the clock of the time and ULID commands for one test.
func fixClock(t *testing.T, at string) {
	t.Helper()
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	oldTime, oldULID := timeNow, ulidNow
	timeNow, ulidNow = func() time.Time { return now }, func() time.Time { return now }
	t.Cleanup(func() { timeNow, ulidNow = oldTime, oldULID })
}

const srtFixture = "1\n00:00:01,000 --> 00:00:02,500\nHello\n\n2\n00:00:03,000 --> 00:00:04,000\nWorld\n"

// Golden text output of each command, on fixed input and a fixed clock.
func TestBatch2ToolsText(t *testing.T) {
	fixClock(t, "2026-12-28T10:00:00Z")
	srt := writeText(t, "a.srt", srtFixture)
	notes := writeText(t, "notes.md", "intro\n# A\none\n# B\ntwo\n")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"text", "edit", " b \nA\n b \n", "--trim", "--unique", "--sort"}, "A\nb\n"},
		{[]string{"text", "edit", "2026-12-28", "--replace", `(\d+)-(\d+)-(\d+)`, "--with", "$3.$2.$1"}, "28.12.2026\n"},
		{[]string{"text", "query", `o(\w)`, "foo\nbor"}, "1:2: oo\n2:2: or\n"},
		{[]string{"text", "query", "x", "abc"}, "no match for x\n"},
		{[]string{"text", "split", "--file", notes, "--headings"}, "--- part 1: 1 lines, 6 bytes\nintro\n--- part 2: 2 lines, 8 bytes\n# A\none\n--- part 3: 2 lines, 8 bytes\n# B\ntwo\n"},
		{[]string{"text", "create", "lorem", "--words", "3"}, "Lorem ipsum dolor.\n"},
		{[]string{"video", "subtitle", "convert", srt, "--format", "vtt"}, "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nHello\n\n00:00:03.000 --> 00:00:04.000\nWorld\n"},
		{[]string{"video", "subtitle", "edit", srt, "--shift", "-1.5s"}, "1\n00:00:00,000 --> 00:00:01,000\nHello\n\n2\n00:00:01,500 --> 00:00:02,500\nWorld\n"},
		{[]string{"time", "show", "--zone", "UTC", "--zone", "Asia/Jakarta"}, "UTC           2026-12-28T10:00:00Z       UTC  Monday  week 2026-W53  day 362\nAsia/Jakarta  2026-12-28T17:00:00+07:00  WIB  Monday  week 2026-W53  day 362\nunix          1798452000\nunix_ms       1798452000000\n"},
		{[]string{"time", "convert", "2026-12-28 09:30", "--in", "Asia/Jakarta", "--zone", "America/New_York"}, "2026-12-27T21:30:00-05:00\n"},
		{[]string{"time", "convert", "1798452000", "--zone", "UTC", "--zone", "+07:00", "--format", "datetime"}, "UTC     2026-12-28 10:00:00\n+07:00  2026-12-28 17:00:00\n"},
		{[]string{"time", "convert", "now", "--format", "unix-ms"}, "1798452000000\n"},
		{[]string{"time", "compare", "2026-03-07 12:00", "2026-03-08 12:00", "--in", "America/New_York"}, "from      2026-03-07T12:00:00-05:00\nto        2026-03-08T12:00:00-04:00\ncalendar  1 day\nelapsed   23h0m0s\n"},
		{[]string{"time", "cron", "show", "0 9 * * mon-fri", "--zone", "UTC", "--count", "2"}, "at 09:00 on Monday to Friday\n2026-12-29T09:00:00Z\n2026-12-30T09:00:00Z\n"},
		{[]string{"time", "cron", "show", "@daily", "--zone", "UTC", "--count", "1", "--since", "2027-01-01 12:00"}, "at 00:00\n2027-01-02T00:00:00Z\n"},
		{[]string{"number", "convert", "2026"}, "decimal  2026\nhex      0x7ea\noctal    0o3752\nbinary   0b11111101010\nroman    MMXXVI\n"},
		{[]string{"number", "convert", "ff", "--base", "16"}, "decimal  255\nhex      0xff\noctal    0o377\nbinary   0b11111111\nroman    CCLV\n"},
		{[]string{"number", "unit", "convert", "5 km", "mi"}, "3.10685596119 mi\n"},
		{[]string{"number", "unit", "convert", "100C"}, "373.15 K\n   100 C\n   212 F\n"},
	} {
		code, s := runText(t, c.args)
		if code != 0 || s != c.want {
			t.Errorf("%v: exit %d\ngot  %q\nwant %q", c.args, code, s, c.want)
		}
	}
}

// Golden JSON envelopes: the command ID and the data fields an agent reads.
func TestBatch2ToolsEnvelope(t *testing.T) {
	fixClock(t, "2026-12-28T10:00:00Z")
	data := func(id string, args ...string) map[string]any {
		t.Helper()
		code, env := runFailure(t, append(strings.Fields(id), append(args, "-o", "json")...))
		if code != 0 || env["command"] != strings.ReplaceAll(id, " ", ".") {
			t.Fatalf("%v: exit %d, %v", args, code, env)
		}
		return dataOf(env)
	}
	asJSON := func(v any) string { b, _ := json.Marshal(v); return string(b) }

	d := data("text query", `(\w)@x`, "a@x\nbé c@x")
	if asJSON(d["matches"]) != `[{"column":1,"groups":["a"],"line":1,"text":"a@x"},{"column":4,"groups":["c"],"line":2,"text":"c@x"}]` ||
		d["match_count"] != float64(2) || d["truncated"] != false {
		t.Errorf("text query: %v", d)
	}
	d = data("text edit", "b\na\nb\n", "--unique", "--sort")
	if d["text"] != "a\nb\n" || d["lines_in"] != float64(3) || d["lines_out"] != float64(2) {
		t.Errorf("text edit: %v", d)
	}
	d = data("text split", "1\n2\n3\n", "--lines", "2")
	if d["part_count"] != float64(2) || asJSON(d["parts"]) != `[{"bytes":4,"index":1,"lines":2,"text":"1\n2\n"},{"bytes":2,"index":2,"lines":1,"text":"3\n"}]` {
		t.Errorf("text split: %v", d)
	}
	d = data("text create", "ulid", "--count", "2")
	items, _ := d["items"].([]any)
	if d["kind"] != "ulid" || len(items) != 2 || !strings.HasPrefix(items[0].(string), "01MAY1FD80") {
		t.Errorf("text create: %v", d)
	}
	d = data("video subtitle edit", writeText(t, "a.vtt", "WEBVTT\n\n00:01.000 --> 00:02.000\nx\n"), "--stretch", "2")
	if d["from"] != "vtt" || d["format"] != "vtt" || d["cue_count"] != float64(1) || d["text"] != "WEBVTT\n\n00:00:02.000 --> 00:00:04.000\nx\n" {
		t.Errorf("subtitle edit: %v", d)
	}
	d = data("time show", "2026-07-01T12:00:00Z", "--zone", "Europe/Berlin")
	if asJSON(d["zones"]) != `[{"abbreviation":"CEST","day_of_year":182,"dst":true,"iso_week":"2026-W27","offset":"+02:00","time":"2026-07-01T14:00:00+02:00","weekday":"Wednesday","zone":"Europe/Berlin"}]` ||
		d["unix"] != float64(1782907200) {
		t.Errorf("time show: %v", d)
	}
	d = data("time compare", "2024-02-28", "2024-03-01", "--in", "UTC")
	if asJSON(d["calendar"]) != `{"days":2,"hours":0,"minutes":0,"months":0,"negative":false,"seconds":0,"years":0}` || d["elapsed_ms"] != float64(172800000) || d["same"] != false {
		t.Errorf("time compare: %v", d)
	}
	d = data("time cron show", "*/30 * * * *", "--zone", "UTC", "--count", "2")
	if d["description"] != "every 30 minutes" || asJSON(d["next"]) != `["2026-12-28T10:30:00Z","2026-12-28T11:00:00Z"]` || d["since"] != "2026-12-28T10:00:00Z" {
		t.Errorf("cron show: %v", d)
	}
	d = data("number convert", "MCMXCIV")
	if d["read_as"] != "roman" || d["decimal"] != "1994" || d["roman"] != "MCMXCIV" {
		t.Errorf("number convert: %v", d)
	}
	d = data("number unit convert", "1 GiB", "MB")
	if asJSON(d["conversions"]) != `[{"text":"1073.741824","unit":"MB","value":1073.741824}]` || d["kind"] != "data" {
		t.Errorf("unit convert: %v", d)
	}
}

func TestBatch2ToolsErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.srt")
	for _, c := range []struct {
		args []string
		code string
		msg  string
	}{
		{[]string{"text", "edit", "a"}, "USAGE", "at least one change"},
		{[]string{"text", "edit", "a", "--with", "b"}, "USAGE", "--replace"},
		{[]string{"text", "edit", "a", "--replace", "("}, "USAGE", "regular expression"},
		{[]string{"text", "query", "(?<=a)b", "ab"}, "USAGE", "regular expression"},
		{[]string{"text", "query", "a", "a", "--limit", "-1"}, "USAGE", "--limit"},
		{[]string{"text", "split", "abc"}, "USAGE", "one way"},
		{[]string{"text", "split", "abc", "--lines", "1", "--headings"}, "USAGE", "one way"},
		{[]string{"text", "split", "abc", "--bytes", "0"}, "USAGE", "--bytes"},
		{[]string{"text", "split", strings.Repeat("a\n", 10001), "--lines", "1"}, "USAGE", "10000 parts"},
		{[]string{"text", "create", "uuid"}, "USAGE", "lorem or ulid"},
		{[]string{"text", "create", "lorem", "--words", "0"}, "USAGE", "--words"},
		{[]string{"text", "create", "ulid", "--count", "1001"}, "USAGE", "--count"},
		{[]string{"video", "subtitle", "convert", writeText(t, "b.srt", "1\n00:00:02,000 --> 00:00:01,000\nx\n"), "--format", "vtt"}, "SUBTITLE_INVALID", "line 2"},
		{[]string{"video", "subtitle", "convert", writeText(t, "c.srt", srtFixture), "--format", "srt"}, "USAGE", "already"},
		{[]string{"video", "subtitle", "convert", writeText(t, "d.srt", srtFixture)}, "USAGE", "--format"},
		{[]string{"video", "subtitle", "convert", missing, "--format", "vtt"}, "INPUT_NOT_FOUND", ""},
		{[]string{"video", "subtitle", "edit", writeText(t, "e.srt", srtFixture)}, "USAGE", "--shift"},
		{[]string{"video", "subtitle", "edit", writeText(t, "f.srt", srtFixture), "--stretch", "0"}, "USAGE", "--stretch"},
		{[]string{"video", "subtitle", "edit", writeText(t, "g.srt", srtFixture), "--shift", "1s", "--to", filepath.Join(t.TempDir(), "g.vtt")}, "USAGE", ".srt"},
		{[]string{"time", "show", "--zone", "Mars/Base"}, "USAGE", "unknown time zone"},
		{[]string{"time", "convert", "yesterday"}, "USAGE", "cannot read"},
		{[]string{"time", "convert", "now", "--format", "iso"}, "USAGE", "--format"},
		{[]string{"time", "compare", "2026-01-01", "soon"}, "USAGE", "cannot read"},
		{[]string{"time", "cron", "show", "61 * * * *"}, "USAGE", "minute"},
		{[]string{"time", "cron", "show", "* * * *"}, "USAGE", "5 fields"},
		{[]string{"time", "cron", "show", "0 0 30 2 *", "--zone", "UTC"}, "USAGE", "never runs"},
		{[]string{"time", "cron", "show", "@daily", "--zone", "UTC", "--zone", "local"}, "USAGE", "one --zone"},
		{[]string{"time", "cron", "show", "@daily", "--count", "0"}, "USAGE", "--count"},
		{[]string{"number", "convert", "IIII"}, "USAGE", "cannot read"},
		{[]string{"number", "convert", "12", "--base", "40"}, "USAGE", "2 to 36"},
		{[]string{"number", "unit", "convert", "5 km", "kg"}, "USAGE", "length"},
		{[]string{"number", "unit", "convert", "5 parsec"}, "USAGE", "unknown unit"},
		{[]string{"number", "unit", "convert", "-500 C"}, "USAGE", "flag"}, // a negative value needs --
	} {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		if e["code"] != c.code || code != exitOf(c.code) || !strings.Contains(msg, c.msg) {
			t.Errorf("%v: exit %d, %v; want %s with %q", c.args, code, e, c.code, c.msg)
		}
	}
}

func TestBatch2ToolsWrite(t *testing.T) {
	srt := writeText(t, "movie.srt", srtFixture)
	dst := filepath.Join(t.TempDir(), "movie.vtt")
	if code, env := runFailure(t, []string{"video", "subtitle", "convert", srt, "--to", dst, "--dry-run", "-o", "json"}); code != 0 || fileExists(dst) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"video", "subtitle", "convert", srt, "--to", dst, "-o", "json"}); code != 0 || !fileExists(dst) {
		t.Fatalf("to: exit %d, %v", code, env)
	}
	wantCode(t, []string{"video", "subtitle", "convert", srt, "--to", dst}, "OUTPUT_EXISTS")

	// text split --to-dir: one file per part, named after the input.
	notes := writeText(t, "notes.md", "# A\none\n# B\ntwo\n")
	dir := filepath.Join(t.TempDir(), "parts")
	if code, env := runFailure(t, []string{"text", "split", "--file", notes, "--headings", "--to-dir", dir, "--dry-run", "-o", "json"}); code != 0 || fileExists(dir) {
		t.Fatalf("split dry run: exit %d, %v", code, env)
	}
	code, env := runFailure(t, []string{"text", "split", "--file", notes, "--headings", "--to-dir", dir, "-o", "json"})
	b, _ := os.ReadFile(filepath.Join(dir, "notes-002.md"))
	if code != 0 || dataOf(env)["part_count"] != float64(2) || string(b) != "# B\ntwo\n" {
		t.Fatalf("split: exit %d, %v, %q", code, env, b)
	}
	wantCode(t, []string{"text", "split", "--file", notes, "--headings", "--to-dir", dir}, "OUTPUT_EXISTS")
	if code, env := runFailure(t, []string{"text", "split", "--file", notes, "--headings", "--to-dir", dir, "--overwrite", "-o", "json"}); code != 0 {
		t.Fatalf("split overwrite of two files: exit %d, %v", code, env)
	}
	// More than three files to replace needs --yes from an agent.
	many := writeText(t, "many.txt", "1\n2\n3\n4\n")
	runFailure(t, []string{"text", "split", "--file", many, "--lines", "1", "--to-dir", dir})
	wantCode(t, []string{"text", "split", "--file", many, "--lines", "1", "--to-dir", dir, "--overwrite"}, "CONFIRM_REQUIRED")

	// Input from stdin.
	for _, c := range []struct {
		in   string
		args []string
	}{
		{"b\na\n", []string{"text", "edit", "--sort"}},
		{"abc", []string{"text", "query", "b"}},
		{"1\n2\n", []string{"text", "split", "--lines", "1"}},
		{srtFixture, []string{"video", "subtitle", "convert", "--format", "vtt"}},
		{"WEBVTT\n\n00:01.000 --> 00:02.000\nx\n", []string{"video", "subtitle", "edit", "-", "--shift", "1s"}},
	} {
		if code, env := runIn(t, c.in, c.args); code != 0 {
			t.Errorf("%v on stdin: exit %d, %v", c.args, code, env)
		}
	}
}

// A negative value follows "--", as the help says.
func TestNegativeValuesAfterDashes(t *testing.T) {
	for _, c := range []struct {
		args []string
		key  string
		want any
	}{
		{[]string{"number", "convert", "-o", "json", "--", "-255"}, "hex", "-0xff"},
		{[]string{"number", "unit", "convert", "-o", "json", "--", "-40C", "F"}, "conversions", []any{map[string]any{"unit": "F", "value": float64(-40), "text": "-40"}}},
		{[]string{"time", "convert", "--zone", "UTC", "-o", "json", "--", "-86400"}, "times", []any{map[string]any{"zone": "UTC", "text": "1969-12-31T00:00:00Z"}}},
	} {
		code, env := runFailure(t, c.args)
		got, _ := json.Marshal(dataOf(env)[c.key])
		want, _ := json.Marshal(c.want)
		if code != 0 || string(got) != string(want) {
			t.Errorf("%v: exit %d, %s; want %s", c.args, code, got, want)
		}
	}
	code, env := runFailure(t, []string{"number", "unit", "convert", "-o", "json", "--", "-500 C", "K"})
	if msg, _ := errOf(env)["message"].(string); code != 2 || !strings.Contains(msg, "absolute zero") {
		t.Errorf("below absolute zero: exit %d, %v", code, env)
	}
}
