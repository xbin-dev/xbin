package deployments

import (
	"errors"
	"net/http"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D344 — who may build a tile now is judged by reload now's row
// (ruleCode): people with terminal level (admins included) and the tile's
// own terminal and agent sessions while their person has it; never another
// tile's credential, the tile's frames or its backend, a reader, or a
// view-as session's change (its read passes); onto a protected primary
// only a tile manager in their own session; a sealed component never.
func TestMayBuildNow(t *testing.T) {
	pl := azPlane()
	term := func(tile, user string, u *users.User) auth.Principal {
		return auth.Principal{Component: tile, UserID: user, User: u, Via: "terminal"}
	}
	viewAs := azAda
	viewAs.Impersonator = "owner"
	open := Subject{Tile: "apps/crm", Deployment: "main"}
	protected := Subject{Tile: "apps/crm", Deployment: "main", Protected: true, Record: true, Seq: 3}
	for _, c := range []struct {
		name   string
		pr     auth.Principal
		s      Subject
		change bool
		status int // 0: allowed
	}{
		{"an admin", azAda, open, true, 0},
		{"a person with terminal level", azDev, open, true, 0},
		{"a reader", azReader, open, true, http.StatusForbidden},
		{"the tile's agent session, its person with terminal level", term("apps/crm", "dev", azDev.User), open, true, 0},
		{"the tile's session, nobody driving it", term("apps/crm", "", nil), open, true, 0},
		{"the tile's session, its person a reader", term("apps/crm", "rita", azReader.User), open, true, http.StatusForbidden},
		{"another tile's session", term("apps/other", "dev", azDev.User), open, true, http.StatusForbidden},
		{"the tile's frame", auth.Principal{Component: "apps/crm", UserID: "dev", User: azDev.User, Via: "frame"}, open, true, http.StatusForbidden},
		{"the tile's backend", auth.Principal{Component: "apps/crm", Via: "instance"}, open, true, http.StatusForbidden},
		{"a view-as session's build", viewAs, open, true, http.StatusForbidden},
		{"a view-as session's read", viewAs, open, false, 0},
		{"a protected primary: the agent session", term("apps/crm", "dev", azDev.User), protected, true, http.StatusForbidden},
		{"a protected primary: a terminal-level person", azDev, protected, true, http.StatusForbidden},
		{"a protected primary: its manager", azMia, protected, true, 0},
		{"a sealed component", azAda, Subject{Tile: "xbin/agent", Deployment: "main"}, true, http.StatusBadRequest},
	} {
		err := pl.mayBuildNow(c.pr, c.s, c.change)
		var e *Error
		switch {
		case c.status == 0 && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.status != 0 && (!errors.As(err, &e) || e.Status != c.status):
			t.Errorf("%s: %v, want %d", c.name, err, c.status)
		}
	}
	// the exported form reads the subject from the record: the zero state
	if err := pl.MayBuildNow(azDev, "apps/crm", "main", true); err != nil {
		t.Errorf("MayBuildNow on a tile without a record: %v", err)
	}
	if err := pl.MayBuildNow(azReader, "apps/crm", "main", false); err == nil {
		t.Error("a reader reads a tile's hold")
	}
}
