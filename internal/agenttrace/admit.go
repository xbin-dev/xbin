package agenttrace

// admit.go — who may read a session's kept model requests: its own person,
// signed in as themselves. A capture holds a coding agent's whole context —
// its prompt, every file it read, every tool's output — so the rule is
// narrower than who may follow a session or open its history:
//
//   - no admin pass: a workspace admin reads only their own sessions'
//     (term's adminPass does not reach captures);
//   - no view-as: an admin viewing the workspace as a person reads none of
//     theirs;
//   - no tile's credential and no session's: a frame, a backend, a cron
//     delivery, a terminal's or agent session's token, an LLM key, a
//     person's workspace agent acting for them — none reads one, its own
//     session's included (an agent must not read what was sent to it, and a
//     tile must not read what its sessions sent);
//   - the account, not only its id: a later account under the same id
//     reads nothing of an earlier one's.
//
// The route (term's ConnectorTraceAdmit) decides first whether the reader
// may reach the session at all — a live one's creator, an ended one in
// their own history — and asks Admit last; Source answers only for what an
// admission found.

import (
	"errors"
	"fmt"

	"github.com/xbin-dev/xbin/internal/auth"
)

// ErrNotKept: nothing of the session's model requests is kept.
var ErrNotKept = errors.New("nothing of this session's model requests is kept")

// ErrNotReader refuses a reader who is not the session's own person
// signed in as themselves (Is ErrForbidden of the caller's choosing:
// errors.Is(err, ErrNotReader)).
var ErrNotReader = errors.New("the model requests an agent session sent are its person's alone")

// OwnerUser is the connector's name for the root token's person.
const OwnerUser = "owner"

// MayRead is the rule: p may read the kept model requests of a session of
// user's (the connector's name of its person: OwnerUser for the root
// token's).
func MayRead(p auth.Principal, user string) error {
	switch {
	case user == "":
		return fmt.Errorf("%w: it names no person", ErrNotReader)
	case p.ReadOnly():
		return fmt.Errorf("%w: viewing the workspace as someone reads none of theirs", ErrNotReader)
	case p.Component != "" || p.Agent != "" || p.Partition != "":
		return fmt.Errorf("%w: a tile's credentials, or an agent acting for a person, read none", ErrNotReader)
	}
	switch p.Via {
	case "session", "device", "app": // a person, signed in
		if user != OwnerUser && p.UserID == user && !p.Owner {
			return nil
		}
	case "bearer", "cookie": // the root token
		if user == OwnerUser && p.Owner && p.UserID == "" {
			return nil
		}
	default: // terminal, llm, instance, frame, cron, delegate, …: never
		return fmt.Errorf("%w: a session's or a tile's credentials read none (only its person, signed in)", ErrNotReader)
	}
	return fmt.Errorf("%w: an admin's pass does not reach them", ErrNotReader)
}

// Admit decides whether p may read session id's kept model requests,
// whose file is path when the session has ended (a running session's is
// known), against the capture's own header: its person and their
// account. It is asked last, after the route's own gate. Admitted, an
// ended session's capture is the Source's to serve from then on.
// ErrNotKept when nothing is kept; ErrNotReader (wrapped) when p may not.
func (s *Store) Admit(p auth.Principal, id, path string) error {
	if s == nil || !validID(id) {
		return ErrNotKept
	}
	s.mu.Lock()
	c := s.live[id]
	if c == nil {
		c = s.ended[id]
	}
	s.mu.Unlock()
	var h header
	switch {
	case c != nil:
		if c.dropped.Load() {
			return ErrNotKept
		}
		h, path = c.hdr, c.path
	case path == "" || !s.under(path):
		return ErrNotKept
	default:
		var err error
		if h, err = readHeader(path); err != nil || h.ID != id {
			return ErrNotKept
		}
	}
	if err := MayRead(p, h.User); err != nil {
		return err
	}
	if h.User != OwnerUser && s.o.Person != nil {
		if stamp, ok := s.o.Person(h.User); !ok || stamp != h.Stamp {
			return fmt.Errorf("%w: they were kept for an earlier account of this id", ErrNotReader)
		}
	}
	if c == nil {
		s.Admitted(id, path)
	}
	return nil
}
