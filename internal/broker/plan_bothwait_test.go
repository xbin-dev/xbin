package broker

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// The plan "two new tiles where one calls the other" makes (D336): both
// tiles, both tile agents — and a binding between them that says what the
// provider is to provide, while neither has declared its end yet.
const bothPlan = `[
	{"kind":"tile.create","args":{"template":"blank","path":"apps/bot"},"why":"the bot's tile"},
	{"kind":"agent.start","args":{"tile":"apps/bot","brief":"Goal: a bot that reads the CRM.","harness":"claude"},"why":"build it"},
	{"kind":"tile.create","args":{"template":"blank","path":"apps/crm"},"why":"the CRM's tile"},
	{"kind":"agent.start","args":{"tile":"apps/crm","brief":"Goal: a CRM.","harness":"claude"},"why":"build it"},
	{"kind":"binding.set","args":{"component":"apps/bot","slot":"crm","provider":"apps/crm","provides":{"service":"crm"}},"why":"what it reads"}]`

// bothWaitWorld is startingWorld with bothPlan applied by user — its
// binding waiting for both tiles.
func bothWaitWorld(t *testing.T, user string) (*csWorld, func(*http.Request), delegation.ChangeSet) {
	t.Helper()
	w := startingWorld(t)
	_, cred := w.session(user)
	cs := w.plan(t, user, bothPlan)
	done := w.approve(t, cs.ID, `{"items":[1,2,3,4,5]}`, cred)
	if results(done) != "applied,applied,applied,applied,waiting" || done.State != delegation.SetApplied {
		t.Fatalf("the plan applied: %s %s (%s)", done.State, results(done), done.Items[4].Error)
	}
	return w, cred, w.set(t, user, cs.ID)
}

// A binding between two tiles neither of which is built yet, that says what
// the provider is to provide, is approved on the plan's one review and
// applied by xbind itself once BOTH manifests declare exactly that — once,
// audited as a line of the person's plan, the approved role its limit.
func TestPlanLineWaitsForBothEnds(t *testing.T) {
	w := startingWorld(t)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", bothPlan)
	if got := flags(cs); got != "[] D[1] [] D[3] D[1 2 3 4]" {
		t.Fatalf("the lines' flags: %s", got)
	}
	l := cs.Items[4]
	want := []string{
		"applies once apps/bot declares the slot crm and apps/crm provides crm for the role reader; nothing is bound until then",
		"xbin applies it by itself, as you, when apps/bot's manifest declares crm as an http slot and apps/crm's declares crm, for the role reader, as its one http interface — and only that: if either declares anything else it is not bound, and you are told",
		"it waits at most 24 hours after you apply this plan, then lapses",
		"once bound: apps/bot's backend restarts, and its code, and everyone who can change it, can call apps/crm as reader",
	}
	if l.Line != "Bind apps/bot's crm to apps/crm" || l.Blocked != "" || l.Admin || l.NeedsAdmin || l.Later != "" || l.Wait == nil ||
		l.Wait.PlanWait != (delegation.PlanWait{On: "both", Component: "apps/bot", Slot: "crm", Tile: "apps/crm", Kind: "http", Service: "crm", Role: "reader"}) ||
		strings.Join(l.Effects, "\n") != strings.Join(want, "\n") || l.AfterText != "apps/crm, once apps/bot declares crm and apps/crm provides crm" || l.BeforeText != "not bound" ||
		l.Inverse == nil || l.Inverse.Kind != ChangeBindingRemove || l.Pin == "" || len(l.Warnings) != 0 || l.Pickable {
		t.Fatalf("the line that waits for both ends, in xbind's words: %+v\n%s", l, strings.Join(l.Effects, "\n"))
	}
	// the agent reads that it waits, and on what — the line's own arguments
	code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("bob"))
	if code != 200 || !strings.Contains(body, `"wait":{"on":"both","component":"apps/bot","slot":"crm","tile":"apps/crm","kind":"http","service":"crm","role":"reader"`) {
		t.Fatalf("the agent reads: %d %s", code, body)
	}
	// it takes no pick: its provider is pinned to what the line says (D280)
	if code, body := w.do("GET", "/delegate/changesets/"+cs.ID+"/choices?n=5", "", bob); code != 400 || !strings.Contains(body, "says what its provider is to provide takes no pick") {
		t.Fatalf("a pick of a both-ends line: %d %s", code, body)
	}
	// it is applied only with every line it needs — both starts among them
	for _, items := range []string{`[1,2,3,5]`, `[1,3,4,5]`} {
		if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":`+items+`}`, bob); code != 400 || !strings.Contains(body, "needs line") {
			t.Fatalf("the waiting line without a start (%s): %d %s", items, code, body)
		}
	}
	done := w.approve(t, cs.ID, `{"items":[1,2,3,4,5]}`, bob)
	wait := done.Items[4].Wait
	if results(done) != "applied,applied,applied,applied,waiting" || wait == nil || time.Until(wait.Until) < 23*time.Hour || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("after Apply: %s %s, wait %+v, bound %q", done.State, results(done), wait, w.binding("apps/bot", "crm"))
	}
	// one end declared, then the other: it waits on, unheld, until both are
	w.bot(botDeclares)
	if got := w.set(t, "bob", cs.ID).Items[4]; got.Result != delegation.ItemWaiting || got.Wait.Held != "" || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("the slot declared, nothing provided yet: %s (held %q), bound %q", got.Result, got.Wait.Held, w.binding("apps/bot", "crm"))
	}
	// the provider's coding agent declares the provide: many looks at once — one binding, one row
	w.write(map[string]string{"apps/crm/xbin.json": crmProvides, "apps/crm/backend/main.go": diceMain})
	w.rescan()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); w.srv.CheckPlanWaits() }()
	}
	wg.Wait()
	w.srv.CheckPlanWaits()
	got := w.set(t, "bob", cs.ID)
	if got.Items[4].Result != delegation.ItemApplied || got.Items[4].Inverse == nil || w.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("once both declare it: %s (%s), bound %q", results(got), got.Items[4].Error, w.binding("apps/bot", "crm"))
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
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/undo", "", bob); code != 200 || !strings.Contains(body, "Unbind apps/bot's crm") {
		t.Fatalf("undo after it applied: %d %s", code, body)
	}
	// the other order: the provide first, then the slot — and a slot of no service
	w2, _, cs2 := bothWaitWorld(t, "bob")
	w2.crm(crmProvides)
	if got := w2.set(t, "bob", cs2.ID).Items[4]; got.Result != delegation.ItemWaiting || got.Wait.Held != "" {
		t.Fatalf("provided, the slot not declared yet: %s (held %q)", got.Result, got.Wait.Held)
	}
	w2.bot(`{"runtime":"go","interfaces":{"crm":{"kind":"http"}}}`)
	if got := w2.set(t, "bob", cs2.ID).Items[4]; got.Result != delegation.ItemApplied || w2.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("the slot of no service, after the provide: %s (%s), bound %q", got.Result, got.Error, w2.binding("apps/bot", "crm"))
	}
}

// Every way a line that says what its provider is to provide is described:
// a both-ends wait, the slot wait it is when the provider stands already,
// or blocked with xbind's words for why — "later" where the agent is to
// read them (to mend the line, or to propose it again), never offered to
// Ask an admin.
func TestABothEndsLinesPreview(t *testing.T) {
	w := slotWorld(t, "bob")
	w.write(map[string]string{
		"apps/plain/xbin.json":    `{"runtime":"go","provides":{"net":{"kind":"net"}}}`,
		"apps/multi/xbin.json":    `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader"},"m":{"kind":"http","service":"metrics","role":"reader"}}}`,
		"apps/inst/xbin.json":     `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader","instances":true}}}`,
		"apps/other/xbin.json":    `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm2","role":"reader"}}}`,
		"apps/empty/xbin.json":    `{"runtime":"go"}`,
		"apps/ws/xbin.json":       `{"runtime":"go"}`,
		"apps/declared/xbin.json": `{"runtime":"go","interfaces":{"crm":{"kind":"http","service":"mcp"}}}`,
		"apps/open/xbin.json":     `{"runtime":"go","interfaces":{"crm":{"kind":"http","multi":true}}}`,
	})
	w.rescan()
	for tile, owner := range map[string]string{"apps/plain": "user:bob", "apps/multi": "user:bob", "apps/inst": "user:bob", "apps/other": "user:bob", "apps/empty": "user:bob",
		"apps/ws": "", "apps/declared": "user:bob", "apps/open": "user:bob"} {
		if err := w.b.Users.SetOwner(tile, owner); err != nil {
			t.Fatal(err)
		}
	}
	planned := func(user string) []delegation.PlannedTile {
		return []delegation.PlannedTile{{N: 1, Path: "apps/bot", Template: "blank", Owner: "user:" + user, Manifest: []byte(`{}`)},
			{N: 3, Path: "apps/new", Template: "blank", Owner: "user:" + user, Manifest: []byte(`{}`)}}
	}
	start := func(tiles ...string) []delegation.PlannedStart {
		var out []delegation.PlannedStart
		for i, t := range tiles {
			out = append(out, delegation.PlannedStart{N: 2 + 2*i, Tile: t})
		}
		return out
	}
	const provides = `"provides":{"service":"crm"}`
	line := func(component, provider, extra string) string {
		s := `{"component":"` + component + `","slot":"crm","provider":"` + provider + `"`
		if extra != "" {
			s += "," + extra
		}
		return s + "}"
	}
	cases := []struct {
		name, user, args string
		starts           []delegation.PlannedStart
		on, blocked, err string // on: the wait's kind when it waits
		later, admin     bool
	}{
		{name: "both tiles a tile agent's", user: "bob", args: line("apps/bot", "apps/new", provides), starts: start("apps/bot", "apps/new"), on: "both"},
		{name: "a tile that exists, still to provide", user: "bob", args: line("apps/bot", "apps/empty", provides), starts: start("apps/bot", "apps/empty"), on: "both"},
		{name: "a provider that provides it already", user: "bob", args: line("apps/bot", "apps/crm", provides), starts: start("apps/bot", "apps/crm"), on: "both"},
		{name: "a slot declared as it waits for", user: "bob", args: line("apps/open", "apps/new", provides), starts: start("apps/open", "apps/new"), on: "both"},
		{name: "an admin's own", user: "bob", args: line("apps/bot", "apps/ws", provides), starts: start("apps/bot", "apps/ws"), on: "both", admin: true},
		{name: "no start in the provider, which provides it", user: "bob", args: line("apps/bot", "apps/crm", provides), starts: start("apps/bot"), on: "slot"},
		{name: "no provides, both unbuilt", user: "bob", args: line("apps/bot", "apps/new", ""), starts: start("apps/bot", "apps/new"), later: true,
			blocked: `apps/bot has not declared crm and apps/new provides nothing yet. To wait for both, say on this line what apps/new is to provide: "provides": {"service": <a name, such as crm>, "role": <reader if left out>}. Or propose it again, in a plan of its own, once one of them is built`},
		{name: "no start in the provider, which provides nothing", user: "bob", args: line("apps/bot", "apps/new", provides), starts: start("apps/bot"), later: true,
			blocked: "apps/new provides no http interface: a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again once apps/new does"},
		{name: "no start in the tile", user: "bob", args: line("apps/bot", "apps/new", provides), starts: start("apps/new"),
			blocked: `apps/bot does not request an interface slot "crm" (and exposes none by that name)`},
		{name: "a binding of what stands", user: "bob", args: line("apps/open", "apps/crm", provides), later: true, blocked: providesNoWait},
		{name: "several providers", user: "bob", args: `{"component":"apps/bot","slot":"crm","providers":["apps/new","apps/crm"],` + provides + `}`, starts: start("apps/bot", "apps/new"), later: true,
			blocked: "a line that says what its provider is to provide binds that one provider: put the others on a line of their own"},
		{name: "an instance named", user: "bob", args: line("apps/bot", "apps/new#a", provides), starts: start("apps/bot", "apps/new"),
			blocked: "apps/new is bound by instance (apps/new#<instance>) — a plan binds a new tile's http slots, to tiles and to the LLM connector; propose this once the tile exists"},
		{name: "its own provider", user: "bob", args: line("apps/bot", "apps/bot", provides), starts: start("apps/bot"), blocked: "a component can't be its own provider"},
		{name: "the LLM connector", user: "bob", args: line("apps/bot", "xbin:llm", provides), starts: start("apps/bot"), later: true,
			blocked: "apps/bot has not declared crm yet, and a binding of the workspace's LLM connector never waits for a tile to be built. Propose it again, in a plan of its own, once apps/bot declares crm"},
		{name: "a provider of another service", user: "bob", args: line("apps/bot", "apps/other", provides), starts: start("apps/bot", "apps/other"), later: true,
			blocked: `apps/other provides something else already (it provides the service "crm2"), not what this line says it is to provide (crm for the role reader): leave "provides" out, or say what apps/other provides`},
		{name: "a provider of another role", user: "bob", args: line("apps/bot", "apps/crm", `"provides":{"service":"crm","role":"writer"}`), starts: start("apps/bot", "apps/crm"), later: true,
			blocked: `apps/crm provides something else already (it grants the role "reader"), not what this line says it is to provide (crm for the role writer): leave "provides" out, or say what apps/crm provides`},
		{name: "a provider by instance", user: "bob", args: line("apps/bot", "apps/inst", provides), starts: start("apps/bot", "apps/inst"), later: true,
			blocked: `apps/inst provides something else already (it is bound by instance), not what this line says it is to provide (crm for the role reader): leave "provides" out, or say what apps/inst provides`},
		{name: "a provider of several http services", user: "bob", args: line("apps/bot", "apps/multi", provides), starts: start("apps/bot", "apps/multi"), later: true,
			blocked: "apps/multi provides several http services (crm, metrics): a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again, in a plan of its own, once apps/bot declares crm"},
		{name: "not what the provider provides, no start in it", user: "bob", args: line("apps/bot", "apps/crm", `"provides":{"service":"crm2"}`), starts: start("apps/bot"), later: true,
			blocked: `apps/crm provides crm for the role reader, not what this line says it is to provide (crm2 for the role reader): leave "provides" out, or say what apps/crm provides`},
		{name: "a slot declared otherwise", user: "bob", args: line("apps/declared", "apps/new", provides), starts: start("apps/declared", "apps/new"), later: true,
			blocked: `apps/declared declares crm already: "provides" is for a slot still to be declared, bound ahead to a provider a tile agent of this plan is still to build — leave it out, and the slot is bound to what apps/new provides`},
		{name: "another person's provider (no admin)", user: "alice", args: line("apps/bot", "apps/empty", provides), starts: start("apps/bot", "apps/empty"), later: true,
			blocked: "this binding waits for apps/bot and apps/empty to be built, and it takes an admin's rights — only a binding you can apply yourself may wait for a tile to be built. Propose it again, in a plan of its own, once both are built"},
		{name: "a provide of no service", user: "bob", args: line("apps/bot", "apps/new", `"provides":{"role":"reader"}`), starts: start("apps/bot", "apps/new"), err: "provides names the service"},
		{name: "a service that is no name", user: "bob", args: line("apps/bot", "apps/new", `"provides":{"service":"crm crm"}`), starts: start("apps/bot", "apps/new"), err: "provides.service is not a name"},
		{name: "a role that is no name", user: "bob", args: line("apps/bot", "apps/new", `"provides":{"service":"crm","role":"read\ner"}`), starts: start("apps/bot", "apps/new"), err: "provides.role is not a name"},
		{name: "a provides of another shape", user: "bob", args: line("apps/bot", "apps/new", `"provides":{"service":"crm","kind":"http"}`), starts: start("apps/bot", "apps/new"), err: "don't parse"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := personP(t, w.partWS, c.user)
			pv, err := w.b.PreviewPlan(p, delegation.ChangeOp{Kind: ChangeBindingSet, Args: []byte(c.args)}, planned(c.user), c.starts)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.on != "" {
				if pv.Waits == nil || pv.Waits.On != c.on || pv.Blocked != "" || pv.Later != "" || pv.Admin != c.admin || pv.Pin == "" || !pv.Deferred || pv.Waits.Service != "crm" || pv.Waits.Role != "reader" {
					t.Fatalf("want a %q wait (admin %v): %+v", c.on, c.admin, pv)
				}
				if c.admin && !slices.Contains(pv.Effects, adminWaitWords) {
					t.Fatalf("an admin's own both-ends wait says its rights are read again: %q", pv.Effects)
				}
				if c.on == "both" && !(slices.Contains(pv.Uses, c.starts[0].N) && slices.Contains(pv.Uses, c.starts[1].N)) {
					t.Fatalf("a both-ends wait needs both starts: %v", pv.Uses)
				}
				return
			}
			if pv.Waits != nil || pv.Blocked != c.blocked || (pv.Later != "") != c.later || c.later && pv.Later != c.blocked || !pv.Admin {
				t.Fatalf("blocked %q\n    want %q\nlater %q, wait %+v, admin %v", pv.Blocked, c.blocked, pv.Later, pv.Waits, pv.Admin)
			}
		})
	}
	// pinned to the provide as the line says it: another service or role is another line
	p := personP(t, w.partWS, "bob")
	pin := func(provides string) string {
		pv, _ := w.b.PreviewPlan(p, delegation.ChangeOp{Kind: ChangeBindingSet, Args: []byte(line("apps/bot", "apps/new", provides))}, planned("bob"), start("apps/bot", "apps/new"))
		return pv.Pin
	}
	if a, b, c, d := pin(provides), pin(`"provides":{"service":"crm","role":"reader"}`), pin(`"provides":{"service":"crm","role":"writer"}`), pin(`"provides":{"service":"crm2"}`); a == "" || a != b || a == c || a == d || c == d {
		t.Fatalf("pins: %s %s %s %s", a, b, c, d)
	}
	// a remove takes no provides
	if _, err := w.b.PreviewPlan(p, delegation.ChangeOp{Kind: ChangeBindingRemove, Args: []byte(`{"component":"apps/bot","slot":"crm",` + provides + `}`)}, planned("bob"), start("apps/bot")); err == nil {
		t.Fatal("binding.remove took a provides")
	}
	// through the API, for a person who is no admin: the words reach the agent (later), and nothing is offered to an admin
	_, cred := w.session("alice")
	cs := w.plan(t, "alice", `[{"kind":"tile.create","args":{"template":"blank","path":"apps/a1"}},{"kind":"agent.start","args":{"tile":"apps/a1","brief":"b","harness":"claude"}},
		{"kind":"tile.create","args":{"template":"blank","path":"apps/a2"}},{"kind":"agent.start","args":{"tile":"apps/a2","brief":"b","harness":"claude"}},
		{"kind":"binding.set","args":{"component":"apps/a1","slot":"crm","provider":"apps/a2"}},
		{"kind":"binding.set","args":{"component":"apps/a1","slot":"mail","provider":"apps/a2","provides":{"service":"mail"}}}]`)
	if l := cs.Items[4]; l.Wait != nil || l.NeedsAdmin || !strings.Contains(l.Later, `To wait for both, say on this line what apps/a2 is to provide`) {
		t.Fatalf("both unbuilt, no provides, for a person who is no admin: %+v", l)
	}
	if l := cs.Items[5]; l.Wait == nil || l.Wait.On != "both" || l.Admin || l.Blocked != "" {
		t.Fatalf("her own both-ends wait: %+v", l)
	}
	if code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("alice")); code != 200 || !strings.Contains(body, `To wait for both`) {
		t.Fatalf("the agent reads: %d %s", code, body)
	}
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/ask", "", cred); code == 200 {
		t.Fatalf("a line xbind says to mend was sent to the admins: %s", body)
	}
}

// Either tile declaring something else than was approved is not bound: the
// line stays waiting, says why once, and applies when both are as approved.
func TestABothWaitBindsOnlyWhatWasApproved(t *testing.T) {
	for name, c := range map[string]struct{ bot, crm, held string }{
		"an endpoint by that name": {`{"runtime":"go","exposes":{"crm":{"kind":"http","paths":["/*"]}}}`, crmProvides,
			"apps/bot declares crm as an endpoint for the outside: what you approved is an http slot bound to apps/crm"},
		"another kind of slot": {`{"runtime":"go","interfaces":{"crm":{"kind":"net"}}}`, `{"runtime":"go"}`,
			"apps/bot declares crm as a net slot: what you approved is an http slot bound to apps/crm"},
		"a slot of another service": {`{"runtime":"go","interfaces":{"crm":{"kind":"http","service":"mcp"}}}`, crmProvides,
			`apps/bot declares crm for the service "mcp": what you approved is a slot bound to apps/crm, which provides crm`},
		"two http provides": {botDeclares, `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader"},"m":{"kind":"http","service":"metrics","role":"reader"}}}`,
			"apps/crm declares another provide than you approved (it provides 2 http interfaces): what you approved is one http interface of the service crm, for the role reader — nothing is bound"},
		"another service": {botDeclares, `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm2","role":"reader"}}}`,
			`apps/crm declares another provide than you approved (it provides the service "crm2"): what you approved is one http interface of the service crm, for the role reader — nothing is bound`},
		"a provide of no service": {`{"runtime":"go"}`, `{"runtime":"go","provides":{"crm":{"kind":"http"}}}`,
			`apps/crm declares another provide than you approved (it provides the service ""): what you approved is one http interface of the service crm, for the role reader — nothing is bound`},
		"another role": {botDeclares, strings.Replace(crmProvides, `"reader"`, `"writer"`, 1),
			`apps/crm declares another provide than you approved (it grants the role "writer"): what you approved is one http interface of the service crm, for the role reader — nothing is bound`},
		"by instance": {botDeclares, `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader","instances":true}}}`,
			"apps/crm declares another provide than you approved (it is bound by instance): what you approved is one http interface of the service crm, for the role reader — nothing is bound"},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, cs := bothWaitWorld(t, "bob")
			w.write(map[string]string{"apps/crm/xbin.json": c.crm})
			w.bot(c.bot)
			w.srv.CheckPlanWaits() // a second look says nothing again
			got := w.set(t, "bob", cs.ID).Items[4]
			if got.Result != delegation.ItemWaiting || got.Wait.Held != c.held || w.binding("apps/bot", "crm") != "" {
				t.Fatalf("result %s, held %q\n                  want %q, bound %q", got.Result, got.Wait.Held, c.held, w.binding("apps/bot", "crm"))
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
			if got := w.set(t, "bob", cs.ID).Items[4]; got.Result != delegation.ItemApplied || got.Wait.Held != "" || w.binding("apps/bot", "crm") != "apps/crm" {
				t.Fatalf("once both are as approved: %s (%s) held %q bound %q", got.Result, got.Error, got.Wait.Held, w.binding("apps/bot", "crm"))
			}
		})
	}
}

// What ends a both-ends wait — the rules every waiting line keeps: either
// tile gone or made again, its time, its person taking it back, their
// agent's end, the slot bound by someone meanwhile. A pause waits it out.
func TestABothWaitEnds(t *testing.T) {
	type world struct {
		*csWorld
		cred func(*http.Request)
		cs   delegation.ChangeSet
	}
	remove := func(t *testing.T, w world, tile string) {
		if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, filepath.FromSlash(tile))); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name      string
		end       func(t *testing.T, w world)
		want, why string
	}{
		{"it lapses after 24 hours", func(t *testing.T, w world) {
			if _, err := w.store.UpdateChangeSet("bob", w.cs.ID, func(c *delegation.ChangeSet) error {
				x := *c.Items[4].Wait
				x.Until = time.Now().Add(-time.Minute)
				c.Items[4].Wait = &x
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}, delegation.ItemLapsed, "apps/bot did not declare the slot crm, or apps/crm did not provide crm, within 24 hours of the plan being applied: nothing was bound"},
		{"the person takes the plan back", func(t *testing.T, w world) {
			if code, body := w.do("POST", "/delegate/changesets/"+w.cs.ID+"/reject", "", w.cred); code != 200 {
				t.Fatalf("reject: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "you cancelled it"},
		{"workspace agents are switched off", func(t *testing.T, w world) {
			w.do("PUT", "/delegate/workspace", `{"enabled":false}`, w.cred)
			w.do("PUT", "/delegate/workspace", `{"enabled":true}`, w.cred)
		}, delegation.ItemCancelled, "your workspace agent was stopped"},
		{"the provider is deleted", func(t *testing.T, w world) {
			remove(t, w, "apps/crm")
			w.rescan()
		}, delegation.ItemCancelled, "apps/crm no longer exists"},
		{"the tile is deleted", func(t *testing.T, w world) {
			remove(t, w, "apps/bot")
			w.rescan()
		}, delegation.ItemCancelled, "apps/bot no longer exists"},
		{"the provider is deleted and made again", func(t *testing.T, w world) {
			remove(t, w, "apps/crm")
			w.write(map[string]string{"apps/crm/xbin.json": `{"runtime":"go"}`})
			w.rescan()
		}, delegation.ItemCancelled, "apps/crm was deleted and made again since you approved this — it is another tile"},
		{"the slot is bound by someone meanwhile", func(t *testing.T, w world) {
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
			cw, cred, cs := bothWaitWorld(t, "bob")
			c.end(t, world{cw, cred, cs})
			before := cw.binding("apps/bot", "crm")
			// both ends declared as approved where they still stand: nothing binds all the same
			for tile, manifest := range map[string]string{"apps/bot": botDeclares, "apps/crm": crmProvides} {
				if _, err := os.Stat(filepath.Join(cw.b.Reg.Root, filepath.FromSlash(tile))); err == nil {
					cw.write(map[string]string{tile + "/xbin.json": manifest})
				}
			}
			cw.rescan()
			cw.srv.CheckPlanWaits()
			got := cw.set(t, "bob", cs.ID).Items[4]
			if got.Result != c.want || !strings.Contains(got.Error, c.why) || cw.binding("apps/bot", "crm") != before {
				t.Fatalf("result %s (%q), want %s (%q); the slot: %q, was %q", got.Result, got.Error, c.want, c.why, cw.binding("apps/bot", "crm"), before)
			}
			if ok, _ := cw.waitRows(t, "bob", cs.ID); len(ok) != 0 {
				t.Fatalf("an ended line was applied: %+v", ok)
			}
		})
	}
	// paused, it neither applies nor ends; resumed, it applies
	w, bob, cs := bothWaitWorld(t, "bob")
	if code, body := w.do("PUT", "/delegate/state", `{"paused":true}`, bob); code != 200 {
		t.Fatalf("pause: %d %s", code, body)
	}
	w.write(map[string]string{"apps/crm/xbin.json": crmProvides})
	w.bot(botDeclares)
	if got := w.set(t, "bob", cs.ID).Items[4]; got.Result != delegation.ItemWaiting || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("while paused: %s, bound %q", got.Result, w.binding("apps/bot", "crm"))
	}
	if code, body := w.do("PUT", "/delegate/state", `{"paused":false}`, bob); code != 200 {
		t.Fatalf("resume: %d %s", code, body)
	}
	w.srv.CheckPlanWaits()
	if got := w.set(t, "bob", cs.ID).Items[4]; got.Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("after the resume: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/bot", "crm"))
	}
}

// A tile agent that acts without asking can declare its end before Apply
// reaches the binding: the line reads as it was approved — never stale for
// being early — and is bound once both ends stand as approved. An end
// declared otherwise in that moment is not what the line pins: it fails,
// nothing bound.
func TestBothEndsDeclaredBeforeApplyReachedThem(t *testing.T) {
	for _, c := range []struct {
		name          string
		early         map[string]string // tile → manifest its coding agent writes as it starts
		after, result string            // the result once Apply is done; after: the other end then declared
	}{
		{"the provider first", map[string]string{"apps/crm": crmProvides}, "apps/bot", "waiting"},
		{"the slot first", map[string]string{"apps/bot": botDeclares}, "apps/crm", "waiting"},
		{"both", map[string]string{"apps/bot": botDeclares, "apps/crm": crmProvides}, "", "applied"},
		{"the provider, otherwise", map[string]string{"apps/crm": strings.Replace(crmProvides, `"reader"`, `"admin"`, 1)}, "", "failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := startingWorld(t)
			_, bob := w.session("bob")
			n := 0
			w.srv.PlanStarter = func(_ context.Context, _ auth.Principal, body []byte) (string, int, string) {
				n++
				for tile, manifest := range c.early { // the coding agent, quick
					if strings.Contains(string(body), `"`+tile+`"`) {
						w.write(map[string]string{tile + "/xbin.json": manifest, tile + "/backend/main.go": diceMain})
						w.rescan()
					}
				}
				return "sess-" + string(rune('0'+n)), 200, ""
			}
			cs := w.plan(t, "bob", bothPlan)
			done := w.approve(t, cs.ID, `{"items":[1,2,3,4,5]}`, bob)
			for tile := range c.early { // (it was early: there before Apply reached the binding)
				if c, ok := w.b.Reg.Component(tile); n != 2 || !ok || len(c.Manifest.Interfaces)+len(c.Manifest.Provides) == 0 {
					t.Fatalf("%s's early manifest (%d starts): %+v", tile, n, c)
				}
			}
			w.srv.CheckPlanWaits()
			got := w.set(t, "bob", cs.ID).Items[4]
			if got.Result != c.result {
				t.Fatalf("%s: %s (%s; apply answered %s), bound %q", c.name, got.Result, got.Error, results(done), w.binding("apps/bot", "crm"))
			}
			switch c.after {
			case "apps/bot":
				w.bot(botDeclares)
			case "apps/crm":
				w.crm(crmProvides)
			}
			got = w.set(t, "bob", cs.ID).Items[4]
			if c.result == "failed" {
				if !strings.Contains(got.Error, `apps/crm provides something else already (it grants the role "admin")`) || w.binding("apps/bot", "crm") != "" {
					t.Fatalf("an end declared otherwise before Apply: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/bot", "crm"))
				}
				return
			}
			if got.Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm" || w.b.Reg.Workspace().BindingCaps["apps/bot"]["crm"]["apps/crm"] != "reader" {
				t.Fatalf("once both stand: %s (%s), bound %q, on record %v", got.Result, got.Error, w.binding("apps/bot", "crm"), w.b.Reg.Workspace().BindingCaps)
			}
			if ok, refused := w.waitRows(t, "bob", cs.ID); len(ok) != 1 || len(refused) != 0 {
				t.Fatalf("the log: applied %+v, refused %+v — want one row, of bob's plan", ok, refused)
			}
		})
	}
}

// Between xbind judging a both-ends wait and writing its binding a scan can
// land: both tiles are read once more under the lock the binding is written
// under — a provider that changed in that window is not bound.
func TestABothWaitsBindReadsBothTilesUnderItsLock(t *testing.T) {
	w, _, cs := bothWaitWorld(t, "bob")
	w.bot(botDeclares)
	n := 0
	bindWaitHook = func() { // the scan that lands in the window: the provider now grants admin
		n++
		w.write(map[string]string{"apps/crm/xbin.json": strings.Replace(crmProvides, `"reader"`, `"admin"`, 1)})
		w.rescan()
	}
	t.Cleanup(func() { bindWaitHook = nil })
	w.crm(crmProvides)
	got := w.set(t, "bob", cs.ID).Items[4]
	if n != 1 || got.Result != delegation.ItemWaiting || !strings.Contains(got.Wait.Held, `it grants the role "admin"`) || w.binding("apps/bot", "crm") != "" {
		t.Fatalf("a manifest changed between the judgement and the bind (hook ran %d×): %s (%s), held %q, bound %q", n, got.Result, got.Error, got.Wait.Held, w.binding("apps/bot", "crm"))
	}
	bindWaitHook = nil
	w.crm(crmProvides)
	if got := w.set(t, "bob", cs.ID).Items[4]; got.Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm" {
		t.Fatalf("once it declares what was approved again: %s (%s)", got.Result, got.Error)
	}
}

// Every line of ONE plan that waits on a tile bound ahead pins it alike: a
// both-ends line that says another service or role than an earlier line of
// the plan said (or waits for) on the same provider is blocked, later, with
// the earlier line named — approved, the two would hold each other until
// both lapsed. Lines that agree all wait; and the provide's paragraph is
// one entry however many lines name it (the template's test).
func TestBothEndsLinesOfOnePlanAgree(t *testing.T) {
	const tail = ": a tile bound ahead provides one http interface — say the same on every line that binds it"
	create := func(tile, tpl string) string {
		return `{"kind":"tile.create","args":{"template":"` + tpl + `","path":"` + tile + `"}}`
	}
	start := func(tile string) string {
		return `{"kind":"agent.start","args":{"tile":"` + tile + `","brief":"b","harness":"claude"}}`
	}
	bind := func(comp, slot, prov, provides string) string {
		s := `{"kind":"binding.set","args":{"component":"` + comp + `","slot":"` + slot + `","provider":"` + prov + `"`
		if provides != "" {
			s += `,"provides":` + provides
		}
		return s + "}}"
	}
	plan := func(lines ...string) string { return "[" + strings.Join(lines, ",") + "]" }
	two := func(second string) string { // apps/crm built for apps/b1, then apps/b2's line
		return plan(create("apps/crm", "blank"), start("apps/crm"), create("apps/b1", "blank"), start("apps/b1"), create("apps/b2", "blank"), start("apps/b2"),
			bind("apps/b1", "crm", "apps/crm", `{"service":"crm"}`), second)
	}
	cases := []struct {
		name, items string
		line        int    // the line judged (1-based)
		blocked     string // "" it waits
	}{
		{"another service", two(bind("apps/b2", "crm", "apps/crm", `{"service":"sales"}`)), 8,
			"line 7 says apps/crm is to provide crm for the role reader, and this line says sales for the role reader" + tail},
		{"another role", two(bind("apps/b2", "crm", "apps/crm", `{"service":"crm","role":"writer"}`)), 8,
			"line 7 says apps/crm is to provide crm for the role reader, and this line says crm for the role writer" + tail},
		{"the same, said twice", two(bind("apps/b2", "crm", "apps/crm", `{"service":"crm","role":"reader"}`)), 8, ""},
		// a provide wait (D243) on the same tile: the assistant's mcp slot waits for apps/crm to provide mcp
		{"after a provide wait of another service", plan(create("apps/crm", "blank"), start("apps/crm"), create("apps/asst", "assistant"), bind("apps/asst", "mcp", "apps/crm", ""),
			create("apps/b1", "blank"), start("apps/b1"), bind("apps/b1", "crm", "apps/crm", `{"service":"crm"}`)), 7,
			"line 4 waits for apps/crm to provide mcp for the role reader, and this line says crm for the role reader" + tail},
		{"before a provide wait of another service", plan(create("apps/crm", "blank"), start("apps/crm"), create("apps/b1", "blank"), start("apps/b1"),
			bind("apps/b1", "crm", "apps/crm", `{"service":"crm"}`), create("apps/asst", "assistant"), bind("apps/asst", "mcp", "apps/crm", "")), 7,
			"line 5 says apps/crm is to provide crm for the role reader, and this line waits for it to provide mcp for the role reader" + tail},
		{"beside a provide wait of the same", plan(create("apps/crm", "blank"), start("apps/crm"), create("apps/asst", "assistant"), bind("apps/asst", "mcp", "apps/crm", ""),
			create("apps/b1", "blank"), start("apps/b1"), bind("apps/b1", "crm", "apps/crm", `{"service":"mcp"}`)), 7, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := startingWorld(t)
			w.session("bob")
			cs := w.plan(t, "bob", c.items)
			l := cs.Items[c.line-1]
			if c.blocked == "" {
				if l.Wait == nil || l.Blocked != "" || l.Later != "" {
					t.Fatalf("line %d agrees with the plan's other lines and waits: %+v", c.line, l)
				}
				return
			}
			if l.Wait != nil || l.Blocked != c.blocked || l.Later != c.blocked || !l.Admin || l.NeedsAdmin {
				t.Fatalf("line %d: blocked %q\n    want %q\nlater %q, wait %+v", c.line, l.Blocked, c.blocked, l.Later, l.Wait)
			}
			if earlier := cs.Items[c.line-2]; earlier.Kind == ChangeBindingSet && (earlier.Wait == nil || earlier.Blocked != "") {
				t.Fatalf("the earlier line stands: %+v", earlier)
			}
		})
	}
	// …and for a person who is no admin: the words reach the agent the same (later), never offered to an admin
	w := startingWorld(t)
	_, cred := w.session("alice")
	cs := w.plan(t, "alice", cases[0].items)
	if l := cs.Items[7]; l.Later != cases[0].blocked || l.NeedsAdmin {
		t.Fatalf("for a person who is no admin: %+v", l)
	}
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/ask", "", cred); code == 200 {
		t.Fatalf("a line xbind says to mend was sent to the admins: %s", body)
	}

	// three consumers of one provider, all saying the same: all three wait, and all three bind once each end stands
	w = startingWorld(t)
	_, bob := w.session("bob")
	lines := []string{create("apps/crm", "blank"), start("apps/crm")}
	bots := []string{"apps/b1", "apps/b2", "apps/b3"}
	for _, b := range bots {
		lines = append(lines, create(b, "blank"), start(b))
	}
	for _, b := range bots {
		lines = append(lines, bind(b, "crm", "apps/crm", `{"service":"crm"}`))
	}
	cs = w.plan(t, "bob", plan(lines...))
	for _, l := range cs.Items[8:] {
		if l.Wait == nil || l.Wait.On != "both" || l.Blocked != "" || l.Wait.Tile != "apps/crm" {
			t.Fatalf("one of three consumers of apps/crm: %+v", l)
		}
	}
	done := w.approve(t, cs.ID, `{"items":[1,2,3,4,5,6,7,8,9,10,11]}`, bob)
	if got := results(done); got != "applied,applied,applied,applied,applied,applied,applied,applied,waiting,waiting,waiting" {
		t.Fatalf("after Apply: %s", got)
	}
	w.crm(crmProvides)
	for i, b := range bots {
		w.write(map[string]string{b + "/xbin.json": botDeclares, b + "/backend/main.go": diceMain})
		w.rescan()
		w.srv.CheckPlanWaits()
		if got := w.set(t, "bob", cs.ID).Items[8+i]; got.Result != delegation.ItemApplied || w.binding(b, "crm") != "apps/crm" || w.b.Reg.Workspace().BindingCaps[b]["crm"]["apps/crm"] != "reader" {
			t.Fatalf("%s once both ends stand: %s (%s), bound %q", b, got.Result, got.Error, w.binding(b, "crm"))
		}
	}
	if ok, refused := w.waitRows(t, "bob", cs.ID); len(ok) != 3 || len(refused) != 0 {
		t.Fatalf("the log: applied %d, refused %d — want one row each", len(ok), len(refused))
	}
}
