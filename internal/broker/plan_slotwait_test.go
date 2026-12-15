package broker

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
)

// The plan a tile that USES another tile makes (D279): its tile, its tile
// agent — and the binding of a slot the tile agent is still to declare, to
// a tile that provides one http service already.
const slotPlan = `[
	{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"},"why":"the bot's tile"},
	{"kind":"agent.start","args":{"tile":"apps/bot","brief":"Goal: a bot that reads the CRM.","harness":"claude"},"why":"build it"},
	{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm"},"why":"what it reads"}]`

const (
	crmProvides = `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader"}}}`
	botDeclares = `{"runtime":"go","interfaces":{"crm":{"kind":"http","service":"crm"}}}`
)

// slotWorld is startingWorld with apps/crm — user's, one http provide — to
// bind a slot to.
func slotWorld(t *testing.T, user string) *csWorld {
	t.Helper()
	w := startingWorld(t)
	w.write(map[string]string{"apps/crm/xbin.json": crmProvides, "apps/crm/backend/main.go": diceMain})
	w.rescan()
	if err := w.b.Users.SetOwner("apps/crm", "user:"+user); err != nil {
		t.Fatal(err)
	}
	return w
}

// slotWaitWorld is slotWorld with slotPlan applied by user — its binding waiting.
func slotWaitWorld(t *testing.T, user string) (*csWorld, func(*http.Request), delegation.ChangeSet) {
	t.Helper()
	w := slotWorld(t, user)
	_, cred := w.session(user)
	cs := w.plan(t, user, slotPlan)
	done := w.approve(t, cs.ID, `{"items":[1,2,3]}`, cred)
	if results(done) != "applied,applied,waiting" || done.State != delegation.SetApplied {
		t.Fatalf("the plan applied: %s %s (%s; %s)", done.State, results(done), done.Items[1].Error, done.Items[2].Error)
	}
	return w, cred, w.set(t, user, cs.ID)
}

// writes the bot's manifest as its coding agent would, and lets xbind see it.
func (w *csWorld) bot(manifest string) {
	w.write(map[string]string{"apps/bot/xbin.json": manifest, "apps/bot/backend/main.go": diceMain})
	w.rescan()
	w.srv.CheckPlanWaits()
}

func (w *csWorld) crm(manifest string) {
	w.write(map[string]string{"apps/crm/xbin.json": manifest})
	w.rescan()
	w.srv.CheckPlanWaits()
}

// A binding of a slot the new tile is still to declare is approved on the
// plan's one review and applied by xbind itself the moment the tile's
// manifest declares exactly that slot — once, audited as a line of the
// person's plan, the role the provider granted then its limit.
func TestPlanLineWaitsForItsSlot(t *testing.T) {
	w := slotWorld(t, "bob")
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", slotPlan)
	if got := flags(cs); got != "[] D[1] D[1 2]" {
		t.Fatalf("the lines' flags: %s", got)
	}
	l := cs.Items[2]
	want := []string{
		"applies once apps/bot declares the slot crm; nothing is bound until then",
		"xbin applies it by itself, as you, when apps/bot's manifest declares crm as an http slot — and only that: if it declares anything else it is not bound, and you are told",
		"it waits at most 24 hours after you apply this plan, then lapses",
		"once bound: apps/bot's backend restarts, and its code, and everyone who can change it, can call apps/crm as reader",
	}
	if l.Line != "Bind apps/bot's crm to apps/crm" || l.Blocked != "" || l.Admin || l.NeedsAdmin || l.Later != "" || l.Wait == nil ||
		l.Wait.PlanWait != (delegation.PlanWait{On: "slot", Component: "apps/bot", Slot: "crm", Tile: "apps/crm", Kind: "http", Service: "crm", Role: "reader"}) ||
		strings.Join(l.Effects, "\n") != strings.Join(want, "\n") || l.AfterText != "apps/crm, once apps/bot declares crm" || l.BeforeText != "not bound" ||
		l.Inverse == nil || l.Inverse.Kind != ChangeBindingRemove || l.Pin == "" || len(l.Warnings) != 0 {
		t.Fatalf("the line that waits for its slot, in xbind's words: %+v\n%s", l, strings.Join(l.Effects, "\n"))
	}
	// the agent reads that it waits, and on what — the line's own arguments
	code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("bob"))
	if code != 200 || !strings.Contains(body, `"wait":{"on":"slot","component":"apps/bot","slot":"crm","tile":"apps/crm"`) {
		t.Fatalf("the agent reads: %d %s", code, body)
	}
	// the line is applied only with the lines it needs — the start among them
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[1,3]}`, bob); code != 400 || !strings.Contains(body, "needs line 2") {
		t.Fatalf("the waiting line without its start: %d %s", code, body)
	}
	done := w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
	wait := done.Items[2].Wait
	if results(done) != "applied,applied,waiting" || wait == nil || time.Until(wait.Until) < 23*time.Hour || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("after Apply: %s %s, wait %+v, bound %q", done.State, results(done), wait, w.binding("apps/bot", "crm"))
	}
	// nothing declared yet, or a manifest without the slot: checks change nothing
	w.srv.CheckPlanWaits()
	w.bot(`{"runtime":"go"}`)
	if got := w.set(t, "bob", cs.ID); got.Items[2].Result != delegation.ItemWaiting || got.Items[2].Wait.Held != "" || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("before the tile declares the slot: %s (held %q), bound %q", results(got), got.Items[2].Wait.Held, w.binding("apps/bot", "crm"))
	}
	// the tile's coding agent declares the slot: many looks at once — one binding, one row
	w.write(map[string]string{"apps/bot/xbin.json": botDeclares, "apps/bot/backend/main.go": diceMain})
	w.rescan()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); w.srv.CheckPlanWaits() }()
	}
	wg.Wait()
	w.srv.CheckPlanWaits()
	got := w.set(t, "bob", cs.ID)
	if got.Items[2].Result != delegation.ItemApplied || got.Items[2].Inverse == nil || w.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("once apps/bot declares crm: %s (%s), bound %q", results(got), got.Items[2].Error, w.binding("apps/bot", "crm"))
	}
	ok, refused := w.waitRows(t, "bob", cs.ID)
	if len(ok) != 1 || len(refused) != 0 || ok[0].Class != "changeset:binding.set" || ok[0].Tile != "apps/bot" {
		t.Fatalf("the log of the line that waited: applied %+v, refused %+v — want one row, of bob's plan", ok, refused)
	}
	// the approved role is the binding's limit: a provider that widens its role grants no more through it
	role := func() string { r, _ := w.b.httpBindingRole("apps/bot", "apps/crm"); return r }
	if role() != "reader" || w.b.Reg.Workspace().BindingCaps["apps/bot"]["crm"]["apps/crm"] != "reader" {
		t.Fatalf("the binding grants %q, on record %v", role(), w.b.Reg.Workspace().BindingCaps)
	}
	w.crm(strings.Replace(crmProvides, `"reader"`, `"writer"`, 1))
	if role() != "reader" {
		t.Fatalf("apps/crm now grants writer: the waited binding grants %q", role())
	}
	// it can be undone like any applied line
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/undo", "", bob); code != 200 || !strings.Contains(body, "Unbind apps/bot's crm") {
		t.Fatalf("undo after it applied: %d %s", code, body)
	}
}

// The same for a tile that exists: a binding of a slot it declares nothing
// by waits when an earlier line starts a tile agent in it — and a slot
// declared with no service binds the provider's one http provide.
func TestPlanLineWaitsForAnExistingTilesSlot(t *testing.T) {
	w := slotWorld(t, "bob")
	w.write(map[string]string{"apps/bot/xbin.json": `{"runtime":"go"}`, "apps/bot/backend/main.go": diceMain})
	w.rescan()
	if err := w.b.Users.SetOwner("apps/bot", "user:bob"); err != nil {
		t.Fatal(err)
	}
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", `[{"kind":"agent.start","args":{"tile":"apps/bot","brief":"Goal: read the CRM.","harness":"claude"},"why":"build it"},
		{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm"},"why":"what it reads"}]`)
	l := cs.Items[1]
	if l.Wait == nil || l.Wait.On != "slot" || l.Blocked != "" || l.Admin || !l.Deferred || flags(cs) != "[] D[1]" || l.AfterText != "apps/crm, once apps/bot declares crm" {
		t.Fatalf("an existing tile's slot to be declared: %+v (%s)", l, flags(cs))
	}
	// without the start, it is blocked as ever — with the handler's own words
	alone := w.plan(t, "bob", `[{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm"},"why":"x"}]`)
	if l := alone.Items[0]; l.Wait != nil || l.Blocked != `apps/bot does not request an interface slot "crm" (and exposes none by that name)` {
		t.Fatalf("no start before it: %+v", l)
	}
	done := w.approve(t, cs.ID, `{"items":[1,2]}`, bob)
	if results(done) != "applied,waiting" {
		t.Fatalf("after Apply: %s (%s)", results(done), done.Items[1].Error)
	}
	w.bot(`{"runtime":"go","interfaces":{"crm":{"kind":"http","multi":true}}}`)
	if got := w.set(t, "bob", cs.ID); got.Items[1].Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("a slot of no service, multi: %s (%s; held %q), bound %q", results(got), got.Items[1].Error, got.Items[1].Wait.Held, w.binding("apps/bot", "crm"))
	}
}

// What can't wait for its slot is blocked, with xbind's words for why — and
// where they say to propose it again, it is never offered to Ask an admin.
func TestASlotThatCantWait(t *testing.T) {
	plan := func(provider string, extra ...string) string {
		lines := []string{`{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"}}`, `{"kind":"agent.start","args":{"tile":"apps/bot","brief":"b","harness":"claude"}}`}
		lines = append(lines, extra...)
		return "[" + strings.Join(append(lines, `{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"`+provider+`"}}`), ",") + "]"
	}
	cases := []struct {
		name, user, items, blocked string
		later                      bool
	}{
		{"no start before it", "bob", `[{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"}},{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm"}}]`,
			`apps/bot does not request an interface slot "crm" (and exposes none by that name)`, false},
		{"the start after it", "bob", `[{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"}},{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm"}},{"kind":"agent.start","args":{"tile":"apps/bot","brief":"b","harness":"claude"}}]`,
			`apps/bot does not request an interface slot "crm" (and exposes none by that name)`, false},
		{"a start in another tile", "bob", `[{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"}},{"kind":"agent.start","args":{"tile":"apps/crm","brief":"b","harness":"claude"}},{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm"}}]`,
			`apps/bot does not request an interface slot "crm" (and exposes none by that name)`, false},
		{"several providers", "bob", plan("apps/crm", `{"kind":"tile.create","args":{"template":"tool","path":"apps/t2"}}`) + "",
			"", false}, // (rewritten below: providers list)
		{"a provider with no http provide", "bob", plan("apps/plain"),
			"apps/plain provides no http interface: a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again once apps/plain does", true},
		{"both ends unbuilt", "bob", plan("apps/dice", `{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"}}`, `{"kind":"agent.start","args":{"tile":"apps/dice","brief":"b","harness":"claude"}}`),
			`apps/bot has not declared crm and apps/dice provides nothing yet. To wait for both, say on this line what apps/dice is to provide: "provides": {"service": <a name, such as crm>, "role": <reader if left out>}. Or propose it again, in a plan of its own, once one of them is built`, true},
		{"several http provides", "bob", plan("apps/multi"),
			"apps/multi provides several http services (crm, metrics): a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again, in a plan of its own, once apps/bot declares crm", true},
		{"a provider by instance", "bob", plan("apps/inst"),
			"apps/inst is bound by instance (apps/inst#<instance>) — a plan binds a new tile's http slots, to tiles and to the LLM connector; propose this once the tile exists", false},
		{"an instance named", "bob", plan("apps/crm#a"),
			"apps/crm is bound by instance (apps/crm#<instance>) — a plan binds a new tile's http slots, to tiles and to the LLM connector; propose this once the tile exists", false},
		{"another person's provider (no admin)", "alice", plan("apps/crm"),
			"apps/bot has not declared crm yet, and this binding takes an admin's rights — only a binding you can apply yourself may wait for a tile to be built. Propose it again, in a plan of its own, once apps/bot declares crm", true},
		{"the LLM connector", "bob", plan("xbin:llm"),
			"apps/bot has not declared crm yet, and a binding of the workspace's LLM connector never waits for a tile to be built. Propose it again, in a plan of its own, once apps/bot declares crm", true},
		{"the LLM connector (no admin)", "alice", plan("xbin:llm"),
			"apps/bot has not declared crm yet, and a binding of the workspace's LLM connector never waits for a tile to be built. Propose it again, in a plan of its own, once apps/bot declares crm", true},
	}
	cases[3].items = `[{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"}},{"kind":"agent.start","args":{"tile":"apps/bot","brief":"b","harness":"claude"}},
		{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","providers":["apps/crm","apps/multi"]}}]`
	cases[3].blocked = `apps/bot does not request an interface slot "crm" (and exposes none by that name)`
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := slotWorld(t, "bob")
			w.write(map[string]string{
				"apps/plain/xbin.json": `{"runtime":"go","provides":{"net":{"kind":"net"}}}`,
				"apps/multi/xbin.json": `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader"},"m":{"kind":"http","service":"metrics","role":"reader"}}}`,
				"apps/inst/xbin.json":  `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader","instances":true}}}`,
			})
			w.rescan()
			for tile, owner := range map[string]string{"apps/plain": "user:bob", "apps/multi": "user:bob", "apps/inst": "user:bob"} {
				if err := w.b.Users.SetOwner(tile, owner); err != nil {
					t.Fatal(err)
				}
			}
			_, cred := w.session(c.user)
			cs := w.plan(t, c.user, c.items)
			var l delegation.ChangeItem
			for _, it := range cs.Items {
				if it.Kind == ChangeBindingSet {
					l = it
				}
			}
			if l.Wait != nil || l.Blocked != c.blocked || (l.Later != "") != c.later || c.later && l.Later != c.blocked || !l.Admin {
				t.Fatalf("blocked %q (want %q), later %q, wait %+v, admin %v", l.Blocked, c.blocked, l.Later, l.Wait, l.Admin)
			}
			if c.later && l.NeedsAdmin {
				t.Fatalf("a line xbind says to propose again is offered to an admin: %+v", l)
			}
			if c.later { // the agent reads what to do; asking an admin is refused
				if code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf(c.user)); code != 200 || !strings.Contains(body, `"later":`) {
					t.Fatalf("the agent reads: %d %s", code, body)
				}
				if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/ask", "", cred); code == 200 {
					t.Fatalf("a line xbind can't apply was sent to the admins: %s", body)
				}
			}
		})
	}
}

// The line is pinned to the provider's one http provide as it stood when
// the plan was described: another service or role is another line — the
// approval goes stale; and a warned provider carries its warning, as any
// binding to it does.
func TestASlotWaitIsPinnedToItsProvider(t *testing.T) {
	w := slotWorld(t, "bob")
	p := personP(t, w.partWS, "bob")
	planned := []delegation.PlannedTile{{N: 1, Path: "apps/bot", Template: "blank", Owner: "user:bob", Manifest: []byte(`{}`)}}
	starts := []delegation.PlannedStart{{N: 2, Tile: "apps/bot"}}
	op := delegation.ChangeOp{Kind: ChangeBindingSet, Args: mustJSON(map[string]string{"component": "apps/bot", "slot": "crm", "provider": "apps/crm"})}
	pin := func(manifest string) (string, *delegation.PlanWait) {
		t.Helper()
		w.write(map[string]string{"apps/crm/xbin.json": manifest})
		w.rescan()
		pv, err := w.b.PreviewPlan(p, op, planned, starts)
		if err != nil || pv.Waits == nil || pv.Blocked != "" {
			t.Fatalf("%s: %+v (%v)", manifest, pv, err)
		}
		return pv.Pin, pv.Waits
	}
	base, bw := pin(crmProvides)
	other, ow := pin(`{"runtime":"go","provides":{"api":{"kind":"http","service":"crm2","role":"reader"}}}`)
	wider, ww := pin(`{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"writer"}}}`)
	none, nw := pin(`{"runtime":"go","provides":{"api":{"kind":"http"}}}`)
	if base == other || base == wider || base == none || other == wider || ow.Service != "crm2" || ww.Role != "writer" || nw.Service != "" || nw.Role != "reader" || bw.Role != "reader" {
		t.Fatalf("pins %s %s %s %s; waits %+v %+v %+v %+v", base, other, wider, none, bw, ow, ww, nw)
	}
	// described with one role, approved after the provider changed it: stale, nothing waits
	w.crm(crmProvides)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", slotPlan)
	w.crm(strings.Replace(crmProvides, `"reader"`, `"writer"`, 1))
	done := w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
	if results(done) != "applied,applied,stale" || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("a provider that changed its role between the review and Apply: %s (%s)", results(done), done.Items[2].Error)
	}
	// a provider that holds a workspace power: the warning, as on any binding to it
	w.crm(crmProvides)
	w.grantsAdd(t, registry.Grant{From: "apps/crm", Target: "xbin", Role: "admin"})
	warned := w.plan(t, "bob", strings.Replace(slotPlan, "apps/bot", "apps/bot2", -1))
	if l := warned.Items[2]; l.Wait == nil || len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "apps/crm holds xbin: whatever its API does with that, apps/bot2 can now ask it to do") {
		t.Fatalf("a warned provider: %+v", l)
	}
}

// A tile that declares something else than was approved — an endpoint of
// that name, another kind or service — or a provider that no longer
// provides what it was pinned to is not bound: the line stays waiting,
// says why once, and applies when both are as approved.
func TestASlotWaitBindsOnlyWhatWasApproved(t *testing.T) {
	for name, c := range map[string]struct{ bot, crm, held string }{
		"an endpoint by that name": {`{"runtime":"go","exposes":{"crm":{"kind":"http","paths":["/*"]}}}`, crmProvides,
			"apps/bot declares crm as an endpoint for the outside: what you approved is an http slot bound to apps/crm"},
		"another kind": {`{"runtime":"go","interfaces":{"crm":{"kind":"net"}}}`, crmProvides,
			"apps/bot declares crm as a net slot: what you approved is an http slot bound to apps/crm"},
		"another service": {`{"runtime":"go","interfaces":{"crm":{"kind":"http","service":"mcp"}}}`, crmProvides,
			`apps/bot declares crm for the service "mcp": what you approved is a slot bound to apps/crm, which provides crm`},
		"a second http provide": {botDeclares, `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader"},"m":{"kind":"http","service":"metrics","role":"reader"}}}`,
			"apps/crm no longer provides what it did when you approved this (it provides 2 http interfaces now, not one): nothing is bound"},
		"another role": {botDeclares, strings.Replace(crmProvides, `"reader"`, `"writer"`, 1),
			`apps/crm no longer provides what it did when you approved this (it grants the role "writer" now, not reader): nothing is bound`},
		"by instance": {botDeclares, `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader","instances":true}}}`,
			"apps/crm no longer provides what it did when you approved this (it is bound by instance now): nothing is bound"},
		"no http provide": {botDeclares, `{"runtime":"go"}`,
			"apps/crm no longer provides what it did when you approved this (it provides no http interface now): nothing is bound"},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, cs := slotWaitWorld(t, "bob")
			w.write(map[string]string{"apps/crm/xbin.json": c.crm})
			w.bot(c.bot)
			w.srv.CheckPlanWaits() // a second look says nothing again
			got := w.set(t, "bob", cs.ID).Items[2]
			if got.Result != delegation.ItemWaiting || got.Wait.Held != c.held || w.binding("apps/bot", "crm") != "" {
				t.Fatalf("result %s, held %q (want %q), bound %q", got.Result, got.Wait.Held, c.held, w.binding("apps/bot", "crm"))
			}
			if ok, refused := w.waitRows(t, "bob", cs.ID); len(ok) != 0 || len(refused) != 1 || refused[0].Refused != c.held {
				t.Fatalf("the log: applied %+v, refused %+v — want it said once", ok, refused)
			}
			// the agent reads one fixed sentence of it
			if code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("bob")); code != 200 || strings.Contains(strings.ReplaceAll(body, "\\\"", "\""), c.held) ||
				!strings.Contains(body, `"held":"the tile declared something other than what was approved"`) {
				t.Fatalf("the agent reads: %d %s", code, body)
			}
			w.write(map[string]string{"apps/crm/xbin.json": crmProvides})
			w.bot(botDeclares)
			if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemApplied || got.Wait.Held != "" || w.binding("apps/bot", "crm") != "apps/crm" {
				t.Fatalf("once both are as approved: %s (%s) held %q bound %q", got.Result, got.Error, got.Wait.Held, w.binding("apps/bot", "crm"))
			}
		})
	}
}

// What ends a slot wait: either tile gone or made again, its time, its
// person, their agent's end, the slot bound by someone meanwhile. A pause
// waits it out.
func TestASlotWaitEnds(t *testing.T) {
	type world struct {
		*csWorld
		cred func(*http.Request)
		cs   delegation.ChangeSet
	}
	cases := []struct {
		name      string
		end       func(t *testing.T, w world)
		want, why string
	}{
		{"it lapses after 24 hours", func(t *testing.T, w world) {
			if _, err := w.store.UpdateChangeSet("bob", w.cs.ID, func(c *delegation.ChangeSet) error {
				x := *c.Items[2].Wait
				x.Until = time.Now().Add(-time.Minute)
				c.Items[2].Wait = &x
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}, delegation.ItemLapsed, "apps/bot did not declare the slot crm within 24 hours of the plan being applied: nothing was bound"},
		{"the person takes the plan back", func(t *testing.T, w world) {
			if code, body := w.do("POST", "/delegate/changesets/"+w.cs.ID+"/reject", "", w.cred); code != 200 {
				t.Fatalf("reject: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "you cancelled it"},
		{"the person undoes the plan", func(t *testing.T, w world) {
			w.do("POST", "/delegate/changesets/"+w.cs.ID+"/undo", "", w.cred)
		}, delegation.ItemCancelled, "you undid the plan"},
		{"workspace agents are switched off", func(t *testing.T, w world) {
			if code, body := w.do("PUT", "/delegate/workspace", `{"enabled":false}`, w.cred); code != 200 {
				t.Fatalf("off: %d %s", code, body)
			}
			if code, body := w.do("PUT", "/delegate/workspace", `{"enabled":true}`, w.cred); code != 200 {
				t.Fatalf("on: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "your workspace agent was stopped"},
		{"the provider is deleted", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "crm")); err != nil {
				t.Fatal(err)
			}
			w.rescan()
		}, delegation.ItemCancelled, "apps/crm no longer exists"},
		{"the tile is deleted", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "bot")); err != nil {
				t.Fatal(err)
			}
			w.rescan()
			w.srv.CheckPlanWaits()
		}, delegation.ItemCancelled, "apps/bot no longer exists"},
		{"the provider is deleted and made again", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "crm")); err != nil {
				t.Fatal(err)
			}
			w.write(map[string]string{"apps/crm/xbin.json": crmProvides, "apps/crm/backend/main.go": diceMain})
			w.rescan()
		}, delegation.ItemCancelled, "apps/crm was deleted and made again since you approved this — it is another tile"},
		{"the tile is deleted and made again", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "bot")); err != nil {
				t.Fatal(err)
			}
			w.write(map[string]string{"apps/bot/xbin.json": `{"runtime":"go"}`})
			w.rescan()
		}, delegation.ItemCancelled, "apps/bot was deleted and made again since you approved this — it is another tile"},
		{"the slot is bound by someone meanwhile", func(t *testing.T, w world) {
			// the slot is there before xbind looks: bob binds it by hand to another tile first
			w.write(map[string]string{"apps/other/xbin.json": crmProvides, "apps/other/backend/main.go": diceMain,
				"apps/bot/xbin.json": botDeclares, "apps/bot/backend/main.go": diceMain})
			w.rescan()
			if code, body := w.do("POST", "/bindings", `{"component":"apps/bot","slot":"crm","provider":"apps/other"}`, w.cred); code != 200 {
				t.Fatalf("bind: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "apps/bot's crm was bound by someone since you approved this: nothing was changed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cw, cred, cs := slotWaitWorld(t, "bob")
			c.end(t, world{cw, cred, cs})
			before := cw.binding("apps/bot", "crm")
			if _, err := os.Stat(filepath.Join(cw.b.Reg.Root, "apps", "bot")); err == nil {
				cw.bot(botDeclares)
			} else {
				cw.srv.CheckPlanWaits()
			}
			got := cw.set(t, "bob", cs.ID).Items[2]
			if got.Result != c.want || !strings.Contains(got.Error, c.why) || cw.binding("apps/bot", "crm") != before {
				t.Fatalf("result %s (%q), want %s (%q); the slot: %q, was %q", got.Result, got.Error, c.want, c.why, cw.binding("apps/bot", "crm"), before)
			}
			if ok, _ := cw.waitRows(t, "bob", cs.ID); len(ok) != 0 {
				t.Fatalf("an ended line was applied: %+v", ok)
			}
			cw.srv.CheckPlanWaits()
			if again := cw.set(t, "bob", cs.ID).Items[2]; again.Result != c.want {
				t.Fatalf("after another look: %s", again.Result)
			}
		})
	}
	// paused, it neither applies nor ends; resumed, it applies
	w, bob, cs := slotWaitWorld(t, "bob")
	if code, body := w.do("PUT", "/delegate/state", `{"paused":true}`, bob); code != 200 {
		t.Fatalf("pause: %d %s", code, body)
	}
	w.bot(botDeclares)
	if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemWaiting || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("while paused: %s, bound %q", got.Result, w.binding("apps/bot", "crm"))
	}
	if code, body := w.do("PUT", "/delegate/state", `{"paused":false}`, bob); code != 200 {
		t.Fatalf("resume: %d %s", code, body)
	}
	w.srv.CheckPlanWaits()
	if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("after the resume: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/bot", "crm"))
	}
}

// A tile agent that acts without asking can declare the slot before the
// apply reaches the binding: the line is judged as it was approved — a line
// that waits — and bound at once if the tile declares exactly that; never
// stale for being early. One whose provider declared another role in that
// moment is not bound.
func TestASlotDeclaredBeforeApplyReachedIt(t *testing.T) {
	for _, c := range []struct{ manifest, want string }{{botDeclares, "applied"}, {`{"runtime":"go","interfaces":{"crm":{"kind":"http"}}}`, "applied"}} {
		w := slotWorld(t, "bob")
		_, bob := w.session("bob")
		w.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
			w.write(map[string]string{"apps/bot/xbin.json": c.manifest, "apps/bot/backend/main.go": diceMain}) // the coding agent, quick
			w.rescan()
			return "sess-1", 200, ""
		}
		cs := w.plan(t, "bob", slotPlan)
		done := w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
		w.srv.CheckPlanWaits()
		got := w.set(t, "bob", cs.ID)
		if got.Items[2].Result != c.want || w.binding("apps/bot", "crm") != "apps/crm" {
			t.Fatalf("a slot declared early (%s): %s (%s; apply answered %s), bound %q", c.manifest, results(got), got.Items[2].Error, results(done), w.binding("apps/bot", "crm"))
		}
		if ok, refused := w.waitRows(t, "bob", cs.ID); len(ok) != 1 || len(refused) != 0 {
			t.Fatalf("the log: applied %+v, refused %+v — want one row, of bob's plan", ok, refused)
		}
		if w.b.Reg.Workspace().BindingCaps["apps/bot"]["crm"]["apps/crm"] != "reader" {
			t.Fatalf("an early slot's binding keeps the approved role too: %v", w.b.Reg.Workspace().BindingCaps)
		}
	}
	// …and a provider that declared another role in the same moment: judged as a waiting line — held, not bound
	w := slotWorld(t, "bob")
	_, bob := w.session("bob")
	w.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
		w.write(map[string]string{"apps/bot/xbin.json": botDeclares, "apps/bot/backend/main.go": diceMain,
			"apps/crm/xbin.json": strings.Replace(crmProvides, `"reader"`, `"admin"`, 1)})
		w.rescan()
		return "sess-1", 200, ""
	}
	cs := w.plan(t, "bob", slotPlan)
	w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
	w.srv.CheckPlanWaits()
	if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemWaiting || !strings.Contains(got.Wait.Held, `it grants the role "admin" now, not reader`) || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("an early slot whose provider widened its role: %s (%s; held %q), bound %q", got.Result, got.Error, got.Wait.Held, w.binding("apps/bot", "crm"))
	}
}

// An admin's own line may wait (D279 as amended): a binding between their
// agent-made tile and one the workspace owns takes an admin's rights, and
// they can apply it themselves — on Apply's recent sign-in, as any admin
// line, and again with their rights when it binds. Someone who is no
// longer an admin then gets nothing bound; a personal line that came to
// need an admin's rights is never applied with them.
func TestAnAdminsOwnSlotWait(t *testing.T) {
	const adminWords = "it is applied as you, with an admin's rights, only if you still have them then"
	// owner: apps/crm's — the workspace's, as an admin's own hands make one (resolveCreateOwner), or an org's
	setup := func(t *testing.T, owner string) (*csWorld, func(*http.Request), delegation.ChangeSet) {
		t.Helper()
		w := startingWorld(t)
		w.write(map[string]string{"apps/crm/xbin.json": crmProvides, "apps/crm/backend/main.go": diceMain})
		w.rescan()
		if err := w.b.Users.SetOwner("apps/crm", owner); err != nil {
			t.Fatal(err)
		}
		sid, bob := w.session("bob")
		w.a.TestAgeSession(sid, 11*time.Minute, 0)
		cs := w.plan(t, "bob", slotPlan)
		l := cs.Items[2]
		if l.Wait == nil || !l.Admin || l.NeedsAdmin || l.Blocked != "" || l.Later != "" || len(l.Effects) != 5 || l.Effects[3] != adminWords ||
			!strings.HasPrefix(l.Effects[4], "once bound: apps/bot's backend restarts") || flags(cs) != "[] D[1] AD[1 2]" {
			t.Fatalf("an admin's own slot wait: %+v (%s)\n%s", l, flags(cs), strings.Join(l.Effects, "\n"))
		}
		// the step-up is asked at Apply, as for any admin line
		if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[1,2,3]}`, bob); code != 403 || !strings.Contains(body, `"stepUp":"password"`) {
			t.Fatalf("an admin's waiting line on an old sign-in: %d %s", code, body)
		}
		done := w.approve(t, cs.ID, `{"items":[1,2,3],"password":"password1"}`, bob)
		if results(done) != "applied,applied,waiting" {
			t.Fatalf("after Apply: %s (%s)", results(done), done.Items[2].Error)
		}
		return w, bob, w.set(t, "bob", cs.ID)
	}
	t.Run("it applies", func(t *testing.T) {
		w, _, cs := setup(t, "")
		w.bot(botDeclares)
		if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm" ||
			w.b.Reg.Workspace().BindingCaps["apps/bot"]["crm"]["apps/crm"] != "reader" {
			t.Fatalf("an admin's own slot wait: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/bot", "crm"))
		}
	})
	t.Run("an admin no more", func(t *testing.T) {
		// an org's tile bob reads as one of its members: what is said of it is why the line ends
		w, _, cs := setup(t, "org:fin")
		if _, err := w.b.Users.UpsertOrg(users.Org{ID: "fin", Name: "Finance", Members: []users.Member{{ID: "carol", Level: users.LevelRead}, {ID: "bob", Level: users.LevelRead}}}); err != nil {
			t.Fatal(err)
		}
		u, _ := w.b.Users.Get("bob")
		u.Role = users.RoleUser
		if _, err := w.b.Users.Upsert(*u, ""); err != nil {
			t.Fatal(err)
		}
		w.bot(botDeclares)
		got := w.set(t, "bob", cs.ID).Items[2]
		if got.Result != delegation.ItemCancelled || w.binding("apps/bot", "crm") != "" {
			t.Fatalf("a demoted admin's waiting line: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/bot", "crm"))
		}
		if got.Error != "you no longer have the rights this line was approved with: nothing was bound" {
			t.Fatalf("why it ended: %q", got.Error)
		}
	})
	t.Run("a request to the admins", func(t *testing.T) {
		// never made one; one found on disk all the same ends, unbound
		w, _, cs := setup(t, "")
		if _, err := w.store.UpdateChangeSet("bob", cs.ID, func(c *delegation.ChangeSet) error { c.From = "alice"; return nil }); err != nil {
			t.Fatal(err)
		}
		w.bot(botDeclares)
		if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemCancelled || got.Error != "a line of a request to the admins doesn't wait: nothing was bound" || w.binding("apps/bot", "crm") != "" {
			t.Fatalf("a request's waiting line: %s (%q), bound %q", got.Result, got.Error, w.binding("apps/bot", "crm"))
		}
	})
	t.Run("a personal line that came to need an admin", func(t *testing.T) {
		w := slotWorld(t, "bob")
		_, bob := w.session("bob")
		cs := w.plan(t, "bob", slotPlan)
		if l := cs.Items[2]; l.Admin || l.Wait == nil {
			t.Fatalf("bob's own tiles: %+v", l)
		}
		if err := w.b.Users.SetOwner("apps/crm", ""); err != nil { // the workspace's now
			t.Fatal(err)
		}
		done := w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
		if got := done.Items[2]; got.Result != delegation.ItemFailed || !strings.Contains(got.Error, "this now takes an admin's rights") {
			t.Fatalf("a personal line that needs an admin's rights at Apply: %s (%s)", got.Result, got.Error)
		}
	})
	// the wire form of a provide wait is as it was before slot waits: no "on"
	pw, _, pcs := waitWorld(t, "bob")
	raw, _ := json.Marshal(pcs.Items[3].Wait)
	if strings.Contains(string(raw), `"on"`) || pcs.Items[3].Wait.SlotWait() {
		t.Fatalf("a provide wait's wire form: %s", raw)
	}
	pw.dice(diceProvides)
	if got := pw.set(t, "bob", pcs.ID).Items[3]; got.Result != delegation.ItemApplied {
		t.Fatalf("a provide wait applies as before: %s (%s)", got.Result, got.Error)
	}
}
