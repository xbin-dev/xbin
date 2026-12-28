package boot

import (
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/push"
)

// covers D343, D347 — the door's notify_user end to end: an xbind in this
// process (the hold's rig), the real agent host and bx __agent-mcp, and the
// scripted agent calling it from a session whose network scope is none.
// The row lands in the session's person's inbox (the owner token's
// session: "owner"), opening the session, in its group, at the level
// asked; a key's second call replaces it; the session is offered it. A
// turn whose notify_user reached its person raises no automatic "Agent
// finished" row beside it (D347, push/turntold.go); a turn that notified
// nobody does.
// (The same token's own POST /notify links the tile: internal/push
// TestDoorMarkerIsTheSessions.)
func TestDoorNotifyEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	x := bootHold(t)
	const tile = "apps/tt-notify"
	x.staticTile(t, tile, "<!doctype html><title>notify</title>")
	id := x.openNet(t, tile, "none")
	text := x.door(t, id, "notify_user", `{"title":"The nightly check failed","body":"2 of 40 tests","level":"important","key":"nightly"}`)
	if !strings.Contains(text, "| notify_user: Listed in owner's notifications as important. Opening it opens this session. A later call with the key nightly replaces it; with done: true it says it is done.") {
		t.Fatalf("notify_user: %q", text)
	}
	rows := func() []inbox.Row {
		t.Helper()
		x.st.Push.Flush()
		p, err := x.st.Inbox.List(push.OwnerUser, inbox.Query{View: inbox.ViewAll, Limit: inbox.MaxLimit})
		if err != nil {
			t.Fatal(err)
		}
		var out []inbox.Row
		for _, r := range p.Items {
			if r.Tile == tile && r.Sender == inbox.SenderTile {
				out = append(out, r)
			}
		}
		return out
	}
	got := rows()
	if len(got) != 1 {
		t.Fatalf("rows: %+v", got)
	}
	r := got[0]
	if r.Link != "agent/"+id || r.Group == nil || r.Group.Key != "agent/"+id || r.Kind != "tile.notify" || r.Level != inbox.Important ||
		r.Title != "The nightly check failed" || r.Body != "2 of 40 tests" || r.Ref != "agent:"+id+":nightly" || r.State != inbox.Unread {
		t.Fatalf("the row: %+v group %+v", r, r.Group)
	}
	// the key again: the same row, sent twice
	x.door(t, id, "notify_user", `{"title":"The nightly check failed again","key":"nightly"}`)
	if got := rows(); len(got) != 1 || got[0].Count != 2 || got[0].Title != "The nightly check failed again" || got[0].Level != inbox.Normal {
		t.Fatalf("a key's second call: %+v", got)
	}
	// done: it goes from in front of its person, by the key alone
	if text := x.door(t, id, "notify_user", `{"key":"nightly","done":true}`); !strings.Contains(text, "| notify_user: Done: nothing under the key nightly stands in front of them any more.") {
		t.Fatalf("done: %q", text)
	}
	if got := rows(); len(got) != 1 || got[0].State != inbox.Resolved {
		t.Fatalf("after done: %+v", got)
	}
	// the tools the session is offered name it
	if text := x.door(t, id, "tile_status", `{}`); !strings.Contains(text, "notify_user") {
		t.Fatalf("tools offered: %q", text)
	}
	// those turns notified nobody: their end is xbind's row, taken over by the next's (or ended as the next
	// began) — the two turns before them (each with its notify_user) raised none
	var turn []inbox.Row
	x.poll(10*time.Second, func() bool {
		x.st.Push.Flush()
		p, err := x.st.Inbox.List(push.OwnerUser, inbox.Query{View: inbox.ViewAll, Limit: inbox.MaxLimit})
		if err != nil {
			t.Fatal(err)
		}
		turn = turn[:0]
		for _, r := range p.Items {
			if r.Sender == inbox.SenderXbin && r.Kind == push.KindAgentTurn && r.Link == "agent/"+id {
				turn = append(turn, r)
			}
		}
		return len(turn) > 0
	})
	if len(turn) != 1 || turn[0].Count > 2 || turn[0].Level != inbox.Quiet {
		t.Fatalf("xbind's turn-end rows of the session: %+v", turn)
	}
}
