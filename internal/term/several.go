package term

// several.go — a session on several tiles (D441, plans/multi-tile-agent.md):
// a terminal or an agent session that has the source of more tiles than the
// one it was started from, read-write, and a credential of each. Everything
// else is what a session on one tile is. The set is fixed when the session
// starts, as the sandbox, the tokens and the targets are.
//
// The FIRST tile is the one it was started from (Session.tile). It stands
// for the session wherever one tile has to: the start directory, the dev
// layer, the fresh home, the sandbox's row, its notifications. The OTHERS
// are beside it, each with its own token, target and partition.
//
// Every question asked of "the session's tile" has one of five answers
// here, and a new one has to pick its own (TestReadersOfASessionsTile):
//
//   - each tile has to pass: whatever admits (gateTiles, severalBar, the
//     home, the sign-in, the network, the coding agent, the model);
//   - any tile matches: whatever ends a session, or finds the sessions on a
//     tile (onTile);
//   - the first stands for it (above);
//   - one a tile: the read-write bind, the token, the credential git uses,
//     the hold, the snapshots;
//   - once, and once for each org: the limits on open sessions.
//
// It is its person's alone (severalBar): no admin's pass, no view-as, no
// tile's credential but its own — not even another terminal's on its first
// tile, which could otherwise have an agent write all the others. Their
// workspace agent reaches it as their other sessions (severaldelegate.go).

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// MaxTiles is the most tiles one session may have.
const MaxTiles = 50

// tileSet is the tiles a session is on.
type tileSet struct {
	first  string
	others []string // sorted, never the first; nil for a session on one tile
}

// several reports more than one tile.
func (t tileSet) several() bool { return len(t.others) > 0 }

// all is every tile, the first first.
func (t tileSet) all() []string { return append([]string{t.first}, t.others...) }

// has reports whether tile is one of them.
func (t tileSet) has(tile string) bool { return t.first == tile || slices.Contains(t.others, tile) }

// named is the set as an answer names it: nil for a session on one tile,
// which says nothing of tiles anywhere.
func (t tileSet) named() []string {
	if !t.several() {
		return nil
	}
	return t.all()
}

// otherTile is one of the tiles beside a session's first: what the session
// keeps of the first in fields of its own (Session.token, target, part).
type otherTile struct {
	tile   string
	token  string        // its terminal token; "" without the tile API
	target sessionTarget // its target deployment
	part   sessionPart   // its partition on a partitioned tile
}

func otherNames(others []otherTile) []string {
	if len(others) == 0 {
		return nil
	}
	out := make([]string, len(others))
	for i, o := range others {
		out[i] = o.tile
	}
	return out
}

// set is the tiles of o's session; rel is its directory.
func (o openOpts) set(rel string) tileSet {
	return tileSet{first: o.onTile(rel), others: otherNames(o.others)}
}

// several reports a session with more tiles than its first.
func (s *Session) several() bool { return len(s.others) > 0 }

// set is s's tiles as they were when it started.
func (s *Session) set() tileSet {
	return tileSet{first: s.onTileOrCwd(), others: otherNames(s.others)}
}

// setOf is s's tiles, its first as the registry has it (tileOf).
func (m *Manager) setOf(s *Session) tileSet {
	return tileSet{first: m.tileOf(s), others: otherNames(s.others)}
}

// other is what s keeps of tile beside its first; nil for its first, and
// for a tile it hasn't.
func (s *Session) other(tile string) *otherTile {
	for i := range s.others {
		if s.others[i].tile == tile {
			return &s.others[i]
		}
	}
	return nil
}

// tokens are the terminal tokens of s, one for each tile with the tile API,
// the first tile's first.
func (s *Session) tokens() []string {
	var out []string
	if s.token != "" {
		out = append(out, s.token)
	}
	for i := range s.others {
		if t := s.others[i].token; t != "" {
			out = append(out, t)
		}
	}
	return out
}

// tokenOn is s's token of tile ("" none).
func (s *Session) tokenOn(tile string) string {
	if o := s.other(tile); o != nil {
		return o.token
	}
	if tile == s.onTileOrCwd() {
		return s.token
	}
	return ""
}

// hasRef reports whether ref (auth.Principal.TermRef) names one of s's own
// tokens.
func (s *Session) hasRef(ref string) bool {
	if ref == "" {
		return false
	}
	return slices.ContainsFunc(s.tokens(), func(t string) bool { return auth.TerminalRef(t) == ref })
}

// openRef is the reference what s's tokens open is counted under: one for
// the session, whichever of its tokens opened it.
func (s *Session) openRef() string {
	if t := s.tokens(); len(t) > 0 {
		return auth.TerminalRef(t[0])
	}
	return ""
}

// TileRefusal is a refusal of a session on several tiles that is about one
// of them. A session on one tile is refused with Err itself.
type TileRefusal struct {
	Tile string
	Err  error
}

func (e *TileRefusal) Error() string { return e.Tile + ": " + e.Err.Error() }
func (e *TileRefusal) Unwrap() error { return e.Err }

// about names tile in err, where the session is on several; err itself for
// a session on one, nil for none.
func (t tileSet) about(tile string, err error) error {
	var named *TileRefusal
	if err == nil || !t.several() || errors.As(err, &named) {
		return err
	}
	return &TileRefusal{Tile: tile, Err: err}
}

// noSuchTile is the refusal of a tile that isn't there and of one the
// caller may not know of, in the same words: which of the two it is is
// nothing they are told.
const noSuchTile = "there is no such tile, or your account doesn't have terminal access to it"

// gateTiles is the tiles beside first of a session p opens that names
// (all of the session's tiles, first among them or not), or the refusal of
// one of them: each is a registered tile of its own (never xbind's own
// trees, a sealed component or a pattern), its directory is reached without
// a link, and p may open a session on it now. ceil is the session whose
// token p carries, when it carries one (tokenCeiling). Nothing is left out:
// one that doesn't pass refuses them all.
func (m *Manager) gateTiles(p auth.Principal, first string, names []string, ceil *Session) ([]string, error) {
	if len(names) > 4*MaxTiles {
		return nil, errTooManyTiles
	}
	var others []string
	for _, name := range names {
		if strings.Trim(name, "/") == first {
			continue
		}
		tile, err := m.gateTile(p, name, ceil)
		if err != nil {
			return nil, &TileRefusal{Tile: strings.Trim(name, "/"), Err: err}
		}
		if tile != first {
			others = append(others, tile)
		}
	}
	slices.Sort(others)
	if others = slices.Compact(others); len(others) >= MaxTiles {
		return nil, errTooManyTiles
	}
	if len(others) == 0 {
		return nil, nil
	}
	if !dirWithoutLink(m.Root, first) {
		return nil, &TileRefusal{Tile: first, Err: errTileLink}
	}
	return others, nil
}

var (
	errTooManyTiles = fmt.Errorf("a session has at most %d tiles", MaxTiles)
	errTileLink     = errors.New("its directory is not one reached without a link")
)

// gateTile is gateTiles for one name.
func (m *Manager) gateTile(p auth.Principal, name string, ceil *Session) (string, error) {
	_, rel, err := util.SafeJoin(m.Root, name)
	if err != nil || rel == "" {
		return "", errors.New(noSuchTile)
	}
	if util.SealedPath(rel) || !util.ComponentPathOK(rel) { // the path says it by itself
		return "", errors.New(m.sessionDir(rel))
	}
	tile, why := m.sessionTile(rel)
	switch {
	case why != "" || !p.CanReadTile(tile):
		return "", errors.New(noSuchTile)
	case !m.mayOpenOn(p, tile, ceil):
		return "", errors.New(noTerminalLevel)
	case !dirWithoutLink(m.Root, tile):
		return "", errTileLink
	}
	return tile, nil
}

// mayOpenOn reports whether p may open a session on tile now: a person by
// their level there; a session's token on its own tile, and on every tile
// of the session it is of (ceil), by the level that session's person has
// there now.
func (m *Manager) mayOpenOn(p auth.Principal, tile string, ceil *Session) bool {
	if p.CanTerminalTileVia(tile) {
		return true
	}
	return sessionToken(p) && ceil != nil && ceil.several() && m.setOf(ceil).has(tile) && p.PersonTerminalTile(tile)
}

// tileThere reports whether tile is a registered tile now.
func (m *Manager) tileThere(tile string) bool {
	got, ok := m.TileOf(tile)
	return ok && got == tile
}

// tilesThere splits recorded — the tiles beside a past session's first —
// into those that are still there and those that are gone.
func (m *Manager) tilesThere(recorded []string) (there, gone []string) {
	for _, t := range recorded {
		if m.tileThere(t) {
			there = append(there, t)
		} else {
			gone = append(gone, t)
		}
	}
	return there, gone
}

// severalBar is why p may not see, attach to, read, prompt or answer s, a
// session on several tiles ("": it may). Its person may, signed in as
// themselves, while they may open a session on each of its tiles that is
// still there; and a token of the session itself, which does with it what
// an ordinary session's does. Nobody else: no admin, nobody viewing as its
// person, and no tile's credential — another session's token on one of its
// tiles, a page's, a backend's. The one session whose token does reach it is
// the one that opened it (`bx agent run`), which has all of its tiles. A
// person's workspace agent passes as they do: what it may know of a session
// and do with it, the delegate gate asks of each tile
// (internal/server/delegateseveral.go).
func (m *Manager) severalBar(s *Session, p auth.Principal) string {
	switch {
	case s.homeKey != HomeKey(p):
		if p.IsAdmin() {
			return "session belongs to another user: it is on several tiles, so an admin can't open it (ending it is allowed)"
		}
		return "session belongs to another user"
	case p.ViewAs():
		return "viewing as someone opens no session of theirs on several tiles"
	case p.Component != "" && !m.severalToken(s, p):
		return "a session on several tiles is opened by its person themselves, not with a tile's credentials or another terminal's token"
	}
	for _, t := range m.setOf(s).all() {
		if m.tileThere(t) && !personTerminal(p, t) {
			return t + ": terminal access to this tile was revoked"
		}
	}
	return ""
}

// severalToken reports whether p is a token of s itself, or of the session
// that opened s.
func (m *Manager) severalToken(s *Session, p auth.Principal) bool {
	if !sessionToken(p) || p.TermRef == "" {
		return false
	}
	if s.hasRef(p.TermRef) {
		return true
	}
	if s.byToken == "" {
		return false
	}
	by := m.minterOf(p)
	return by != nil && by.openRef() == s.byToken
}

// personTerminal reports whether the person p is, or whose session's token
// p is, has terminal level on tile now.
func personTerminal(p auth.Principal, tile string) bool {
	if sessionToken(p) {
		return p.PersonTerminalTile(tile)
	}
	return p.CanTerminalTile(tile)
}

// SeveralOf is what a listener of the session directory needs of session
// id when it is on several tiles: its tiles, and who may see it
// (severalBar). nil, nil for one on a single tile, and for an unknown id.
func (m *Manager) SeveralOf(id string) (tiles []string, sees func(auth.Principal) bool) {
	m.mu.Lock()
	s := m.sessions[id]
	if told := m.leaving[id]; s == nil && len(told) > 0 {
		s = told[0]
	}
	m.mu.Unlock()
	if s == nil || !s.several() {
		return nil, nil
	}
	return m.setOf(s).named(), m.seenBy(s)
}

// seenBy is severalBar as a question an event carries; nil for a session on
// one tile.
func (m *Manager) seenBy(s *Session) func(auth.Principal) bool {
	if !s.several() {
		return nil
	}
	return func(p auth.Principal) bool { return m.severalBar(s, p) == "" }
}

// leave keeps s findable by SeveralOf while the directory's listeners are
// told of a change: a closed session is out of the list by then.
func (m *Manager) leave(s *Session) (done func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.leaving == nil {
		m.leaving = map[string][]*Session{}
	}
	m.leaving[s.ID] = append(m.leaving[s.ID], s) // (one for each change that is being told: a rename may overlap the end)
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.leaving[s.ID] = m.leaving[s.ID][1:]; len(m.leaving[s.ID]) == 0 {
			delete(m.leaving, s.ID)
		}
	}
}

// principalOn is what s's token on tile authenticates as now (its first
// tile's is sessionPrincipal's); false without one.
func (m *Manager) principalOn(s *Session, tile string) (auth.Principal, bool) {
	r, ok := m.Tokens.(terminalResolver)
	tok := s.tokenOn(tile)
	if !ok || tok == "" {
		return auth.Principal{}, false
	}
	return r.TerminalPrincipal(tok)
}
