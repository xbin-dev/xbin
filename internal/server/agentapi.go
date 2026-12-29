package server

// Agent sessions over HTTP (D74, docs/protocol.md §/api/xbin): create one
// on a tile, prompt it, cancel a turn, answer a permission request, replay
// or follow its event log. Live events ride /ws/events as `session`
// events (topic session.<id>), filtered like `term` events to the owner
// and admins. The session itself lives in internal/term (agent.go).

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/term"
)

func (s *Server) registerAgentAPI() {
	s.RegisterAPI("GET /agent/providers", s.apiAgentProviders)
	s.RegisterAPI("POST /term/sessions", s.apiAgentCreate)
	s.RegisterAPI("GET /term/sessions/{id}", s.apiAgentGet)
	s.RegisterAPI("DELETE /term/sessions/{id}", s.apiAgentDelete)
	s.RegisterAPI("POST /term/sessions/{id}/prompt", s.apiAgentPrompt)
	s.RegisterAPI("POST /term/sessions/{id}/queue", s.apiAgentQueue)           // a message whatever the agent is doing (D197)
	s.RegisterAPI("DELETE /term/sessions/{id}/queue", s.apiAgentUnqueue)       // take the held messages back
	s.RegisterAPI("DELETE /term/sessions/{id}/queue/{qid}", s.apiAgentUnqueue) // …or one
	s.RegisterAPI("POST /term/sessions/{id}/cancel", s.apiAgentCancel)
	s.RegisterAPI("POST /term/sessions/{id}/restart", s.apiAgentRestart)
	s.RegisterAPI("POST /term/sessions/{id}/permissions/{pid}", s.apiAgentPermit)
	s.RegisterAPI("POST /term/sessions/{id}/elicitations/{eid}", s.apiAgentElicit)
	s.registerDeviceSignin() // a Codex session's "Sign in with ChatGPT", its person's alone (agentdevice.go)
	s.RegisterAPI("POST /term/sessions/{id}/options", s.apiAgentSetOption)
	s.RegisterAPI("GET /term/sessions/{id}/events", s.apiAgentEvents)
	s.RegisterAPI("GET /term/sessions/{id}/image", s.apiAgentImage) // a picture of one of them (agentimage.go)
	s.RegisterAPI("GET /term/sessions/{id}/log", s.apiAgentLog)
	s.RegisterAPI("GET /term/sessions/{id}/diff", s.apiAgentDiff) // the full patch behind a files.changed
	// past sessions (term/history.go): the persisted transcripts
	s.RegisterAPI("GET /agent/history", s.apiAgentHistory)
	s.RegisterAPI("GET /agent/history/{id}/events", s.apiAgentHistoryEvents)
	s.RegisterAPI("GET /agent/history/{id}/image", s.apiAgentHistoryImage)
	s.RegisterAPI("DELETE /agent/history/{id}", s.apiAgentHistoryDelete)
}

// SessionEvent is the Manager.OnEvent hook: every logged agent event, as
// one `session` hub event.
func (s *Server) SessionEvent(cwd string, ev term.SessionEvent) {
	if s.Hub == nil {
		return
	}
	e := events.Event{Type: "session", Topic: "session." + ev.ID, Component: cwd, Data: ev}
	if agent.MayHaveRefs(ev.Event) { // whoever asks for pictures by reference gets one form of it, made once (D416)
		e.Light = &events.Light{Make: func() events.Event {
			return events.Event{Type: e.Type, Topic: e.Topic, Component: e.Component, Data: ev.ByRef()}
		}}
	}
	s.Hub.Publish(e)
}

// agentCreateBody is POST /term/sessions' body — a person's own, and,
// read strictly with a workspace agent's "brief" and "continue", a
// delegate's (delegatedStart embeds it: one field list, so a field added
// here is a delegate's too, never refused for it — D252).
type agentCreateBody struct {
	Cwd      string            `json:"cwd"`
	Tiles    []string          `json:"tiles"` // a session on several tiles: all of them, cwd's among them or not (severalapi.go); never a workspace agent's (strictStart)
	Kind     string            `json:"kind"`
	Provider string            `json:"provider"`
	Mode     string            `json:"mode"`
	Net      string            `json:"net"`
	GPU      string            `json:"gpu"`
	Name     string            `json:"name"`
	Model    string            `json:"model"`
	Resume   string            `json:"resume"`
	LLM      string            `json:"llm"`    // who serves its model calls: connector | own (agentllm.go)
	Signin   string            `json:"signin"` // which saved sign-in: an id, "none", or absent — the person's default (agentsignins.go)
	Home     string            `json:"home"`   // "ask": this client asks its person which home first (signinshome.go, D255)
	API      *bool             `json:"api"`
	VM       bool              `json:"vm"`
	Options  map[string]string `json:"options"`
	// Prompt: a workspace agent's start only — what the session is told first
	Prompt string `json:"prompt"`
}

// apiAgentCreate opens an agent session: {cwd, kind:"agent", provider?,
// mode?, net?, api?, gpu?, vm?, name?, resume?, llm?, signin?} → SessionInfo (status starting).
// No provider: the default for the caller on the tile (defaultProvider).
// signin picks the saved sign-in (D230, agentsignins.go): one of the
// caller's by id, "none" for none, absent for their default — put into the
// session only where the shared-tile rule allows (the row's signin says).
// llm picks who serves its model calls where the workspace has an LLM
// connector — "connector" or "own"; absent, the person's saved default,
// then the workspace's.
// ?deployment= is the session's target (D127p) — the body never gains a field:
// a deployment of the tile, echoed in the SessionInfo; absent, the default.
// net/api/gpu/vm are the sandbox pickers a shell's socket takes (api false = a
// code-only sandbox, no terminal token; vm true = a VM sandbox). resume names a past session of the
// caller's on this tile (GET /agent/history) to reopen (session/load); 409
// when that agent cannot.
func (s *Server) apiAgentCreate(w http.ResponseWriter, r *http.Request) {
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "terminals are not enabled")
		return
	}
	var body agentCreateBody
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		apiErr(w, http.StatusBadRequest, "need {cwd, kind:\"agent\", provider, mode?, model?, options?, net?, api?, gpu?, vm?, name?, resume?, llm?, signin?, home?, prompt?}")
		return
	}
	if body.Model != "" { // shorthand for options.model
		if body.Options == nil {
			body.Options = map[string]string{}
		}
		body.Options["model"] = body.Model
	}
	if body.Kind != term.KindAgent {
		apiErr(w, http.StatusBadRequest, "kind must be \"agent\" (shell sessions open on /ws/term)")
		return
	}
	if len(body.Name) > 64 {
		body.Name = body.Name[:64]
	}
	if agentDriven(auth.PrincipalOf(r), r, s.Term.AgentToken) {
		apiErr(w, http.StatusForbidden, "an agent session cannot open agent sessions from its sandbox")
		return
	}
	// a person's workspace agent: how the delegate gate authorised the start
	// (delegate.go). Starting on the person's preference, the mode and the
	// pickers are the preference's — sending them is asking for something
	// else, which needs the person's approval.
	start := delegateStartOf(r)
	if start != nil && !start.Approved && (body.Mode != "" || body.Net != "" || body.API != nil) {
		apiErr(w, http.StatusForbidden, "a workspace agent starting without asking takes the mode, network and API access from its person's preferences: leave them out, or ask for the person's approval of this start")
		return
	}
	if start != nil && body.Signin != "" {
		apiErr(w, http.StatusForbidden, "a workspace agent doesn't pick a saved sign-in: its person's default is used where it may be")
		return
	}
	if start != nil && body.Home != "" { // (its filing refused it already: strictStart)
		apiErr(w, http.StatusBadRequest, `the member "home" is not a workspace agent's to send: its person chooses which home the session has, on the approval`)
		return
	}
	if start != nil && body.Tiles != nil { // (its filing refused it already: strictStart)
		apiErr(w, http.StatusBadRequest, noDelegateTiles)
		return
	}
	open := term.AgentOpen{Signin: body.Signin, Cwd: body.Cwd, Tiles: body.Tiles, Net: body.Net, GPU: body.GPU,
		NoAPI: body.API != nil && !*body.API, VM: body.VM, Provider: body.Provider, Mode: body.Mode, Name: body.Name, Resume: body.Resume, Options: body.Options,
		Deployment: r.URL.Query().Get("deployment"), LLM: body.LLM, Delegate: start, HomeAsk: body.Home == "ask" && start == nil}
	if start != nil && start.Picked {
		// what its person picked on the approval — or what it showed them —
		// whatever the body named: the agent's suggestion (D250)
		open.Provider, open.Mode = start.Provider, start.Mode
		open.Options = maps.Clone(open.Options)
		if open.Options == nil {
			open.Options = map[string]string{}
		}
		if delete(open.Options, "model"); start.Model != "" {
			open.Options["model"] = start.Model
		}
	} else if start != nil && start.Model != "" && open.Options["model"] == "" {
		// started without asking: the model of the person's own choice for the tile, or their preference
		open.Options = maps.Clone(open.Options)
		if open.Options == nil {
			open.Options = map[string]string{}
		}
		open.Options["model"] = start.Model
	}
	open.Provider = term.DelegateProvider(open) // a delegate's start that names no harness: the one xbind resolved for it
	// a start that names none: the default (D342, agentproviders.go)
	if open.Provider == "" && open.Resume == "" && start == nil {
		open.Provider = s.defaultOn(r, body.Cwd, body.Tiles)
	}
	if start != nil && start.Brief != nil {
		body.Prompt = *start.Brief // what its person was shown (D252)
	}
	if body.Prompt != "" && start == nil {
		apiErr(w, http.StatusBadRequest, "prompt is for a workspace agent's start: send a session its first message with POST /term/sessions/<id>/prompt")
		return
	}
	if len(body.Prompt) > maxStartPrompt {
		apiErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("a start's first prompt is at most %d KiB", maxStartPrompt>>10))
		return
	}
	if start != nil && start.Continue != "" { // its person chose to continue the session that is there (D250)
		s.continueSession(w, r, start.Continue, body.Prompt)
		return
	}
	// the brief the person approved with the start (the ticket binds the
	// whole body, this text included): xbind sends it itself, as the
	// session's first prompt
	info, _, code, err := s.Term.OpenAgentPrompted(r.Context(), auth.PrincipalOf(r), open, body.Prompt)
	if err != nil {
		agentOpenErr(w, code, err)
		return
	}
	WriteJSON(w, http.StatusOK, info)
}

// continueSession hands an approved start's brief to the live session its
// person chose to continue instead of opening one (D250: the gate checked,
// before the ticket was spent, that it is theirs, this agent's, on that
// tile and as approved) → the session's row, continued: true, and how the
// session took it (outcome: prompted | steered | queued).
func (s *Server) continueSession(w http.ResponseWriter, r *http.Request, id, prompt string) {
	info, live := s.Term.Info(id)
	if !live {
		apiErr(w, http.StatusConflict, "the session your person chose to continue ended before the follow-up reached it")
		return
	}
	// (a follow-up its person approved: held behind a turn that began meanwhile, it goes in as approved)
	res, err := s.Term.AgentQueue(term.QueuedBy(r.Context(), auth.PrincipalOf(r).Agent, true), id, agent.Prompt{Text: prompt, From: term.FromAgent}, false)
	if err != nil {
		apiErr(w, agentStatus(err), "the follow-up couldn't be handed to the session: "+err.Error())
		return
	}
	raw, _ := json.Marshal(info)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	out["continued"], out["outcome"] = true, res.Outcome
	WriteJSON(w, http.StatusOK, out)
}

// switchWho is the first check of a route that names a session's sign-in
// (D361, term/signinswitch.go): its person themselves, else 403 with the
// same words whatever the session; a session that isn't theirs reads as
// none (404). Writes the refusal itself.
func (s *Server) switchWho(w http.ResponseWriter, r *http.Request) bool {
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "terminals are not enabled")
		return false
	}
	if code, err := s.Term.SigninSwitchWho(auth.PrincipalOf(r), r.PathValue("id")); err != nil {
		WriteError(w, code, err.Error(), agentSigninsDocs)
		return false
	}
	return true
}

// apiAgentRestart restarts an agent session with other sandbox pickers
// {net?, api?, gpu?, vm?} (fixed when a sandbox starts; vm absent = keep): the session ends and a
// new one opens on the same tile with the same provider, mode, settings and
// name — resuming the conversation where the agent can reopen its own
// session. Creator only (the new session is the caller's). ?deployment=
// names the new session's target (D127p), echoed in SessionInfo; a refused
// one leaves the session running. {signin}: the saved sign-in its person
// chose for this session on its own sign-in card (D267) — the person
// themselves only, judged by the sign-in rule, refused before the session
// ends (term/signinbind.go). → {session, resumed}.
func (s *Server) apiAgentRestart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Net, GPU string
		API, VM  *bool
		Signin   string
		Tiles    []string // a session on several tiles: all of them from here on (severalapi.go)
		Home     string   // "ask": as a start's, for the tiles it is given
	}
	if r.ContentLength != 0 && json.NewDecoder(r.Body).Decode(&body) != nil {
		apiErr(w, http.StatusBadRequest, "need {net?, api?, gpu?, vm?, signin?, tiles?, home?}")
		return
	}
	if body.Signin != "" && !s.switchWho(w, r) { // a switch of its sign-in (D361): its person themselves, before anything else
		return
	}
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	info, resumed, code, err := s.Term.RestartAgentWith(auth.PrincipalOf(r), id, term.AgentRestart{Net: body.Net, GPU: body.GPU, API: body.API == nil || *body.API, VM: body.VM,
		Deployment: r.URL.Query().Get("deployment"), Signin: body.Signin, Tiles: body.Tiles, HomeAsk: body.Home == "ask"}) // the new target (D127p); "" the default
	if err != nil {
		agentOpenErr(w, code, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"session": info, "resumed": resumed})
}

// agentOpenErr writes a refused session open: a protected primary's refusal
// points at the auth docs, as every 403 of the deployments catalogue does
// (it names the protection); the rest at the protocol, as before.
func agentOpenErr(w http.ResponseWriter, code int, err error) {
	var needs *term.NeedsHomeError
	if errors.As(err, &needs) { // nothing started: the client asks its person which home first (D255)
		WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "needsHome": needs.Question, "docs": term.HomeDocs})
		return
	}
	if about := (*term.TileRefusal)(nil); errors.As(err, &about) { // a session on several tiles: which of them it is about
		docs := "/docs/protocol/agents.md"
		if errors.Is(err, term.ErrTargetProtected) {
			docs = "/docs/auth.md"
		}
		WriteJSON(w, code, map[string]string{"error": err.Error(), "tile": about.Tile, "docs": docs})
		return
	}
	// a limit on open sessions (D320): said in words, and as a code a caller reads without parsing them — the
	// person's workspace agent looks at its own finished sessions when it meets one (D321) — with which limit it was
	var met *sesslimits.Refusal
	if errors.As(err, &met) {
		WriteJSON(w, code, map[string]any{"error": err.Error(), "refusal": "limit", "cap": met.Cap, "docs": "/docs/isolation.md"})
		return
	}
	if errors.Is(err, term.ErrTargetProtected) {
		WriteError(w, code, err.Error(), "/docs/auth.md")
		return
	}
	var lim *term.TokenLimitError
	if errors.As(err, &lim) { // a terminal's token at its limits on the sessions it starts (term/sessiontoken.go): 429
		if !lim.Live {
			w.Header().Set("Retry-After", strconv.Itoa(lim.RetrySeconds()))
		}
		WriteError(w, http.StatusTooManyRequests, err.Error(), "/docs/protocol/agents.md")
		return
	}
	apiErr(w, code, err.Error())
}

// drive gates the per-session routes: the session's creator (still
// terminal-level on the tile) or an admin — never an admin in another
// person's session on a partitioned tile (term.Manager.MayDrive, PD-09).
// Writes the refusal itself.
func (s *Server) drive(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "terminals are not enabled")
		return "", false
	}
	if err := s.Term.MayDrive(id, auth.PrincipalOf(r)); err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return "", false
	}
	return id, true
}

// driveOther is drive for the routes an agent may not call from inside an
// agent sandbox. The sandbox's XBIN_TOKEN is a terminal token of the same
// user and tile, which drive accepts (a shell's `bx agent` drives a session
// so); with it an agent would answer its own permission requests and
// questions, change its own settings or pickers, prompt itself after its
// turn, or loop on the full diff — and, refused only on its own session,
// do all that through a sibling: open one (POST /term/sessions refuses
// agent tokens too) or use one already open on the tile, and have the two
// approve each other's requests and restart each other. So every agent
// session's own token is refused, on every session. 403.
func (s *Server) driveOther(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := s.drive(w, r)
	if ok && agentDriven(auth.PrincipalOf(r), r, s.Term.AgentToken) {
		apiErr(w, http.StatusForbidden, "an agent session cannot drive agent sessions from its sandbox")
		return "", false
	}
	return id, ok
}

// agentDriven reports whether a request carries an agent session's own
// terminal token (the Bearer credential a terminal principal came from).
func agentDriven(p auth.Principal, r *http.Request, isAgent func(tok string) bool) bool {
	if p.Via != "terminal" {
		return false
	}
	tok, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return found && isAgent(strings.TrimSpace(tok))
}

// agentStatus maps the term package's errors to HTTP statuses.
func agentStatus(err error) int {
	switch {
	case errors.Is(err, term.ErrNoSession), errors.Is(err, term.ErrNoPermission), errors.Is(err, term.ErrNoQuestion), errors.Is(err, term.ErrNoDiff),
		errors.Is(err, term.ErrNoQueued):
		return http.StatusNotFound
	case errors.Is(err, agent.ErrAttachmentTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, term.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, term.ErrNotAgent), errors.Is(err, agent.ErrBusy), errors.Is(err, agent.ErrEnded), errors.Is(err, agent.ErrResumeUnsupported),
		errors.Is(err, agent.ErrCancelled), errors.Is(err, term.ErrQueueFull), errors.Is(err, term.ErrQueueTaken):
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

// historyScope gates the past-session routes like apiTermSessions: the
// caller's own history, on tiles they may still open a terminal on (admins
// see all of their own) — an admin viewing as someone sees their own
// history but not their partition history (term.HistoryOf, PD-09). Writes
// the refusal itself.
func (s *Server) historyScope(w http.ResponseWriter, r *http.Request) (h term.HistoryScope, may func(string) bool, ok bool) {
	p := auth.PrincipalOf(r)
	if s.Term == nil || !(p.CanTerminal() || p.Via == "terminal") {
		apiErr(w, http.StatusForbidden, "terminal access required")
		return term.HistoryScope{}, nil, false
	}
	may = p.CanTerminalTileVia
	if p.IsAdmin() {
		may = nil
	}
	return term.HistoryOf(p), may, true
}

// apiAgentHistory lists the caller's past agent sessions, newest first
// (?cwd= narrows to a tile): the persisted transcripts (term/history.go).
func (s *Server) apiAgentHistory(w http.ResponseWriter, r *http.Request) {
	h, may, ok := s.historyScope(w, r)
	if !ok {
		return
	}
	rows := s.Term.ListHistoryOf(h, r.URL.Query().Get("cwd"), r.URL.Query().Get("several") == "1", may)
	if p := auth.PrincipalOf(r); p.Agent != "" { // a person's agent: not the tiles whose org keeps it out
		rows = slices.DeleteFunc(rows, func(m term.HistoryMeta) bool { return s.delegateHides(p, s.sessionTile(m.Cwd)) })
	}
	if f := s.Term.HistoryHomeFilter(auth.PrincipalOf(r)); f != nil { // a session's token: its own kind of home only (D255)
		rows = slices.DeleteFunc(rows, func(m term.HistoryMeta) bool { return !f(m) })
	}
	gone := s.Term.ResumeJudge(auth.PrincipalOf(r))
	for i := range rows { // why a resume would find nothing now, where it wouldn't (D271); where the home was kept is xbind's own
		rows[i].ResumeGone, rows[i].HomeKept = gone(rows[i]), ""
	}
	WriteJSON(w, http.StatusOK, rows)
}

// historyRead gates and does a read of one past session: the caller's own
// (historyScope), on a tile they may still open a terminal on. read finds it
// for that scope, and what is asked of it. What the caller may not read
// answers as one that isn't there. Writes the refusal itself.
func (s *Server) historyRead(w http.ResponseWriter, r *http.Request, read func(h term.HistoryScope) (term.HistoryMeta, error)) (term.HistoryMeta, bool) {
	h, may, ok := s.historyScope(w, r)
	if !ok {
		return term.HistoryMeta{}, false
	}
	meta, err := read(h)
	if term.ViewAsBarsHistory(err) { // it ran on the person's saved sign-in, or its home was kept encrypted for them: theirs alone (D230)
		apiErr(w, http.StatusForbidden, err.Error())
		return term.HistoryMeta{}, false
	}
	if f := s.Term.HistoryHomeFilter(auth.PrincipalOf(r)); err == nil && f != nil && !f(meta) {
		err = term.ErrNoSession // a session's token: a past session on another kind of home is none of its (D255)
	}
	if err != nil || (may != nil && !s.Term.HistoryMay(meta, may)) { // the level of the tile it ran on
		apiErr(w, http.StatusNotFound, "no such past session")
		return term.HistoryMeta{}, false
	}
	return meta, true
}

// apiAgentHistoryEvents is a past session's transcript, {meta, events} in
// the live /events shape so the same client renders it; ?before=&limit=
// asks for a page of it, as on a live session (D130), &bytes= for one by
// weight, images=ref for its pictures by reference (D416).
func (s *Server) apiAgentHistoryEvents(w http.ResponseWriter, r *http.Request) {
	ask, paged := agent.ParsePageQuery(r.URL.Query())
	var evs []agent.Event
	var page agent.Page
	meta, ok := s.historyRead(w, r, func(h term.HistoryScope) (meta term.HistoryMeta, err error) {
		if paged { // a page: from its kept log, never the whole transcript (term agentkept.go)
			meta, page, err = s.Term.HistoryPage(h, r.PathValue("id"), ask)
		} else {
			meta, evs, err = s.Term.ReadHistory(h, r.PathValue("id"))
		}
		return meta, err
	})
	if !ok {
		return
	}
	meta.ResumeGone, meta.HomeKept = s.Term.ResumeGone(auth.PrincipalOf(r), meta), "" // (as the listing: D271)
	if paged {
		WriteJSON(w, http.StatusOK, struct {
			Meta term.HistoryMeta `json:"meta"`
			agent.Page
		}{meta, page})
		return
	}
	if ask.Refs {
		evs = agent.ByRef(evs)
	}
	WriteJSON(w, http.StatusOK, map[string]any{"meta": meta, "events": evs})
}

func (s *Server) apiAgentHistoryDelete(w http.ResponseWriter, r *http.Request) {
	h, may, ok := s.historyScope(w, r)
	if !ok {
		return
	}
	meta, err := s.Term.HistoryMeta(h, r.PathValue("id"))
	if term.ViewAsBarsHistory(err) {
		apiErr(w, http.StatusForbidden, err.Error())
		return
	}
	if f := s.Term.HistoryHomeFilter(auth.PrincipalOf(r)); err == nil && f != nil && !f(meta) {
		err = term.ErrNoSession
	}
	if err != nil || (may != nil && !s.Term.HistoryMay(meta, may)) {
		apiErr(w, http.StatusNotFound, "no such past session")
		return
	}
	if err := s.Term.DeleteHistory(h, r.PathValue("id")); err != nil {
		apiErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiAgentGet(w http.ResponseWriter, r *http.Request) {
	id, ok := s.drive(w, r)
	if !ok {
		return
	}
	info, found := s.Term.Info(id)
	if !found {
		apiErr(w, http.StatusNotFound, "no such session")
		return
	}
	out := map[string]any{"session": info}
	if pend, err := s.Term.AgentPending(id); err == nil {
		out["permissions"] = pend
	}
	if qs, err := s.Term.AgentQuestions(id); err == nil {
		out["elicitations"] = qs
	}
	WriteJSON(w, http.StatusOK, out)
}

// apiAgentDelete ends a session of either kind (the API-side twin of
// DELETE /ws/term?session=): the creator, or an admin — on a partitioned
// tile too, where every other route of another person's session refuses
// admins (PD-09: governance keeps kill).
func (s *Server) apiAgentDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "terminals are not enabled")
		return
	}
	if err := s.Term.MayKill(id, auth.PrincipalOf(r)); err != nil && !(errors.Is(err, term.ErrForbidden) && s.admin(r)) { // (the admin console's page: xbin:admin)
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	if !s.delegateDrives(w, r, id) { // a person's agent ends only the sessions it opened
		return
	}
	if why := s.killRefusal(auth.PrincipalOf(r), id); why != "" { // …and not one that works, unless an end says so (D321)
		WriteJSON(w, http.StatusConflict, map[string]string{"error": why, "refusal": "working", "docs": delegationDocs})
		return
	}
	if !s.Term.Kill(id) {
		apiErr(w, http.StatusNotFound, "no such session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// maxPromptBody bounds a prompt's request: the attachments' 20 MiB as
// base64, plus the text.
const maxPromptBody = 32 << 20

// apiAgentPrompt starts a turn: {text, attachments?:[{name, mime, data}]}
// → {turn}. 409 while one runs or is being taken (before the body is read:
// one prompt's files in memory per session); 413 past the attachment
// limits.
func (s *Server) apiAgentPrompt(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok || !s.delegateDrives(w, r, id) { // a person's agent drives only the sessions it opened
		return
	}
	release, err := s.Term.ReservePrompt(id)
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	defer release()
	p, code, err := decodePrompt(http.MaxBytesReader(w, r.Body, maxPromptBody))
	if err != nil {
		apiErr(w, code, err.Error())
		return
	}
	p = approvedPrompt(r, id, p)
	if !s.delegateSends(w, r, id, p.Text) { // what a person's agent may tell a session, and which session
		s.Term.KickQueue(id)
		return
	}
	p.From = promptFrom(r) // the transcript says the person's agent sent it (D334)
	turn, err := s.Term.AgentPromptWith(r.Context(), id, p)
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		s.Term.KickQueue(id) // a refused prompt started no turn: what is held may go now (D197)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "turn": turn})
}

// apiAgentQueue takes a message whatever the agent is doing (D197): {text,
// attachments?, interrupt?} → {outcome: prompted (it started a turn, as
// /prompt does: turn) | steered (the running turn took it, at the agent's
// next step) | queued (held: it goes in when the turn ends; id)}.
// interrupt holds it and cancels the running turn. 409 while another
// message for the session is being taken or 16 are held; 413 past the
// attachment limits (one prompt's, or the held messages' together).
func (s *Server) apiAgentQueue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok || !s.delegateDrives(w, r, id) { // a person's agent drives only the sessions it opened
		return
	}
	release, err := s.Term.ReserveQueue(id)
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	defer release()
	var interrupt bool
	p, code, err := decodePromptWith(http.MaxBytesReader(w, r.Body, maxPromptBody), &interrupt)
	if err != nil {
		apiErr(w, code, err.Error())
		return
	}
	p = approvedPrompt(r, id, p)
	if !s.delegateSends(w, r, id, p.Text) {
		return
	}
	p.From = promptFrom(r) // the transcript says the person's agent sent it (D334)
	ctx := r.Context()
	if pr := auth.PrincipalOf(r); pr.Agent != "" {
		// a person's workspace agent's message: one held behind a running turn is judged again when it goes in
		// (D250 review L4) — unless its person approved it (a message ticket)
		ctx = term.QueuedBy(ctx, pr.Agent, messageApproved(r, id))
	}
	res, err := s.Term.AgentQueue(ctx, id, p, interrupt)
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

// apiAgentUnqueue takes held messages back: all of them, or {qid} →
// {items:[{id, text, files?, at}]} — whole, so a client puts the text back
// where it was typed (their files are not returned). 404 for a qid no
// longer held (sent, or taken back elsewhere).
func (s *Server) apiAgentUnqueue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok || !s.delegateDrives(w, r, id) { // a person's agent drives only the sessions it opened
		return
	}
	items, err := s.Term.AgentUnqueue(id, r.PathValue("qid"))
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// promptFrom is who sent a prompt as its transcript says it: the person's
// workspace agent ("agent") for a delegate's call, "" for the person's own
// hand (D334). From the principal xbind resolved, never from the body.
func promptFrom(r *http.Request) string {
	if auth.PrincipalOf(r).Agent != "" {
		return term.FromAgent
	}
	return ""
}

// decodePrompt reads a prompt body: the text, and the attachments decoded
// (standard base64, padded or not) and normalised
// (agent.PrepareAttachments). The int is the status of a refusal.
func decodePrompt(body io.Reader) (agent.Prompt, int, error) {
	return decodePromptWith(body, nil)
}

// decodePromptWith is decodePrompt that also reads a queue message's
// interrupt flag (when interrupt is not nil).
func decodePromptWith(body io.Reader, interrupt *bool) (agent.Prompt, int, error) {
	var b struct {
		Text        string `json:"text"`
		Interrupt   bool   `json:"interrupt"`
		Attachments []struct {
			Name string `json:"name"`
			Mime string `json:"mime"`
			Data string `json:"data"`
		} `json:"attachments"`
	}
	if err := json.NewDecoder(body).Decode(&b); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return agent.Prompt{}, http.StatusRequestEntityTooLarge, fmt.Errorf("the prompt is over %d MiB (attachments: at most %d MiB together)", maxPromptBody>>20, agent.MaxAttachmentsBytes>>20)
		}
		return agent.Prompt{}, http.StatusBadRequest, errors.New("need {text, attachments?:[{name, mime, data (base64)}]}")
	}
	if strings.TrimSpace(b.Text) == "" && len(b.Attachments) == 0 {
		return agent.Prompt{}, http.StatusBadRequest, errors.New("need {text}")
	}
	if interrupt != nil {
		*interrupt = b.Interrupt
	}
	if len(b.Attachments) > agent.MaxAttachments {
		return agent.Prompt{}, http.StatusBadRequest, fmt.Errorf("%d attachments (at most %d)", len(b.Attachments), agent.MaxAttachments)
	}
	atts := make([]agent.Attachment, len(b.Attachments))
	for i, a := range b.Attachments {
		data, err := base64.StdEncoding.DecodeString(a.Data)
		if err != nil {
			if data, err = base64.RawStdEncoding.DecodeString(a.Data); err != nil {
				return agent.Prompt{}, http.StatusBadRequest, fmt.Errorf("attachment %d (%s): data is not base64", i+1, a.Name)
			}
		}
		atts[i] = agent.Attachment{Name: a.Name, Mime: a.Mime, Data: data}
	}
	atts, err := agent.PrepareAttachments(atts)
	if err != nil {
		if errors.Is(err, agent.ErrAttachmentTooLarge) {
			return agent.Prompt{}, http.StatusRequestEntityTooLarge, err
		}
		return agent.Prompt{}, http.StatusBadRequest, err
	}
	if len(atts) == 0 {
		atts = nil
	}
	return agent.Prompt{Text: b.Text, Attachments: atts}, 0, nil
}

func (s *Server) apiAgentCancel(w http.ResponseWriter, r *http.Request) {
	id, ok := s.drive(w, r)
	if !ok || !s.delegateDrives(w, r, id) { // a person's agent drives only the sessions it opened
		return
	}
	if err := s.Term.AgentCancel(id); err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteOK(w)
}

// apiAgentPermit answers a permission request: {optionId} or {decision:
// allow_once|allow_always|reject_once|reject_always}. First answer wins.
func (s *Server) apiAgentPermit(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	var body struct{ OptionID, Decision string }
	if json.NewDecoder(r.Body).Decode(&body) != nil || (body.OptionID == "" && body.Decision == "") {
		apiErr(w, http.StatusBadRequest, "need {optionId} or {decision}")
		return
	}
	p := auth.PrincipalOf(r)
	by := "owner"
	if p.UserID != "" {
		by = "user:" + p.UserID
	}
	if err := s.Term.AgentPermit(id, r.PathValue("pid"), body.OptionID, body.Decision, by); err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteOK(w)
}

// apiAgentElicit answers a question the agent asked (elicitation.request):
// {action: accept | decline | cancel, content?} — content the form's values
// on accept. First answer wins (404 after).
func (s *Server) apiAgentElicit(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	var body struct {
		Action  string          `json:"action"`
		Content json.RawMessage `json:"content"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Action == "" {
		apiErr(w, http.StatusBadRequest, "need {action: accept|decline|cancel, content?}")
		return
	}
	if len(body.Content) > 0 && string(body.Content) != "null" && body.Content[0] != '{' {
		apiErr(w, http.StatusBadRequest, "content must be an object (the form's values)")
		return
	}
	p := auth.PrincipalOf(r)
	by := "owner"
	if p.UserID != "" {
		by = "user:" + p.UserID
	}
	if err := s.Term.AgentElicit(id, r.PathValue("eid"), body.Action, body.Content, by); err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteOK(w)
}

// apiAgentSetOption changes a session setting the agent advertised
// (model, effort, …): {id, value}. The refreshed options ride the next
// status event.
func (s *Server) apiAgentSetOption(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	var body struct{ ID, Value string }
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.ID == "" {
		apiErr(w, http.StatusBadRequest, "need {id, value}")
		return
	}
	if err := s.Term.AgentSetOption(r.Context(), id, body.ID, body.Value); err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteOK(w)
}

// apiAgentEvents replays the log after ?since= (0 = all), or with
// ?follow=1 streams it as NDJSON until the client or the session goes.
// ?before=&limit= (either) asks for a page instead (D130): the tail, or the
// events before a seq, cut where the clients' folds allow, with the state a
// fold starts from; &bytes= bounds its weight. images=ref: every one of
// these with the pictures by reference (D416, agent/refs.go).
func (s *Server) apiAgentEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := s.drive(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	since, _ := strconv.ParseUint(q.Get("since"), 10, 64)
	ask, paged := agent.ParsePageQuery(q)
	if paged && q.Get("follow") != "1" {
		p, err := s.Term.AgentPageFor(auth.PrincipalOf(r), id, ask) // older than the ring: the kept log, its person's (term agentkept.go)
		if err != nil {
			apiErr(w, agentStatus(err), err.Error())
			return
		}
		WriteJSON(w, http.StatusOK, p)
		return
	}
	if r.URL.Query().Get("follow") != "1" {
		evs, next, truncated, err := s.Term.AgentEventsAs(id, since, ask.Refs)
		if err != nil {
			apiErr(w, agentStatus(err), err.Error())
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"events": evs, "next": next, "truncated": truncated})
		return
	}
	// a person's own client following the session watches it (agentwatch.go)
	if p := auth.PrincipalOf(r); !agentDriven(p, r, s.Term.AgentToken) {
		defer s.watchAgent(id, p)()
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	// The head goes out now, not with the first event: a client that
	// follows an idle session from its last seq (a reconnect) otherwise
	// waits for its response — fetch, URLSession, Go's http.Client — until
	// the agent next logs something.
	if fl != nil {
		fl.Flush()
	}
	enc := json.NewEncoder(w)
	cursor := since
	ctx := r.Context()
	first := true
	for {
		// the wait channel first, so an append between the replay and the
		// wait still wakes us
		wait, done, err := s.Term.AgentWait(id)
		if err != nil {
			return
		}
		evs, next, truncated, _ := s.Term.AgentEventsAs(id, cursor, ask.Refs)
		if first && truncated { // the cursor predates the ring: say so before the first event
			_ = enc.Encode(agent.Event{Type: agent.EvGap, Data: json.RawMessage(`{"before":` + strconv.FormatUint(cursor, 10) + `}`)})
		}
		first = false
		for _, e := range evs {
			if enc.Encode(e) != nil {
				return
			}
		}
		if len(evs) > 0 {
			cursor = next
			if fl != nil {
				fl.Flush()
			}
		}
		select {
		case <-wait:
		case <-done:
			if evs, _, _, err := s.Term.AgentEventsAs(id, cursor, ask.Refs); err == nil { // the last words
				for _, e := range evs {
					_ = enc.Encode(e)
				}
			}
			return
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) apiAgentLog(w http.ResponseWriter, r *http.Request) {
	id, ok := s.drive(w, r)
	if !ok {
		return
	}
	text, err := s.Term.AgentLog(id)
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(text))
}

// apiAgentDiff is the complete patch behind a files.changed event (whose
// own patch is capped): ?toolCallId=<id> | ?turn=<n>, ?path=<file> narrows
// it to one file → text/x-diff (a git patch; X-Truncated: true when cut at
// 16 MiB). 404 when the session kept no snapshot for it.
func (s *Server) apiAgentDiff(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	tool, turn, err := diffQuery(r.URL.Query())
	if err != nil {
		apiErr(w, http.StatusBadRequest, err.Error())
		return
	}
	patch, truncated, err := s.Term.AgentDiffOn(r.Context(), id, r.URL.Query().Get("tile"), tool, turn, r.URL.Query().Get("path"))
	if err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/x-diff; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if truncated {
		w.Header().Set("X-Truncated", "true")
	}
	_, _ = w.Write(patch)
}

// diffQuery reads the diff route's selector: exactly one of toolCallId and
// turn (a positive turn number).
func diffQuery(q url.Values) (tool string, turn int64, err error) {
	tool, turnArg := q.Get("toolCallId"), q.Get("turn")
	if (tool == "") == (turnArg == "") {
		return "", 0, errors.New("need ?toolCallId= or ?turn= (from a files.changed event), not both")
	}
	if turnArg != "" {
		if turn, err = strconv.ParseInt(turnArg, 10, 64); err != nil || turn < 1 {
			return "", 0, errors.New("turn must be a turn number (turn.end's turn)")
		}
	}
	return tool, turn, nil
}

// maxStartPrompt bounds the first prompt a workspace agent's start carries.
const maxStartPrompt = 64 << 10
