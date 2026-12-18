package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// The provider's prompt cache, held by a number. Within a turn, each
// model request should start with the whole of the one before it but for
// what changes on every call: then a provider reads all of that from its
// cache. Read part by part from each request's recipe (trace_recipe.go),
// on both wires, in the two orders providers read a request in: the
// tools' definitions, then the messages (the cache ledger's); and the
// system prompt, then the tools, then the conversation (a chat template
// that writes the tools into the system prompt — DeepSeek's, as the first
// real conversation's cached counts showed).

// cachePart is one part of a request as a provider reads it.
type cachePart struct {
	kind string
	b    []byte
}

// providerParts is req's parts in a provider's order: the tools'
// definitions, then the messages' parts as the body has them — or, with
// sysFirst, the system prompt's parts before the tools'.
func providerParts(t *testing.T, codec wireCodec, req LLMRequest, sysFirst bool) []cachePart {
	t.Helper()
	tb, err := codec.build(req)
	if err != nil {
		t.Fatal(err)
	}
	var sys, tools, rest []cachePart
	for _, e := range tb.ents {
		if !e.isPart {
			continue
		}
		p := cachePart{e.info.kind, tb.b[e.off : e.off+e.n]}
		switch {
		case p.kind == "tool.def":
			tools = append(tools, p)
		case sysFirst && len(rest) == 0 && !strings.HasPrefix(p.kind, "msg.") && !strings.HasPrefix(p.kind, "attach.") && !strings.HasPrefix(p.kind, "reasoning."):
			sys = append(sys, p) // the system message's sections: what comes before the first message's
		default:
			rest = append(rest, p)
		}
	}
	return append(append(sys, tools...), rest...)
}

// cacheStep is one call of a turn against the call before it.
type cacheStep struct {
	n       int      // the call (2…)
	common  int      // bytes of it that are an unchanged prefix of the call before
	total   int      // its bytes (its parts')
	lost    int      // bytes the call before sent past that prefix
	after   []string // the kinds of the call before's parts past that prefix
	firstAt string   // the kind of the call before's first part past it
}

func (s cacheStep) share() float64 { return float64(s.common) / float64(s.total) }

func partBytes(ps []cachePart) int {
	n := 0
	for _, p := range ps {
		n += len(p.b)
	}
	return n
}

// cacheSteps measures each call of calls against the one before it.
func cacheSteps(t *testing.T, codec wireCodec, calls []LLMRequest, sysFirst bool) []cacheStep {
	t.Helper()
	var out []cacheStep
	prev := providerParts(t, codec, calls[0], sysFirst)
	for k := 1; k < len(calls); k++ {
		cur := providerParts(t, codec, calls[k], sysFirst)
		i := 0
		for i < len(prev) && i < len(cur) && prev[i].kind == cur[i].kind && bytes.Equal(prev[i].b, cur[i].b) {
			i++
		}
		st := cacheStep{n: k + 1, common: partBytes(cur[:i]), total: partBytes(cur), lost: partBytes(prev[i:])}
		for _, p := range prev[i:] {
			st.after = append(st.after, p.kind)
		}
		if i < len(prev) {
			st.firstAt = prev[i].kind
		}
		out = append(out, st)
		prev = cur
	}
	return out
}

// kindRuns is kinds in words, a run of one kind counted: "sys.coord,
// 47× tool.def, msg.user".
func kindRuns(kinds []string) string {
	var out []string
	for i := 0; i < len(kinds); {
		j := i
		for j < len(kinds) && kinds[j] == kinds[i] {
			j++
		}
		if j-i > 1 {
			out = append(out, fmt.Sprintf("%d× %s", j-i, kinds[i]))
		} else {
			out = append(out, kinds[i])
		}
		i = j
	}
	return strings.Join(out, ", ")
}

// perCallKinds are the parts that change on every model call, and so come
// last: the live block and the task reminder.
var perCallKinds = map[string]bool{"sys.coord": true, "msg.reminder": true}

// assertCacheFloor: every call of the turn keeps at least floor of its
// bytes from the call before, and what the call before sent past the
// common prefix is only per-call parts. It logs the measure.
func assertCacheFloor(t *testing.T, what string, calls []LLMRequest, floor float64) {
	t.Helper()
	if len(calls) < 3 {
		t.Fatalf("%s: %d model calls, want a turn of several", what, len(calls))
	}
	for _, w := range []struct {
		name     string
		codec    wireCodec
		sysFirst bool
	}{{"chat wire, tools first", chatCodec{}, false}, {"responses wire, tools first", responsesCodec{}, false},
		{"chat wire, system first", chatCodec{}, true}, {"responses wire, system first", responsesCodec{}, true}} {
		steps := cacheSteps(t, w.codec, calls, w.sysFirst)
		low := 1.0
		var b strings.Builder
		for _, st := range steps {
			low = min(low, st.share())
			fmt.Fprintf(&b, "\n  call %d: %d of %d bytes an unchanged prefix of call %d (%.1f%%); call %d's %d bytes past it: %s",
				st.n, st.common, st.total, st.n-1, 100*st.share(), st.n-1, st.lost, kindRuns(st.after))
		}
		t.Logf("%s, %s: the lowest share %.1f%% (floor %.0f%%)%s", what, w.name, 100*low, 100*floor, b.String())
		for _, st := range steps {
			for _, k := range st.after {
				if !perCallKinds[k] {
					t.Errorf("%s, %s: call %d: call %d's prefix changed at %s, and past it are parts that don't change on every call: %s",
						what, w.name, st.n, st.n-1, st.firstAt, kindRuns(st.after))
					break
				}
			}
		}
		if low < floor {
			t.Errorf("%s, %s: a call keeps %.1f%% of its bytes from the call before, below the floor of %.0f%%", what, w.name, 100*low, 100*floor)
		}
	}
}

// The workspace agent: a turn of five calls, each of which changes what
// its live block says — the plan's steps as they finish, a page it wrote
// to its notebook, the org whose data the conversation now holds.
func TestWsPromptCachePrefix(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	store, _ := fx.ag.db.knowID(wsNotebook("alice"), true)
	zero := int64(0)
	if _, err := fx.ag.db.wikiPut(store, wikiActor{By: "alice"}, wikiChange{Slug: "calendar", Title: "Team calendar", Body: "Syncs with the shared calendar every hour.", Base: &zero}); err != nil {
		t.Fatal(err)
	}
	steps := func(states ...string) string {
		return `{"steps":[{"text":"Look at the Team calendar's state","kind":"reads","state":"` + states[0] + `"},` +
			`{"text":"Look at Invoices, which reads the calendar","kind":"reads","state":"` + states[1] + `"}]}`
	}
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("stop syncing")), callTools(tc("p1", "plan", steps("working", "todo")), tc("m1", "workspace_map", `{}`))).once()
	f.on(forRun(s.Run, lastTool("workspace_map")), callTools(tc("s1", "tile_status", `{"tile":"apps/calendar"}`), tc("p2", "plan", steps("done", "working")))).once()
	f.on(forRun(s.Run, lastTool("plan")), callTools(tc("s2", "tile_status", `{"tile":"apps/invoices"}`),
		tc("n1", "notebook_write", `{"slug":"calendar-sync","title":"Calendar sync","summary":"why the sync stopped","body":"The last sync failed."}`))).once()
	f.on(forRun(s.Run, lastTool("notebook_write")), callTools(tc("p3", "plan", steps("done", "done")))).once()
	f.on(forRun(s.Run, lastTool("plan")), say("The Team calendar's last sync failed; Invoices runs. I noted it in your notebook.")).once()
	fx.say(t, s, "why did the team calendar stop syncing?")
	fx.idle(t, s)
	calls := f.callsFor(s.Run)
	if len(calls) != 5 {
		t.Fatalf("%d model calls, want 5", len(calls))
	}
	// each call's live block says something the one before didn't: the turn
	// measures a block that changes on every call
	var blocks []string
	for i, c := range calls {
		b := liveOf(c)
		if !strings.Contains(b, "# This session\n") || i > 0 && b == blocks[i-1] {
			t.Fatalf("call %d's live block is missing or the same as the call before's:\n%s", i+1, b)
		}
		blocks = append(blocks, b)
	}
	assertCacheFloor(t, "the workspace agent", calls, 0.95)
}

// An agent template conversation of its own (no live block): within a
// turn nothing of its prompt changes but the reminder.
func TestPromptCachePrefixConversation(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("what we said about the build"), callTools(tc("r1", "recall", `{"query":"build"}`))).once()
	f.on(lastTool("recall"), callTools(tc("g1", "memory_get", `{}`))).once()
	f.on(lastTool("memory_get"), callTools(tc("m1", "message_get", `{"seq":1}`))).once()
	f.on(lastTool("message_get"), say("We said the build is slow.")).once()
	id := newRun(t, ag, Config{}, "look up what we said about the build")
	waitQuiet(t, ag)
	assertCacheFloor(t, "a conversation", f.callsFor(id), 0.97)
}

// A project's coordinator: its # Project block is the same for a turn (the
// wiki's index as the turn first saw it), so it stays in the system
// prompt, and within a turn nothing changes but the reminder.
func TestPromptCachePrefixProjectCoordinator(t *testing.T) {
	fx := newCoordFix(t)
	run := fx.coordinator(t, asAlice, fx.p.ID)
	fx.addTask(t, fx.p, 1, "alice")
	f := fakeOf(fx.ag)
	f.on(forRun(run.ID, lastUser("where do the tasks stand")), callTools(tc("l1", "task_list", `{}`))).once()
	f.on(forRun(run.ID, lastTool("task_list")), callTools(tc("s1", "task_status", `{"task":1}`))).once()
	f.on(forRun(run.ID, lastTool("task_status")), callTools(tc("g1", "project_goal", `{"text":"Ship the export","now":"reading the tasks"}`))).once()
	f.on(forRun(run.ID, lastTool("project_goal")), say("Task 1 is open.")).once()
	send(t, fx.ag, run.ID, "where do the tasks stand?")
	waitFor(t, "the coordinator's turn", func() bool { return len(f.callsFor(run.ID)) >= 4 })
	waitQuiet(t, fx.ag)
	calls := f.callsFor(run.ID)
	if !strings.Contains(systemOf(calls[0]), "# Project\n") || liveOf(calls[0]) != "" {
		t.Fatal("the coordinator's # Project block isn't in its system prompt, or it has a live block")
	}
	assertCacheFloor(t, "a project's coordinator", calls, 0.98)
}
