package datax

import (
	"errors"
	"testing"
)

// The fuzz targets feed any bytes to each parser entry point. Each must
// answer a value or an error of its own kinds, never panic, and keep its
// promises: a value it accepts reads again after it writes it.

func wantKnownError(t *testing.T, err error) {
	t.Helper()
	var se *SyntaxError
	if err != nil && !errors.As(err, &se) && !errors.Is(err, ErrTooComplex) && !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrQuery) {
		t.Fatalf("unexpected error kind: %v", err)
	}
}

func FuzzXML(f *testing.F) {
	for _, s := range []string{
		`<a x="1"><b>t</b><!-- c --><?p i?></a>`,
		`<!DOCTYPE r [<!ENTITY x SYSTEM "file:///etc/passwd">]><r>&x;</r>`,
		`<a>mixed <b/> text &amp; &#x41;</a>`,
		`<n:a xmlns:n="u"><n:b/></n:a>`,
		"<a><b></a>",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		out, err := FormatXML(b, XMLStyle{Indent: 2})
		wantKnownError(t, err)
		_, err2 := ParseXML(b)
		if (err == nil) != (err2 == nil) {
			t.Fatalf("format and convert disagree: %v / %v", err, err2)
		}
		if err == nil {
			if err := CheckXML(out); err != nil {
				t.Fatalf("formatted XML does not read again: %v\n%s", err, out)
			}
		}
	})
}

func FuzzXMLQuery(f *testing.F) {
	for _, q := range []string{"//a/@x", "count(//b)", "/a/b[1]/text()", "//a[", "concat('a', 'b')"} {
		f.Add(q)
	}
	doc := []byte(`<a x="1"><b>t</b><b>u</b></a>`)
	f.Fuzz(func(t *testing.T, q string) {
		_, err := QueryXML(doc, q)
		wantKnownError(t, err)
	})
}

func FuzzTOML(f *testing.F) {
	for _, s := range []string{
		"a = 1\n[t]\nb = [1, [2]]\nc = {d = 'x'}\n",
		"when = 1979-05-27T07:32:00Z\nday = 1979-05-27\n",
		"s = \"\"\"\n]]]\n\"\"\"\n",
		"a = inf\n",
		"[[x]]\ny = 1\n[[x]]\ny = 2\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_, err := ParseTOML(b)
		wantKnownError(t, err)
		out, err := FormatTOML(b, 2)
		wantKnownError(t, err)
		if err == nil {
			if err := CheckTOML(out); err != nil {
				t.Fatalf("formatted TOML does not read again: %v\n%s", err, out)
			}
		}
	})
}

func FuzzYAMLFormat(f *testing.F) {
	for _, s := range []string{"a: 1 # c\nb: [1, 2]\n", "x: &a {k: v}\ny: *a\n", "a: [1\n", "- - - x\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		out, err := FormatYAMLText(b, 2)
		wantKnownError(t, err)
		if err == nil {
			if err := CheckYAML(out); err != nil {
				t.Fatalf("formatted YAML does not read again: %v\n%q\n%q", err, b, out)
			}
		}
	})
}

func FuzzJSONQuery(f *testing.F) {
	for _, q := range []string{"$.a[*]", "$..b", "$[?@.c > 1]", "$[", "$['x'][0:2]", "$[?length(@) == 2]"} {
		f.Add(q)
	}
	v, err := ParseJSON([]byte(`{"a":[1,{"b":2,"c":3}],"x":[[1,2],{"b":[]}]}`))
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, q string) {
		_, err := QueryJSON(v, q)
		wantKnownError(t, err)
	})
}

func FuzzJSONCreate(f *testing.F) {
	for _, s := range []string{
		`{"type":"object","properties":{"a":{"type":"integer","minimum":1,"maximum":3}}}`,
		`{"type":"array","items":{"format":"uuid"},"maxItems":3}`,
		`{"enum":[1,"a"]}`, `{"type":["null","number"]}`, `{"anyOf":[{"const":1}]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		schema, err := ParseJSON(b)
		if err != nil {
			return
		}
		v, err := NewMocker(1).Make(schema)
		wantKnownError(t, err)
		if err == nil {
			if _, err := ParseJSON(FormatJSON(v, Style{})); err != nil {
				t.Fatalf("made JSON does not read again: %v", err)
			}
		}
	})
}

func FuzzCompare(f *testing.F) {
	f.Add([]byte(`{"a":1,"b":[1,2]}`), []byte(`{"b":[1],"a":1.0,"c":null}`))
	f.Fuzz(func(t *testing.T, x, y []byte) {
		a, err := ParseJSON(x)
		if err != nil {
			return
		}
		b, err := ParseJSON(y)
		if err != nil {
			return
		}
		if c := Compare(a, a); len(c) != 0 {
			t.Fatalf("a value differs from itself: %v", c)
		}
		if (len(Compare(a, b)) == 0) != (len(Compare(b, a)) == 0) {
			t.Fatal("compare is not symmetric in sameness")
		}
	})
}
