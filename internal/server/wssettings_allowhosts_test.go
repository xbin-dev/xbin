package server

import (
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// covers the review of 2026-12-07, finding 3 (c) — imports.allowHosts lets
// every member's imports reach the hosts it names, this server and its
// network included, and imports.privateHosts every private host at once
// (the fix left that one on the admin gate until 2026-12-08, which made the
// list's gate moot): each is written by a workspace admin in their own
// session (a cookie, a device, the root token) or through the admin tile's
// frame standing in for its person — never with a tile's credential (a
// terminal, a coding agent, a frame or backend of a tile holding the xbin
// admin grant), a workspace agent's, or a view-as session. Before, the PUT
// took every principal the admin gate takes. The other settings keep their
// gate.
func TestAllowHostsAreWrittenByAPersonOnly(t *testing.T) {
	s := &Server{Pol: adminTilePolicy{}, Hub: events.NewHub(),
		Settings: wssettings.New(filepath.Join(t.TempDir(), "workspace-settings.json"))}
	admin := &users.User{ID: "ana", Role: users.RoleAdmin}
	s.AdminFrameDriver = func(p auth.Principal) (auth.Principal, bool) {
		if p.LoginFrame() && p.Component == "apps/admin" {
			return auth.Principal{UserID: "ana", User: admin, Via: p.Via, Gen: p.Gen}, true
		}
		return auth.Principal{}, false
	}
	for _, tc := range []struct {
		name  string
		p     auth.Principal
		hosts int // the answer to a write of imports.allowHosts
		other int // to a write of another setting
	}{
		{"the root token", auth.Principal{Owner: true, Via: "bearer"}, 200, 200},
		{"an admin's own session", auth.Principal{UserID: "ana", User: admin, Via: "session"}, 200, 200},
		{"the admin tile's frame, for its person", auth.Principal{Component: "apps/admin", Via: "frame", UserID: "ana", User: admin, Gen: "s.1"}, 200, 200},
		{"an admin's terminal", auth.Principal{Component: "apps/email", UserID: "ana", User: admin, Via: "terminal"}, 403, 200},
		{"a coding agent in an admin's terminal", auth.Principal{Component: "apps/email", UserID: "ana", User: admin, Via: "terminal", Deployment: "dev"}, 403, 200},
		{"an admin's frame of another tile", auth.Principal{Component: "apps/email", Via: "frame", UserID: "ana", User: admin, Gen: "s.1"}, 403, 200},
		{"the admin tile's backend", auth.Principal{Component: "apps/admin", Via: "instance"}, 403, 200},
		{"the admin tile's terminal", auth.Principal{Component: "apps/admin", Via: "terminal", UserID: "ana", User: admin, Gen: "t.1"}, 403, 200},
		{"an admin's view-as session", auth.Principal{UserID: "ana", User: admin, Via: "session", Impersonator: "ana"}, 403, 200},
		{"a workspace agent", auth.Principal{UserID: "ana", User: admin, Via: "delegate", Agent: "ana"}, 403, 403},
		{"a person who isn't an admin", auth.Principal{UserID: "bob", User: &users.User{ID: "bob", Role: users.RoleUser}, Via: "session"}, 403, 403},
	} {
		if w := callAs(s.apiWorkspaceSettingsPut, tc.p, "PUT", "/workspace-settings", `{"imports":{"allowHosts":["git.lan"]}}`); w.Code != tc.hosts {
			t.Errorf("%s: PUT imports.allowHosts = %d, want %d: %s", tc.name, w.Code, tc.hosts, w.Body)
		}
		// the switch for every private host at once is the wider of the two:
		// the same people write it, turning it on and turning it off.
		if w := callAs(s.apiWorkspaceSettingsPut, auth.Principal{Owner: true, Via: "bearer"}, "PUT", "/workspace-settings", `{"imports":{"privateHosts":false}}`); w.Code != 200 {
			t.Fatalf("%s: switching imports.privateHosts off first = %d: %s", tc.name, w.Code, w.Body)
		}
		for _, body := range []string{`{"imports":{"privateHosts":true}}`, `{"imports":{"privateHosts":false}}`, `{"imports":{"mode":"notify","privateHosts":true}}`} {
			if w := callAs(s.apiWorkspaceSettingsPut, tc.p, "PUT", "/workspace-settings", body); w.Code != tc.hosts {
				t.Errorf("%s: PUT %s = %d, want %d: %s", tc.name, body, w.Code, tc.hosts, w.Body)
			}
		}
		if tc.hosts == 403 {
			if cur, _ := s.Settings.Load(); cur.Imports.AllowsPrivateHosts() {
				t.Errorf("%s: a refused write turned imports.privateHosts on", tc.name)
			}
		}
		if w := callAs(s.apiWorkspaceSettingsPut, tc.p, "PUT", "/workspace-settings", `{"imports":{"mode":"notify"}}`); w.Code != tc.other {
			t.Errorf("%s: PUT imports.mode = %d, want %d: %s", tc.name, w.Code, tc.other, w.Body)
		}
	}
}
