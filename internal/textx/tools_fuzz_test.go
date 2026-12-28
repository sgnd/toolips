package textx

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzSplit cuts any text every way: the parts joined are the text again,
// none is empty, and a size split keeps each part within its size unless
// one character is larger.
func FuzzSplit(f *testing.F) {
	f.Add("intro\n# A\ntext\n```\n# x\n```\n## B\n", 3)
	f.Add("ééé\nabc", 2)
	f.Fuzz(func(t *testing.T, s string, n int) {
		if n < 1 || n > 64 {
			return
		}
		for _, mode := range []string{SplitLines, SplitBytes, SplitTokens, SplitHeadings} {
			parts, err := Split(s, mode, n, 1<<20)
			if err != nil {
				t.Fatalf("%s: %v", mode, err)
			}
			if strings.Join(parts, "") != s {
				t.Fatalf("%s %d: the parts of %q join to something else: %q", mode, n, s, parts)
			}
			for _, p := range parts {
				if p == "" {
					t.Fatalf("%s %d: an empty part of %q", mode, n, s)
				}
				if mode == SplitBytes && len(p) > n && utf8.RuneCountInString(p) > 1 {
					t.Fatalf("bytes %d: part %q is too long", n, p)
				}
			}
		}
	})
}
