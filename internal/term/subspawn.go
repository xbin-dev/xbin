package term

// subspawn.go — starting a sub-agent (D345, subagent.go): the parent's
// checks and limits, the harness, what it runs on (subsignin.go), the
// session itself — opened as the parent's own `bx agent run` would be
// (its terminal token the opener, the parent the ceiling: sessiontoken.go
// — never a wider network, no GPU it hasn't, the person's real home only
// where the parent has it, the restricted tier), on the parent's tile,
// directory and target deployment, in the harness's hands-off mode for
// xbin's sandbox (WorkMode, D312) — and its watcher (subwatch.go).

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// SubPrefs is a person's sub-agent preferences as a spawn reads them
// (agentprefs' Subagents, read by the tools at each call).
type SubPrefs struct {
	On      bool              // "Let xbin Agent start other coding agents"
	Harness string            // their default coding agent for sub-agents ("" the first usable)
	Use     map[string]string // per harness id: SubUseSignin ("my sign-in") or the workspace's models
	Hidden  map[string]bool   // coding agents they don't want offered: never the first usable
}

// SubSpawnReq is agent_spawn's request.
type SubSpawnReq struct {
	Harness, Task, Label string
	Prefs                SubPrefs
}

// maxSubTask bounds a child's task (its whole first prompt).
const maxSubTask = 64 << 10

// SubRefusal is a sub-agent call refused in one sentence for the model to
// read: a limit, a harness that can't start, a session that isn't one's
// child.
type SubRefusal string

func (e SubRefusal) Error() string { return string(e) }

// subParentOf is caller as a parent: a live agent session that is no
// sub-agent itself.
func (m *Manager) subParentOf(callerID string) (*Session, error) {
	s, st, err := m.agentOf(callerID)
	if err != nil {
		return nil, SubRefusal("this session is not a live agent session")
	}
	select {
	case <-st.done:
		return nil, SubRefusal("this session has ended")
	default:
	}
	if s.parentID() != "" {
		return nil, SubRefusal("a sub-agent can't start sub-agents of its own")
	}
	return s, nil
}

// SubSpawn starts a sub-agent of session callerID on req's task, and
// answers it as the parent reads it (starting). Its task goes in once its
// agent is up (followChild).
func (m *Manager) SubSpawn(callerID string, req SubSpawnReq) (SubView, error) {
	parent, err := m.subParentOf(callerID)
	if err != nil {
		return SubView{}, err
	}
	task := strings.TrimSpace(req.Task)
	switch {
	case task == "":
		return SubView{}, SubRefusal("task is empty: give the sub-agent its whole task — it knows nothing of this conversation")
	case len(task) > maxSubTask:
		return SubView{}, SubRefusal(fmt.Sprintf("task is %d bytes, over the %d a sub-agent's task may be: put the details in a file of the tile and name it", len(task), maxSubTask))
	}
	p, ok := m.sessionPrincipal(parent) // what this session's own `bx agent run` would open as
	if !ok {
		return SubView{}, SubRefusal("this session holds no tile API (it was opened code-only), and a sub-agent opens as the session's own bx agent run would: start xbin Agent with the tile API on")
	}
	subMu.Lock()
	pn := nodeOf(parent)
	if pn == nil {
		pn = &subNode{}
		parent.agent.sub = pn
	}
	working, open := pn.counts()
	switch {
	case working >= SubWorkingMax:
		subMu.Unlock()
		return SubView{}, SubRefusal(fmt.Sprintf("this session has %d sub-agents working, the most at once: wait for one to finish (agent_status waits for it), or stop one (agent_cancel)", working))
	case open >= SubLiveMax:
		subMu.Unlock()
		return SubView{}, SubRefusal(fmt.Sprintf("this session has %d sub-agents open, the most it may have: end one that is done with agent_cancel {\"id\": …, \"end\": true}", open))
	}
	pn.opening++ // counted from here: a second spawn meanwhile sees it
	subMu.Unlock()
	defer func() {
		subMu.Lock()
		pn.opening--
		pn.bump()
		subMu.Unlock()
	}()

	tile := m.tileOf(parent)
	prov, out, err := m.subHarness(parent, p, tile, req)
	if err != nil {
		return SubView{}, err
	}
	label := subLabel(req.Label, task)
	user := subUser(parent)
	so := &subOpen{parent: parent, label: label, task: clipRunes(plainLine(task), subCardTask), harness: prov.ID, hname: prov.Name, runsOn: out.Use, why: out.Why,
		plan: m.subSigninPlan(user, prov, out.Use, out.Why)}
	llm := sdkacp.UseConnector
	if out.Use == SubUseSignin {
		llm = sdkacp.UseOwn
	}
	info, _, err := m.OpenAgentWith(p, AgentOpen{Cwd: parent.Cwd, Tiles: parent.set().named(), Net: parent.Net, Provider: prov.ID, Mode: prov.WorkMode(), Name: label,
		Deployment: parent.target.Deployment, LLM: llm, sub: so})
	if err != nil {
		return SubView{}, SubRefusal(prov.Name + " didn't start as a sub-agent: " + err.Error())
	}
	m.mu.Lock()
	child := m.sessions[info.ID]
	m.mu.Unlock()
	if child == nil { // it ended as it started (what it was allowed changed meanwhile)
		return SubView{}, SubRefusal(prov.Name + " ended as it started: start it again")
	}
	call := m.subToolCall(parent, task)
	subMu.Lock()
	pn.adopt(child)
	c := nodeOf(child)
	c.toolCall = call
	v := c.view(child.ID)
	subMu.Unlock()
	parent.logEvent(m, v.cardEvent())
	m.subWatchers.Add(1)
	go func() {
		defer m.subWatchers.Add(-1)
		m.followChild(parent, child, task)
	}()
	return v, nil
}

// subUser is s's person as an account id ("" the root token's).
func subUser(s *Session) string {
	if s.homeKey == ownerHomeKey {
		return ""
	}
	return s.homeKey
}

// subHarness is the coding agent a child starts on, and what it runs on:
// the one asked for, else the person's choice for sub-agents, else the
// first of the catalog (xbin Agent itself last) that the tile allows and
// that can run for them here — never one they hid. A harness that can't
// start is refused with why.
func (m *Manager) subHarness(parent *Session, p auth.Principal, tile string, req SubSpawnReq) (agent.Provider, subSigninOut, error) {
	try := func(id string) (agent.Provider, subSigninOut, error) {
		prov, ok := agent.Lookup(id)
		if !ok {
			return prov, subSigninOut{}, SubRefusal(fmt.Sprintf("there is no coding agent %q here (harness: one of %s)", id, strings.Join(subHarnessIDs(), ", ")))
		}
		if err := m.harnessesAllowed(p, m.setOf(parent), id); err != nil {
			return prov, subSigninOut{}, SubRefusal(prov.Name + " can't start as a sub-agent here: " + err.Error())
		}
		out := decideSubSignin(m.subSigninFacts(parent, prov, req.Prefs.On, req.Prefs.Use[id]))
		if out.Use == SubRefused {
			return prov, out, SubRefusal(out.Why)
		}
		return prov, out, nil
	}
	if req.Harness != "" {
		return try(req.Harness)
	}
	if req.Prefs.Harness != "" {
		prov, out, err := try(req.Prefs.Harness)
		if err != nil {
			err = SubRefusal(err.Error() + " (it is the person's choice for sub-agents; name another harness to start that one)")
		}
		return prov, out, err
	}
	var first error
	for _, id := range subHarnessIDs() {
		if req.Prefs.Hidden[id] {
			continue
		}
		prov, out, err := try(id)
		if err == nil {
			return prov, out, nil
		}
		if first == nil {
			first = err
		}
	}
	if first == nil {
		first = SubRefusal("no coding agent is offered to the person here")
	}
	return agent.Provider{}, subSigninOut{}, SubRefusal("no coding agent can start as a sub-agent here: " + first.Error())
}

// subHarnessIDs is the catalog's order for the first usable harness: xbin
// Agent (the parent's own) last.
func subHarnessIDs() []string {
	var ids []string
	for _, p := range agent.Providers() {
		ids = append(ids, p.ID)
	}
	if i := slices.Index(ids, subParentProvider); i >= 0 {
		ids = append(append(ids[:i:i], ids[i+1:]...), subParentProvider)
	}
	return ids
}

// agentSpawnCall matches the door's agent_spawn in a call's name or title,
// as each agent writes it (mcp__xbin__agent_spawn, "xbin: agent_spawn") —
// never xbin Agent's own subagent_spawn, whose card is open for as long as
// its sub-agent works (D409).
var agentSpawnCall = regexp.MustCompile(`(^|[^a-z])agent_spawn\b`)

// subToolCall is the parent's tool call that asked for this spawn, as its
// log has it ("" when none can be told): its agent shows the call before
// it makes it — the latest call named agent_spawn that hasn't finished and
// no other child of the parent claims, the one whose arguments carry this
// task first. The parent's transcript draws that call as the child's card.
func (m *Manager) subToolCall(parent *Session, task string) string {
	st := parent.agent
	from := st.log.Last()
	if from > 400 {
		from -= 400
	} else {
		from = 0
	}
	evs, _ := st.log.Since(from)
	type call struct {
		named, open, task bool
	}
	calls, order := map[string]*call{}, []string{}
	for _, e := range evs {
		if e.Type != agent.EvToolCall && e.Type != agent.EvToolUpdate {
			continue
		}
		var d struct {
			ID, Name, Title, Status string
			RawInput                json.RawMessage
		}
		if json.Unmarshal(e.Data, &d) != nil || d.ID == "" {
			continue
		}
		c := calls[d.ID]
		if c == nil {
			c = &call{open: true}
			calls[d.ID] = c
			order = append(order, d.ID)
		}
		if agentSpawnCall.MatchString(strings.ToLower(d.Name + " " + d.Title)) {
			c.named = true
		}
		switch d.Status {
		case "completed", "failed", "cancelled":
			c.open = false
		}
		if len(d.RawInput) > 0 {
			var in struct{ Task string }
			if json.Unmarshal(d.RawInput, &in) == nil && strings.TrimSpace(in.Task) == task {
				c.task = true
			}
		}
	}
	subMu.Lock()
	taken := map[string]bool{}
	if pn := nodeOf(parent); pn != nil {
		for _, k := range pn.kids {
			if c := nodeOf(k); c != nil && c.toolCall != "" {
				taken[c.toolCall] = true
			}
		}
	}
	subMu.Unlock()
	best := ""
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		c := calls[id]
		if !c.named || !c.open || taken[id] {
			continue
		}
		if c.task {
			return id
		}
		if best == "" {
			best = id
		}
	}
	return best
}

// childOf is session id as caller's child: refused — the same words for
// every case — unless the session is one this caller started.
func (m *Manager) childOf(callerID, id string) (*Session, error) {
	parent, err := m.subParentOf(callerID)
	if err != nil {
		return nil, err
	}
	subMu.Lock()
	defer subMu.Unlock()
	if pn := nodeOf(parent); pn != nil {
		for _, k := range pn.kids {
			if k.ID == id && nodeOf(k) != nil && nodeOf(k).parent == parent {
				return k, nil
			}
		}
	}
	return nil, SubRefusal("no sub-agent " + clipRunes(id, 24) + " of this session (agent_status lists them)")
}
