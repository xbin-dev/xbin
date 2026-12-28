package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// An "always" answers every request waiting that the rule it records
// covers (Answer): by the matching and the answer a later request gets,
// oldest first, By "auto" with the rule; a mode switch, a request with no
// allow but one that raises the mode, and one the rule does not cover wait
// on.

var sweepOpts = []PermissionOption{{OptionID: "once", Kind: AllowOnce}, {OptionID: "always", Kind: AllowAlways}, {OptionID: "no", Kind: RejectOnce}}

func pids(rs []*Resolution) string {
	var s []string
	for _, r := range rs {
		s = append(s, r.PID+"="+r.OptionID+"@"+r.By)
	}
	return strings.Join(s, " ")
}

func pendingPIDs(p *Permissions) string {
	var s []string
	for _, pd := range p.List() {
		s = append(s, pd.PID)
	}
	return strings.Join(s, " ")
}

func TestAnswerSweepsWhatTheRuleCovers(t *testing.T) {
	p := NewPermissions()
	test := ToolCallRef{Kind: "execute", Title: "npm test"}
	file := func(tc ToolCallRef, opts []PermissionOption) {
		t.Helper()
		if _, auto := p.Request(tc, opts, nil); auto != nil {
			t.Fatalf("nothing is a rule yet: %+v", auto)
		}
	}
	file(test, sweepOpts)                                                                                                       // p1 covered
	file(ToolCallRef{Kind: "edit", Title: "Edit a.js"}, sweepOpts)                                                              // p2 another kind
	file(test, sweepOpts)                                                                                                       // p3 the one answered
	file(ToolCallRef{Kind: KindSwitchMode, Title: "npm test"}, sweepOpts)                                                       // p4 a mode switch: never
	file(test, []PermissionOption{{OptionID: "bypass", Kind: AllowAlways, Explicit: true}, {OptionID: "no", Kind: RejectOnce}}) // p5 only an allow that raises the mode
	file(test, []PermissionOption{{OptionID: "ok", Kind: AllowOnce}, {OptionID: "no", Kind: RejectOnce}})                       // p6 no "always": allowed once
	file(ToolCallRef{Kind: "execute", Title: "npm run build"}, sweepOpts)                                                       // p7 another title
	file(test, []PermissionOption{{OptionID: "no", Kind: RejectOnce}, {OptionID: "never", Kind: RejectAlways}})                 // p8 offers no allow at all

	// "once" records nothing: only p3
	if rs, err := p.Answer("p7", "once", "", "user:a"); err != nil || pids(rs) != "p7=once@user:a" {
		t.Fatalf("once: %s %v", pids(rs), err)
	}
	rs, err := p.Answer("p3", "always", "", "user:a")
	if err != nil {
		t.Fatal(err)
	}
	if got := pids(rs); got != "p3=always@user:a p1=always@auto p6=ok@auto" {
		t.Fatalf("the sweep: %s", got)
	}
	if rs[0].Rule != nil {
		t.Fatal("the person's own answer is theirs, not the rule's")
	}
	for _, r := range rs[1:] {
		if r.Rule == nil || *r.Rule != (Rule{Kind: "execute", Title: "npm test"}) {
			t.Fatalf("%s answered by the rule names it: %+v", r.PID, r.Rule)
		}
	}
	if got := pendingPIDs(p); got != "p2 p4 p5 p8" {
		t.Fatalf("still waiting: %s", got)
	}
	// the rule answers a later one the same way
	pd, auto := p.Request(test, sweepOpts, nil)
	if auto == nil || auto.OptionID != "always" || auto.By != "auto" || auto.Rule == nil || pd.PID != "p9" {
		t.Fatalf("a later request: %+v %+v", pd, auto)
	}
	// …and never with an option that raises the mode
	if _, auto := p.Request(test, []PermissionOption{{OptionID: "bypass", Kind: AllowAlways, Explicit: true}}, nil); auto != nil {
		t.Fatalf("a rule picked an option that raises the mode: %+v", auto)
	}
}

func TestAnswerSweepNeedsAnAlwaysOption(t *testing.T) {
	p := NewPermissions()
	only := []PermissionOption{{OptionID: "ok", Kind: AllowOnce}, {OptionID: "no", Kind: RejectOnce}}
	tc := ToolCallRef{Kind: "execute", Title: "ls"}
	p.Request(tc, only, nil)
	p.Request(tc, only, nil)
	// "always" asked of a request without one allows once and remembers nothing: nothing else is answered
	rs, err := p.Answer("p1", "", AllowAlways, "user:a")
	if err != nil || pids(rs) != "p1=ok@user:a" || len(p.Rules()) != 0 || pendingPIDs(p) != "p2" {
		t.Fatalf("%s %v rules=%v pending=%s", pids(rs), err, p.Rules(), pendingPIDs(p))
	}
	// a call with neither kind nor title is never scoped: its "always" sweeps nothing
	p.Request(ToolCallRef{ID: "x"}, sweepOpts, nil)
	p.Request(ToolCallRef{ID: "y"}, sweepOpts, nil)
	rs, _ = p.Answer("p3", "always", "", "user:a")
	if pids(rs) != "p3=always@user:a" || pendingPIDs(p) != "p2 p4" {
		t.Fatalf("an unscoped always: %s pending=%s", pids(rs), pendingPIDs(p))
	}
}

// A request a Client filed but has not shown its clients yet is not
// answered by the sweep — the answer would reach them before the request —
// but by show, right after the request's event.
func TestAnswerLeavesUnshownToShow(t *testing.T) {
	p := NewPermissions()
	tc := ToolCallRef{Kind: "execute", Title: "npm test"}
	p.Request(tc, sweepOpts, nil)                           // p1 shown
	p.file(tc, sweepOpts, json.RawMessage(`9`), false, nil) // p2 its event not out yet
	rs, _ := p.Answer("p1", "always", "", "user:a")
	if pids(rs) != "p1=always@user:a" || p.Count() != 1 || pendingPIDs(p) != "" {
		t.Fatalf("the sweep took an unshown request, or it is listed before its event: %s count=%d listed=%s", pids(rs), p.Count(), pendingPIDs(p))
	}
	res := p.show("p2")
	if res == nil || res.PID != "p2" || res.By != "auto" || res.Rule == nil || string(res.RPCID) != "9" || p.Count() != 0 {
		t.Fatalf("show: %+v pending=%s", res, pendingPIDs(p))
	}
	if p.show("p2") != nil {
		t.Fatal("shown twice")
	}
}

// A continued session (Restore, SetRules — what a later process holds):
// restored requests count as shown; restored rules answer what is filed
// next, and an "always" answered here sweeps restored requests.
func TestAnswerSweepAfterRestore(t *testing.T) {
	p := NewPermissions()
	tc := ToolCallRef{Kind: "execute", Title: "npm test"}
	p.Restore(Pending{PID: "p3", ToolCall: tc, Options: sweepOpts}, json.RawMessage(`"r3"`))
	p.Restore(Pending{PID: "p5", ToolCall: tc, Options: sweepOpts}, json.RawMessage(`"r5"`))
	p.Restore(Pending{PID: "p4", ToolCall: ToolCallRef{Kind: "edit", Title: "Edit a.js"}, Options: sweepOpts}, json.RawMessage(`"r4"`))
	p.SetRules([]Rule{{Kind: "edit", Title: "Edit b.js"}})
	if pd, auto := p.Request(ToolCallRef{Kind: "edit", Title: "Edit b.js"}, sweepOpts, nil); auto == nil || pd.PID != "p6" {
		t.Fatalf("a restored rule answers a new request: %+v %+v", pd, auto)
	}
	rs, err := p.Answer("p5", "always", "", "user:a")
	if err != nil || pids(rs) != "p5=always@user:a p3=always@auto" || string(rs[1].RPCID) != `"r3"` || pendingPIDs(p) != "p4" {
		t.Fatalf("after a restore: %s %v pending=%s", pids(rs), err, pendingPIDs(p))
	}
}

// The races: requests filed (file, then show — as a Client does) while
// a person's "always" sweeps, and another client answering the same
// requests at the same moment. Every request is answered exactly once —
// by the person, by the rule at filing, at show or in the sweep — and none
// the rule covers is left waiting. Run with -race -count=20.
func TestAnswerSweepRaces(t *testing.T) {
	for round := 0; round < 50; round++ {
		p := NewPermissions()
		tc := ToolCallRef{Kind: "execute", Title: "npm test"}
		other := ToolCallRef{Kind: "edit", Title: "Edit a.js"}
		for i := 0; i < 8; i++ { // waiting before the rule: p1..p8, every other one covered
			if i%2 == 0 {
				p.Request(tc, sweepOpts, nil)
			} else {
				p.Request(other, sweepOpts, nil)
			}
		}
		var mu sync.Mutex
		answered := map[string]int{}
		add := func(rs ...*Resolution) {
			mu.Lock()
			for _, r := range rs {
				if r != nil {
					answered[r.PID]++
				}
			}
			mu.Unlock()
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(4)
		go func() { // the person's "always" on p3
			defer wg.Done()
			<-start
			rs, err := p.Answer("p3", "always", "", "user:a")
			if err != nil {
				t.Errorf("the always: %v", err)
			}
			add(rs...)
		}()
		go func() { // another client answers p5 (covered) and p2 (not) in the same moment: first answer wins
			defer wg.Done()
			<-start
			for _, pid := range []string{"p5", "p2"} {
				if r, err := p.Resolve(pid, "once", "", "user:b"); err == nil {
					add(r)
				}
			}
		}()
		for g := 0; g < 2; g++ { // the agent files more meanwhile
			go func(g int) {
				defer wg.Done()
				<-start
				for i := 0; i < 6; i++ {
					runtime.Gosched()
					id := json.RawMessage(strconv.Quote(fmt.Sprintf("g%d-%d", g, i)))
					pd, auto, _ := p.file(tc, sweepOpts, id, false, nil)
					if auto != nil {
						add(auto)
						continue
					}
					add(p.show(pd.PID))
				}
			}(g)
		}
		close(start)
		wg.Wait()
		for pid, n := range answered {
			if n != 1 {
				t.Fatalf("round %d: %s answered %d times", round, pid, n)
			}
		}
		for _, pd := range p.List() {
			if pd.ToolCall.Title == "npm test" {
				t.Fatalf("round %d: %s waits though the rule covers it (answered: %v)", round, pd.PID, answered)
			}
			if answered[pd.PID] != 0 {
				t.Fatalf("round %d: %s both answered and waiting", round, pd.PID)
			}
		}
		if p.Count()+len(answered) != 8+12 {
			t.Fatalf("round %d: %d waiting + %d answered, want 20", round, p.Count(), len(answered))
		}
	}
}

// burst is an agent with four calls asking at once (as Claude's parallel
// tool calls do): every request is out before any answer, and the turn
// ends with each call's answer, in order.
func burst(f *fakeAgent, text string) {
	calls := []struct{ id, title, kind string }{{"c1", "npm test", "execute"}, {"c2", "Edit a.js", "edit"}, {"c3", "npm test", "execute"}, {"c4", "npm test", "execute"}}
	var waits []<-chan *Message
	for i, c := range calls {
		f.update(map[string]any{"sessionUpdate": UpToolCall, "toolCallId": c.id, "title": c.title, "kind": c.kind, "status": "pending"})
		id, _ := json.Marshal("burst-" + strconv.Itoa(i+1))
		params, _ := json.Marshal(RequestPermissionParams{SessionID: f.sid,
			ToolCall: ToolCallUpdate{ToolCallID: c.id, Title: strp(c.title), Kind: strp(c.kind)},
			Options:  []PermissionOption{{OptionID: "once", Name: "Once", Kind: "allow_once"}, {OptionID: "always", Name: "Always", Kind: "allow_always"}, {OptionID: "no", Name: "No", Kind: "reject_once"}}})
		waits = append(waits, f.conn.Expect(id))
		_ = f.conn.Send(&Message{ID: id, Method: MRequestPermission, Params: params})
	}
	var got []string
	for _, ch := range waits {
		var res RequestPermissionResult
		m := <-ch
		if m == nil || m.Error != nil || json.Unmarshal(m.Result, &res) != nil {
			got = append(got, "error")
			continue
		}
		got = append(got, res.Outcome.Outcome+":"+res.Outcome.OptionID)
	}
	f.update(map[string]any{"sessionUpdate": UpAgentChunk, "content": ContentBlock{Type: "text", Text: "burst " + strings.Join(got, " ")}, "messageId": "m1"})
	f.end("end_turn")
}

// On the wire: four requests out at once; the person's "always" on the
// third answers it and the first (the rule's), in that order, each logged
// with who answered and the rule; the second (another kind) and nothing
// else waits; the agent hears an answer for every request.
func TestAnswerSweepOnTheWire(t *testing.T) {
	c, _, perms, _ := rig(t, burst, "")
	defer c.Close()
	collect(t, c, func(e Event) bool { return e.Type == EvStatus && data(e)["status"] == StatusIdle })
	if err := c.Send(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	n := 0
	collect(t, c, func(e Event) bool {
		if e.Type == EvPermissionRequest {
			n++
		}
		return n == 4
	})
	rs, err := perms.Answer("p3", "always", "", "user:dev1")
	if err != nil || pids(rs) != "p3=always@user:dev1 p1=always@auto p4=always@auto" {
		t.Fatalf("answer: %s %v", pids(rs), err)
	}
	for _, r := range rs {
		if err := c.RespondPermission(r); err != nil {
			t.Fatal(err)
		}
	}
	var resolved []map[string]any
	collect(t, c, func(e Event) bool {
		if e.Type == EvPermissionResolved {
			resolved = append(resolved, data(e))
		}
		return len(resolved) == 3
	})
	if resolved[0]["pid"] != "p3" || resolved[0]["by"] != "user:dev1" || resolved[0]["rule"] != nil {
		t.Fatalf("the person's own: %v", resolved[0])
	}
	for i, pid := range []string{"p1", "p4"} {
		r := resolved[i+1]
		rule, _ := r["rule"].(map[string]any)
		if r["pid"] != pid || r["by"] != "auto" || rule["kind"] != "execute" || rule["title"] != "npm test" {
			t.Fatalf("answered by the rule, in order: %v", r)
		}
	}
	if pendingPIDs(perms) != "p2" {
		t.Fatalf("still waiting: %s", pendingPIDs(perms))
	}
	rs, _ = perms.Answer("p2", "no", "", "user:dev1")
	_ = c.RespondPermission(rs[0])
	es := collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd })
	var said string
	for _, e := range es {
		if e.Type == EvMessageDelta {
			said += fmt.Sprint(data(e)["text"])
		}
	}
	if !strings.Contains(said, "burst selected:always selected:no selected:always selected:always") {
		t.Fatalf("what the agent heard: %q", said)
	}
}

// …or for the words it names (rule "named", xbin Agent's in a session on
// several tiles): the rule answers what names the same, waiting or later, and
// nothing else — not another tile's edit, not a call whose title is those
// words but its kind isn't, and never a command, whatever it declares.
func TestAnswerSweepNamed(t *testing.T) {
	p := NewPermissions()
	in := func(tile string) map[string]any {
		return map[string]any{"rule": "named", "ruleTitle": "edits in " + tile}
	}
	file := func(tc ToolCallRef, meta map[string]any) *Resolution {
		_, auto, _ := p.file(tc, sweepOpts, nil, true, meta)
		return auto
	}
	file(ToolCallRef{Kind: "edit", Title: "Write a"}, in("apps/shop"))           // p1 answered
	file(ToolCallRef{Kind: "edit", Title: "Edit b"}, in("apps/shop"))            // p2 covered
	file(ToolCallRef{Kind: "edit", Title: "Write a"}, in("apps/orders"))         // p3 another tile's, with the same title
	file(ToolCallRef{Kind: "edit", Title: "Write c"}, nil)                       // p4 names nothing
	file(ToolCallRef{Kind: "delete", Title: "Delete a"}, in("apps/shop"))        // p5 another kind
	file(ToolCallRef{Kind: "execute", Title: "git commit"}, in("apps/shop"))     // p6 a command
	file(ToolCallRef{Kind: "edit", Title: "x"}, map[string]any{"rule": "named"}) // p7 no words
	rs, err := p.Answer("p1", "always", "", "user:a")
	if err != nil {
		t.Fatal(err)
	}
	if got := pids(rs); got != "p1=always@user:a p2=always@auto" {
		t.Fatalf("the sweep of a named always: %s", got)
	}
	if r := rs[1].Rule; r == nil || *r != (Rule{Kind: "edit", Title: "edits in apps/shop"}) {
		t.Fatalf("the rule: %+v", r)
	}
	if file(ToolCallRef{Kind: "edit", Title: "Write late"}, in("apps/shop")) == nil {
		t.Fatal("a later edit in that tile is asked about")
	}
	if file(ToolCallRef{Kind: "edit", Title: "Write late"}, in("apps/orders")) != nil {
		t.Fatal("a later edit in another tile isn't")
	}
	for _, c := range []struct {
		tc   ToolCallRef
		meta map[string]any
		want Rule
	}{
		{ToolCallRef{Kind: "execute", Title: "ls"}, in("apps/shop"), Rule{Kind: "execute", Title: "ls"}},
		{ToolCallRef{Kind: "edit", Title: "x"}, map[string]any{"rule": "named"}, Rule{Kind: "edit", Title: "x"}},
	} {
		if got := RuleFor(c.tc, c.meta); got != c.want {
			t.Errorf("%+v %v: %+v", c.tc, c.meta, got)
		}
	}
}

// A request may declare its "always" kind-wide (_meta.permission.rule
// "kind") for a change to files — edit, delete, move — and then the rule is
// the kind alone: it answers every edit waiting beside it and every later
// one, and names no title. A command never: declared or not, its rule is its
// kind and its own words, and a different command waits.
func TestAnswerSweepKindWide(t *testing.T) {
	p := NewPermissions()
	wide := map[string]any{"rule": "kind"}
	file := func(tc ToolCallRef, meta map[string]any) {
		t.Helper()
		if _, auto, _ := p.file(tc, sweepOpts, nil, true, meta); auto != nil {
			t.Fatalf("nothing is a rule yet: %+v", auto)
		}
	}
	file(ToolCallRef{Kind: "edit", Title: "Write a.txt"}, wide)    // p1 answered
	file(ToolCallRef{Kind: "edit", Title: "Edit b.txt"}, wide)     // p2 covered
	file(ToolCallRef{Kind: "execute", Title: "./x.sh"}, wide)      // p3 a command: its words only, whatever it declares
	file(ToolCallRef{Kind: "execute", Title: "git commit"}, wide)  // p4
	file(ToolCallRef{Kind: "edit", Title: "Write c.txt"}, nil)     // p5 an edit that declared nothing: the kind-wide rule covers it
	file(ToolCallRef{Kind: "delete", Title: "Delete d.txt"}, wide) // p6 another kind
	rs, err := p.Answer("p1", "always", "", "user:a")
	if err != nil {
		t.Fatal(err)
	}
	if got := pids(rs); got != "p1=always@user:a p2=always@auto p5=always@auto" {
		t.Fatalf("the sweep of a kind-wide always: %s", got)
	}
	if r := rs[1].Rule; r == nil || *r != (Rule{Kind: "edit"}) {
		t.Fatalf("the rule names no title: %+v", r)
	}
	rs, err = p.Answer("p3", "always", "", "user:a")
	if err != nil || pids(rs) != "p3=always@user:a" {
		t.Fatalf("an always on a command answers no other command: %s %v", pids(rs), err)
	}
	if got := pendingPIDs(p); got != "p4 p6" {
		t.Fatalf("still waiting: %s", got)
	}
	if got := p.Rules(); len(got) != 2 || got[0] != (Rule{Kind: "edit"}) || got[1] != (Rule{Kind: "execute", Title: "./x.sh"}) {
		t.Fatalf("the session's rules: %+v", got)
	}
	for _, c := range []struct {
		tc   ToolCallRef
		meta map[string]any
		want Rule
	}{
		{ToolCallRef{Kind: "move", Title: "Move a"}, wide, Rule{Kind: "move"}},
		{ToolCallRef{Kind: "edit", Title: "Write a"}, map[string]any{"rule": "title"}, Rule{Kind: "edit", Title: "Write a"}},
		{ToolCallRef{Kind: "fetch", Title: "Fetch x"}, wide, Rule{Kind: "fetch", Title: "Fetch x"}},
		{ToolCallRef{Kind: "other", Title: "mcp: send"}, wide, Rule{Kind: "other", Title: "mcp: send"}},
		{ToolCallRef{Title: "anything"}, wide, Rule{Title: "anything"}},
	} {
		if got := RuleFor(c.tc, c.meta); got != c.want {
			t.Errorf("RuleFor(%+v, %v) = %+v, want %+v", c.tc, c.meta, got, c.want)
		}
	}
}
