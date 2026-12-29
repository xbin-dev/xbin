package server

// delegatesessions.go — agent sessions (handles), the connection view and
// the workspace map for a person's workspace agent (D228 part C0;
// docs/protocol/delegation.md §Agent sessions). The store is
// internal/delegation/sessions.go; the gate's use of a handle is in
// delegate.go (delegateHandle, sessionAllows, taint).

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agentpolicy"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// HeaderAgentSession carries the handle a delegate call runs under.
const HeaderAgentSession = "X-XBin-Agent-Session"

// AgentWorld is what the server asks about tiles, orgs and their agent
// rules for agent sessions (the broker answers).
type AgentWorld interface {
	// AgentOrgsOf lists the orgs whose rules apply to tile (its owner org
	// and those it is shared into); "workspace" for a tile in none.
	AgentOrgsOf(tile string) []string
	// AgentModelAllowedIn is why model may not see org's tiles (nil: it may).
	AgentModelAllowedIn(org, model string) error
	// AgentBriefAllowed is why a conversation holding org's data may not
	// send text to a tile agent session on tile, served as served
	// (agentpolicy.Served…) on model ("" unknown); nil: it may.
	AgentBriefAllowed(org, tile, served, model string) error
	// AgentConnectionFor is the connection view of person p for a scope and
	// a model, and what changing to whatIf ("" none) would do.
	AgentConnectionFor(p auth.Principal, orgs, tiles []string, model, whatIf string) (agentpolicy.View, *agentpolicy.Change)
	// AgentScreens lists the screens p sees — their own too, when own —
	// with the tiles each holds and its arrangement, less the tiles hide
	// reports (D362).
	AgentScreens(p auth.Principal, hide func(tile string) bool, own bool) []map[string]any
	// AgentPersonOrgs lists the orgs p is a member of.
	AgentPersonOrgs(p auth.Principal) []map[string]any
	// AgentOrgVisible reports an org p can see: "workspace", one they are
	// a member of, or one a tile they can read is under.
	AgentOrgVisible(p auth.Principal, org string) bool
}

// delegateBootstrap are the routes a delegate may call without a handle:
// making one, and the reads it needs before it has one.
var delegateBootstrap = map[string]bool{
	"POST /delegate/sessions": true,
	"GET /delegate/state":     true,
	"GET /whoami":             true,
	"GET /docs/search":        true,
	"GET /docs/page":          true,
}

func (s *Server) registerDelegateSessionsAPI() {
	s.registerDelegateTermAPI()  // the person's open sessions, and ending them (delegateterm.go, D321)
	s.registerDelegateNudgeAPI() // xbin's presets to a tile agent the agent started, unasked (delegatenudge.go, D334)
	s.RegisterAPI("POST /delegate/sessions", s.apiAgentSessionNew)
	s.RegisterAPI("GET /delegate/sessions/{id}", s.apiAgentSessionGet)
	s.RegisterAPI("PATCH /delegate/sessions/{id}", s.apiAgentSessionPatch)
	s.RegisterAPI("DELETE /delegate/sessions/{id}", s.apiAgentSessionDelete)
	s.RegisterAPI("GET /delegate/sessions/{id}/connection", s.apiAgentSessionConnection)
	s.RegisterAPI("GET /delegate/map", s.apiDelegateMap)
	s.RegisterAPI("GET /delegate/start-defaults", s.apiStartDefaults)
	s.RegisterAPI("POST /delegate/sessions/{id}/allows", s.apiAgentSessionAllows)
	s.RegisterAPI("POST /delegate/sessions/{id}/taint", s.apiAgentSessionTaint)
}

// delegateHandle is the live handle a delegate's request names: this
// person's, of this holder. ok is false without one.
func (s *Server) delegateHandle(r *http.Request, p auth.Principal) (delegation.AgentSession, bool) {
	id := strings.TrimSpace(r.Header.Get(HeaderAgentSession))
	if id == "" || s.Delegation == nil {
		return delegation.AgentSession{}, false
	}
	return s.Delegation.AgentSession(p.UserID, p.Agent, id)
}

// handleOf is the handle principal p's call runs under (p.AgentSession,
// set by the gate).
func (s *Server) handleOf(p auth.Principal) (delegation.AgentSession, bool) {
	if p.Agent == "" || p.AgentSession == "" || s.Delegation == nil {
		return delegation.AgentSession{}, false
	}
	return s.Delegation.AgentSession(p.UserID, p.Agent, p.AgentSession)
}

func (s *Server) orgsOf(tile string) []string {
	if s.AgentWorld == nil {
		return []string{agentpolicy.WorkspaceID}
	}
	return s.AgentWorld.AgentOrgsOf(tile)
}

// inSessionScope reports whether tile is inside the handle's scope: a nil
// scope is everything; else one of its tiles, or a tile of one of its orgs.
func (s *Server) inSessionScope(h delegation.AgentSession, tile string) bool {
	if h.Scope == nil {
		return true
	}
	if slices.Contains(h.Scope.Tiles, tile) {
		return true
	}
	for _, o := range s.orgsOf(tile) {
		if slices.Contains(h.Scope.Orgs, o) {
			return true
		}
	}
	return false
}

// hiddenByScope is the refusal for a tile outside the handle's scope.
func hiddenByScope(user string) string {
	return "hidden by you: this tile is outside what " + user + " let this conversation see (the session's scope)"
}

// taint records that a call under p's handle touched tile: its orgs join
// the handle's tainted set. Reads count.
func (s *Server) taint(p auth.Principal, tile string) {
	if p.Agent == "" || p.AgentSession == "" || tile == "" || s.Delegation == nil {
		return
	}
	_ = s.Delegation.TaintAgentSession(p.UserID, p.Agent, p.AgentSession, s.orgsOf(tile))
}

// sessionCaller is the delegate a handle route answers: a person's agent
// only (the routes are the agent's own; the person's page reads the
// connection through GET /agents/connection?session=).
func (s *Server) sessionCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p := auth.PrincipalOf(r)
	if p.Agent == "" || p.Via != "delegate" || p.UserID == "" || s.Delegation == nil {
		WriteError(w, http.StatusForbidden, "agent sessions are a person's workspace agent's: only it makes, reads and ends them", delegationDocs)
		return p, false
	}
	return p, true
}

func (s *Server) sessionView(p auth.Principal, h delegation.AgentSession) map[string]any {
	out := map[string]any{"id": h.ID, "scope": h.Scope, "model": h.Model, "tainted": h.Tainted, "created": h.Created, "used": h.Used}
	s.sessionNet(p, h, out) // web, reach (delegatenet.go)
	if s.AgentWorld != nil {
		view, _ := s.connectionOf(p, h, "")
		out["connection"] = map[string]any{"counts": view.Counts}
	}
	return out
}

// connectionOf is the policy package's view for the handle, as the person.
func (s *Server) connectionOf(p auth.Principal, h delegation.AgentSession, whatIf string) (agentpolicy.View, *agentpolicy.Change) {
	var orgs, tiles []string
	if h.Scope != nil {
		orgs, tiles = h.Scope.Orgs, h.Scope.Tiles
	}
	return s.AgentWorld.AgentConnectionFor(personOf(p), orgs, tiles, h.Model, whatIf)
}

func (s *Server) writeSessionErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, delegation.ErrNoAgentSession):
		WriteError(w, http.StatusNotFound, err.Error(), delegationDocs)
	case errors.Is(err, delegation.ErrBadModel), errors.Is(err, delegation.ErrBadScope2):
		WriteError(w, http.StatusBadRequest, err.Error(), delegationDocs)
	default:
		WriteError(w, http.StatusInternalServerError, "the session couldn't be saved", delegationDocs)
	}
}

// apiAgentSessionNew — POST /delegate/sessions {scope: {orgs, tiles} | null,
// model}: the person's agent → {id, scope, model, tainted, connection:
// {counts}}. A handle for one conversation: what it may see and the model
// it is on.
func (s *Server) apiAgentSessionNew(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		Scope *delegation.SessionScope `json:"scope"`
		Model string                   `json:"model"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, http.StatusBadRequest, `need {scope: {orgs, tiles} | null, model: "<upstream>/<model>"}`, delegationDocs)
		return
	}
	h, err := s.Delegation.NewAgentSession(p.UserID, p.Agent, body.Scope, body.Model)
	if err != nil {
		s.writeSessionErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, s.sessionView(p, h))
}

// apiAgentSessionGet — GET /delegate/sessions/{id}.
func (s *Server) apiAgentSessionGet(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	h, found := s.Delegation.AgentSession(p.UserID, p.Agent, r.PathValue("id"))
	if !found {
		s.writeSessionErr(w, delegation.ErrNoAgentSession)
		return
	}
	WriteJSON(w, http.StatusOK, s.sessionView(p, h))
}

// apiAgentSessionPatch — PATCH /delegate/sessions/{id} {scope?, model?}.
// The scope may always change (the rules still filter). The model may
// change only to one every tainted org's rules allow: the conversation
// already holds those orgs' data, and it goes where the model goes.
// Otherwise 409 {code: "model_taint", orgs, reason} — the way forward is a
// new session.
func (s *Server) apiAgentSessionPatch(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		Scope *delegation.SessionScope `json:"scope"`
		Model *string                  `json:"model"`
		raw   map[string]any
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var raw map[string]any
	if err := DecodeJSON(r, &raw); err != nil {
		WriteError(w, http.StatusBadRequest, `need {scope?: {orgs, tiles} | null, model?}`, delegationDocs)
		return
	}
	_, setScope := raw["scope"]
	if m, ok := raw["model"].(string); ok {
		body.Model = &m
	}
	if sc, ok := raw["scope"].(map[string]any); ok {
		body.Scope = &delegation.SessionScope{Orgs: stringsOf(sc["orgs"]), Tiles: stringsOf(sc["tiles"])}
	}
	id := r.PathValue("id")
	var taint map[string]any
	h, err := s.Delegation.UpdateAgentSession(p.UserID, p.Agent, id, func(h *delegation.AgentSession) error {
		if body.Model != nil && *body.Model != h.Model && s.AgentWorld != nil {
			var orgs []string
			reason := ""
			for _, o := range h.Tainted {
				if err := s.AgentWorld.AgentModelAllowedIn(o, *body.Model); err != nil {
					orgs = append(orgs, o)
					if reason == "" {
						reason = err.Error()
					}
				}
			}
			if len(orgs) > 0 {
				taint = map[string]any{"code": "model_taint", "orgs": orgs, "reason": reason, "docs": delegationDocs,
					"error": "this conversation has seen data of " + strings.Join(orgs, ", ") + ", which " + *body.Model + " may not see: start a new session to change to it"}
				return errors.New("model_taint")
			}
		}
		if body.Model != nil {
			h.Model = *body.Model
		}
		if setScope {
			h.Scope = body.Scope
		}
		return nil
	})
	if taint != nil {
		WriteJSON(w, http.StatusConflict, taint)
		return
	}
	if err != nil {
		s.writeSessionErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, s.sessionView(p, h))
}

func stringsOf(v any) []string {
	out := []string{}
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			if str, ok := x.(string); ok {
				out = append(out, str)
			} else {
				out = append(out, "") // not a name: the store refuses the scope
			}
		}
	}
	return out
}

// apiAgentSessionDelete — DELETE /delegate/sessions/{id}: 204.
func (s *Server) apiAgentSessionDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	if found, _ := s.Delegation.DeleteAgentSession(p.UserID, p.Agent, r.PathValue("id")); !found {
		s.writeSessionErr(w, delegation.ErrNoAgentSession)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// redactedConnection is the view as it may enter a model's context: the
// tiles the conversation is connected to by name, and everything else —
// blocked, no-access, hidden — as counts and org-level reasons only. A
// blocked tile's name is data of the org that blocked it.
func redactedConnection(v agentpolicy.View) map[string]any {
	tiles := []map[string]any{}
	reasons := map[string]map[string]any{} // org → {blocked, reason}
	for _, t := range v.Tiles {
		switch t.State {
		case agentpolicy.Connected:
			tiles = append(tiles, map[string]any{"tile": t.Tile, "name": t.Name, "org": t.Org, "harnesses": t.Harnesses})
		case agentpolicy.Blocked:
			org := t.By
			if org == "" {
				org = t.Org
			}
			e := reasons[org]
			if e == nil {
				e = map[string]any{"org": org, "blocked": 0, "reason": t.Reason, "rule": t.Rule}
				reasons[org] = e
			}
			e["blocked"] = e["blocked"].(int) + 1
		}
	}
	blocked := []map[string]any{}
	for _, e := range reasons {
		blocked = append(blocked, e)
	}
	slices.SortFunc(blocked, func(a, b map[string]any) int { return strings.Compare(a["org"].(string), b["org"].(string)) })
	return map[string]any{"model": v.Model, "scope": v.Scope, "orgs": v.Orgs, "tiles": tiles, "blocked": blocked, "counts": v.Counts}
}

// apiAgentSessionConnection — GET /delegate/sessions/{id}/connection
// [?whatIf=<model>]: the connection view for the handle, for the agent:
// connected tiles by name; blocked, hidden and no-access ones as counts
// and org-level reasons (redactedConnection). whatIf adds what changing
// the model would connect and disconnect, as counts, and whether the
// handle's taint allows the change.
func (s *Server) apiAgentSessionConnection(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	h, found := s.Delegation.AgentSession(p.UserID, p.Agent, r.PathValue("id"))
	if !found || s.AgentWorld == nil {
		s.writeSessionErr(w, delegation.ErrNoAgentSession)
		return
	}
	whatIf := strings.TrimSpace(r.URL.Query().Get("whatIf"))
	view, change := s.connectionOf(p, h, whatIf)
	out := redactedConnection(view)
	out["id"], out["tainted"] = h.ID, h.Tainted
	if change != nil {
		var orgs []string
		for _, o := range h.Tainted {
			if s.AgentWorld.AgentModelAllowedIn(o, whatIf) != nil {
				orgs = append(orgs, o)
			}
		}
		out["whatIf"] = map[string]any{"model": whatIf, "connects": len(change.Connect), "disconnects": len(change.Disconnect), "counts": change.Counts,
			"allowed": len(orgs) == 0, "taintedOrgs": orgs}
	}
	WriteJSON(w, http.StatusOK, out)
}

// apiDelegateMap — GET /delegate/map: the workspace as the person sees it,
// compact, for a conversation: tiles (title, kind, orgs, state, agent
// level, whether a tile agent of theirs runs there), screens with the
// tiles they hold, the person's orgs — within the handle's scope and the
// orgs' rules, with what is left out as counts. Built from the registry,
// the session directory and the broker's screens; it keeps no state.
func (s *Server) apiDelegateMap(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if p.UserID == "" || p.Component != "" {
		WriteError(w, http.StatusForbidden, "the workspace map is a person's, or their agent's", delegationDocs)
		return
	}
	h, hasHandle := s.handleOf(p)
	running := map[string]int{}
	if s.Term != nil {
		for _, si := range s.Term.ListFor(term.HomeKey(personOf(p)), "", nil) {
			if si.Kind != term.KindAgent || len(si.Tiles) > 0 && slices.ContainsFunc(si.Tiles, func(t string) bool { return s.hidesFor(p, t) }) {
				continue
			}
			for _, t := range s.tilesOf(si) {
				running[t]++ // a session inside a tile is that tile's; one on several tiles is each one's
			}
		}
	}
	tiles := []map[string]any{}
	hiddenByYou, blocked := 0, 0
	left := map[string]bool{}
	for _, c := range s.Reg.Components() {
		if c.IsTemplate() || isChrome(c.Path) || !p.CanReadTile(c.Path) {
			continue
		}
		switch {
		case hasHandle && !s.inSessionScope(h, c.Path):
			hiddenByYou++
			left[c.Path] = true
			continue
		case p.Agent != "" && s.agentPolicy().TileAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: c.Path, Model: p.AgentModel}) != nil:
			blocked++
			left[c.Path] = true
			continue
		}
		level, _ := s.agentLevelOf(c)
		kind := "page"
		if c.HasBackend() {
			kind = "app"
		}
		row := map[string]any{"tile": c.Path, "title": c.Manifest.DisplayTitle(), "kind": kind, "orgs": s.orgsOf(c.Path),
			"state": string(s.Reg.LifecycleState(c.Path)), "agent": level, "tileAgents": running[c.Path]}
		if level == registry.AgentOff {
			row["agent"] = level
		}
		if isMCPTile(c) {
			row["mcp"] = true // an MCP server: its endpoint is /api/<tile>/mcp (delegatemcp.go)
		}
		tiles = append(tiles, row)
		s.taint(p, c.Path) // its name and title are its org's data
	}
	if src, ok := s.ChangeSets.(TileStandingSource); ok {
		paths := make([]string, len(tiles))
		for i, row := range tiles {
			paths[i] = row["tile"].(string)
		}
		open := src.OpenPRs(paths)
		for _, row := range tiles {
			if n := open[row["tile"].(string)]; n > 0 {
				row["prs"] = n // pull requests open to it (GET /delegate/tile names them)
			}
		}
	}
	out := map[string]any{"user": p.UserID, "tiles": tiles, "leftOut": map[string]int{"hiddenByYou": hiddenByYou, "blocked": blocked}}
	if s.AgentWorld != nil {
		// a screen's tiles as a line of this conversation's sees them (changeset_screen.go): the others a count (D362)
		sees := s.screenSees(personOf(p), planAgent{p: p})
		own := p.Agent == "" || s.AgentPrefs.ScreensAllowed(p.UserID)
		out["screens"] = s.AgentWorld.AgentScreens(personOf(p), func(tile string) bool { return left[tile] || !sees(tile) }, own)
		if !own {
			out["ownScreensOff"] = true // "Let my agent see and arrange my screens" is off: the agent can say why
		}
		out["orgs"] = s.AgentWorld.AgentPersonOrgs(personOf(p))
	}
	WriteJSON(w, http.StatusOK, out)
}

// ---- what a start resolves to (D228 C0, second round) ----

// startHarness is one harness an agent session of the person's agent may
// run on a tile, with what a start of it resolves to.
type startHarness struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Mode        string `json:"mode"` // the mode a start that names none opens in
	Asks        bool   `json:"asks"` // that mode asks its person before it acts
	Net         string `json:"net"`  // the network a session of it gets there (startnet.go); with no tile, what the preference names ("" the tile's default)
	NetLabel    string `json:"netLabel,omitempty"`
	API         bool   `json:"api"`         // tile-API access
	NeedsTicket bool   `json:"needsTicket"` // the person approves each start (their preference doesn't let it start unasked)
	// NoSignIn: it runs here with no sign-in of the person's — the
	// workspace's LLM connector serves it (G8). A brief's card says so.
	NoSignIn bool `json:"noSignIn"`
	// SignIn: what a session of it would run on here as things are (D230)
	// — "connector" (the workspace's LLM connector serves), "own" (the
	// tile's own login, as a session last saw it), "needed" (neither: it
	// would start signed out). Never the person's saved sign-in: a session
	// their agent starts has one only where they tick it on that start's
	// approval. Absent: nothing is known yet.
	SignIn string `json:"signIn,omitempty"`
	// SignInOffered: the person has a saved sign-in the start's approval
	// will offer as a line to tick — that one exists, nothing of it.
	SignInOffered bool `json:"signInOffered,omitempty"`
	// signInID: the saved sign-in a start's approval may offer, for the
	// preview only (sessionPreview); never in this route's answer
	signInID string
	// asked: the network the person's preference names, before it is what
	// they may have there ("" none)
	asked string
}

// startDefaultsView is GET /delegate/start-defaults' answer.
type startDefaultsView struct {
	Tile      string         `json:"tile"`
	Harness   string         `json:"harness"` // what a start that names none opens on (defaultHarness, then the person's own choices)
	Harnesses []startHarness `json:"harnesses"`
	Why       string         `json:"why,omitempty"` // no harness may run there: the rule's reason
	// Chosen is what a start the agent files now would preselect on the
	// approval, with where each part came from (D250): the agent reads its
	// person's choice for the tile here, so it stops asking — and sets
	// nothing (GET /delegate/start-defaults only).
	Chosen *startChosen `json:"chosen,omitempty"`
}

// startChosen is startDefaultsView.Chosen — and a start's dry run's
// `chosen`: what its approval would preselect (D380), with ModeHeld, xbind's
// line when the coding agent it names is held to a mode that asks.
type startChosen struct {
	Harness  string            `json:"harness"`
	Model    string            `json:"model"`
	Mode     string            `json:"mode"`
	Asks     bool              `json:"asks"`
	From     map[string]string `json:"from"`
	ModeHeld string            `json:"modeHeld,omitempty"`
}

func (d startDefaultsView) of(id string) (startHarness, bool) {
	for _, h := range d.Harnesses {
		if h.ID == id {
			return h, true
		}
	}
	return startHarness{}, false
}
func (d startDefaultsView) allows(id string) bool    { _, ok := d.of(id); return id != "" && ok }
func (d startDefaultsView) modeFor(id string) string { h, _ := d.of(id); return h.Mode }
func (d startDefaultsView) netFor(id string) string  { h, _ := d.of(id); return h.asked }

// startDefaults resolves what a start by p's agent on tile opens with when
// it names nothing: per harness the tile's orgs' rules allow (the policy's
// SessionAllows — their harness lists, and whether the harness can run
// where the tile's sessions must), the mode, network and API access of the
// person's preference for agent-started sessions (the policy's StartPrefs:
// only a mode that asks starts unasked) or, where each start is approved,
// the harness's work mode (D251). One
// place: the preview of a start request, the unasked start, a plan's start
// line, the approval's preselection (startPick) and
// GET /delegate/start-defaults all read it. The default is defaultHarness's,
// then the person's own choices win over it (D250). On several tiles
// (others: startseveral.go) a harness is one each allows; no such start goes
// unasked, and what the person keeps for a tile is the first's.
func (s *Server) startDefaults(p auth.Principal, tile string, others ...string) startDefaultsView {
	out := startDefaultsView{Tile: tile, Harnesses: []startHarness{}}
	pol := s.agentPolicy()
	sub := delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: tile, Model: p.AgentModel}
	provs := agent.Providers()
	llm := startLLMOf(s, p, tile, provs, others...)
	for _, prov := range provs {
		err := pol.SessionAllows(sub, prov.ID)
		if why := s.connectorOnlyWhyNot(p, tile, prov); err == nil && why != "" { // xbin Agent, where the connector can't serve the person (D342)
			err = errors.New(why)
		}
		if why := s.harnessWhyNot(p, others, prov); err == nil && why != "" { // …and each tile beside it
			err = errors.New(why)
		}
		if err != nil {
			if out.Why == "" {
				out.Why = err.Error()
			}
			continue
		}
		h := startHarness{ID: prov.ID, Name: prov.Name, API: true, NeedsTicket: true}
		// a start with no sheet: only in a mode that asks — the preference's, else its asking one, as the open
		// takes it (term/delegate.go); anything else is approved on the sheet, where it opens by default in the
		// coding agent's work mode (D251)
		if prefs, ok := pol.StartPrefs(p.UserID, tile, prov.ID); ok && len(others) == 0 && prov.Asks(cmp.Or(prefs.Mode, prov.AskingMode())) {
			h.Mode, h.Net, h.API, h.NeedsTicket = cmp.Or(prefs.Mode, prov.AskingMode()), prefs.Net, prefs.API, false
		} else {
			h.Mode = workMode(prov)
		}
		h.Asks, h.asked = prov.Asks(h.Mode), h.Net
		sn := s.startNet(p, tile, others, h.asked, h.API)
		h.Net, h.NetLabel, h.API = sn.Net, sn.Label, sn.API
		h.NoSignIn = noSignIn(llm[prov.ID])
		// (never a saved sign-in by itself: the sheet offers one, unticked — the id is the preview's, not this answer's)
		h.SignIn, h.signInID, _ = startSignIn(s, p, tile, prov, llm[prov.ID], h.NeedsTicket, others...)
		h.SignInOffered = h.signInID != ""
		out.Harnesses = append(out.Harnesses, h)
	}
	out.Harness = defaultHarness(out.Harnesses, llm)
	// the person's own: their choice remembered for this tile, then their
	// preference — an allowed one wins over the workspace's default (D250)
	prefs := s.startPrefsOf(p.UserID)
	if ts, ok := prefs.AgentSessions.Tiles[tile]; ok && out.allows(ts.Harness) {
		out.Harness = ts.Harness
	} else if out.allows(prefs.AgentSessions.Harness) {
		out.Harness = prefs.AgentSessions.Harness
	}
	if len(out.Harnesses) > 0 {
		out.Why = ""
	} else if out.Why == "" {
		out.Why = "no coding agent may run on " + cmp.Or(tile, "a tile in this workspace")
	}
	return out
}

// startLLMOf is what a new agent session of p's on tile would run on, per
// harness (term's AgentLLM: the connector, their own sign-in, or neither);
// nil when sessions get nothing of the connector. A var for tests.
var startLLMOf = func(s *Server, p auth.Principal, tile string, provs []agent.Provider, others ...string) map[string]*term.ProviderLLM {
	if s.Term == nil {
		return nil
	}
	person := personOf(p)
	return s.Term.AgentLLM(person.UserID, s.Term.LoginKey(p, tile, others...), tile, provs, others...) // the home a session it starts there mounts (term/signinhome.go)
}

// startSignIn is what a session of prov started for p — a person's agent —
// on tile would sign in with: never a saved sign-in by itself (the agent
// directs the session). signIn is what it runs on as things are — the
// connector, the tile's own login as a session last saw it, or "needed";
// offer is the person's default saved sign-in the approval's sheet NAMES —
// approving the start is accepting it (D268; term's SigninForStart) — only
// for a start they approve, and only where a session of their own there
// would carry it: not where the connector serves by a rule or their own
// choice (connectorServes); need is the trust line that goes with it where
// the tile's source isn't only theirs. With no tile (start-defaults'
// workspace view, D300) the offer is the one an approval on a tile of the
// person's own, which nobody else changes, would make. A var for tests.
var startSignIn = func(s *Server, p auth.Principal, tile string, prov agent.Provider, row *term.ProviderLLM, approved bool, others ...string) (signIn, offer string, need *term.SigninTrust) {
	if s.Term == nil {
		return "", "", nil
	}
	if approved && !connectorServes(row) && s.Signins != nil && s.signinsAvail().OK {
		if tile == "" {
			own := signins.Source{Owner: "user:" + p.UserID, OwnerKind: "you", OwnerID: p.UserID}
			if sg := s.Term.SigninForPlanned(p, prov, own, row != nil && row.Forced); sg != nil {
				offer = sg.ID
			}
		} else if sg, trust := s.Term.SigninForStart(p, tile, prov, row != nil && row.Forced, others...); sg != nil {
			offer, need = sg.ID, trust
		}
	}
	signedIn, known := s.Term.HomeLogin(s.Term.LoginKey(p, tile, others...), prov.ID) // that home's own login, as a session last saw it
	switch {
	case noSignIn(row) && !(known && signedIn && row.Use == "own-first"):
		return "connector", offer, need
	case known && signedIn:
		return "own", offer, need
	case known:
		return "needed", offer, need
	}
	return "", offer, need
}

// approvalSignIn is startSignIn for a start the person is about to approve
// (a request's preview, a plan's start line).
func (s *Server) approvalSignIn(p auth.Principal, tile string, prov agent.Provider, others ...string) (signIn, offer string, need *term.SigninTrust) {
	return startSignIn(s, p, tile, prov, startLLMOf(s, p, tile, []agent.Provider{prov}, others...)[prov.ID], true, others...)
}

// plannedSignIn is the saved sign-in a start line NAMES (as approvalSignIn's:
// the line's tick accepts it, D268) for a tile the same plan creates for
// owner (D230): the person's default, where the new tile will be theirs
// alone (term's SigninForPlanned). "" otherwise.
func (s *Server) plannedSignIn(p auth.Principal, tile, owner string, prov agent.Provider) string {
	if s.Term == nil || s.Signins == nil || s.SigninSourcePlanned == nil || !s.signinsAvail().OK {
		return ""
	}
	row := startLLMOf(s, p, tile, []agent.Provider{prov})[prov.ID]
	if connectorServes(row) {
		return ""
	}
	if sg := s.Term.SigninForPlanned(p, prov, s.SigninSourcePlanned(p.UserID, tile, owner), row != nil && row.Forced); sg != nil {
		return sg.ID
	}
	return ""
}

// connectorServes: a session of a person's own of this harness here would
// run on the workspace's connector whatever saved sign-in they have — the
// rule in force (the workspace's connector-first or connector-only, an
// org's, the person's own choice of the connector) gives it the connector,
// and the connector can serve it (D268). Under own-first a person's own
// session takes their saved sign-in, even where the home was seen signed
// out (row.Use "connector"): so does a start they approve. Where the
// connector can't serve the harness the saved sign-in is all it has.
func connectorServes(row *term.ProviderLLM) bool {
	return row != nil && row.Connector && (row.Rule == sdkacp.UseConnector || row.Rule == "" && row.Use == "connector")
}

// noSignIn: the connector serves this harness here, whatever sign-ins the
// person has — "connector", or "own-first" (their own sign-in when a
// session finds one, else the connector).
func noSignIn(row *term.ProviderLLM) bool {
	return row != nil && row.Connector && (row.Use == "connector" || row.Use == "own-first")
}

// connectorFirst is the order a start that names no coding agent tries the
// ones the workspace's LLM connector serves, ahead of the rest in the
// catalog's (D300): OpenCode first. It runs whatever model the connector
// offers as that model — its config set up by xbin, the connector's models
// listed — where Codex and Claude Code are shaped for their makers' own.
// (xbin Agent, which runs on nothing else, comes before all of these:
// defaultHarness's step 2.)
var connectorFirst = []string{"opencode"}

// defaultHarness is the coding agent a start by a person's agent opens on
// when it names none (D300, D342), from hs — the harnesses the tile's rules
// allow (SessionAllows) and that can start there (an xbin Agent the
// connector can't serve the person isn't among them), in the catalog's
// order — and llm, what a session of each would run on (nil: sessions get
// nothing of the connector):
//
//  1. one the person's preference lets start unasked (!NeedsTicket): their
//     saved choice;
//  2. else xbin Agent (D342): wherever it is among hs it can start — its
//     program is there and the connector serves the person on the tile;
//  3. else the first that would run on the person's own sign-in: its home's
//     login as an agent session last saw it there (SignIn "own" — never
//     where a rule gives the harness the connector: startSignIn says
//     "connector" then, and a forced row, which the connector alone may
//     serve, is never theirs), or a saved sign-in the start's approval
//     offers (SignInOffered);
//  4. else the first the workspace's connector serves (NoSignIn: Use
//     "connector" or "own-first"), in connectorFirst's order, then the
//     catalog's;
//  5. else the first allowed — it may need a sign-in, which its approval
//     or its session asks for.
//
// The person's choice remembered for the tile and their preference for the
// sessions their agent starts win over all of it (startDefaults, startPick).
// Where xbin Agent can't start, the pick is what it was before D342.
func defaultHarness(hs []startHarness, llm map[string]*term.ProviderLLM) string {
	if len(hs) == 0 {
		return ""
	}
	for _, h := range hs {
		if !h.NeedsTicket {
			return h.ID
		}
	}
	if slices.ContainsFunc(hs, func(h startHarness) bool { return h.ID == sdkacp.XbinAgentID }) {
		return sdkacp.XbinAgentID
	}
	for _, h := range hs {
		if row := llm[h.ID]; (h.SignIn == "own" || h.SignInOffered) && (row == nil || !row.Forced) {
			return h.ID
		}
	}
	for _, id := range connectorFirst {
		if i := slices.IndexFunc(hs, func(h startHarness) bool { return h.ID == id }); i >= 0 && hs[i].NoSignIn {
			return id
		}
	}
	for _, h := range hs {
		if h.NoSignIn {
			return h.ID
		}
	}
	return hs[0].ID
}

// byTileQuery is the tile a request names in ?tile=.
func byTileQuery(_ *Server, _ auth.Principal, r *http.Request, _ string) string {
	return strings.Trim(r.URL.Query().Get("tile"), "/")
}

// apiStartDefaults — GET /delegate/start-defaults?tile=[&tiles=…]: what a tile agent
// started there by the person's agent would open with — {tile, harness,
// harnesses: [{id, name, mode, asks, net, api, needsTicket}], why?} — so
// the agent can say it truthfully before it asks. The person's terminal
// level on the tile is needed to start one at all (403 otherwise). tiles,
// repeated, the tiles beside it of a start on several.
//
// With no ?tile= (D300): the same answer for no tile — the workspace's
// rules alone (no org's), the connector as it serves the person, the
// logins a session saw in their own home, a saved sign-in as an approval on
// a tile of their own would offer it — and no chosen. A tile can still
// narrow it: its orgs' lists and model rules, a home of its own.
func (s *Server) apiStartDefaults(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	named := strings.Trim(r.URL.Query().Get("tile"), "/")
	if named == "" {
		WriteJSON(w, http.StatusOK, s.startDefaults(p, ""))
		return
	}
	tile := s.sessionTile(named) // a directory inside a tile starts on that tile, and is decided on it
	if tile == "" || !p.CanTerminalTileVia(tile) {
		WriteError(w, http.StatusForbidden, p.UserID+" doesn't have terminal access there: their agent can't start a tile agent", delegationDocs)
		return
	}
	others := s.askTiles(p, sessionAsk{Cwd: tile, Tiles: r.URL.Query()["tiles"]})[1:]
	h, has := s.handleOf(p)
	if refusal, why, _ := s.tilesRefusal(p, h, has, others); why != "" {
		delegateRefuse(w, http.StatusForbidden, refusal, DelegateRead.String(), why)
		return
	}
	if i := slices.IndexFunc(others, func(t string) bool { return !p.CanTerminalTileVia(t) }); i >= 0 {
		WriteError(w, http.StatusForbidden, p.UserID+" doesn't have terminal access to "+others[i]+": their agent can't start a tile agent there", delegationDocs)
		return
	}
	for _, t := range others {
		s.taint(p, t) // what may run there is its orgs' rules (the first's: the gate)
	}
	out := s.startDefaults(p, tile, others...)
	if pick, why := s.startPick(p, tile, startSuggestion{}, nil, others...); why == "" {
		prov, _ := agent.Lookup(pick.Harness)
		out.Chosen = &startChosen{Harness: pick.Harness, Model: pick.Model, Mode: pick.Mode, Asks: prov.Asks(pick.Mode), From: pick.From}
	}
	WriteJSON(w, http.StatusOK, out)
}

// sessionOrgs reads {orgs: […]} and checks each is one the person can see
// ("workspace", an org of theirs, or one a tile they read is under): an
// org they can't see is refused like one that isn't there.
func (s *Server) sessionOrgs(w http.ResponseWriter, r *http.Request, p auth.Principal) ([]string, bool) {
	var body struct {
		Orgs []string `json:"orgs"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := DecodeJSON(r, &body); err != nil || len(body.Orgs) == 0 || len(body.Orgs) > 200 {
		WriteError(w, http.StatusBadRequest, "need {orgs: [id, …]} (1 to 200)", delegationDocs)
		return nil, false
	}
	for _, o := range body.Orgs {
		if o == "" || len(o) > 200 || s.AgentWorld == nil || !s.AgentWorld.AgentOrgVisible(personOf(p), o) {
			WriteError(w, http.StatusForbidden, "no org "+strconv.Quote(o)+" that "+p.UserID+" can see", delegationDocs)
			return nil, false
		}
	}
	return body.Orgs, true
}

// taintBody reads {orgs?: […], web?: true} — at least one — and checks
// each org as sessionOrgs does.
func (s *Server) taintBody(w http.ResponseWriter, r *http.Request, p auth.Principal) ([]string, bool, bool) {
	var body struct {
		Orgs []string `json:"orgs"`
		Web  bool     `json:"web"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := DecodeJSON(r, &body); err != nil || len(body.Orgs) == 0 && !body.Web || len(body.Orgs) > 200 {
		WriteError(w, http.StatusBadRequest, "need {orgs?: [id, …] (at most 200), web?: true}, at least one", delegationDocs)
		return nil, false, false
	}
	for _, o := range body.Orgs {
		if o == "" || len(o) > 200 || s.AgentWorld == nil || !s.AgentWorld.AgentOrgVisible(personOf(p), o) {
			WriteError(w, http.StatusForbidden, "no org "+strconv.Quote(o)+" that "+p.UserID+" can see", delegationDocs)
			return nil, false, false
		}
	}
	return body.Orgs, body.Web, true
}

// apiAgentSessionAllows — POST /delegate/sessions/{id}/allows {orgs}: does
// the session's model satisfy those orgs' rules? → {allowed, reasons:
// {org: why}}. For what the agent keeps itself (its notebook): a page
// stamped with orgs is readable in a session only if this says yes.
func (s *Server) apiAgentSessionAllows(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	h, found := s.Delegation.AgentSession(p.UserID, p.Agent, r.PathValue("id"))
	if !found {
		s.writeSessionErr(w, delegation.ErrNoAgentSession)
		return
	}
	orgs, ok := s.sessionOrgs(w, r, p)
	if !ok {
		return
	}
	reasons := map[string]string{}
	for _, o := range orgs {
		if err := s.AgentWorld.AgentModelAllowedIn(o, h.Model); err != nil {
			reasons[o] = err.Error()
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{"id": h.ID, "model": h.Model, "allowed": len(reasons) == 0, "reasons": reasons})
}

// apiAgentSessionTaint — POST /delegate/sessions/{id}/taint {orgs}: the
// conversation took in data of those orgs through something xbind didn't
// see (a notebook page stamped with them): add them to the session's
// taint. Add-only — nothing takes an org out — and only orgs whose rules
// the session's model satisfies: data it may not see isn't data it may
// read (409 {code: "model_taint", orgs, reason} otherwise). → the session.
func (s *Server) apiAgentSessionTaint(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionCaller(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	h, found := s.Delegation.AgentSession(p.UserID, p.Agent, id)
	if !found {
		s.writeSessionErr(w, delegation.ErrNoAgentSession)
		return
	}
	orgs, web, ok := s.taintBody(w, r, p)
	if !ok {
		return
	}
	if web { // the conversation has read the web: a handle it renews carries that too (D239)
		if err := s.Delegation.MarkWeb(p.UserID, p.Agent, id); err != nil {
			s.writeSessionErr(w, err)
			return
		}
		if len(orgs) == 0 {
			h, _ = s.Delegation.AgentSession(p.UserID, p.Agent, id)
			WriteJSON(w, http.StatusOK, s.sessionView(p, h))
			return
		}
	}
	var refused []string
	reason := ""
	for _, o := range orgs {
		if err := s.AgentWorld.AgentModelAllowedIn(o, h.Model); err != nil {
			refused = append(refused, o)
			if reason == "" {
				reason = err.Error()
			}
		}
	}
	if len(refused) > 0 {
		WriteJSON(w, http.StatusConflict, map[string]any{"code": "model_taint", "orgs": refused, "reason": reason, "docs": delegationDocs,
			"error": "this session's model may not see data of " + strings.Join(refused, ", ") + ": it can't take it in"})
		return
	}
	if err := s.Delegation.TaintAgentSession(p.UserID, p.Agent, id, orgs); err != nil {
		s.writeSessionErr(w, err)
		return
	}
	h, _ = s.Delegation.AgentSession(p.UserID, p.Agent, id)
	WriteJSON(w, http.StatusOK, s.sessionView(p, h))
}

// RearmDelegateNotices schedules, at boot, the expiry notice of every
// request that waits or is an unused ticket — the timers of the xbind that
// stopped are gone. One that fell due meanwhile is told at once; reading
// the request already answers "expired" either way (the store resolves
// expiry on every read).
func (s *Server) RearmDelegateNotices() {
	if s.Delegation == nil || s.HolderNotify == nil {
		return
	}
	for _, user := range s.Delegation.People() {
		reqs, _ := s.Delegation.Requests(user, false)
		for _, req := range reqs {
			switch {
			case req.Agent == "":
			case req.State == delegation.Pending || req.State == delegation.Approved:
				s.notifyAt(req.Expires, user, req.ID, req.Agent)
			case req.State == "expired":
				s.HolderNotify(req.Agent, user, "request", req.ID) // it expired while xbind was down, or just before (decided ones are kept a day)
			}
		}
	}
}
