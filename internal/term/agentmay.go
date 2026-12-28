package term

// agentmay.go — who may use a session's own API routes (out of agent.go,
// which is at its size budget).

import (
	"fmt"

	"github.com/xbin-dev/xbin/internal/auth"
)

// MayDrive is the gate on the per-session API routes: the creator (while
// still terminal-level on the tile — the reattach rule) or an admin — but
// on a partitioned tile never an admin in another person's session, nor an
// admin viewing as its person (PD-09: their agent's sandbox holds that
// person's terminal token). ErrNoSession for an unknown id, ErrForbidden
// otherwise.
func (m *Manager) MayDrive(id string, p auth.Principal) error {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return ErrNoSession
	}
	if s.several() { // its person's alone, on each of its tiles (several.go)
		if why := m.severalBar(s, p); why != "" {
			return fmt.Errorf("%w: %s", ErrForbidden, why)
		}
		return nil
	}
	if why := m.viewAsBarred(s, p); why != "" {
		return fmt.Errorf("%w: %s", ErrForbidden, why)
	}
	if m.adminPass(s, p) {
		return nil
	}
	if s.homeKey != HomeKey(p) {
		if p.IsAdmin() {
			return fmt.Errorf("%w: %s", ErrForbidden, notYours(m.tileOf(s)))
		}
		return fmt.Errorf("%w: session belongs to another user", ErrForbidden)
	}
	if !p.CanTerminalTileVia(m.tileOf(s)) {
		return fmt.Errorf("%w: terminal access to this tile was revoked", ErrForbidden)
	}
	return nil
}
