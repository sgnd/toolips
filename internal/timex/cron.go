package timex

import (
	"math/bits"
	"strconv"
	"strings"
	"time"
)

// Schedule is a cron schedule of five fields: minute, hour, day of the
// month, month and day of the week. Each field is a set of allowed values.
type Schedule struct {
	Expr                        string
	minute, hour, dom, month    uint64
	dow                         uint64
	domAny, dowAny              bool
	minuteText, hourText        string
	domText, monthText, dowText string
}

type cronField struct {
	name     string
	min, max int
	names    []string // names of the values from min, or nil
}

var cronFields = []cronField{
	{"minute", 0, 59, nil},
	{"hour", 0, 23, nil},
	{"day of the month", 1, 31, nil},
	{"month", 1, 12, []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
	{"day of the week", 0, 7, []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat", "sun"}},
}

var cronMacros = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *",
	"@weekly": "0 0 * * 0", "@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

// ParseCron reads a schedule of five fields (minute hour day-of-month month
// day-of-week) or a macro such as @daily. A field takes *, a value, a range
// a-b, a step */n, a-b/n or a/n, and lists of these joined by commas.
// Months and week days also take their English three-letter names; 7 is
// Sunday, as 0 is.
func ParseCron(expr string) (*Schedule, error) {
	if len(expr) > maxInput {
		return nil, invalid("the schedule is longer than %d characters", maxInput)
	}
	text := strings.TrimSpace(expr)
	if strings.HasPrefix(text, "@") {
		m, ok := cronMacros[strings.ToLower(text)]
		if !ok {
			if strings.EqualFold(text, "@reboot") {
				return nil, invalid("@reboot runs when the machine starts, not at a time")
			}
			return nil, invalid("unknown macro %s: use @yearly, @monthly, @weekly, @daily or @hourly", text)
		}
		text = m
	}
	f := strings.Fields(text)
	if len(f) != 5 {
		return nil, invalid("a schedule has 5 fields (minute hour day-of-month month day-of-week), this one has %d", len(f))
	}
	s := &Schedule{Expr: strings.TrimSpace(expr)}
	sets := make([]uint64, 5)
	for i, field := range f {
		set, err := parseCronField(field, cronFields[i])
		if err != nil {
			return nil, err
		}
		sets[i] = set
	}
	s.minute, s.hour, s.dom, s.month, s.dow = sets[0], sets[1], sets[2], sets[3], sets[4]
	if s.dow&(1<<7) != 0 {
		s.dow = s.dow&^(1<<7) | 1
	}
	s.domAny = strings.HasPrefix(f[2], "*")
	s.dowAny = strings.HasPrefix(f[4], "*")
	s.minuteText, s.hourText, s.domText, s.monthText, s.dowText = f[0], f[1], f[2], f[3], f[4]
	return s, nil
}

func parseCronField(text string, cf cronField) (uint64, error) {
	var set uint64
	for _, item := range strings.Split(text, ",") {
		rng, stepText, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 || n > cf.max-cf.min+1 {
				return 0, invalid("the step %q of the %s must be 1 to %d", stepText, cf.name, cf.max-cf.min+1)
			}
			step = n
		}
		lo, hi := cf.min, cf.max
		switch {
		case rng == "*":
		case strings.Contains(rng, "-"):
			a, b, _ := strings.Cut(rng, "-")
			var err error
			if lo, err = cronValue(a, cf); err != nil {
				return 0, err
			}
			if hi, err = cronValue(b, cf); err != nil {
				return 0, err
			}
			if lo > hi {
				return 0, invalid("the range %s of the %s runs backwards", rng, cf.name)
			}
		default:
			v, err := cronValue(rng, cf)
			if err != nil {
				return 0, err
			}
			lo = v
			if !hasStep {
				hi = v
			}
		}
		for v := lo; v <= hi; v += step {
			set |= 1 << uint(v)
		}
	}
	return set, nil
}

func cronValue(s string, cf cronField) (int, error) {
	if s == "" {
		return 0, invalid("a value of the %s is missing", cf.name)
	}
	for i, n := range cf.names {
		if strings.EqualFold(s, n) {
			return cf.min + i, nil
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < cf.min || v > cf.max || len(s) > 2 {
		return 0, invalid("%q is not %s: use %d to %d", s, withArticle(cf.name), cf.min, cf.max)
	}
	return v, nil
}

func has(set uint64, v int) bool { return set&(1<<uint(v)) != 0 }

// dayMatches says whether the schedule runs on day t. When both the day of
// the month and the day of the week are limited, either may match (as cron
// does); when one starts with *, only the other counts.
func (s *Schedule) dayMatches(t time.Time) bool {
	if !has(s.month, int(t.Month())) {
		return false
	}
	dom, dow := has(s.dom, t.Day()), has(s.dow, int(t.Weekday()))
	switch {
	case s.domAny && s.dowAny:
		return true
	case s.domAny:
		return dow
	case s.dowAny:
		return dom
	}
	return dom || dow
}

// searchDays is how far Next looks for a run: eight years holds every leap
// day the schedule could need.
const searchDays = 8 * 366

// Next returns up to n run times after since, in loc. A time that does not
// exist on a day the clock moves forward is skipped. Fewer than n come back
// only when no run is found within eight years of the last one.
func (s *Schedule) Next(since time.Time, loc *time.Location, n int) []time.Time {
	var runs []time.Time
	since = since.In(loc)
	day := time.Date(since.Year(), since.Month(), since.Day(), 12, 0, 0, 0, loc)
	idle := 0
	for len(runs) < n && idle < searchDays {
		found := false
		if s.dayMatches(day) {
			for h := 0; h < 24 && len(runs) < n; h++ {
				if !has(s.hour, h) {
					continue
				}
				for m := 0; m < 60 && len(runs) < n; m++ {
					if !has(s.minute, m) {
						continue
					}
					t := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
					if t.Hour() != h || t.Minute() != m || !t.After(since) {
						continue
					}
					runs = append(runs, t)
					found = true
				}
			}
		}
		if found {
			idle = 0
		} else {
			idle++
		}
		day = time.Date(day.Year(), day.Month(), day.Day()+1, 12, 0, 0, 0, loc)
	}
	return runs
}

var weekdayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

// Describe says in English when the schedule runs, such as "at 09:00 on
// Monday to Friday" or "every 15 minutes".
func (s *Schedule) Describe() string {
	var parts []string
	allMin, allHour := s.minute == span(0, 59), s.hour == span(0, 23)
	oneMin, oneHour := bits.OnesCount64(s.minute) == 1, bits.OnesCount64(s.hour) == 1
	switch {
	case allMin && allHour:
		parts = append(parts, "every minute")
	case oneMin && oneHour:
		parts = append(parts, "at "+twoDigits(first(s.hour))+":"+twoDigits(first(s.minute)))
	case allHour && strings.HasPrefix(s.minuteText, "*/"):
		parts = append(parts, "every "+strings.TrimPrefix(s.minuteText, "*/")+" minutes")
	case allHour && oneMin:
		parts = append(parts, "at minute "+strconv.Itoa(first(s.minute))+" of every hour")
	case allHour:
		parts = append(parts, "at minute "+listOf(s.minute, 0, 59, nil)+" of every hour")
	case oneMin:
		parts = append(parts, "at minute "+strconv.Itoa(first(s.minute))+" past hour "+listOf(s.hour, 0, 23, nil))
	default:
		parts = append(parts, "at minute "+listOf(s.minute, 0, 59, nil)+" past hour "+listOf(s.hour, 0, 23, nil))
	}
	dom := "on day " + listOf(s.dom, 1, 31, nil) + " of the month"
	dow := "on " + listOf(s.dow, 0, 6, weekdayNames)
	switch {
	case s.domAny && s.dowAny:
	case s.domAny:
		parts = append(parts, dow)
	case s.dowAny:
		parts = append(parts, dom)
	default:
		parts = append(parts, dom+" or "+dow)
	}
	if s.month != span(1, 12) {
		parts = append(parts, "in "+listOf(s.month, 1, 12, monthNames))
	}
	return strings.Join(parts, " ")
}

var monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

func span(lo, hi int) uint64 {
	var s uint64
	for v := lo; v <= hi; v++ {
		s |= 1 << uint(v)
	}
	return s
}

func first(set uint64) int { return bits.TrailingZeros64(set) }

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// listOf writes the values of set from lo to hi as words: runs of three or
// more as "a to b", joined with commas and a last "and".
func listOf(set uint64, lo, hi int, names []string) string {
	word := func(v int) string {
		if names != nil {
			return names[v-lo]
		}
		return strconv.Itoa(v)
	}
	var items []string
	for v := lo; v <= hi; v++ {
		if !has(set, v) {
			continue
		}
		end := v
		for end+1 <= hi && has(set, end+1) {
			end++
		}
		switch {
		case end-v >= 2:
			items = append(items, word(v)+" to "+word(end))
		case end > v:
			items = append(items, word(v), word(end))
		default:
			items = append(items, word(v))
		}
		v = end
	}
	if len(items) <= 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// withArticle puts "a" or "an" before the name of a cron field: "an hour".
func withArticle(name string) string {
	if name == "hour" || strings.ContainsRune("aeiou", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}
