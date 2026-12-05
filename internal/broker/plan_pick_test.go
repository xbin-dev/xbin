package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// pickWorld is slotWorld with the tiles a binding's slot could be bound to
// instead (D280): apps/app declares an http slot crm for the service crm;
// apps/crm2 provides crm like apps/crm; apps/multi provides crm and
// metrics; apps/plain no http; apps/off provides crm but turns agents away;
// an org rule keeps agents out of apps/orgd; apps/alien is alice's. All
// but apps/alien are bob's.
func pickWorld(t *testing.T) *csWorld {
	t.Helper()
	w := slotWorld(t, "bob")
	crm := `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm","role":"reader"}}}`
	files := map[string]string{
		"apps/app/xbin.json":   `{"runtime":"go","interfaces":{"crm":{"kind":"http","service":"crm"}}}`,
		"apps/crm2/xbin.json":  crm,
		"apps/multi/xbin.json": `{"runtime":"go","provides":{"api":{"kind":"http","service":"crm"},"metrics":{"kind":"http","service":"metrics"}}}`,
		"apps/plain/xbin.json": `{"runtime":"go"}`,
		"apps/off/xbin.json":   `{"runtime":"go","agent":"off","provides":{"api":{"kind":"http","service":"crm"}}}`,
		"apps/orgd/xbin.json":  crm,
		"apps/alien/xbin.json": crm,
	}
	for p := range files {
		files[strings.TrimSuffix(p, "xbin.json")+"backend/main.go"] = diceMain
	}
	w.write(files)
	w.rescan()
	for _, p := range []string{"apps/app", "apps/crm2", "apps/multi", "apps/plain", "apps/off", "apps/orgd"} {
		if err := w.b.Users.SetOwner(p, "user:bob"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.b.Users.SetOwner("apps/alien", "user:alice"); err != nil {
		t.Fatal(err)
	}
	w.b.AgentPolicy = delegation.OpenPolicy{Deny: map[string]error{"apps/orgd": errors.New("the org's agent rules keep this conversation out")}}
	return w
}

type pickChoices struct {
	N        int    `json:"n"`
	Proposed string `json:"proposed"`
	Choices  []struct {
		Provider, Line, Blocked  string
		Admin, NeedsAdmin, Waits bool
	} `json:"choices"`
	More bool `json:"more"`
}

func (c pickChoices) providers() string {
	var out []string
	for _, x := range c.Choices {
		out = append(out, x.Provider)
	}
	return strings.Join(out, ",")
}

func (c pickChoices) of(p string) (x struct {
	Provider, Line, Blocked  string
	Admin, NeedsAdmin, Waits bool
}) {
	for _, x := range c.Choices {
		if x.Provider == p {
			return x
		}
	}
	return x
}

func (w *csWorld) choices(t *testing.T, id string, n int, cred func(*http.Request)) (int, pickChoices, string) {
	t.Helper()
	code, body := w.do("GET", fmt.Sprintf("/delegate/changesets/%s/choices?n=%d", id, n), "", cred)
	var c pickChoices
	_ = json.Unmarshal([]byte(body), &c)
	return code, c, body
}

func (w *csWorld) describe(t *testing.T, id string, n int, provider string, cred func(*http.Request)) (int, delegation.ChangeItem, string, string) {
	t.Helper()
	code, body := w.do("POST", "/delegate/changesets/"+id+"/describe", fmt.Sprintf(`{"n":%d,"provider":%q}`, n, provider), cred)
	var out struct {
		Item delegation.ChangeItem `json:"item"`
		Pin  string                `json:"pin"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	return code, out.Item, out.Pin, body
}

// The tiles a binding line's slot could be bound to instead are the ones
// the proposing conversation could name on a line — readable, in its
// scope, not turning agents away, let in by their orgs' rules — that
// provide what the slot takes, never the consumer; the proposed one first,
// then by path, each with xbind's sentence for the line with it.
func TestPlanPickChoices(t *testing.T) {
	w := pickWorld(t)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", `[{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","provider":"apps/crm"},"why":"its numbers"}]`)
	code, c, body := w.choices(t, cs.ID, 1, bob)
	if code != 200 || c.N != 1 || c.Proposed != "apps/crm" || c.providers() != "apps/crm,apps/alien,apps/crm2,apps/multi" || c.More {
		t.Fatalf("a declared slot of the service crm: %d %s", code, body)
	}
	if x := c.of("apps/crm2"); x.Line != "Bind apps/app's crm to apps/crm2" || x.Admin || x.Waits || x.Blocked != "" {
		t.Errorf("apps/crm2's line: %+v", x)
	}
	if x := c.of("apps/alien"); !x.Admin || x.Blocked != "" { // alice's tile: an admin's binding, bob being one
		t.Errorf("apps/alien's line: %+v", x)
	}
	// a declared slot of no service takes a tile with any http provide
	w.write(map[string]string{"apps/any/xbin.json": `{"runtime":"go","interfaces":{"api":{"kind":"http"}}}`, "apps/any/backend/main.go": diceMain})
	w.rescan()
	if err := w.b.Users.SetOwner("apps/any", "user:bob"); err != nil {
		t.Fatal(err)
	}
	anyPlan := w.plan(t, "bob", `[{"kind":"binding.set","args":{"component":"apps/any","slot":"api","provider":"apps/crm2"}}]`)
	if code, c, body := w.choices(t, anyPlan.ID, 1, bob); code != 200 || c.providers() != "apps/crm2,apps/alien,apps/crm,apps/multi" || c.of("apps/multi").Blocked != "" {
		t.Fatalf("a declared slot of no service: %d %s", code, body)
	}
	// a conversation limited to some tiles: only those
	narrow := w.scoped(t, "bob", "apps/app", "apps/crm", "apps/crm2")
	ns := w.planAs(t, "bob", narrow, `[{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","provider":"apps/crm"}}]`)
	if code, c, body := w.choices(t, ns.ID, 1, bob); code != 200 || c.providers() != "apps/crm,apps/crm2" {
		t.Fatalf("a scoped conversation's line: %d %s", code, body)
	}
	// never to the agent, its conversation or its page; never a line that takes no pick
	for _, cred := range []func(*http.Request){agentOf("bob"), narrow} {
		if code, _, body := w.choices(t, cs.ID, 1, cred); code != 403 {
			t.Fatalf("the agent reads the choices: %d %s", code, body)
		}
		if code, _, _, body := w.describe(t, cs.ID, 1, "apps/crm2", cred); code != 403 {
			t.Fatalf("the agent reads a picked line: %d %s", code, body)
		}
	}
	other := w.plan(t, "bob", `[{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","providers":["apps/crm","apps/crm2"]}},
		{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","provider":"apps/crm","host":"crm.example.com"}},
		{"kind":"binding.remove","args":{"component":"apps/app","slot":"crm"}}]`)
	for n := 1; n <= 3; n++ {
		if code, _, body := w.choices(t, other.ID, n, bob); code != 400 || !strings.Contains(body, "takes no pick") {
			t.Errorf("line %d takes no pick: %d %s", n, code, body)
		}
		if other.Items[n-1].Pickable {
			t.Errorf("line %d is marked pickable: %+v", n, other.Items[n-1])
		}
	}
	if !cs.Items[0].Pickable || !w.plan(t, "bob", slotPlan).Items[2].Pickable {
		t.Error("a binding of one provider tile to an http slot (declared, or a slot wait) is not marked pickable")
	}
	if code, _, body := w.choices(t, cs.ID, 2, bob); code != 400 {
		t.Errorf("no such line: %d %s", code, body)
	}
	// a set that is not open: 404
	if code, _ := w.do("DELETE", "/delegate/changesets/"+other.ID, "", bob); code != 200 {
		t.Fatal("withdraw")
	}
	if code, _, body := w.choices(t, other.ID, 1, bob); code != 404 {
		t.Errorf("a withdrawn set: %d %s", code, body)
	}
}

// A slot still to be declared takes a tile with an http provide: one with
// several is offered, blocked with xbind's words; one with none is not
// offered. At most 50, more: true beyond.
func TestPlanPickChoicesOfASlotWait(t *testing.T) {
	w := pickWorld(t)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", slotPlan)
	code, c, body := w.choices(t, cs.ID, 3, bob)
	if code != 200 || c.providers() != "apps/crm,apps/alien,apps/crm2,apps/multi" {
		t.Fatalf("a slot wait's choices: %d %s", code, body)
	}
	if x := c.of("apps/crm2"); !x.Waits || x.Blocked != "" || x.Line != "Bind apps/bot's crm to apps/crm2" {
		t.Errorf("apps/crm2 for the slot to be declared: %+v", x)
	}
	if x := c.of("apps/multi"); !strings.Contains(x.Blocked, "provides several http services (crm, metrics)") {
		t.Errorf("apps/multi for the slot to be declared: %+v", x)
	}
	// the cap
	files := map[string]string{}
	for i := 0; i < 55; i++ {
		files[fmt.Sprintf("apps/m%02d/xbin.json", i)] = crmProvides
	}
	w.write(files)
	w.rescan()
	code, c, body = w.choices(t, cs.ID, 3, bob)
	if code != 200 || len(c.Choices) != 50 || !c.More || c.Choices[0].Provider != "apps/crm" {
		t.Fatalf("past 50 tiles: %d, %d listed, more %v", code, len(c.Choices), c.More)
	}
}

// …/describe is the line as xbind would describe it with another tile, in
// its plan's own context — the creation and the start before it — and its
// pin holds still while nothing changes. A tile …/choices would not list
// is no line to describe.
func TestPlanPickDescribe(t *testing.T) {
	w := pickWorld(t)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", slotPlan)
	code, it, pin, body := w.describe(t, cs.ID, 3, "apps/crm2", bob)
	if code != 200 || pin == "" || it.Line != "Bind apps/bot's crm to apps/crm2" || it.Wait == nil || it.Wait.On != "slot" || it.Wait.Tile != "apps/crm2" ||
		!it.Deferred || fmt.Sprint(it.Needs) != "[1 2]" || it.AfterText != "apps/crm2, once apps/bot declares crm" || it.Picked {
		t.Fatalf("the line with apps/crm2: %d %s", code, body)
	}
	if _, _, again, _ := w.describe(t, cs.ID, 3, "apps/crm2", bob); again != pin {
		t.Fatalf("the pin moved while nothing changed: %s, %s", pin, again)
	}
	if _, _, other, _ := w.describe(t, cs.ID, 3, "apps/crm", bob); other == pin {
		t.Fatal("two lines, one pin")
	}
	for _, p := range []string{"apps/off", "apps/orgd", "apps/plain", "apps/bot", "apps/q", "apps/none"} {
		if code, _, _, body := w.describe(t, cs.ID, 3, p, bob); code != 400 {
			t.Errorf("%s is no choice: %d %s", p, code, body)
		}
	}
	if w.set(t, "bob", cs.ID).Items[2].Picked || w.set(t, "bob", cs.ID).State != delegation.SetProposed {
		t.Fatal("describing stored something")
	}
}

// Applied with a pick, the line is the picked binding — waiting, pinned to
// the picked tile, binding only it — the item rewritten once (proposed the
// agent's own arguments), the log saying so; what the agent reads of it is
// what it reads of any line, plus picked and proposed. A pick whose pin
// moved, a blocked one, one outside the choices: the whole Apply is
// refused, nothing applied.
func TestPlanPickApplied(t *testing.T) {
	w := pickWorld(t)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", slotPlan)
	_, _, pin, _ := w.describe(t, cs.ID, 3, "apps/crm2", bob)
	refused := func(body, why string) {
		t.Helper()
		code, out := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", body, bob)
		if code != 409 || !strings.Contains(out, `"changed":[3]`) {
			t.Fatalf("%s: %d %s", why, code, out)
		}
		if got := w.set(t, "bob", cs.ID); got.State != delegation.SetProposed || results(got) != ",," {
			t.Fatalf("%s applied something: %s %s", why, got.State, results(got))
		}
		if _, ok := w.b.Reg.Component("apps/bot"); ok {
			t.Fatalf("%s made the tile", why)
		}
	}
	refused(`{"items":[1,2,3],"picks":{"3":{"provider":"apps/crm2","pin":"x"}}}`, "a stale pin")
	_, _, mpin, _ := w.describe(t, cs.ID, 3, "apps/multi", bob)
	refused(`{"items":[1,2,3],"picks":{"3":{"provider":"apps/multi","pin":"`+mpin+`"}}}`, "a blocked pick")
	refused(`{"items":[1,2,3],"picks":{"3":{"provider":"apps/off","pin":"`+pin+`"}}}`, "a tile outside the choices")
	// the pin holds what was shown: a provider that changes its provide moves it
	w.write(map[string]string{"apps/crm2/xbin.json": strings.Replace(crmProvides, `"reader"`, `"writer"`, 1)})
	w.rescan()
	refused(`{"items":[1,2,3],"picks":{"3":{"provider":"apps/crm2","pin":"`+pin+`"}}}`, "a pick whose tile changed since")
	w.write(map[string]string{"apps/crm2/xbin.json": crmProvides})
	w.rescan()
	// a pick on a line that is not chosen is no pick
	two := w.plan(t, "bob", `[{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","provider":"apps/crm"}},{"kind":"tile.create","args":{"template":"blank","path":"apps/two"}}]`)
	if got := w.approve(t, two.ID, `{"items":[2],"picks":{"1":{"provider":"apps/off","pin":"x"}}}`, bob); results(got) != "rejected,applied" || got.Items[0].Picked {
		t.Fatalf("a pick on a line left out: %s %+v", results(got), got.Items[0])
	}
	done := w.approve(t, cs.ID, `{"items":[1,2,3],"picks":{"3":{"provider":"apps/crm2","pin":"`+pin+`"}}}`, bob)
	l := done.Items[2]
	var args, proposed struct{ Provider string }
	_ = json.Unmarshal(l.Args, &args)
	_ = json.Unmarshal(l.Proposed, &proposed)
	if results(done) != "applied,applied,waiting" || !l.Picked || args.Provider != "apps/crm2" || proposed.Provider != "apps/crm" ||
		l.Line != "Bind apps/bot's crm to apps/crm2" || l.Wait == nil || l.Wait.Tile != "apps/crm2" || l.Why != "what it reads" {
		t.Fatalf("applied as picked: %s %+v", results(done), l)
	}
	// it binds the picked tile and only it, once the bot declares the slot
	w.bot(botDeclares)
	if got := w.set(t, "bob", cs.ID); got.Items[2].Result != delegation.ItemApplied || w.binding("apps/bot", "crm") != "apps/crm2" {
		t.Fatalf("once the bot declares crm: %s (%s), bound %q", results(got), got.Items[2].Error, w.binding("apps/bot", "crm"))
	}
	rows, _ := w.store.Audit.Read("bob", time.Time{}, 0)
	picked := 0
	for _, r := range rows {
		if r.Ticket == cs.ID && r.Class == "changeset:binding.set" {
			if !r.Picked || r.Proposed != "apps/crm" {
				t.Errorf("the log of the picked line: %+v", r)
			}
			picked++
		}
	}
	if picked != 2 { // approved (it waits), applied (it waited)
		t.Errorf("the picked line's rows: %d", picked)
	}
	// what the agent reads: picked, and its own arguments — never the choices
	code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("bob"))
	if code != 200 || !strings.Contains(body, `"picked":true`) || !strings.Contains(body, `"proposed":{"component":"apps/bot","slot":"crm","provider":"apps/crm"}`) ||
		!strings.Contains(body, `Bind apps/bot's crm to apps/crm2`) || strings.Contains(body, "apps/alien") {
		t.Fatalf("the agent reads: %d %s", code, body)
	}
}

// An admin's pick is an admin's line: it needs the recent sign-in, and the
// agent reads of it what it reads of any admin's line — picked and its own
// arguments among it. An admin's copy of a request takes no pick.
func TestPlanPickAnAdminsLine(t *testing.T) {
	w := pickWorld(t)
	oldSID, old := w.session("bob")
	w.a.TestAgeSession(oldSID, 11*time.Minute, 0)
	cs := w.plan(t, "bob", `[{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","provider":"apps/crm"},"why":"its numbers"}]`)
	if cs.Items[0].Admin {
		t.Fatalf("bob's own tiles: a personal line: %+v", cs.Items[0])
	}
	code, it, pin, body := w.describe(t, cs.ID, 1, "apps/alien", old)
	if code != 200 || !it.Admin || it.Blocked != "" {
		t.Fatalf("alice's tile: %d %s", code, body)
	}
	pick := `{"items":[1],"picks":{"1":{"provider":"apps/alien","pin":"` + pin + `"}}}`
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", pick, old); code != 403 || !strings.Contains(body, `"stepUp"`) {
		t.Fatalf("an admin's pick on an old sign-in: %d %s", code, body)
	}
	if got := w.set(t, "bob", cs.ID); got.State != delegation.SetProposed || w.binding("apps/app", "crm") != "" {
		t.Fatal("the refused approval applied something")
	}
	done := w.approve(t, cs.ID, `{"items":[1],"password":"password1","picks":{"1":{"provider":"apps/alien","pin":"`+pin+`"}}}`, old)
	if results(done) != "applied" || !done.Items[0].Picked || !done.Items[0].Admin || w.binding("apps/app", "crm") != "apps/alien" {
		t.Fatalf("applied as picked, with the password: %s %+v (%q)", results(done), done.Items[0], w.binding("apps/app", "crm"))
	}
	code, body = w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("bob"))
	if code != 200 || !strings.Contains(body, `"picked":true`) || !strings.Contains(body, `"proposed":{"component":"apps/app","slot":"crm","provider":"apps/crm"}`) || strings.Contains(body, `"before"`) {
		t.Fatalf("the agent reads of an admin's picked line: %d %s", code, body)
	}
}

// While the conversation that proposed the plan is over, nothing is offered
// and no pick is applied: its scope — what a candidate is held to — can't
// be read.
func TestPlanPickNeedsItsConversation(t *testing.T) {
	w := pickWorld(t)
	_, bob := w.session("bob")
	narrow := w.scoped(t, "bob", "apps/app", "apps/crm", "apps/crm2")
	cs := w.planAs(t, "bob", narrow, `[{"kind":"binding.set","args":{"component":"apps/app","slot":"crm","provider":"apps/crm"}}]`)
	_, _, pin, _ := w.describe(t, cs.ID, 1, "apps/crm2", bob)
	if _, err := w.store.DeleteAgentSession("bob", "apps/q", cs.Session); err != nil {
		t.Fatal(err)
	}
	if code, _, body := w.choices(t, cs.ID, 1, bob); code != 409 || !strings.Contains(body, "conversation") {
		t.Fatalf("the choices of a plan whose conversation is over: %d %s", code, body)
	}
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[1],"picks":{"1":{"provider":"apps/crm2","pin":"`+pin+`"}}}`, bob); code != 409 || !strings.Contains(body, `"changed":[1]`) {
		t.Fatalf("a pick on a plan whose conversation is over: %d %s", code, body)
	}
	if w.binding("apps/app", "crm") != "" {
		t.Fatal("bound")
	}
}

// Picks never apply to an admin's copy of another person's request.
func TestPlanPickNotOnARequest(t *testing.T) {
	w := pickWorld(t)
	_, alice := w.session("alice")
	_, bob := w.session("bob")
	// alice's agent binds her slot to apps/crm (bob's): an admin's, which she asks for
	w.write(map[string]string{"apps/her/xbin.json": `{"runtime":"go","interfaces":{"crm":{"kind":"http","service":"crm"}}}`, "apps/her/backend/main.go": diceMain})
	w.rescan()
	if err := w.b.Users.SetOwner("apps/her", "user:alice"); err != nil {
		t.Fatal(err)
	}
	cs := w.plan(t, "alice", `[{"kind":"binding.set","args":{"component":"apps/her","slot":"crm","provider":"apps/crm"}}]`)
	if !cs.Items[0].NeedsAdmin {
		t.Fatalf("alice's line: %+v", cs.Items[0])
	}
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/ask", "", alice); code != 200 {
		t.Fatalf("ask: %d %s", code, body)
	}
	sets, _ := w.store.ChangeSets("bob")
	var copy delegation.ChangeSet
	for _, s := range sets {
		if s.From == "alice" {
			copy = s
		}
	}
	if code, _, body := w.choices(t, copy.ID, 1, bob); code != 400 || !strings.Contains(body, "request from alice") {
		t.Fatalf("the choices of a request: %d %s", code, body)
	}
	if code, body := w.do("POST", "/delegate/changesets/"+copy.ID+"/approve", `{"items":[1],"password":"password1","picks":{"1":{"provider":"apps/crm2","pin":"x"}}}`, bob); code != 400 || !strings.Contains(body, "picks:") {
		t.Fatalf("a pick on a request: %d %s", code, body)
	}
}
