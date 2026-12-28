package filex

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"note.txt":          "note.txt",
		"../escape.txt":     "escape.txt",
		"../../etc/passwd":  "passwd",
		`..\..\x.exe`:       "x.exe",
		`C:\Windows\x.dll`:  "x.dll",
		"/abs/path.pdf":     "path.pdf",
		"..":                "attachment",
		".":                 "attachment",
		"":                  "attachment",
		"...":               "attachment",
		"dir/":              "dir",
		"a:b?c*.txt":        "a_b_c_.txt",
		"bell\x07\x00.txt":  "bell__.txt",
		"trailing. ":        "trailing",
		"日本語.txt":           "日本語.txt",
		"<script>.html":     "_script_.html",
		"x\u202egnp.exe":    "x\u202egnp.exe",
		"a/b/../../../c.sh": "c.sh",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUniqueName(t *testing.T) {
	taken := map[string]bool{}
	var got []string
	for _, n := range []string{"a.txt", "A.txt", "a.txt", "b", "b", ".env", ".env"} {
		got = append(got, UniqueName(n, taken))
	}
	want := []string{"a.txt", "A (2).txt", "a (3).txt", "b", "b (2)", ".env", ".env (2)"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Any name gives a name that stays in its folder: one part, not . or ..,
// no control character, and the same name again when cleaned twice.
func FuzzSafeName(f *testing.F) {
	for _, s := range []string{"", "..", "../x", `..\x`, "a/b", "C:x", "\x00", " .", "x\u202e"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := SafeName(s)
		if n == "" || n == "." || n == ".." || strings.ContainsAny(n, `/\:`) || n != SafeName(n) {
			t.Fatalf("SafeName(%q) = %q", s, n)
		}
		for _, r := range n {
			if r < 0x20 || r == 0x7f {
				t.Fatalf("SafeName(%q) = %q holds a control character", s, n)
			}
		}
		if filepath.Base(n) != n {
			t.Fatalf("SafeName(%q) = %q is not one part of a path here", s, n)
		}
	})
}
