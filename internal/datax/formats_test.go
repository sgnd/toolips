package datax

import (
	"errors"
	"strings"
	"testing"
)

func wantSyntax(t *testing.T, err error, line int) {
	t.Helper()
	var se *SyntaxError
	if !errors.As(err, &se) {
		t.Fatalf("got %v, want a SyntaxError", err)
	}
	if line > 0 && se.Line != line {
		t.Errorf("line %d, want %d (%v)", se.Line, line, se)
	}
}

func TestFormatXML(t *testing.T) {
	in := `<?xml version="1.0"?><!-- c --><a x="1" y="&quot;q&quot;">  <b>t &amp; u</b><c/><d>mixed <e>in</e> text</d></a>`
	got, err := FormatXML([]byte(in), XMLStyle{Indent: 2})
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0"?>
<!-- c -->
<a x="1" y="&quot;q&quot;">
  <b>t &amp; u</b>
  <c/>
  <d>mixed <e>in</e> text</d>
</a>
`
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	min, err := FormatXML(got, XMLStyle{Minify: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := `<?xml version="1.0"?><!-- c --><a x="1" y="&quot;q&quot;"><b>t &amp; u</b><c/><d>mixed <e>in</e> text</d></a>` + "\n"; string(min) != want {
		t.Errorf("minify: got %q", min)
	}
}

func TestParseXMLErrors(t *testing.T) {
	for _, c := range []struct {
		in   string
		line int
	}{
		{"<a><b></a>", 1},
		{"<a>\n<b>\n", 3},
		{"<a/><b/>", 1},
		{"text", 0},
		{"", 0},
		{"<a x='1' x='2'/>", 1},
		{"<a>&nope;</a>", 1},
		{"<a>\xff</a>", 1},
		{`<?xml version="1.0" encoding="ISO-8859-1"?><a/>`, 0},
	} {
		wantSyntax(t, CheckXML([]byte(c.in)), c.line)
	}
}

// No entity reaches the reader: an external one (XXE) or one that expands
// (billion laughs) is refused with the DOCTYPE, before any content.
func TestXMLRefusesEntities(t *testing.T) {
	for _, in := range []string{
		`<!DOCTYPE r [<!ENTITY x SYSTEM "file:///etc/passwd">]><r>&x;</r>`,
		`<!DOCTYPE r [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;&a;&a;">]><r>&b;</r>`,
		`<!DOCTYPE r [<!ENTITY % p SYSTEM "http://127.0.0.1/x.dtd"> %p;]><r/>`,
	} {
		for name, run := range map[string]func([]byte) error{
			"check":   CheckXML,
			"format":  func(b []byte) error { _, err := FormatXML(b, XMLStyle{Indent: 2}); return err },
			"convert": func(b []byte) error { _, err := ParseXML(b); return err },
			"query":   func(b []byte) error { _, err := QueryXML(b, "//r"); return err },
		} {
			if err := run([]byte(in)); !errors.Is(err, ErrUnsupported) {
				t.Errorf("%s %q: got %v, want ErrUnsupported", name, in, err)
			}
		}
	}
	// A DOCTYPE without declarations is kept as written.
	got, err := FormatXML([]byte(`<!DOCTYPE html><html/>`), XMLStyle{Indent: 2})
	if err != nil || string(got) != "<!DOCTYPE html>\n<html/>\n" {
		t.Errorf("plain doctype: %q, %v", got, err)
	}
}

func TestXMLDepthCap(t *testing.T) {
	deep := func(n int) []byte {
		return []byte(strings.Repeat("<a>", n) + strings.Repeat("</a>", n))
	}
	if err := CheckXML(deep(MaxDepth)); err != nil {
		t.Errorf("%d levels: %v", MaxDepth, err)
	}
	if err := CheckXML(deep(MaxDepth + 1)); !errors.Is(err, ErrTooComplex) {
		t.Errorf("%d levels: got %v, want ErrTooComplex", MaxDepth+1, err)
	}
	if _, err := QueryXML(deep(MaxDepth+1), "//a"); !errors.Is(err, ErrTooComplex) {
		t.Errorf("query: got %v, want ErrTooComplex", err)
	}
}

func TestParseXMLValue(t *testing.T) {
	v, err := ParseXML([]byte(`<r a="1"><i>x</i><i>y</i><j/><k b="2">t</k><i>z</i></r>`))
	if err != nil {
		t.Fatal(err)
	}
	got := compactJSON(v)
	want := `{"r":{"@a":"1","i":["x","y","z"],"j":"","k":{"@b":"2","#text":"t"}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestQueryXML(t *testing.T) {
	doc := []byte(`<feed><e id="1"><t>a</t></e><e id="2"><t>b</t></e></feed>`)
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"//e/@id", []string{"1", "2"}},
		{"//e[2]/t", []string{"<t>b</t>"}},
		{"//e/t/text()", []string{"a", "b"}},
		{"count(//e)", []string{"2"}},
		{"//none", []string{}},
	} {
		got, err := QueryXML(doc, c.q)
		if err != nil || strings.Join(got, "|") != strings.Join(c.want, "|") || len(got) != len(c.want) {
			t.Errorf("%s: got %q, %v; want %q", c.q, got, err, c.want)
		}
	}
	if _, err := QueryXML(doc, "//e["); !errors.Is(err, ErrQuery) {
		t.Errorf("bad query: got %v, want ErrQuery", err)
	}
}

func TestTOML(t *testing.T) {
	in := "# c\nz = 1.10\na = \"x\"\n[t]\nwhen = 1979-05-27T07:32:00Z\nday = 1979-05-27\nlist = [1, [2, 3]]\n"
	v, err := ParseTOML([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":"x","t":{"day":"1979-05-27","list":[1,[2,3]],"when":"1979-05-27T07:32:00Z"},"z":1.1}`
	if got := compactJSON(v); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	out, err := FormatTOML([]byte(in), 2)
	if err != nil {
		t.Fatal(err)
	}
	wantOut := "a = 'x'\nz = 1.1\n\n[t]\n  day = 1979-05-27\n  list = [1, [2, 3]]\n  when = 1979-05-27T07:32:00Z\n"
	if string(out) != wantOut {
		t.Errorf("format: got\n%s\nwant\n%s", out, wantOut)
	}
	if _, err := ParseTOML([]byte("a = inf\n")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("inf: got %v", err)
	}
	wantSyntax(t, CheckTOML([]byte("a = 1\nb = \n")), 2)
	wantSyntax(t, CheckTOML([]byte("a = 1\na = 2\n")), 2)
}

func TestTOMLDepthCap(t *testing.T) {
	deep := func(n int) []byte {
		return []byte("a = " + strings.Repeat("[", n) + strings.Repeat("]", n) + "\n")
	}
	if err := CheckTOML(deep(MaxDepth)); err != nil {
		t.Errorf("%d levels: %v", MaxDepth, err)
	}
	if err := CheckTOML(deep(MaxDepth + 1)); !errors.Is(err, ErrTooComplex) {
		t.Errorf("%d levels: got %v", MaxDepth+1, err)
	}
	// Brackets inside strings and comments open no level.
	quiet := "a = \"" + strings.Repeat("[", 600) + "\"\nb = '" + strings.Repeat("{", 600) + "'\n# " + strings.Repeat("[", 600) +
		"\nc = \"\"\"\n" + strings.Repeat("[", 600) + "\n\"\"\"\n"
	if err := CheckTOML([]byte(quiet)); err != nil {
		t.Errorf("brackets in strings: %v", err)
	}
	// A closing bracket inside a string does not hide real nesting.
	sneaky := "a = \"]]]]\"\nb = " + strings.Repeat("[", MaxDepth+1) + strings.Repeat("]", MaxDepth+1) + "\n"
	if err := CheckTOML([]byte(sneaky)); !errors.Is(err, ErrTooComplex) {
		t.Errorf("sneaky: got %v", err)
	}
}

func TestFormatYAMLTextKeepsComments(t *testing.T) {
	in := "# top\nb:   1  # one\na:\n    - x\n    - &y {k: v}\nc: *y\n"
	got, err := FormatYAMLText([]byte(in), 2)
	if err != nil {
		t.Fatal(err)
	}
	want := "# top\nb: 1 # one\na:\n  - x\n  - &y {k: v}\nc: *y\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if _, err := FormatYAMLText([]byte("a: 1\na: 2\n"), 2); err == nil {
		t.Error("a repeated key was formatted")
	}
}

func TestCompare(t *testing.T) {
	a := mustJSON(t, `{"a":1,"b":[1,2,3],"c":{"d":"x"},"e":1.0,"f":null,"it's":1}`)
	b := mustJSON(t, `{"c":{"d":"y"},"b":[1,2],"a":1,"e":1,"g":true,"f":0}`)
	var got []string
	for _, c := range Compare(a, b) {
		s := c.Kind + " " + c.Path
		if c.Old != nil {
			s += " " + compactJSON(c.Old)
		}
		if c.New != nil {
			s += " " + compactJSON(c.New)
		}
		got = append(got, s)
	}
	want := []string{
		"removed $['b'][2] 3",
		`changed $['c']['d'] "x" "y"`,
		"changed $['f'] null 0",
		`removed $['it\'s'] 1`,
		"added $['g'] true",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if c := Compare(a, a); len(c) != 0 {
		t.Errorf("same value: %v", c)
	}
}

func TestNumberKey(t *testing.T) {
	same := [][]string{
		{"1", "1.0", "1.000", "0.1e1", "10e-1", "1E0"},
		{"0", "-0", "0.0", "0e5"},
		{"-12.5", "-1.25e1", "-125e-1"},
		{"1e999999999", "10e999999998"},
	}
	for _, group := range same {
		k0, _ := numberKey(group[0])
		for _, s := range group[1:] {
			if k, ok := numberKey(s); !ok || k != k0 {
				t.Errorf("%s: %q, %s: %q", group[0], k0, s, k)
			}
		}
	}
	for _, pair := range [][2]string{{"1", "2"}, {"1", "-1"}, {"10", "1"}, {"0.1", "0.01"}} {
		x, _ := numberKey(pair[0])
		y, _ := numberKey(pair[1])
		if x == y {
			t.Errorf("%s and %s have one key", pair[0], pair[1])
		}
	}
}

func TestQueryJSON(t *testing.T) {
	v := mustJSON(t, `{"items":[{"name":"a","price":12.50,"tags":{"z":1,"a":2}},{"name":"b","price":5}]}`)
	for _, c := range []struct{ q, want string }{
		{"$.items[*].name", `$['items'][0]['name']="a" $['items'][1]['name']="b"`},
		{"$.items[?@.price < 10].name", `$['items'][1]['name']="b"`},
		{"$.items[0].price", `$['items'][0]['price']=12.50`},
		{"$.items[0].tags", `$['items'][0]['tags']={"z":1,"a":2}`},
		{"$.none", ``},
	} {
		m, err := QueryJSON(v, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.q, err)
		}
		var got []string
		for _, x := range m {
			got = append(got, x.Path+"="+compactJSON(x.Value))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: got %s, want %s", c.q, strings.Join(got, " "), c.want)
		}
	}
	if _, err := QueryJSON(v, "$["); !errors.Is(err, ErrQuery) {
		t.Errorf("bad query: %v", err)
	}
}

func TestShape(t *testing.T) {
	s := ShapeOf(mustJSON(t, `{"a":[1,"x",null],"b":{"c":true}}`))
	if s.Top != "object" || s.Depth != 2 || s.Length != 2 || strings.Join(s.Keys, ",") != "a,b" ||
		s.Objects != 2 || s.Arrays != 1 || s.Numbers != 1 || s.Strings != 1 || s.Nulls != 1 || s.Bools != 1 {
		t.Errorf("%+v", s)
	}
	if s := ShapeOf(mustJSON(t, `7`)); s.Top != "number" || s.Depth != 0 || s.Numbers != 1 {
		t.Errorf("%+v", s)
	}
}

func TestMock(t *testing.T) {
	schema := mustJSON(t, `{"type":"object","properties":{
		"id":{"type":"integer","minimum":10,"maximum":20},
		"price":{"type":"number","minimum":1.5,"maximum":2},
		"name":{"type":"string","minLength":3,"maxLength":3},
		"mail":{"type":"string","format":"email"},
		"uuid":{"format":"uuid"},
		"kind":{"enum":["a","b"]},
		"fixed":{"const":{"k":1}},
		"tags":{"type":"array","items":{"type":"boolean"},"minItems":2,"maxItems":2},
		"maybe":{"type":["null","string"],"maxLength":5}}}`)
	a, err := NewMocker(1).Make(schema)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewMocker(1).Make(schema)
	if compactJSON(a) != compactJSON(b) {
		t.Errorf("one seed gave two values:\n%s\n%s", compactJSON(a), compactJSON(b))
	}
	get := func(k string) *Value { return a.Vals[a.index[k]] }
	if strings.Join(a.Keys, ",") != "id,price,name,mail,uuid,kind,fixed,tags,maybe" {
		t.Errorf("keys %v", a.Keys)
	}
	id, _ := numberKey(get("id").Text)
	if get("id").Kind != Number || len(get("id").Text) != 2 || id == "" {
		t.Errorf("id %v", get("id"))
	}
	if len(get("name").Text) != 3 || !strings.HasSuffix(get("mail").Text, "@example.com") ||
		len(get("uuid").Text) != 36 || get("uuid").Text[14] != '4' || compactJSON(get("fixed")) != `{"k":1}` ||
		len(get("tags").Items) != 2 || get("maybe").Kind != String || len(get("maybe").Text) > 5 {
		t.Errorf("value %s", compactJSON(a))
	}
	if k := get("kind").Text; k != "a" && k != "b" {
		t.Errorf("enum %q", k)
	}
}

func TestMockRefusals(t *testing.T) {
	for in, want := range map[string]error{
		`{"$ref":"#/x"}`:                             ErrUnsupported,
		`{"allOf":[{}]}`:                             ErrUnsupported,
		`{"type":"thing"}`:                           ErrUnsupported,
		`{"type":"array","minItems":5000}`:           ErrTooComplex,
		`{"type":"string","minLength":20000}`:        ErrTooComplex,
		`{"type":"integer","minimum":5,"maximum":1}`: ErrUnsupported,
		`{"type":"array","minItems":1000,"items":{"type":"array","minItems":1000,"items":{"type":"array","minItems":1000}}}`: ErrTooComplex,
		`false`: ErrUnsupported,
		`3`:     ErrUnsupported,
	} {
		if _, err := NewMocker(1).Make(mustJSON(t, in)); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", in, err, want)
		}
	}
}
