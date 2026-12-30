package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Golden text output of each new data command, on a fixed input.
func TestDataFormatsText(t *testing.T) {
	j := writeText(t, "a.json", `{"items":[{"name":"a","price":12.50},{"name":"b","price":5}],"ok":true}`)
	j2 := writeText(t, "b.json", `{"ok":true,"items":[{"name":"a","price":12.5},{"name":"c","price":5}],"new":null}`)
	y := writeText(t, "a.yaml", "# keep\nb:   1\na:\n    - x\n")
	y2 := writeText(t, "b.yaml", "a: [x, y]\nb: 1\n")
	x := writeText(t, "a.xml", `<?xml version="1.0"?><feed><e id="1"><t>a</t></e><e id="2"><t>b</t></e></feed>`)
	tm := writeText(t, "a.toml", "z = 1\n[t]\nwhen = 1979-05-27T07:32:00Z\n")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"data", "json", "show", j}, "top     object\ndepth   3\nlength  2\nvalues  9 (3 object, 1 array, 2 string, 2 number, 1 bool)\nbytes   71\nkeys    items, ok\n"},
		{[]string{"data", "json", "query", "$.items[*].name", j}, "\"a\"\n\"b\"\n"},
		{[]string{"data", "json", "query", "$.items[0].price", j}, "12.50\n"},
		{[]string{"data", "json", "query", "$.none", j}, "no match for $.none\n"},
		{[]string{"data", "json", "compare", j, j2}, "changed $['items'][1]['name']: \"b\" -> \"c\"\nadded $['new']: null\n"},
		{[]string{"data", "json", "compare", j, j}, "same\n"},
		{[]string{"data", "yaml", "format", y}, "# keep\nb: 1\na:\n  - x\n"},
		{[]string{"data", "yaml", "check", y}, "valid YAML\n"},
		{[]string{"data", "yaml", "compare", y, y2}, "added $['a'][1]: \"y\"\n"},
		{[]string{"data", "xml", "format", x}, "<?xml version=\"1.0\"?>\n<feed>\n  <e id=\"1\">\n    <t>a</t>\n  </e>\n  <e id=\"2\">\n    <t>b</t>\n  </e>\n</feed>\n"},
		{[]string{"data", "xml", "format", x, "--minify"}, `<?xml version="1.0"?><feed><e id="1"><t>a</t></e><e id="2"><t>b</t></e></feed>` + "\n"},
		{[]string{"data", "xml", "check", x}, "valid XML\n"},
		{[]string{"data", "xml", "convert", x, "--format", "json", "--minify"}, `{"feed":{"e":[{"@id":"1","t":"a"},{"@id":"2","t":"b"}]}}` + "\n"},
		{[]string{"data", "xml", "query", "//e/@id", x}, "1\n2\n"},
		{[]string{"data", "toml", "format", tm}, "z = 1\n\n[t]\n  when = 1979-05-27T07:32:00Z\n"},
		{[]string{"data", "toml", "check", tm}, "valid TOML\n"},
		{[]string{"data", "toml", "convert", tm, "--format", "yaml"}, "t:\n  when: \"1979-05-27T07:32:00Z\"\nz: 1\n"},
	} {
		code, s := runText(t, c.args)
		if code != 0 || s != c.want {
			t.Errorf("%v: exit %d\ngot  %q\nwant %q", c.args[:3], code, s, c.want)
		}
	}
}

// Golden JSON envelopes: the command ID and the data fields an agent reads.
func TestDataFormatsEnvelope(t *testing.T) {
	j := writeText(t, "a.json", `{"a":[1,2.50],"b":"x"}`)
	j2 := writeText(t, "b.json", `{"a":[1,2.5,3]}`)
	code, env := runFailure(t, []string{"data", "json", "query", "$.a[1]", j, "-o", "json"})
	d := dataOf(env)
	got, _ := json.Marshal(d["matches"])
	if code != 0 || env["command"] != "data.json.query" || d["match_count"] != float64(1) || string(got) != `[{"path":"$['a'][1]","value":2.5}]` {
		t.Errorf("query: exit %d, %v, %s", code, env, got)
	}
	code, env = runFailure(t, []string{"data", "json", "compare", j, j2, "-o", "json"})
	d = dataOf(env)
	got, _ = json.Marshal(d["changes"])
	if code != 0 || env["command"] != "data.json.compare" || d["same"] != false || d["change_count"] != float64(2) ||
		string(got) != `[{"change":"added","new":3,"path":"$['a'][2]"},{"change":"removed","old":"x","path":"$['b']"}]` {
		t.Errorf("compare: exit %d, %v, %s", code, env, got)
	}
	code, env = runFailure(t, []string{"data", "json", "show", j, "-o", "json"})
	d = dataOf(env)
	kc, _ := json.Marshal(d["kind_counts"])
	if code != 0 || d["top"] != "object" || d["depth"] != float64(2) || d["value_count"] != float64(5) ||
		string(kc) != `{"array":1,"bool":0,"null":0,"number":2,"object":1,"string":1}` {
		t.Errorf("show: exit %d, %v", code, env)
	}
	x := writeText(t, "a.xml", `<r><i>1</i></r>`)
	code, env = runFailure(t, []string{"data", "xml", "query", "count(//i)", x, "-o", "json"})
	got, _ = json.Marshal(dataOf(env)["matches"])
	if code != 0 || env["command"] != "data.xml.query" || string(got) != `[{"text":"1"}]` {
		t.Errorf("xml query: exit %d, %v", code, env)
	}
	code, env = runFailure(t, []string{"data", "toml", "check", writeText(t, "a.toml", "a = 1\n"), "-o", "json"})
	if d := dataOf(env); code != 0 || env["command"] != "data.toml.check" || d["valid"] != true || d["format"] != "toml" {
		t.Errorf("toml check: exit %d, %v", code, env)
	}
}

func TestDataJSONCreate(t *testing.T) {
	schema := writeText(t, "s.json", `{"type":"object","properties":{"n":{"type":"integer","minimum":1,"maximum":9},"e":{"format":"email"}}}`)
	_, a := runText(t, []string{"data", "json", "create", schema, "--seed", "42"})
	_, b := runText(t, []string{"data", "json", "create", schema, "--seed", "42"})
	if a != b || !strings.Contains(a, "@example.com") {
		t.Errorf("one seed, two results:\n%s\n%s", a, b)
	}
	code, env := runFailure(t, []string{"data", "json", "create", schema, "--count", "3", "--seed", "1", "-o", "json"})
	d := dataOf(env)
	var list []any
	if err := json.Unmarshal([]byte(d["text"].(string)), &list); code != 0 || err != nil || len(list) != 3 || d["seed"] != "1" {
		t.Errorf("count: exit %d, %v", code, env)
	}
	code, env = runFailure(t, []string{"data", "json", "create", schema, "-o", "json"})
	if code != 0 || dataOf(env)["seed"] == "" {
		t.Errorf("no seed: exit %d, %v", code, env)
	}
	dst := filepath.Join(t.TempDir(), "m.json")
	if code, env := runFailure(t, []string{"data", "json", "create", schema, "--to", dst, "--dry-run", "-o", "json"}); code != 0 || fileExists(dst) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"data", "json", "create", schema, "--to", dst, "-o", "json"}); code != 0 || !fileExists(dst) {
		t.Fatalf("to: exit %d, %v", code, env)
	}
	wantCode(t, []string{"data", "json", "create", schema, "--to", dst}, "OUTPUT_EXISTS")
	wantCode(t, []string{"data", "json", "create", schema, "--count", "1001"}, "USAGE")
	wantCode(t, []string{"data", "json", "create", schema, "--seed", "-1"}, "USAGE")
	wantCode(t, []string{"data", "json", "create", writeText(t, "r.json", `{"$ref":"#/a"}`)}, "DATA_UNSUPPORTED")
	wantCode(t, []string{"data", "json", "create", writeText(t, "big.json", `{"type":"array","minItems":5000}`)}, "DATA_TOO_COMPLEX")
}

func TestDataFormatsWriteAndStdin(t *testing.T) {
	x := writeText(t, "a.xml", `<a><b>1</b></a>`)
	dst := filepath.Join(t.TempDir(), "a.json")
	if code, env := runFailure(t, []string{"data", "xml", "convert", x, "--to", dst, "--dry-run", "-o", "json"}); code != 0 || fileExists(dst) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	code, env := runFailure(t, []string{"data", "xml", "convert", x, "--to", dst, "-o", "json"})
	got, _ := os.ReadFile(dst)
	if code != 0 || string(got) != "{\n  \"a\": {\n    \"b\": \"1\"\n  }\n}\n" {
		t.Fatalf("exit %d, %v, %q", code, env, got)
	}
	wantCode(t, []string{"data", "xml", "convert", x, "--to", dst}, "OUTPUT_EXISTS")
	wantCode(t, []string{"data", "toml", "format", writeText(t, "a.toml", "a=1\n"), "--to", dst}, "OUTPUT_EXISTS")
	wantCode(t, []string{"data", "xml", "convert", x, "--format", "csv"}, "USAGE")
	wantCode(t, []string{"data", "toml", "convert", writeText(t, "b.toml", "a=1\n")}, "USAGE")

	for _, c := range []struct {
		in   string
		args []string
	}{
		{"a: 1\n", []string{"data", "yaml", "check"}},
		{"<a/>", []string{"data", "xml", "check", "-"}},
		{"a = 1\n", []string{"data", "toml", "convert", "--format", "json"}},
		{`{"a":1}`, []string{"data", "json", "query", "$.a"}},
		{`{"a":1}`, []string{"data", "json", "query", "$.a", "-"}},
		{`{"a":1}`, []string{"data", "json", "show"}},
	} {
		if code, env := runIn(t, c.in, c.args); code != 0 {
			t.Errorf("%v on stdin: exit %d, %v", c.args, code, env)
		}
	}
	code, env = runIn(t, `{"a":1}`, []string{"data", "json", "compare", "-", writeText(t, "c.json", `{"a":2}`)})
	if code != 0 || dataOf(env)["change_count"] != float64(1) {
		t.Errorf("compare from stdin: exit %d, %v", code, env)
	}
	wantCode(t, []string{"data", "json", "compare", "-", "-"}, "USAGE")
}

func TestDataFormatsErrorCodes(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	for _, c := range []struct {
		args []string
		code string
		line string
	}{
		{[]string{"data", "yaml", "check", writeText(t, "a.yaml", "a: 1\nb: [1\n")}, "YAML_INVALID", "line"},
		{[]string{"data", "yaml", "format", writeText(t, "d.yaml", "a: 1\na: 2\n")}, "YAML_INVALID", "line 2"},
		{[]string{"data", "xml", "check", writeText(t, "a.xml", "<a>\n<b></a>")}, "XML_INVALID", "line 2"},
		{[]string{"data", "xml", "format", writeText(t, "b.xml", "<a>&x;</a>")}, "XML_INVALID", "line 1"},
		{[]string{"data", "xml", "check", writeText(t, "e.xml", `<!DOCTYPE r [<!ENTITY x SYSTEM "file:///etc/passwd">]><r>&x;</r>`)}, "DATA_UNSUPPORTED", "DTD"},
		{[]string{"data", "xml", "query", "//r", writeText(t, "deep.xml", strings.Repeat("<r>", 600)+strings.Repeat("</r>", 600))}, "DATA_TOO_COMPLEX", "512"},
		{[]string{"data", "xml", "query", "//r[", writeText(t, "q.xml", "<r/>")}, "USAGE", "query"},
		{[]string{"data", "toml", "check", writeText(t, "a.toml", "a = 1\nb = \n")}, "TOML_INVALID", "line 2"},
		{[]string{"data", "toml", "convert", writeText(t, "i.toml", "a = inf\n"), "--format", "json"}, "DATA_UNSUPPORTED", "JSON"},
		{[]string{"data", "json", "query", "$[", writeText(t, "a.json", "{}")}, "USAGE", "query"},
		{[]string{"data", "json", "compare", writeText(t, "b.json", "{}"), writeText(t, "c.json", "{")}, "JSON_INVALID", "line 1"},
		{[]string{"data", "json", "show", missing}, "INPUT_NOT_FOUND", ""},
		{[]string{"data", "yaml", "compare", missing, missing}, "INPUT_NOT_FOUND", ""},
		{[]string{"data", "xml", "convert", missing, "--format", "json"}, "INPUT_NOT_FOUND", ""},
		{[]string{"data", "toml", "format", missing}, "INPUT_NOT_FOUND", ""},
		{[]string{"data", "yaml", "format", writeText(t, "f.yaml", "a: 1\n"), "--indent", "1"}, "USAGE", "2 to 8"},
		{[]string{"data", "xml", "format", writeText(t, "f.xml", "<a/>"), "--indent", "9"}, "USAGE", "1 to 8"},
	} {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		if e["code"] != c.code || code != exitOf(c.code) || !strings.Contains(e["message"].(string), c.line) {
			t.Errorf("%v: exit %d, %v; want %s with %q", c.args[:3], code, e, c.code, c.line)
		}
	}
}

// The help of the XML and TOML conversions names only the targets they
// write: JSON and YAML, not CSV (sgnd/toolips#128).
func TestTreeConvertHelpNamesNoCSV(t *testing.T) {
	for _, kind := range []string{"xml", "toml"} {
		cmd, _, err := newRoot().Find([]string{"data", kind, "convert"})
		if err != nil {
			t.Fatal(err)
		}
		if s := cmd.Long; strings.Contains(s, ".csv") || !strings.Contains(s, "(.json, .yaml or .yml)") {
			t.Errorf("data %s convert --help:\n%s", kind, s)
		}
	}
}

// An XML entity declaration is refused because the input cannot be read;
// the message says so, not that it cannot be written (sgnd/toolips#128).
func TestXMLEntityMessageNamesReading(t *testing.T) {
	x := writeText(t, "e.xml", `<!DOCTYPE r [<!ENTITY x "y">]><r>&x;</r>`)
	for _, verb := range []string{"check", "format", "convert", "query"} {
		args := []string{"data", "xml", verb, x}
		switch verb {
		case "convert":
			args = append(args, "--format", "json")
		case "query":
			args = []string{"data", "xml", "query", "//r", x}
		}
		code, env := runFailure(t, append(args, "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		if code != 2 || e["code"] != "DATA_UNSUPPORTED" || !strings.Contains(msg, "the input cannot be read") || strings.Contains(msg, "written") {
			t.Errorf("data xml %s: exit %d, %v", verb, code, e)
		}
	}
}

// --timeout stops a JSONPath or XPath query that runs longer, with
// QUERY_TIMEOUT (exit 7); without it a query has no limit
// (sgnd/toolips#128).
func TestQueryTimeout(t *testing.T) {
	items := make([]string, 20000)
	for i := range items {
		items[i] = `{"n":` + strconv.Itoa(i) + `}`
	}
	j := writeText(t, "big.json", "["+strings.Join(items, ",")+"]")
	x := writeText(t, "big.xml", "<r>"+strings.Repeat("<a/>", 3000)+"</r>")
	wantCode(t, []string{"data", "json", "query", "$[?@.n > 10]", j, "--timeout", "1ns"}, "QUERY_TIMEOUT")
	wantCode(t, []string{"data", "xml", "query", "//a[count(//a) > 0]", x, "--timeout", "1ns"}, "QUERY_TIMEOUT")
	if code, env := runFailure(t, []string{"data", "json", "query", "$[0].n", j, "--timeout", "1m", "-o", "json"}); code != 0 || dataOf(env)["match_count"] != float64(1) {
		t.Errorf("a query inside its time: exit %d, %v", code, env)
	}
	if code, env := runFailure(t, []string{"data", "xml", "query", "count(//a)", x, "-o", "json"}); code != 0 {
		t.Errorf("no --timeout: exit %d, %v", code, env)
	}
}

// An empty input (0 bytes) is how a failed download looks: data yaml check
// and toml check refuse it as data csv check, json check and xml check do.
func TestDataCheckRefusesAnEmptyFile(t *testing.T) {
	for _, f := range []struct{ format, code string }{{"yaml", "YAML_INVALID"}, {"toml", "TOML_INVALID"}} {
		p := filepath.Join(t.TempDir(), "empty."+f.format)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		code, env := runFailure(t, []string{"data", f.format, "check", p, "-o", "json"})
		if e := errOf(env); code != 2 || e["code"] != f.code || env["ok"] != false {
			t.Errorf("%s: exit %d, ok %v, error %v; want %s, exit 2", f.format, code, env["ok"], e, f.code)
		}
	}
}
