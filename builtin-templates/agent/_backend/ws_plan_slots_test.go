package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// The paragraph a start's brief gains for the slots a plan binds ahead
// (D279): exactly the declaration, no provider and no service — it stays
// true whatever the person ticks — before xbin's standing lines, which
// stay the brief's end; a brief at its fields' limits still fits a start.
func TestWsSlotParagraph(t *testing.T) {
	one := wsSlotParagraph([]string{"crm"})
	if one != `Add to "interfaces" in this tile's xbin.json, exactly so and keeping what is there: "crm": {"kind": "http"} — these are the slots your person's plan binds. xbin binds each one they approved by itself once the manifest declares it exactly so; until a slot is bound, calls through it fail: show that on the page instead of crashing.` {
		t.Fatalf("one slot: %s", one)
	}
	two := wsSlotParagraph([]string{"users", "slack"})
	if !strings.HasPrefix(two, `Add to "interfaces" in this tile's xbin.json, exactly so and keeping what is there: "users": {"kind": "http"}, "slack": {"kind": "http"} — these are the slots your person's plan binds.`) {
		t.Fatalf("two slots: %s", two)
	}
	b := &wsBrief{Tile: "apps/bot", Goal: strings.Repeat("g", wsBriefField), DoneWhen: strings.Repeat("d", wsBriefField), LeaveAlone: strings.Repeat("l", wsBriefField),
		CheckBy: strings.Repeat("c", wsBriefField), Known: strings.Repeat("k", wsBriefField)}
	brief := wsBriefText(b, "alice")
	var many []string
	for i := 0; i < 20; i++ { // a plan holds at most 20 lines: never more slots than that
		many = append(many, strings.Repeat("s", 190)+string(rune('a'+i)))
	}
	for _, para := range []string{one, two, wsSlotParagraph(many)} {
		got := wsWithSlots(brief, para)
		if !strings.HasSuffix(got, "\n\n"+para+"\n\n"+xbin.BriefStanding) || !strings.HasPrefix(got, strings.TrimSuffix(brief, "\n\n"+xbin.BriefStanding)) {
			t.Fatalf("the paragraph is not right before xbin's standing lines:\n%s", got[len(got)-600:])
		}
		if strings.Count(got, strings.SplitN(xbin.BriefStanding, "\n", 2)[0]) != 1 {
			t.Fatal("xbin's standing lines' first line is in the brief more than once")
		}
		if args, _ := json.Marshal(map[string]any{"tile": "apps/bot", "brief": got, "harness": "claude", "mode": "default"}); len(args) > 64<<10 {
			t.Fatalf("a brief at its limits with the paragraph is %d bytes of arguments: over what a start carries (64 KiB of brief, 68 KiB of a line's arguments)", len(args))
		}
	}
}

// the person's tiles a new one reads and posts through: each provides one
// http service (one of them names none)
func slotTiles(fx *wsFix) {
	fx.x.mu.Lock()
	defer fx.x.mu.Unlock()
	fx.x.addTile(wsTile{Path: "apps/crm", Title: "CRM", Kind: "go", Status: "running", Agent: "full", Level: "terminal"})
	fx.x.addTile(wsTile{Path: "apps/slack", Title: "Slack bridge", Kind: "go", Status: "running", Agent: "full", Level: "terminal"})
	fx.x.addTile(wsTile{Path: "apps/hub", Title: "Hub", Kind: "go", Status: "running", Agent: "full", Level: "terminal"})
	fx.x.provides["apps/crm"], fx.x.provides["apps/slack"], fx.x.provides["apps/hub"] = "crm", "api", "*"
}

const wsSlotPlan = `{"title":"A bot that posts new CRM leads to Slack","changes":[
	{"kind":"tile.create","args":{"template":"starter","name":"Bot"},"why":"the bot lives in a tile of its own"},
	{"kind":"agent.start","args":{"tile":"Bot","goal":"Post each new CRM lead to Slack. Its crm slot reads apps/crm's leads (its API.md); its slack slot posts through apps/slack.","done_when":"a new lead shows in Slack within a minute"},"why":"a coding agent builds it"},
	{"kind":"binding.set","args":{"component":"Bot","slot":"crm","provider":"apps/crm"},"why":"it reads the leads"},
	{"kind":"binding.set","args":{"component":"Bot","slot":"slack","provider":"apps/slack"},"why":"it posts through the bridge"}]}`

// A plan that has a tile built which uses two others, as ONE plan (D279):
// xbind's dry run first says which lines bind a slot still to be declared,
// the start's brief gains the paragraph that says exactly what to declare —
// before xbin's standing lines — and the plan is filed with it; the model
// is shown the brief as amended; the decision and xbind's own apply later
// are told in the conversation's words for a slot.
func TestWsEvalPlanBindsSlotsAhead(t *testing.T) {
	fx := newWsFix(t)
	slotTiles(fx)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("new CRM leads")), callTools(tc("p1", "plan_propose", wsSlotPlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan of four changes waits for you.")).once()
	fx.say(t, s, "Make a bot that posts new CRM leads to Slack.")
	fx.idle(t, s)
	got := fx.toolResult(t, s, "plan_propose")
	// the prompt and the tool teach it: slots bound in the same plan, bindings rather than grants
	if !strings.Contains(wsSystem(), "A tile you build that calls other tiles gets an http slot bound to each, in the same plan (no grant.add).") {
		t.Error("the prompt doesn't teach binding a built tile's slots in the same plan")
	}
	for _, o := range f.callsFor(s.Run)[0].Tools {
		if o.Function.Name == "plan_propose" && (!strings.Contains(o.Function.Description, "or of a slot a tile agent is still to add, goes after that agent.start line") ||
			!strings.Contains(fmt.Sprint(o.Function.Parameters), "is bound in this same plan after that start") ||
			!strings.Contains(fmt.Sprint(o.Function.Parameters), "grant.add {from, target, role} only for a target that provides no interface")) {
			t.Errorf("plan_propose as offered doesn't teach slots bound ahead: %s", o.Function.Description)
		}
	}
	para := wsSlotParagraph([]string{"crm", "slack"})
	for _, want := range []string{
		"3. [binding.set] Bind apps/bot's crm to apps/crm", "4. [binding.set] Bind apps/bot's slack to apps/slack",
		"Line 2's brief, with the slots this plan binds ahead added by xbin before its standing lines", para,
		"Line 3 waits by design: your person approves it on the review, and xbin applies it by itself once apps/bot declares its crm slot",
		"Proposed as one plan; nothing is applied.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the plan's result lacks %q:\n%s", want, got)
		}
	}
	if fx.x.count("DescribePlan") != 1 || fx.x.count("ProposePlan") != 1 || len(fx.x.requests) != 0 {
		t.Fatalf("what was asked of xbind: %v", fx.x.calls)
	}
	cs := planOf(t, fx)
	brief := str(fx.x.planArgs[cs.ID+"/2"]["brief"])
	if !strings.HasSuffix(brief, "\n\n"+para+"\n\n"+xbin.BriefStanding) || strings.Contains(brief, "apps/crm\"") || strings.Contains(para, "apps/") || strings.Contains(para, "service") {
		t.Fatalf("the filed start's brief:\n%s", brief)
	}
	if !strings.Contains(brief, "Post each new CRM lead to Slack") {
		t.Fatalf("the agent's own text is gone from the brief:\n%s", brief)
	}
	for _, n := range []int{2, 3} {
		if w := cs.Items[n].Wait; w == nil || w.On != "slot" || w.Component != "apps/bot" {
			t.Fatalf("line %d as xbind described it: %+v", n+1, cs.Items[n])
		}
	}

	// applied: the slot lines wait, and the update says what each waits for
	f.on(forRun(s.Run, lastUser("Line 2 started tile agent #1")), say("Applied. The bot is being built; the two bindings wait for its slots.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3, 4}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Applied.") })
	fx.idle(t, s)
	up := fx.updates(t, s)
	if !strings.Contains(up[0], "Line 3 is approved and waits: xbin applies it by itself, as your person, once apps/bot declares its crm slot — an http slot in its manifest") ||
		!strings.Contains(up[0], "Once bound, apps/bot can call apps/crm as reader") {
		t.Fatalf("the decision's update:\n%s", up[0])
	}
	var meta wsPlanMeta
	_ = json.Unmarshal(fx.ag.db.wsReqs(`WHERE run_id=?`, s.Run)[0].Body, &meta)
	if l := meta.Lines[2]; l.Result != "waiting" || l.Waits != "apps/bot to declare its crm slot" {
		t.Fatalf("the card's waiting line: %+v", l)
	}
	// xbind applies line 3; line 4 lapses: the conversation is told each in its words
	f.on(forRun(s.Run, lastUser("was applied by xbin now")), say("The CRM binding is in; the Slack one lapsed — I'll propose it again.")).once()
	fx.x.waited(cs.ID, 3, "applied", "")
	fx.x.waited(cs.ID, 4, "lapsed", "apps/bot did not declare the slot slack within 24 hours of the plan being applied: nothing was bound")
	fx.notify(t)
	waitFor(t, "the waited lines' update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "The CRM binding is in") })
	fx.idle(t, s)
	last := fx.updates(t, s)
	l := last[len(last)-1]
	for _, want := range []string{"Line 3 of the plan, which waited for apps/bot to declare its crm slot, was applied by xbin now: Bind apps/bot's crm to apps/crm.",
		"Line 4 of the plan, which waited for apps/bot to declare its slack slot, was NOT applied"} {
		if !strings.Contains(l, want) {
			t.Errorf("the waited lines' update lacks %q:\n%s", want, l)
		}
	}
}

// A plan xbind's dry run says can't be applied as it stands is not filed:
// the model reads it as a dry run's answer. An xbind with no dry run gets
// the plan as it is.
func TestWsPlanWithADeadLineIsNotFiled(t *testing.T) {
	fx := newWsFix(t)
	slotTiles(fx)
	s := fx.main(t)
	dead := strings.Replace(wsSlotPlan, `"provider":"apps/slack"`, `"provider":"apps/hub"`, 1)
	var args map[string]any
	_ = json.Unmarshal([]byte(dead), &args)
	got := fx.tool(t, s, "plan_propose", args)
	for _, want := range []string{"As xbin would describe it", "(not proposed)", "can't be applied", "xbin can't apply a line of it as it stands: nothing was proposed", "provides several http services"} {
		if !strings.Contains(got, want) {
			t.Errorf("the answer lacks %q:\n%s", want, got)
		}
	}
	if fx.x.count("ProposePlan") != 0 || len(fx.x.sets) != 0 || fx.x.count("DescribePlan") != 1 {
		t.Fatalf("a plan with a dead line was filed: %v", fx.x.calls)
	}
	// an xbind from before plans had a dry run: filed as it is, nothing added to the brief
	fx.x.mu.Lock()
	fx.x.noDryRun = true
	fx.x.mu.Unlock()
	_ = json.Unmarshal([]byte(wsSlotPlan), &args)
	if got := fx.tool(t, s, "plan_propose", args); !strings.Contains(got, "Proposed as one plan") {
		t.Fatalf("on an xbind with no dry run: %s", got)
	}
	cs := planOf(t, fx)
	if brief := str(fx.x.planArgs[cs.ID+"/2"]["brief"]); strings.Contains(brief, "in this tile's xbin.json, exactly so") || !strings.HasSuffix(brief, xbin.BriefStanding) {
		t.Fatalf("the brief, filed where xbind describes nothing: %s", brief)
	}
}

// The mirror paragraph a provider's start gains for a both-ends wait
// (D336): the provide to add, exactly as the line pins it.
func TestWsProvideParagraph(t *testing.T) {
	one := wsProvideParagraph([]xbin.ChangeSetWait{{On: "both", Component: "apps/bot", Slot: "leads", Tile: "apps/leads", Service: "leads", Role: "reader"}})
	if one != `Add to "provides" in this tile's xbin.json, exactly so and keeping what is there: "leads": {"kind": "http", "service": "leads", "role": "reader"} — this tile's one http interface, which your person's plan binds apps/bot to. xbin binds it by itself once both tiles declare their ends exactly so: serve that interface from this tile's backend; another service or role, or a second http interface, is not what was approved, and nothing is bound.` {
		t.Fatalf("one provide: %s", one)
	}
	two := wsProvideParagraph([]xbin.ChangeSetWait{{Component: "apps/bot", Service: "leads", Role: "reader"}, {Component: "apps/report", Service: "leads", Role: "reader"}})
	if !strings.Contains(two, "which your person's plan binds apps/bot and apps/report to") {
		t.Fatalf("two consumers: %s", two)
	}
}

const wsBothPlan = `{"title":"A leads tile and a bot that reads it","changes":[
	{"kind":"tile.create","args":{"template":"starter","name":"Bot"},"why":"the bot lives in a tile of its own"},
	{"kind":"agent.start","args":{"tile":"Bot","goal":"Post each new lead to the team. Its leads slot reads apps/leads.","done_when":"a new lead is posted within a minute"},"why":"a coding agent builds it"},
	{"kind":"tile.create","args":{"template":"starter","name":"Leads"},"why":"the leads live in a tile of their own"},
	{"kind":"agent.start","args":{"tile":"Leads","goal":"Keep the team's leads, with an API that lists the new ones.","done_when":"GET /api/leads lists them"},"why":"a coding agent builds it"},
	{"kind":"binding.set","args":{"component":"Bot","slot":"leads","provider":"Leads","provides":{"service":"leads"}},"why":"the bot reads the leads"}]}`

// Two new tiles where one calls the other, as ONE plan (D336): the binding
// says what the provider is to provide, xbind's dry run says it waits for
// both ends, and each start's brief gains its paragraph — the slot in the
// consumer's, the provide in the provider's — before xbin's standing lines;
// the decision and xbind's own apply later are told in the words for both.
func TestWsEvalPlanBindsBothEndsAhead(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("reads it")), callTools(tc("p1", "plan_propose", wsBothPlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan of five changes waits for you.")).once()
	fx.say(t, s, "Make a leads tile and a bot that reads it.")
	fx.idle(t, s)
	got := fx.toolResult(t, s, "plan_propose")
	for _, o := range f.callsFor(s.Run)[0].Tools {
		if o.Function.Name == "plan_propose" && (!strings.Contains(o.Function.Description, "both ends unbuilt: give it provides, after both starts") ||
			!strings.Contains(fmt.Sprint(o.Function.Parameters), "provides {service, role?} only when the provider is a tile this plan's own tile agent is still to build too")) {
			t.Errorf("plan_propose as offered doesn't teach provides: %s", o.Function.Description)
		}
	}
	slot := wsSlotParagraph([]string{"leads"})
	provide := wsProvideParagraph([]xbin.ChangeSetWait{{On: "both", Component: "apps/bot", Slot: "leads", Tile: "apps/leads", Kind: "http", Service: "leads", Role: "reader"}})
	for _, want := range []string{
		"5. [binding.set] Bind apps/bot's leads to apps/leads",
		"Line 2's brief, with the slots this plan binds ahead", slot,
		"Line 4's brief, with the slots this plan binds ahead", provide,
		"Line 5 waits by design: your person approves it on the review, and xbin applies it by itself once apps/bot declares its leads slot and apps/leads provides leads for the role reader",
		"Proposed as one plan; nothing is applied.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the plan's result lacks %q:\n%s", want, got)
		}
	}
	cs := planOf(t, fx)
	bot, leads := str(fx.x.planArgs[cs.ID+"/2"]["brief"]), str(fx.x.planArgs[cs.ID+"/4"]["brief"])
	if !strings.HasSuffix(bot, "\n\n"+slot+"\n\n"+xbin.BriefStanding) || strings.Contains(bot, provide) {
		t.Fatalf("the consumer's filed brief:\n%s", bot)
	}
	if !strings.HasSuffix(leads, "\n\n"+provide+"\n\n"+xbin.BriefStanding) || strings.Contains(leads, slot) || !strings.Contains(leads, "Keep the team's leads") {
		t.Fatalf("the provider's filed brief:\n%s", leads)
	}
	if args := fx.x.planArgs[cs.ID+"/5"]; fmt.Sprint(args["provides"]) != "map[service:leads]" {
		t.Fatalf("the binding as filed: %v", args)
	}
	// applied: the line waits for both, and the update says so
	f.on(forRun(s.Run, lastUser("Line 2 started tile agent #1")), say("Applied. Both tiles are being built; the binding waits for both.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3, 4, 5}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Applied.") })
	fx.idle(t, s)
	up := fx.updates(t, s)
	if !strings.Contains(up[0], "Line 5 is approved and waits: xbin applies it by itself, as your person, once apps/bot declares its leads slot and apps/leads provides leads for the role reader") ||
		!strings.Contains(up[0], "Once bound, apps/bot can call apps/leads as reader") {
		t.Fatalf("the decision's update:\n%s", up[0])
	}
	var meta wsPlanMeta
	_ = json.Unmarshal(fx.ag.db.wsReqs(`WHERE run_id=?`, s.Run)[0].Body, &meta)
	if l := meta.Lines[4]; l.Result != "waiting" || l.Waits != "apps/bot to declare its leads slot and apps/leads to provide leads" {
		t.Fatalf("the card's waiting line: %+v", l)
	}
	f.on(forRun(s.Run, lastUser("was applied by xbin now")), say("The bot reads the leads now.")).once()
	fx.x.waited(cs.ID, 5, "applied", "")
	fx.notify(t)
	waitFor(t, "the waited line's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "The bot reads") })
	fx.idle(t, s)
	last := fx.updates(t, s)
	if l := last[len(last)-1]; !strings.Contains(l, "Line 5 of the plan, which waited for apps/bot to declare its leads slot and apps/leads to provide leads, was applied by xbin now: Bind apps/bot's leads to apps/leads.") {
		t.Fatalf("the waited line's update:\n%s", l)
	}
}

// Three tiles bound ahead to one provider (D336, the owner's VAT, PIT and
// calendar reading one invoices tile): the provider's start gets the
// provide once, naming all three tiles bound to it.
func TestWsProvideOnceForSeveralConsumers(t *testing.T) {
	cs := wsChangeSet{}
	for i, b := range []string{"apps/vat", "apps/pit", "apps/calendar"} {
		cs.Items = append(cs.Items, xbin.ChangeSetItem{N: 5 + i, Kind: "binding.set",
			Wait: &xbin.ChangeSetWait{On: "both", Component: b, Slot: "invoices", Tile: "apps/invoices", Kind: "http", Service: "invoices", Role: "reader"}})
	}
	waits := wsProvideWaits(cs, map[int][]string{1: {"apps/invoices"}, 2: {"apps/vat"}, 3: {"apps/pit"}, 4: {"apps/calendar"}})
	if len(waits) != 1 || len(waits[wsLineTile{1, "apps/invoices"}]) != 3 {
		t.Fatalf("the provider's start and its waits: %+v", waits)
	}
	para := wsProvideParagraph(waits[wsLineTile{1, "apps/invoices"}])
	if strings.Count(para, `"invoices": {"kind": "http", "service": "invoices", "role": "reader"}`) != 1 || strings.Count(para, `"kind": "http"`) != 1 ||
		!strings.Contains(para, "which your person's plan binds apps/vat, apps/pit and apps/calendar to.") {
		t.Fatalf("the provide, once, for three consumers: %s", para)
	}
}
