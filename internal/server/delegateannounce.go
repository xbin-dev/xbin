package server

// delegateannounce.go — what a person's agent files in the middle of its
// turn is announced when the turn ends (D383; docs/protocol/delegation.md
// §To be announced; delegation/announce.go).
//
// The agent may withdraw or replace what it filed until its turn ends
// (D265), and xbin's chrome holds this turn's filings until then (D381) —
// but a notification on the person's phone offered Deny, Review… and Allow
// once at filing, so a person could decide mid-turn what the agent was
// about to change. xbind keeps no record of the agent's turns; the agent's
// backend runs them. So a filing says it comes from a turn
// (`?announce=turn`): xbind lists it at once as any other — its inbox row,
// the dock, the counts — and holds its notification until the backend says
// the turn ended (POST /delegate/announce), the agent is stopped, or the
// bound passes (delegation.AnnounceBound) and xbind announces it itself.
//
// The mark only ever delays a notification, by at most the bound, and the
// announcement only brings it forward: neither decides, withdraws or
// grants anything, nor changes who may approve. Only the agent session
// that filed a thing announces it.

import (
	"net/http"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// announceTurn is the one value of a filing's ?announce=.
const announceTurn = "turn"

// maxAnnounce bounds the ids one announcement names (a turn's filings: at
// most the pending cap and the open sets).
const maxAnnounce = 64

// announceBy reads a filing's ?announce= for a: "turn" — the agent files it
// in the middle of a turn and announces it when the turn ends — answers
// when xbind announces it itself (zero: no mark, the notification goes at
// filing as before); false after the 400 for another value. The mark is a
// delegate session's word about its own filing: without an agent session
// nothing could announce it, so it is ignored.
func (s *Server) announceBy(w http.ResponseWriter, r *http.Request, a delegateActor) (time.Time, bool) {
	switch v := r.URL.Query().Get("announce"); {
	case v == "":
		return time.Time{}, true
	case v != announceTurn:
		WriteError(w, http.StatusBadRequest, `announce=turn or nothing: "turn" holds the notification until your turn ends (POST /api/xbin/delegate/announce)`, delegationDocs)
		return time.Time{}, false
	case !a.agent || a.p.AgentSession == "":
		return time.Time{}, true
	}
	return s.dpush.now().UTC().Add(delegation.AnnounceBound), true
}

// apiDelegateAnnounce — POST /delegate/announce {requests?: [id…],
// changesets?: [id…]}: the agent's backend, when the turn that filed them
// ended — the notifications of these go now, as they would have at filing
// (after the grace, if each still waits). Only the agent session that
// filed each: → {requests, changesets} — the ids of its own (marked or
// already announced alike) — and unknown: every other id, one answer for
// never filed, another person's, agent's or conversation's.
func (s *Server) apiDelegateAnnounce(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, false, false, true)
	if !ok {
		return
	}
	if a.p.AgentSession == "" {
		WriteError(w, http.StatusForbidden, "only the agent session that filed a request announces it: send its agent session ("+HeaderAgentSession+")", delegationDocs)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in struct {
		Requests   []string `json:"requests"`
		Changesets []string `json:"changesets"`
	}
	if err := DecodeJSON(r, &in); err != nil || len(in.Requests)+len(in.Changesets) == 0 || len(in.Requests)+len(in.Changesets) > maxAnnounce {
		WriteError(w, http.StatusBadRequest, "need {requests?: [id…], changesets?: [id…]} naming 1 to 64 ids", delegationDocs)
		return
	}
	var unknown []string
	keep := func(ids []string) []string {
		var out []string
		for _, id := range ids {
			if replaceIDOK(id) {
				out = append(out, id)
			} else {
				unknown = append(unknown, id)
			}
		}
		return out
	}
	holder, session := a.p.Agent, a.p.AgentSession
	reqs, sets, notOwn, err := s.Delegation.Announce(a.user, keep(in.Requests), keep(in.Changesets), func(agent, filedUnder string) bool {
		return agent == holder && filedUnder == session // the filing session's own, as only it withdraws what it filed (D265)
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "what waits to be announced can't be written", delegationDocs)
		return
	}
	for _, id := range reqs {
		s.dpushAnnounced(a.user, "request", id)
	}
	for _, id := range sets {
		s.dpushAnnounced(a.user, "changeset", id)
	}
	WriteJSON(w, http.StatusOK, map[string]any{"requests": orEmpty(reqs), "changesets": orEmpty(sets), "unknown": orEmpty(append(unknown, notOwn...))})
}
