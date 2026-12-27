package subx

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const srt = "\ufeff1\r\n00:00:01,000 --> 00:00:02,500\r\nHello\r\n<i>world</i>\r\n\r\n2\r\n00:01:00,000 --> 00:01:03,250\r\nSecond\r\n"

const vtt = `WEBVTT - a talk

NOTE written by hand

intro
00:01.000 --> 00:02.500 align:start
Hello
<i>world</i>

01:00:00.000 --> 01:00:03.250
Second
`

func TestParse(t *testing.T) {
	cues, err := Parse([]byte(srt), Detect([]byte(srt)))
	want := []Cue{
		{Start: time.Second, End: 2500 * time.Millisecond, Text: "Hello\n<i>world</i>"},
		{Start: time.Minute, End: time.Minute + 3250*time.Millisecond, Text: "Second"},
	}
	if err != nil || len(cues) != 2 || cues[0] != want[0] || cues[1] != want[1] {
		t.Fatalf("srt: %+v, %v", cues, err)
	}
	cues, err = Parse([]byte(vtt), Detect([]byte(vtt)))
	if err != nil || len(cues) != 2 ||
		cues[0] != (Cue{Start: time.Second, End: 2500 * time.Millisecond, ID: "intro", Settings: "align:start", Text: "Hello\n<i>world</i>"}) ||
		cues[1] != (Cue{Start: time.Hour, End: time.Hour + 3250*time.Millisecond, Text: "Second"}) {
		t.Fatalf("vtt: %+v, %v", cues, err)
	}
}

func TestWrite(t *testing.T) {
	cues, _ := Parse([]byte(vtt), "vtt")
	if got := string(Write(cues, "srt")); got != "1\n00:00:01,000 --> 00:00:02,500\nHello\n<i>world</i>\n\n2\n01:00:00,000 --> 01:00:03,250\nSecond\n" {
		t.Errorf("srt:\n%s", got)
	}
	if got := string(Write(cues, "vtt")); got != "WEBVTT\n\nintro\n00:00:01.000 --> 00:00:02.500 align:start\nHello\n<i>world</i>\n\n01:00:00.000 --> 01:00:03.250\nSecond\n" {
		t.Errorf("vtt:\n%s", got)
	}
}

func TestEdit(t *testing.T) {
	cues := []Cue{{Start: 0, End: time.Second}, {Start: time.Second, End: 3 * time.Second}, {Start: 10 * time.Second, End: 12 * time.Second}}
	got, dropped, err := Edit(cues, -2*time.Second, 1)
	if err != nil || dropped != 1 || len(got) != 2 || got[0].Start != 0 || got[0].End != time.Second || got[1].Start != 8*time.Second {
		t.Errorf("shift: %+v, %d, %v", got, dropped, err)
	}
	// 25/23.976 makes 23.976 s of a cue last 25 s, rounded to the
	// millisecond.
	got, _, _ = Edit([]Cue{{Start: 23976 * time.Millisecond, End: 47952 * time.Millisecond}}, time.Second, 25/23.976)
	if got[0].Start != 26*time.Second || got[0].End != 51*time.Second {
		t.Errorf("stretch: %+v", got)
	}
	if _, _, err := Edit([]Cue{{Start: 0, End: 998 * time.Hour}}, 2*time.Hour, 1); err == nil {
		t.Error("a cue past 999 hours was taken")
	}
}

func TestMistakes(t *testing.T) {
	for _, c := range []struct{ in, format string }{
		{"1\n00:00:01,000 -> 00:00:02,000\nx\n", "srt"},
		{"1\n00:00:02,000 --> 00:00:01,000\nx\n", "srt"},
		{"1\n00:00:61,000 --> 00:01:01,000\nx\n", "srt"},
		{"1\n00:00:01 --> 00:00:02\nx\n", "srt"},
		{"hello\n", "srt"},
		{"WEBVTTX\n\n00:01.000 --> 00:02.000\nx\n", "vtt"},
		{"no header\n", "vtt"},
		{"\xff\xfe", "srt"},
	} {
		var se *SyntaxError
		if _, err := Parse([]byte(c.in), c.format); !errors.As(err, &se) {
			t.Errorf("%q: %v, want a SyntaxError", c.in, err)
		}
	}
	many := strings.Repeat("00:00:01,000 --> 00:00:02,000\nx\n\n", MaxCues+1)
	if _, err := Parse([]byte(many), "srt"); !errors.Is(err, ErrTooMany) {
		t.Errorf("too many cues: %v", err)
	}
}
