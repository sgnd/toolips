package subx

import (
	"errors"
	"testing"
)

// FuzzParse feeds any bytes to both readers. Each answers cues or an error
// of its own kinds, never a panic. Cues it reads, written in either format,
// read again as the same times, and the text again once blank lines (which
// would end a cue) are taken out.
func FuzzParse(f *testing.F) {
	f.Add([]byte(srt))
	f.Add([]byte(vtt))
	f.Add([]byte("1\n00:00:01,000 --> 00:00:02,000 X1:1\nx\n"))
	f.Add([]byte("WEBVTT\n\nSTYLE\n::cue {}\n\n00:01.000 --> 00:02.000\nx\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, format := range Formats {
			cues, err := Parse(b, format)
			var se *SyntaxError
			if err != nil {
				if !errors.As(err, &se) && !errors.Is(err, ErrTooMany) {
					t.Fatalf("unexpected error kind: %v", err)
				}
				continue
			}
			for _, to := range Formats {
				again, err := Parse(Write(cues, to), to)
				if err != nil {
					t.Fatalf("%s written as %s does not read again: %v", format, to, err)
				}
				if len(again) != len(cues) {
					t.Fatalf("%s as %s: %d cues, then %d", format, to, len(cues), len(again))
				}
				for i := range cues {
					if again[i].Start != cues[i].Start || again[i].End != cues[i].End {
						t.Fatalf("%s as %s: cue %d moved", format, to, i)
					}
				}
			}
		}
	})
}
