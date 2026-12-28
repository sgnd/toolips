// Package subx reads and writes subtitle files: SubRip (.srt) and WebVTT
// (.vtt). Both are plain text; no video is read. Standard library only.
package subx

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Formats are the formats this package reads and writes.
var Formats = []string{"srt", "vtt"}

// MaxCues is the most cues a file may hold.
const MaxCues = 100000

// maxTime is the latest time a cue may have: 999 hours.
const maxTime = 999 * time.Hour

// SyntaxError is input that is not a subtitle file of its format. Line
// starts at 1.
type SyntaxError struct {
	Line int
	Msg  string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// ErrTooMany is a file with more than MaxCues cues.
var ErrTooMany = errors.New("the file holds more than 100000 cues")

// Cue is one subtitle: the time it shows, the time it goes, and its text
// (lines joined by "\n"). ID and Settings are WebVTT's cue identifier and
// cue settings (position, alignment); SubRip has neither.
type Cue struct {
	Start    time.Duration
	End      time.Duration
	ID       string
	Settings string
	Text     string
}

// Detect names the format of b: "vtt" when it starts with WEBVTT, else
// "srt".
func Detect(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(b, []byte("WEBVTT")) {
		return "vtt"
	}
	return "srt"
}

// Parse reads b in format. Line ends may be \n, \r\n or \r; a byte order
// mark at the start is skipped. The input must be UTF-8.
func Parse(b []byte, format string) ([]Cue, error) {
	if !utf8.Valid(b) {
		return nil, &SyntaxError{Line: 1, Msg: "the file is not UTF-8 text"}
	}
	s := strings.TrimPrefix(string(b), "\ufeff")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(s, "\n")
	if format == "vtt" {
		return parseVTT(lines)
	}
	return parseSRT(lines)
}

// block is a run of lines that are not blank, and the number of its first
// line.
type block struct {
	line  int
	lines []string
}

func blocks(lines []string, from int) []block {
	var bs []block
	var cur *block
	for i := from; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			cur = nil
			continue
		}
		if cur == nil {
			bs = append(bs, block{line: i + 1})
			cur = &bs[len(bs)-1]
		}
		cur.lines = append(cur.lines, lines[i])
	}
	return bs
}

func parseSRT(lines []string) ([]Cue, error) {
	var cues []Cue
	for _, b := range blocks(lines, 0) {
		at := 0
		if !strings.Contains(b.lines[0], "-->") {
			if _, err := strconv.Atoi(strings.TrimSpace(b.lines[0])); err != nil || len(b.lines) < 2 {
				return nil, &SyntaxError{Line: b.line, Msg: "a cue starts with its number, then the times start --> end"}
			}
			at = 1
		}
		// Text after the end time (old players' coordinates) is dropped.
		start, end, _, err := parseTiming(b.lines[at], false)
		if err != nil {
			return nil, &SyntaxError{Line: b.line + at, Msg: err.Error()}
		}
		if len(cues) == MaxCues {
			return nil, ErrTooMany
		}
		cues = append(cues, Cue{Start: start, End: end, Text: strings.Join(b.lines[at+1:], "\n")})
	}
	return cues, nil
}

func parseVTT(lines []string) ([]Cue, error) {
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "WEBVTT") || (len(lines[0]) > 6 && lines[0][6] != ' ' && lines[0][6] != '\t') {
		return nil, &SyntaxError{Line: 1, Msg: "a WebVTT file starts with the line WEBVTT"}
	}
	// The header runs to the first blank line.
	from := 1
	for from < len(lines) && strings.TrimSpace(lines[from]) != "" {
		from++
	}
	var cues []Cue
	for _, b := range blocks(lines, from) {
		first := b.lines[0]
		if first == "NOTE" || strings.HasPrefix(first, "NOTE ") || strings.HasPrefix(first, "NOTE\t") ||
			first == "STYLE" || first == "REGION" {
			continue
		}
		at, id := 0, ""
		if !strings.Contains(first, "-->") {
			if len(b.lines) < 2 {
				return nil, &SyntaxError{Line: b.line, Msg: "a cue has the times start --> end"}
			}
			at, id = 1, first
		}
		start, end, settings, err := parseTiming(b.lines[at], true)
		if err != nil {
			return nil, &SyntaxError{Line: b.line + at, Msg: err.Error()}
		}
		if len(cues) == MaxCues {
			return nil, ErrTooMany
		}
		cues = append(cues, Cue{Start: start, End: end, ID: id, Settings: settings, Text: strings.Join(b.lines[at+1:], "\n")})
	}
	return cues, nil
}

// parseTiming reads "start --> end [settings]".
func parseTiming(line string, vtt bool) (start, end time.Duration, settings string, err error) {
	a, rest, ok := strings.Cut(line, "-->")
	if !ok {
		return 0, 0, "", errors.New("the times must be start --> end")
	}
	rest = strings.TrimSpace(rest)
	b, settings, _ := strings.Cut(rest, " ")
	if start, err = parseTime(strings.TrimSpace(a), vtt); err != nil {
		return
	}
	if end, err = parseTime(b, vtt); err != nil {
		return
	}
	if end < start {
		return 0, 0, "", errors.New("the cue ends before it starts")
	}
	return start, end, strings.TrimSpace(settings), nil
}

// parseTime reads hh:mm:ss,mmm (SubRip; "." is taken too) or [hh:]mm:ss.mmm
// (WebVTT).
func parseTime(s string, vtt bool) (time.Duration, error) {
	bad := fmt.Errorf("%q is not a time: write hh:mm:ss,mmm", s)
	if vtt {
		bad = fmt.Errorf("%q is not a time: write hh:mm:ss.mmm", s)
	}
	clock, frac, ok := strings.Cut(strings.Replace(s, ",", ".", 1), ".")
	if !ok || len(frac) != 3 || !digits(frac) {
		return 0, bad
	}
	parts := strings.Split(clock, ":")
	if len(parts) == 2 && vtt {
		parts = append([]string{"0"}, parts...)
	}
	if len(parts) != 3 || len(parts[1]) != 2 || len(parts[2]) != 2 || len(parts[0]) == 0 || len(parts[0]) > 3 {
		return 0, bad
	}
	var n [3]int
	for i, p := range parts {
		if !digits(p) {
			return 0, bad
		}
		n[i], _ = strconv.Atoi(p)
	}
	if n[1] > 59 || n[2] > 59 {
		return 0, bad
	}
	ms, _ := strconv.Atoi(frac)
	return time.Duration(n[0])*time.Hour + time.Duration(n[1])*time.Minute + time.Duration(n[2])*time.Second + time.Duration(ms)*time.Millisecond, nil
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// Write writes cues in format. SubRip numbers the cues from 1; WebVTT
// keeps their identifiers and settings. A cue's text is written as it is,
// except that a blank line inside it, which would end the cue, is dropped.
func Write(cues []Cue, format string) []byte {
	var b strings.Builder
	if format == "vtt" {
		b.WriteString("WEBVTT\n")
	}
	for i, c := range cues {
		if format == "vtt" {
			b.WriteString("\n")
			if c.ID != "" {
				b.WriteString(c.ID + "\n")
			}
			b.WriteString(clock(c.Start, '.') + " --> " + clock(c.End, '.'))
			if c.Settings != "" {
				b.WriteString(" " + c.Settings)
			}
			b.WriteString("\n")
		} else {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString(strconv.Itoa(i+1) + "\n" + clock(c.Start, ',') + " --> " + clock(c.End, ',') + "\n")
		}
		for _, l := range strings.Split(c.Text, "\n") {
			if strings.TrimSpace(l) != "" {
				b.WriteString(l + "\n")
			}
		}
	}
	return []byte(b.String())
}

func clock(d time.Duration, sep byte) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d%c%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}

// Edit moves every cue by shift after it scales its times by stretch (1
// keeps them). A cue that would end at or before 0 is dropped; one that
// would start before 0 starts at 0. It returns the cues kept and how many
// were dropped. A time past 999 hours is an error.
func Edit(cues []Cue, shift time.Duration, stretch float64) ([]Cue, int, error) {
	var kept []Cue
	dropped := 0
	move := func(d time.Duration) (time.Duration, error) {
		f := float64(d)*stretch + float64(shift)
		if f > float64(maxTime) {
			return 0, errors.New("a cue would end past 999 hours")
		}
		return time.Duration(f).Round(time.Millisecond), nil
	}
	for _, c := range cues {
		s, err := move(c.Start)
		if err != nil {
			return nil, 0, err
		}
		e, err := move(c.End)
		if err != nil {
			return nil, 0, err
		}
		if e <= 0 {
			dropped++
			continue
		}
		c.Start, c.End = max(s, 0), e
		kept = append(kept, c)
	}
	return kept, dropped, nil
}
