package textx

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestEdit(t *testing.T) {
	for _, c := range []struct {
		name, in string
		o        EditOptions
		want     string
	}{
		{"sort", "b\na\nB\n", EditOptions{Sort: true}, "B\na\nb\n"},
		{"unique keeps the first", "x\ny\nx\n", EditOptions{Unique: true}, "x\ny\n"},
		{"trim", "\n\n  a   b \t c  \n\n\n d\n\n", EditOptions{Trim: true}, "a b c\n\nd\n"},
		{"no final line break stays none", "b\na", EditOptions{Sort: true}, "a\nb"},
		{"replace with groups", "2026-12-28\n", EditOptions{Replace: regexp.MustCompile(`(\d+)-(\d+)-(\d+)`), With: "$3.$2.$1"}, "28.12.2026\n"},
		// Replace runs first, so its result is sorted and made unique.
		{"order", "b1\na2\nb3\n", EditOptions{Replace: regexp.MustCompile(`\d`), Unique: true, Sort: true}, "a\nb\n"},
	} {
		if got := Edit(c.in, c.o); got.Text != c.want {
			t.Errorf("%s: %q, want %q", c.name, got.Text, c.want)
		}
	}
	r := Edit("a1\nb2\na1\n", EditOptions{Replace: regexp.MustCompile(`\d`), With: "#", Unique: true})
	if r.LinesIn != 3 || r.LinesOut != 2 || r.ReplacedCount != 3 {
		t.Errorf("counts: %+v", r)
	}
}

func TestQuery(t *testing.T) {
	re := regexp.MustCompile(`(\w+)@(example)?\.com`)
	got, cut := Query(re, "a\nmail: ä bob@example.com, x@.com\n", 0)
	if cut || len(got) != 2 ||
		got[0].Line != 2 || got[0].Column != 9 || got[0].Text != "bob@example.com" || strings.Join(got[0].Groups, ",") != "bob,example" ||
		got[1].Line != 2 || got[1].Column != 26 || strings.Join(got[1].Groups, ",") != "x," {
		t.Errorf("%+v", got)
	}
	got, cut = Query(regexp.MustCompile(`a`), "aaaa", 3)
	if !cut || len(got) != 3 {
		t.Errorf("limit: %d, %v", len(got), cut)
	}
}

func TestSplit(t *testing.T) {
	join := func(p []string) string { return strings.Join(p, "") }
	for _, c := range []struct {
		name, in, mode string
		n              int
		want           []string
	}{
		{"lines", "1\n2\n3\n4\n5", SplitLines, 2, []string{"1\n2\n", "3\n4\n", "5"}},
		{"bytes at a line break", "aaa\nbbb\nccc\n", SplitBytes, 9, []string{"aaa\nbbb\n", "ccc\n"}},
		{"bytes inside a long line", "abcdefgh", SplitBytes, 3, []string{"abc", "def", "gh"}},
		{"bytes never inside a character", "ééé", SplitBytes, 3, []string{"é", "é", "é"}},
		{"tokens of 4 characters", "ééééé", SplitTokens, 1, []string{"éééé", "é"}},
		{"headings", "intro\n# A\ntext\n```\n# not a heading\n```\n## B\n", SplitHeadings, 0, []string{"intro\n", "# A\ntext\n```\n# not a heading\n```\n", "## B\n"}},
		{"heading first", "# A\nx\n", SplitHeadings, 0, []string{"# A\nx\n"}},
		{"empty", "", SplitLines, 1, nil},
	} {
		got, err := Split(c.in, c.mode, c.n, 100)
		if err != nil || strings.Join(got, "|") != strings.Join(c.want, "|") || join(got) != c.in {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if _, err := Split(strings.Repeat("a\n", 20), SplitLines, 1, 10); err != ErrTooManyParts {
		t.Errorf("too many parts: %v", err)
	}
}

func TestLorem(t *testing.T) {
	if got := Lorem(10); got != "Lorem ipsum dolor sit amet consectetur adipiscing elit. Sed do." {
		t.Errorf("%q", got)
	}
	if got := Lorem(1); got != "Lorem." {
		t.Errorf("%q", got)
	}
}

func TestULID(t *testing.T) {
	// The example of the ULID specification: time 1469918176385 ms.
	at := time.UnixMilli(1469918176385)
	id, err := ULID(at, bytes.NewReader(make([]byte, 10)))
	if err != nil || id != "01ARYZ6S410000000000000000" {
		t.Errorf("%s, %v", id, err)
	}
	id, _ = ULID(at, bytes.NewReader(bytes.Repeat([]byte{0xff}, 10)))
	if id != "01ARYZ6S41ZZZZZZZZZZZZZZZZ" {
		t.Errorf("all ones: %s", id)
	}
	a, _ := ULID(at, nil)
	b, _ := ULID(at.Add(time.Millisecond), nil)
	if len(a) != 26 || a >= b {
		t.Errorf("not in time order: %s %s", a, b)
	}
	if _, err := ULID(at, bytes.NewReader(nil)); err != ErrRandom {
		t.Errorf("short random source: %v", err)
	}
}
