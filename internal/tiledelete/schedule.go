package tiledelete

// schedule.go — when a deleted tile's wipe runs (D352): a week after the
// delete's commit (Hold), at once when a workspace admin asks it (wipe
// now), later when an admin postpones it, and — the owner's decision — 24
// hours after a start of xbind that found it already due (Grace), so
// someone who relied on the week can still restore it or postpone it: a
// host snapshot restored, an xbind that was down when it fell due. Pure
// functions of the record and a time: the service reads the records and
// keeps nothing else.

import (
	"errors"
	"fmt"
	"time"
)

// Grace is how long a wipe that was already due when xbind started waits
// from that start (the owner's decision, 2026-12-16).
const Grace = 24 * time.Hour

// MaxPostponeDays bounds one postponing (POST …/postpone {days}).
const MaxPostponeDays = 30

// Wipe states as the routes answer them (GET /tiles/deleted → wipe.state).
const (
	WipeScheduled = "scheduled" // deleted, the wipe due at Due
	WipeGrace     = "grace"     // deleted, its wipe was due when xbind started: it waits until Due
	WipeRunning   = "wiping"    // the wipe began
	WipeFailed    = "failed"    // the wipe began, a step failed: retried at Wipe.NextTry
)

// Due is when r's wipe runs: WipeAt, or the end of its grace when that is
// later. Zero for a record that isn't waiting for a wipe (deleting,
// restoring, failed) — and for one wiping, Wipe.Began says when it began.
func Due(r *Record) time.Time {
	if r == nil || r.State != Deleted || r.WipeAt.IsZero() {
		return time.Time{}
	}
	if !r.OverdueSince.IsZero() {
		if g := r.OverdueSince.Add(Grace); g.After(r.WipeAt) {
			return g
		}
	}
	return r.WipeAt
}

// WipeState is r's wipe state for the routes ("" for a record that waits
// for no wipe).
func WipeState(r *Record) string {
	switch {
	case r == nil:
		return ""
	case r.State == Wiping && r.Wipe != nil && r.Wipe.Error != "":
		return WipeFailed
	case r.State == Wiping:
		return WipeRunning
	case r.State != Deleted:
		return ""
	case !r.OverdueSince.IsZero() && Due(r).After(r.WipeAt):
		return WipeGrace
	}
	return WipeScheduled
}

// MarkOverdue is a start of xbind meeting r: a record still waiting whose
// wipe was due by start — its week passed, or the grace an earlier start
// gave it ended, while xbind was down — waits Grace from this start
// (OverdueSince = start). One inside a grace already keeps it: a restart
// in the middle of the 24 hours doesn't make them longer. It reports
// whether it changed r.
func MarkOverdue(r *Record, start time.Time) bool {
	if r == nil || r.State != Deleted || r.WipeAt.IsZero() {
		return false
	}
	if due := Due(r); due.After(start) {
		return false
	}
	r.OverdueSince = start.UTC()
	return true
}

// ErrPostpone is a postponing out of bounds.
var ErrPostpone = errors.New("postpone by 1 to 30 days")

// PostponeBy moves r's wipe days later than it would run, or than now when
// that is later: an admin who needs more time. A grace ends with it (the
// wipe isn't overdue any more), and a wipe asked at once isn't any more.
func PostponeBy(r *Record, days int, by Who, now time.Time) error {
	if days < 1 || days > MaxPostponeDays {
		return ErrPostpone
	}
	if r.State != Deleted {
		return fmt.Errorf("%w: the record is %s", errNotWaiting, r.State)
	}
	from := Due(r)
	base := from
	if now.After(base) {
		base = now
	}
	to := base.Add(time.Duration(days) * 24 * time.Hour).UTC()
	r.Postponed = append(r.Postponed, Postpone{By: by, Days: days, From: from.UTC(), To: to})
	r.WipeAt, r.OverdueSince, r.WipeNow = to, time.Time{}, nil
	return nil
}

var errNotWaiting = errors.New("its wipe isn't waiting")

// AskNow makes r's wipe due at now, asked by who (POST …/wipe, POST
// /tiles/delete {wipe: "now"}): not overdue — it was asked while xbind runs.
func AskNow(r *Record, who Who, now time.Time) {
	w := who
	r.WipeNow, r.WipeAt, r.OverdueSince = &w, now.UTC(), time.Time{}
}
