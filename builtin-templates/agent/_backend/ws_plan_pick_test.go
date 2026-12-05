package main

import (
	"encoding/json"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// A plan whose binding the person changed on xbin's review before applying
// it (D280): the decision's update says, for that line, what was applied in
// xbind's words and what the agent proposed, and to tell a tile agent it
// told otherwise; the card keeps the line as applied, marked picked.
func TestWsEvalPlanPickedByThePerson(t *testing.T) {
	fx := newWsFix(t)
	slotTiles(fx)
	fx.x.mu.Lock()
	fx.x.addTile(wsTile{Path: "apps/crm2", Title: "CRM 2", Kind: "go", Status: "running", Agent: "full", Level: "terminal"})
	fx.x.provides["apps/crm2"] = "crm"
	fx.x.mu.Unlock()
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("new CRM leads")), callTools(tc("p1", "plan_propose", wsSlotPlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan of four changes waits for you.")).once()
	fx.say(t, s, "Make a bot that posts new CRM leads to Slack.")
	fx.idle(t, s)
	cs := planOf(t, fx)

	// the person binds the crm slot to apps/crm2 instead, and applies the plan
	fx.x.pick(cs.ID, 3, "apps/crm2")
	f.on(forRun(s.Run, lastUser("Line 2 started tile agent #1")), say("Applied — with apps/crm2 for the crm slot, as you chose.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3, 4}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Applied — with apps/crm2") })
	fx.idle(t, s)
	up := fx.updates(t, s)[0]
	want := "Line 3 waits, with your person's change: Bind apps/bot's crm to apps/crm2 — you proposed apps/crm. If the tile agent was told about apps/crm, tell it what its slot is bound to now."
	if !strings.Contains(up, want) || strings.Contains(up, "Line 4 waits, with your person's change") {
		t.Fatalf("the decision's update lacks the picked line's words (%q):\n%s", want, up)
	}
	if !strings.Contains(up, "3. [binding.set] Bind apps/bot's crm to apps/crm2") {
		t.Fatalf("the update's list doesn't say the line as applied:\n%s", up)
	}
	var meta wsPlanMeta
	_ = json.Unmarshal(fx.ag.db.wsReqs(`WHERE run_id=?`, s.Run)[0].Body, &meta)
	if l := meta.Lines[2]; !l.Picked || l.Line != "Bind apps/bot's crm to apps/crm2" || meta.Lines[3].Picked {
		t.Fatalf("the card's lines: %+v", meta.Lines)
	}
}

// The words for a line applied as picked, and none for the others.
func TestWsPickedWords(t *testing.T) {
	it := xbinItem(`{"n":2,"kind":"binding.set","line":"Bind apps/app's crm to apps/crm2","result":"applied","picked":true,"proposed":{"component":"apps/app","slot":"crm","providers":["apps/crm"]}}`)
	if got := wsPickedWords(it); got != "\nLine 2 was applied with your person's change: Bind apps/app's crm to apps/crm2 — you proposed apps/crm. If the tile agent was told about apps/crm, tell it what its slot is bound to now." {
		t.Fatalf("applied as picked: %q", got)
	}
	for _, raw := range []string{`{"n":2,"kind":"binding.set","line":"x","result":"applied"}`, `{"n":2,"kind":"binding.set","line":"x","result":"failed","picked":true,"proposed":{"provider":"a"}}`} {
		if got := wsPickedWords(xbinItem(raw)); got != "" {
			t.Fatalf("%s: %q", raw, got)
		}
	}
}

func xbinItem(raw string) (it xbin.ChangeSetItem) {
	_ = json.Unmarshal([]byte(raw), &it)
	return it
}
