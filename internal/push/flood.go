package push

// flood.go — POST /notify past a tile's flood bound (D347: "past them a
// notification is stored quiet, never lost, and the agent is told why").
// Limits.Tile is what a tile sends as it asks (a backend: per tile; a
// frontend or terminal: per tile and person); past it, up to
// Limits.TileQuiet more are stored as quiet rows — no push, no pop-up, no
// badge, waiting for nobody — and the caller is told so with the numbers
// (202 {level: "quiet", limited: true, why}); past both a call is refused
// (429 + Retry-After) with words that say so. The bound is the inbox's
// quiet budget for one source (120 an hour, inbox.DefaultBudgets.Quiet):
// what a tile stores past its bucket never outgrows what the inbox keeps
// of one source as rows before it folds the rest into "N more". Both
// buckets are spent before the reader check, so a tile still cannot probe
// who reads it without bound. Only with an inbox (without one there is no
// quiet to keep), and not for the person's workspace agent (its notices
// are xbind's words: refused past the bucket, as before).

import (
	"fmt"
	"time"
)

// quietLimiter is TileQuiet's buckets; nil (none: refused past Tile, as
// before) for a zero rate.
func quietLimiter(r Rate, now func() time.Time) *limiter {
	if r.PerHour <= 0 || r.Burst <= 0 {
		return nil
	}
	return newLimiter(r, now)
}

// floodAdmit spends key's token: as asked (ok), past the flood bound and
// stored quiet (ok, over — only when quietOK), or refused (wait: until
// either bucket has one again).
func (s *Service) floodAdmit(key string, quietOK bool) (ok, over bool, wait time.Duration) {
	ok, wait = s.tile.allow(key)
	if ok {
		return true, false, 0
	}
	if s.quiet == nil || !quietOK {
		return false, false, wait
	}
	if ok, w := s.quiet.allow(key); ok {
		return true, true, 0
	} else if w < wait {
		wait = w
	}
	return false, false, wait
}

func rateText(r Rate) string { return fmt.Sprintf("%g at once, %g an hour", r.Burst, r.PerHour) }

// floodWords: what the person's row says of a notification past the flood
// bound (name: the tile, in xbind's words), and what its caller is told.
func (s *Service) floodWords(name string) (person, caller string) {
	l := s.o.Limits
	person = fmt.Sprintf("Stored as quiet: %s sent more notifications than xbin pushes from one tile (%s); past that they are kept here without a push.", name, rateText(l.Tile))
	caller = fmt.Sprintf("this tile sent more than xbin's flood bound (%s), so it was stored quiet: not pushed, not counted. Up to %g more an hour are kept like this; past that they are refused",
		rateText(l.Tile), l.TileQuiet.PerHour)
	return person, caller
}

// floodRefusal is the 429's words past both buckets.
func (s *Service) floodRefusal() string {
	l := s.o.Limits
	if s.quiet == nil {
		return fmt.Sprintf("this tile is sending too many notifications (xbin's bound: %s); this one was refused, not stored", rateText(l.Tile))
	}
	return fmt.Sprintf("this tile is past xbin's flood bound (%s as asked, then %s kept quiet); this one was refused, not stored",
		rateText(l.Tile), rateText(l.TileQuiet))
}
