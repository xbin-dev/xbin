package server

// delegateseveral.go — what a person's workspace agent may know of a session
// on several tiles, and do with it (D441, internal/term/several.go;
// docs/protocol/delegation.md §Agent sessions on several tiles).
//
// It is one session, and every rule that asks about "the session's tile" is
// asked of each of its tiles: the person's level, the conversation's scope,
// the tile's agent level, the rules of the orgs it is under. One that
// doesn't pass hides the whole session — its row, its events, its log, what
// it changed, its messages, its end — since any of them may hold that tile's
// code. A session that is shown taints the conversation with the orgs of all
// its tiles. No refusal names the tile that keeps a session hidden: that
// there is such a tile is already more than the conversation may know.

import (
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
)

// tilesOf is every tile of session si, its first (as the registry has it)
// first; a session on one tile's alone.
func (s *Server) tilesOf(si term.SessionInfo) []string { return s.allTiles(si.Cwd, si.Tiles) }

// pastTilesOf is tilesOf of a past session.
func (s *Server) pastTilesOf(m term.HistoryMeta) []string { return s.allTiles(m.Cwd, m.Tiles) }

func (s *Server) allTiles(cwd string, named []string) []string {
	out := []string{s.sessionTile(cwd)}
	if len(named) > 1 {
		out = append(out, named[1:]...)
	}
	return out
}

// severalOnly is tiles where they are more than one, else nil: what an
// answer, a request and a log row say of a session on several tiles, and
// nothing of one.
func severalOnly(tiles []string) []string {
	if len(tiles) < 2 {
		return nil
	}
	return tiles
}

// besideOf is the tiles beside the first of the session — live or past — a
// delegate's request names by the path below /api/xbin/ (rest); nil for any
// other request, and for a session on one tile.
func (s *Server) besideOf(p auth.Principal, rest string) []string {
	seg := strings.Split(rest, "/")
	if len(seg) < 3 || s.Term == nil {
		return nil
	}
	var tiles []string
	switch seg[0] + "/" + seg[1] {
	case "term/sessions", "delegate/term-sessions":
		info, _ := s.Term.Info(seg[2])
		tiles = info.Tiles
	case "agent/history":
		if meta, err := s.Term.HistoryMeta(term.HistoryOf(p), seg[2]); err == nil {
			tiles = meta.Tiles
		}
	}
	if len(tiles) < 2 {
		return nil
	}
	return tiles[1:]
}

// tilesRefusal is why p's conversation (h; has: there is a handle) may not
// have what is on tiles, all of them together ("" it may): one that isn't
// there or p can't read (hidden: nothing of it is said, or logged), one
// outside the conversation's scope, one whose orgs keep the agent out.
func (s *Server) tilesRefusal(p auth.Principal, h delegation.AgentSession, has bool, tiles []string) (refusal, msg string, hidden bool) {
	for _, t := range tiles {
		if s.tileHidden(p, t) {
			return "tile", noTileFor(p.UserID), true
		}
	}
	for _, t := range tiles {
		if has && !s.inSessionScope(h, t) {
			return "hidden", hiddenByScopeOf(p.UserID, len(tiles)), false
		}
	}
	for _, t := range tiles {
		if err := s.agentPolicy().TileAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: t, Model: p.AgentModel}); err != nil {
			return "tile", err.Error(), false
		}
	}
	return "", "", false
}

// hiddenByScopeOf is hiddenByScope for what is on n tiles.
func hiddenByScopeOf(user string, n int) string {
	if n < 2 {
		return hiddenByScope(user)
	}
	return "hidden by you: one of its tiles is outside what " + user + " let this conversation see (the session's scope)"
}

// hidesFor reports whether tile is left out of what p, a delegate, is shown
// — without marking the conversation, as delegateHides does for a tile that
// is shown.
func (s *Server) hidesFor(p auth.Principal, tile string) bool {
	if p.Agent == "" {
		return false
	}
	if h, ok := s.handleOf(p); ok && !s.inSessionScope(h, tile) {
		return true // hidden by the person: outside the conversation's scope
	}
	return s.agentPolicy().TileAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: tile, Model: p.AgentModel}) != nil
}

// delegateHides reports whether a listing leaves tile out for p: p is a
// delegate, and the tile's org's agent rules don't let the agent in (on the
// model it is on). Everyone else sees every row they always did.
func (s *Server) delegateHides(p auth.Principal, tile string) bool {
	if s.hidesFor(p, tile) {
		return true
	}
	s.taint(p, tile) // a row that is shown is that tile's orgs' data in the conversation
	return false
}

// DelegateHides is delegateHides for the listings other packages serve.
func (s *Server) DelegateHides(p auth.Principal, tile string) bool { return s.delegateHides(p, tile) }

// delegateHidesAny is delegateHides of a session on tiles: one that is left
// out leaves the session out, and the orgs of a hidden session's other tiles
// mark nothing.
func (s *Server) delegateHidesAny(p auth.Principal, tiles []string) bool {
	if slices.ContainsFunc(tiles, func(t string) bool { return s.hidesFor(p, t) }) {
		return true
	}
	for _, t := range tiles {
		s.taint(p, t)
	}
	return false
}

// onTile reports whether session si has tile among its tiles.
func (s *Server) onTile(si term.SessionInfo, tile string) bool {
	return slices.Contains(s.tilesOf(si), tile)
}

// withTilesOf is m, an answer about what is on tiles, saying so where they
// are several.
func withTilesOf(m map[string]any, tiles []string) map[string]any {
	if len(tiles) > 1 {
		m["tiles"] = tiles
	}
	return m
}
