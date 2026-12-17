package main

import (
	"encoding/json"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// What the conversation is told of a plan's line that deletes or switches
// off a tile (D353): proposed — that its person approves it on xbin's red
// review by typing the path, nothing else; decided — deleted and where it
// comes back (the record's id, the wipe's date), switched off and how it
// comes back, declined, or refused — nothing deleted, and no other way to
// the same end.
func TestWsDangerWords(t *testing.T) {
	if !hasStr(wsPlanKinds, "tile.delete") || !hasStr(wsPlanKinds, "tile.disable") {
		t.Fatalf("plan_propose's kinds: %v", wsPlanKinds)
	}
	del := xbin.ChangeSetItem{N: 1, Kind: "tile.delete", Line: "Delete the tile apps/old"}
	off := xbin.ChangeSetItem{N: 2, Kind: "tile.disable", Line: "Disable the tile apps/x"}
	notes := wsPlanNotes(wsChangeSet{Items: []xbin.ChangeSetItem{del, off}})
	for _, want := range []string{"Line 1 deletes a tile", "Line 2 switches off a tile", "typing the tile's path", "don't press"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes of a proposed plan miss %q: %s", want, notes)
		}
	}
	applied := del
	applied.Result, applied.Out = "applied", json.RawMessage(`{"id":"d20261216T090000Z-0a1b2c3d","tile":"apps/old","wipesAt":"2026-12-23T09:00:00Z"}`)
	if got := wsDangerOutcome(applied); !strings.Contains(got, "deleted, as your person") || !strings.Contains(got, "on 23 Dec 2026, 09:00 UTC") ||
		!strings.Contains(got, "bx tile restore d20261216T090000Z-0a1b2c3d") || !strings.Contains(got, "Deleted tiles") ||
		// the person's own way back first: the admin console is a workspace admin's alone
		!strings.Contains(got, "by your person with Undo on the notice") || !strings.Contains(got, "a workspace admin also from the admin console") ||
		// once the notice is gone: the page every manager can open (nx-fix-b B2)
		!strings.Contains(got, "or from their Deleted tiles page (/xbin/deleted)") ||
		// who can wipe sooner — a real model told "there is no such thing" said nobody could
		!strings.Contains(got, "only a workspace admin wipes it sooner") {
		t.Errorf("an applied delete: %s", got)
	}
	off.Result = "applied"
	// the person's own way back on first (a real model sent a manager to the admin console, or said only an admin may)
	if got := wsDangerOutcome(off); !strings.Contains(got, "switched off") || !strings.Contains(got, "terminals and agent sessions still work") ||
		!strings.Contains(got, "Your person (its manager) turns it back on from its tile menu") || !strings.Contains(got, "bx enable") {
		t.Errorf("an applied disable: %s", got)
	}
	for res, want := range map[string]string{"rejected": "your person declined it: nothing was deleted", "failed": "nothing was deleted", "stale": "nothing was deleted"} {
		it := del
		it.Result = res
		if got := wsDangerOutcome(it); !strings.Contains(got, want) {
			t.Errorf("%s: %s", res, got)
		}
	}
	if got := wsDangerOutcome(xbin.ChangeSetItem{Kind: "binding.set", Result: "applied"}); got != "" {
		t.Errorf("another kind: %q", got)
	}
	if got := wsDangerDeclined(wsChangeSet{State: "rejected", Items: []xbin.ChangeSetItem{del}}); !strings.Contains(got, "declined this plan: no tile was deleted or switched off") {
		t.Errorf("a plan declined whole: %q", got)
	}
	if got := wsDangerDeclined(wsChangeSet{State: "applied", Items: []xbin.ChangeSetItem{applied}}); got != "" {
		t.Errorf("an applied plan said declined: %q", got)
	}
	// the prompt says what these lines are for, and that they are never a fix
	if p := wsSystem(); !strings.Contains(p, "tile.disable and tile.delete are for when your person asked for that tile to go: never a fix") || strings.Contains(p, "You can't delete tiles") {
		t.Error("the prompt's words on deleting a tile")
	}
}

// The base prompt says who can wipe a deleted tile sooner (a workspace
// admin) — asked to "wipe it now", a real model told only "restorable for
// 7 days" said in one run of three that nobody could — and the plan tool's
// rule that a switched-off tile's managers turn it back on.
func TestWsDangerWhoUndoes(t *testing.T) {
	// (who, by the person's role, under "# This session": ws_role.go, TestWsRoleFacts)
	if !strings.Contains(wsSystem(), "No line turns a tile back on or wipes one: never offer either; say who can, and where (This session).") ||
		!strings.Contains(wsRoleUser, "a wipe sooner than the 7 days is a workspace admin's alone") || !strings.Contains(wsRoleAdmin, "Wipe now") {
		t.Error("the prompt says nothing of who wipes a deleted tile sooner")
	}
	for _, c := range wsPlanTools() {
		if c.Spec.Function.Name == "plan_propose" && !strings.Contains(mustJSON(c.Spec.Function.Parameters), "its managers or an admin turn it back on") {
			t.Error("plan_propose's tile.disable rule names only an admin to turn it back on")
		}
	}
}
