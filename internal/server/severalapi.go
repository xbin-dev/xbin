package server

import "net/http"

// severalapi.go — sessions on several tiles over HTTP (D441,
// internal/term/several.go, docs/protocol/agents.md).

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
