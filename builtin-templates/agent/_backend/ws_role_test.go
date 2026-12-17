package main

import (
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// covers nx-fix-b B3 — the workspace agent's context says whether its
// person is a workspace admin (xbind's GET /delegate/state `admin`): an
// admin is told where they wipe at once and turn a tile on, as their own
// act; a person who is none that a sooner wipe isn't theirs and where a
// tile they manage comes back; an xbind that says no role, nothing. A plan's
// line that deletes or switches off a tile says whether they manage it:
// a line on a tile they manage (personal), on another's as an admin (an
// admin's line), and one they may not make (blocked) says neither. The
// stable prompt says no line enables or wipes a tile.
func TestWsRoleFacts(t *testing.T) {
	fx := newWsFix(t)
	main := fx.main(t)
	t.Cleanup(wsOffForget)
	prompt := func(admin *bool) string {
		t.Helper()
		fx.x.mu.Lock()
		fx.x.state.Admin = admin
		fx.x.mu.Unlock()
		wsOffForget()
		return fx.ag.wsPromptFor(wsRunOf(t, fx.ag, main.Run), Config{})
	}
	yes, no := true, false
	if p := prompt(&yes); !strings.Contains(p, "\nYour person is a workspace admin.") || !strings.Contains(p, "admin console, Deleted tiles, Wipe now") ||
		strings.Contains(p, "no workspace admin") {
		t.Errorf("an admin's session isn't told their role:\n%s", p)
	}
	if p := prompt(&no); !strings.Contains(p, "\nYour person is no workspace admin, so the admin console isn't theirs") ||
		!strings.Contains(p, "a wipe sooner than the 7 days is a workspace admin's alone") || !strings.Contains(p, "their Deleted tiles page (/xbin/deleted)") ||
		!strings.Contains(p, "from its tile menu (show hidden, Enable)") || strings.Contains(p, "Wipe now") {
		t.Errorf("a manager who is no admin isn't told their role:\n%s", p)
	}
	if p := prompt(nil); strings.Contains(p, "workspace admin") {
		t.Errorf("an xbind that says no role: a role is said anyway:\n%s", p)
	}

	notes := func(it xbin.ChangeSetItem) string { return wsPlanNotes(wsChangeSet{Items: []xbin.ChangeSetItem{it}}) }
	own := xbin.ChangeSetItem{N: 1, Kind: "tile.delete", Line: "Delete the tile apps/old"}
	if n := notes(own); !strings.Contains(n, "Your person manages that tile: it is their own act.") || strings.Contains(n, "doesn't manage") {
		t.Errorf("a line on a tile its person manages: %s", n)
	}
	other := own
	other.Kind, other.Admin = "tile.disable", true
	if n := notes(other); !strings.Contains(n, "Your person doesn't manage that tile: they act on it as a workspace admin.") || strings.Contains(n, "manages that tile: it is") {
		t.Errorf("a workspace admin's line on another's tile: %s", n)
	}
	neither := own
	neither.Blocked = "deleting a tile is its managers' — its owner, its org's admins, or a workspace admin"
	if n := notes(neither); strings.Contains(n, "manage that tile") || strings.Contains(n, "manages that tile") || !strings.Contains(n, "xbin can't apply line 1") {
		t.Errorf("a line its person may not make: %s", n)
	}
	if !strings.Contains(wsSystem(), "No line turns a tile back on or wipes one: never offer either") {
		t.Error("the stable prompt doesn't say no line enables or wipes a tile")
	}
}
