package term

// sesslimit.go — the limits on open sessions (D320, internal/sesslimits):
// terminals and agent sessions are one pool, counted per person by whose
// home a session mounts (homeKey: the account id, "owner" for the root
// token — a person like any other here) — a tile agent a workspace agent
// starts counts for its person. Every cap that applies holds at open: the
// workspace's total, the person's limit in the workspace and, on a tile an
// org owns, the person's limit on that org's tiles. A session counts on
// the org that owns its tile NOW (a tile moved to another org moves its
// open sessions with it); nothing here ever ends a session — a limit
// lowered below what is open only refuses the next one.

import (
	"fmt"
	"slices"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sesslimits"
)

// SessionLimits answers what the governors set (the broker, wired by
// boot). nil: xbin's built-in limits (32 per person, 64 together).
type SessionLimits interface {
	// SessionCaps is what applies to a new session of person userID ("" the
	// root token) on tile: the workspace's caps, and the owning org's.
	SessionCaps(userID, tile string) sesslimits.Caps
	// TileOrg is the org that owns tile now ("" none).
	TileOrg(tile string) string
}

// OpenSession is one live session as the limits count it: whose home it
// mounts and the tile it is on.
type OpenSession struct {
	HomeKey, Tile string
	// Others are the tiles beside it, of a session on several: it is one
	// session, and one on the tiles of each org that owns one of them.
	Others []string
}

// Orgs is the orgs whose limit counts s, each once: of is an org by a tile
// it owns ("" none).
func (s OpenSession) Orgs(of func(tile string) string) []string {
	var out []string
	for _, t := range append([]string{s.Tile}, s.Others...) {
		if org := of(t); org != "" && !slices.Contains(out, org) {
			out = append(out, org)
		}
	}
	return out
}

// OpenSessions lists every live session for counting (the limits' views).
func (m *Manager) OpenSessions() []OpenSession {
	return m.openSessionsBut(nil)
}

func (m *Manager) openSessionsBut(but *Session) []OpenSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OpenSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s != but {
			out = append(out, OpenSession{HomeKey: s.homeKey, Tile: s.onTileOrCwd(), Others: otherNames(s.others)})
		}
	}
	return out
}

// capsFor is what applies to userID opening a session on tile.
func (m *Manager) capsFor(userID, tile string) sesslimits.Caps {
	if m.SessionLimits == nil {
		return sesslimits.DefaultCaps()
	}
	return m.SessionLimits.SessionCaps(userID, tile)
}

// personLimit is p's limit in the workspace: what D311's limits on the
// sessions a terminal's token opens follow (sessiontoken.go).
func (m *Manager) personLimit(p auth.Principal) int {
	return m.capsFor(p.UserID, p.Component).Person.Value
}

// admitSession is the limits' answer to o's new session on tile: nil, or
// the refusal wrapped in errLimit (the API's 409; a terminal socket's 400).
func (m *Manager) admitSession(o *openOpts, tile string) error {
	if o.traceRead { // no session: a past session's trace reader, bounded on its own (tracehist.go)
		return nil
	}
	if r := m.limitRefusal(o.userID, o.homeKey, tileSet{first: tile, others: otherNames(o.others)}, nil, nil); r != nil {
		return fmt.Errorf("%w%w", r, errLimit)
	}
	return nil
}

// SessionRefusal is the limit a new session of p's on tile would meet now
// (D320) — nil when none: what a caller asks that must say so before it
// opens one (a workspace agent's start, which then looks at its own
// finished sessions: D321). The open itself judges again (admitSession).
// others: the tiles beside it, of a session on several.
func (m *Manager) SessionRefusal(p auth.Principal, tile string, others ...string) *sesslimits.Refusal {
	return m.limitRefusal(p.UserID, HomeKey(p), tileSet{first: tile, others: others}, nil, nil)
}

// SessionRefusalAfter is SessionRefusal of a session on tiles once p's
// sessions of more, each its tiles, are open too: a plan's start line,
// judged with the starts the lines before it would open (D329).
func (m *Manager) SessionRefusalAfter(p auth.Principal, tiles []string, more [][]string) *sesslimits.Refusal {
	if len(tiles) == 0 {
		return nil
	}
	return m.limitRefusal(p.UserID, HomeKey(p), tileSet{first: tiles[0], others: tiles[1:]}, more, nil)
}

// limitRefusal counts homeKey's sessions — and one more on the tiles of each
// of more, and without but, the one a restart ends — against what applies
// to userID opening one on set: the person's limit and the workspace's once,
// and each org's that owns one of its tiles.
func (m *Manager) limitRefusal(userID, homeKey string, set tileSet, more [][]string, but *Session) *sesslimits.Refusal {
	all := m.openSessionsBut(but) // (never under m.mu below: the broker's answers take the users store's lock)
	for _, t := range more {
		all = append(all, OpenSession{HomeKey: homeKey, Tile: t[0], Others: t[1:]})
	}
	orgOf := map[string]string{}
	org := func(tile string) string {
		if m.SessionLimits == nil {
			return ""
		}
		o, ok := orgOf[tile]
		if !ok {
			o = m.SessionLimits.TileOrg(tile)
			orgOf[tile] = o
		}
		return o
	}
	person, inOrg := 0, map[string]int{}
	for _, s := range all {
		if s.HomeKey != homeKey {
			continue
		}
		person++
		for _, o := range s.Orgs(org) {
			inOrg[o]++
		}
	}
	asked := map[string]bool{}
	for _, t := range set.all() {
		caps := m.capsFor(userID, t)
		if asked[caps.Org.ID] {
			continue
		}
		asked[caps.Org.ID] = true
		if r := caps.Check(len(all), person, inOrg[caps.Org.ID]); r != nil {
			return r
		}
	}
	return nil
}
