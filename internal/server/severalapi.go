package server

import "net/http"

// severalapi.go — sessions on several tiles over HTTP (D441,
// internal/term/several.go, docs/protocol/agents.md).

// noDelegateTiles refuses `tiles` in a workspace agent's start: a card shows
// its person one tile, and every rule such a start is held to is asked of
// that one.
const noDelegateTiles = `the member "tiles" is not a workspace agent's to send: it starts a session on one tile, and its person starts one on several`

// defaultOn is defaultFor for a start that names tiles: the coding agent
// each of them allows, as GET /agent/providers?tiles= lists them.
func (s *Server) defaultOn(r *http.Request, cwd string, tiles []string) string {
	if len(tiles) > 0 {
		r = r.Clone(r.Context())
		q := r.URL.Query()
		q["tiles"] = tiles
		r.URL.RawQuery = q.Encode()
	}
	return s.defaultFor(r, cwd)
}
