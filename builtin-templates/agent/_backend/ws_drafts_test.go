package main

// Plan drafts (D379): what plan_propose keeps, what plan_draft changes and
// how, and when a draft goes. The clock is the drafts' own (wsDraftClock),
// driven here; nothing sleeps.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// driveDraftClock sets the drafts' clock to a fixed time for the test; →
// a func that moves it on by d.
func driveDraftClock(t *testing.T) func(d time.Duration) {
	t.Helper()
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC).UnixMilli()
	wsDraftClock.Store(now)
	t.Cleanup(func() { wsDraftClock.Store(0) })
	return func(d time.Duration) { now += d.Milliseconds(); wsDraftClock.Store(now) }
}

func notesLine(name string) map[string]any {
	return map[string]any{"kind": "tile.create", "args": map[string]any{"template": "starter", "name": name}, "why": "a place for " + name}
}

func startLine(tile, goal string) map[string]any {
	return map[string]any{"kind": "agent.start", "args": map[string]any{"tile": tile, "goal": goal, "done_when": "the page lists notes"}, "why": "its tile agent builds it"}
}

func planArgs(title string, dry bool, lines ...map[string]any) map[string]any {
	changes := make([]any, len(lines))
	for i, l := range lines {
		changes[i] = l
	}
	return map[string]any{"title": title, "dry_run": dry, "changes": changes}
}

// draftRows are run's drafts as kept: "p<n>:<request>" each, in order.
func draftRows(t *testing.T, fx *wsFix, run int64) string {
	t.Helper()
	rows, err := fx.ag.db.q.Query(`SELECT n, request_id FROM ws_drafts WHERE run_id=? ORDER BY n`, run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n, req int64
		_ = rows.Scan(&n, &req)
		out = append(out, fmt.Sprintf("p%d:%d", n, req))
	}
	return strings.Join(out, " ")
}

func draftPlanOf(t *testing.T, fx *wsFix, run int64, n int) wsDraftPlan {
	t.Helper()
	var raw string
	if err := fx.ag.db.q.QueryRow(`SELECT plan FROM ws_drafts WHERE run_id=? AND n=?`, run, n).Scan(&raw); err != nil {
		t.Fatalf("draft p%d: %v", n, err)
	}
	var p wsDraftPlan
	_ = json.Unmarshal([]byte(raw), &p)
	return p
}

// --- the ops ---------------------------------------------------------------------

func draftBase() wsDraftPlan {
	return wsDraftPlan{Title: "Notes", Changes: []wsDraftLine{
		{Kind: "tile.create", Args: map[string]any{"template": "starter", "name": "Notes"}, Why: "a"},
		{Kind: "agent.start", Args: map[string]any{"tile": "Notes", "goal": "g", "done_when": "d"}, Why: "b"},
		{Kind: "binding.set", Args: map[string]any{"component": "apps/orders", "slot": "notes", "provider": "Notes"}, Why: "c"},
	}}
}

func opsOf(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var ops []map[string]any
	if err := json.Unmarshal([]byte(raw), &ops); err != nil {
		t.Fatal(err)
	}
	return ops
}

// Every op, on the lines as numbered before the call; adds and drops after
// the rest; the numbering the answer shows.
func TestWsDraftOps(t *testing.T) {
	for _, c := range []struct {
		name, ops, want, numbering string
	}{
		{"set merges, null removes", `[{"line":2,"set":{"goal":"g2","done_when":null,"known":"k"}}]`,
			`[tile.create {"name":"Notes","template":"starter"} a] [agent.start {"goal":"g2","known":"k","tile":"Notes"} b] [binding.set {"component":"apps/orders","provider":"Notes","slot":"notes"} c]`,
			"now 3 line(s): 1 tile.create, 2 agent.start, 3 binding.set"},
		{"args replaces whole", `[{"line":1,"args":{"template":"agent","name":"Bot"}}]`,
			`[tile.create {"name":"Bot","template":"agent"} a] [agent.start {"done_when":"d","goal":"g","tile":"Notes"} b] [binding.set {"component":"apps/orders","provider":"Notes","slot":"notes"} c]`, ""},
		{"why and kind", `[{"line":3,"why":"w","kind":"binding.remove"}]`,
			`[tile.create {"name":"Notes","template":"starter"} a] [agent.start {"done_when":"d","goal":"g","tile":"Notes"} b] [binding.remove {"component":"apps/orders","provider":"Notes","slot":"notes"} w]`, ""},
		{"drops and adds after the changes, by the numbers before them",
			`[{"line":1,"drop":true},{"add":{"kind":"x","args":{},"why":"first"},"after":0},{"add":{"kind":"z","args":{},"why":"last"}},{"add":{"kind":"y","args":{},"why":"after 2"},"after":2},{"line":3,"why":"still line 3"}]`,
			`[x {} first] [agent.start {"done_when":"d","goal":"g","tile":"Notes"} b] [y {} after 2] [binding.set {"component":"apps/orders","provider":"Notes","slot":"notes"} still line 3] [z {} last]`,
			"now 5 line(s): 1 x (new), 2 agent.start, 3 y (new), 4 binding.set (was 3), 5 z (new)"},
		{"two adds after one line keep their order", `[{"add":{"kind":"a1","why":"1"},"after":1},{"add":{"kind":"a2","why":"2"},"after":1},{"line":2,"drop":true},{"line":3,"drop":true}]`,
			`[tile.create {"name":"Notes","template":"starter"} a] [a1 null 1] [a2 null 2]`, "now 3 line(s): 1 tile.create, 2 a1 (new), 3 a2 (new)"},
		{"the title", `[{"title":"Notes, again"}]`, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := draftBase()
			p, from, err := wsDraftApply(base, opsOf(t, c.ops))
			if err != nil {
				t.Fatal(err)
			}
			if c.want != "" {
				var got []string
				for _, l := range p.Changes {
					got = append(got, fmt.Sprintf("[%s %s %s]", l.Kind, wsCompact(l.Args), l.Why))
				}
				if strings.Join(got, " ") != c.want {
					t.Errorf("lines:\n got %s\nwant %s", strings.Join(got, " "), c.want)
				}
			}
			if c.numbering != "" && wsDraftNumbering(p, from) != c.numbering {
				t.Errorf("numbering: %q", wsDraftNumbering(p, from))
			}
			if c.name == "the title" && (p.Title != "Notes, again" || len(p.Changes) != 3) {
				t.Errorf("title: %+v", p)
			}
			if b := draftBase(); wsCompact(base) != wsCompact(b) {
				t.Errorf("the plan the ops were applied to changed: %s", wsCompact(base))
			}
		})
	}
	// an op that can't apply changes nothing, and says which op and why
	twenty := `[` + strings.TrimSuffix(strings.Repeat(`{"add":{"kind":"tile.create","why":"w"}},`, 18), ",") + `]`
	for ops, want := range map[string]string{
		`[{"line":9,"why":"w"}]`:                          "op 1: there is no line 9 (the draft has 3)",
		`[{"line":1.5,"why":"w"}]`:                        "op 1: there is no line 1.5",
		`[{"line":1,"drop":true},{"line":1,"why":"w"}]`:   "op 2: line 1 is dropped by op 1",
		`[{"line":1,"drop":true},{"line":1,"drop":true}]`: "op 2: line 1 is dropped by op 1",
		`[{"line":1,"set":{},"args":{}}]`:                 "op 1: set merges and args replaces: one of them",
		`[{"add":{"kind":"x"},"after":7}]`:                "op 1: after 7: a line's number, 1 to 3, or 0 for first",
		`[{"why":"w","lien":2}]`:                          `op 1: no field "lien"`,
		`[{"title":"t","line":1}]`:                        `op 1: {title: "…"} stands alone`,
		`[{"add":"x"}]`:                                   "op 1: {add: {kind, args, why}, after: n}",
		`[{"line":1}]`:                                    "op 1: says nothing to change on line 1",
		`[{"line":1,"drop":false}]`:                       "op 1: {line: 1, drop: true} stands alone",
		`[{}]`:                                            "op 1: nothing to do: give line, add or title",
		`[{"line":1,"after":2}]`:                          "op 1: after goes with add",
		`[{"line":2,"set":"goal"}]`:                       "op 1: set: an object",
		`[{"line":2,"why":3}]`:                            "op 1: why: a string",
		`[{"line":1,"drop":true},{"line":2,"drop":true},{"line":3,"drop":true}]`: "the draft would have 0 line(s), and a plan has 1 to 20",
		twenty: "the draft would have 21 line(s)",
	} {
		base := draftBase()
		p, _, err := wsDraftApply(base, opsOf(t, ops))
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("%s: want %q, got %v", ops, want, err)
		}
		if wsCompact(p) != wsCompact(draftBase()) {
			t.Errorf("%s: a refused op changed the plan: %s", ops, wsCompact(p))
		}
	}
}

// --- kept, used, refused -------------------------------------------------------------

// Every plan_propose call whose arguments parse is kept, the model doing
// nothing more: a dry run, a call this backend refuses, a plan xbin says it
// can't apply a line of, and a proposal (bound to its request). Each answer
// says so in one closing sentence.
func TestWsDraftKept(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	dry := fx.tool(t, s, "plan_propose", planArgs("A place for notes", true, notesLine("Notes"), startLine("Notes", "a notes page")))
	mustContain(t, "the dry run", dry, "As xbin would describe it", "Nothing was proposed.",
		`Kept as draft p1: plan_propose {from: "p1"} proposes exactly this; plan_draft {draft: "p1", ops: […]} changes a part and describes it again.`)

	noWhy := notesLine("Diary")
	delete(noWhy, "why")
	refused := fx.tool(t, s, "plan_propose", planArgs("A diary", false, notesLine("Notes"), noWhy))
	mustContain(t, "the refusal", refused, `error: line 2 has no "why"`,
		`Kept as draft p2: mend it with plan_draft {draft: "p2", ops: […]}, which describes it again; then plan_propose {from: "p2"}.`)

	dead := fx.tool(t, s, "plan_propose", planArgs("Orders again", false, notesLine("Orders"))) // a tile is there already
	mustContain(t, "the plan xbin can't apply", dead, "can't be applied", "nothing was proposed.", `Kept as draft p3: mend it with plan_draft {draft: "p3"`)
	if strings.Contains(dead, "propose the plan again") {
		t.Errorf("the plan xbin can't apply says two ways to mend it: %s", dead)
	}

	proposed := fx.tool(t, s, "plan_propose", planArgs("A place for notes", false, notesLine("Notes"), startLine("Notes", "a notes page")))
	mustContain(t, "the proposal", proposed, "Proposed as one plan; nothing is applied.",
		`It is request 1, kept as draft p4: to change it, plan_draft {draft: "p4", ops: […]}, then plan_propose {from: "p4", replaces: 1}.`)
	if strings.Contains(proposed, "propose the plan as it should be with replaces") {
		t.Errorf("the proposal says two ways to change it: %s", proposed)
	}
	if got := draftRows(t, fx, s.Run); got != "p1:0 p2:0 p3:0 p4:1" {
		t.Fatalf("the drafts: %s", got)
	}
	if fx.x.count("ProposePlan") != 1 {
		t.Fatalf("proposed: %v", fx.x.calls)
	}
	// what is kept is the plan as the model wrote it: names unresolved, the missing why missing
	if p := draftPlanOf(t, fx, s.Run, 2); p.Title != "A diary" || len(p.Changes) != 2 || p.Changes[1].Why != "" || p.Changes[1].Args["name"] != "Diary" {
		t.Fatalf("draft p2: %+v", p)
	}
	if p := draftPlanOf(t, fx, s.Run, 4); p.Changes[1].Args["tile"] != "Notes" {
		t.Fatalf("draft p4 holds a resolved name: %+v", p)
	}

	// arguments that don't parse as a plan are not kept, and answered as before
	for want, args := range map[string]map[string]any{
		"changes: one to twenty":                                          {"title": "t", "changes": []any{}},
		"the arguments don't fit the tool's parameters":                   {"title": "t", "changes": "a list"},
		"plan_propose takes from (a draft's id, p1) or title and changes": {},
	} {
		if got := fx.tool(t, s, "plan_propose", args); !strings.Contains(got, want) || strings.Contains(got, "draft p5") {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	if got := draftRows(t, fx, s.Run); got != "p1:0 p2:0 p3:0 p4:1" {
		t.Fatalf("the drafts after calls that don't parse: %s", got)
	}
}

// plan_draft reads a draft back, and changes a part and describes it again
// in one call; plan_propose {from} proposes exactly the draft as changed —
// its names resolved as an inline plan's.
func TestWsDraftChangedAndProposed(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "plan_propose", planArgs("A place for notes", true, notesLine("Notes"), startLine("Notes", "a notes page")))

	shown := fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1"})
	mustContain(t, "the draft read back", shown, `Draft p1 (unproposed: kept 24 h from its last use), 2 line(s). Title: "A place for notes"`,
		`1 {"kind":"tile.create","args":{"name":"Notes","template":"starter"},"why":"a place for Notes"}`,
		`2 {"kind":"agent.start","args":{"done_when":"the page lists notes","goal":"a notes page","tile":"Notes"},"why":"its tile agent builds it"}`,
		`Change it with plan_draft {draft: "p1", ops: […]}; plan_propose {from: "p1"} proposes it.`)

	n0 := fx.x.count("DescribePlan")
	changed := fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{
		map[string]any{"line": 2, "set": map[string]any{"goal": "a page of notes, newest first"}},
		map[string]any{"add": notesLine("Archive"), "after": 1}}})
	mustContain(t, "the change", changed, "Draft p1 changed — now 3 line(s): 1 tile.create, 2 tile.create (new), 3 agent.start (was 2).",
		"As xbin would describe it", "2. [tile.create] Create the tile apps/archive", `plan_propose {from: "p1"} proposes exactly this.`)
	if fx.x.count("DescribePlan") != n0+1 || fx.x.count("ProposePlan") != 0 {
		t.Fatalf("a change is described, never proposed: %v", fx.x.calls)
	}
	// an op that can't apply: nothing changes, nothing is described
	if got := fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{map[string]any{"line": 9, "drop": true}}}); !strings.Contains(got, "error: op 1: there is no line 9 (the draft has 3)") {
		t.Fatalf("an op on no line: %s", got)
	}
	if p := draftPlanOf(t, fx, s.Run, 1); len(p.Changes) != 3 || fx.x.count("DescribePlan") != n0+1 {
		t.Fatalf("a refused op changed the draft (%d lines) or described it", len(p.Changes))
	}
	// a change that breaks a line: kept, and said as plan_propose would say it
	broke := fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{map[string]any{"line": 3, "set": map[string]any{"done_when": nil}}}})
	mustContain(t, "a change that breaks a line", broke, "Draft p1 changed — now 3 line(s)", "As plan_propose would answer it: line 3: done_when: what is true when it is done",
		"Mend that with more ops; nothing was proposed.")
	fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{map[string]any{"line": 3, "set": map[string]any{"done_when": "the page lists notes, newest first"}}}})

	for want, args := range map[string]map[string]any{
		"with from, leave title and changes out":                {"from": "p1", "title": "x"},
		"there is no draft p9 in this conversation (it has p1)": {"from": "p9"},
		"draft: its id (p1)":                                    nil,
	} {
		tool := "plan_propose"
		if args == nil {
			tool = "plan_draft"
		}
		if got := fx.tool(t, s, tool, args); !strings.Contains(got, want) {
			t.Errorf("want %q, got %q", want, got)
		}
	}

	got := fx.tool(t, s, "plan_propose", map[string]any{"from": "p1"})
	mustContain(t, "the proposal from the draft", got, "Proposed as one plan", "It is request 1, kept as draft p1")
	cs := planOf(t, fx)
	if len(cs.Items) != 3 || cs.Items[1].Line != "Create the tile apps/archive from the template starter — yours" || cs.Title != "A place for notes" {
		t.Fatalf("the plan proposed from the draft: %+v", cs)
	}
	brief := str(fx.x.planArgs[cs.ID+"/3"]["brief"])
	if !strings.Contains(brief, "a page of notes, newest first") || !strings.Contains(brief, "the page lists notes, newest first") || str(fx.x.planArgs[cs.ID+"/3"]["tile"]) != "apps/notes" {
		t.Fatalf("the start line as proposed (its name resolved, the change in its brief): %v", fx.x.planArgs[cs.ID+"/3"])
	}
	if r := fx.ag.db.wsReqs(`WHERE run_id=?`, s.Run); len(r) != 1 || r[0].State != "proposed" || draftRows(t, fx, s.Run) != fmt.Sprintf("p1:%d", r[0].ID) {
		t.Fatalf("the request and its draft: %+v %s", r, draftRows(t, fx, s.Run))
	}

	// a draft that waits is not filed twice; a dry run of it, and a change, still are what they were
	twice := fx.tool(t, s, "plan_propose", map[string]any{"from": "p1"})
	mustContain(t, "the same plan again", twice, "draft p1 is request 1, which waits for your person: proposing it again would file the same plan twice", `plan_propose {from: "p1", replaces: 1}`)
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "p1", "replaces": "7"}); !strings.Contains(got, "would file the same plan twice") {
		t.Fatalf("replaces naming another request: %s", got)
	}
	if fx.x.count("ProposePlan") != 1 {
		t.Fatalf("the same plan was filed twice: %v", fx.x.calls)
	}
	again := fx.tool(t, s, "plan_propose", map[string]any{"from": "p1", "dry_run": true})
	mustContain(t, "a dry run of the draft that waits", again, "As xbin would describe it", `Draft p1 is request 1: plan_propose {from: "p1", replaces: 1} files this in its place.`)
	shown = fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1"})
	mustContain(t, "the draft that waits, read back", shown, "Draft p1 (request 1, kept while that waits), 3 line(s).")
}

// A halted agent proposes nothing, but still dry-runs and changes its
// drafts. An xbind from before plans had a dry run still keeps and uses
// them.
func TestWsDraftHaltedAndOlderXbind(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	_ = fx.ag.db.putSetting("halt", "1")
	got := fx.tool(t, s, "plan_propose", planArgs("A place for notes", false, notesLine("Notes")))
	mustContain(t, "a halted agent's proposal", got, "error: this agent is halted: nothing is proposed until it is resumed.", `Kept as draft p1: plan_propose {from: "p1"} proposes it as it is.`)
	if strings.Contains(got, "mend") {
		t.Errorf("a halt is not the plan's to mend: %s", got)
	}
	// nor a replaces that names no plan of this conversation's
	wrong := planArgs("Elsewhere", false, notesLine("Elsewhere"))
	wrong["replaces"] = 42
	got = fx.tool(t, s, "plan_propose", wrong)
	mustContain(t, "a replaces of nothing", got, "replaces: there is no request 42 in this conversation", `Kept as draft p2: plan_propose {from: "p2"} proposes it as it is.`)
	mustContain(t, "a halted agent's change", fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{map[string]any{"line": 1, "set": map[string]any{"name": "Diary"}}}}),
		"Draft p1 changed", "Create the tile apps/diary")
	mustContain(t, "a halted agent's dry run", fx.tool(t, s, "plan_propose", map[string]any{"from": "p1", "dry_run": true}), "As xbin would describe it")
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "p1"}); !strings.Contains(got, "this agent is halted") || strings.Contains(got, "draft p1") {
		t.Fatalf("a halted agent's proposal from a draft: %s", got)
	}
	if fx.x.count("ProposePlan") != 0 {
		t.Fatalf("a halted agent proposed: %v", fx.x.calls)
	}
	_ = fx.ag.db.putSetting("halt", "")

	fx.x.mu.Lock()
	fx.x.noDryRun = true
	fx.x.mu.Unlock()
	mustContain(t, "a dry run on an older xbind", fx.tool(t, s, "plan_propose", planArgs("Two", true, notesLine("Two"))),
		"This would propose 1 change(s)", `Kept as draft p3: plan_propose {from: "p3"}`)
	mustContain(t, "a change on an older xbind", fx.tool(t, s, "plan_draft", map[string]any{"draft": "p3", "ops": []any{map[string]any{"title": "Two, renamed"}}}),
		"Draft p3 changed", "This would propose 1 change(s)", `plan_propose {from: "p3"} proposes exactly this.`)
	mustContain(t, "a proposal on an older xbind", fx.tool(t, s, "plan_propose", map[string]any{"from": "p3"}), "Proposed as one plan", "kept as draft p3")
	if cs := planOf(t, fx); cs.Title != "Two, renamed" {
		t.Fatalf("proposed on an older xbind: %+v", cs)
	}
}

// --- when a draft goes ---------------------------------------------------------------

// A draft that was proposed is bound to its request, kept while it waits,
// and goes the moment that request ends: decided, withdrawn, expired, or
// replaced by a plan from another draft — not when its own draft replaces
// it.
func TestWsDraftEndsWithItsRequest(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	propose := func(name string) (string, *wsReq) {
		t.Helper()
		got := fx.tool(t, s, "plan_propose", planArgs("Tile "+name, false, notesLine(name)))
		r := fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0]
		return got, r
	}
	gone := func(what string, n int) {
		t.Helper()
		if fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=? AND n=?`, s.Run, n) != 0 {
			t.Fatalf("%s: draft p%d is still kept (%s)", what, n, draftRows(t, fx, s.Run))
		}
	}

	// decided (rejected by its person)
	_, r1 := propose("One")
	fx.x.mu.Lock()
	fx.x.sets[r1.Ref].State = "rejected"
	fx.x.mu.Unlock()
	fx.notify(t)
	gone("rejected", 1)
	// decided (applied)
	_, r2 := propose("Two")
	fx.x.applyPlan(r2.Ref, []int{1}, 0)
	fx.notify(t)
	gone("applied", 2)
	// withdrawn by the agent
	_, r3 := propose("Three")
	if got := fx.tool(t, s, "request_withdraw", map[string]any{"request": r3.ID}); !strings.HasPrefix(got, "Withdrawn") {
		t.Fatalf("withdrawn: %s", got)
	}
	gone("withdrawn", 3)
	// expired: xbind keeps it no longer
	_, r4 := propose("Four")
	fx.x.mu.Lock()
	delete(fx.x.sets, r4.Ref)
	fx.x.mu.Unlock()
	fx.notify(t)
	gone("expired", 4)
	if fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=?`, s.Run) != 0 {
		t.Fatalf("drafts left: %s", draftRows(t, fx, s.Run))
	}

	// replaced by a plan from its own draft: kept, bound to the new request
	_, r5 := propose("Five")
	fx.tool(t, s, "plan_draft", map[string]any{"draft": "p5", "ops": []any{map[string]any{"line": 1, "set": map[string]any{"name": "Fifth"}}}})
	got := fx.tool(t, s, "plan_propose", map[string]any{"from": "p5", "replaces": r5.ID})
	mustContain(t, "the replacement from the same draft", got, "Proposed as one plan", fmt.Sprintf("It replaces request %d, which is withdrawn", r5.ID), "kept as draft p5")
	nw := fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0]
	if old, _ := fx.ag.db.wsReq(r5.ID); old.State != "withdrawn" || nw.Replaces != r5.ID || draftRows(t, fx, s.Run) != fmt.Sprintf("p5:%d", nw.ID) {
		t.Fatalf("after the replacement: old %s, new replaces %d, drafts %s", old.State, nw.Replaces, draftRows(t, fx, s.Run))
	}
	if cs := planOf(t, fx); cs.Items[0].Line != "Create the tile apps/fifth from the template starter — yours" {
		t.Fatalf("the replacement as proposed: %+v", cs.Items)
	}
	// replaced by a plan from another draft (an inline plan is one): that one is bound, this one goes
	got = fx.tool(t, s, "plan_propose", map[string]any{"title": "Six", "replaces": nw.ID, "changes": []any{notesLine("Six")}})
	mustContain(t, "the replacement from another draft", got, "kept as draft p6")
	six := fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0]
	if draftRows(t, fx, s.Run) != fmt.Sprintf("p6:%d", six.ID) {
		t.Fatalf("after a replacement from another draft: %s", draftRows(t, fx, s.Run))
	}
}

// An unbound draft goes 24 h after it was last used; a conversation keeps
// at most five, a sixth taking the place of the unbound one unused longest
// — and with five that wait, none is kept, in words.
func TestWsDraftIdleAndCap(t *testing.T) {
	tick := driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	dry := func(name string) string {
		t.Helper()
		tick(time.Minute)
		return fx.tool(t, s, "plan_propose", planArgs("Tile "+name, true, notesLine(name)))
	}
	dry("One")
	dry("Two")
	tick(23 * time.Hour)
	fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1"}) // a use: kept 24 h from now
	tick(time.Hour)
	if draftRows(t, fx, s.Run) != "p1:0 p2:0" || fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1"}) == "" {
		t.Fatalf("at 24 h unused, to the millisecond: %s", draftRows(t, fx, s.Run))
	}
	tick(time.Millisecond)
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "p2", "dry_run": true}); !strings.Contains(got, "there is no draft p2 in this conversation (it has p1)") || !strings.Contains(got, "after 24 h unused") {
		t.Fatalf("a draft unused for 24 h: %s", got)
	}
	if draftRows(t, fx, s.Run) != "p1:0" {
		t.Fatalf("after 24 h: %s", draftRows(t, fx, s.Run))
	}
	// the reconcile pass sweeps too, without a draft being touched
	tick(25 * time.Hour)
	fx.notify(t)
	if draftRows(t, fx, s.Run) != "" {
		t.Fatalf("after the pass: %s", draftRows(t, fx, s.Run))
	}

	// the cap: p3…p7 kept, p8 takes the place of the one unused longest (p4: p3 was read meanwhile)
	for _, n := range []string{"Three", "Four", "Five", "Six", "Seven"} {
		dry(n)
	}
	fx.tool(t, s, "plan_draft", map[string]any{"draft": "p3"})
	mustContain(t, "the sixth", dry("Eight"), "Kept as draft p8")
	if got := draftRows(t, fx, s.Run); got != "p3:0 p5:0 p6:0 p7:0 p8:0" {
		t.Fatalf("after a sixth: %s", got)
	}
	// five that wait for their person: a sixth plan is answered, and not kept
	for _, n := range []int{3, 5, 6, 7, 8} {
		if got := fx.tool(t, s, "plan_propose", map[string]any{"from": fmt.Sprintf("p%d", n)}); !strings.Contains(got, "Proposed as one plan") {
			t.Fatalf("p%d: %s", n, got)
		}
	}
	got := dry("Nine")
	mustContain(t, "a plan beside five that wait", got, "As xbin would describe it", "Not kept as a draft: this conversation's 5 drafts are all plans that wait for your person.")
	if strings.Contains(got, "p9") || fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=?`, s.Run) != 5 {
		t.Fatalf("a sixth draft was kept: %s / %s", got, draftRows(t, fx, s.Run))
	}
	// bound drafts don't idle out: they wait as long as their request does
	tick(30 * time.Hour)
	fx.ag.db.wsSweepDrafts()
	if fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=?`, s.Run) != 5 {
		t.Fatalf("bound drafts idled out: %s", draftRows(t, fx, s.Run))
	}
}

// A draft is its conversation's alone: another session of the same person
// can neither read nor use it (its own p1 is another draft), and a deleted
// conversation's drafts go with it. A store from before drafts (no table,
// no column) gets both, idempotently.
func TestWsDraftConversationScope(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	other := fx.session(t, map[string]any{"name": "Other"})
	fx.tool(t, s, "plan_propose", planArgs("Main's plan", true, notesLine("Notes")))
	fx.tool(t, s, "plan_propose", planArgs("Main's second", true, notesLine("Diary")))
	for _, args := range []map[string]any{{"from": "p1"}, {"from": "p2", "dry_run": true}} {
		if got := fx.tool(t, other, "plan_propose", args); !strings.Contains(got, "there is no draft") || strings.Contains(got, "Main's") {
			t.Fatalf("another session used a draft of Main's: %s", got)
		}
	}
	if got := fx.tool(t, other, "plan_draft", map[string]any{"draft": "p1"}); !strings.Contains(got, "there is no draft p1 in this conversation:") || strings.Contains(got, "Main's") {
		t.Fatalf("another session read a draft of Main's: %s", got)
	}
	mustContain(t, "the other session's own first draft", fx.tool(t, other, "plan_propose", planArgs("Other's plan", true, notesLine("Other"))), "Kept as draft p1")
	if got := fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1"}); !strings.Contains(got, `"Main's plan"`) {
		t.Fatalf("Main's p1 after the other session kept its own: %s", got)
	}
	// a row of another owner's under this run (not a thing that happens: the scope is the run AND its owner)
	_, _ = fx.ag.db.q.Exec(`INSERT INTO ws_drafts (run_id, owner, n, plan, created_ms, used_ms) VALUES (?, 'mallory', 9, '{"title":"x","changes":[]}', ?, ?)`, s.Run, wsDraftNow(), wsDraftNow())
	if got := fx.tool(t, s, "plan_draft", map[string]any{"draft": "p9"}); !strings.Contains(got, "there is no draft p9") {
		t.Fatalf("a row of another owner's was read: %s", got)
	}
	_, _ = fx.ag.db.q.Exec(`DELETE FROM ws_drafts WHERE owner='mallory'`)

	fx.json(t, fx.call(t, wsAlice, "DELETE", fmt.Sprintf("/ws/sessions/%d", other.Run), nil), 200, nil)
	if n := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=?`, other.Run); n != 0 {
		t.Fatalf("a deleted conversation's drafts: %d", n)
	}
	if draftRows(t, fx, s.Run) != "p1:0 p2:0" {
		t.Fatalf("Main's drafts after another session went: %s", draftRows(t, fx, s.Run))
	}

	// a store from before drafts: the table and the column are made, and making them again changes nothing
	if _, err := fx.ag.db.q.Exec(`DROP TABLE ws_drafts`); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.ag.db.q.Exec(`ALTER TABLE ws_sessions DROP COLUMN drafts`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := fx.ag.db.addWsSchema(); err != nil {
			t.Fatal(err)
		}
	}
	mustContain(t, "a draft on a store from before drafts", fx.tool(t, s, "plan_propose", planArgs("After", true, notesLine("After"))), "Kept as draft p1")
}

// --- what lands between ------------------------------------------------------------

// toolCtx runs a workspace tool in s as fx.tool does, with ctx (a seam).
func (fx *wsFix) toolCtx(t *testing.T, ctx context.Context, s *wsSession, name string, args map[string]any) string {
	t.Helper()
	run, err := fx.ag.db.getRun(s.Run)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := fx.ag.db.runConfig(s.Run)
	out, err := fx.ag.runTool(ctx, run, cfg, name, args)
	if err != nil {
		return "error: " + err.Error()
	}
	return out
}

// seamAt is a context whose plan_propose runs fn at its seam `at` (once).
func seamAt(at string, fn func()) context.Context {
	done := false
	return context.WithValue(context.Background(), wsDraftSeamKey{}, func(where string) {
		if where == at && !done {
			done = true
			fn()
		}
	})
}

// A draft that replaces its own request: xbind withdraws that request in
// the same step, and its word of it may reach this backend before the new
// request's draft is bound. The settle of the old request is forced into
// that moment: the draft is still kept — whole, as proposed, bound to the
// new request — and usable. (With the bind an UPDATE, the settle deleted
// the row first and the answer said "kept as draft p1" over nothing.) And
// a request decided before its draft could be bound takes the draft with
// it, as its settle would have.
func TestWsDraftBindRacesTheSettle(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{map[string]any{"line": 1, "set": map[string]any{"name": "Fifth"}}}})
	if draftRows(t, fx, s.Run) != "p1:1" {
		t.Fatalf("before: %s", draftRows(t, fx, s.Run))
	}
	settled := ""
	ctx := seamAt("bind", func() { // xbind has withdrawn request 1 in the replacement's own step: its settle lands now
		old, _ := fx.ag.db.wsReq(1)
		fx.ag.wsCheckReq(context.Background(), s, old)
		cur, _ := fx.ag.db.wsReq(1)
		settled = cur.State + " " + draftRows(t, fx, s.Run)
	})
	got := fx.toolCtx(t, ctx, s, "plan_propose", map[string]any{"from": "p1", "replaces": 1})
	if settled != "withdrawn " {
		t.Fatalf("the seam didn't land between the proposal and the bind: request 1 and the drafts there: %q", settled)
	}
	mustContain(t, "the replacement", got, "Proposed as one plan", "It is request 2, kept as draft p1")
	if draftRows(t, fx, s.Run) != "p1:2" {
		t.Fatalf("the draft after its old request's settle landed before the bind: %q", draftRows(t, fx, s.Run))
	}
	if p := draftPlanOf(t, fx, s.Run, 1); len(p.Changes) != 1 || p.Changes[0].Args["name"] != "Fifth" {
		t.Fatalf("the draft as kept: %+v", p)
	}
	mustContain(t, "the draft used after", fx.tool(t, s, "plan_propose", map[string]any{"from": "p1", "dry_run": true}), "Create the tile apps/fifth", `Draft p1 is request 2:`)

	// decided that fast: the new request is gone before the bind, and its draft with it
	ctx = seamAt("bind", func() {
		fx.x.mu.Lock()
		var id string
		for k, cs := range fx.x.sets {
			if cs.State == "proposed" && k != fx.ag.db.wsReqs(`WHERE id=2`)[0].Ref {
				id = k
			}
		}
		fx.x.sets[id].State = "rejected"
		fx.x.mu.Unlock()
		nw, _ := fx.ag.db.wsReq(3)
		fx.ag.wsCheckReq(context.Background(), s, nw)
	})
	got = fx.toolCtx(t, ctx, s, "plan_propose", map[string]any{"from": "p1", "replaces": 2})
	if strings.Contains(got, "kept as draft") || draftRows(t, fx, s.Run) != "" {
		t.Fatalf("a draft bound to a request decided before the bind: %q / %q", got, draftRows(t, fx, s.Run))
	}
}

// The mirror: the settle of a draft's request lands after the call read the
// draft and before it is checked and proposed (the person decided it
// meanwhile). Nothing is filed, the model is told what became of the
// request, and the draft it was using is kept, unbound — said in one
// sentence — so plan_propose {from} files it as a new plan.
func TestWsDraftReadRacesTheSettle(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	fx.tool(t, s, "plan_draft", map[string]any{"draft": "p1", "ops": []any{map[string]any{"line": 1, "set": map[string]any{"name": "Fifth"}}}})
	decide := func(id int64, state string) func() {
		return func() {
			r, _ := fx.ag.db.wsReq(id)
			fx.x.mu.Lock()
			fx.x.sets[r.Ref].State = state
			fx.x.mu.Unlock()
			fx.ag.wsCheckReq(context.Background(), s, r)
		}
	}
	got := fx.toolCtx(t, seamAt("read", decide(1, "rejected")), s, "plan_propose", map[string]any{"from": "p1", "replaces": 1})
	mustContain(t, "a replacement of what was decided meanwhile", got, "no longer waits for your person", "Nothing was filed",
		`Draft p1 is kept, no longer that request's: plan_propose {from: "p1"} files it as a new plan, if it is still wanted.`)
	if draftRows(t, fx, s.Run) != "p1:0" || fx.x.count("ProposePlan") != 1 {
		t.Fatalf("after: drafts %q, %v", draftRows(t, fx, s.Run), fx.x.calls)
	}
	mustContain(t, "the draft filed as a new plan", fx.tool(t, s, "plan_propose", map[string]any{"from": "p1"}), "Proposed as one plan", "It is request 2, kept as draft p1")
	if cs := planOf(t, fx); cs.Items[0].Line != "Create the tile apps/fifth from the template starter — yours" {
		t.Fatalf("the new plan: %+v", cs.Items)
	}
	// a dry run of it, its request applied meanwhile: described, and the draft kept unbound
	got = fx.toolCtx(t, seamAt("read", decide(2, "applied")), s, "plan_propose", map[string]any{"from": "p1", "dry_run": true})
	mustContain(t, "a dry run whose request was decided meanwhile", got, "As xbin would describe it", `Draft p1 is kept, no longer that request's`)
	if draftRows(t, fx, s.Run) != "p1:0" {
		t.Fatalf("after the dry run: %q", draftRows(t, fx, s.Run))
	}
}

// Keeping a draft never makes a proposal fail: a store that refuses the
// row, and plan_propose goes on as before drafts — proposed, no sentence
// of a draft, the conversation's counter untouched.
func TestWsDraftKeepFailsQuietly(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	wsDraftKeepWarned.Store(false)
	t.Cleanup(func() { wsDraftKeepWarned.Store(false) })
	if _, err := fx.ag.db.q.Exec(`CREATE TRIGGER refuse_drafts BEFORE INSERT ON ws_drafts BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	dry := fx.tool(t, s, "plan_propose", planArgs("Tile One", true, notesLine("One")))
	if !strings.Contains(dry, "As xbin would describe it") || strings.Contains(dry, "draft") {
		t.Fatalf("a dry run when no draft can be kept: %s", dry)
	}
	got := fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	mustContain(t, "a proposal when no draft can be kept", got, "Proposed as one plan", "It is request 1: to change it, propose the plan as it should be with replaces: 1.")
	if strings.Contains(got, "draft") || fx.x.count("ProposePlan") != 1 || !wsDraftKeepWarned.Load() {
		t.Fatalf("proposed %d, warned %v: %s", fx.x.count("ProposePlan"), wsDraftKeepWarned.Load(), got)
	}
	if n := fx.ag.db.wsOne(`SELECT drafts FROM ws_sessions WHERE run_id=?`, s.Run); n != 0 || draftRows(t, fx, s.Run) != "" {
		t.Fatalf("the counter %d, the drafts %q", n, draftRows(t, fx, s.Run))
	}
}

// "Still waits" has one definition (wsWaitStates): wsWaits, the settle's
// rule and the sweep keep a draft on exactly the same states.
func TestWsDraftWaitsIsOneDefinition(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	states := []string{"pending", "approved", "proposed", wsReqRetry, "applying", "running", wsReqWaiting, "applied", "partial", "rejected", "withdrawn", "expired", "denied", "used"}
	for i, st := range states {
		r := &wsReq{Run: s.Run, Kind: wsReqChangeSet, Ref: "cs-state-" + st, Title: st, State: st}
		if err := fx.ag.db.wsAddReq(r); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.ag.db.q.Exec(`INSERT INTO ws_drafts (run_id, owner, n, plan, request_id, created_ms, used_ms) VALUES (?, ?, ?, '{}', ?, ?, ?)`, s.Run, s.Owner, i+1, r.ID, wsDraftNow(), wsDraftNow()); err != nil {
			t.Fatal(err)
		}
		if wsWaits(r) != wsWaitsState(st) {
			t.Errorf("%s: wsWaits %v, wsWaitsState %v", st, wsWaits(r), wsWaitsState(st))
		}
	}
	fx.ag.db.wsSweepDrafts()
	for i, st := range states {
		kept := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=? AND n=?`, s.Run, i+1) == 1
		if kept != wsWaitsState(st) {
			t.Errorf("%s: the sweep kept its draft: %v, the definition says it waits: %v", st, kept, wsWaitsState(st))
		}
	}
	if !wsWaitsState("proposed") || wsWaitsState(wsReqWaiting) || wsWaitsState("applying") {
		t.Error("a plan's row waits while proposed, and only then")
	}
}
