package timex

import (
	"errors"
	"testing"
	"time"
)

// FuzzCron feeds any text to the schedule reader. It answers a schedule or
// ErrInvalid, never a panic; a schedule it takes has words, and its runs
// come in order after the start, each on a minute the schedule allows.
func FuzzCron(f *testing.F) {
	for _, s := range []string{"* * * * *", "*/15 9-17 * * mon-fri", "0 0 29 2 *", "@daily", "5,10-20/3 * 1 jan,jul sun", "0 0 30 2 *", "* * * * 7"} {
		f.Add(s)
	}
	since := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, expr string) {
		s, err := ParseCron(expr)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("unexpected error kind: %v", err)
			}
			return
		}
		if s.Describe() == "" {
			t.Fatalf("%q: no words", expr)
		}
		last := since
		for _, r := range s.Next(since, time.UTC, 3) {
			if !r.After(last) || r.Second() != 0 || !has(s.minute, r.Minute()) || !has(s.hour, r.Hour()) || !s.dayMatches(r) {
				t.Fatalf("%q: run %v after %v does not fit", expr, r, last)
			}
			last = r
		}
	})
}
