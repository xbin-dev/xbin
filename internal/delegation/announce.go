package delegation

// announce.go — what a person's agent filed in the middle of its turn, to
// be announced when the turn ends (D383; docs/protocol/delegation.md §To be
// announced).
//
// The agent can still withdraw or replace what it filed until its turn
// ends (D265, D381), so a notification on the person's phone that lets them
// decide it mid-turn may decide something about to change. A filing that
// says so (`?announce=turn`) is listed at once, as any other — and carries
// AnnounceBy, the time by which xbind announces it itself; the agent's
// backend announces it earlier, at its turn's end. Announcing clears the
// mark: the notification then goes as it would have at filing. Only the
// agent session that filed a thing announces it, and announcing only ever
// brings the notification forward — it decides nothing, withdraws nothing
// and grants nothing.

import (
	"errors"
	"slices"
	"time"
)

var errAnnounced = errors.New("announced already")

// AnnounceBound is how long a thing filed to be announced waits for its
// agent's word before xbind announces it itself: long enough for a turn
// that keeps working after it filed (a tool may run 2 minutes; a research
// sub-agent several), short enough that an agent that stopped without a
// word — a crashed backend — doesn't keep a person's approval from their
// phone for long.
const AnnounceBound = 10 * time.Minute

// Announce clears the announce mark of user's requests reqIDs and change
// sets setIDs, each only where own(agent, session) — the holder and the
// agent session that filed it — says it is the caller's own. → the ids that
// are the caller's own (marked still or not: nothing of theirs waits to be
// announced any more), and every other id: never filed, another person's
// or another agent's, another conversation's — one answer for all.
func (s *Store) Announce(user string, reqIDs, setIDs []string, own func(agent, session string) bool) (reqs, sets, unknown []string, err error) {
	if s == nil {
		return nil, nil, nil, ErrNoStore
	}
	if len(reqIDs) > 0 {
		p := s.lock(user)
		doc, _, rerr := s.requests(p, user)
		if rerr != nil {
			p.mu.Unlock()
			return nil, nil, nil, rerr
		}
		changed := false
		for _, id := range reqIDs {
			i := slices.IndexFunc(doc.Requests, func(r Request) bool { return r.ID == id })
			if i < 0 || !own(doc.Requests[i].Agent, doc.Requests[i].Session) {
				unknown = append(unknown, id)
				continue
			}
			if !doc.Requests[i].AnnounceBy.IsZero() {
				doc.Requests[i].AnnounceBy, changed = time.Time{}, true
			}
			reqs = append(reqs, id)
		}
		if changed {
			err = s.saveRequests(p, user, doc)
		}
		p.mu.Unlock()
		if err != nil {
			return nil, nil, nil, err
		}
	}
	for _, id := range setIDs {
		cs, uerr := s.UpdateChangeSet(user, id, func(cs *ChangeSet) error {
			switch {
			case cs.From != "" || !own(cs.Agent, cs.Session):
				return ErrNoChangeSet // another person's ask, an undo set, another agent's or conversation's
			case cs.AnnounceBy.IsZero():
				return errAnnounced // nothing to write
			}
			cs.AnnounceBy = time.Time{}
			return nil
		})
		switch {
		case uerr == ErrNoChangeSet:
			unknown = append(unknown, id)
		case uerr == errAnnounced:
			sets = append(sets, cs.ID)
		case uerr != nil:
			return reqs, sets, unknown, uerr
		default:
			sets = append(sets, cs.ID)
		}
	}
	return reqs, sets, unknown, nil
}

// Anyone is Announce's own for xbind itself: the bound passed, or the agent
// stopped (its turn ended without a word).
func Anyone(string, string) bool { return true }
