package textx

import (
	"crypto/rand"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// --- edit ---

// EditOptions are the changes of Edit. They apply in this order: Replace,
// Trim, Unique, Sort.
type EditOptions struct {
	Replace *regexp.Regexp // replace every match with With
	With    string         // the replacement; $1 and ${name} name groups
	Trim    bool           // tidy the spaces of each line and the blank lines
	Unique  bool           // keep the first of lines that repeat
	Sort    bool           // sort the lines by their bytes
}

// EditResult counts what Edit did.
type EditResult struct {
	Text          string
	LinesIn       int
	LinesOut      int
	ReplacedCount int
}

var spaces = regexp.MustCompile(`[ \t]+`)

// Edit changes s line by line. A line ends at "\n"; a final line break
// stays.
func Edit(s string, o EditOptions) EditResult {
	r := EditResult{LinesIn: len(Lines(s))}
	if o.Replace != nil {
		r.ReplacedCount = len(o.Replace.FindAllStringIndex(s, -1))
		s = o.Replace.ReplaceAllString(s, o.With)
	}
	end := strings.HasSuffix(s, "\n")
	lines := Lines(s)
	if o.Trim {
		var kept []string
		blank := true // drop blank lines at the start, and runs of them
		for _, l := range lines {
			l = strings.TrimSpace(spaces.ReplaceAllString(strings.TrimSuffix(l, "\r"), " "))
			if l == "" && blank {
				continue
			}
			blank = l == ""
			kept = append(kept, l)
		}
		for len(kept) > 0 && kept[len(kept)-1] == "" {
			kept = kept[:len(kept)-1]
		}
		lines = kept
	}
	if o.Unique {
		seen := map[string]bool{}
		var kept []string
		for _, l := range lines {
			if !seen[l] {
				seen[l] = true
				kept = append(kept, l)
			}
		}
		lines = kept
	}
	if o.Sort {
		slices.Sort(lines)
	}
	r.LinesOut = len(lines)
	r.Text = strings.Join(lines, "\n")
	if end && len(lines) > 0 {
		r.Text += "\n"
	}
	return r
}

// Lines splits s at "\n"; a final line break makes no empty last line.
func Lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// --- query ---

// Match is one match of a regular expression: where it starts (line and
// column from 1, the column in characters), its text and its groups.
type Match struct {
	Line   int      `json:"line"`
	Column int      `json:"column"`
	Text   string   `json:"text"`
	Groups []string `json:"groups,omitempty"`
}

// Query finds the matches of re in s, at most limit (0 is no limit). It
// says whether matches were left out.
func Query(re *regexp.Regexp, s string, limit int) ([]Match, bool) {
	n := -1
	if limit > 0 {
		n = limit + 1
	}
	idx := re.FindAllStringSubmatchIndex(s, n)
	cut := limit > 0 && len(idx) > limit
	if cut {
		idx = idx[:limit]
	}
	matches := make([]Match, 0, len(idx))
	line, lineStart, pos := 1, 0, 0
	for _, m := range idx {
		// Count the line breaks between the last match and this one.
		for pos < m[0] {
			if s[pos] == '\n' {
				line++
				lineStart = pos + 1
			}
			pos++
		}
		mt := Match{Line: line, Column: utf8.RuneCountInString(s[lineStart:m[0]]) + 1, Text: s[m[0]:m[1]]}
		for g := 1; g < len(m)/2; g++ {
			if m[2*g] < 0 {
				mt.Groups = append(mt.Groups, "")
			} else {
				mt.Groups = append(mt.Groups, s[m[2*g]:m[2*g+1]])
			}
		}
		matches = append(matches, mt)
	}
	return matches, cut
}

// --- split ---

// Split modes.
const (
	SplitLines    = "lines"
	SplitBytes    = "bytes"
	SplitTokens   = "tokens"
	SplitHeadings = "headings"
)

// CharsPerToken is the estimate of a token: four characters, as a rough
// rule for English text. A tokenizer of a model would count differently.
const CharsPerToken = 4

// ErrTooManyParts is a split that would make more parts than allowed.
var ErrTooManyParts = errors.New("too many parts")

// Split cuts s into parts that, joined, are s again, and stops with
// ErrTooManyParts past maxParts. lines: n lines each.
// bytes: at most n bytes each, cut after the last line break that fits, or
// else at a character. tokens: at most n×4 characters each, cut the same
// way. headings: a new part before each Markdown heading (# to ######)
// outside a fenced code block; n is not used.
func Split(s, mode string, n, maxParts int) ([]string, error) {
	var parts []string
	switch {
	case s == "":
	case mode == SplitLines:
		parts = splitLines(s, n, maxParts)
	case mode == SplitHeadings:
		parts = splitHeadings(s, maxParts)
	case mode == SplitTokens:
		parts = splitSize(s, n*CharsPerToken, true, maxParts)
	default:
		parts = splitSize(s, n, false, maxParts)
	}
	if len(parts) > maxParts {
		return nil, ErrTooManyParts
	}
	return parts, nil
}

func splitLines(s string, n, maxParts int) []string {
	var parts []string
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i := 0; i < len(lines) && len(parts) <= maxParts; i += n {
		parts = append(parts, strings.Join(lines[i:min(i+n, len(lines))], ""))
	}
	return parts
}

// splitSize cuts s into parts of at most size bytes (or characters).
func splitSize(s string, size int, chars bool, maxParts int) []string {
	var parts []string
	for s != "" && len(parts) <= maxParts {
		// end is the byte offset of the most s may give to this part.
		end := len(s)
		if chars {
			end = 0
			for i := 0; i < size && end < len(s); i++ {
				_, w := utf8.DecodeRuneInString(s[end:])
				end += w
			}
		} else if end > size {
			end = size
			for end > 0 && !utf8.RuneStart(s[end]) {
				end--
			}
		}
		if end < len(s) {
			if nl := strings.LastIndexByte(s[:end], '\n'); nl >= 0 {
				end = nl + 1
			}
		}
		if end == 0 { // one character larger than the size
			_, end = utf8.DecodeRuneInString(s)
		}
		parts = append(parts, s[:end])
		s = s[end:]
	}
	return parts
}

var heading = regexp.MustCompile(`^#{1,6}([ \t]|$)`)

func splitHeadings(s string, maxParts int) []string {
	var parts []string
	start, fence := 0, ""
	for pos := 0; pos < len(s); {
		end := strings.IndexByte(s[pos:], '\n')
		if end < 0 {
			end = len(s)
		} else {
			end += pos + 1
		}
		line := strings.TrimRight(s[pos:end], "\r\n")
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
		case strings.HasPrefix(trimmed, "```"):
			fence = "```"
		case strings.HasPrefix(trimmed, "~~~"):
			fence = "~~~"
		case len(line)-len(trimmed) < 4 && heading.MatchString(trimmed) && pos > start:
			parts = append(parts, s[start:pos])
			start = pos
		}
		pos = end
		if len(parts) > maxParts {
			return parts
		}
	}
	return append(parts, s[start:])
}

// --- create ---

// loremWords are the words of the classic placeholder text, in order.
var loremWords = strings.Fields(`lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod
tempor incididunt ut labore et dolore magna aliqua ut enim ad minim veniam quis nostrud
exercitation ullamco laboris nisi ut aliquip ex ea commodo consequat duis aute irure dolor in
reprehenderit in voluptate velit esse cillum dolore eu fugiat nulla pariatur excepteur sint
occaecat cupidatat non proident sunt in culpa qui officia deserunt mollit anim id est laborum`)

// Lorem makes n words of placeholder text: the classic passage from its
// start, again from the start when it runs out, in sentences of up to
// eight words. The same n gives the same text.
func Lorem(n int) string {
	var b strings.Builder
	inSentence := 0
	for i := 0; i < n; i++ {
		w := loremWords[i%len(loremWords)]
		if inSentence == 0 {
			if i > 0 {
				b.WriteString(" ")
			}
			w = strings.ToUpper(w[:1]) + w[1:]
		} else {
			b.WriteString(" ")
		}
		b.WriteString(w)
		inSentence++
		if inSentence == 8 || i == n-1 {
			b.WriteString(".")
			inSentence = 0
		}
	}
	return b.String()
}

// crockford is the alphabet of a ULID.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ErrRandom is a failure of the random source.
var ErrRandom = errors.New("the random source failed")

// ULID makes a ULID: 48 bits of the time in milliseconds, then 80 random
// bits from r (crypto/rand when nil), as 26 characters of Crockford's
// base32. ULIDs of different milliseconds sort by time.
func ULID(t time.Time, r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	var b [16]byte
	ms := uint64(t.UnixMilli())
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (40 - 8*i))
	}
	if _, err := io.ReadFull(r, b[6:]); err != nil {
		return "", ErrRandom
	}
	// 128 bits as 26 characters of 5 bits: the first holds the top 3.
	var out [26]byte
	hi := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 | uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
	lo := uint64(b[8])<<56 | uint64(b[9])<<48 | uint64(b[10])<<40 | uint64(b[11])<<32 | uint64(b[12])<<24 | uint64(b[13])<<16 | uint64(b[14])<<8 | uint64(b[15])
	for i := 25; i >= 0; i-- {
		out[i] = crockford[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(out[:]), nil
}
