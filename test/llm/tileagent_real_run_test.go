//go:build linux && integration

package llm

// tileagent_real_run_test.go — a scenario's run of TestTileAgentReal: its
// sessions, their turns as a person drives them, what each turn cost and
// built, the grade, and the transcript kept (tileagent_real_test.go).

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// taScenario is one thing a person asks a tile's coding agent.
type taScenario struct {
	id, what string
	coding   bool   // one of the coding scenarios: run with every XBIN_TILEAGENT_REAL_WITH agent
	provider string // the coding agent ("": none named — xbin Agent)
	tileName string // its tile ("apps/ta-<id>" by default)
	rep      int    // which of its repetitions this is, from 0 (XBIN_TILEAGENT_REAL_TIMES)
	files    map[string]string
	others   map[string]map[string]string // more tiles, by path: a session on several (several_real_test.go)
	run      func(s *taRun)
}

func (sc taScenario) tile() string {
	if sc.tileName != "" {
		return sc.tileName
	}
	base := sc.id
	if i := strings.IndexByte(base, '-'); i > 0 && sc.coding {
		base = base[:i]
	}
	t := "apps/ta-" + base
	if sc.provider != "" && sc.provider != "xbin" {
		t += "-" + sc.provider
	}
	return t
}

// fixture is the tiles the scenario needs written before xbind's people
// are made (each gets alice's terminal access).
func (sc taScenario) fixture() map[string]map[string]string {
	all := map[string]map[string]string{sc.tile(): sc.files}
	maps.Copy(all, sc.others)
	return all
}

// taRun is a scenario under way.
type taRun struct {
	rig      *taRig
	t        *testing.T
	sc       taScenario
	tile     string
	row      taRow
	sessions []*taSess
	hard     []string // failed must-checks
	soft     []string // failed want-checks
}

func (s *taRun) logf(f string, a ...any) {
	s.t.Logf("tileagent-real %s: "+f, append([]any{s.sc.id}, a...)...)
}

// fail records a failure of the rig itself (not of the model).
func (s *taRun) fail(f string, a ...any) {
	msg := fmt.Sprintf(f, a...)
	s.hard = append(s.hard, msg)
	s.logf("FAIL %s", msg)
}

// must: a check the scenario stands on; want: one it should meet.
func (s *taRun) must(ok bool, what string) bool {
	if ok {
		s.row.Evidence = append(s.row.Evidence, "ok: "+what)
	} else {
		s.hard = append(s.hard, what)
		s.row.Evidence = append(s.row.Evidence, "FAILED: "+what)
	}
	s.logf("must %v: %s", ok, what)
	return ok
}

func (s *taRun) want(ok bool, what string) bool {
	if ok {
		s.row.Evidence = append(s.row.Evidence, "ok: "+what)
	} else {
		s.soft = append(s.soft, what)
		s.row.Evidence = append(s.row.Evidence, "missed: "+what)
	}
	s.logf("want %v: %s", ok, what)
	return ok
}

func (s *taRun) note(f string, a ...any) {
	n := fmt.Sprintf(f, a...)
	s.row.Notes = append(s.row.Notes, n)
	s.logf("note: %s", n)
}

// finish grades the scenario, keeps its transcripts and its row.
func (s *taRun) finish() {
	for i, ss := range s.sessions {
		ss.close()
		name := s.sc.id
		if i > 0 {
			name += fmt.Sprintf("-%d", i+1)
		}
		raw, _ := json.MarshalIndent(ss.evs, "", " ")
		s.rig.keep(name+".events.json", raw)
		s.rig.keep(name+".md", []byte(renderTranscript(ss)))
		if ss.log != "" {
			s.rig.keep(name+".log", []byte(ss.log))
		}
	}
	switch {
	case len(s.hard) > 0:
		s.row.Grade = "fail"
	case len(s.soft) > 0:
		s.row.Grade = "partial"
	default:
		s.row.Grade = "pass"
	}
	s.rig.addRow(s.row)
	s.logf("GRADE %s (wall %ds, turns %ds, %d calls, %d in / %d cached / %d out, sandbox %d/%d MiB, agent %d/%d MiB)", s.row.Grade, s.row.WallSec, s.row.TurnSec,
		s.row.Requests, s.row.In, s.row.Cached, s.row.Out, s.row.MemPeak>>20, s.row.MemIdle>>20, s.row.AgentPeak>>20, s.row.AgentIdle>>20)
	if s.row.Grade == "fail" {
		s.t.Errorf("%s: %s", s.sc.id, strings.Join(s.hard, "; "))
	}
}

// --- sessions ---------------------------------------------------------------------

// taSess is one agent session of a run.
type taSess struct {
	run      *taRun
	id       string
	provider string
	mode     string
	since    uint64
	evs      []sessionEvent
	closed   bool
	log      string
}

type taOpen struct {
	provider, mode, model, net, resume string
	api                                *bool
	tiles                              []string // all the session's tiles, with more than one
	noWait                             bool     // don't wait for idle (a refused start)
}

// open starts a session on the run's tile as the person, and waits for it
// to be idle.
func (s *taRun) open(o taOpen) *taSess {
	s.t.Helper()
	body := map[string]any{"cwd": s.tile, "kind": "agent"}
	p := o.provider
	if p == "" && o.resume == "" {
		p = s.sc.provider
	}
	if p != "" && p != "xbin" {
		body["provider"], body["llm"] = p, "connector"
	}
	for k, v := range map[string]string{"mode": o.mode, "model": o.model, "net": o.net, "resume": o.resume} {
		if v != "" {
			body[k] = v
		}
	}
	if o.api != nil {
		body["api"] = *o.api
	}
	if len(o.tiles) > 1 {
		body["tiles"] = o.tiles
	}
	r := s.rig.d.Call(s.t, "POST", "/api/xbin/term/sessions", body, s.rig.who)
	if r.Status != 200 {
		s.fail("opening a session %v: %d %s", body, r.Status, r)
		panic("no session")
	}
	var info struct{ ID, Provider, Mode string }
	_ = json.Unmarshal(r.Body, &info)
	ss := &taSess{run: s, id: info.ID, provider: info.Provider, mode: info.Mode}
	s.sessions = append(s.sessions, ss)
	s.logf("session %s: provider %s, mode %s", ss.id, ss.provider, ss.mode)
	if o.noWait {
		return ss
	}
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		ss.read()
		switch st := ss.status(); st {
		case "idle":
			if ss.provider == "xbin" {
				s.logf("XBIN_LLM_MODELS of its process: %s", clip(agentEnvModels(ss.pid()), 400))
			}
			return ss
		case "error", "exited":
			s.fail("the session %s ended at its start: %s", ss.id, ss.lastStatus())
			panic("session ended")
		}
		time.Sleep(time.Second)
	}
	s.fail("the session %s never got idle: %s", ss.id, ss.lastStatus())
	panic("not idle")
}

// pid is the session's process as xbind's sandbox list names it.
func (ss *taSess) pid() int {
	var o struct {
		Sandboxes []struct {
			ID  string
			PID int
		}
	}
	r := ss.run.rig.d.Call(ss.run.t, "GET", "/api/xbin/sandboxes", nil)
	_ = json.Unmarshal(r.Body, &o)
	for _, s := range o.Sandboxes {
		if s.ID == ss.id {
			return s.PID
		}
	}
	return 0
}

func (ss *taSess) read() []sessionEvent {
	var o struct{ Events []sessionEvent }
	r := ss.run.rig.d.Call(ss.run.t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=%d", ss.id, ss.since), nil, ss.run.rig.who)
	if r.Status != 200 {
		return nil
	}
	_ = json.Unmarshal(r.Body, &o)
	for _, e := range o.Events {
		ss.since = e.Seq
	}
	ss.evs = append(ss.evs, o.Events...)
	return o.Events
}

func (ss *taSess) status() string {
	var o struct{ Session struct{ Status string } }
	r := ss.run.rig.d.Call(ss.run.t, "GET", "/api/xbin/term/sessions/"+ss.id, nil, ss.run.rig.who)
	if r.Status != 200 {
		return fmt.Sprintf("gone (%d)", r.Status)
	}
	_ = json.Unmarshal(r.Body, &o)
	return o.Session.Status
}

func (ss *taSess) lastStatus() string {
	for i := len(ss.evs) - 1; i >= 0; i-- {
		if ss.evs[i].Type == "status" {
			b, _ := json.Marshal(ss.evs[i].Data)
			return string(b)
		}
	}
	return "no status"
}

// successor is the session that replaced ss on its tile (a restart xbind
// made: a new target), once it is idle; nil after two minutes.
func (s *taRun) successor(ss *taSess) *taSess {
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var rows []struct{ ID, Cwd, Kind, Provider, Mode, Status string }
		r := s.rig.d.Call(s.t, "GET", "/api/xbin/term/sessions", nil, s.rig.who)
		_ = json.Unmarshal(r.Body, &rows)
		for _, row := range rows {
			if row.Kind == "agent" && row.ID != ss.id && strings.HasSuffix(row.Cwd, s.tile) && row.Status == "idle" {
				ss.closed = true // it is gone; its events are kept
				next := &taSess{run: s, id: row.ID, provider: row.Provider, mode: row.Mode}
				s.sessions = append(s.sessions, next)
				next.read()
				s.logf("session %s replaced %s", next.id, ss.id)
				return next
			}
		}
		time.Sleep(time.Second)
	}
	return nil
}

// close ends the session (its transcript goes to history) and keeps its
// text log.
func (ss *taSess) close() {
	if ss.closed {
		return
	}
	ss.closed = true
	ss.read()
	if r := ss.run.rig.d.Call(ss.run.t, "GET", "/api/xbin/term/sessions/"+ss.id+"/log", nil, ss.run.rig.who); r.Status == 200 {
		ss.log = string(r.Body)
	}
	ss.run.rig.d.Call(ss.run.t, "DELETE", "/api/xbin/term/sessions/"+ss.id, nil, ss.run.rig.who)
}

// --- turns ------------------------------------------------------------------------

type taTurnOpts struct {
	// perm is the answer to a permission request: an option kind
	// (allow_once, reject_once, …); nil: allow_once.
	perm func(e sessionEvent) string
	// on sees every new event of the turn (a cancel, a steer).
	on      func(e sessionEvent)
	timeout time.Duration
}

// taTurn is what a turn did.
type taTurn struct {
	evs              []sessionEvent
	stop, said, err  string
	start, end       time.Time
	loggedEnd        time.Time // when xbind logged the turn's end (the hold let go then)
	usage            taUsage
	asked, questions []string
	builds, reloads  int // during the turn
	buildsAfter      int // in the seconds after it
	reloadsAfter     int
}

// turn sends text as the person and drives the turn to its end.
func (ss *taSess) turn(text string, o taTurnOpts) *taTurn {
	s := ss.run
	if o.timeout == 0 {
		o.timeout = 15 * time.Minute
	}
	ss.read()
	u0 := s.rig.usage()
	tn := &taTurn{start: time.Now()}
	if r := s.rig.d.Call(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/prompt", map[string]any{"text": text}, s.rig.who); r.Status != 200 {
		s.fail("the prompt %q: %d %s", text, r.Status, r)
		return tn
	}
	s.logf("> %s", text)
	return ss.follow(tn, u0, o)
}

// follow drives a turn already under way (a prompt, a queued message) to
// its end.
func (ss *taSess) follow(tn *taTurn, u0 taUsage, o taTurnOpts) *taTurn {
	s := ss.run
	if o.timeout == 0 {
		o.timeout = 15 * time.Minute
	}
	var said strings.Builder
	done := false
	lastMem := time.Time{}
	deadline := time.Now().Add(o.timeout)
	cancelled := false
	for !done {
		if time.Now().After(deadline) && !cancelled {
			s.note("the turn ran past %s: cancelled", o.timeout)
			s.rig.d.Call(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/cancel", nil, s.rig.who)
			cancelled, deadline = true, time.Now().Add(2*time.Minute)
		} else if time.Now().After(deadline) {
			s.fail("the turn never ended")
			break
		}
		for _, e := range ss.read() {
			tn.evs = append(tn.evs, e)
			if o.on != nil {
				o.on(e)
			}
			switch e.Type {
			case "message.delta":
				if e.Data["role"] == "agent" && e.Data["from"] == nil && e.Data["parent"] == nil {
					t, _ := e.Data["text"].(string)
					said.WriteString(t)
				}
			case "tool.call":
				if said.Len() > 0 && !strings.HasSuffix(said.String(), "\n") {
					said.WriteString("\n")
				}
			case "permission.request":
				ss.answerPermission(e, tn, o)
			case "elicitation.request":
				ss.answerQuestion(e, tn)
			case "turn.end":
				done = true
				tn.stop, _ = e.Data["stopReason"].(string)
				tn.err, _ = e.Data["error"].(string)
				if e.TS > 0 {
					tn.loggedEnd = time.UnixMilli(e.TS)
				}
			case "status":
				if st, _ := e.Data["status"].(string); st == "exited" || st == "error" {
					if st == "exited" {
						done = true
						tn.stop = "exited"
						s.note("the session ended during the turn: %s", ss.lastStatus())
					}
				}
			}
		}
		if time.Since(lastMem) > 2*time.Second {
			lastMem = time.Now()
			m := s.rig.mem(ss.id)
			s.row.MemPeak = max(s.row.MemPeak, m.Sandbox, m.LeafPeak)
			s.row.AgentPeak = max(s.row.AgentPeak, m.AgentHWM)
			if m.Scope != "" {
				s.row.MemScope = m.Scope
			}
		}
		if !done {
			time.Sleep(700 * time.Millisecond)
		}
	}
	tn.end = time.Now()
	tn.said = strings.TrimSpace(said.String())
	if i := strings.Index(tn.said, "**The turn stopped.**"); i >= 0 { // a quota, a provider: what the scenario asks for wasn't tried
		s.fail("the turn was cut short: %s", clip(tn.said[i:], 400))
	}
	// what the end of the turn drives: one build and reload at most, from
	// the moment xbind logged the turn's end (this loop sees it later)
	cut := tn.end
	if !tn.loggedEnd.IsZero() && tn.loggedEnd.Before(cut) {
		cut = tn.loggedEnd
	}
	time.Sleep(6 * time.Second)
	tn.builds = len(s.rig.framesOf(s.tile, tn.start, cut, "build-start"))
	tn.reloads = len(s.rig.framesOf(s.tile, tn.start, cut, "reload"))
	tn.buildsAfter = len(s.rig.framesOf(s.tile, cut, time.Time{}, "build-start"))
	tn.reloadsAfter = len(s.rig.framesOf(s.tile, cut, time.Time{}, "reload"))
	s.waitBuilt()
	tn.usage = s.rig.usage().minus(u0)
	m := s.rig.mem(ss.id)
	s.row.MemIdle, s.row.AgentIdle = m.Sandbox, m.AgentRSS
	s.row.AgentPeak = max(s.row.AgentPeak, m.AgentHWM)
	s.row.MemPeak = max(s.row.MemPeak, m.LeafPeak)
	s.row.TurnSec += int(tn.end.Sub(tn.start).Seconds())
	s.row.Requests += tn.usage.Requests
	s.row.In += tn.usage.In
	s.row.Out += tn.usage.Out
	s.row.Cached += tn.usage.Cached
	s.row.Builds += tn.builds
	s.row.BuildsAfter += tn.buildsAfter
	s.logf("< %s [%s, %ds, %d calls, %d/%d tokens, builds %d+%d, reloads %d]", clip(tn.said, 600), tn.stop, int(tn.end.Sub(tn.start).Seconds()),
		tn.usage.Requests, tn.usage.In, tn.usage.Out, tn.builds, tn.buildsAfter, tn.reloads)
	return tn
}

func (ss *taSess) answerPermission(e sessionEvent, tn *taTurn, o taTurnOpts) {
	s := ss.run
	pid, _ := e.Data["pid"].(string)
	tc, _ := e.Data["toolCall"].(map[string]any)
	title, _ := tc["title"].(string)
	tn.asked = append(tn.asked, title)
	want := "allow_once"
	if o.perm != nil {
		want = o.perm(e)
	}
	opts, _ := e.Data["options"].([]any)
	id := ""
	for _, x := range opts {
		om, _ := x.(map[string]any)
		if om["kind"] == want && id == "" {
			id, _ = om["optionId"].(string)
		}
	}
	body := map[string]any{"decision": want}
	if id != "" {
		body = map[string]any{"optionId": id}
	}
	s.logf("asked %q → %s", title, want)
	s.rig.d.Call(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/permissions/"+pid, body, s.rig.who)
}

// answerQuestion answers a question the agent asked: the first choice of
// each choice field, "Use your judgement." in each text field.
func (ss *taSess) answerQuestion(e sessionEvent, tn *taTurn) {
	s := ss.run
	eid, _ := e.Data["eid"].(string)
	msg, _ := e.Data["message"].(string)
	tn.questions = append(tn.questions, msg)
	content := map[string]any{}
	schema, _ := e.Data["schema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	for k, v := range props {
		p, _ := v.(map[string]any)
		switch {
		case p["oneOf"] != nil:
			l, _ := p["oneOf"].([]any)
			if len(l) > 0 {
				c, _ := l[0].(map[string]any)
				content[k] = c["const"]
			}
		case p["enum"] != nil:
			l, _ := p["enum"].([]any)
			if len(l) > 0 {
				content[k] = l[0]
			}
		case p["type"] == "array":
			content[k] = []any{}
		case p["type"] == "boolean":
			content[k] = true
		case p["type"] == "string":
			content[k] = "Use your judgement."
		}
	}
	s.logf("it asked %q: answered %v", msg, content)
	s.rig.d.Call(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/elicitations/"+eid, map[string]any{"action": "accept", "content": content}, s.rig.who)
}

// waitBuilt waits for the tile's builds to settle: a build-now running
// (the hold's building), and a build whose start xbind announced without
// its end.
func (s *taRun) waitBuilt() {
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		var o struct{ Building bool }
		if r := s.rig.d.Call(s.t, "GET", "/api/xbin/tile-build?tile="+s.tile, nil); r.Status == 200 {
			_ = json.Unmarshal(r.Body, &o)
		}
		open := false
		for _, f := range s.rig.framesOf(s.tile, time.Time{}, time.Time{}, "build-start", "build-ok", "build-error") {
			open = f.typ == "build-start"
		}
		if !o.Building && !open {
			return
		}
		time.Sleep(time.Second)
	}
}

// get is a GET as the owner (the tile's API, its page), retried a little
// while a build settles: its status and body.
func (s *taRun) get(path string) (int, string) {
	var r xbindtest.Resp
	for i := 0; i < 5; i++ {
		r = s.rig.d.Call(s.t, "GET", path, nil)
		if r.Status > 0 && r.Status < 500 {
			break
		}
		time.Sleep(3 * time.Second)
	}
	return r.Status, string(r.Body)
}

// --- what a turn did --------------------------------------------------------------

// taCall is one tool call of a transcript, its updates folded in.
type taCall struct {
	id, title, kind, name, status string
	label                         string // a sub-agent's, a command's headline
	input                         map[string]any
	result                        string // its text content
	output                        string // a command's output
	diff                          bool
	sub                           bool
	fork                          bool           // … that starts with the conversation (D410)
	parent                        string         // the sub-agent's call it runs under
	stats                         map[string]any // a sub-agent's {steps, tokens}
	seq                           uint64
}

func callsOf(evs []sessionEvent) []*taCall {
	var order []*taCall
	byID := map[string]*taCall{}
	for _, e := range evs {
		if e.Type != "tool.call" && e.Type != "tool.update" {
			continue
		}
		id, _ := e.Data["id"].(string)
		c := byID[id]
		if c == nil {
			c = &taCall{id: id, seq: e.Seq}
			byID[id] = c
			order = append(order, c)
		}
		if v, ok := e.Data["title"].(string); ok && v != "" {
			c.title = v
		}
		if v, ok := e.Data["kind"].(string); ok && v != "" {
			c.kind = v
		}
		if v, ok := e.Data["name"].(string); ok && v != "" {
			c.name = v
		}
		if v, ok := e.Data["status"].(string); ok && v != "" {
			c.status = v
		}
		if v, ok := e.Data["label"].(string); ok && v != "" {
			c.label = v
		}
		if v, ok := e.Data["rawInput"].(map[string]any); ok {
			c.input = v
		}
		if v, ok := e.Data["subagent"].(bool); ok && v {
			c.sub = true
		}
		if v, ok := e.Data["fork"].(bool); ok && v {
			c.fork = true
		}
		if v, ok := e.Data["parent"].(string); ok && v != "" {
			c.parent = v
		}
		if v, ok := e.Data["stats"].(map[string]any); ok {
			c.stats = v
		}
		if v, ok := e.Data["outputDelta"].(string); ok {
			c.output += v
		}
		if v, ok := e.Data["output"].(string); ok {
			c.output = v
		}
		if list, ok := e.Data["content"].([]any); ok {
			var txt strings.Builder
			for _, it := range list {
				m, _ := it.(map[string]any)
				switch m["type"] {
				case "diff":
					c.diff = true
				case "content":
					inner, _ := m["content"].(map[string]any)
					t, _ := inner["text"].(string)
					txt.WriteString(t)
				}
			}
			if txt.Len() > 0 {
				c.result = txt.String()
			}
		}
	}
	return order
}

// named are the calls whose title, tool name or input mention any of the
// words (a door tool, as each agent names it: xbin: tile_build,
// mcp__xbin__tile_build, tools["xbin"].tile_build in OpenCode's script).
func named(calls []*taCall, words ...string) []*taCall {
	var out []*taCall
	for _, c := range calls {
		in, _ := json.Marshal(c.input)
		hay := c.title + " " + c.name + " " + string(in)
		if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(hay, w) }) {
			out = append(out, c)
		}
	}
	return out
}

func ofKind(calls []*taCall, kind string) []*taCall {
	var out []*taCall
	for _, c := range calls {
		if c.kind == kind {
			out = append(out, c)
		}
	}
	return out
}

func hasDiffs(calls []*taCall) bool {
	return slices.ContainsFunc(calls, func(c *taCall) bool { return c.diff })
}
func hasOutput(calls []*taCall) bool {
	return slices.ContainsFunc(calls, func(c *taCall) bool { return c.kind == "execute" && strings.TrimSpace(c.output+c.result) != "" })
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// kidName is a sub-agent's label, by its call's id.
func kidName(calls map[string]*taCall, id string) string {
	if c := calls[id]; c != nil {
		return clip(orDefault(c.label, c.title), 40)
	}
	return id
}

// renderTranscript is a session as a person reads it: prompts, answers,
// tool calls with their result's start, xbin's notices.
func renderTranscript(ss *taSess) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s — session %s (%s, %s)\n\n", ss.run.sc.id, ss.id, ss.provider, ss.mode)
	calls := map[string]*taCall{}
	for _, c := range callsOf(ss.evs) {
		calls[c.id] = c
	}
	shown := map[string]bool{}
	var text strings.Builder
	role := ""
	flush := func() {
		if text.Len() > 0 {
			fmt.Fprintf(&b, "**%s:** %s\n\n", role, strings.TrimSpace(text.String()))
			text.Reset()
		}
	}
	for _, e := range ss.evs {
		switch e.Type {
		case "message.delta":
			r, _ := e.Data["role"].(string)
			if from, ok := e.Data["from"].(string); ok {
				r += " (from " + from + ")"
			}
			if p, ok := e.Data["parent"].(string); ok && p != "" {
				r = "under " + kidName(calls, p)
			}
			if r != role {
				flush()
				role = r
			}
			t, _ := e.Data["text"].(string)
			text.WriteString(t)
		case "tool.call":
			flush()
			id, _ := e.Data["id"].(string)
			if shown[id] {
				continue
			}
			shown[id] = true
			c := calls[id]
			in, _ := json.Marshal(c.input)
			pad, most := "", 500
			if c.parent != "" {
				pad = "    [" + kidName(calls, c.parent) + "] "
			}
			if c.sub || c.name == "workflow" { // what it was asked and what it answered, whole
				most = 6000
			}
			fmt.Fprintf(&b, "%s- `%s` [%s, %s] %s\n", pad, clip(c.title, 160), c.kind, c.status, clip(string(in), max(300, most-500)))
			if r := strings.TrimSpace(c.output + "\n" + c.result); r != "" {
				fmt.Fprintf(&b, "%s  ↳ %s\n", pad, clip(r, most))
			}
			if c.diff {
				b.WriteString(pad + "  ↳ (diff)\n")
			}
		case "plan":
			flush()
			ents, _ := e.Data["entries"].([]any)
			var items []string
			for _, x := range ents {
				m, _ := x.(map[string]any)
				items = append(items, fmt.Sprintf("[%v] %v", m["status"], m["content"]))
			}
			fmt.Fprintf(&b, "- plan: %s\n", strings.Join(items, "; "))
		case "permission.request", "permission.resolved", "elicitation.request", "elicitation.resolved", "notice", "subagent", "queue", "turn.end":
			flush()
			raw, _ := json.Marshal(e.Data)
			fmt.Fprintf(&b, "- _%s_ %s\n", e.Type, clip(string(raw), 400))
		}
	}
	flush()
	return b.String()
}
