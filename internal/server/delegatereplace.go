package server

// delegatereplace.go — a person's agent taking back or changing what waits
// for its person (D265; docs/protocol/delegation.md §Approval requests and
// tickets, §Change sets). An approval binds exact content, so nothing that
// waits is edited in place: the agent withdraws it (DELETE), or files a new
// request or proposal that names it (`replaces`), and xbind withdraws the
// old one in the same step (delegation/replace.go) — the person never sees
// both waiting, and nothing they allowed for the old content carries over.
// Only the agent's own: filed by that agent (holder) for that person — an
// id of anyone else's is a 404, as one that never existed. The person's own
// session may withdraw (dismiss) any of theirs.

import (
	"errors"
	"net/http"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// replaceIDOK: an id as xbind issues them (24 lowercase hex digits) — what
// a replacement may name.
func replaceIDOK(id string) bool {
	if len(id) != 24 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// replacement is the Replacement a body's replaces asks for (nil: none),
// or false after the 400 for a malformed one, or one with a dry run.
func replacement(w http.ResponseWriter, id string, dry bool) (*delegation.Replacement, bool) {
	switch {
	case id == "":
		return nil, true
	case dry:
		WriteError(w, http.StatusBadRequest, "a dry run replaces nothing: leave replaces out", delegationDocs)
	case !replaceIDOK(id):
		WriteError(w, http.StatusBadRequest, "replaces is the id of a request or proposal of this agent's, as xbind issued it", delegationDocs)
	default:
		return &delegation.Replacement{ID: id}, true
	}
	return nil, false
}

// refuseReplace writes a refused replacement — 404 for no request or
// proposal of this agent's, 409 {error, replaces: {id, state}} for one that
// no longer waits (what became of it) — and reports whether err was one.
func refuseReplace(w http.ResponseWriter, err error) bool {
	var ne *delegation.NotOpenError
	switch {
	case errors.As(err, &ne):
		WriteJSON(w, http.StatusConflict, map[string]any{"error": ne.Error() + " — nothing was filed: file it without replaces if it is still wanted",
			"replaces": map[string]any{"id": ne.ID, "state": ne.State}, "docs": delegationDocs})
	case errors.Is(err, delegation.ErrNoRequest), errors.Is(err, delegation.ErrNoChangeSet):
		WriteError(w, http.StatusNotFound, "no request or proposal of this agent's to replace: it was never filed by it, for this person", delegationDocs)
	default:
		return false
	}
	return true
}

// replaced is what follows a replacement of old by nw (op "request" or
// "changeset"): the old one's notice — its notification is taken back —
// and a row of the person's log saying it was withdrawn, replaced; a plan's
// asks to the admins end with it. The new one's own notice is the caller's.
func (s *Server) replaced(a delegateActor, op, old string) {
	if op == "changeset" {
		if cs, ok := s.Delegation.ChangeSet(a.user, old); ok && cs.Plan {
			s.retractAsks(a.user, old, "the plan was replaced before an admin decided")
		}
	}
	s.delegateEvent(a.user, op, old)
	s.delegateAudit(delegation.Call{User: a.user, Agent: a.p.Agent, Method: http.MethodDelete, Path: "/api/xbin/delegate/" + op + "s/" + old,
		Class: DelegateAct.String(), Effect: true, Status: http.StatusOK, Session: a.p.AgentSession, Under: "replaced"})
}

// apiDelegateRequestWithdraw — DELETE /delegate/requests/{id}: the agent
// (it no longer wants it) — only a request it filed — or the person (any
// of theirs). 409 {error, id, state} for one that no longer waits.
func (s *Server) apiDelegateRequestWithdraw(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, true, false, true)
	if !ok {
		return
	}
	agent := ""
	if a.agent {
		agent = a.p.Agent
	}
	req, err := s.Delegation.WithdrawAs(a.user, r.PathValue("id"), agent)
	switch {
	case errors.Is(err, delegation.ErrNoRequest):
		WriteError(w, http.StatusNotFound, err.Error(), delegationDocs)
		return
	case errors.Is(err, delegation.ErrNotPending):
		WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error() + " — nothing was withdrawn", "id": req.ID, "state": req.State, "docs": delegationDocs})
		return
	case err != nil:
		WriteError(w, http.StatusConflict, err.Error(), delegationDocs)
		return
	}
	s.delegateEvent(a.user, "request", req.ID)
	s.markRequest(a, req)
	WriteJSON(w, http.StatusOK, a.shown(req))
}
