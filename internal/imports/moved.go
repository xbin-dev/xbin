package imports

// moved.go — an import whose repository moved (the review of 2026-12-07;
// D297 point 3 as it is now). xbind follows a redirect to look, never to
// install unseen, and a record never keeps an address that redirects:
//
//   - a check, an update, a fetch or a settings change that finds the
//     import's address redirecting (gitsrc.ErrMoved: no git run went where
//     it leads) installs nothing: the state gains moved {to, url, since},
//     the tile's managers are told once (an alert and a push, as a held
//     review is), and checks go on — keeping moved.to current, observing
//     nothing as installable, starting no version's wait;
//   - Follow it there (FollowMoved) is a manager's act: the chain resolved
//     again must end where they looked (to), the new address must answer,
//     and the record's spec and URL become it — what it follows, its
//     policy, a hold and its history kept, the old spec remembered on the
//     record so a roll back still reaches the versions it ran there — then
//     it is checked at once;
//   - the old address answering by itself again while the move was never
//     followed stays held, with its own sentence (someone else may hold
//     that name now): Follow the new address, or Stay with the old one
//     (StayMoved), which clears the move and lets updates resume.

import (
	"context"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// movedOf is the move err (gitsrc.ErrMoved) says rec's address made, as
// st keeps it: since the first check that found it, while it is the same
// address's.
func movedOf(rec deployments.ImportRecord, st State, err error, now time.Time) *Moved {
	url := gitsrc.MovedTo(err)
	to := gitsrc.SpecAt(url, rec.Folder)
	if to == "" {
		to = url
	}
	m := &Moved{To: to, URL: url, Since: stamp(now), From: rec.URL}
	if st.Moved != nil && st.Moved.From == rec.URL {
		m.Since = st.Moved.Since
	}
	return m
}

// movedFound records that it's address redirects (err: gitsrc.ErrMoved),
// tells its managers when that is news, and answers the move. checked: a
// check found it — the check's time, and the next, are recorded as a check
// that went through (nothing failed: the address answered).
func (s *Service) movedFound(it deployments.ImportedTile, err error, checked bool) *Moved {
	now := s.clock.Now()
	p := s.policy(it)
	var m *Moved
	news := false
	_, _, _ = s.mutate(it.Tile, &it.Import, func(cur deployments.ImportedTile, st *State) bool {
		m = movedOf(cur.Import, *st, err, now)
		news = st.Moved == nil || st.Moved.URL != m.URL || st.Moved.Again
		st.Moved = m
		if checked {
			st.Check.Last, st.Check.Error, st.Check.Failures = stamp(now), "", 0
			st.Check.Next = time.Time{}
			if cur.Import.Follow.Kind != gitsrc.FollowPin {
				st.Check.Next = NextCheck(now, p.Every, s.WorkspaceID(), it.Tile)
			}
		}
		return true
	})
	if m == nil { // the record changed meanwhile: this answer is of the old one
		return &Moved{To: gitsrc.SpecAt(gitsrc.MovedTo(err), it.Import.Folder), URL: gitsrc.MovedTo(err)}
	}
	if news {
		s.publish(it.Tile, OpMoved, map[string]any{"to": m.To, "url": m.URL})
	}
	if checked {
		s.publishChecked(it, Observation{})
	}
	s.retell(it.Tile)
	return m
}

// movedRefusal refuses an act that would install from rec's address while
// it moved (m).
func movedRefusal(rec deployments.ImportRecord, m *Moved) error {
	text := MovedSentence(rec.Spec, *m)
	if m.Again {
		text += " Follow " + m.To + ", or stay with " + rec.Spec + ", first."
	} else {
		text += " Follow it there first: nothing installs from an address that redirects."
	}
	return &ActError{Refusal: "repository-moved", Text: text, To: m.To}
}

// FollowMoved is Follow it there: the import's address moved, a tile
// manager looked at where it answers now (to, the canonical spec moved.to
// said), and the record follows it there. The chain is resolved again and
// must end at to (else "moved", naming where it ends now); where the old
// address answers by itself again (moved.again), the address the move led
// to is followed — the manager chose it, having looked. The new address
// must answer as a repository that publishes what the import follows.
// Then the record's spec and URL are it (MoveImport), and what the check
// at it found is observed: its versions' waits start now.
func (s *Service) FollowMoved(ctx context.Context, tile, by, to string) (Item, error) {
	ctx, stop := s.bound(ctx)
	defer stop()
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return Item{}, notImported(tile)
	}
	rec := it.Import
	to = strings.TrimSpace(to)
	st := s.snapshot(it)
	_, herr := s.heads(ctx, tile, rec.Source)
	var url string
	switch {
	case gitsrc.MovedTo(herr) != "":
		url = gitsrc.MovedTo(herr)
		s.movedFound(it, herr, false)
	case herr == nil && st.Moved != nil:
		// the old address answers by itself again: no chain leads on, and
		// the manager follows where the move led, having looked at it
		url = st.Moved.URL
	case herr == nil:
		return s.item(tile), refuse("not-moved", "%s answers by itself: there is no other address to follow.", rec.Spec)
	case ctx.Err() != nil:
		return s.item(tile), ctx.Err()
	default:
		return s.item(tile), refuseUnreachable(herr, "%s", sentence(remoteSentence(rec.Source, herr)))
	}
	spec := gitsrc.SpecAt(url, rec.Folder)
	if spec == "" {
		return s.item(tile), refuse("unreachable", "%s answers at an address xbind can't record (%s): follow it by hand, importing it again.", rec.Spec, cut(url, 200))
	}
	if spec != to {
		return s.item(tile), &ActError{Refusal: "moved", To: spec,
			Text: rec.Spec + " answers at " + spec + " now, not " + cut(to, 200) + ", which you looked at: look at it again before following it."}
	}
	next := rec.Source
	next.Spec, next.URL = spec, url
	h, err := s.heads(ctx, tile, next)
	if on := gitsrc.MovedTo(err); on != "" {
		onSpec := gitsrc.SpecAt(on, rec.Folder)
		return s.item(tile), &ActError{Refusal: "moved", To: onSpec,
			Text: spec + " redirects on to " + onSpec + ": look at it again before following it."}
	}
	if err != nil {
		if ctx.Err() != nil {
			return s.item(tile), ctx.Err()
		}
		return s.item(tile), refuseUnreachable(err, "%s can't follow %s: %s.", tile, spec, trimStop(remoteSentence(next, err)))
	}
	moved, err := s.cfg.Plane.MoveImport(ctx, tile, by, rec.URL, next)
	if err != nil {
		return s.item(tile), err
	}
	s.acted(tile)
	now := s.clock.Now()
	p := s.policy(moved)
	var ob Observation
	moved, _, _ = s.mutate(tile, &moved.Import, func(cur deployments.ImportedTile, st *State) bool {
		*st, ob = Observe(cur.Import, *st, h, now) // (Fit forgot the old address's state, its move with it)
		st.Check.Last, st.Check.Error, st.Check.Failures = stamp(now), "", 0
		st.Check.Next = time.Time{}
		if cur.Import.Follow.Kind != gitsrc.FollowPin {
			st.Check.Next = NextCheck(now, p.Every, s.WorkspaceID(), tile)
		}
		return true
	})
	s.publish(tile, OpMoved, map[string]any{"from": rec.Spec, "to": spec, "by": by})
	s.publishChecked(moved, ob)
	s.retell(tile)
	s.Kick() // a version whose wait is none installs now, by the policy
	return s.item(tile), nil
}

// StayMoved is Stay with <old>: the import's old address answers by
// itself again (a check found no redirect there), and a tile manager who
// looked at it keeps it. The move is forgotten and updates resume: what
// the old address publishes now is observed, its waits starting now. An
// address that still redirects is refused ("moved"): staying is for one
// that answers by itself.
func (s *Service) StayMoved(ctx context.Context, tile, by string) (Item, error) {
	ctx, stop := s.bound(ctx)
	defer stop()
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return Item{}, notImported(tile)
	}
	rec := it.Import
	if s.snapshot(it).Moved == nil {
		return s.item(tile), refuse("not-moved", "%s isn't held for a move: there is nothing to stay with.", tile)
	}
	h, herr := s.heads(ctx, tile, rec.Source)
	if gitsrc.MovedTo(herr) != "" {
		m := s.movedFound(it, herr, false)
		return s.item(tile), &ActError{Refusal: "moved", To: m.To,
			Text: rec.Spec + " still redirects to " + m.To + ": follow it there, or stay with " + rec.Spec + " once it answers by itself."}
	}
	if herr != nil {
		if ctx.Err() != nil {
			return s.item(tile), ctx.Err()
		}
		return s.item(tile), refuseUnreachable(herr, "%s", sentence(remoteSentence(rec.Source, herr)))
	}
	s.acted(tile)
	now := s.clock.Now()
	p := s.policy(it)
	var ob Observation
	it, _, fresh := s.mutate(tile, &it.Import, func(cur deployments.ImportedTile, st *State) bool {
		st.Moved = nil
		*st, ob = Observe(cur.Import, *st, h, now)
		st.Check.Last, st.Check.Error, st.Check.Failures = stamp(now), "", 0
		st.Check.Next = time.Time{}
		if cur.Import.Follow.Kind != gitsrc.FollowPin {
			st.Check.Next = NextCheck(now, p.Every, s.WorkspaceID(), tile)
		}
		return true
	})
	if !fresh {
		return s.item(tile), refuse("busy", "%s changed while it was looked at: look at it again.", tile)
	}
	s.publish(tile, OpMoved, map[string]any{"stay": true, "by": by})
	s.publishChecked(it, ob)
	s.retell(tile)
	s.Kick()
	return s.item(tile), nil
}
