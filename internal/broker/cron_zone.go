package broker

// cron_zone.go — what GET /cron/jobs says besides the jobs themselves: when
// one of a deployment's or a person's partition runs next, and whose clock a
// schedule without a zone is read on. A tile that shows people "every day at
// 09:00" needs both: the person's clock is often another than this machine's.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// nextWords is the next run of a deployment's or a partition's job by its
// key (RFC 3339); "" for none, and for a dormant one, which doesn't run.
func (cr *cronRunner) nextWords(key string, dormant bool) string {
	if dormant {
		return ""
	}
	cr.mu.Lock()
	defer cr.mu.Unlock()
	var next time.Time
	if dj := cr.dep[key]; dj != nil {
		next = cr.sched.Entry(dj.entry).Next
	} else if pj := cr.part[key]; pj != nil {
		next = cr.sched.Entry(pj.entry).Next
	}
	if next.IsZero() {
		return ""
	}
	return next.UTC().Format(time.RFC3339)
}

// cronZone is the IANA name of the zone the scheduler reads a schedule in
// (cron.New: this machine's); "" when it can't be told.
var cronZone = sync.OnceValue(func() string {
	tz, set := os.LookupEnv("TZ")
	if set && tz == "" {
		return "UTC"
	}
	return zoneNameOf(time.Local.String(), tz, "/etc/localtime")
})

// zoneNameOf names a machine's zone. Go knows it as "Local" and keeps no
// name; it read $TZ (tz; "" unset), else the file localtime, a link into
// the zone database.
func zoneNameOf(local, tz, localtime string) string {
	if local != "Local" {
		return knownZone(local)
	}
	if n := knownZone(strings.TrimPrefix(tz, ":")); n != "" {
		return n
	}
	if tz != "" {
		return "" // a file, or a rule of its own ("CET-1CEST")
	}
	if to, err := filepath.EvalSymlinks(localtime); err == nil {
		if _, n, ok := strings.Cut(filepath.ToSlash(to), "/zoneinfo/"); ok {
			return knownZone(strings.TrimPrefix(strings.TrimPrefix(n, "posix/"), "right/"))
		}
	} else if os.IsNotExist(err) {
		return "UTC" // no file: Go's own answer
	}
	return ""
}

func knownZone(n string) string {
	if n == "" || n == "Local" || strings.HasPrefix(n, "/") {
		return ""
	}
	if _, err := time.LoadLocation(n); err != nil {
		return ""
	}
	return n
}
