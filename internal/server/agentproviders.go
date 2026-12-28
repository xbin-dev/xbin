package server

// agentproviders.go — GET /agent/providers: the coding agents this daemon
// can run, what each would run on for the caller (agentllm.go), and the one
// a start that names none opens on (D342: xbin Agent, wherever it is
// available — defaultProvider). POST /term/sessions with no provider starts
// that one.

import (
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// apiAgentProviders lists what this daemon can run — with ?cwd=<tile>, what
// an agent session may run on that tile: the harnesses its orgs and the
// workspace allow, and that can run where the tile's sessions must (D229;
// a harness left out is refused by POST /term/sessions with the reason).
// With &all=1 the rest stay in the list, each carrying `unavailable`: the
// reason — what a launcher shows instead of offering it. A tile the
// caller can't read is answered as no tile: the whole catalog. Each row
// carries `llm`, what a session of the caller's would run on, while the
// workspace has an LLM connector for agent sessions (agentllm.go); exactly
// the catalog's rows otherwise. A coding agent that runs on the connector
// alone (xbin Agent) is unavailable wherever the connector can't serve the
// caller: with a tile, as a harness the tile's rules keep out; with none,
// listed with its `unavailable`. &tiles= (repeated) asks for a session on
// several tiles, cwd's and those: what may run on each of them, a reason
// naming the tile it is of. One row, the one a start that names no
// coding agent opens on, says `default` (defaultProvider).
func (s *Server) apiAgentProviders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	WriteJSON(w, http.StatusOK, s.agentProviderRows(r, q.Get("cwd"), q.Get("all") == "1", q["tiles"]...))
}

// agentProviderRows is GET /agent/providers' answer for cwd (a tile, or a
// directory inside one; "" none), the other tiles of a session on several,
// and all.
func (s *Server) agentProviderRows(r *http.Request, cwd string, all bool, others ...string) []providerRow {
	provs := agent.Providers()
	p := auth.PrincipalOf(r)
	// (a tile's own credentials ask about their tile only: CanReadTile passes
	// every element)
	cwd = strings.Trim(cwd, "/")
	if cwd != "" {
		cwd = s.sessionTile(cwd) // a directory inside a tile: what may run there is the tile's
	}
	var out []providerRow
	if cwd == "" || s.Term == nil || !p.CanReadTile(cwd) || (p.Component != "" && p.Component != cwd) {
		out = make([]providerRow, len(provs))
		for i, pr := range provs {
			out[i] = providerRow{Provider: pr, Unavailable: s.connectorOnlyWhyNot(p, "", pr)}
		}
		cwd = ""
	} else {
		out = make([]providerRow, 0, len(provs))
		others = slices.DeleteFunc(slices.Clone(others), func(t string) bool { return t == cwd || !p.CanReadTile(t) }) // (one the caller may not know of: the start refuses it)
		for _, pr := range provs {
			why := ""
			if err := s.Term.HarnessAllowed(p, cwd, pr.ID); err != nil {
				why = err.Error()
			} else {
				why = s.connectorOnlyWhyNot(p, cwd, pr, others...)
			}
			for _, t := range others {
				if err := s.Term.HarnessAllowed(p, t, pr.ID); err != nil && why == "" {
					why = t + ": " + err.Error()
				}
			}
			switch {
			case why == "":
				out = append(out, providerRow{Provider: pr})
			case all:
				out = append(out, providerRow{Provider: pr, Unavailable: why})
			}
		}
	}
	out = s.withHarnessFacts(r, s.withAgentLLM(r, cwd, out))
	if id := defaultProvider(out, s.savedHarness(p)); id != "" {
		for i := range out {
			out[i].Default = out[i].ID == id
		}
	}
	return out
}

// connectorOnlyWhyNot is why a session of prov — one that runs on the LLM
// connector alone (xbin Agent) — can't start for p on tile ("" none); ""
// for every other coding agent, and where it can.
func (s *Server) connectorOnlyWhyNot(p auth.Principal, tile string, prov agent.Provider, others ...string) string {
	if !prov.ConnectorOnly {
		return ""
	}
	if s.Term == nil {
		return prov.Name + " runs in an agent session, and this xbind runs none"
	}
	return s.Term.ConnectorOnlyWhyNot(personOf(p).UserID, tile, prov, others...)
}

// savedHarness is p's saved default coding agent (agent prefs `harness`:
// Settings, Coding agents' Default, or the launcher's last pick) — "" for
// none, and for anyone but a person in their own session.
func (s *Server) savedHarness(p auth.Principal) string {
	if s.AgentPrefs == nil || !prefsReader(p) {
		return ""
	}
	return s.AgentPrefs.Get(p.UserID).Harness
}

// defaultProvider is the coding agent a start that names none opens on —
// a launcher's (the tile window's, the Agent tab's chooser), `bx agent
// run`'s, POST /term/sessions' with no provider — from rows (a provider
// listing: those with `unavailable` can't start) and the person's saved
// default; "" when nothing can start. The first that applies (D342):
//
//  1. the person's saved default coding agent, when it can start here;
//  2. xbin Agent, when it can start here — its program is there and the
//     workspace's LLM connector serves the person on the tile — and the
//     person hasn't hidden it;
//  3. the first in the catalog's order that can start here and that the
//     person hasn't hidden — what a launcher picked before D342, and so
//     the pick wherever xbin Agent is unavailable;
//  4. the first that can start here.
//
// A person's workspace agent picks by its own rule (defaultHarness), which
// puts xbin Agent in the same place. Clients take this answer — the row's
// `default` — and never decide it themselves.
func defaultProvider(rows []providerRow, saved string) string {
	can := func(r providerRow) bool { return r.Unavailable == "" }
	if saved != "" {
		for _, r := range rows {
			if r.ID == saved && can(r) {
				return r.ID
			}
		}
	}
	for _, r := range rows {
		if r.ID == sdkacp.XbinAgentID && can(r) && !r.Hidden {
			return r.ID
		}
	}
	for _, r := range rows {
		if can(r) && !r.Hidden {
			return r.ID
		}
	}
	for _, r := range rows {
		if can(r) {
			return r.ID
		}
	}
	return ""
}

// defaultFor is the coding agent a start of p's on cwd (and others, of one
// on several tiles) that names none opens on (defaultProvider; "" none can).
func (s *Server) defaultFor(r *http.Request, cwd string, others ...string) string {
	for _, row := range s.agentProviderRows(r, cwd, false, others...) {
		if row.Default {
			return row.ID
		}
	}
	return ""
}
