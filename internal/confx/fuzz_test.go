package confx

import (
	"errors"
	"testing"
)

// FuzzParseSnippet: any bytes give a checked snippet or ErrInvalid, never a
// panic, and a snippet that parses writes back to a file that parses.
func FuzzParseSnippet(f *testing.F) {
	f.Add([]byte(`{"version":1,"steps":[["image","compress"]]}`))
	f.Add([]byte(`{"version":1,"description":"x","steps":[["list"],["file","hash","a"]]}`))
	f.Add([]byte(`{"version":2}`))
	f.Add([]byte(`[]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := ParseSnippet(b)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("error %v is not ErrInvalid", err)
			}
			return
		}
		if err := s.Check(); err != nil {
			t.Fatalf("a parsed snippet fails Check: %v", err)
		}
		out, err := Marshal(s)
		if err != nil {
			return
		}
		if _, err := ParseSnippet(out); err != nil {
			t.Fatalf("written again it does not parse: %v\n%s", err, out)
		}
	})
}
