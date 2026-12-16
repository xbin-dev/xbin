package agentjobs

import (
	"strings"
	"testing"
	"time"
)

// covers D346 — cadences: what reads, in which zone, the next due time, the
// 15-minute rule and the words every surface shows.
func TestCadence(t *testing.T) {
	warsaw, _ := time.LoadLocation("Europe/Warsaw")
	for _, c := range []struct {
		spec, tz string
		from     time.Time
		next     time.Time
		words    string
	}{
		{"0 9 * * *", "", t0, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), "every day at 09:00"},
		{"0 9 * * *", "Europe/Warsaw", t0, time.Date(2026, 12, 15, 9, 0, 0, 0, warsaw), "every day at 09:00"},
		{"30 9 * * 1-5", "", time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC), "on weekdays at 09:30"},
		{"0 7 * * 1", "", t0, time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC), "every Monday at 07:00"},
		{"0 8,17 * * *", "", t0, time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC), "every day at 08:00 and 17:00"},
		{"*/15 * * * *", "", t0, t0.Add(15 * time.Minute), "every 15 minutes"},
		{"15 * * * *", "", t0, t0.Add(15 * time.Minute), "every hour at :15"},
		{"0 */6 * * *", "", t0, time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC), "every 6 hours at :00"},
		{"0 6 1 * *", "", t0, time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC), "on the 1st of every month at 06:00"},
		{"0 10 * * 0,6", "", t0, time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), "on weekends at 10:00"},
		{"0 9 1-7 * 1", "", t0, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), "cron 0 9 1-7 * 1"},
		{"@every 6h", "", t0, t0.Add(6 * time.Hour), "every 6 hours"},
		{"@every 1h30m", "", t0, t0.Add(90 * time.Minute), "every 1 hour 30 minutes"},
		{"@every 15m", "", t0, t0.Add(15 * time.Minute), "every 15 minutes"},
		{"@daily", "", t0, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), "every day at 00:00"},
		{"@hourly", "", t0, t0.Add(time.Hour), "every hour at :00"},
		{"  0   9 *  * * ", "", t0, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), "every day at 09:00"},
	} {
		cad, err := ParseCadence(c.spec, c.tz, time.UTC, MinEvery)
		if err != nil {
			t.Errorf("%q: %v", c.spec, err)
			continue
		}
		if got := cad.Next(c.from); !got.Equal(c.next) {
			t.Errorf("%q in %q from %s: next %s, want %s", c.spec, c.tz, c.from, got, c.next.UTC())
		}
		if cad.Words() != c.words {
			t.Errorf("%q: words %q, want %q", c.spec, cad.Words(), c.words)
		}
	}
	for _, c := range []struct{ spec, tz, says string }{
		{"@every 10m", "", "at least 15 minutes apart"},
		{"*/5 * * * *", "", "at least 15 minutes apart"},
		{"0,10 * * * *", "", "10 minutes apart"},
		{"* 9 * * *", "", "1 minute apart"},
		{"55 23 * * *  ", "", ""},                        // fine: once a day
		{"0,55 0,23 * * *", "", "5 minutes apart"},       // 23:55 → 00:00 across midnight
		{"*/5 * * 2 *", "", "at least 15 minutes apart"}, // only in February: still found
		{"0 0 30 2 *", "", "never comes due"},
		{"0 9 * *", "", "5 fields"},
		{"@reboot", "", "named cadences"},
		{"@every soon", "", "a duration"},
		{"CRON_TZ=UTC 0 9 * * *", "", "names no time zone"},
		{"0 9 * * *", "Mars/Olympus", "no IANA time zone"},
		{"0 9 * * *", "Local", "no IANA time zone"},
		{"", "", "needs a cadence"},
		{"61 9 * * *", "", "no cadence"},
	} {
		_, err := ParseCadence(c.spec, c.tz, time.UTC, MinEvery)
		switch {
		case c.says == "" && err != nil:
			t.Errorf("%q refused: %v", c.spec, err)
		case c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)):
			t.Errorf("%q: %v, want %q", c.spec, err, c.says)
		case err != nil && !IsBad(err):
			t.Errorf("%q: not a refusal of what was sent: %v", c.spec, err)
		}
	}
	// a test xbind's shorter gap (XBIN_AGENT_JOBS_MIN_EVERY)
	if _, err := ParseCadence("@every 5s", "", time.UTC, 5*time.Second); err != nil {
		t.Errorf("a lowered gap: %v", err)
	}
}
