package imports

// schedule.go — when an import is checked (spec §4.1): once per period, at
// an instant that is the import's own — offset = hash(workspace, tile) mod
// every — so a workspace's imports are spread over the day and the
// workspaces of one host (or of one repository's users) don't all ask at
// the same second. After a failed check: 1 h, then 4 h, then the period,
// never later than the next regular instant.

import (
	"crypto/sha256"
	"encoding/binary"
	"time"
)

// The retries after failed checks.
var retries = []time.Duration{time.Hour, 4 * time.Hour}

// period is every in whole seconds, at least one.
func period(every time.Duration) int64 {
	s := int64(every / time.Second)
	if s < 1 {
		return int64(24 * time.Hour / time.Second)
	}
	return s
}

// Offset is the import's own place in the period: stable for a workspace
// and a tile, in [0, every).
func Offset(workspaceID, tile string, every time.Duration) time.Duration {
	h := sha256.Sum256([]byte("xbin-import-offset-v1\x00" + workspaceID + "\x00" + tile))
	return time.Duration(binary.BigEndian.Uint64(h[:8])%uint64(period(every))) * time.Second
}

// NextCheck is the import's next regular check after now: the first
// instant after now with (instant − offset) a multiple of every. It is in
// (now, now+every], whole seconds.
func NextCheck(now time.Time, every time.Duration, workspaceID, tile string) time.Time {
	e := period(every)
	o := int64(Offset(workspaceID, tile, every) / time.Second)
	n := now.Unix()
	r := ((n-o)%e + e) % e
	return time.Unix(n-r+e, 0).UTC()
}

// RetryAt is when the check after the failures-th failure in a row runs:
// 1 h, then 4 h after it, then the regular instant — whichever comes first.
func RetryAt(now time.Time, failures int, every time.Duration, workspaceID, tile string) time.Time {
	next := NextCheck(now, every, workspaceID, tile)
	if failures >= 1 && failures <= len(retries) {
		if r := stamp(now.Add(retries[failures-1])); r.Before(next) {
			return r
		}
	}
	return next
}

// saneNext is check.next unless it is unset or too far away to be one this
// policy set — a clock that went back, a period made shorter — then the
// regular instant.
func saneNext(st State, now time.Time, every time.Duration, workspaceID, tile string) (time.Time, bool) {
	n := st.Check.Next
	if n.IsZero() || n.After(now.Add(every)) {
		return NextCheck(now, every, workspaceID, tile), false
	}
	return n, true
}
