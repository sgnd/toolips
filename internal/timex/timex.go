// Package timex reads times and time zones, counts the calendar
// difference between two times, and reads cron schedules. Standard library
// only; the time zone database is built in (time/tzdata), so a zone reads
// the same on every system.
package timex

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the zones of the IANA database, built into the binary
)

// ErrInvalid is a time, zone or schedule that cannot be read. The message
// says which and why; it is a usage mistake.
var ErrInvalid = errors.New("invalid")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// maxInput is the longest time, zone or schedule text read.
const maxInput = 256

var offsetZone = regexp.MustCompile(`^([+-])(\d{2}):?(\d{2})$`)

// Zone reads a time zone: "local", "UTC" (or "Z"), an IANA name such as
// Asia/Jakarta, or an offset such as +07:00.
func Zone(name string) (*time.Location, error) {
	switch {
	case len(name) > maxInput:
		return nil, invalid("the zone is longer than %d characters", maxInput)
	case name == "" || strings.EqualFold(name, "local"):
		return time.Local, nil
	case strings.EqualFold(name, "utc") || name == "Z":
		return time.UTC, nil
	}
	if m := offsetZone.FindStringSubmatch(name); m != nil {
		h, _ := strconv.Atoi(m[2])
		mi, _ := strconv.Atoi(m[3])
		if h > 23 || mi > 59 {
			return nil, invalid("the offset %s is out of range", name)
		}
		off := h*3600 + mi*60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(m[1]+m[2]+":"+m[3], off), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, invalid("unknown time zone %q: use an IANA name such as Asia/Jakarta, UTC, local or an offset such as +07:00", name)
	}
	return loc, nil
}

// layouts are the forms Parse reads, after the epoch numbers. A layout
// without an offset is read in the zone given to Parse.
var layouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04",
	"2006-01-02 15:04",
	"2006-01-02",
	time.RFC1123Z,
	time.RFC1123,
	time.RFC850,
	time.ANSIC,
}

var epoch = regexp.MustCompile(`^[+-]?\d{1,19}$`)

// Parse reads a time: "now", a Unix time (seconds, milliseconds,
// microseconds or nanoseconds, told apart by size), RFC 3339, a date and
// time without an offset (read in loc), a date (midnight in loc), or the
// RFC 1123 form of mail and HTTP.
func Parse(s string, loc *time.Location, now time.Time) (time.Time, error) {
	t, _, err := ParseNote(s, loc, now)
	return t, err
}

// ParseNote is Parse that also says, in note, when a local time read in
// loc falls in a change of the clock (daylight saving time). A time the
// clock skips is read with the offset in force before the change, so it
// lands as far after the change as it was meant to be after the skipped
// start (02:30 on a day New York skips 02:00 to 03:00 is 03:30 EDT). A
// time the clock shows twice is the earlier of the two. This is the
// "compatible" choice of RFC 9557 readers, JavaScript Temporal and
// java.time. note is empty for any other time.
func ParseNote(s string, loc *time.Location, now time.Time) (time.Time, string, error) {
	t, local, err := parse(s, loc, now)
	if err != nil || !local {
		return t, "", err
	}
	t, note := resolveLocal(t, loc)
	return t, note, nil
}

// resolveLocal places the wall clock time wall (read in UTC) in loc, and
// says so when the clock skips or repeats it there.
func resolveLocal(wall time.Time, loc *time.Location) (time.Time, string) {
	offsetAt := func(u time.Time) int { _, o := u.In(loc).Zone(); return o }
	before, after := offsetAt(wall.Add(-24*time.Hour)), offsetAt(wall.Add(24*time.Hour))
	var fits []time.Time
	for _, o := range []int{before, after} {
		u := wall.Add(-time.Duration(o) * time.Second)
		if offsetAt(u) == o && !slices.ContainsFunc(fits, u.Equal) {
			fits = append(fits, u)
		}
	}
	day := wall.Format("2006-01-02 15:04:05")
	switch len(fits) {
	case 0:
		u := wall.Add(-time.Duration(before) * time.Second).In(loc)
		return u, fmt.Sprintf("%s does not exist in %s: the clock skips it; read with the offset before the change, as %s", day, loc, u.Format("15:04:05 MST"))
	case 2:
		u := fits[0]
		if fits[1].Before(u) {
			u = fits[1]
		}
		u = u.In(loc)
		return u, fmt.Sprintf("%s happens twice in %s: the clock goes back; read as the earlier one, %s", day, loc, u.Format("15:04:05 MST"))
	}
	return fits[0].In(loc), ""
}

// parse is Parse; local says the time had no offset and was read in loc.
func parse(s string, loc *time.Location, now time.Time) (time.Time, bool, error) {
	s = strings.TrimSpace(s)
	switch {
	case len(s) > maxInput:
		return time.Time{}, false, invalid("the time is longer than %d characters", maxInput)
	case s == "":
		return time.Time{}, false, invalid("the time is empty")
	case strings.EqualFold(s, "now"):
		return now.In(loc), false, nil
	case epoch.MatchString(s):
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return time.Time{}, false, invalid("the number %s is too large for a Unix time", s)
		}
		return FromUnix(n).In(loc), false, nil
	}
	for _, l := range layouts {
		if strings.Contains(l, "07") || strings.Contains(l, "MST") {
			if t, err := time.ParseInLocation(l, s, loc); err == nil {
				return t, false, nil
			}
		} else if wall, err := time.Parse(l, s); err == nil {
			// The wall clock, read in UTC; resolveLocal places it in loc.
			return wall, true, nil
		}
	}
	return time.Time{}, false, invalid("cannot read %q as a time: use RFC 3339 (2026-12-28T09:30:00+07:00), a date and time (2026-12-28 09:30), a date (2026-12-28) or a Unix time", s)
}

// FromUnix reads a Unix time whose unit follows from its size: below 1e11
// seconds (to the year 5138), then milliseconds, microseconds, nanoseconds.
func FromUnix(n int64) time.Time {
	a := n
	if a < 0 {
		if a == math.MinInt64 {
			return time.Unix(0, n)
		}
		a = -a
	}
	switch {
	case a < 1e11:
		return time.Unix(n, 0)
	case a < 1e14:
		return time.UnixMilli(n)
	case a < 1e17:
		return time.UnixMicro(n)
	}
	return time.Unix(0, n)
}

// Calendar is the difference between two times in calendar units: whole
// years, months and days as a calendar counts them in one zone, then the
// hours, minutes and seconds left.
type Calendar struct {
	Negative bool `json:"negative"`
	Years    int  `json:"years"`
	Months   int  `json:"months"`
	Days     int  `json:"days"`
	Hours    int  `json:"hours"`
	Minutes  int  `json:"minutes"`
	Seconds  int  `json:"seconds"`
}

// Between counts the calendar difference from a to b in loc. When b is
// before a, the parts count from b to a and Negative is set. A month is
// counted when the same day of the next month is reached; from 31 January,
// one month is reached on 3 March (or 2 March in a leap year), as
// time.AddDate counts.
func Between(a, b time.Time, loc *time.Location) Calendar {
	a, b = a.In(loc), b.In(loc)
	var c Calendar
	if b.Before(a) {
		a, b = b, a
		c.Negative = true
	}
	months := (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
	for months > 0 && a.AddDate(0, months, 0).After(b) {
		months--
	}
	start := a.AddDate(0, months, 0)
	c.Years, c.Months = months/12, months%12
	days := int(b.Sub(start).Hours() / 24)
	for days > 0 && start.AddDate(0, 0, days).After(b) {
		days--
	}
	for !start.AddDate(0, 0, days+1).After(b) {
		days++
	}
	c.Days = days
	rest := b.Sub(start.AddDate(0, 0, days))
	c.Hours = int(rest / time.Hour)
	c.Minutes = int(rest % time.Hour / time.Minute)
	c.Seconds = int(rest % time.Minute / time.Second)
	return c
}

// String is the difference in words, such as "1 year, 2 days, 3 hours", or
// "0 seconds". A negative difference starts with "minus".
func (c Calendar) String() string {
	var parts []string
	for _, p := range []struct {
		n    int
		unit string
	}{{c.Years, "year"}, {c.Months, "month"}, {c.Days, "day"}, {c.Hours, "hour"}, {c.Minutes, "minute"}, {c.Seconds, "second"}} {
		if p.n != 0 {
			parts = append(parts, plural(p.n, p.unit))
		}
	}
	if len(parts) == 0 {
		return "0 seconds"
	}
	s := strings.Join(parts, ", ")
	if c.Negative {
		s = "minus " + s
	}
	return s
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}
