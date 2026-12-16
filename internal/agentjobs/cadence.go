package agentjobs

// cadence.go — a job's cadence, read by the parser xbind's cron broker
// already uses (robfig/cron's ParseStandard: 5 fields, @every <duration>,
// the descriptors) in the job's time zone; the 15-minute rule; the next
// due time; and the cadence in words for every surface (web, bx, the app,
// the proposal card): "every day at 09:00".

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Cadence is a parsed cadence.
type Cadence struct {
	sched cron.Schedule
	every time.Duration // an @every cadence's gap (0: a cron expression or descriptor)
	loc   *time.Location
	words string
}

// Next is the first due time after t (zero: none comes).
func (c Cadence) Next(t time.Time) time.Time {
	n := c.sched.Next(t)
	if n.IsZero() {
		return n
	}
	return n.UTC()
}

// Words is the cadence in words: "every day at 09:00", "every 30 minutes".
func (c Cadence) Words() string { return c.words }

// descriptors are the named cadences the parser takes.
var descriptors = map[string]string{
	"@hourly": "every hour at :00", "@daily": "every day at 00:00", "@midnight": "every day at 00:00",
	"@weekly": "every Sunday at 00:00", "@monthly": "on the 1st of every month at 00:00",
	"@yearly": "every year on 1 January at 00:00", "@annually": "every year on 1 January at 00:00",
}

// ParseCadence reads spec in tz (an IANA zone; "" is def, the zone xbind
// runs in) and refuses one whose due times can come closer than min — or
// that never comes due — with a sentence.
func ParseCadence(spec, tz string, def *time.Location, min time.Duration) (Cadence, error) {
	spec = strings.Join(strings.Fields(spec), " ")
	loc := def
	if loc == nil {
		loc = time.Local
	}
	if tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil || tz == "Local" {
			return Cadence{}, bad("time zone %q is no IANA time zone (Europe/Warsaw, America/New_York, UTC…)", clip(tz, 60))
		}
		loc = l
	}
	switch {
	case spec == "":
		return Cadence{}, bad("a job needs a cadence: a 5-field cron expression (0 9 * * *) or @every <duration> (@every 6h)")
	case strings.HasPrefix(spec, "TZ=") || strings.HasPrefix(spec, "CRON_TZ="):
		return Cadence{}, bad("a cadence names no time zone: send it as timezone")
	case strings.HasPrefix(spec, "@every "):
		d, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(spec, "@every ")))
		if err != nil || d <= 0 {
			return Cadence{}, bad("%q: @every takes a duration such as 30m, 6h or 24h", clip(spec, 60))
		}
		if d < min {
			return Cadence{}, bad("%s is more often than a job may run: its runs are at least %s apart", spec, minWords(min))
		}
		d = d.Truncate(time.Second)
		return Cadence{sched: cron.Every(d), every: d, loc: loc, words: "every " + everyWords(d)}, nil
	case strings.HasPrefix(spec, "@"):
		if _, ok := descriptors[spec]; !ok {
			return Cadence{}, bad("%q: the named cadences are @hourly, @daily, @weekly, @monthly and @yearly (or @every <duration>)", clip(spec, 60))
		}
	default:
		if n := len(strings.Fields(spec)); n != 5 {
			return Cadence{}, bad("%q: a cron expression has 5 fields — minute hour day-of-month month day-of-week — not %d", clip(spec, 80), n)
		}
	}
	s, err := cron.ParseStandard("CRON_TZ=" + loc.String() + " " + spec)
	if err != nil {
		return Cadence{}, bad("%q is no cadence: %v", clip(spec, 80), err)
	}
	c := Cadence{sched: s, loc: loc}
	gap, ok := minGap(s, gapFrom.In(loc))
	switch {
	case !ok:
		return Cadence{}, bad("%q never comes due", clip(spec, 80))
	case gap < min:
		return Cadence{}, bad("%q comes due %s apart at times: a job's runs are at least %s apart", clip(spec, 80), durWords(gap), minWords(min))
	}
	c.words = cronWords(spec)
	return c, nil
}

// gapFrom is where minGap starts counting: a fixed instant, so the rule
// answers the same whenever it is asked (400 days from any instant meet
// every pattern a cron expression can make).
var gapFrom = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// minGap is the shortest gap between two of s's due times: over its next
// 2,000 due times or 400 days, whichever ends first — enough to meet every
// pattern of minutes and hours (one day's), of days in a week or month,
// and of months. ok false: s never comes due.
func minGap(s cron.Schedule, from time.Time) (time.Duration, bool) {
	t := s.Next(from)
	if t.IsZero() {
		return 0, false
	}
	end := from.AddDate(0, 0, 400)
	gap := time.Duration(-1)
	for i := 0; i < 2000 && t.Before(end); i++ {
		n := s.Next(t)
		if n.IsZero() {
			break
		}
		if d := n.Sub(t); gap < 0 || d < gap {
			gap = d
		}
		t = n
	}
	if gap < 0 {
		return 1 << 62, true // it comes due once (in its next 400 days)
	}
	return gap, true
}

func minWords(d time.Duration) string { return durWords(d) }

// durWords is a duration in words: "15 minutes", "6 hours", "1 hour 30 minutes", "2 days".
func durWords(d time.Duration) string {
	plural := func(n int64, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.FormatInt(n, 10) + " " + one + "s"
	}
	var parts []string
	if days := int64(d / (24 * time.Hour)); days > 0 && d%(24*time.Hour) == 0 {
		return plural(days, "day")
	}
	if h := int64(d / time.Hour); h > 0 {
		parts = append(parts, plural(h, "hour"))
		d -= time.Duration(h) * time.Hour
	}
	if m := int64(d / time.Minute); m > 0 {
		parts = append(parts, plural(m, "minute"))
		d -= time.Duration(m) * time.Minute
	}
	if s := int64(d / time.Second); s > 0 || len(parts) == 0 {
		parts = append(parts, plural(s, "second"))
	}
	return strings.Join(parts, " ")
}

// everyWords is d after "every": "every hour", "every 15 minutes".
func everyWords(d time.Duration) string {
	w := durWords(d)
	if strings.Count(w, " ") == 1 {
		return strings.TrimPrefix(w, "1 ") // one unit: "every hour", not "every 1 hour"
	}
	return w
}

var dayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

// cronWords describes the common shapes of a (valid) cron expression or
// descriptor; anything else is said as itself ("cron 0 9 1-7 * 1"). It
// reads the fields only to describe them — the parser above decides when
// a job runs.
func cronWords(spec string) string {
	if w, ok := descriptors[spec]; ok {
		return w
	}
	f := strings.Fields(spec)
	min, hour, dom, mon, dow := f[0], f[1], f[2], f[3], f[4]
	raw := "cron " + spec
	mins, minsOK := numList(min, 0, 59)
	hours, hoursOK := numList(hour, 0, 23)
	if mon != "*" {
		return raw
	}
	// every N minutes
	if n, ok := step(min); ok && hour == "*" && dom == "*" && dow == "*" {
		return "every " + everyWords(time.Duration(n)*time.Minute)
	}
	if !minsOK {
		return raw
	}
	at := func() string { // "at :15" or "at :00 and :30"
		var s []string
		for _, m := range mins {
			s = append(s, fmt.Sprintf(":%02d", m))
		}
		return "at " + joinAnd(s)
	}
	if dom == "*" && dow == "*" {
		if hour == "*" {
			return "every hour " + at()
		}
		if n, ok := step(hour); ok {
			return "every " + everyWords(time.Duration(n)*time.Hour) + " " + at()
		}
	}
	if !hoursOK {
		return raw
	}
	var times []string
	for _, h := range hours {
		for _, m := range mins {
			times = append(times, fmt.Sprintf("%02d:%02d", h, m))
		}
	}
	if len(times) > 6 {
		return raw
	}
	when := "at " + joinAnd(times)
	switch {
	case dom == "*" && dow == "*":
		return "every day " + when
	case dom == "*":
		days, ok := dowList(dow)
		if !ok {
			return raw
		}
		switch strings.Join(days, ",") {
		case "Monday,Tuesday,Wednesday,Thursday,Friday":
			return "on weekdays " + when
		case "Sunday,Saturday":
			return "on weekends " + when
		}
		if len(days) == 1 {
			return "every " + days[0] + " " + when
		}
		return "on " + joinAnd(days) + " " + when
	case dow == "*":
		ds, ok := numList(dom, 1, 31)
		if !ok || len(ds) > 4 {
			return raw
		}
		var s []string
		for _, d := range ds {
			s = append(s, ordinal(d))
		}
		return "on the " + joinAnd(s) + " of every month " + when
	}
	return raw
}

// numList reads a field of single numbers ("5", "0,30") in [lo, hi].
func numList(field string, lo, hi int) ([]int, bool) {
	var out []int
	for _, p := range strings.Split(field, ",") {
		n, err := strconv.Atoi(p)
		if err != nil || n < lo || n > hi {
			return nil, false
		}
		out = append(out, n)
	}
	return out, len(out) > 0
}

// step reads "*/n".
func step(field string) (int, bool) {
	s, ok := strings.CutPrefix(field, "*/")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}

// dowList reads a day-of-week field of numbers, names and ranges into day
// names, Sunday first.
func dowList(field string) ([]string, bool) {
	var on [7]bool
	day := func(s string) (int, bool) {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 7 {
			return n % 7, true
		}
		for i, d := range dayNames {
			if strings.EqualFold(s, d[:3]) {
				return i, true
			}
		}
		return 0, false
	}
	for _, p := range strings.Split(field, ",") {
		a, b, isRange := strings.Cut(p, "-")
		x, ok := day(a)
		if !ok {
			return nil, false
		}
		y := x
		if isRange {
			if y, ok = day(b); !ok || (b != "7" && y < x) {
				return nil, false
			}
			if b == "7" {
				y = 7
			}
		}
		for d := x; d <= y; d++ {
			on[d%7] = true
		}
	}
	var out []string
	for i, v := range on {
		if v {
			out = append(out, dayNames[i])
		}
	}
	return out, len(out) > 0
}

func ordinal(n int) string {
	suf := "th"
	switch {
	case n%100 >= 11 && n%100 <= 13:
	case n%10 == 1:
		suf = "st"
	case n%10 == 2:
		suf = "nd"
	case n%10 == 3:
		suf = "rd"
	}
	return strconv.Itoa(n) + suf
}

// joinAnd is "a", "a and b", "a, b and c".
func joinAnd(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}
