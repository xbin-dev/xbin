// ws_tools_danger.go — what the conversation is told of a plan's line that
// switches a tile off or deletes it (D353; xbind's
// docs/protocol/delegation.md §Lines that disable or delete a tile). The
// agent proposes such a line only when its person asked for that tile to
// go; xbind writes what goes with it, and the person approves it on xbin's
// red review by typing the tile's path. Of the line the agent reads its
// sentence, its outcome and what it made (a deleted tile's record and when
// it is wiped) — never xbind's facts of the tile — and it tells its person
// in plain words what came of it and where it is undone.
package main

import (
	"encoding/json"
	"fmt"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsDangerKind: a line that switches a tile off or deletes it.
func wsDangerKind(kind string) bool { return kind == "tile.disable" || kind == "tile.delete" }

// wsDangerOutcome is what a decided danger line adds to its result ("" for
// another kind, or one not decided).
func wsDangerOutcome(it xbin.ChangeSetItem) string {
	if !wsDangerKind(it.Kind) {
		return ""
	}
	nothing := map[bool]string{true: "nothing was deleted", false: "nothing was switched off"}[it.Kind == "tile.delete"]
	switch it.Result {
	case "applied":
		if it.Kind == "tile.disable" {
			return " — switched off, as your person: its backend stopped and it left the tile listing; its terminals and agent sessions still work. Your person (its manager) turns it back on from its tile menu in xbin's sidebar (behind show hidden, Enable) or with bx enable; a workspace admin also in the admin console (components, Enable). Tell your person that, in one line"
		}
		var o struct{ ID, Tile, WipesAt string }
		_ = json.Unmarshal(it.Out, &o)
		when := "in 7 days"
		if at, err := time.Parse(time.RFC3339Nano, o.WipesAt); err == nil {
			when = "on " + at.UTC().Format("2 Jan 2006, 15:04 UTC")
		}
		// Where your person restores it: the notice their own delete raises
		// above xbin's screen (Undo), and once that is gone xbind's page of
		// deleted tiles, which every manager can open (nx-fix-b B2) — the
		// admin console is a workspace admin's alone, and a real model
		// told only of it sent a person who isn't one there.
		return fmt.Sprintf(" — deleted, as your person. xbin holds it until its data is wiped %s; until then it is restored in place: by your person with Undo on the notice xbin shows above their screen, or from their Deleted tiles page (/xbin/deleted), or bx tile restore %s; a workspace admin also from the admin console's Deleted tiles. Tell your person that, in one line — and propose nothing to speed the wipe: no plan can; only a workspace admin wipes it sooner, from the admin console's Deleted tiles", when, orStr(clip(wsPlain(o.ID), 80), "<its id>"))
	case "rejected":
		return " — your person declined it: " + nothing + ". Don't propose it again unless they ask for it"
	case "failed", "stale", "blocked", "skipped":
		return " — " + nothing + ". Say so, with xbin's reason; don't look for another way to the same end"
	}
	return ""
}

// wsDangerDeclined is what a plan its person turned down whole says of its
// lines that would have deleted or switched off a tile ("" for any other):
// nothing happened, and it is not proposed again unasked.
func wsDangerDeclined(cs wsChangeSet) string {
	if cs.State != "rejected" {
		return ""
	}
	for _, it := range cs.Items {
		if wsDangerKind(it.Kind) {
			return "\nYour person declined this plan: no tile was deleted or switched off. Don't propose it again unless they ask for it."
		}
	}
	return ""
}
