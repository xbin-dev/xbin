package broker

import (
	"encoding/json"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

// covers D351 (phase 3, the surfaces) — the deleted-tiles event reaches
// workspace admins' own sockets, as before, and now the admin console's
// frame an admin drives (its Deleted tiles tab is live): never a
// non-admin's console frame, a terminal's frame, view-as, another tile's
// frame or a person who isn't an admin. Its JSON is {op, id, tile} alone.
func TestDeletedEventVisibleTo(t *testing.T) {
	b, st := orgFixture(t)
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/calendar", Target: "xbin", Role: "admin"})
	}); err != nil {
		t.Fatal(err)
	}
	const console = "apps/calendar" // the tile granted xbin admin: the admin console here
	frame := func(uid, gen string) auth.Principal {
		return auth.Principal{Component: console, UserID: uid, Via: "frame", Gen: gen}
	}
	viewAs := frame("root2", "s.v")
	viewAs.Impersonator = "root2"
	ev := deletedEvent{Op: "deleted", ID: "d20261216T120000Z-0123abcd", Tile: "apps/x", console: b.adminConsoleOf}
	for _, tc := range []struct {
		name string
		p    auth.Principal
		want bool
	}{
		{"a workspace admin's own socket", principalFor(t, st, "root2"), true},
		{"the root token's own socket", auth.Principal{Owner: true}, true},
		{"the admin console's frame, an admin's login", frame("root2", "s.a"), true},
		{"the admin console's frame, the root token's login", frame("", "o.x"), true},
		{"the admin console's frame, a non-admin's login", frame("bob", "s.b"), false},
		{"the admin console's frame, an org admin's login", frame("carol", "s.c"), false},
		{"a frame a terminal minted", frame("root2", "u.e.0"), false},
		{"a view-as frame", viewAs, false},
		{"another tile's frame", auth.Principal{Component: "apps/email", UserID: "root2", Via: "frame", Gen: "s.a"}, false},
		{"a non-admin's own socket", principalFor(t, st, "bob"), false},
		{"a delegate", auth.Principal{UserID: "root2", Agent: "xbin/wsagent", Via: "delegate"}, false},
	} {
		if got := ev.VisibleTo(tc.p); got != tc.want {
			t.Errorf("%s: visible %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := (deletedEvent{Op: "deleted"}).VisibleTo(frame("root2", "s.a")); got {
		t.Error("an event without the console check reached a frame")
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"op":"deleted","id":"d20261216T120000Z-0123abcd","tile":"apps/x"}` {
		t.Errorf("json %s", raw)
	}
}
