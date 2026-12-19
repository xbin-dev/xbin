package server

// delegateapprovals.go — standing approvals: the person's list, adding one,
// taking one back (docs/protocol/delegation.md §Standing approvals), and
// what follows a request one of them allowed (delegation/sweep.go).

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/util"
)

// coveredDecision is what follows a request a standing approval allowed
// (Request.Under): its log row (class decision:covered, under the
// approval), its event and its unused ticket's notification.
func (s *Server) coveredDecision(user string, req delegation.Request) {
	s.delegateAudit(delegation.Call{User: user, Agent: req.Agent, Method: req.Method, Path: req.Path(), Tile: req.Tile,
		Class: "decision:covered", Effect: true, Status: http.StatusOK, Ticket: req.ID, Under: req.Under})
	s.delegateEvent(user, "request", req.ID)
	s.notifyAt(req.Expires, user, req.ID, req.Agent)
}

// (DELETE /delegate/requests/{id}, the agent's withdrawal: delegatereplace.go)

// ---- standing approvals ----

// apiDelegateApprovals — GET /delegate/approvals: the person, their agent's
// page or their agent → the standing approvals that hold now.
func (s *Server) apiDelegateApprovals(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, true, true, true)
	if !ok {
		return
	}
	rows, err := s.Delegation.Approvals(a.user)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "the approvals can't be read", delegationDocs)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"approvals": s.mcpExtApprovalRows(rows)})
}

// apiDelegateApprovalAdd — POST /delegate/approvals {tile, grant: "hour" |
// "always"}: the person, in their own session, lets the agent call that
// tile's API without asking each time. The tile must be one they can read.
func (s *Server) apiDelegateApprovalAdd(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, true, false, false)
	if !ok {
		return
	}
	var body struct {
		Tile   string `json:"tile"`
		Grant  string `json:"grant"`
		Scope  string `json:"scope"`
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	// the scope is said, never guessed: one call (its method and path), or
	// — explicitly — the whole tile
	const need = `need {tile, grant: "hour" | "always", scope: "call", method, path} or {tile, grant, scope: "tile"}`
	if err := DecodeJSON(r, &body); err != nil || body.Tile == "" || body.Scope != delegation.ScopeCall && body.Scope != delegation.ScopeTile {
		WriteError(w, http.StatusBadRequest, need, delegationDocs)
		return
	}
	tile := strings.Trim(body.Tile, "/")
	if util.SealedPath(tile) { // no standing approval names one: a person's agent does nothing in it (D227)
		WriteError(w, http.StatusBadRequest, SealedRefusal(util.CanonPath(tile), sealedNoAgentWhat), SealedDocs)
		return
	}
	if body.Scope == delegation.ScopeCall {
		u, err := url.ParseRequestURI(body.Path)
		if err != nil || u.RawQuery != "" || body.Method == "" || isRead(strings.ToUpper(body.Method)) || !strings.HasPrefix(u.Path, "/api/"+tile+"/") {
			WriteError(w, http.StatusBadRequest, need+" — path is the call's path under /api/"+tile+"/, without a query; method a writing one", delegationDocs)
			return
		}
		body.Method, body.Path = strings.ToUpper(body.Method), u.EscapedPath()
	}
	known := s.Reg == nil
	if s.Reg != nil {
		_, known = s.Reg.Component(tile)
	}
	if !known || !a.p.CanReadTile(tile) {
		WriteError(w, http.StatusNotFound, "no tile "+tile+" that you can read", delegationDocs)
		return
	}
	if refusal, msg := s.decideRefusal(a.user, ""); refusal != "" { // as for allowing a request "always"
		refuseDecision(w, refusal, msg)
		return
	}
	ap, err := s.Delegation.AddApproval(delegation.Approval{User: a.user, Tile: tile, Scope: body.Scope, Method: body.Method, Path: body.Path}, body.Grant, a.via)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), delegationDocs)
		return
	}
	s.delegateAudit(delegation.Call{User: a.user, Method: "POST", Path: "/api/xbin/delegate/approvals", Tile: tile, Class: "decision:approval", Effect: true, Status: http.StatusOK, Under: body.Grant + " " + body.Scope})
	s.delegateEvent(a.user, "approval", ap.ID)
	WriteJSON(w, http.StatusOK, ap)
}

// apiDelegateApprovalRevoke — DELETE /delegate/approvals/{id}: the person.
// The next call needs a ticket again.
func (s *Server) apiDelegateApprovalRevoke(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, true, false, false)
	if !ok {
		return
	}
	voided, found, err := s.Delegation.RevokeApproval(a.user, r.PathValue("id"))
	switch {
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "the approvals can't be written", delegationDocs)
		return
	case !found:
		WriteError(w, http.StatusNotFound, "no such approval", delegationDocs)
		return
	}
	s.SweepDelegation() // a call running under it ends now
	s.delegateEvent(a.user, "approval", r.PathValue("id"))
	if len(voided) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// the tickets it allowed that were not used went with it (delegation/sweep.go): a row and an event each
	for _, v := range voided {
		s.delegateAudit(delegation.Call{User: a.user, Agent: v.Agent, Method: v.Method, Path: v.Path(), Tile: v.Tile,
			Class: "decision:voided", Effect: true, Status: http.StatusOK, Ticket: v.ID, Under: v.Under})
		s.delegateEvent(a.user, "request", v.ID)
	}
	WriteJSON(w, http.StatusOK, map[string]any{"voided": voided})
}
