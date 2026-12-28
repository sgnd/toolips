package timex

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := Zone(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestZone(t *testing.T) {
	for _, c := range []struct{ name, at, want string }{
		{"Asia/Jakarta", "2026-12-28T10:00:00Z", "2026-12-28T17:00:00+07:00"},
		{"utc", "2026-12-28T10:00:00Z", "2026-12-28T10:00:00Z"},
		{"+05:30", "2026-12-28T10:00:00Z", "2026-12-28T15:30:00+05:30"},
		{"-0800", "2026-12-28T10:00:00Z", "2026-12-28T02:00:00-08:00"},
		// Summer and winter of one zone.
		{"Europe/Berlin", "2026-07-01T10:00:00Z", "2026-07-01T12:00:00+02:00"},
		{"Europe/Berlin", "2026-01-01T10:00:00Z", "2026-01-01T11:00:00+01:00"},
	} {
		at, _ := time.Parse(time.RFC3339, c.at)
		if got := at.In(mustZone(t, c.name)).Format(time.RFC3339); got != c.want {
			t.Errorf("%s at %s: got %s, want %s", c.name, c.at, got, c.want)
		}
	}
	for _, bad := range []string{"Mars/Base", "+25:00", "../etc/passwd", strings.Repeat("a", 300)} {
		if _, err := Zone(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Zone(%q): %v, want ErrInvalid", bad, err)
		}
	}
}

func TestParse(t *testing.T) {
	utc := time.UTC
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, utc)
	for _, c := range []struct{ in, want string }{
		{"now", "2026-12-28T10:00:00Z"},
		{"1798452000", "2026-12-28T10:00:00Z"},        // seconds
		{"1798452000123", "2026-12-28T10:00:00.123Z"}, // milliseconds
		{"-86400", "1969-12-31T00:00:00Z"},
		{"2026-12-28T09:30:00+07:00", "2026-12-28T09:30:00+07:00"},
		{"2026-12-28 09:30", "2026-12-28T09:30:00Z"},
		{"2026-12-28", "2026-12-28T00:00:00Z"},
		{"Mon, 28 Dec 2026 09:30:00 +0700", "2026-12-28T09:30:00+07:00"},
	} {
		got, err := Parse(c.in, utc, now)
		if err != nil || got.Format(time.RFC3339Nano) != c.want {
			t.Errorf("Parse(%q) = %v, %v; want %s", c.in, got.Format(time.RFC3339Nano), err, c.want)
		}
	}
	// A time without an offset is read in the zone given.
	got, _ := Parse("2026-12-28 09:30", mustZone(t, "Asia/Jakarta"), now)
	if got.UTC().Format(time.RFC3339) != "2026-12-28T02:30:00Z" {
		t.Errorf("in Jakarta: %v", got)
	}
	for _, bad := range []string{"", "tomorrow", "2026-13-01", "99999999999999999999"} {
		if _, err := Parse(bad, utc, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q): %v, want ErrInvalid", bad, err)
		}
	}
}

func TestBetween(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	at := func(s string, loc *time.Location) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		a, b string
		loc  *time.Location
		want string
		mins float64
	}{
		// Daylight saving time starts in New York on 8 March 2026: one
		// calendar day of 23 hours, and in November one of 25.
		{"2026-03-07 12:00", "2026-03-08 12:00", ny, "1 day", 23 * 60},
		{"2026-10-31 12:00", "2026-11-01 12:00", ny, "1 day", 25 * 60},
		// Leap years.
		{"2024-02-28 00:00", "2024-03-01 00:00", time.UTC, "2 days", 48 * 60},
		{"2023-02-28 00:00", "2023-03-01 00:00", time.UTC, "1 day", 24 * 60},
		{"2026-01-01 00:00", "2026-12-28 10:05", time.UTC, "11 months, 27 days, 10 hours, 5 minutes", 8674*60 + 5},
		{"2026-01-31 00:00", "2026-03-03 00:00", time.UTC, "1 month", 31 * 24 * 60},
		{"2026-12-28 10:00", "2026-12-28 10:00", time.UTC, "0 seconds", 0},
		{"2026-03-08 12:00", "2026-03-07 12:00", ny, "minus 1 day", -23 * 60},
	} {
		a, b := at(c.a, c.loc), at(c.b, c.loc)
		got := Between(a, b, c.loc)
		if got.String() != c.want || b.Sub(a).Minutes() != c.mins {
			t.Errorf("%s to %s: %q and %v minutes; want %q and %v", c.a, c.b, got, b.Sub(a).Minutes(), c.want, c.mins)
		}
	}
}

func TestCronNext(t *testing.T) {
	utc := time.UTC
	ny := mustZone(t, "America/New_York")
	for _, c := range []struct {
		expr, since string
		loc         *time.Location
		n           int
		want        []string
	}{
		// 25 December 2026 is a Friday.
		{"0 9 * * mon-fri", "2026-12-25T10:00:00Z", utc, 3, []string{"2026-12-28T09:00:00Z", "2026-12-29T09:00:00Z", "2026-12-30T09:00:00Z"}},
		{"*/20 * * * *", "2026-12-28T10:05:00Z", utc, 3, []string{"2026-12-28T10:20:00Z", "2026-12-28T10:40:00Z", "2026-12-28T11:00:00Z"}},
		{"@monthly", "2026-12-28T00:00:00Z", utc, 2, []string{"2027-01-01T00:00:00Z", "2027-02-01T00:00:00Z"}},
		// The next 29 February.
		{"0 0 29 2 *", "2026-01-01T00:00:00Z", utc, 1, []string{"2028-02-29T00:00:00Z"}},
		// Day of the month or day of the week: 1 January 2027 is a Friday.
		{"0 0 1 * 5", "2026-12-31T12:00:00Z", utc, 2, []string{"2027-01-01T00:00:00Z", "2027-01-08T00:00:00Z"}},
		// 7 is Sunday too; 3 January 2027 is a Sunday.
		{"0 0 * * 7", "2026-12-31T12:00:00Z", utc, 1, []string{"2027-01-03T00:00:00Z"}},
		// 02:30 does not exist in New York on 8 March 2026: skipped.
		{"30 2 * * *", "2026-03-07T12:00:00-05:00", ny, 2, []string{"2026-03-09T02:30:00-04:00", "2026-03-10T02:30:00-04:00"}},
		{"0 0 30 2 *", "2026-01-01T00:00:00Z", utc, 1, nil},
	} {
		s, err := ParseCron(c.expr)
		if err != nil {
			t.Fatalf("%s: %v", c.expr, err)
		}
		since, _ := time.Parse(time.RFC3339, c.since)
		var got []string
		for _, r := range s.Next(since, c.loc, c.n) {
			got = append(got, r.Format(time.RFC3339))
		}
		if strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("%s after %s: %v, want %v", c.expr, c.since, got, c.want)
		}
	}
}

func TestCronDescribe(t *testing.T) {
	for expr, want := range map[string]string{
		"* * * * *":       "every minute",
		"*/15 * * * *":    "every 15 minutes",
		"5 * * * *":       "at minute 5 of every hour",
		"0 9 * * 1-5":     "at 09:00 on Monday to Friday",
		"0 0 1,15 * *":    "at 00:00 on day 1 and 15 of the month",
		"0 12 1 * 1":      "at 12:00 on day 1 of the month or on Monday",
		"@yearly":         "at 00:00 on day 1 of the month in January",
		"30 8-18/2 * * *": "at minute 30 past hour 8, 10, 12, 14, 16 and 18",
		"0 0 * jun-aug 0": "at 00:00 on Sunday in June to August",
	} {
		s, err := ParseCron(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if got := s.Describe(); got != want {
			t.Errorf("%s: %q, want %q", expr, got, want)
		}
	}
}

func TestCronMistakes(t *testing.T) {
	for _, bad := range []string{
		"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8",
		"*/0 * * * *", "5-1 * * * *", "a * * * *", "1- * * * *", "@reboot", "@often", "007 * * * *",
	} {
		if _, err := ParseCron(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseCron(%q): %v, want ErrInvalid", bad, err)
		}
	}
}

// A local time in a change of the clock: a skipped one is read with the
// offset before the change, a repeated one is the earlier instant, and
// both say so. Checked with Python zoneinfo (fold=0 for the repeated
// time; for the skipped one, 02:30 EST is 07:30 UTC).
func TestParseNoteAtClockChange(t *testing.T) {
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct{ in, zone, want, note string }{
		{"2026-03-08 02:30", "America/New_York", "2026-03-08T07:30:00Z", "does not exist"},
		{"2026-11-01 01:30", "America/New_York", "2026-11-01T05:30:00Z", "happens twice"},
		{"2026-03-29 02:30", "Europe/Berlin", "2026-03-29T01:30:00Z", "does not exist"},
		{"2026-10-25T02:30", "Europe/Berlin", "2026-10-25T00:30:00Z", "happens twice"},
		{"2026-07-01 12:00", "America/New_York", "2026-07-01T16:00:00Z", ""},
		{"2026-11-01T01:30:00-05:00", "America/New_York", "2026-11-01T06:30:00Z", ""}, // an offset decides
	} {
		got, note, err := ParseNote(c.in, mustZone(t, c.zone), now)
		if err != nil {
			t.Fatal(err)
		}
		if s := got.UTC().Format(time.RFC3339); s != c.want || (c.note == "") != (note == "") || !strings.Contains(note, c.note) {
			t.Errorf("%s in %s: %s, %q; want %s, %q", c.in, c.zone, s, note, c.want, c.note)
		}
	}
}

func TestCronHourArticle(t *testing.T) {
	_, err := ParseCron("0 24 * * *")
	if err == nil || !strings.Contains(err.Error(), "is not an hour") {
		t.Fatalf("got %v", err)
	}
	_, err = ParseCron("60 0 * * *")
	if err == nil || !strings.Contains(err.Error(), "is not a minute") {
		t.Fatalf("got %v", err)
	}
}
