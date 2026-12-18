package main

// The scripted twins of the owner's benchmark for screens (D362): a person
// asks once — "make me a Sales screen with the CRM beside the inbox", "put
// that new tile on my Home screen", "make a phone screen with these cards"
// — and gets ONE plan to approve with one click. Each checks what the
// model is offered and told (the kinds, xbind's lines and notes, a
// refusal, the decided outcome), what reaches xbind, and how many calls the
// job takes.

import (
	"encoding/json"
	"strings"
	"testing"
)

// screenLineArgs is line n of the last proposed plan's arguments as xbind
// was sent them, as JSON.
func screenLineArgs(t *testing.T, fx *wsFix, n int) (string, string) {
	t.Helper()
	kind, args := fx.planLine(t, n)
	b, _ := json.Marshal(args)
	return kind, string(b)
}

// "make me a Sales screen with the CRM beside the inbox": a look, one plan
// of one line — the person's own, ticked —, applied, and the model told
// which screen it is.
func TestWsEvalSalesScreenInOnePlan(t *testing.T) {
	fx, s := screenFix(t)
	f := fakeOf(fx.ag)
	var offered []toolSpec
	f.on(forRun(s.Run, lastUser("Sales screen")), func(r LLMRequest) (LLMReply, error) {
		offered = r.Tools
		return callTools(tc("l1", "screens", `{}`))(r)
	}).once()
	f.on(forRun(s.Run, lastTool("screens")), callTools(tc("p1", "plan_propose",
		`{"title":"A Sales screen","changes":[{"kind":"screen.new","args":{"name":"Sales","layout":{"row":["CRM","Inbox"]}},"why":"you asked for the CRM beside the inbox"}]}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("I've proposed a Sales screen with the CRM beside the inbox: one line to apply.")).once()
	fx.say(t, s, "make me a Sales screen with the CRM beside the inbox")
	fx.idle(t, s)

	desc := ""
	for _, o := range offered {
		if o.Function.Name == "plan_propose" {
			b, _ := json.Marshal(o.Function.Parameters)
			desc = string(b)
		}
	}
	for _, want := range []string{`screen.new {name, layout, for?:`, `screen.layout {screen, layout}`, `start from screens {screen} and change only what was asked`,
		`a tile beside two stacked: {\"row\": [\"apps/crm\", {\"col\": [\"apps/mail\", \"apps/notes\"]}]}`, `three cards, the first large: [{\"tile\": \"apps/a\", \"span\": 4, \"rows\": 4}`} {
		if !strings.Contains(desc, want) {
			t.Errorf("plan_propose's kinds as offered lack %q", want)
		}
	}
	if kind, args := screenLineArgs(t, fx, 1); kind != "screen.new" || args != `{"layout":{"row":["apps/crm","apps/inbox"]},"name":"Sales"}` {
		t.Fatalf("the line xbind was sent: %s %s", kind, args)
	}
	got := fx.toolResult(t, s, "plan_propose")
	for _, want := range []string{"1. [screen.new] Add the screen “Sales” to your screens: Tiled, 2 tiles", "Line 1 changes your person's own screens: it starts ticked", "Proposed as one plan"} {
		if !strings.Contains(got, want) {
			t.Errorf("the proposal lacks %q:\n%s", want, got)
		}
	}
	if calls := fx.toolCalls(t, s); len(calls) != 2 || fx.x.count("ProposePlan") != 1 {
		t.Errorf("one look and one plan: %v", calls)
	}
	// applied: the model is told what came of it, and which screen it is
	f.on(forRun(s.Run, lastUser("your person decided")), say("Done: your Sales screen has the CRM beside the inbox.")).once()
	fx.x.applyPlan(planOf(t, fx).ID, []int{1}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Done:") })
	fx.idle(t, s)
	up := fx.updates(t, s)
	if len(up) != 1 || !strings.Contains(up[0], "— xbin wrote it; a page your person has open shows it, on whatever screen they are. The screen is me/sales (screens shows it as it is now)") {
		t.Errorf("the decision: %v", up)
	}
	if got := fx.tool(t, s, "screens", map[string]any{"screen": "Sales"}); !strings.Contains(got, "me/sales “Sales”: your person's own; Tiled; apps/crm, apps/inbox") {
		t.Errorf("the screen as it is now: %s", got)
	}
}

// "put that new tile on my Home screen": ONE plan — the tile, its tile
// agent, and Home's layout as it was, the new tile added by its name —
// after one look at Home. The line names Home by its ref and the tile by
// the path its creation gives it; it needs that line.
func TestWsEvalNewTileOnHomeScreenInOnePlan(t *testing.T) {
	fx, s := screenFix(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("weekly report")), callTools(tc("l1", "screens", `{"screen":"Home"}`))).once()
	f.on(forRun(s.Run, lastTool("screens")), callTools(tc("p1", "plan_propose", `{"title":"A weekly report on Home","changes":[`+
		`{"kind":"tile.create","args":{"template":"starter","name":"Report"},"why":"the tile for your weekly report"},`+
		`{"kind":"agent.start","args":{"tile":"Report","goal":"a page with this week's sales","done_when":"the page lists this week's orders"},"why":"it builds the report"},`+
		`{"kind":"screen.layout","args":{"screen":"Home","layout":{"row":["apps/invoices","apps/orders","Report"]}},"why":"you want it on Home, next to Orders"}]}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan: the Report tile, its tile agent, and Report on your Home screen next to Orders.")).once()
	fx.say(t, s, "make me a weekly report tile and put it on my Home screen next to Orders")
	fx.idle(t, s)

	if got := fx.toolResult(t, s, "screens"); !strings.Contains(got, `{"row":["apps/invoices","apps/orders"]}`) || !strings.Contains(got, "Tiles on it you can't see: 1") {
		t.Errorf("the look at Home: %s", got)
	}
	if kind, args := screenLineArgs(t, fx, 3); kind != "screen.layout" || args != `{"layout":{"row":["apps/invoices","apps/orders","apps/report"]},"screen":"me/home"}` {
		t.Fatalf("the screen line xbind was sent: %s %s", kind, args)
	}
	cs := planOf(t, fx)
	if l := cs.Items[2]; len(l.Needs) != 1 || l.Needs[0] != 1 {
		t.Errorf("the screen line needs the tile's line: %+v", l)
	}
	if got := fx.toolResult(t, s, "plan_propose"); !strings.Contains(got, "3. [screen.layout] Arrange your screen “Home”: adds apps/report") || !strings.Contains(got, "Line 3 changes your person's own screens") {
		t.Errorf("the proposal: %s", got)
	}
	if calls := fx.toolCalls(t, s); len(calls) != 2 || fx.x.count("ProposePlan") != 1 || len(fx.x.requests) != 0 {
		t.Errorf("one look and one plan, no single request: %v", calls)
	}
	// the card's row for the line: its screen, from xbind's record
	f.on(forRun(s.Run, lastUser("your person decided")), say("Applied: Report is on your Home screen; its tile agent is building it.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Applied:") })
	fx.idle(t, s)
	var meta wsPlanMeta
	_ = json.Unmarshal(fx.ag.db.wsReqs(`WHERE run_id=?`, s.Run)[0].Body, &meta)
	if l := meta.Lines[2]; l.Kind != "screen.layout" || l.Args["screen"] != "me/home" || l.Result != "applied" || l.Args["layout"] != nil {
		t.Errorf("the card's screen line: %+v", l)
	}
}

// "make a phone screen with these cards, the first one large": one line;
// xbind keeps the first card within its tile's bounds and says so, and the
// model is told what that note means.
func TestWsEvalPhoneScreenOfCards(t *testing.T) {
	fx, s := screenFix(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("phone screen")), callTools(tc("p1", "plan_propose",
		`{"title":"On call, on the phone","changes":[{"kind":"screen.new","args":{"name":"On call","phone":true,"layout":[{"tile":"apps/crm","span":8,"rows":4},"apps/inbox","apps/notes"]},"why":"your cards for being on call, CRM first and large"}]}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("Proposed: a phone screen of three cards. The CRM card is as large as it can be: 4 wide.")).once()
	fx.say(t, s, "make a phone screen with the CRM, the inbox and notes, the first one large")
	fx.idle(t, s)
	got := fx.toolResult(t, s, "plan_propose")
	for _, want := range []string{"1. [screen.new] Add the phone screen “On call” to your screens: 3 cards — NOTE: apps/crm: 8×4 is outside what its card allows, so 4×4",
		"xbin's NOTE on line 1 says where the screen will differ from your layout"} {
		if !strings.Contains(got, want) {
			t.Errorf("the proposal lacks %q:\n%s", want, got)
		}
	}
	if _, args := screenLineArgs(t, fx, 1); args != `{"layout":[{"rows":4,"span":8,"tile":"apps/crm"},"apps/inbox","apps/notes"],"name":"On call","phone":true}` {
		t.Errorf("the line as sent: %s", args)
	}
}

// The person switched off "Let my agent see and arrange my screens": the
// look says so, and a line on their own screens is refused by xbind before
// anything is proposed — the model is given xbind's words and what to say.
// A line xbind refuses for a tile it can't see passes on its words too.
func TestWsEvalScreensSwitchedOffAndRefusals(t *testing.T) {
	fx, s := screenFix(t)
	f := fakeOf(fx.ag)
	fx.x.mu.Lock()
	fx.x.scr.off = true
	fx.x.mu.Unlock()
	f.on(forRun(s.Run, lastUser("tidy my Home")), callTools(tc("l1", "screens", `{}`))).once()
	f.on(forRun(s.Run, lastTool("screens")), callTools(tc("p1", "plan_propose",
		`{"title":"Tidy Home","changes":[{"kind":"screen.layout","args":{"screen":"me/home","layout":["apps/orders","apps/invoices"]},"why":"you asked me to tidy Home"}]}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("I can't: you switched off letting me arrange your screens. It is in the workspace agent's Preferences.")).once()
	fx.say(t, s, "tidy my Home screen")
	fx.idle(t, s)
	if got := fx.toolResult(t, s, "screens"); !strings.Contains(got, `Your person switched off "Let my agent see and arrange my screens"`) || strings.Contains(got, "me/home") {
		t.Errorf("the look: %s", got)
	}
	got := fx.toolResult(t, s, "plan_propose")
	for _, want := range []string{"Nothing was proposed — xbin refused it: line 1 (screen.layout): your person switched off \"Let my agent see and arrange my screens\"",
		"Tell your person in one line, and that the switch is theirs (the workspace agent's Preferences); don't propose their screens' change another way"} {
		if !strings.Contains(got, want) {
			t.Errorf("the refusal lacks %q:\n%s", want, got)
		}
	}
	if len(fx.x.sets) != 0 {
		t.Errorf("a plan was proposed: %v", fx.x.calls)
	}
	// an org's screen is not the person's to hide; a tile xbind doesn't know is refused in its words
	if got := fx.tool(t, s, "plan_propose", map[string]any{"title": "Desk", "changes": []any{map[string]any{"kind": "screen.layout", "why": "asked",
		"args": map[string]any{"screen": "org/sales/desk", "layout": []any{"apps/invoices", "apps/nope"}}}}}); !strings.Contains(got, "no tile apps/nope that you can see") {
		t.Errorf("an unknown tile: %s", got)
	}
}

// A plan's screen lines decided: a shared screen's line starts unticked
// with xbind's warning; one the person left out, one applied, and — in a
// second plan — one whose screen moved since: each told as it came out,
// the moved one with what to do.
func TestWsEvalScreenLinesDecided(t *testing.T) {
	fx, s := screenFix(t)
	fakeOf(fx.ag).on(forRun(s.Run, lastUser("your person decided")), say("Told."))
	plan := map[string]any{"title": "Screens", "changes": []any{
		map[string]any{"kind": "screen.set", "args": map[string]any{"screen": "Home", "name": "Start"}, "why": "you asked to call it Start"},
		map[string]any{"kind": "screen.layout", "args": map[string]any{"screen": "Sales desk", "layout": []any{map[string]any{"tile": "apps/invoices", "span": 4, "rows": 3}, "Orders"}}, "why": "Orders on the desk too"},
	}}
	got := fx.tool(t, s, "plan_propose", plan)
	for _, want := range []string{"1. [screen.set] Rename your screen “Home” to “Start”", "2. [screen.layout] Arrange the screen “Sales desk” of sales: adds apps/orders — WARNING: SHARED: everyone in sales sees this screen",
		"Line 1 changes your person's own screens: it starts ticked", "Line 2 changes a screen other people see (its WARNING says who): it starts unticked — say so in one line."} {
		if !strings.Contains(got, want) {
			t.Errorf("the proposal lacks %q:\n%s", want, got)
		}
	}
	fx.x.applyPlan(planOf(t, fx).ID, []int{1}, 0)
	fx.notify(t)
	waitFor(t, "the decision", func() bool { return len(fx.updates(t, s)) == 1 })
	fx.idle(t, s)
	up := fx.updates(t, s)[0]
	for _, want := range []string{"Rename your screen “Home” to “Start” — applied — xbin wrote it", "The screen is me/home",
		"adds apps/orders — WARNING: SHARED: everyone in sales sees this screen: the change is theirs too — left out by your person — that screen stays as it was. Don't propose it again unless they ask"} {
		if !strings.Contains(up, want) {
			t.Errorf("the decision lacks %q:\n%s", want, up)
		}
	}
	// a screen that moved after it was proposed: nothing applied, look again and propose again
	fx.x.mu.Lock()
	fx.x.scr.stale = true
	fx.x.mu.Unlock()
	fx.tool(t, s, "plan_propose", map[string]any{"title": "Home again", "changes": []any{
		map[string]any{"kind": "screen.layout", "args": map[string]any{"screen": "me/home", "layout": map[string]any{"col": []any{"apps/orders", "apps/invoices"}}}, "why": "Orders above Invoices"}}})
	fx.x.applyPlan(planOf(t, fx).ID, []int{1}, 0)
	fx.notify(t)
	waitFor(t, "the second decision", func() bool { return len(fx.updates(t, s)) == 2 })
	fx.idle(t, s)
	up = fx.updates(t, s)[1]
	for _, want := range []string{"out of date (someone changed this after you proposed it; xbin left it alone) (xbin said: the screen changed since the plan was proposed: nothing was applied — ask your agent to propose it again)",
		"— nothing was applied. If it is still wanted, look at the screen again (screens) and propose the line again from what is there now"} {
		if !strings.Contains(up, want) {
			t.Errorf("the stale decision lacks %q:\n%s", want, up)
		}
	}
}
