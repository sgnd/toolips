package datax

import (
	"errors"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, in string) *Value {
	t.Helper()
	v, err := ParseJSON([]byte(in))
	if err != nil {
		t.Fatalf("ParseJSON(%q): %v", in, err)
	}
	return v
}

func TestFormatJSONKeepsOrderAndNumbers(t *testing.T) {
	v := mustJSON(t, `{"b":1,"a":[12345678901234567890123,1.10,1e400,-0.0],"c":"<é>"}`)
	got := string(FormatJSON(v, Style{Indent: 2}))
	want := "{\n  \"b\": 1,\n  \"a\": [\n    12345678901234567890123,\n    1.10,\n    1e400,\n    -0.0\n  ],\n  \"c\": \"<é>\"\n}\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestFormatJSONMinifyAndSortKeys(t *testing.T) {
	v := mustJSON(t, `{ "b" : {"z":true,"y":null} , "a" : [ ] , "c":{} }`)
	if got := string(FormatJSON(v, Style{Minify: true})); got != `{"b":{"z":true,"y":null},"a":[],"c":{}}`+"\n" {
		t.Errorf("minify: %q", got)
	}
	if got := string(FormatJSON(v, Style{Minify: true, SortKeys: true})); got != `{"a":[],"b":{"y":null,"z":true},"c":{}}`+"\n" {
		t.Errorf("sort: %q", got)
	}
}

func TestParseJSONErrors(t *testing.T) {
	for _, in := range []string{``, `{`, `{"a":1,}`, `[1] [2]`, `nul`, `{"a" 1}`, "\"\xff\""} {
		_, err := ParseJSON([]byte(in))
		var se *SyntaxError
		if !errors.As(err, &se) {
			t.Errorf("%q: got %v, want a SyntaxError", in, err)
		}
	}
}

func TestParseJSONErrorNamesLineAndColumn(t *testing.T) {
	_, err := ParseJSON([]byte("{\n  \"a\": 1,\n  \"b\": x\n}"))
	var se *SyntaxError
	if !errors.As(err, &se) || se.Line != 3 || se.Column < 8 {
		t.Fatalf("got %#v", err)
	}
}

// A key that appears twice in one object is refused: keeping one value
// would drop the other without a word.
func TestParseJSONDuplicateKeys(t *testing.T) {
	_, err := ParseJSON([]byte("{\"a\":1,\n\"b\":2,\"a\":3}"))
	var se *SyntaxError
	if !errors.As(err, &se) || se.Line != 2 || !strings.Contains(se.Msg, `"a"`) {
		t.Errorf("got %v", err)
	}
}

func TestYAMLDuplicateKeys(t *testing.T) {
	_, err := ParseYAML([]byte("a: 1\nb: 2\na: 3\n"))
	var se *SyntaxError
	if !errors.As(err, &se) || se.Line != 3 {
		t.Errorf("written twice: got %v", err)
	}
}

// Keys that are not strings become strings in JSON; two that become the
// same string are refused.
func TestYAMLKeysThatCollideAsStrings(t *testing.T) {
	for _, in := range []string{"1: b\n\"1\": c\n", "null: a\n\"null\": b\n", "true: a\n'true': b\n", "0x1: a\n0x1: b\n"} {
		_, err := ParseYAML([]byte(in))
		var se *SyntaxError
		if !errors.Is(err, ErrUnsupported) && !errors.As(err, &se) {
			t.Errorf("%q: got %v", in, err)
		}
	}
	if _, err := ParseYAML([]byte("1: b\n\"1\": c\n")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("1 and \"1\": got %v, want ErrUnsupported", err)
	}
	v, err := ParseYAML([]byte("1: a\ntrue: b\nnull: c\n"))
	if err != nil || string(FormatJSON(v, Style{Minify: true})) != `{"1":"a","true":"b","null":"c"}`+"\n" {
		t.Errorf("distinct keys: %v", err)
	}
}

// Each alias budget stops an input on its own: many small values, or few
// values with much text.
func TestYAMLAliasBudgets(t *testing.T) {
	var b strings.Builder
	b.WriteString("a: &a [" + strings.TrimSuffix(strings.Repeat("x,", 1000), ",") + "]\nb: [")
	b.WriteString(strings.TrimSuffix(strings.Repeat("*a,", 1100), ",") + "]\n")
	if _, err := ParseYAML([]byte(b.String())); !errors.Is(err, ErrTooComplex) {
		t.Errorf("count: got %v", err)
	}
	b.Reset()
	b.WriteString("a: &a " + strings.Repeat("y", 1<<20) + "\nb: [")
	b.WriteString(strings.TrimSuffix(strings.Repeat("*a,", 70), ",") + "]\n")
	if _, err := ParseYAML([]byte(b.String())); !errors.Is(err, ErrTooComplex) {
		t.Errorf("bytes: got %v", err)
	}
}

func TestDepthLimit(t *testing.T) {
	deep := strings.Repeat("[", MaxDepth+1) + strings.Repeat("]", MaxDepth+1)
	if _, err := ParseJSON([]byte(deep)); !errors.Is(err, ErrTooComplex) {
		t.Errorf("json: got %v", err)
	}
	ok := strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth)
	if _, err := ParseJSON([]byte(ok)); err != nil {
		t.Errorf("json at the limit: %v", err)
	}
	if _, err := ParseYAML([]byte(deep)); !errors.Is(err, ErrTooComplex) {
		t.Errorf("yaml: got %v", err)
	}
	// Past the parser's own limit (10000) the answer is the same.
	deeper := strings.Repeat("[", 20000)
	if _, err := ParseYAML([]byte(deeper)); !errors.Is(err, ErrTooComplex) {
		t.Errorf("yaml past the parser limit: got %v", err)
	}
}

// Billion laughs: nine levels of ten aliases each would make 10^9 values.
func TestYAMLAliasBomb(t *testing.T) {
	var b strings.Builder
	b.WriteString("a: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n")
	prev := "a"
	for _, n := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		b.WriteString(n + ": &" + n + " [")
		for i := 0; i < 10; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString("*" + prev)
		}
		b.WriteString("]\n")
		prev = n
	}
	if _, err := ParseYAML([]byte(b.String())); !errors.Is(err, ErrTooComplex) {
		t.Errorf("got %v, want ErrTooComplex", err)
	}
}

func TestYAMLAliasesAndMergeKeys(t *testing.T) {
	v, err := ParseYAML([]byte("base: &b {x: 1, y: 2}\nuse:\n  <<: *b\n  y: 3\nlist: [*b]\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(FormatJSON(v, Style{Minify: true}))
	if got != `{"base":{"x":1,"y":2},"use":{"y":3,"x":1},"list":[{"x":1,"y":2}]}`+"\n" {
		t.Errorf("got %s", got)
	}
}

func TestYAMLScalars(t *testing.T) {
	in := "i: 0x1F\no: 0o17\nu: 1_000\nbig: 123456789012345678901234567890\nf: 1.50\nh: .5\nt: true\nn: ~\ns: '123'\nd: 2001-12-14\nk: yes\n"
	v, err := ParseYAML([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	got := string(FormatJSON(v, Style{Minify: true}))
	want := `{"i":31,"o":15,"u":1000,"big":123456789012345678901234567890,"f":1.50,"h":0.5,"t":true,"n":null,"s":"123","d":"2001-12-14","k":"yes"}` + "\n"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestYAMLUnsupported(t *testing.T) {
	for _, in := range []string{"a: .inf\n", "a: .nan\n", "? [1, 2]\n: x\n", "a: 1\n---\nb: 2\n"} {
		if _, err := ParseYAML([]byte(in)); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%q: got %v, want ErrUnsupported", in, err)
		}
	}
}

func TestYAMLInvalid(t *testing.T) {
	for _, in := range []string{"a: [1, 2\n", "a: b: c\n", "\t- x\n"} {
		_, err := ParseYAML([]byte(in))
		var se *SyntaxError
		if !errors.As(err, &se) {
			t.Errorf("%q: got %v, want a SyntaxError", in, err)
		}
	}
}

// JSON to YAML to JSON gives back the same JSON, with its order, numbers
// and strings that look like other types.
func TestRoundTripJSONYAML(t *testing.T) {
	in := `{"name":"x","n":12345678901234567890123,"f":0.1000,"e":1E+2,"t":"true","no":"no","nul":"null","num":"007","empty":"","list":[1,"two",null,false,{"deep":[[]]}],"obj":{},"multi":"a\nb\n","colon":"a: b","hash":"# c","lead":" x","date":"2001-12-14","neg":-1}`
	v := mustJSON(t, in)
	y, err := FormatYAML(v)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseYAML(y)
	if err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	if got := string(FormatJSON(back, Style{Minify: true})); got != in+"\n" {
		t.Errorf("round trip:\n got %s\nwant %s\nyaml:\n%s", got, in, y)
	}
}

func TestCSVToValueWithHeader(t *testing.T) {
	v, err := ParseCSV([]byte("name,note\nann,\"a, \"\"quoted\"\" note\"\nbob,\"two\nlines\"\n"), CSVOptions{Comma: ','})
	if err != nil {
		t.Fatal(err)
	}
	got := string(FormatJSON(v, Style{Minify: true}))
	want := `[{"name":"ann","note":"a, \"quoted\" note"},{"name":"bob","note":"two\nlines"}]` + "\n"
	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestCSVNoHeaderAndDelimiter(t *testing.T) {
	v, err := ParseCSV([]byte("1;2\n3;4\n"), CSVOptions{Comma: ';', NoHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(FormatJSON(v, Style{Minify: true})); got != `[["1","2"],["3","4"]]`+"\n" {
		t.Errorf("got %s", got)
	}
}

func TestCSVErrors(t *testing.T) {
	var se *SyntaxError
	if _, err := ParseCSV([]byte("a,b\n1,2,3\n"), CSVOptions{Comma: ','}); !errors.As(err, &se) || se.Line != 2 {
		t.Errorf("ragged row: %v", err)
	}
	if _, err := ParseCSV([]byte("a,\"b\n"), CSVOptions{Comma: ','}); !errors.As(err, &se) {
		t.Errorf("open quote: %v", err)
	}
	if _, err := ParseCSV([]byte("a,a\n1,2\n"), CSVOptions{Comma: ','}); !errors.As(err, &se) {
		t.Errorf("duplicate column: %v", err)
	}
	if v, err := ParseCSV(nil, CSVOptions{Comma: ','}); err != nil || string(FormatJSON(v, Style{Minify: true})) != "[]\n" {
		t.Errorf("empty: %v", err)
	}
}

func TestFormatCSVFromObjects(t *testing.T) {
	v := mustJSON(t, `[{"a":"x,y","b":1},{"b":true,"c":{"n":[1]}},{"a":null,"d":"q\"r"}]`)
	got, err := FormatCSV(v, CSVOptions{Comma: ','})
	if err != nil {
		t.Fatal(err)
	}
	want := "a,b,c,d\n\"x,y\",1,,\n,true,\"{\"\"n\"\":[1]}\",\n,,,\"q\"\"r\"\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	got, _ = FormatCSV(v, CSVOptions{Comma: '\t', NoHeader: true})
	if !strings.HasPrefix(string(got), "x,y\t1\t\t\n") {
		t.Errorf("no header, tab: %q", got)
	}
}

func TestFormatCSVFromArrays(t *testing.T) {
	got, err := FormatCSV(mustJSON(t, `[[1,"a"],["b"]]`), CSVOptions{Comma: ','})
	if err != nil || string(got) != "1,a\nb\n" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestFormatCSVUnsupported(t *testing.T) {
	for _, in := range []string{`{"a":1}`, `[1,2]`, `[{"a":1},[1]]`, `"x"`} {
		if _, err := FormatCSV(mustJSON(t, in), CSVOptions{Comma: ','}); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: got %v", in, err)
		}
	}
}

// CSV to JSON to CSV gives back the same CSV.
func TestRoundTripCSV(t *testing.T) {
	in := "id,text\n1,\"comma, here\"\n2,\"quote \"\" here\"\n3,\"line\nbreak\"\n4,\n"
	v, err := ParseCSV([]byte(in), CSVOptions{Comma: ','})
	if err != nil {
		t.Fatal(err)
	}
	back, err := FormatCSV(mustJSON(t, string(FormatJSON(v, Style{Indent: 2}))), CSVOptions{Comma: ','})
	if err != nil || string(back) != in {
		t.Errorf("got %q, %v", back, err)
	}
}

func TestCheckJSON(t *testing.T) {
	if err := CheckJSON([]byte(`{"a":[1,2,{"b":null}]}`)); err != nil {
		t.Errorf("valid: %v", err)
	}
	var se *SyntaxError
	if err := CheckJSON([]byte(`{"a":}`)); !errors.As(err, &se) {
		t.Errorf("invalid: %v", err)
	}
}

func TestLargeArray(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 200000; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"i":1,"s":"abc"}`)
	}
	b.WriteString("]")
	v := mustJSON(t, b.String())
	if got := FormatJSON(v, Style{Minify: true}); string(got) != b.String()+"\n" {
		t.Errorf("large minify differs (len %d)", len(got))
	}
}
