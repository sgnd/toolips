package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/out"
)

func writeText(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDataJSONFormatEnvelope(t *testing.T) {
	src := writeText(t, "a.json", `{"b":1,"a":[1.50,2]}`)
	code, env := runFailure(t, []string{"data", "json", "format", src, "-o", "json"})
	d := dataOf(env)
	if code != 0 || env["command"] != "data.json.format" || d["format"] != "json" || d["text"] != "{\n  \"b\": 1,\n  \"a\": [\n    1.50,\n    2\n  ]\n}\n" {
		t.Fatalf("exit %d, %v", code, env)
	}
	if in, _ := d["data"].([]any); len(in) != 1 || in[0] != src {
		t.Errorf("input field: %v", d)
	}
}

func TestDataJSONFormatPlainAndFlags(t *testing.T) {
	src := writeText(t, "a.json", `{"b":{"d":1,"c":2},"a":true}`)
	code, s := runText(t, []string{"data", "json", "format", src, "--minify", "--sort-keys"})
	if code != 0 || s != `{"a":true,"b":{"c":2,"d":1}}`+"\n" {
		t.Errorf("minify: exit %d, %q", code, s)
	}
	code, s = runText(t, []string{"data", "json", "format", src, "--indent", "4"})
	if code != 0 || !strings.HasPrefix(s, "{\n    \"b\": {\n        \"d\"") {
		t.Errorf("indent 4: exit %d, %q", code, s)
	}
	wantCode(t, []string{"data", "json", "format", src, "--indent", "9"}, "USAGE")
	wantCode(t, []string{"data", "json", "format", src, "--indent", "0"}, "USAGE")
}

func TestDataJSONFormatStdin(t *testing.T) {
	for _, args := range [][]string{{"data", "json", "format", "--minify"}, {"data", "json", "format", "-", "--minify"}} {
		code, env := runIn(t, "[1, 2]", args)
		if code != 0 || dataOf(env)["text"] != "[1,2]\n" {
			t.Errorf("%v: exit %d, %v", args, code, env)
		}
	}
}

func TestDataJSONFormatWritesAFile(t *testing.T) {
	dir := t.TempDir()
	src := writeText(t, "a.json", `{"a":1}`)
	dst := filepath.Join(dir, "b.json")
	if code, env := runFailure(t, []string{"data", "json", "format", src, "--to", dst, "--dry-run", "-o", "json"}); code != 0 || fileExists(dst) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	code, env := runFailure(t, []string{"data", "json", "format", src, "--to", dst, "-o", "json"})
	got, _ := os.ReadFile(dst)
	if code != 0 || string(got) != "{\n  \"a\": 1\n}\n" {
		t.Fatalf("exit %d, %v, %q", code, env, got)
	}
	wantCode(t, []string{"data", "json", "format", src, "--to", dst}, "OUTPUT_EXISTS")
	wantCode(t, []string{"data", "json", "format", src, "--to", src, "--overwrite"}, "USAGE")
}

func TestDataJSONCheck(t *testing.T) {
	code, env := runIn(t, `{"a":[1,{"b":null}]}`, []string{"data", "json", "check"})
	d := dataOf(env)
	if code != 0 || env["command"] != "data.json.check" || d["valid"] != true {
		t.Errorf("valid: exit %d, %v", code, env)
	}
	code, s := runText(t, []string{"data", "json", "check", writeText(t, "a.json", "[]")})
	if code != 0 || s != "valid JSON\n" {
		t.Errorf("text: exit %d, %q", code, s)
	}
	code, env = runIn(t, "{\n  \"a\": 1,\n}", []string{"data", "json", "check"})
	e := errOf(env)
	if code != out.ExitInvalid || e["code"] != "JSON_INVALID" || !strings.Contains(e["message"].(string), "line 2, column 9") {
		t.Errorf("invalid: exit %d, %v", code, env)
	}
}

func TestDataErrorCodes(t *testing.T) {
	bad := writeText(t, "bad.json", `{"a":`)
	wantCode(t, []string{"data", "json", "format", bad}, "JSON_INVALID")
	wantCode(t, []string{"data", "json", "convert", bad, "--format", "yaml"}, "JSON_INVALID")
	wantCode(t, []string{"data", "yaml", "convert", writeText(t, "bad.yaml", "a: [1\n"), "--format", "json"}, "YAML_INVALID")
	wantCode(t, []string{"data", "csv", "convert", writeText(t, "bad.csv", "a,b\n1\n"), "--format", "json"}, "CSV_INVALID")
	wantCode(t, []string{"data", "json", "format", filepath.Join(t.TempDir(), "none.json")}, "INPUT_NOT_FOUND")
	wantCode(t, []string{"data", "json", "convert", writeText(t, "o.json", `{"a":1}`), "--format", "csv"}, "DATA_UNSUPPORTED")
	wantCode(t, []string{"data", "yaml", "convert", writeText(t, "i.yaml", "a: .inf\n"), "--format", "json"}, "DATA_UNSUPPORTED")
	wantCode(t, []string{"data", "json", "check", writeText(t, "dup.json", `{"a":1,"a":2}`)}, "JSON_INVALID")
	wantCode(t, []string{"data", "yaml", "convert", writeText(t, "dup.yaml", "a: 1\na: 2\n"), "--format", "json"}, "YAML_INVALID")
	wantCode(t, []string{"data", "yaml", "convert", writeText(t, "keys.yaml", "1: b\n\"1\": c\n"), "--format", "json"}, "DATA_UNSUPPORTED")
	deep := strings.Repeat("[", 600) + strings.Repeat("]", 600)
	wantCode(t, []string{"data", "json", "format", writeText(t, "deep.json", deep)}, "DATA_TOO_COMPLEX")
	wantCode(t, []string{"data", "yaml", "convert", writeText(t, "deep.yaml", deep), "--format", "json"}, "DATA_TOO_COMPLEX")
}

func TestDataConvertFormatFlag(t *testing.T) {
	src := writeText(t, "a.json", `[{"a":1}]`)
	wantCode(t, []string{"data", "json", "convert", src}, "USAGE")
	wantCode(t, []string{"data", "json", "convert", src, "--format", "json"}, "USAGE")
	wantCode(t, []string{"data", "json", "convert", src, "--format", "xml"}, "USAGE")
	wantCode(t, []string{"data", "json", "convert", src, "--to", filepath.Join(t.TempDir(), "a.txt")}, "USAGE")
	wantCode(t, []string{"data", "json", "convert", src, "--to", filepath.Join(t.TempDir(), "a.yaml"), "--format", "csv"}, "USAGE")
	wantCode(t, []string{"data", "csv", "convert", src, "--format", "yaml", "--delimiter", "ab"}, "USAGE")
	wantCode(t, []string{"data", "csv", "convert", src, "--format", "yaml", "--delimiter", `"`}, "USAGE")
	dst := filepath.Join(t.TempDir(), "a.yml")
	code, env := runFailure(t, []string{"data", "json", "convert", src, "--to", dst, "-o", "json"})
	got, _ := os.ReadFile(dst)
	if code != 0 || string(got) != "- a: 1\n" {
		t.Errorf("--to a.yml: exit %d, %v, %q", code, env, got)
	}
}

func TestDataJSONConvert(t *testing.T) {
	src := writeText(t, "a.json", `[{"name":"ann","n":12345678901234567890,"tags":["x"]},{"name":"b,c"}]`)
	code, env := runFailure(t, []string{"data", "json", "convert", src, "--format", "yaml", "-o", "json"})
	d := dataOf(env)
	if code != 0 || env["command"] != "data.json.convert" || d["from"] != "json" || d["format"] != "yaml" ||
		d["text"] != "- name: ann\n  n: 12345678901234567890\n  tags:\n    - x\n- name: b,c\n" {
		t.Errorf("yaml: exit %d, %v", code, env)
	}
	code, s := runText(t, []string{"data", "json", "convert", src, "--format", "csv"})
	if code != 0 || s != "name,n,tags\nann,12345678901234567890,\"[\"\"x\"\"]\"\n\"b,c\",,\n" {
		t.Errorf("csv: exit %d, %q", code, s)
	}
	code, s = runText(t, []string{"data", "json", "convert", src, "--format", "csv", "--delimiter", ";", "--no-header"})
	if code != 0 || s != "ann;12345678901234567890;\"[\"\"x\"\"]\"\nb,c;;\n" {
		t.Errorf("csv ; no header: exit %d, %q", code, s)
	}
}

func TestDataYAMLConvert(t *testing.T) {
	src := writeText(t, "a.yaml", "base: &b {x: 1}\nitems:\n  - <<: *b\n    y: 0x10\n")
	code, s := runText(t, []string{"data", "yaml", "convert", src, "--format", "json"})
	if code != 0 || s != "{\n  \"base\": {\n    \"x\": 1\n  },\n  \"items\": [\n    {\n      \"y\": 16,\n      \"x\": 1\n    }\n  ]\n}\n" {
		t.Errorf("json: exit %d, %q", code, s)
	}
	code, env := runIn(t, "- [1, a]\n- [2, b]\n", []string{"data", "yaml", "convert", "--format", "csv"})
	if code != 0 || dataOf(env)["text"] != "1,a\n2,b\n" {
		t.Errorf("csv: exit %d, %v", code, env)
	}
	code, s = runText(t, []string{"data", "yaml", "convert", src, "--format", "json", "--minify"})
	if code != 0 || s != `{"base":{"x":1},"items":[{"y":16,"x":1}]}`+"\n" {
		t.Errorf("minify: exit %d, %q", code, s)
	}
}

func TestDataCSVConvert(t *testing.T) {
	src := writeText(t, "a.csv", "id,note\n1,\"a, \"\"b\"\"\"\n2,\n")
	code, s := runText(t, []string{"data", "csv", "convert", src, "--format", "json", "--minify"})
	if code != 0 || s != `[{"id":"1","note":"a, \"b\""},{"id":"2","note":""}]`+"\n" {
		t.Errorf("json: exit %d, %q", code, s)
	}
	code, s = runText(t, []string{"data", "csv", "convert", src, "--format", "yaml", "--no-header"})
	if code != 0 || s != "- - id\n  - note\n- - \"1\"\n  - a, \"b\"\n- - \"2\"\n  - \"\"\n" {
		t.Errorf("yaml: exit %d, %q", code, s)
	}
	code, env := runIn(t, "a\tb\nx\ty\n", []string{"data", "csv", "convert", "--format", "json", "--delimiter", "tab", "--minify"})
	if code != 0 || dataOf(env)["text"] != `[{"a":"x","b":"y"}]`+"\n" {
		t.Errorf("tab: exit %d, %v", code, env)
	}
}

// JSON to YAML to JSON, and CSV to JSON to CSV, through the commands, keep
// the data.
func TestDataRoundTrips(t *testing.T) {
	dir := t.TempDir()
	in := `{"id":9007199254740993,"f":0.30000000000000004,"s":"yes","d":"2026-12-26","q":"\"","nested":{"list":[null,true,{"k":"v"}]},"long":"` + strings.Repeat("word ", 40) + `"}`
	src := writeText(t, "a.json", in)
	y := filepath.Join(dir, "a.yaml")
	if code, env := runFailure(t, []string{"data", "json", "convert", src, "--to", y, "-o", "json"}); code != 0 {
		t.Fatalf("to yaml: %d %v", code, env)
	}
	code, s := runText(t, []string{"data", "yaml", "convert", y, "--format", "json", "--minify"})
	if code != 0 || s != in+"\n" {
		t.Errorf("json-yaml-json: exit %d\n got %s\nwant %s", code, s, in)
	}

	csvIn := "name,city\n\"Doe, J\",\"New\nYork\"\nann,\n"
	c := writeText(t, "a.csv", csvIn)
	j := filepath.Join(dir, "a.json")
	if code, env := runFailure(t, []string{"data", "csv", "convert", c, "--to", j, "-o", "json"}); code != 0 {
		t.Fatalf("to json: %d %v", code, env)
	}
	back := filepath.Join(dir, "b.csv")
	if code, env := runFailure(t, []string{"data", "json", "convert", j, "--to", back, "-o", "json"}); code != 0 {
		t.Fatalf("to csv: %d %v", code, env)
	}
	if got, _ := os.ReadFile(back); string(got) != csvIn {
		t.Errorf("csv-json-csv: %q", got)
	}
}

func TestDataInputOverTheLimit(t *testing.T) {
	old := maxTextInput
	maxTextInput = 8
	defer func() { maxTextInput = old }()
	code, env := runIn(t, `[1,2,3,4,5]`, []string{"data", "json", "check"})
	if code != out.ExitInvalid || errOf(env)["code"] != "INPUT_TOO_LARGE" {
		t.Errorf("stdin: exit %d, %v", code, env)
	}
	wantCode(t, []string{"data", "csv", "convert", writeText(t, "a.csv", "a,b\n1,2\n3,4\n"), "--format", "json"}, "INPUT_TOO_LARGE")
}

// A billion-laughs YAML is refused before it grows.
func TestDataYAMLAliasBombIsRefused(t *testing.T) {
	var b strings.Builder
	b.WriteString("a: &a [x,x,x,x,x,x,x,x,x,x]\n")
	prev := "a"
	for _, n := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		b.WriteString(n + ": &" + n + " [" + strings.TrimSuffix(strings.Repeat("*"+prev+",", 10), ",") + "]\n")
		prev = n
	}
	wantCode(t, []string{"data", "yaml", "convert", writeText(t, "bomb.yaml", b.String()), "--format", "json"}, "DATA_TOO_COMPLEX")
}
