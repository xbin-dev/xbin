package term

// subagent.go — sub-agents of xbin Agent (D345; docs/agent-tools.md
// §Sub-agents). A sub-agent is an ordinary agent session xbind opens on
// the same tile for the same person, as a CHILD of the calling session,
// through the door's tools (subtools.go): never the agent template's own
// coding-agent code. The child is a sandbox of its own, so its sign-in
// never passes through the parent's process and the parent can't read the
// child's environment; it shows wherever sessions show; its questions and
// permission requests go to its person — the parent has no tool that
// answers them, and its token is refused on every route that would
// (server/agentapi.go driveOther). Nothing here goes through a token: the
// tools are daemon-internal, as the session the frame arrived on.
//
// Who may start one: a session of xbin Agent's provider (subParentProvider)
// that is no sub-agent itself, holds the tile API (a child opens as that
// session's own `bx agent run` would: its terminal token is the opener,
// the session its ceiling — sessiontoken.go), whose workspace allows
// sub-agents and whose person switched them on (subtools.go Offered).
//
// The tree lives on the sessions (agentState.sub), every field of it under
// subMu — which is taken after a Session's or an agentState's mu, never
// before: nothing here takes another lock while holding it.
//
// What the parent learns of a child (subwatch.go): its state as it moves,
// and each finished turn's result — the last answer (capped, scrubbed of
// the child's credential) and the files the turn changed — exactly once,
// as the answer of a tool call that waited for it, or else as a message
// in the parent's conversation through the queue a person's message takes
// (agentqueue.go), marked from:"subagent". A child that stops for its
// person tells the parent so, once a turn.

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
)

// XbinProvider is xbin Agent's provider id (D342): the coding agent whose
// sessions may start sub-agents.
const XbinProvider = "xbin"

// subParentProvider is the provider whose sessions are offered the
// sub-agent tools — xbin Agent's; a test puts the scripted agent there.
var subParentProvider = XbinProvider

// The limits on one parent's sub-agents.
const (
	SubWorkingMax = 3 // working at once (starting, running, waiting for the person); more are refused
	SubLiveMax    = 8 // open at once, idle ones included (each counts in the person's session pool)
	subKeepEnded  = 8 // ended children a parent still reports (agent_status)
	// SubWaitDefault is how long a tool call waits for a child by default:
	// under the minute after which an MCP client may give up on a call.
	SubWaitDefault = 45 * time.Second
	SubWaitMax     = 10 * time.Minute // wait_seconds' cap
	subAnswerMax   = 8 << 10          // a result's answer as handed to the parent
	subFilesMax    = 40               // files a result lists
	subCardAnswer  = 600              // the answer's first characters on the parent's card (the subagent event)
	subCardTask    = 300              // the task's, on it
)

// subIdleEnd: a child idle this long after its last result was delivered
// is ended (its transcript stays in history). A var for the tests.
var subIdleEnd = 30 * time.Minute

// Who sent a prompt (agent.Prompt.From) in the sub-agent tree.
const (
	FromSubagent = "subagent" // xbind, in a parent's conversation: a child's result or its wait for the person
	FromParent   = "parent"   // a child's task and follow-ups: the session that started it
)

// The states of a child, as the parent and the person's clients read them.
const (
	SubStarting = "starting" // its sandbox comes up, its task not yet sent
	SubWorking  = "working"  // a turn runs
	SubNeeds    = "needs"    // it waits for its person: a question, an approval, a sign-in
	SubIdle     = "idle"     // its turn is over: the result is there
	SubError    = "error"    // its last turn stopped on an error
	SubEnded    = "ended"    // the session is gone
)

// EvSubagent is a child's state in its PARENT's log ({id, toolCallId?,
// label, harness, harnessName, state, needs?, turn, runsOn, answer?,
// files?, filesKnown, stop?, why?}; docs/protocol/agents.md): logged by
// xbind when the child moves, so the parent's transcript draws the spawn
// call as a card of the child — live, and after a restart from history.
const EvSubagent = "subagent"

var subMu sync.Mutex

// subNode is a session's place in the tree: a parent's children, or a
// child's parent and what the parent was told. Every field under subMu.
type subNode struct {
	// a parent's
	kids    []*Session    // its children, oldest first (the newest subKeepEnded ended ones kept)
	opening int           // spawns on their way: they count as working and as open
	change  chan struct{} // closed, and replaced, whenever a child's state moves (waits)

	// a child's
	parent   *Session
	label    string // a few words people see (its session's name)
	task     string // its task's first words, for the parent's card
	harness  string // its provider id
	hname    string // its provider's name
	runsOn   string // SubUseSignin | SubUseConnector: what its model calls run on
	why      string // with SubUseConnector after "my sign-in" was chosen: why the sign-in isn't used
	toolCall string // the parent's tool call that spawned it, when xbind found it ("" unknown)
	scrub    []byte // its saved sign-in's value, kept to scrub what reaches the parent; zeroed when it ends
	state    string
	needs    string     // with SubNeeds: question | approval | signin
	turn     uint64     // the turn it is on, or last ran
	res      *subResult // its last finished turn's result
	// delivered is the turn whose result reached the parent (a tool's
	// answer or a message); told the turn whose wait for its person it was
	// told of; quiet the turn the parent stopped itself (agent_cancel): its
	// end is no news to it
	delivered, told, quiet uint64
	waiting                int       // the parent's tool calls waiting on it
	idleSince              time.Time // when its last result was delivered while it rested (subIdleEnd)
}

// subResult is one finished turn of a child, as the parent gets it.
type subResult struct {
	Turn       uint64
	Stop       string // the turn's stopReason; "ended": the session ended first
	Answer     string // its last answer, scrubbed and capped
	Cut        bool   // the answer was longer
	Error      string // why it stopped, on an error (scrubbed)
	Files      []FileChange
	FilesMore  int    // changed files past subFilesMax
	FilesKnown bool   // the list is xbind's per-turn diff
	FilesWhy   string // why it isn't known
}

// nodeOf is s's place in the tree (nil: none). subMu held.
func nodeOf(s *Session) *subNode {
	if s == nil || s.agent == nil {
		return nil
	}
	return s.agent.sub
}

// ParentOf is the session that started agent session id as its sub-agent
// ("" none, or no such session).
func (m *Manager) ParentOf(id string) string {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	return s.parentID()
}

// parentID is the id of the session that started s ("": none).
func (s *Session) parentID() string {
	subMu.Lock()
	defer subMu.Unlock()
	if n := nodeOf(s); n != nil && n.parent != nil {
		return n.parent.ID
	}
	return ""
}

// bump tells the waits on n's children that one of them moved. subMu held.
func (n *subNode) bump() {
	if n.change != nil {
		close(n.change)
	}
	n.change = make(chan struct{})
}

// waitCh is the channel closed at n's children's next move. subMu held.
func (n *subNode) waitCh() <-chan struct{} {
	if n.change == nil {
		n.change = make(chan struct{})
	}
	return n.change
}

// busy reports a child that counts as working. subMu held.
func (n *subNode) busy() bool {
	return n.state == SubStarting || n.state == SubWorking || n.state == SubNeeds
}

// counts is how many of p's children work and how many are open, spawns
// on their way included. subMu held.
func (p *subNode) counts() (working, open int) {
	working, open = p.opening, p.opening
	for _, k := range p.kids {
		c := nodeOf(k)
		if c == nil || c.state == SubEnded {
			continue
		}
		open++
		if c.busy() {
			working++
		}
	}
	return working, open
}

// adopt lists child under parent, dropping the oldest ended children past
// subKeepEnded. subMu held.
func (p *subNode) adopt(child *Session) {
	p.kids = append(p.kids, child)
	ended := 0
	for _, k := range p.kids {
		if c := nodeOf(k); c != nil && c.state == SubEnded {
			ended++
		}
	}
	for i := 0; ended > subKeepEnded && i < len(p.kids); {
		if c := nodeOf(p.kids[i]); c != nil && c.state == SubEnded {
			p.kids = append(p.kids[:i], p.kids[i+1:]...)
			ended--
			continue
		}
		i++
	}
}

// subOpen is a sub-agent's start, carried in its AgentOpen to the session
// it becomes: the parent, what the child runs on (the decision of
// subsignin.go, and the sign-in plan it came to), the words people see.
type subOpen struct {
	parent  *Session
	label   string
	task    string
	harness string
	hname   string
	runsOn  string
	why     string
	plan    signinPlan // the child's saved sign-in, as decideSubSignin settled it (signinPlanFor answers it)
}

// child is the node of the session o opens, made in createAgent once its
// sign-in was taken (st.signin): linked to the parent before the session is
// listed, so its row and its door's Session.Parent say it from the start.
// nil for every session but a sub-agent.
func (o *subOpen) child(st *agentState) *subNode {
	if o == nil {
		return nil
	}
	n := &subNode{parent: o.parent, label: o.label, task: o.task, harness: o.harness, hname: o.hname, runsOn: o.runsOn, why: o.why, state: SubStarting}
	if ss := st.signin; ss.carries() { // xbind holds it for the spawn frame: a copy, to scrub what goes to the parent
		n.scrub = append([]byte(nil), ss.secret...)
	}
	return n
}

// ---- what the parent's transcript and tools say of a child ----

// SubView is one child as the parent reads it (agent_status, the
// subagent event, a tool's structured answer).
type SubView struct {
	ID          string `json:"id"`
	ToolCallID  string `json:"toolCallId,omitempty"`
	Label       string `json:"label"`
	Harness     string `json:"harness"`
	HarnessName string `json:"harnessName"`
	State       string `json:"state"`
	Needs       string `json:"needs,omitempty"`
	Turn        uint64 `json:"turn"`
	RunsOn      string `json:"runsOn"`
	Why         string `json:"why,omitempty"` // runs on the connector though "my sign-in" was chosen: why
	// the last finished turn's result
	Stop       string       `json:"stop,omitempty"`
	Answer     string       `json:"answer,omitempty"`
	Cut        bool         `json:"cut,omitempty"`
	Error      string       `json:"error,omitempty"`
	Files      []FileChange `json:"files,omitempty"`
	FilesMore  int          `json:"filesMore,omitempty"`
	FilesKnown bool         `json:"filesKnown"`
	FilesWhy   string       `json:"filesWhy,omitempty"`
	ResultTurn uint64       `json:"resultTurn,omitempty"`
	task       string       // its task's first words (the card's alone)
}

// view is c (of session id) as the parent reads it. subMu held.
func (c *subNode) view(id string) SubView {
	v := SubView{ID: id, ToolCallID: c.toolCall, Label: c.label, Harness: c.harness, HarnessName: c.hname, State: c.state, Needs: c.needs,
		Turn: c.turn, RunsOn: c.runsOn, Why: c.why, task: c.task}
	if r := c.res; r != nil {
		v.Stop, v.Answer, v.Cut, v.Error, v.ResultTurn = r.Stop, r.Answer, r.Cut, r.Error, r.Turn
		v.Files, v.FilesMore, v.FilesKnown, v.FilesWhy = r.Files, r.FilesMore, r.FilesKnown, r.FilesWhy
	}
	return v
}

// cardEvent is the subagent event of v for the parent's log: the answer
// cut to its first lines (the card's), the files counted.
func (v SubView) cardEvent() agent.Event {
	d := map[string]any{"id": v.ID, "label": v.Label, "harness": v.Harness, "harnessName": v.HarnessName, "state": v.State,
		"turn": v.Turn, "runsOn": v.RunsOn, "filesKnown": v.FilesKnown}
	set := func(k string, val any, ok bool) {
		if ok {
			d[k] = val
		}
	}
	set("toolCallId", v.ToolCallID, v.ToolCallID != "")
	set("task", v.task, v.task != "")
	set("needs", v.Needs, v.Needs != "")
	set("why", v.Why, v.Why != "")
	set("stop", v.Stop, v.Stop != "")
	set("error", v.Error, v.Error != "")
	set("answer", clipRunes(v.Answer, subCardAnswer), v.Answer != "")
	set("files", len(v.Files)+v.FilesMore, v.FilesKnown)
	return agent.New(EvSubagent, d)
}

// ---- text ----

// subLabel is the words people see for a child: the label asked for, else
// the task's first line — one line, plain, at most 60 characters.
func subLabel(label, task string) string {
	l := plainLine(label)
	if l == "" {
		first, _, _ := strings.Cut(strings.TrimSpace(task), "\n")
		l = plainLine(first)
	}
	if l == "" {
		l = "Sub-agent"
	}
	return clipRunes(l, 60)
}

// clipRunes is s at most n runes, an ellipsis where it was cut.
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRightFunc(string(r[:n-1]), unicode.IsSpace) + "…"
}

// scrubbed is text with every exact occurrence of secret replaced by the
// mask — a guard against accidents (a child that printed its environment),
// not a boundary: its transcript was already masked as it was logged
// (signinredact.go), and this is the last look before the parent's model,
// which runs on the workspace's connector, reads it.
func scrubbed(text string, secret []byte) string {
	if len(secret) == 0 || text == "" {
		return text
	}
	return strings.ReplaceAll(text, string(secret), signinMask)
}

// marshalView is v as a tool's structured answer.
func marshalView(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
