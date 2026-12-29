package push

// covers D441 — a session that somebody else than its person ended, an
// admin's Stop: one notification that says who, which outlives the session;
// none where they were watching it.

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/inbox"
)

func TestASessionSomebodyElseEnded(t *testing.T) {
	watching := false
	r := newInboxRig(t, func(o *Options) {
		o.Grace = -1
		o.Watching = func(user, session string) bool { return watching && user == "alice" && session == "s1" }
	})
	e := EndedSession{User: "alice", ID: "s1", Tile: "apps/cal", More: 5, Name: "Two lines", Why: "Ada, an admin, ended this session.", Agent: true}
	watching = true
	r.s.SessionEnded(e)
	r.s.Flush()
	if rows := r.rows("alice", inbox.ViewAll); len(rows) != 0 {
		t.Fatalf("she watched it end: %+v", rows)
	}
	watching = false
	r.s.SessionEnded(e)
	r.s.SessionGone("alice", "s1", "apps/cal")
	r.s.Flush()
	row := r.byRef("agent:s1:ended")
	if row.State != inbox.Unread || row.Level != inbox.Normal || row.Title != "Session ended — cal and 5 more" || row.Body != "“Two lines”: Ada, an admin, ended this session." || row.Link != "agent/s1" {
		t.Fatalf("her row: %+v", row)
	}
	r.s.SessionEnded(EndedSession{User: "alice", ID: "t1", Tile: "apps/cal", Why: "Ada, an admin, ended this session."})
	r.s.SessionEnded(EndedSession{User: "alice", ID: "t2", Tile: "apps/cal", Why: "x", Watched: true})
	r.s.SessionEnded(EndedSession{User: "nobody", ID: "t3", Tile: "apps/cal", Why: "x"})
	r.s.Flush()
	if row := r.byRef("agent:t1:ended"); row.Title != "Terminal ended — cal" || row.Link != "c/apps/cal/" {
		t.Errorf("a terminal's: %+v", row)
	}
	if rows := r.rows("alice", inbox.ViewAll); len(rows) != 2 {
		t.Errorf("%d rows, want 2: %+v", len(rows), rows)
	}
}
