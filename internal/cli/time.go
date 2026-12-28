package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/timex"
)

// The time commands: show, convert and compare, and cron show.

// timeNow is the clock of the time commands; a test sets it.
var timeNow = time.Now

const timeInputHelp = `A TIME is "now", RFC 3339 (2026-12-28T09:30:00+07:00), a date and time
(2026-12-28 09:30 or 2026-12-28T09:30:05), a date (2026-12-28, at
midnight), the RFC 1123 form of mail and HTTP (Mon, 28 Dec 2026 09:30:00
+0700), or a Unix time. A Unix time is told apart by its size: below 10^11
it is seconds, then milliseconds, microseconds and nanoseconds. A time
without an offset is read in the zone of --in (this computer's zone unless
given). A negative Unix time follows -- so it is not read as a flag.`

const zoneHelp = `A zone is an IANA name (Asia/Jakarta, Europe/Berlin, America/New_York),
UTC, local (this computer's zone) or an offset such as +07:00. The zone
database is built into Toolips, so a zone gives the same answer on every
computer, past dates included.`

// usageOf turns a mistake of timex or numx into USAGE (exit 2).
func usageOf(err error) *out.Error {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "invalid") {
		msg = msg[i+2:]
	}
	return out.Usage("%s", msg)
}

func zones(names []string) ([]*time.Location, error) {
	var locs []*time.Location
	for _, n := range names {
		loc, err := timex.Zone(n)
		if err != nil {
			return nil, usageOf(err)
		}
		locs = append(locs, loc)
	}
	return locs, nil
}

func parseTime(s, in string) (time.Time, *time.Location, error) {
	t, loc, _, err := parseTimeNote(s, in)
	return t, loc, err
}

// parseTimeNote is parseTime with the note of timex.ParseNote: a local
// time the clock skips or shows twice.
func parseTimeNote(s, in string) (time.Time, *time.Location, string, error) {
	loc, err := timex.Zone(in)
	if err != nil {
		return time.Time{}, nil, "", usageOf(err)
	}
	t, note, err := timex.ParseNote(s, loc, timeNow())
	if err != nil {
		return time.Time{}, nil, "", usageOf(err)
	}
	return t, loc, note, nil
}

const dstHelp = `A local time that a change of the clock skips (02:30 on the day New York
goes from 02:00 to 03:00) is read with the offset before the change, so it
becomes 03:30; a local time the clock shows twice (01:30 on the day it goes
back) is the earlier of the two. Either way a note says so: a "note:" line,
and data.note in JSON.`

func addInFlag(cmd *cobra.Command, p *string) {
	cmd.Flags().StringVar(p, "in", "local", flagDict["in"].usage)
}

func addZoneFlag(cmd *cobra.Command, p *[]string, what string) {
	cmd.Flags().StringArrayVar(p, "zone", nil, flagDict["zone"].usage+"; "+what)
}

// --- show ---

type zoneTime struct {
	Zone         string `json:"zone"`
	Time         string `json:"time"`
	Offset       string `json:"offset"`
	Abbreviation string `json:"abbreviation"`
	DST          bool   `json:"dst"`
	Weekday      string `json:"weekday"`
	ISOWeek      string `json:"iso_week"`
	DayOfYear    int    `json:"day_of_year"`
}

type timeShowOut struct {
	Unix   int64      `json:"unix"`
	UnixMs int64      `json:"unix_ms"`
	Zones  []zoneTime `json:"zones"`
}

func (d timeShowOut) Text() string {
	var b strings.Builder
	w, tw := 7, 0
	for _, z := range d.Zones {
		w, tw = max(w, len(z.Zone)), max(tw, len(z.Time))
	}
	for _, z := range d.Zones {
		fmt.Fprintf(&b, "%-*s  %-*s  %s  %s  week %s  day %d\n", w, out.SafeText(z.Zone), tw, z.Time, z.Abbreviation, z.Weekday, z.ISOWeek, z.DayOfYear)
	}
	fmt.Fprintf(&b, "%-*s  %d\n%-*s  %d\n", w, "unix", d.Unix, w, "unix_ms", d.UnixMs)
	return b.String()
}

func newZoneTime(name string, t time.Time) zoneTime {
	abbr, _ := t.Zone()
	y, wk := t.ISOWeek()
	return zoneTime{
		Zone: name, Time: t.Format(time.RFC3339Nano), Offset: t.Format("-07:00"), Abbreviation: abbr,
		DST: t.IsDST(), Weekday: t.Weekday().String(), ISOWeek: fmt.Sprintf("%d-W%02d", y, wk), DayOfYear: t.YearDay(),
	}
}

func timeShow() *cobra.Command {
	var in string
	var zoneNames []string
	cmd := &cobra.Command{
		Long: `Show a time, now unless TIME is given, in one or more zones: the time, its
offset and abbreviation, whether daylight saving time is on, the week day,
the ISO week and the day of the year; then the Unix time in seconds and
milliseconds.

--zone may be given more than once; without it the zones are this
computer's zone (local) and UTC.

` + timeInputHelp + `

` + zoneHelp,
		Example: `  toolips time show
  toolips time show --zone Asia/Jakarta --zone Europe/Berlin --zone America/New_York
  toolips time show 1798452000 --zone UTC`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(zoneNames) == 0 {
				zoneNames = []string{"local", "UTC"}
			}
			locs, err := zones(zoneNames)
			if err != nil {
				return err
			}
			t := timeNow()
			if len(args) == 1 {
				if t, _, err = parseTime(args[0], in); err != nil {
					return err
				}
			}
			d := timeShowOut{Unix: t.Unix(), UnixMs: t.UnixMilli()}
			for i, loc := range locs {
				d.Zones = append(d.Zones, newZoneTime(zoneNames[i], t.In(loc)))
			}
			return done(cmd, d)
		},
	}
	addZoneFlag(cmd, &zoneNames, "may be given more than once")
	addInFlag(cmd, &in)
	return cmd
}

// --- convert ---

// timeFormats are the forms time convert writes, in the order help lists
// them.
var timeFormats = []struct{ name, layout string }{
	{"rfc3339", time.RFC3339Nano},
	{"rfc1123", time.RFC1123Z},
	{"datetime", "2006-01-02 15:04:05"},
	{"date", "2006-01-02"},
	{"unix", ""},
	{"unix-ms", ""},
}

func formatTime(t time.Time, format string) (string, bool) {
	switch format {
	case "unix":
		return strconv.FormatInt(t.Unix(), 10), true
	case "unix-ms":
		return strconv.FormatInt(t.UnixMilli(), 10), true
	}
	for _, f := range timeFormats {
		if f.name == format {
			return t.Format(f.layout), true
		}
	}
	return "", false
}

type convertedTime struct {
	Zone string `json:"zone"`
	Text string `json:"text"`
}

type timeConvertOut struct {
	Format string          `json:"format"`
	Times  []convertedTime `json:"times"`
	Note   string          `json:"note,omitempty"`
}

func (d timeConvertOut) Text() string {
	note := ""
	if d.Note != "" {
		note = "note: " + out.SafeText(d.Note) + "\n"
	}
	if len(d.Times) == 1 {
		return d.Times[0].Text + "\n" + note
	}
	w := 0
	for _, t := range d.Times {
		w = max(w, len(t.Zone))
	}
	var b strings.Builder
	for _, t := range d.Times {
		fmt.Fprintf(&b, "%-*s  %s\n", w, out.SafeText(t.Zone), t.Text)
	}
	return b.String() + note
}

func timeConvert() *cobra.Command {
	var in, format string
	var zoneNames []string
	names := make([]string, len(timeFormats))
	for i, f := range timeFormats {
		names[i] = f.name
	}
	cmd := &cobra.Command{
		Long: `Write a time in other zones and in another form. --zone may be given more
than once (this computer's zone unless given); --format is one of:

  rfc3339    2026-12-28T09:30:00+07:00 (the default)
  rfc1123    Mon, 28 Dec 2026 09:30:00 +0700 (mail and HTTP)
  datetime   2026-12-28 09:30:00
  date       2026-12-28
  unix       seconds since 1970-01-01 UTC
  unix-ms    milliseconds since 1970-01-01 UTC

With one zone the result alone is printed; with more, one line per zone.

` + timeInputHelp + `

` + dstHelp + `

` + zoneHelp,
		Example: `  toolips time convert "2026-12-28 09:30" --in Asia/Jakarta --zone America/New_York
  toolips time convert 1798452000 --zone UTC --format datetime
  toolips time convert now --format unix-ms`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, ok := formatTime(time.Time{}, format); !ok {
				return out.Usage("--format must be one of %s (got %q)", strings.Join(names, ", "), format)
			}
			if len(zoneNames) == 0 {
				zoneNames = []string{"local"}
			}
			locs, err := zones(zoneNames)
			if err != nil {
				return err
			}
			t, _, note, err := parseTimeNote(args[0], in)
			if err != nil {
				return err
			}
			d := timeConvertOut{Format: format, Note: note}
			for i, loc := range locs {
				s, _ := formatTime(t.In(loc), format)
				d.Times = append(d.Times, convertedTime{Zone: zoneNames[i], Text: s})
			}
			return done(cmd, d)
		},
	}
	addZoneFlag(cmd, &zoneNames, "may be given more than once")
	cmd.Flags().StringVar(&format, "format", "rfc3339", flagDict["format"].usage+": "+strings.Join(names, ", "))
	addInFlag(cmd, &in)
	return cmd
}

// --- compare ---

type timeCompareOut struct {
	From         string         `json:"from"`
	To           string         `json:"to"`
	Same         bool           `json:"same"`
	ElapsedMs    int64          `json:"elapsed_ms"`
	Elapsed      string         `json:"elapsed"`
	Calendar     timex.Calendar `json:"calendar"`
	CalendarText string         `json:"calendar_text"`
}

func (d timeCompareOut) Text() string {
	return fmt.Sprintf("from      %s\nto        %s\ncalendar  %s\nelapsed   %s\n", d.From, d.To, d.CalendarText, d.Elapsed)
}

func timeCompare() *cobra.Command {
	var in string
	cmd := &cobra.Command{
		Long: `Show the difference between two times: in calendar units (years, months,
days, then hours, minutes and seconds) and as the time that passed.

The two can differ: across a change to or from daylight saving time, one
calendar day is 23 or 25 hours. The calendar is counted in the zone of --in.
A month is counted when the same day of the next month is reached; from 31
January one month is reached on 3 March (2 March in a leap year). When the
second TIME is earlier, the calendar starts with "minus", data.calendar has
negative: true, and elapsed_ms is below 0.

` + timeInputHelp,
		Example: `  toolips time compare 2026-01-01 2026-12-28
  toolips time compare "2026-03-07 12:00" "2026-03-08 12:00" --in America/New_York
  toolips time compare 1798452000 now -o json`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, loc, err := parseTime(args[0], in)
			if err != nil {
				return err
			}
			b, _, err := parseTime(args[1], in)
			if err != nil {
				return err
			}
			c := timex.Between(a, b, loc)
			d := b.Sub(a)
			return done(cmd, timeCompareOut{
				From: a.Format(time.RFC3339Nano), To: b.Format(time.RFC3339Nano), Same: a.Equal(b),
				ElapsedMs: d.Milliseconds(), Elapsed: d.String(), Calendar: c, CalendarText: c.String(),
			})
		},
	}
	addInFlag(cmd, &in)
	return cmd
}

// --- cron show ---

type cronShowOut struct {
	Schedule    string   `json:"schedule"`
	Description string   `json:"description"`
	Zone        string   `json:"zone"`
	Since       string   `json:"since"`
	RunCount    int      `json:"run_count"`
	Next        []string `json:"next"`
}

func (d cronShowOut) Text() string {
	return out.SafeText(d.Description) + "\n" + strings.Join(d.Next, "\n") + "\n"
}

func timeCronShow() *cobra.Command {
	var count int
	var since string
	var zoneNames []string
	cmd := &cobra.Command{
		Long: `Say in words when a cron schedule runs, and list its next runs (5 unless
--count says up to 1000).

A schedule has five fields: minute (0-59), hour (0-23), day of the month
(1-31), month (1-12 or jan-dec) and day of the week (0-7 or sun-sat, 0 and
7 both Sunday). A field takes * (every value), a value, a range 1-5, a
step */15 or 1-30/5, and lists of these joined by commas. @yearly,
@monthly, @weekly, @daily and @hourly stand for their schedules. When both
day fields are limited, either may match, as cron does. A schedule with
seconds (six fields) is not read.

The runs are counted from now, or from --since TIME, in the zone of --zone
(this computer's zone unless given). On a day the clock moves forward, a
time that does not exist is skipped, as most cron programs do. A schedule
that is not valid, or one that never runs (such as 30 February), is USAGE
(exit 2).

` + zoneHelp,
		Example: `  toolips time cron show "*/15 * * * *"
  toolips time cron show "0 9 * * mon-fri" --zone Asia/Jakarta --count 3
  toolips time cron show @monthly --since 2026-12-28 --zone UTC -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if count < 1 || count > 1000 {
				return out.Usage("--count must be 1 to 1000 (got %d)", count)
			}
			if len(zoneNames) > 1 {
				return out.Usage("give one --zone: the runs are counted in one zone")
			}
			if len(zoneNames) == 0 {
				zoneNames = []string{"local"}
			}
			locs, err := zones(zoneNames)
			if err != nil {
				return err
			}
			s, err := timex.ParseCron(args[0])
			if err != nil {
				return usageOf(err).WithHint("for example `toolips time cron show \"0 9 * * mon-fri\"`")
			}
			from := timeNow()
			if since != "" {
				if from, err = timex.Parse(since, locs[0], timeNow()); err != nil {
					return usageOf(err)
				}
			}
			runs := s.Next(from, locs[0], count)
			if len(runs) == 0 {
				return out.Usage("the schedule %s never runs", args[0]).WithHint("check the day and month fields: a date such as 30 February never comes")
			}
			d := cronShowOut{Schedule: s.Expr, Description: s.Describe(), Zone: zoneNames[0], Since: from.In(locs[0]).Format(time.RFC3339), RunCount: len(runs), Next: []string{}}
			for _, r := range runs {
				d.Next = append(d.Next, r.Format(time.RFC3339))
			}
			return done(cmd, d)
		},
	}
	cmd.Flags().IntVar(&count, "count", 5, flagDict["count"].usage+": the next runs to list")
	cmd.Flags().StringVar(&since, "since", "", "list the runs after this time instead of after now")
	addZoneFlag(cmd, &zoneNames, "the zone the schedule runs in")
	return cmd
}
