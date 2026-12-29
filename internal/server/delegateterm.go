package server

// delegateterm.go — a person's open sessions as their workspace agent may
// see them, and ending them (D321; docs/protocol/delegation.md §The
// person's open sessions).
//
// xbind caps the sessions one person holds open — terminals and coding-agent
// sessions together (D320: term.Manager.PerUserLimit, SessionRefusal) — and a tile agent the
// workspace agent started stays open after its turn, holding a slot. So the
// agent may look at the person's open sessions and end the ones it started:
//
//   - GET /delegate/term-sessions — the person's open sessions on tiles
//     inside the conversation's scope that the orgs' rules let it into, as
//     metadata only: the tile, the kind, who opened it (xbind's own record,
//     term.Manager.AgentOrigin), a name a person or a start gave it (never
//     the coding agent's own title on a session this agent didn't start),
//     when it started, when bytes last went through it (term.Manager.LastIO
//     — a time, never the bytes), and for a coding-agent session whether a
//     turn runs or it waits for its person. Never a terminal's output, a
//     command, an environment or the last line of a session. What it can't
//     list is counted, and the count against the limit said.
//   - POST /delegate/term-sessions/end {ids, evenIfWorking?} — ends them for
//     good. A session xbind's record says THIS person's agent opened ends at
//     once, no approval (it made it); any other — one the person opened, or
//     another agent — only under the person's approval of one request that
//     names them (kind "end"), which they may narrow by unticking. A session
//     that is working or waits for its person ends only when the call says
//     evenIfWorking. Ending is judged on each session's tile as stopping a
//     tile agent's turn is (the tile visible, in scope, its orgs' agent
//     rules): this file asks those for every id, since the route names none.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/term"
)

const (
	termSessionsPattern = "GET /delegate/term-sessions"
	endSessionsPattern  = "POST /delegate/term-sessions/end"
	// endSessionsPath is the end's path as a request names it
	endSessionsPath = "/api/xbin/delegate/term-sessions/end"
	// maxEndIDs bounds one end's list (the per-person limit is 32)
	maxEndIDs = 64
)

func (s *Server) registerDelegateTermAPI() {
	s.RegisterAPI(termSessionsPattern, s.apiDelegateTermSessions)
	s.RegisterAPI(endSessionsPattern, s.apiDelegateEndSessions)
}

// openSession is one of the person's open sessions as their agent may see
// it: metadata only.
type openSession struct {
	ID    string   `json:"id"`
	Tile  string   `json:"tile"`
	Tiles []string `json:"tiles,omitempty"` // every tile of a session on several, Tile the first (delegateseveral.go)
	Kind  string   `json:"kind"`            // "terminal" | "agent"
	// Provider and ProviderName: an agent session's coding agent
	Provider     string `json:"provider,omitempty"`
	ProviderName string `json:"providerName,omitempty"`
	// By is who opened it, by xbind's own record: "this agent" (the
	// person's workspace agent this call is from), "another agent", or
	// "person"
	By string `json:"by"`
	// Name is a name a person or a start gave it; absent where it has none,
	// or where it is a coding agent's own title on a session this agent
	// didn't start (drawn from that conversation)
	Name    string `json:"name,omitempty"`
	Started string `json:"started"`
	// LastIO is when bytes last went through its terminal (its output, a
	// client's input) — for an agent session when its coding agent last
	// reported an event — to the second
	LastIO string `json:"lastIO"`
	// Status, Working, Waits: an agent session's — a terminal's are not known
	// (nothing here looks inside its sandbox)
	Status      string `json:"status,omitempty"`
	Working     bool   `json:"working,omitempty"`     // starting, or a turn runs
	Waits       bool   `json:"waits,omitempty"`       // a permission request, a question, or a sign-in waits for the person
	Pending     int    `json:"pending,omitempty"`     // permission requests waiting
	Questions   int    `json:"questions,omitempty"`   // questions waiting
	NeedsSignin bool   `json:"needsSignin,omitempty"` // it waits for its person to sign in
}

// sessionKind is the listing's word for si's kind.
func sessionKind(si term.SessionInfo) string {
	if si.Kind == term.KindAgent {
		return "agent"
	}
	return "terminal"
}

// sessionBusy is whether an agent session is working (starting, or a turn
// runs) and whether it waits for its person — a terminal is neither, as far
// as xbind knows.
func sessionBusy(si term.SessionInfo) (working, waits bool) {
	if si.Kind != term.KindAgent {
		return false, false
	}
	waits = si.Status == "waiting_permission" || si.Pending > 0 || si.Questions > 0 || si.NeedsSignin
	working = !waits && (si.Status == "starting" || si.Status == "running" || si.Status == "cancelling")
	return working, waits
}

// openBy is who opened live session id, by xbind's own record, as p's agent
// is told it.
func (s *Server) openBy(p auth.Principal, id string) string {
	return openByOrigin(p, s.Term.AgentOrigin(id))
}

// openByOrigin is openBy of a session whose recorded origin is origin.
func openByOrigin(p auth.Principal, origin string) string {
	switch {
	case origin == "":
		return "person"
	case p.Agent != "" && origin == p.Agent:
		return "this agent"
	}
	return "another agent"
}

// termVisible is the tiles of si when p's conversation may name it: a
// session of the person's (the caller lists only theirs), not a guided
// sign-in's shell, on a tile that exists and they read, inside the
// conversation's scope and let in by its orgs' agent rules (delegateHides,
// which — like every listing row that is shown — taints the conversation
// with that tile's orgs) — all of it of each tile, where it has several
// (delegateseveral.go). ok false otherwise: the session is only counted.
func (s *Server) termVisible(p auth.Principal, si term.SessionInfo) ([]string, bool) {
	tiles := s.tilesOf(si)
	if si.Purpose != "" || slices.ContainsFunc(tiles, func(t string) bool { return s.tileHidden(p, t) }) || s.delegateHidesAny(p, tiles) {
		return nil, false
	}
	return tiles, true
}

// openSessionOf is si, on tiles, as p's agent sees it.
func (s *Server) openSessionOf(p auth.Principal, si term.SessionInfo, tiles []string) openSession {
	o := openSession{ID: si.ID, Tile: tiles[0], Tiles: severalOnly(tiles), Kind: sessionKind(si), By: s.openBy(p, si.ID), Name: si.Name, Started: si.Created}
	if o.By != "this agent" && s.Term.NamedByProgram(si.ID) {
		o.Name = "" // its coding agent's own title, drawn from a conversation that isn't this agent's
	}
	if at, ok := s.Term.LastIO(si.ID); ok {
		o.LastIO = at.UTC().Format(time.RFC3339)
	}
	if si.Kind == term.KindAgent {
		prov, _ := agent.Lookup(si.Provider)
		o.Provider, o.ProviderName = si.Provider, cmp.Or(prov.Name, si.Provider)
		o.Status, o.Pending, o.Questions, o.NeedsSignin = si.Status, si.Pending, si.Questions, si.NeedsSignin
		o.Working, o.Waits = sessionBusy(si)
	}
	return o
}

// apiDelegateTermSessions — GET /delegate/term-sessions: the person's
// agent only (the file comment) → {sessions: [openSession], open, limit,
// notListed}: open is every session the person holds against limit;
// notListed how many of them this conversation can't see (on tiles outside
// its scope or kept from agents, a guided sign-in's shell), counted only.
func (s *Server) apiDelegateTermSessions(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, false, false, true)
	if !ok {
		return
	}
	p := a.p
	if s.Term == nil {
		WriteJSON(w, http.StatusOK, map[string]any{"sessions": []openSession{}, "open": 0, "limit": 0, "notListed": 0})
		return
	}
	home := term.HomeKey(p)
	rows := []openSession{}
	for _, si := range s.Term.ListFor(home, "", p.CanTerminalTileVia) {
		if tiles, ok := s.termVisible(p, si); ok {
			rows = append(rows, s.openSessionOf(p, si, tiles))
		}
	}
	open := s.Term.OpenCount(home)
	WriteJSON(w, http.StatusOK, map[string]any{"sessions": rows, "open": open, "limit": s.Term.PerUserLimit(p), "notListed": max(0, open-len(rows))})
}

// endBody is what an end names: the sessions, and whether one that is
// working or waits for its person may be ended.
type endBody struct {
	IDs           []string `json:"ids"`
	EvenIfWorking bool     `json:"evenIfWorking,omitempty"`
}

// readEndBody reads an end's body one way only (D252): {ids: [1…64 distinct
// ids], evenIfWorking?}.
func readEndBody(raw []byte) (endBody, string) {
	var b endBody
	if err := StrictDecode(raw, &b); err != nil {
		return b, `an end is {"ids": ["<session id>", …], "evenIfWorking"?: true}, exactly as it will be sent (` + err.Error() + ")"
	}
	switch {
	case len(b.IDs) == 0:
		return b, "ids: the sessions to end (GET /api/xbin/delegate/term-sessions lists them)"
	case len(b.IDs) > maxEndIDs:
		return b, fmt.Sprintf("ids: at most %d sessions at once", maxEndIDs)
	}
	seen := map[string]bool{}
	for _, id := range b.IDs {
		switch {
		case id == "" || len(id) > 64 || strings.TrimSpace(id) != id:
			return b, "ids: a session id as the listing gives it"
		case seen[id]:
			return b, "ids: " + id + " is named twice"
		}
		seen[id] = true
	}
	return b, ""
}

// endTarget is one session an end names, as p's conversation may end it.
type endTarget struct {
	info           term.SessionInfo
	tile           string
	tiles          []string // all of them, tile first
	own            bool     // xbind's record says this person's agent opened it
	by             string   // …and who, as the agent is told it: one read of the record with own
	working, waits bool
}

// testAfterKill, in tests: called once an end has killed session id, before
// its answer is written (the session may be gone from the manager by then).
var testAfterKill func(id string)

// endTargetOf is session id as p's conversation may end it; ok false when
// it is no open session of the person's that the conversation can see —
// one answer for another person's session, an ended one and one on a tile
// outside the conversation (none of them is told apart).
func (s *Server) endTargetOf(p auth.Principal, id string) (endTarget, bool) {
	info, live := s.Term.Info(id)
	if !live || s.Term.Owner(id) != term.HomeKey(p) || s.Term.MayKill(id, p) != nil {
		return endTarget{}, false
	}
	tiles, ok := s.termVisible(p, info)
	if !ok {
		return endTarget{}, false
	}
	origin := s.Term.AgentOrigin(id) // fixed at the session's start: what it may be ended as and what it is called
	t := endTarget{info: info, tile: tiles[0], tiles: tiles, own: p.Agent != "" && origin == p.Agent, by: openByOrigin(p, origin)}
	t.working, t.waits = sessionBusy(info)
	return t, true
}

// interruptedWords is what ending t interrupts ("" nothing xbind knows of).
func interruptedWords(t endTarget, user string) string {
	switch {
	case t.info.NeedsSignin:
		return "it waited for " + user + " to sign in"
	case t.info.Pending > 0 || t.info.Status == "waiting_permission":
		return "it waited for " + user + "'s answer to a permission request"
	case t.info.Questions > 0:
		return "it waited for " + user + "'s answer to a question"
	case t.info.Status == "starting":
		return "it was starting"
	case t.working:
		return "a turn was running"
	}
	return ""
}

// endDry judges an end without making it — what POST /delegate/requests
// files and the dry run answer: the sessions it names as the conversation
// may end them, or why not ("" code: it may be made or asked for).
func (s *Server) endDry(p auth.Principal, b endBody) (own, others, busy []string, code, why string) {
	targets := map[string]endTarget{}
	for _, id := range b.IDs {
		if t, ok := s.endTargetOf(p, id); ok {
			targets[id] = t
		}
	}
	return endDryOf(p.UserID, b, targets)
}

// endDryOf is endDry over the targets already read (endTargetOf): the end
// is judged and made, and its rows labelled, from one read of each.
func endDryOf(user string, b endBody, targets map[string]endTarget) (own, others, busy []string, code, why string) {
	var unknown []string
	for _, id := range b.IDs {
		t, ok := targets[id]
		switch {
		case !ok:
			unknown = append(unknown, id)
			continue
		case t.own:
			own = append(own, id)
		default:
			others = append(others, id)
		}
		if (t.working || t.waits) && !b.EvenIfWorking {
			busy = append(busy, id)
		}
	}
	if len(unknown) > 0 {
		return nil, nil, nil, "session", noOpenSession(user, unknown)
	}
	return own, others, busy, "", ""
}

// noOpenSession is the one refusal of ids that aren't open sessions the
// conversation can see.
func noOpenSession(user string, ids []string) string {
	return "no open session " + strings.Join(ids, ", ") + " among the ones of " + user + "'s this conversation can see (GET /api/xbin/delegate/term-sessions lists them)"
}

// busyWords is the refusal of an end that names sessions that are working
// or wait for their person, without evenIfWorking.
func busyWords(ids []string) string {
	return "nothing was ended: " + strings.Join(ids, ", ") + " is working now or waits for its person — ending it interrupts that; " +
		"say evenIfWorking: true to end it anyway, or leave it out"
}

func dryEnd(s *Server, p auth.Principal, _ *http.Request, body []byte, _ *delegation.Call, preview map[string]any) (string, string) {
	if s.Term == nil {
		return "session", "terminals are not enabled"
	}
	b, why := readEndBody(body)
	if why != "" {
		return "end-body", why
	}
	own, others, busy, code, why := s.endDry(p, b)
	if why != "" {
		return code, why
	}
	preview["end"] = map[string]any{"own": orEmpty(own), "needsApproval": orEmpty(others), "busy": orEmpty(busy)}
	if len(others) > 0 {
		preview["needsApproval"] = true
	}
	if len(busy) > 0 {
		return "working", busyWords(busy)
	}
	return "", ""
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// endRequestPreview is what a person is shown of an end their agent asks
// them to approve — the sessions, each as the listing says it — or why it
// can't be asked: a body read another way, a session the conversation
// can't name, one the agent opened itself (it ends those without asking),
// one working without evenIfWorking.
func (s *Server) endRequestPreview(p auth.Principal, body []byte) (map[string]any, int, string) {
	if s.Term == nil {
		return nil, http.StatusNotImplemented, "terminals are not enabled"
	}
	b, why := readEndBody(body)
	if why != "" {
		return nil, http.StatusBadRequest, why
	}
	own, _, busy, _, why := s.endDry(p, b)
	switch {
	case why != "":
		return nil, http.StatusNotFound, why
	case len(own) > 0:
		return nil, http.StatusBadRequest, "your agent opened " + strings.Join(own, ", ") + " itself: end it without asking (POST " + endSessionsPath + "), and ask only for the others"
	case len(busy) > 0:
		return nil, http.StatusConflict, busyWords(busy)
	}
	rows := make([]openSession, 0, len(b.IDs))
	tiles := []string{}
	for _, id := range b.IDs {
		t, _ := s.endTargetOf(p, id)
		rows = append(rows, s.openSessionOf(p, t.info, t.tiles))
		for _, on := range t.tiles {
			if !slices.Contains(tiles, on) {
				tiles = append(tiles, on)
			}
		}
	}
	return map[string]any{"sessions": rows, "evenIfWorking": b.EvenIfWorking, "tiles": tiles}, 0, ""
}

// endedRow is one session an end ended, and what that interrupted.
type endedRow struct {
	ID          string   `json:"id"`
	Tile        string   `json:"tile"`
	Tiles       []string `json:"tiles,omitempty"` // of a session on several
	Kind        string   `json:"kind"`
	By          string   `json:"by"`
	Interrupted string   `json:"interrupted,omitempty"`
}

// skippedRow is one session an approved end didn't end, and why: kept (its
// person unticked it), gone (it ended meanwhile, or the conversation can't
// see it any more), working (it works now or waits, and the end didn't say
// evenIfWorking).
type skippedRow struct {
	ID   string `json:"id"`
	Why  string `json:"why"`
	Said string `json:"said"`
}

// apiDelegateEndSessions — POST /delegate/term-sessions/end {ids,
// evenIfWorking?}: the person's agent only (the file comment) → {ended:
// [endedRow], skipped: [skippedRow], request?}. Without a ticket every id
// must be a session this agent opened (403 needs-approval, naming the
// others, otherwise) and nothing working unless evenIfWorking (409
// working); nothing is ended unless all of it can be. With a ticket — the
// person's approval of exactly this body, kind "end" — what they left
// ticked is ended, each id judged again now.
func (s *Server) apiDelegateEndSessions(w http.ResponseWriter, r *http.Request) {
	a, ok := s.delegateCaller(w, r, false, false, true)
	if !ok {
		return
	}
	p := a.p
	row := delegateRowOf(r)
	refuse := func(status int, refusal, msg string, extra map[string]any) {
		if row != nil {
			row.Refused = msg
		}
		out := map[string]any{"error": msg, "refusal": refusal, "class": "act", "docs": delegationDocs}
		for k, v := range extra {
			out[k] = v
		}
		WriteJSON(w, status, out)
	}
	if s.Term == nil {
		refuse(http.StatusNotImplemented, "session", "terminals are not enabled", nil)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		refuse(http.StatusRequestEntityTooLarge, "end-body", "an end's body is at most 16 KiB", nil)
		return
	}
	b, why := readEndBody(raw)
	if why != "" {
		refuse(http.StatusBadRequest, "end-body", why, nil)
		return
	}
	ticket := strings.TrimSpace(r.Header.Get(HeaderTicket))
	targets := map[string]endTarget{}
	for _, id := range b.IDs {
		if t, ok := s.endTargetOf(p, id); ok {
			targets[id] = t
		}
	}
	var ended []endedRow
	end := func(t endTarget) {
		if s.Term.Kill(t.info.ID) {
			if testAfterKill != nil {
				testAfterKill(t.info.ID)
			}
			// who opened it as read with the permission (endTargetOf): the kill
			// takes the session, and its record, out of the manager
			ended = append(ended, endedRow{ID: t.info.ID, Tile: t.tile, Tiles: severalOnly(t.tiles), Kind: sessionKind(t.info), By: t.by, Interrupted: interruptedWords(t, p.UserID)})
		}
	}
	skipped := []skippedRow{}
	var reqID string
	if ticket == "" {
		own, others, busy, code, why := endDryOf(p.UserID, b, targets)
		switch {
		case why != "":
			refuse(http.StatusNotFound, code, why, nil)
			return
		case len(others) > 0:
			refuse(http.StatusForbidden, "needs-approval", "nothing was ended: "+strings.Join(others, ", ")+" was opened by "+p.UserID+" or another agent — ending it needs "+p.UserID+
				"'s approval: ask for one request that names them all (POST /api/xbin/delegate/requests {method: \"POST\", path: \""+endSessionsPath+"\", body: {ids: […]}}), then make this call with its id as X-XBin-Ticket once they approved. End your own ("+
				strings.Join(orEmpty(own), ", ")+") without one", map[string]any{"needsApproval": others, "own": orEmpty(own)})
			return
		case len(busy) > 0:
			refuse(http.StatusConflict, "working", busyWords(busy), map[string]any{"busy": busy})
			return
		}
		for _, id := range b.IDs {
			end(targets[id])
		}
	} else {
		// the person approved exactly this body: the call as the agent made it (its path below /api/xbin is what
		// the handler sees), bound like any ticket's — and of an end, never another kind's
		req, err := s.Delegation.RedeemCall(p.UserID, ticket, delegation.TicketCall{Method: http.MethodPost, Target: "/api/xbin" + requestTarget(r),
			ContentType: contentTypeOf(r.Header.Get("Content-Type")), Body: raw}, func(rq delegation.Request) *delegation.RedeemError {
			if rq.Kind != delegation.KindEnd {
				return &delegation.RedeemError{Reason: delegation.ReasonBound, Msg: "this approval isn't of ending sessions: make exactly the approved call"}
			}
			return nil
		})
		if err != nil {
			var re *delegation.RedeemError
			reason := ""
			if errors.As(err, &re) {
				reason = re.Reason
			}
			refuse(http.StatusForbidden, "ticket", err.Error(), map[string]any{"reason": reason})
			return
		}
		reqID = req.ID
		if row != nil {
			row.Ticket = req.ID
		}
		for _, id := range b.IDs {
			t, live := targets[id]
			switch {
			case req.Ticked != nil && !slices.Contains(req.Ticked, id):
				skipped = append(skipped, skippedRow{ID: id, Why: "kept", Said: p.UserID + " unticked it: it stays open"})
			case !live:
				skipped = append(skipped, skippedRow{ID: id, Why: "gone", Said: "it ended meanwhile, or this conversation can't see it any more"})
			case (t.working || t.waits) && !b.EvenIfWorking:
				skipped = append(skipped, skippedRow{ID: id, Why: "working", Said: "it is working now or waits for " + p.UserID + " (" + interruptedWords(t, p.UserID) + "): not ended, since the request didn't say evenIfWorking"})
			default:
				end(t)
			}
		}
		s.delegateEvent(p.UserID, "request", req.ID)
	}
	if row != nil {
		for _, e := range ended {
			row.Sessions = append(row.Sessions, e.ID)
		}
		if len(ended) > 0 && !slices.ContainsFunc(ended, func(e endedRow) bool { return e.Tile != ended[0].Tile || !slices.Equal(e.Tiles, ended[0].Tiles) }) {
			row.Tile, row.Tiles = ended[0].Tile, ended[0].Tiles
		}
	}
	out := map[string]any{"ended": orEmptyRows(ended), "skipped": skipped}
	if reqID != "" {
		out["request"] = reqID
	}
	WriteJSON(w, http.StatusOK, out)
}

func orEmptyRows(r []endedRow) []endedRow {
	if r == nil {
		return []endedRow{}
	}
	return r
}

// killRefusal is why delegate p's DELETE /term/sessions/<id> — the older
// way to end one session it opened — doesn't end it: the session is
// working or waits for its person, which only an end that says so
// interrupts (POST /delegate/term-sessions/end with evenIfWorking). "" for
// everyone else.
func (s *Server) killRefusal(p auth.Principal, id string) string {
	if p.Agent == "" || s.Term == nil {
		return ""
	}
	info, live := s.Term.Info(id)
	if !live {
		return ""
	}
	if working, waits := sessionBusy(info); working || waits {
		return "this session is working now or waits for its person: ending it interrupts that — end it with POST " + endSessionsPath + " {ids: [\"" + id + "\"], evenIfWorking: true} if that is meant"
	}
	return ""
}

// dryKill: dryDrive, and a delegate's end of one session that is working.
func dryKill(s *Server, p auth.Principal, r *http.Request, body []byte, row *delegation.Call, preview map[string]any) (string, string) {
	if code, why := dryDrive(s, p, r, body, row, preview); why != "" {
		return code, why
	}
	if why := s.killRefusal(p, sessionIDOf(r)); why != "" {
		return "working", why
	}
	return "", ""
}

// knowsEnd is the approve's word that its sheet showed the sessions an end
// names, each as a line the person could untick (D321).
const knowsEnd = "end"

// endTicked checks an approve's end ticks against req: only on an end's
// request, only from a sheet that knows them (409, review: one that can't
// show them), each among the sessions it names, at least one (400). nil:
// every one it names (end absent).
func endTicked(req delegation.Request, end *[]string, knows []string) ([]string, int, string) {
	switch {
	case req.Kind != delegation.KindEnd:
		return nil, http.StatusBadRequest, "end: the sessions left ticked go only with an approval of ending sessions"
	case !slices.Contains(knows, knowsEnd):
		return nil, http.StatusConflict, "This request needs a look where the sessions it ends are shown, each one: approve it from xbin's sheet on the web"
	case end == nil:
		return nil, 0, ""
	case len(*end) == 0:
		return nil, http.StatusBadRequest, "end: tick at least one session, or deny the request"
	}
	named := endSessionIDs(req)
	out := []string{}
	for _, id := range *end {
		if !slices.Contains(named, id) {
			return nil, http.StatusBadRequest, "end: " + id + " is not a session this request names"
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, 0, ""
}

// endSessionIDs are the sessions an end's request names, as its preview
// lists them.
func endSessionIDs(req delegation.Request) []string {
	raw, _ := json.Marshal(req.Preview["end"])
	var e struct {
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
	}
	_ = json.Unmarshal(raw, &e)
	out := make([]string, 0, len(e.Sessions))
	for _, s := range e.Sessions {
		out = append(out, s.ID)
	}
	return out
}

// startLimitRefusal is why a start that opens a new session can't open now
// — a limit on open sessions is met: its person's in the workspace, theirs
// on the tile's org, or the workspace's for everyone (term.Manager.
// SessionRefusal, D320) — in words that point the agent at its own finished
// ones (D321); "" when it can, or when it continues a session that is there.
func (s *Server) startLimitRefusal(p auth.Principal, ask sessionAsk) string {
	if s.Term == nil || ask.Continue != "" {
		return ""
	}
	return limitWords(p, s.Term.SessionRefusal(p, s.sessionTile(ask.Cwd), s.askTiles(p, ask)[1:]...))
}

// limitWords is a start's refusal at a limit on open sessions, in words for
// the person's agent: which limit (D320), and what to do first (D321) — ""
// for none.
func limitWords(p auth.Principal, r *sesslimits.Refusal) string {
	if r == nil {
		return ""
	}
	// which limit (D320): the person's in the workspace, theirs on the org's tiles, or the workspace's for everyone
	met := fmt.Sprintf("%s has %d of %d sessions open", p.UserID, r.Open, r.Limit.Value)
	switch r.Cap {
	case sesslimits.CapOrg:
		met = fmt.Sprintf("%s has %d of %d sessions open on %s's tiles, that org's limit for one person", p.UserID, r.Open, r.Limit.Value, r.Org.Label())
	case sesslimits.CapTotal:
		met = fmt.Sprintf("this workspace has %d of %d sessions open, its limit for everyone together", r.Open, r.Limit.Value)
	}
	return fmt.Sprintf("%s (terminals and coding-agent sessions together), so a new tile agent can't start: "+
		"list %s's (GET /api/xbin/delegate/term-sessions), end the ones you started whose work is done (POST %s), then start it again — "+
		"a session %s opened is theirs: file one request naming the ones you would end — they untick the ones they keep; don't ask which first", met, p.UserID, endSessionsPath, p.UserID)
}

// planLimitRefusal judges a plan's agent.start lines as a single start's dry
// run judges one (startLimitRefusal), each with the sessions the start
// lines before it would open (D329): the words for the first line that
// would meet a limit, and every such line's number — "" and none when each
// can open. A plan's start used to meet the limit only at Apply, after its
// person had reviewed it.
func (s *Server) planLimitRefusal(p auth.Principal, ops []delegation.ChangeOp) (string, []int) {
	if s.Term == nil {
		return "", nil
	}
	var why string
	var lines []int
	var before [][]string
	for i, op := range ops {
		if op.Kind != delegation.KindAgentStart {
			continue
		}
		var a struct {
			Tile  string   `json:"tile"`
			Tiles []string `json:"tiles"`
		}
		_ = json.Unmarshal(op.Args, &a)
		tiles := s.askTiles(p, sessionAsk{Cwd: s.sessionTile(strings.Trim(a.Tile, "/")), Tiles: a.Tiles})
		if r := s.Term.SessionRefusalAfter(p, tiles, before); r != nil {
			if why == "" {
				why = limitWords(p, r)
			}
			lines = append(lines, i+1)
		}
		before = append(before, tiles)
	}
	return why, lines
}

// endRequestInto fills req and preview for an end its person is asked to
// approve (POST /delegate/requests, kind "end") — false when it can't be
// asked, the refusal written.
func (s *Server) endRequestInto(w http.ResponseWriter, p auth.Principal, body []byte, req *delegation.Request, preview map[string]any) bool {
	req.Kind = delegation.KindEnd
	ep, status, why := s.endRequestPreview(p, body)
	if why != "" {
		WriteError(w, status, why, delegationDocs)
		return false
	}
	if tiles, _ := ep["tiles"].([]string); len(tiles) == 1 {
		req.Tile = tiles[0]
	}
	preview["end"] = ep
	return true
}

// endTicks is an approve's end ticks for request cur — the ones the person
// left ticked, among those it names, and only from a sheet that shows them
// (knows "end"): nothing that can't draw them ends a person's sessions
// (D321). nil for every one, or a request of another kind; ok false when
// the refusal was written.
func (s *Server) endTicks(w http.ResponseWriter, cur delegation.Request, found bool, end *[]string, knows []string) ([]string, bool) {
	if !found || cur.State != delegation.Pending || (cur.Kind != delegation.KindEnd && end == nil) {
		return nil, true
	}
	ticked, status, why := endTicked(cur, end, knows)
	if why != "" {
		WriteJSON(w, status, map[string]any{"error": why, "review": status == http.StatusConflict, "docs": delegationDocs})
		return nil, false
	}
	return ticked, true
}
