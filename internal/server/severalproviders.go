package server

import (
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// severalproviders.go — GET /agent/providers for a session on several tiles
// (D441): `&tiles=<p>`, repeated, names the tiles beside cwd's, and a coding
// agent is offered where each of them allows it. What a start is held to is
// internal/term's own gate; this says it before the start.

// otherTiles is the tiles beside first that r asks about: registered ones the
// caller may know of, each once. A tile's credential names none.
func (s *Server) otherTiles(r *http.Request, first string) []string {
	p := auth.PrincipalOf(r)
	if first == "" || p.Component != "" {
		return nil
	}
	var out []string
	for _, t := range r.URL.Query()["tiles"] {
		if t = strings.Trim(t, "/"); t != "" {
			t = s.sessionTile(t)
		}
		if t != "" && t != first && len(out) < term.MaxTiles && !slices.Contains(out, t) && p.CanReadTile(t) {
			out = append(out, t)
		}
	}
	return out
}

// whyNotOn is why prov can't run in p's session on others too, with the tile
// that keeps it out; "" where each allows it.
func (s *Server) whyNotOn(p auth.Principal, others []string, prov agent.Provider) string {
	for _, t := range others {
		why := ""
		if err := s.Term.HarnessAllowed(p, t, prov.ID); err != nil {
			why = err.Error()
		} else {
			why = s.connectorOnlyWhyNot(p, t, prov)
		}
		if why != "" {
			return t + ": " + why
		}
	}
	return ""
}
