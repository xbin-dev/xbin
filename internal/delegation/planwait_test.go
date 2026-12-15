package delegation

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A provide wait reads and writes as it did before slot waits (no "on"),
// a slot wait carries on: "slot", a both-ends wait on: "both"; each says
// what it waits for in its own words, and lapses in them.
func TestPlanWaitKinds(t *testing.T) {
	var old PlanWait
	if err := json.Unmarshal([]byte(`{"component":"apps/assistant","slot":"mcp","tile":"apps/dice","kind":"http","service":"mcp","role":"reader"}`), &old); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(old)
	if old.SlotWait() || old.On != "" || strings.Contains(string(raw), `"on"`) || old.Awaited() != "apps/dice provides mcp" {
		t.Fatalf("a provide wait from before slot waits: %+v %s %q", old, raw, old.Awaited())
	}
	slot := PlanWait{On: WaitOnSlot, Component: "apps/bot", Slot: "crm", Tile: "apps/crm", Kind: "http", Service: "crm", Role: "reader"}
	raw, _ = json.Marshal(slot)
	if !slot.SlotWait() || !strings.HasPrefix(string(raw), `{"on":"slot",`) || slot.Awaited() != "apps/bot declares the slot crm" {
		t.Fatalf("a slot wait: %s %q", raw, slot.Awaited())
	}
	both := PlanWait{On: WaitOnBoth, Component: "apps/bot", Slot: "crm", Tile: "apps/crm", Kind: "http", Service: "crm", Role: "reader"}
	raw, _ = json.Marshal(both)
	if !both.BothWait() || both.SlotWait() || slot.BothWait() || old.BothWait() || !strings.HasPrefix(string(raw), `{"on":"both",`) ||
		both.Awaited() != "apps/bot declares the slot crm and apps/crm provides crm" {
		t.Fatalf("a both-ends wait (D336): %s %q", raw, both.Awaited())
	}
	past := time.Now().Add(-time.Minute)
	cs := ChangeSet{Items: []ChangeItem{
		{N: 1, Result: ItemWaiting, Wait: &ItemWait{PlanWait: old, Until: past}},
		{N: 2, Result: ItemWaiting, Wait: &ItemWait{PlanWait: slot, Until: past}},
		{N: 3, Result: ItemWaiting, Wait: &ItemWait{PlanWait: both, Until: past}},
	}}
	if !lapsed(&cs, time.Now()) {
		t.Fatal("nothing lapsed")
	}
	for i, want := range []string{
		"apps/dice did not provide mcp within 24 hours of the plan being applied: nothing was bound",
		"apps/bot did not declare the slot crm within 24 hours of the plan being applied: nothing was bound",
		"apps/bot did not declare the slot crm, or apps/crm did not provide crm, within 24 hours of the plan being applied: nothing was bound",
	} {
		if it := cs.Items[i]; it.Result != ItemLapsed || it.Error != want {
			t.Errorf("line %d: %s %q, want %q", i+1, it.Result, it.Error, want)
		}
	}
}
