package term

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/xbinagent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// Sub-agents end to end (D345): the parent is an xbin Agent session whose
// program is the scripted agent (xbinagent's stand-in), its MCP client calls the door's
// tools (bx __agent-mcp → the real agent host → the daemon → the
// registry), and scripted children run as sessions of their own, opened
// by the parent's own terminal token. The workspace's connector is a fake
// that serves the scripted agent, so a child runs on it by default.

// subTokens mints terminal tokens and resolves them as auth does: the
// tile acting as itself, attributed to its person.
type subTokens struct {
	mu  sync.Mutex
	who map[string][2]string
}

func (t *subTokens) MintTerminal(component, userID string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.who == nil {
		t.who = map[string][2]string{}
	}
	tok := util.RandomToken(24)
	t.who[tok] = [2]string{component, userID}
	return tok
}

func (t *subTokens) RevokeTerminal(tok string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.who, tok)
}

func (t *subTokens) TerminalPrincipal(tok string) (auth.Principal, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	w, ok := t.who[tok]
	if !ok {
		return auth.Principal{}, false
	}
	p := auth.Principal{Component: w[0], UserID: w[1], Via: "terminal", TermRef: auth.TerminalRef(tok)}
	if w[1] != "" {
		p.User = &users.User{ID: w[1], Role: users.RoleAdmin}
	}
	return p, true
}

// subRig is an agent rig with the connector, tokens and the sub-agent
// tools, the scripted agent as xbin Agent, and the person's switch on.
type subRig struct {
	*agentRig
	llm     *fakeLLM
	mu      sync.Mutex
	prefs   SubPrefs
	allowed bool
}

func newSubRig(t *testing.T) *subRig {
	t.Helper()
	r, f := llmRig(t)
	s := &subRig{agentRig: r, llm: f, prefs: SubPrefs{On: true, Harness: "fake"}, allowed: true}
	r.m.Tokens = &subTokens{}
	reg := agenttools.New("test")
	for _, tool := range SubagentTools(func() *Manager { return r.m }, s.switches()) {
		reg.MustRegister(tool)
	}
	r.m.AgentTools = reg
	r.m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin}}) // xbin Agent's program: the scripted agent
	return s
}

func (s *subRig) switches() SubSwitches {
	return SubSwitches{
		Allowed: func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.allowed },
		Prefs:   func(string) SubPrefs { s.mu.Lock(); defer s.mu.Unlock(); return s.prefs },
	}
}

// parent opens a parent session — xbin Agent, the root token's, as the
// rig's are — and waits for it to be idle.
func (s *subRig) parent(t *testing.T) string {
	t.Helper()
	info, code, err := s.m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", sdkacp.XbinAgentID, "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	s.idle(t, info.ID)
	return info.ID
}

// idle waits until session id rests (its status idle).
func (s *subRig) idle(t *testing.T, id string) {
	t.Helper()
	waitFor(t, "session "+id+" idle", func() bool {
		si, ok := s.m.Info(id)
		return ok && si.Status == agent.StatusIdle
	})
}

// tool calls the door's tool through the parent's own MCP client and
// answers the tool's text (its first 400 bytes, as the client says it).
func (s *subRig) tool(t *testing.T, parent, name string, args any) string {
	t.Helper()
	b, _ := json.Marshal(args)
	s.idle(t, parent)
	for drained := false; !drained; { // what earlier turns left in the rig's channel isn't this call's
		select {
		case <-s.events:
		default:
			drained = true
		}
	}
	said := s.say(t, parent, "mcp "+name+" "+string(b))
	_, text, ok := strings.Cut(said, "| "+name+": ")
	if !ok {
		t.Fatalf("the parent's MCP client said: %q", said)
	}
	return text
}

var subIDRe = regexp.MustCompile(`Sub-agent ([0-9a-f]{16}) `)

// childID is the sub-agent a tool's answer names.
func childID(t *testing.T, text string) string {
	t.Helper()
	m := subIDRe.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no sub-agent named in %q", text)
	}
	return m[1]
}

// delivered counts the messages xbind put into parent's conversation about
// child (from "subagent"), and answers the last one's text.
func delivered(t *testing.T, m *Manager, parent, child string) (int, string) {
	t.Helper()
	evs, _, _, err := m.AgentEvents(parent, 0)
	if err != nil {
		return 0, ""
	}
	n, last := 0, ""
	for _, e := range evs {
		d := edata(e)
		if e.Type == agent.EvMessageDelta && d["role"] == "user" && d["from"] == FromSubagent && d["child"] == child {
			n++
			last, _ = d["text"].(string)
		}
	}
	return n, last
}

// view is child id of parent as the parent reads it.
func (s *subRig) view(t *testing.T, parent, id string) SubView {
	t.Helper()
	v, err := s.m.SubStatus(parent, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// waitFor polls cond for up to 20 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Spawn and wait: the tool's answer is the child's result — its answer,
// what its files are, what it runs on — and nothing more comes as a
// message; the child is a session of its own with its parent on its row,
// on the parent's tile, in its hands-off mode, its task from the parent;
// it can't start sub-agents itself; it ends with its parent, and its
// history names the parent.
func TestSubagentSpawnWait(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "hello there", "label": "Greeter", "wait_seconds": 20})
	id := childID(t, text)
	if !strings.Contains(text, `"Greeter" (Fake agent (tests)): It finished turn 1.`) {
		t.Fatalf("the answer: %q", text)
	}
	if !strings.Contains(text, "Runs on: the workspace's models") || !strings.Contains(text, "Its answer:\necho: hello there") || !strings.Contains(text, "Files its turn changed: not known") {
		t.Fatalf("the answer: %q", text)
	}
	row, ok := s.m.Info(id)
	if !ok || row.Parent != p || row.Cwd != "apps/x" || row.Mode != "auto" || row.Name != "Greeter" || row.Provider != "fake" {
		t.Fatalf("the child's row: %+v", row)
	}
	if pr, _ := s.m.Info(p); pr.Parent != "" {
		t.Fatalf("the parent's row names a parent: %+v", pr)
	}
	evs, _, _, _ := s.m.AgentEvents(id, 0)
	task := false
	for _, e := range evs {
		if d := edata(e); e.Type == agent.EvMessageDelta && d["role"] == "user" && d["text"] == "hello there" && d["from"] == FromParent {
			task = true
		}
	}
	if !task {
		t.Fatalf("the child's task is not its first prompt, from its parent:\n%s", seen(t, s.m, id))
	}
	// the parent's log has the child's card
	if !strings.Contains(string(seen(t, s.m, p)), `subagent {"answer":"echo: hello there"`) {
		t.Fatalf("no card in the parent's log:\n%s", seen(t, s.m, p))
	}
	time.Sleep(300 * time.Millisecond) // (a message would come at once)
	if n, _ := delivered(t, s.m, p, id); n != 0 {
		t.Fatalf("the result the tool answered also came as %d message(s)", n)
	}
	// the child is offered none of the tools
	if said := s.say(t, id, "mcp"); !strings.Contains(said, "tools=") || strings.Contains(said, "agent_spawn") {
		t.Fatalf("the child's tools: %q", said)
	}
	// the parent ends: so does the child, and its history names the parent
	_, cst, _ := s.m.agentOf(id)
	s.endSession(t, p)
	select {
	case <-cst.gone:
	case <-time.After(15 * time.Second):
		t.Fatal("the child outlived its parent")
	}
	if !strings.Contains(strings.Join(noticesOf(t, cst), "\n"), "the session that started it as a sub-agent ended") {
		t.Fatalf("the child's end doesn't say why: %q", noticesOf(t, cst))
	}
	hs := s.m.ListHistory(OwnHistory("owner"), "apps/x", nil)
	var meta *HistoryMeta
	for i := range hs {
		if hs[i].ID == id {
			meta = &hs[i]
		}
	}
	if meta == nil || meta.Parent != p {
		t.Fatalf("the child's history entry: %+v", hs)
	}
}

// noticesOf is a session's notices, from its log.
func noticesOf(t *testing.T, st *agentState) []string {
	t.Helper()
	evs, _ := st.log.Since(0)
	var out []string
	for _, e := range evs {
		if e.Type == EvNotice {
			out = append(out, edata(e)["text"].(string))
		}
	}
	return out
}

// In the background: the parent's turn ends at once; the child's result
// comes into the parent's conversation as a message from xbind — once —
// and the idle parent starts a turn on it.
func TestSubagentBackgroundIdle(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "paras 3", "label": "Paragraphs", "wait": false})
	id := childID(t, text)
	if !strings.Contains(text, "is starting.") || !strings.Contains(text, "you will be told when it finishes") {
		t.Fatalf("the answer: %q", text)
	}
	waitFor(t, "the result as a message", func() bool { n, _ := delivered(t, s.m, p, id); return n == 1 })
	_, msg := delivered(t, s.m, p, id)
	if !strings.HasPrefix(msg, "[xbin, not the person] Sub-agent "+id+` "Paragraphs"`) || !strings.Contains(msg, "Paragraph 3 of the answer") {
		t.Fatalf("the message: %q", msg)
	}
	// the parent took it as a turn of its own: it answered it
	waitFor(t, "the parent's turn on it", func() bool { return strings.Contains(string(seen(t, s.m, p)), "echo: [xbin, not the person]") })
	s.idle(t, p)
	time.Sleep(200 * time.Millisecond)
	if n, _ := delivered(t, s.m, p, id); n != 1 {
		t.Fatalf("the result came %d times", n)
	}
	if v := s.view(t, p, id); v.State != SubIdle || v.ResultTurn != 1 {
		t.Fatalf("the child: %+v", v)
	}
}

// In the background, while the parent works: the result is held for the
// parent's turn's end (its agent takes no messages mid-turn), then goes in
// — once.
func TestSubagentBackgroundWorking(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	id := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "paras 4", "label": "Later", "wait": false}))
	if _, err := s.m.AgentPrompt(context.Background(), p, "stall"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the result held", func() bool { q, _ := s.m.AgentQueued(p); return len(q) == 1 })
	if n, _ := delivered(t, s.m, p, id); n != 0 {
		t.Fatalf("it went in mid-turn")
	}
	if err := s.m.AgentCancel(p); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the result as the next prompt", func() bool { n, _ := delivered(t, s.m, p, id); return n == 1 })
	s.idle(t, p)
	time.Sleep(200 * time.Millisecond)
	if n, _ := delivered(t, s.m, p, id); n != 1 {
		t.Fatalf("the result came %d times", n)
	}
}

// A follow-up: the child's next turn, its prompt from the parent, its
// result the waiting call's answer.
func TestSubagentFollowUp(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	id := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "first", "wait_seconds": 20}))
	text := s.tool(t, p, "agent_message", map[string]any{"id": id, "text": "second one", "wait_seconds": 20})
	if !strings.Contains(text, "It finished turn 2.") || !strings.Contains(text, "echo: second one") {
		t.Fatalf("the follow-up's answer: %q", text)
	}
	text = s.tool(t, p, "agent_status", map[string]any{})
	if !strings.Contains(text, "Sub-agent "+id) || !strings.Contains(text, "It finished turn 2.") {
		t.Fatalf("the status of all: %q", text)
	}
	time.Sleep(200 * time.Millisecond)
	if n, _ := delivered(t, s.m, p, id); n != 0 {
		t.Fatalf("%d messages for results the tools answered", n)
	}
}

// agent_cancel: its turn stops (no news to the parent: it asked), the
// child stays; with end, it ends.
func TestSubagentCancel(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	id := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "stall", "wait": false}))
	waitFor(t, "the child working", func() bool { return s.view(t, p, id).State == SubWorking })
	text := s.tool(t, p, "agent_cancel", map[string]any{"id": id})
	if !strings.Contains(text, "its turn is being stopped") {
		t.Fatalf("cancel: %q", text)
	}
	waitFor(t, "the turn stopped", func() bool { v := s.view(t, p, id); return v.State == SubIdle && v.Stop == "cancelled" })
	text = s.tool(t, p, "agent_status", map[string]any{"id": id})
	if !strings.Contains(text, "Its turn 1 was stopped.") {
		t.Fatalf("status: %q", text)
	}
	text = s.tool(t, p, "agent_cancel", map[string]any{"id": id, "end": true})
	if !strings.Contains(text, "is ending") {
		t.Fatalf("end: %q", text)
	}
	waitFor(t, "the child ended", func() bool { return s.view(t, p, id).State == SubEnded })
	time.Sleep(200 * time.Millisecond)
	if n, _ := delivered(t, s.m, p, id); n != 0 {
		t.Fatalf("%d messages about a child the parent stopped itself", n)
	}
	if text := s.tool(t, p, "agent_message", map[string]any{"id": id, "text": "hi"}); !strings.Contains(text, "error that sub-agent has ended") {
		t.Fatalf("a message to an ended child: %q", text)
	}
}

// Three work at once; a fourth is refused in a sentence — and an idle one
// doesn't count.
func TestSubagentLimit(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	var ids []string
	for i := 0; i < SubWorkingMax; i++ {
		ids = append(ids, childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "stall", "wait": false})))
	}
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "stall", "wait": false})
	if !strings.Contains(text, "error this session has 3 sub-agents working, the most at once") {
		t.Fatalf("the fourth: %q", text)
	}
	s.tool(t, p, "agent_cancel", map[string]any{"id": ids[0]})
	waitFor(t, "one at rest", func() bool { return s.view(t, p, ids[0]).State == SubIdle })
	if text := s.tool(t, p, "agent_spawn", map[string]any{"task": "hello", "wait_seconds": 20}); !strings.Contains(text, "It finished turn 1.") {
		t.Fatalf("with one at rest: %q", text)
	}
}

// A child that asks its person: the waiting call says so (it is told,
// once), the person answers on the child's own route, the child goes on,
// and its result comes as a message — once.
func TestSubagentAsksPerson(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "perm please", "label": "Asker", "wait_seconds": 20})
	id := childID(t, text)
	if !strings.Contains(text, "waits for the person: it asks them to approve a step. Only they can answer it") {
		t.Fatalf("the answer: %q", text)
	}
	var pid string
	waitFor(t, "the request", func() bool {
		ps, _ := s.m.AgentPending(id)
		if len(ps) == 1 {
			pid = ps[0].PID
		}
		return pid != ""
	})
	if err := s.m.AgentPermit(id, pid, "once", "", "owner"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the result as a message", func() bool { n, _ := delivered(t, s.m, p, id); return n == 1 })
	if _, msg := delivered(t, s.m, p, id); !strings.Contains(msg, "It finished turn 1.") || !strings.Contains(msg, "listed") {
		t.Fatalf("the message: %q", msg)
	}
	s.idle(t, p)
	evs, _, _, _ := s.m.AgentEvents(p, 0)
	waits := 0
	for _, e := range evs {
		if d := edata(e); e.Type == agent.EvMessageDelta && d["from"] == FromSubagent && strings.Contains(d["text"].(string), "waits for the person") {
			waits++
		}
	}
	if waits != 0 {
		t.Fatalf("the wait the tool said came as %d message(s) too", waits)
	}

	// in the background: the wait for the person is a message, once; then the result
	id2 := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "perm again", "label": "Second", "wait": false}))
	waitFor(t, "the wait as a message", func() bool {
		evs, _, _, _ := s.m.AgentEvents(p, 0)
		for _, e := range evs {
			if d := edata(e); e.Type == agent.EvMessageDelta && d["child"] == id2 && strings.Contains(d["text"].(string), "waits for the person: it asks them to approve a step") {
				return true
			}
		}
		return false
	})
	pid = ""
	waitFor(t, "the second request", func() bool {
		ps, _ := s.m.AgentPending(id2)
		if len(ps) == 1 {
			pid = ps[0].PID
		}
		return pid != ""
	})
	if err := s.m.AgentPermit(id2, pid, "once", "", "owner"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for n, _ := delivered(t, s.m, p, id2); n != 2; n, _ = delivered(t, s.m, p, id2) {
		if time.Now().After(deadline) {
			t.Fatalf("%d messages, want the wait and the result; the child: %+v\nthe parent:\n%s\nthe child's:\n%s", n, s.view(t, p, id2), seen(t, s.m, p), seen(t, s.m, id2))
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.idle(t, p)
	time.Sleep(200 * time.Millisecond)
	if n, _ := delivered(t, s.m, p, id2); n != 2 {
		t.Fatalf("%d messages, want the wait and the result", n)
	}
}

// A child that crashes: its result says its session ended, and comes once.
func TestSubagentCrash(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "crash now", "wait_seconds": 20})
	id := childID(t, text)
	if !strings.Contains(text, "has ended. Its session ended during turn 1") {
		t.Fatalf("the answer: %q", text)
	}
	time.Sleep(200 * time.Millisecond)
	if n, _ := delivered(t, s.m, p, id); n != 0 {
		t.Fatalf("%d messages", n)
	}
	if v := s.view(t, p, id); v.State != SubEnded || v.Stop != "ended" {
		t.Fatalf("the crashed child: %+v", v)
	}
}

// A child at rest past subIdleEnd after its result was delivered ends;
// its transcript stays in history.
func TestSubagentIdleEnd(t *testing.T) {
	was := subIdleEnd
	subIdleEnd = 700 * time.Millisecond
	t.Cleanup(func() { subIdleEnd = was })
	s := newSubRig(t)
	p := s.parent(t)
	id := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "quick", "wait_seconds": 20}))
	_, cst, err := s.m.agentOf(id)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-cst.gone: // (its history is written before)
	case <-time.After(15 * time.Second):
		t.Fatal("the child at rest never ended")
	}
	// The session is gone; its card says so once its watcher has taken the
	// end — another goroutine, woken by the same close that the teardown
	// goes on from (followChild), so "gone" does not order the two. Wait
	// for what is asserted, as the other tests of an end do.
	waitFor(t, "the child's card says it ended", func() bool { return s.view(t, p, id).State == SubEnded })
	if !strings.Contains(strings.Join(noticesOf(t, cst), "\n"), "it rested") {
		t.Fatalf("its end doesn't say why: %q", noticesOf(t, cst))
	}
	found := false
	for _, h := range s.m.ListHistory(OwnHistory("owner"), "apps/x", nil) {
		found = found || h.ID == id && h.Parent == p
	}
	if !found {
		t.Fatal("the child's transcript isn't in history")
	}
}

// xbind stops with children open: every session's transcript is kept, the
// children's naming their parent, the parent's holding their cards.
func TestSubagentRestartHistory(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	id := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "remember me", "label": "Kept", "wait_seconds": 20}))
	s.m.FlushAgents()
	m2 := NewManager(s.root, nil)
	var child, parent *HistoryMeta
	for _, h := range m2.ListHistory(OwnHistory("owner"), "apps/x", nil) {
		h := h
		switch h.ID {
		case id:
			child = &h
		case p:
			parent = &h
		}
	}
	if child == nil || child.Parent != p || child.Name != "Kept" || parent == nil || parent.Parent != "" {
		t.Fatalf("history: child %+v, parent %+v", child, parent)
	}
	_, evs, err := m2.ReadHistory(OwnHistory("owner"), p)
	if err != nil {
		t.Fatal(err)
	}
	cards := 0
	for _, e := range evs {
		if e.Type == EvSubagent && edata(e)["id"] == id {
			cards++
		}
	}
	if cards == 0 {
		t.Fatal("the parent's history has no card of its child")
	}
}

// Who is offered the tools, and whose sessions they reach: only a session
// of xbin Agent, with the tile API, no parent,
// the workspace's policy and the person's switch on; and only the
// caller's own children — never another parent's child, the person's
// other session, or another person's session.
func TestSubagentToolsAuthz(t *testing.T) {
	s := newSubRig(t)
	reg := s.m.AgentTools
	names := func(sess agenttools.Session) string {
		out, rerr := reg.Serve(context.Background(), sess, "tools/list", nil)
		if rerr != nil {
			t.Fatal(rerr)
		}
		return string(out)
	}
	base := agenttools.Session{ID: "x", Tile: "apps/x", Person: "owner", Provider: sdkacp.XbinAgentID, API: true}
	if got := names(base); !strings.Contains(got, `"agent_spawn"`) || !strings.Contains(got, `"agent_cancel"`) {
		t.Fatalf("xbin Agent's session: %s", got)
	}
	for name, sess := range map[string]agenttools.Session{
		"another provider": {ID: "x", Tile: "apps/x", Person: "owner", Provider: "claude", API: true},
		"the scripted one": {ID: "x", Tile: "apps/x", Person: "owner", Provider: "fake", API: true},
		"a child":          {ID: "x", Tile: "apps/x", Person: "owner", Provider: sdkacp.XbinAgentID, API: true, Parent: "p"},
		"no tile API":      {ID: "x", Tile: "apps/x", Person: "owner", Provider: sdkacp.XbinAgentID},
	} {
		if got := names(sess); strings.Contains(got, "agent_") {
			t.Fatalf("%s is offered the tools: %s", name, got)
		}
	}
	s.mu.Lock()
	s.prefs.On = false
	s.mu.Unlock()
	if got := names(base); strings.Contains(got, "agent_") {
		t.Fatalf("the person's switch off: %s", got)
	}
	s.mu.Lock()
	s.prefs.On, s.allowed = true, false
	s.mu.Unlock()
	if got := names(base); strings.Contains(got, "agent_") {
		t.Fatalf("the workspace's policy off: %s", got)
	}
	s.mu.Lock()
	s.allowed = true
	s.mu.Unlock()

	a, b := s.parent(t), s.parent(t)
	childA := childID(t, s.tool(t, a, "agent_spawn", map[string]any{"task": "a's", "wait_seconds": 20}))
	childB := childID(t, s.tool(t, b, "agent_spawn", map[string]any{"task": "b's", "wait_seconds": 20}))
	// alice's own session on the tile (another person's, for the root token's parents)
	other, code, err := s.m.OpenAgent(termAdmin("alice"), "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("alice's session: %d %v", code, err)
	}
	for what, id := range map[string]string{"another parent's child": childB, "the person's other session": b, "another person's session": other.ID, "itself": a, "nothing": "0123456789abcdef"} {
		for _, call := range []struct {
			name string
			args map[string]any
		}{{"agent_status", map[string]any{"id": id}}, {"agent_message", map[string]any{"id": id, "text": "hi", "wait": false}}, {"agent_cancel", map[string]any{"id": id, "end": true}}} {
			if text := s.tool(t, a, call.name, call.args); !strings.Contains(text, "error no sub-agent") {
				t.Fatalf("%s on %s: %q", call.name, what, text)
			}
		}
	}
	if _, ok := s.m.Info(childB); !ok {
		t.Fatal("another parent's child was ended")
	}
	if text := s.tool(t, a, "agent_status", map[string]any{"id": childA}); !strings.Contains(text, "Sub-agent "+childA) {
		t.Fatalf("its own child: %q", text)
	}
	// a child can't start sub-agents, even called directly
	if _, err := s.m.SubSpawn(childA, SubSpawnReq{Task: "x", Prefs: SubPrefs{On: true}}); err == nil || !strings.Contains(err.Error(), "a sub-agent can't start sub-agents") {
		t.Fatalf("a child's spawn: %v", err)
	}
}

// Exactly once under the race between a wait running out and the child's
// result: whichever takes it, the parent gets it once (-race -count=N).
func TestSubagentExactlyOnce(t *testing.T) {
	s := newSubRig(t)
	p := s.parent(t)
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "paras 3", "wait_seconds": 0.75})
	id := childID(t, text)
	byTool := strings.Contains(text, "It finished turn 1.")
	if !byTool && !strings.Contains(text, "is still working") && !strings.Contains(text, "is starting") {
		t.Fatalf("the answer: %q", text)
	}
	cs, _, err := s.m.agentOf(id)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the result taken", func() bool {
		subMu.Lock()
		defer subMu.Unlock()
		c := nodeOf(cs)
		return c != nil && c.res != nil && c.delivered == c.res.Turn
	})
	s.idle(t, p)
	time.Sleep(300 * time.Millisecond)
	n, _ := delivered(t, s.m, p, id)
	if byTool && n != 0 || !byTool && n != 1 {
		t.Fatalf("by the tool %v, and %d message(s)", byTool, n)
	}
}

// covers D409 — a sub-agent session is drawn as the door's agent_spawn call
// that started it, never as one of xbin Agent's own subagent_spawn calls,
// which stay open for as long as their sub-agents work.
func TestSubagentCallIsTheDoors(t *testing.T) {
	s := &Session{agent: &agentState{log: agent.NewLog(0, 0)}}
	m := &Manager{}
	call := func(id, name, title, task string) {
		s.agent.log.Append(agent.New(agent.EvToolCall, map[string]any{"id": id, "name": name, "title": title, "status": "in_progress", "rawInput": map[string]any{"task": task}}))
	}
	call("own", "subagent_spawn", "Sub-agent: icon", "draw it")
	if got := m.subToolCall(s, "draw it"); got != "" {
		t.Fatalf("its own sub-agent's card taken: %q", got)
	}
	call("door", "mcp:xbin:agent_spawn", "xbin: agent_spawn", "something else")
	call("own2", "subagent_spawn", "Sub-agent: tests", "draw it")
	if got := m.subToolCall(s, "draw it"); got != "door" {
		t.Fatalf("the door's call: %q", got)
	}
}
