// ws_xbin.go — everything the workspace agent asks of xbind, behind one
// interface (docs/workspace-agent.md; docs/protocol/delegation.md). The
// agent acts as its person through xbind's delegation: xbind decides what
// a call reaches, keeps every approval and applies every admin change —
// this backend asks, waits and reads. Each method below is one question or
// one request to xbind; the shapes on the wire are decoded in one place
// (ws_xbin_http.go), and the tests answer them from memory (the fake in
// ws_fake_test.go). Nothing else in the profile builds a URL.
//
// sid is the conversation's handle (wsHandle.ID): xbind judges every call
// by its scope and its model, and marks what the conversation has read.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsXbin is xbind as the workspace agent uses it.
type wsXbin interface {
	// A conversation's handle: made with it, changed with its scope and
	// model, deleted with it. UpdateSession answers *wsTaintError when the
	// conversation holds data the new model may not see.
	OpenSession(ctx context.Context, scope *wsScope, model string) (wsHandle, error)
	Session(ctx context.Context, sid string) (wsHandle, error)
	UpdateSession(ctx context.Context, sid string, ch wsHandleChange) (wsHandle, error)
	CloseSession(ctx context.Context, sid string) error
	// Connection is what the handle is connected to, as it may enter a
	// model's context: totals and each org's state and reason — never a
	// blocked tile's name (the person's page reads the full view from xbind
	// itself). With whatIf, what moving to that model would change, as
	// counts, and whether the conversation's data allows the move.
	Connection(ctx context.Context, sid, whatIf string) (wsConnection, *wsWhatIf, error)
	// Allows asks whether the session's model is allowed by every one of
	// orgs (reasons: why not, by org); Taint records that the conversation
	// now holds data of orgs — what reading a notebook page stamped with
	// them does.
	Allows(ctx context.Context, sid string, orgs []string) (allowed bool, reasons map[string]string, err error)
	Taint(ctx context.Context, sid string, orgs []string) error
	// Models are the models the person may put a conversation on.
	Models(ctx context.Context) (wsModels, error)
	// State is delegation's switches for this person (paused, the admin opt-in).
	State(ctx context.Context) (wsState, error)

	// Looking: reads at the person's level, filtered by scope and policy.
	Map(ctx context.Context, sid string) (wsMap, error)
	Tile(ctx context.Context, sid, tile string) (wsTile, error)
	// TileStanding is where one tile stands, in one read (D246; GET
	// /delegate/tile): what it is, its backend in words, its slots and
	// what they are bound to, its uses granted or pending, its jobs, its
	// log's end and its tile agents — each part as far as the reads it
	// replaces would have shown it. errWsUnavailable from an xbind before it.
	TileStanding(ctx context.Context, sid, tile string) (wsTileView, error)
	// AccountLookup says whether an account of a name exists, for a person
	// who sees the workspace's accounts — and nothing to anyone else
	// (D246; POST /delegate/accounts/lookup).
	AccountLookup(ctx context.Context, sid, name string) (wsAccount, error)
	// Updates is what has an update waiting, as the person's own update
	// listings give it under the conversation's gates, with the next step
	// and xbind's brief (D248; GET /delegate/updates[?tile=]).
	// errWsUnavailable from an xbind before it.
	Updates(ctx context.Context, sid, tile string) (wsUpdates, error)
	// ImportCheck asks an imported tile's repository what it publishes now
	// and answers the import's item (D291; POST /imports/check {tile,
	// install: false}: it only looks); with dry, xbind's description of the
	// call instead. errWsUnavailable or a 404 from an xbind before imported
	// tiles (wsMissing).
	ImportCheck(ctx context.Context, sid, tile string, dry bool) (wsImportItem, *wsDry, error)
	Logs(ctx context.Context, sid, tile string, lines int) (string, error)
	DocsSearch(ctx context.Context, sid, q string, limit int) ([]wsDocHit, error)
	DocsPage(ctx context.Context, sid, path, section string) (wsDocPage, error)
	CodeTree(ctx context.Context, sid, tile string) ([]wsCodeFile, error)
	CodeFile(ctx context.Context, sid, tile, file string) (wsCodeText, error)
	// The pull requests on a tile (D431): the list (state "": every one),
	// without their text; one with its thread; its patch series.
	PRs(ctx context.Context, sid, tile, state string) ([]wsPR, error)
	PR(ctx context.Context, sid, tile string, n int) (wsPR, error)
	PRSeries(ctx context.Context, sid, tile string, n int) (string, error)

	// One call, exactly as it will be sent: Call makes it (with c.DryRun it
	// describes it and runs nothing; with c.Ticket it runs under an approved
	// request), Ask files it for the person's approval. A tile's API, a
	// tile agent's start and a tile's creation all go this way.
	Call(ctx context.Context, sid string, c wsCall) (wsAnswer, error)
	Ask(ctx context.Context, sid string, c wsCall, summary string) (wsRequest, error)
	Request(ctx context.Context, sid, id string) (wsRequest, error)
	// Withdraw takes back a request of this agent's that still waits;
	// WithdrawSet a proposal still proposed (D265: a decided one is left as
	// it is, *xbin.DelegateError 409). A filing — Ask and its kin, Propose,
	// ProposePlan — under wsReplacingRef(ctx, id) replaces that request or
	// proposal in the same step.
	Withdraw(ctx context.Context, sid, id string) error
	WithdrawSet(ctx context.Context, sid, id string) error
	// Announce says the turn that filed these requests and proposals ended
	// (xbin D383; POST /delegate/announce): their notifications go now. A
	// filing made by a turn's tool call carries the mark (wsFilingPath), and
	// xbind's answer says it took it (announceBy).
	Announce(ctx context.Context, sid string, requests, changesets []string) (wsAnnounced, error)
	// Standing are the person's standing approvals for this agent.
	Standing(ctx context.Context, sid string) ([]wsStanding, error)

	// Starting a tile agent and making a tile from a template are calls of
	// the same kind, built here so the call asked for and the call made are
	// the same bytes: AskX files it for approval; X makes it under a ticket
	// (or, with ticket "", where the person's preferences let it through),
	// and with dry describes it instead.
	// StartDefaults is what a tile agent started in tile would run on:
	// xbind resolves the harness, mode and network from the person's
	// preferences and the tile's org's rules. It also lists the harnesses
	// the person may pick instead, and says whether a start needs a ticket.
	// others: the tiles beside it, of a start on several.
	StartDefaults(ctx context.Context, sid, tile string, others ...string) (wsStartDefaults, error)
	AskAgentStart(ctx context.Context, sid string, a wsAgentStart, summary string) (wsRequest, error)
	AgentStart(ctx context.Context, sid string, a wsAgentStart, ticket string, dry bool) (wsAgent, *wsDry, error)
	AskTileCreate(ctx context.Context, sid string, t wsTileCreate, summary string) (wsRequest, error)
	TileCreate(ctx context.Context, sid string, t wsTileCreate, ticket string, dry bool) (string, *wsDry, error)

	// Tile agents the handle started (and the person's others, read-only).
	Agents(ctx context.Context, sid string) ([]wsAgent, error)
	Agent(ctx context.Context, sid, id string) (wsAgent, error)
	AgentSay(ctx context.Context, sid, id, text string) (outcome string, err error)
	// AskMessage files a message to session id for the person's approval
	// (D250: a session whose mode doesn't ask takes the agent's messages
	// only so); AgentSayTicket sends it under the approved request — the
	// same bytes. errWsUnavailable from an xbind before it.
	AskMessage(ctx context.Context, sid, id, text, summary string) (wsRequest, error)
	AgentSayTicket(ctx context.Context, sid, id, text, ticket string) (outcome string, err error)
	AgentCancel(ctx context.Context, sid, id string) error
	AgentReport(ctx context.Context, sid, id string) (wsAgentReport, error)
	// AgentNudge sends tile agent id one of xbind's presets — its own words,
	// none of this agent's, with no approval (D334; ws_tools_agents.go
	// tile_agent_nudge): POST /delegate/term-sessions/{id}/nudge {preset,
	// dryRun}. errWsUnavailable from an xbind before it.
	AgentNudge(ctx context.Context, sid, id, preset string, dry bool) (wsNudged, error)
	// The person's open sessions — terminals and coding-agent sessions —
	// as the conversation may see them, and ending them (D321;
	// ws_tools_sessions.go): TermSessions is GET /delegate/term-sessions
	// (metadata, who opened each by xbind's record, the count against the
	// limit); EndSessions is POST /delegate/term-sessions/end — one this agent
	// opened at once, any other under ticket, its person's approval of
	// exactly that list (AskEnd files it); with dry, xbind's word on what it
	// would need. errWsUnavailable from an xbind before them.
	TermSessions(ctx context.Context, sid string) (wsOpenSessions, error)
	EndSessions(ctx context.Context, sid string, e wsEnd, ticket string, dry bool) (wsEnded, *wsDry, error)
	AskEnd(ctx context.Context, sid string, e wsEnd, summary string) (wsRequest, error)
	Templates(ctx context.Context, sid string) ([]wsTemplate, error)

	// Admin change sets (an admin who opted in) and previews.
	Propose(ctx context.Context, sid, title string, items []xbin.Change) (wsChangeSet, error)
	// ProposePlan proposes multi-step work as one change set (xbind's
	// POST /delegate/plans): any person's agent, nothing applied.
	ProposePlan(ctx context.Context, sid, title string, items []xbin.Change) (wsChangeSet, error)
	// DescribePlan is ProposePlan's dry run: the plan as xbind would
	// describe it, line for line, with nothing proposed (the set has no
	// id).
	DescribePlan(ctx context.Context, sid, title string, items []xbin.Change) (wsChangeSet, error)
	ChangeSet(ctx context.Context, sid, id string) (wsChangeSet, error)
	ChangeSets(ctx context.Context, sid string) ([]wsChangeSet, error)
	Preview(ctx context.Context, sid string, p wsPreviewAsk) (wsPreview, error)

	// The web and MCP servers (ws_xbin_net.go; D239): xbind reads a page for
	// the conversation (with ticket: under its person's approval of that
	// URL), files the approval, and keeps "this conversation has read the
	// web" with a handle that is renewed (MarkWeb). What the conversation
	// may do there is the handle's reach (wsHandle.Reach).
	WebFetch(ctx context.Context, sid, url, ticket string) (wsWebPage, error)
	AskWeb(ctx context.Context, sid, url, summary string) (wsRequest, error)
	MarkWeb(ctx context.Context, sid string) error
	// MCP tiles: their tools, read on the tile's own endpoint as the person
	// (initialize and tools/list are reads at xbind); a tool's call through
	// xbind (with ticket: under its person's approval; dry: xbind's word on
	// what it would need), and its approval filed.
	MCPTools(ctx context.Context, sid, tile string) ([]wsMCPTool, error)
	MCPCall(ctx context.Context, sid string, c wsMCPCall, ticket string, dry bool) (wsMCPResult, *wsDry, error)
	AskMCP(ctx context.Context, sid string, c wsMCPCall, summary string) (wsRequest, error)
	// Outside MCP servers an admin listed (D240): the ones this
	// conversation may use, and a server's tools as xbind reads them; a
	// call is MCPCall with server "ext:<id>".
	MCPServers(ctx context.Context, sid string) ([]wsMCPServer, error)
	MCPServerTools(ctx context.Context, sid, server string) ([]wsMCPTool, error)
}

// wsX is xbind for this process: the delegate client, or a test's fake.
var wsX wsXbin = wsHTTP{}

type wsReplacesKey struct{}

// wsReplacingRef is ctx for one filing that replaces xbind's request or
// proposal id (D265): xbind withdraws that one in the same step.
func wsReplacingRef(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, wsReplacesKey{}, id)
}

// wsReplacesOf is the id a filing under ctx replaces ("" none).
func wsReplacesOf(ctx context.Context) string {
	id, _ := ctx.Value(wsReplacesKey{}).(string)
	return id
}

// --- shapes ----------------------------------------------------------------------

// wsScope is where a conversation looks: orgs and tiles its person picked.
// nil: everything the rules allow.
type wsScope struct {
	Orgs  []string `json:"orgs"`
	Tiles []string `json:"tiles"`
}

// wsHandle is a conversation's handle as xbind holds it.
type wsHandle struct {
	ID         string       `json:"id"`
	Scope      *wsScope     `json:"scope"`
	Model      string       `json:"model"`
	Tainted    []string     `json:"tainted,omitempty"` // the orgs whose data the conversation holds
	Connection wsConnection `json:"connection"`
	// Web: the conversation has read the web — as xbind holds it for the
	// handle, and as the conversation keeps it across handles (it only goes
	// from false to true). Reach: what it may do on the web and with MCP
	// servers now, by xbind (an xbind before D239 says nothing: off).
	Web   bool    `json:"web,omitempty"`
	Reach wsReach `json:"reach,omitempty"`
}

// wsReach is a conversation's reach on the web and with MCP servers.
type wsReach struct {
	Web    wsReachOne `json:"web,omitempty"`
	Search wsReachOne `json:"search,omitempty"`
	MCP    wsReachOne `json:"mcp,omitempty"`
}

// wsReachOne is one capability's reach: State on | asks | off ("": xbind
// didn't say — off), Why in words a person reads, Code the refusal a call
// meets while it is off, Orgs the orgs whose data is why it asks.
type wsReachOne struct {
	State string   `json:"state,omitempty"`
	Why   string   `json:"why,omitempty"`
	Code  string   `json:"code,omitempty"`
	Orgs  []string `json:"orgs,omitempty"`
	// Listed (mcp): the outside servers the conversation may use (D240)
	Listed int `json:"listed,omitempty"`
}

// wsMCPServer is an outside MCP server an admin listed (D240), as xbind
// names it for the conversation: never its address beyond the host.
type wsMCPServer struct {
	Server        string   `json:"server"` // ext:<id>
	Name          string   `json:"name"`
	Host          string   `json:"host"`
	Note          string   `json:"note,omitempty"`
	TrustReadOnly bool     `json:"trustReadOnly,omitempty"`
	State         string   `json:"state"` // on | asks (each call) | off
	Why           string   `json:"why,omitempty"`
	Code          string   `json:"code,omitempty"`
	Orgs          []string `json:"orgs,omitempty"`
}

// wsIsExt reports an outside server's name.
func wsIsExt(server string) bool { return strings.HasPrefix(server, "ext:") }

// on: the capability may be used now, freely or asking.
func (r wsReachOne) on() bool { return r.State == "on" || r.State == "asks" }

// wsMCPTool is one tool of an MCP tile, as its server lists it.
type wsMCPTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
	ReadOnly    bool           `json:"readOnly,omitempty"` // the server marks it read-only (readOnlyHint): its word
}

// wsMCPCall is one tool's call, exactly as it is sent (and approved).
type wsMCPCall struct {
	Server    string         `json:"server"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
}

// wsMCPResult is what a tool answered.
type wsMCPResult struct {
	IsError    bool            `json:"isError"`
	Content    []mcpBlock      `json:"content"` // xbind passes the server's blocks as they are (mcp_content.go reads them)
	Structured json.RawMessage `json:"structured,omitempty"`
}

// wsWebPage is what xbind read of one page.
type wsWebPage struct {
	URL         string   `json:"url"`
	FinalURL    string   `json:"finalUrl"`
	Status      int      `json:"status"`
	ContentType string   `json:"contentType"`
	Title       string   `json:"title,omitempty"`
	Text        string   `json:"text"`
	Bytes       int64    `json:"bytes"`
	Truncated   bool     `json:"truncated"`
	Redirects   []string `json:"redirects,omitempty"`
}

// wsHandleChange is a change to a handle: its scope (SetScope with a nil
// Scope: everything allowed again), its model, or both.
type wsHandleChange struct {
	SetScope bool
	Scope    *wsScope
	Model    string
}

// wsConnection is the connection view the agent gets (xbind's redacted
// view: its totals, and one row an org).
type wsConnection struct {
	Counts wsCounts    `json:"counts"`
	Orgs   []wsOrgConn `json:"orgs,omitempty"`
	Model  *wsModelRef `json:"model,omitempty"` // the session's model, with xbind's private mark
}

// wsCounts are a connection's totals: Tiles and Orgs count what is
// connected, NotConnected every other tile (Hidden + Blocked + NoAccess).
type wsCounts struct {
	Tiles        int    `json:"tiles"`
	Orgs         int    `json:"orgs"`
	NotConnected int    `json:"notConnected"`
	Hidden       int    `json:"hidden"`
	Blocked      int    `json:"blocked"`
	NoAccess     int    `json:"noAccess"`
	Summary      string `json:"summary,omitempty"` // xbind's sentence: "14 tiles in 3 orgs connected, 6 not connected"
}

// wsOrgConn is one org's row: its own answer for this session — its rules
// on the session's model, and the session's scope — whatever its tiles.
// ID "workspace" is the tiles in no org.
type wsOrgConn struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Kind      string `json:"kind,omitempty"`   // org | workspace
	State     string `json:"state,omitempty"`  // connected | hidden | blocked | no-access
	Reason    string `json:"reason,omitempty"` // xbind's words for a block
	Tiles     int    `json:"tiles"`
	Connected int    `json:"connected"`
}

// wsWhatIf is what moving a session to Model would change: counts only,
// and whether every org whose data the conversation holds allows it.
type wsWhatIf struct {
	Model       string   `json:"model"`
	Connects    int      `json:"connects"`
	Disconnects int      `json:"disconnects"`
	Counts      wsCounts `json:"counts"`
	Allowed     bool     `json:"allowed"`
	TaintedOrgs []string `json:"taintedOrgs,omitempty"` // the held orgs that don't allow it
}

// connects: org is connected in c — its row says so. An org xbind lists no
// row for is one the person has nothing to do with any more.
func (c wsConnection) connects(org string) bool {
	if org == "" {
		return true
	}
	for _, o := range c.Orgs {
		if o.ID == org {
			return o.State == "connected"
		}
	}
	return false
}

// wsTaintError: the conversation already holds data from Orgs, which the
// model asked for may not see (409 model_taint).
type wsTaintError struct {
	Model  string
	Orgs   []string
	Reason string
}

func (e *wsTaintError) Error() string {
	return fmt.Sprintf("this conversation can't move to %s: it already holds data from %s — %s", e.Model, strings.Join(e.Orgs, ", "), orStr(e.Reason, "that model isn't allowed there"))
}

type wsModels struct {
	Default string    `json:"default"` // the connector's model for the agent role
	Models  []wsModel `json:"models"`
}

// wsModel is a model the person may put a session on. Upstream is the
// connector's upstream it runs on. Private — the upstream keeps prompts
// inside the organisation — and Where ("your organisation's own server",
// "hosted") are set only when xbind says: nil and "" mean it didn't.
type wsModel struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Private  *bool  `json:"private,omitempty"`
	Where    string `json:"where,omitempty"`
	// Window is its context window in tokens as xbin has it, and WindowFrom
	// where from: listed (its provider's list), admin (set in the LLM
	// connector), assumed (not listed: a budget is assumed), unknown (its
	// provider's list couldn't be read yet) — D332.
	Window     int    `json:"window,omitempty"`
	WindowFrom string `json:"windowFrom,omitempty"`
}

// wsWhere is where a model runs, in the page's words.
func wsWhere(private bool) string {
	if private {
		return "your organisation's own server"
	}
	return "hosted"
}

// wsModelRef is the model a connection view was computed for, as xbind
// names it: its upstream, and whether that upstream is private.
type wsModelRef struct {
	Upstream string `json:"upstream,omitempty"`
	Model    string `json:"model,omitempty"`
	Private  bool   `json:"private"`
}

type wsState struct {
	User            string `json:"user"`
	Workspace       bool   `json:"workspace"`
	Paused          bool   `json:"paused"`
	PausedAt        string `json:"pausedAt,omitempty"` // RFC 3339, while paused
	AdminChanges    bool   `json:"adminChanges"`
	CanAdminChanges bool   `json:"canAdminChanges"`
	// ContextBudget is the workspace's setting for how much of a
	// conversation the agent keeps (tokens; D246) — 0 from an xbind before
	// it: the window-derived rule alone (compact.go).
	ContextBudget int `json:"contextBudget,omitempty"`
	// IdleCompact is the person's preference for when a session that has
	// rested is compacted (D327; ws_idle.go) — "" unset, and from an xbind
	// before it.
	IdleCompact string `json:"idleCompact,omitempty"`
	// Nudge is false while the person turned off xbin's presets to tile
	// agents (D334; tile_agent_nudge) — absent: on, and from an xbind
	// before it.
	Nudge *bool `json:"nudge,omitempty"`
	// Admin: the person is a workspace admin (nx-fix-b B3; ws_role.go) —
	// absent from an xbind before it: the prompt then says no role.
	Admin *bool `json:"admin,omitempty"`
	// Workflows is "off" while the person switched workflows off (D411;
	// ws_kids_flow.go) — absent: on, and from an xbind before it.
	Workflows string `json:"workflows,omitempty"`
	// WorkflowTokens is what the person set for their workflows' tokens
	// (D418) — absent: nothing.
	WorkflowTokens *wsFlowTokens `json:"workflowTokens,omitempty"`
}

// wsNudged is what xbind answered a preset: sent (with the turn it began)
// or, for a dry run, allowed — and the words it sends.
type wsNudged struct {
	Sent    bool   `json:"sent"`
	DryRun  bool   `json:"dryRun"`
	Allowed bool   `json:"allowed"`
	Preset  string `json:"preset"`
	Session string `json:"session"`
	Tile    string `json:"tile"`
	Turn    int    `json:"turn"`
	Text    string `json:"text"`
}

// wsMap is the compact map of what the person sees.
type wsMap struct {
	Tiles   []wsTile   `json:"tiles"`
	Screens []wsScreen `json:"screens,omitempty"` // (ws_screens.go)
	Orgs    []wsOrg    `json:"orgs,omitempty"`
	// OwnScreensOff: the person switched off "Let my agent see and arrange
	// my screens" — their own screens are not among Screens (D362).
	OwnScreensOff bool `json:"ownScreensOff,omitempty"`
}

type wsTile struct {
	Path    string   `json:"path"`
	Title   string   `json:"title,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Orgs    []string `json:"orgs,omitempty"`
	Status  string   `json:"status,omitempty"`  // running | idle | failed | building | off …
	Report  string   `json:"report,omitempty"`  // the tile's own status line, when it reports one
	Alerts  []string `json:"alerts,omitempty"`  // what xbind flags about it
	Agent   string   `json:"agent,omitempty"`   // what an agent may do there: off | read | full
	Running bool     `json:"running,omitempty"` // a tile agent runs there now
	Level   string   `json:"level,omitempty"`   // the person's level on it
	Rev     string   `json:"rev,omitempty"`     // its code's revision, when xbind says
	MCP     bool     `json:"mcp,omitempty"`     // it is an MCP server (its endpoint /api/<tile>/mcp)
	PRs     int      `json:"prs,omitempty"`     // how many pull requests are open to it
}

// wsNoOrg is the org xbind names for the tiles in no org.
const wsNoOrg = "workspace"

// name is the tile as people call it.
func (t wsTile) name() string { return orStr(t.Title, t.Path) }

// org is the org a page about the tile is stamped with (its first).
func (t wsTile) org() string {
	if len(t.Orgs) == 0 {
		return ""
	}
	return t.Orgs[0]
}

type wsOrg struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wsDocHit struct {
	Path    string `json:"path"`
	Section string `json:"section,omitempty"`
	Title   string `json:"title,omitempty"`
	Snippet string `json:"snippet,omitempty"`
}

type wsDocPage struct {
	Path     string   `json:"path"`
	Title    string   `json:"title,omitempty"`
	Text     string   `json:"text"`
	Sections []string `json:"sections,omitempty"`
}

type wsCodeFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type wsCodeText struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// wsCall is one call as it is sent: Path is under /api/ with its query.
type wsCall struct {
	Method      string
	Path        string
	Body        []byte
	ContentType string
	Ticket      string // the approved request it runs under
	DryRun      bool
}

// wsAnswer is what a call answered. Dry is xbind's description of a dry run.
type wsAnswer struct {
	Status int
	Type   string
	Body   []byte
	Under  string // "approval:<id>" when a standing approval let it through
	Dry    *wsDry
}

// wsDry is xbind's description of a call it did not make.
type wsDry struct {
	Allowed       bool   `json:"allowed"`
	Class         string `json:"class"`
	SideEffect    bool   `json:"sideEffect"`
	Tile          string `json:"tile,omitempty"`
	Level         string `json:"level,omitempty"`
	Role          string `json:"role,omitempty"`
	AgentAccess   string `json:"agentAccess,omitempty"`
	NeedsApproval bool   `json:"needsApproval,omitempty"`
	Under         string `json:"under,omitempty"`
	Refusal       string `json:"refusal,omitempty"`
	Error         string `json:"error,omitempty"`
	// RefusalCode is xbind's code for a refusal its dry run found below the
	// gate (the handler's own check): command | taint | start | create | …
	RefusalCode string `json:"refusalCode,omitempty"`
	// Chosen: a start's — what its approval would preselect (D380); nil from
	// an older xbind, and for every other call
	Chosen *wsChosenNow `json:"chosen,omitempty"`
	// Tiles: a start's on several, each with who works there now (Tile the
	// first); nil for one, and for every other call
	Tiles []wsDryTile `json:"tiles,omitempty"`
}

// wsDryTile is one tile of a start on several, as xbind sees it now.
type wsDryTile struct {
	Tile    string   `json:"tile"`
	Others  []string `json:"others,omitempty"`  // who else can change its code
	Working int      `json:"working,omitempty"` // agent sessions, anybody's, that work there now
}

// wsRequest is a request for the person's approval, as xbind keeps it.
type wsRequest struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`  // call | session | template
	State   string         `json:"state"` // pending | approved | denied | used | expired | withdrawn
	Grant   string         `json:"grant,omitempty"`
	Tile    string         `json:"tile,omitempty"`
	Tiles   []string       `json:"tiles,omitempty"` // every tile of a start on several — once allowed, the ones its person left ticked
	Preview map[string]any `json:"preview,omitempty"`
	Expires int64          `json:"expires,omitempty"` // unix seconds
	Decided int64          `json:"decided,omitempty"` // unix seconds
	Via     string         `json:"via,omitempty"`     // what decided it: session | app | device
	// Chosen is what the person picked on a start's approval (D250): the
	// coding agent, model and mode it opens with, and the session it
	// continues ("" a new one). nil: what the preview showed.
	Chosen *wsChosen `json:"chosen,omitempty"`
	// Failure: an approved start that didn't open (state "failed"): xbind's
	// words, and whether the person may try it again from the card.
	Failure *wsFailure `json:"failure,omitempty"`
	// Note: what the person wrote denying it — "Deny and tell my agent"
	// (D269): their own words about this request (wsDeniedWords).
	Note string `json:"note,omitempty"`
	// AnnounceBy (unix seconds): xbind holds its notification until this
	// conversation announces it, at its turn's end, or this time (xbin
	// D383); 0 — notified at filing (no mark, or an xbind before it).
	AnnounceBy int64 `json:"announceBy,omitempty"`
}

// wsChosen is a start's approval as the person picked it.
type wsChosen struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Continue string `json:"continue,omitempty"`
}

// wsFailure is why an approved start didn't open.
type wsFailure struct {
	Why   string `json:"why"`
	Retry bool   `json:"retry,omitempty"`
}

func (r wsRequest) decided() bool { return r.State != "pending" && r.State != "approved" }

// wsStanding is a standing approval the person gave: of one call (Scope
// "call": Method on Path of Tile) or of every write to Tile ("tile"),
// until Until (0: until they take it back). Request is the request it was
// given on.
type wsStanding struct {
	ID      string `json:"id"`
	Tile    string `json:"tile"`
	Scope   string `json:"scope"`
	Method  string `json:"method,omitempty"`
	Path    string `json:"path,omitempty"`
	Until   int64  `json:"until,omitempty"` // unix seconds
	Request string `json:"request,omitempty"`
}

// wsAgent is a tile agent session.
type wsAgent struct {
	ID        string   `json:"id"`
	Tile      string   `json:"tile"`
	Tiles     []string `json:"tiles,omitempty"` // every tile of one on several, Tile the first
	Provider  string   `json:"provider,omitempty"`
	Name      string   `json:"name,omitempty"` // the harness as people call it, by xbind's start-defaults for the tile ("": xbind doesn't list it there)
	Mode      string   `json:"mode,omitempty"`
	Asks      bool     `json:"asks"`      // its mode asks before acting, by the same answer (false: not known to)
	Status    string   `json:"status"`    // starting | running | idle | ended | failed
	Pending   int      `json:"pending"`   // permission requests waiting for the person
	Questions int      `json:"questions"` // questions waiting for the person
	Waiting   string   `json:"waiting,omitempty"`
	// NeedsSignin: it waits for its person to sign in to its coding agent
	// (xbind's needsSignin): only they can; the brief goes in once they did
	NeedsSignin bool `json:"needsSignin,omitempty"`
	// Settling: its turn is over, and what it saved in its tiles is still
	// being built or started: it isn't news yet (ws_live.go)
	Settling bool   `json:"settling,omitempty"`
	Origin   string `json:"origin,omitempty"` // "agent": this person's agent started it
	Mine     bool   `json:"mine,omitempty"`   // this handle started it: it may be driven
	History  string `json:"history,omitempty"`
	Last     string `json:"last,omitempty"` // the last line it wrote since its last prompt (xbind's compact read)
	Turn     int    `json:"turn,omitempty"` // the prompts it took so far (the same read)
	// EndedBy is "restart" for a session an xbind restart ended (it did not
	// finish: its history can be resumed); "" otherwise.
	EndedBy string `json:"endedBy,omitempty"`
	// Model is the model it runs on, as xbind last read it ("" its default).
	Model string `json:"model,omitempty"`
	// Continued: a start its person chose to continue this session with
	// (D250): the brief went to it as a follow-up, nothing new opened.
	Continued bool `json:"continued,omitempty"`
	// Was: the session it was before xbind restarted it with more tiles (a
	// continue on more of them), Resumed whether it kept its conversation.
	Was     string `json:"was,omitempty"`
	Resumed bool   `json:"resumed,omitempty"`
	// Returned: messages this agent sent it that it held for its turn's end
	// and did not deliver — the session was switched meanwhile from a mode
	// that asks to one that acts without asking (xbind's reason; D250
	// re-review 4a)
	Returned []wsReturned `json:"returned,omitempty"`
}

// wsReturned is a held message xbind didn't deliver: its id, its text (a
// preview), why, and when (unix ms).
type wsReturned struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
	At     int64  `json:"at"`
}

// waits: the session waits for its person (a permission, a question).
func (a wsAgent) waits() bool { return a.Pending > 0 || a.Questions > 0 || a.NeedsSignin }

// live: it can still take a message.
func (a wsAgent) live() bool { return a.Status != "ended" && a.Status != "failed" && a.Status != "" }

// wsAgentStart is a tile agent's start: where, and what it is told first
// — or the past session to continue. Prompt is the brief: it rides the
// start, so the ticket is of those words, xbind shows them on the
// approval, and xbind sends them. Harness is set only when the person
// picked one of the harnesses the tile allows; left empty xbind resolves
// it, as it always resolves the mode and the network, from the person's
// preferences and the tile's org's rules. Nothing here is the model's.
type wsAgentStart struct {
	Tile string `json:"tile"`
	// Tiles is every tile of a start on several, and Reasons why each is
	// needed, as its person reads it (ws_several.go).
	Tiles   []string          `json:"tiles,omitempty"`
	Reasons map[string]string `json:"reasons,omitempty"`
	// Harness, Model and Mode are the agent's suggestion (D250): xbin's
	// approval preselects the harness, and the model where it is offered,
	// above the person's own choices for the tile and their preferences
	// (D380), the mode below them — never a bypass mode; the person picks
	// what runs. Set only where the person named one; none named, theirs.
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	// Continue: this conversation's own idle session on the tile, which the
	// start continues with its brief unless the person starts a new one.
	Continue string `json:"continue,omitempty"`
	Prompt   string `json:"prompt,omitempty"`
	// Brief names a brief xbind writes ("update": its update brief for the
	// tile), in Prompt's place: sent as {"brief": {"template": …}}
	Brief  string `json:"brief,omitempty"`
	Name   string `json:"name,omitempty"`
	Resume string `json:"resume,omitempty"`
}

// wsHarness is a coding agent a tile's rules allow, with what a session
// on it would open with: its mode (Asks: the mode asks before acting), its
// network, and whether xbind asks the person for each start.
type wsHarness struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Mode        string `json:"mode,omitempty"`
	Asks        bool   `json:"asks"`
	Net         string `json:"net,omitempty"`
	NeedsTicket bool   `json:"needsTicket"`
	NoSignIn    bool   `json:"noSignIn,omitempty"` // it runs on the workspace's LLM connector: no sign-in needed (xbind's word)
	// SignIn is what a session of it would sign in with (xbind's word,
	// D230): saved (a saved sign-in of the person's, used only when they
	// approve the start — xbind's approval names it; nothing here does) |
	// connector | own | needed (the person signs in first); "" unknown, and
	// from an xbind that doesn't say.
	SignIn string `json:"signIn,omitempty"`
	// SignInOffered (an xbind from 2026-11-17): the person has a saved
	// sign-in, and xbin's approval of the start offers it as a line they
	// tick — a session this agent starts never has one otherwise.
	SignInOffered bool `json:"signInOffered,omitempty"`
}

// wsStartDefaults is what a start in a tile resolves to, for the brief's
// card: Harness is the default one, Harnesses every one the person may
// pick; Why says why none may run there. Mode, Asks, Net and Ticket are
// the default harness's, for a card that shows one line.
type wsStartDefaults struct {
	Tile      string      `json:"tile"`
	Harness   string      `json:"harness"`
	Harnesses []wsHarness `json:"harnesses"`
	Why       string      `json:"why,omitempty"`
	// Chosen is what xbin's approval would preselect now, and where each
	// part came from (D250: tile | preference | agent | default): the
	// person's own choice the agent reads, so it stops asking.
	Chosen *wsChosenNow `json:"chosen,omitempty"`
	Mode   string       `json:"mode,omitempty"`
	Asks   bool         `json:"asks"`
	Net    string       `json:"net,omitempty"`
	Ticket bool         `json:"ticket"`
}

// wsChosenNow is start-defaults' chosen — and a start's dry run's (an xbind
// from D380's second part): what its approval would preselect, ModeHeld
// xbind's line when the coding agent it names is held to a mode that asks.
type wsChosenNow struct {
	Harness  string            `json:"harness"`
	Model    string            `json:"model"`
	Mode     string            `json:"mode"`
	Asks     bool              `json:"asks"`
	From     map[string]string `json:"from"`
	ModeHeld string            `json:"modeHeld,omitempty"`
}

// of is the harness id among the allowed ones (ok false: it isn't one).
func (d wsStartDefaults) of(id string) (wsHarness, bool) {
	for _, h := range d.Harnesses {
		if h.ID == id {
			return h, true
		}
	}
	return wsHarness{ID: id, Name: id, Asks: true, NeedsTicket: true}, false
}

// name is the harness id as people call it, by the defaults' list.
func (d wsStartDefaults) name(id string) string {
	h, _ := d.of(id)
	return orStr(h.Name, id)
}

// wsTileCreate is a tile made from a template.
type wsTileCreate struct {
	Template string `json:"template"`
	Path     string `json:"path"`
}

// wsOpenSession is one of the person's open sessions as xbind lists it to
// the agent (D321): metadata only — never a terminal's output, a command or
// a session's last line. By is xbind's record of who opened it: "this
// agent", "another agent" or "person". LastIO (RFC 3339) is when bytes last
// went through it; Status, Working and Waits are an agent session's alone.
type wsOpenSession struct {
	ID           string   `json:"id"`
	Tile         string   `json:"tile"`
	Tiles        []string `json:"tiles,omitempty"` // every tile of one on several
	Kind         string   `json:"kind"`            // terminal | agent
	Provider     string   `json:"provider,omitempty"`
	ProviderName string   `json:"providerName,omitempty"`
	By           string   `json:"by"`
	Name         string   `json:"name,omitempty"`
	Started      string   `json:"started"`
	LastIO       string   `json:"lastIO"`
	Status       string   `json:"status,omitempty"`
	Working      bool     `json:"working,omitempty"`
	Waits        bool     `json:"waits,omitempty"`
	Pending      int      `json:"pending,omitempty"`
	Questions    int      `json:"questions,omitempty"`
	NeedsSignin  bool     `json:"needsSignin,omitempty"`
}

// wsOpenSessions is the listing: the rows the conversation may see, every
// session the person holds against the limit, and how many of them it can't.
type wsOpenSessions struct {
	Sessions  []wsOpenSession `json:"sessions"`
	Open      int             `json:"open"`
	Limit     int             `json:"limit"`
	NotListed int             `json:"notListed"`
}

// wsEnd is an end as xbind takes it — the same bytes asked for and made.
type wsEnd struct {
	IDs           []string `json:"ids"`
	EvenIfWorking bool     `json:"evenIfWorking,omitempty"`
}

// wsEndedRow is one session an end ended.
type wsEndedRow struct {
	ID          string   `json:"id"`
	Tile        string   `json:"tile"`
	Tiles       []string `json:"tiles,omitempty"`
	Kind        string   `json:"kind"`
	By          string   `json:"by"`
	Interrupted string   `json:"interrupted,omitempty"`
}

// wsEnded is what an end did: the sessions it ended (and what that
// interrupted), the ones it didn't and why (kept: the person unticked it;
// gone: it ended meanwhile; working).
type wsEnded struct {
	Ended   []wsEndedRow `json:"ended"`
	Skipped []struct {
		ID   string `json:"id"`
		Why  string `json:"why"`
		Said string `json:"said"`
	} `json:"skipped"`
	Request string `json:"request,omitempty"`
}

// wsAgentReport is what a session's last turn left: its final answer, the
// files it changed as a stat, and the commands it ran to check — never code.
type wsAgentReport struct {
	Status string `json:"status"`
	Answer string `json:"answer,omitempty"`
	// Told is what xbind told it after its turn — which of its tiles doesn't
	// build or start (one on several tiles) — and Before its answer until
	// then: it went on by itself, and Answer is what it said last.
	Told     string       `json:"told,omitempty"`
	Before   string       `json:"before,omitempty"`
	Files    []wsFileStat `json:"files,omitempty"`
	Verified []string     `json:"verified,omitempty"` // commands it ran and how they ended
	Turn     int          `json:"turn,omitempty"`
	// Ended: the session left xbind's directory, and this was read from the
	// transcript xbind kept of it (its history). Resume is what that
	// record says of continuing it (wsResume; nil: it wasn't read there, or
	// xbind's record doesn't say).
	Ended  bool      `json:"ended,omitempty"`
	Resume *wsResume `json:"resume,omitempty"`
}

// wsResume is xbind's word on continuing a past session: whether its
// coding agent can reopen it at all (loadable), and — from an xbind that
// can tell (D271) — why a resume can't find the coding agent's own copy of
// the conversation where it would run now ("" none known).
type wsResume struct {
	Loadable bool   `json:"loadable"`
	Gone     string `json:"gone,omitempty"`
}

type wsFileStat struct {
	Tile string `json:"tile,omitempty"` // of a session on several tiles: Path is that tile's
	Path string `json:"path"`
	Add  int    `json:"add"`
	Del  int    `json:"del"`
}

type wsTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// wsChangeSet is an admin proposal and its fate (xbin.ChangeSet, with what
// the conversation needs to say about it).
type wsChangeSet struct {
	ID    string               `json:"id"`
	Title string               `json:"title"`
	State string               `json:"state"`
	Plan  bool                 `json:"plan,omitempty"`
	Items []xbin.ChangeSetItem `json:"items"`
	Note  string               `json:"note,omitempty"` // the person's words rejecting it (D269)
	// AnnounceBy: xbind holds its notification until this conversation
	// announces it (xbin D383) — RFC 3339 as xbind writes it; "" none
	AnnounceBy string `json:"announceBy,omitempty"`
}

func (c wsChangeSet) decided() bool { return c.State != "proposed" && c.State != "applying" }

// wsPreviewAsk is one tile to look at: At its fragment (#tab), Phone a
// phone's viewport instead of a desktop's.
type wsPreviewAsk struct {
	Tile  string
	Query string // what follows the "?" of a link to its page
	At    string
	Phone bool
}

// wsPreview is what a preview shows a model: the page as text and what
// went wrong on it, with xbind's fixed notice that all of it is data.
// Picture says a picture was taken too (the person's page can show it).
type wsPreview struct {
	Notice   string
	Title    string
	Snapshot string
	Picture  bool
	Clipped  bool
	Note     string
	Errors   []string
	Failed   []string
}

// wsTaintedBriefWords is xbind's taint refusal of what the conversation
// would tell a tile agent (a start's brief, a message), with what to do
// instead: the taint is the conversation's, so no rewording helps.
func wsTaintedBriefWords(why string) string {
	return "xbin refused it — " + strings.TrimSuffix(orStr(why, "this conversation holds data of an org whose rules that tile agent's model doesn't meet"), ".") +
		". What this conversation tells a tile agent goes to that session's model, and the conversation holds data of an org whose model rule that model doesn't meet: telling it less, rewording it or asking again changes nothing. " +
		"The ways forward are your person's: the tile agent started on the workspace's LLM connector, on a model those orgs allow (their agent preferences, or an admin's agents policy), or this done from a clean conversation — a new session that hasn't read those orgs' data. Stop here and tell your person"
}

// wsHarnessCommandWords: what the model is told when a brief or a message
// began with "/".
const wsHarnessCommandWords = "xbin refused it: what you send a tile agent can't begin with \"/\" — the coding agent reads that as one of its own commands, and those are your person's to give. Never begin a brief or a message with \"/\": say what you mean in words"

// errWsUnavailable: this xbind doesn't serve the route yet.
var errWsUnavailable = errors.New("not available on this xbin yet")

// --- refusals, in words a model and a person can act on --------------------------

// wsRefusal is err as a tool answers it: xbind's own words where it gave
// them, and what to do about each kind of refusal.
func wsRefusal(err error) string {
	var ww *wsWords
	if errors.As(err, &ww) {
		return ww.msg
	}
	var he *wsHeldError
	if errors.As(err, &he) {
		return he.Error()
	}
	var te *wsTaintError
	if errors.As(err, &te) {
		return te.Error()
	}
	msg := err.Error()
	var de *xbin.DelegateError
	if errors.As(err, &de) && de.Message != "" {
		msg = de.Message
	}
	switch {
	case errors.Is(err, errWsUnavailable):
		return "this isn't available on this xbin yet: say so, and offer the nearest thing you can do"
	case errors.Is(err, xbin.ErrTaintedBrief):
		return wsTaintedBriefWords(msg)
	case errors.Is(err, xbin.ErrSessionMode):
		return "xbin refused it — " + strings.TrimSuffix(msg, ".") + ". That tile agent's session acts without asking, so a message to it goes only with your person's approval of that text: send it with tile_agent_message, which files it — it is shown to them and goes when they allow it. Don't send it another way, and don't open a new session to avoid it"
	case errors.Is(err, xbin.ErrHarnessCommand):
		return wsHarnessCommandWords
	case errors.Is(err, xbin.ErrAgentOff) && de != nil && de.Refusal == "no-agent":
		return "your person hasn't been given a workspace agent — an admin chooses who has one: nothing can be read or changed. Stop here and tell them"
	case errors.Is(err, xbin.ErrAgentOff) && de != nil && de.Refusal == "held":
		return "you are held on this xbin (" + msg + "): nothing can be read or changed until an admin clears it. Stop here and tell your person"
	case errors.Is(err, xbin.ErrAgentPaused):
		return "your person paused you: nothing can be read or changed until they resume. Stop here and tell them"
	case errors.Is(err, xbin.ErrAgentOff):
		return "workspace agents are turned off for this workspace: stop here and tell your person (" + msg + ")"
	case errors.Is(err, xbin.ErrHiddenByScope):
		return "this tile is outside what your person let this session see (hidden by them, in the session's scope): say so — they can widen the scope, or use another session"
	case errors.Is(err, xbin.ErrNoSession):
		return "xbin no longer knows this conversation's session; try once more, and tell your person if it keeps failing"
	case errors.Is(err, xbin.ErrPolicyRefused):
		return "refused for this tile — " + msg + ". This is a rule (the tile's, its org's, or your person can't see it), not something to work around: tell your person"
	case errors.Is(err, xbin.ErrNotDelegated):
		return "an agent can't do this, whatever is approved — " + msg + ". Tell your person it is theirs to do, and offer the nearest thing you can do"
	case errors.Is(err, xbin.ErrAdminRead):
		return "admin state isn't open to you: your person must be an admin and turn on \"Let my agent propose admin changes\" in Preferences"
	case errors.Is(err, xbin.ErrRateLimited):
		return "too many actions in a minute: wait a little before the next one"
	case errors.Is(err, xbin.ErrBadTicket):
		return "the approval no longer covers this call (it expired, was used, or the call changed): ask again"
	case errors.Is(err, xbin.ErrNeedsApproval):
		return "this needs your person's approval first"
	}
	return msg
}
