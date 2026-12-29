package server

import (
	"net/http"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// agentllm.go — what GET /agent/providers says about the workspace's LLM
// connector (D226 part 2, term/llmhook.go): per provider, whether a session
// of the caller's would run on the connector, on their own sign-in, or
// needs one — so a launcher can say it before the session opens.

// providerRow is a catalog row with what the route adds to it: why the
// harness can't start on the tile asked about (D229: ?all=1), and its `llm`
// member. With neither it marshals exactly as the catalog's (the route's
// golden).
type providerRow struct {
	agent.Provider
	Unavailable string            `json:"unavailable,omitempty"`
	LLM         *term.ProviderLLM `json:"llm,omitempty"`
	// Saved: the caller's saved sign-in for the harness (D230), when they
	// have one — and whether a session of theirs on the tile asked about
	// would get it.
	Saved *providerSaved `json:"saved,omitempty"`
	// Savable: xbind keeps sign-ins for this harness and the caller is a
	// person who may save one (GET /agent/signins has the rest).
	Savable bool `json:"savable,omitempty"`
	// Version is what a new session of the harness runs, as people read
	// it — its CLI's version (D339): the workspace's managed release, else
	// the base image's. Absent when unknown (no managed versions here, or
	// a base that doesn't say).
	Version string `json:"version,omitempty"`
	// Hidden: the caller — a person, in their own session — doesn't want
	// it offered to them (agent/prefs harnesses.<id>.hidden, D340).
	// Presentation only: a start that names it still works.
	Hidden bool `json:"hidden,omitempty"`
	// Default: the coding agent a start that names none opens on, for the
	// caller here (defaultProvider, D342) — one row at most.
	Default bool `json:"default,omitempty"`
}

// withHarnessFacts is rows with each one's version and, for a person in
// their own session, hidden; rows as they are where there are neither.
func (s *Server) withHarnessFacts(r *http.Request, rows []providerRow) []providerRow {
	p := auth.PrincipalOf(r)
	var hidden map[string]bool
	if s.AgentPrefs != nil && prefsReader(p) {
		for id, h := range s.AgentPrefs.Get(p.UserID).Harnesses {
			if h.Hidden {
				if hidden == nil {
					hidden = map[string]bool{}
				}
				hidden[id] = true
			}
		}
	}
	for i := range rows {
		rows[i].Version = s.Harnesses.Version(rows[i].ID)
		rows[i].Hidden = hidden[rows[i].ID]
	}
	return rows
}

// prefsReader: p is a person in their own session — whom GET /agent/prefs
// answers (agentPrefsPerson).
func prefsReader(p auth.Principal) bool {
	return p.UserID != "" && p.Component == "" && !p.ReadOnly() && p.Agent == "" &&
		p.Via != "terminal" && p.Via != "instance" && p.Via != "frame"
}

// providerSaved is a provider row's `saved`: the person's default saved
// sign-in for the harness — metadata, never a secret.
type providerSaved struct {
	// (id, name and kind are left out for a person's workspace agent: it
	// learns that one exists, nothing of it)
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Kind      string `json:"kind,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	// Inject: a session of the caller's on the tile would run on it. false:
	// Why says why it would be left out.
	Inject bool   `json:"inject"`
	Why    string `json:"why,omitempty"`
	// Trust: it is left out because the tile's source isn't only the
	// caller's own and they haven't said they trust it — the question
	// xbin's sign-in card asks (D230).
	Trust *term.SigninTrust `json:"trust,omitempty"`
}

// withAgentLLM is rows with each one's `llm`, while the workspace's LLM
// connector is offered to agent sessions; rows as they are otherwise. tile
// is the tile the session would open on ("" none: the caller named none,
// or one they can't read); others the tiles beside it.
func (s *Server) withAgentLLM(r *http.Request, tile string, rows []providerRow, others ...string) []providerRow {
	if s.Term == nil {
		return rows
	}
	p := auth.PrincipalOf(r)
	provs := make([]agent.Provider, len(rows))
	for i, row := range rows {
		provs[i] = row.Provider
	}
	llm := s.Term.AgentLLM(p.UserID, s.Term.LoginKey(p, tile), tile, provs, others...) // the home a session there mounts
	for i := range rows {
		rows[i].LLM = llm[rows[i].ID]
		rows[i].Saved = s.providerSaved(p, tile, rows[i].Provider, rows[i].LLM)
		rows[i].Savable = s.Signins != nil && len(rows[i].Keys) > 0 && s.signinsAvail().OK && p.UserID != "" && p.Component == "" && !p.ReadOnly() && p.Agent == ""
		if sv, l := rows[i].Saved, rows[i].LLM; sv != nil && sv.Inject && l != nil && (l.Use == "signin" || l.Use == "own-first") {
			l.Use = "own" // their saved sign-in is their own: it serves
		}
	}
	return rows
}

// providerSaved is p's saved sign-in for prov and whether a session of
// theirs on tile would get it (term's SigninPreview: the one rule); nil
// when they have none, or xbind keeps none.
func (s *Server) providerSaved(p auth.Principal, tile string, prov agent.Provider, llm *term.ProviderLLM) *providerSaved {
	if s.Term == nil || s.Signins == nil || !s.signinsAvail().OK {
		return nil
	}
	if p.Agent != "" {
		// a person's workspace agent reads this route too: it learns that a
		// saved sign-in exists — never its label, its kind, or who can
		// change the tile. (A session it starts has one only by the
		// person's tick on that start's approval.)
		if sg, err := s.Signins.Peek(p.UserID, prov.ID, ""); err == nil && sg != nil {
			return &providerSaved{}
		}
		return nil
	}
	sg, why, trust := s.Term.SigninPreview(p, tile, prov, llm != nil && llm.Forced)
	if sg == nil {
		return nil
	}
	return &providerSaved{ID: sg.ID, Name: sg.Name, Kind: sg.Kind, ExpiresAt: sg.ExpiresAt, Inject: why == "", Why: why, Trust: trust}
}
