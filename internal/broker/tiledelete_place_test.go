package broker

import (
	"context"
	"strings"
	"testing"
	"time"
)

// noticeOf is the last notice of kind user got (zero: none).
func (l *noticeLog) noticeOf(user, kind string) TileNotice {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out TileNotice
	for _, n := range l.sent {
		if n.User == user && n.Kind == kind {
			out = n
		}
	}
	return out
}

// covers nx-fix-b B2 — xbind's notices about a deleted tile name a place
// each reader can open: a workspace admin (and the root token's inbox) the
// admin console's Deleted tiles, its manager who is no admin the deleted
// tiles page, /xbin/deleted, opened at the record — and never words about
// acts that aren't theirs (the archive, the postponement).
func TestDeletedNoticesNameAPlaceTheReaderHas(t *testing.T) {
	f := newWipeFx(t)
	heard := listen(f.b)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	for _, who := range []string{"admin", rootTokenInbox} {
		n := heard.noticeOf(who, "tile.deleted")
		if n.Link != "c/tiles/admin/#deleted="+id || !strings.Contains(n.Body, "the admin console's Deleted tiles") {
			t.Errorf("%s's notice at the delete: %+v", who, n)
		}
	}
	n := heard.noticeOf("alice", "tile.deleted")
	if n.Link != "xbin/deleted#deleted="+id || !strings.Contains(n.Body, "/xbin/deleted") || strings.Contains(n.Body, "admin console") ||
		!strings.Contains(n.Body, "a workspace admin can also download its archive or postpone the wipe") {
		t.Errorf("alice's (a manager, no admin) notice at the delete: %+v", n)
	}
	// a day before the wipe
	rec, _ := f.b.tdel().area.Load(id)
	clock := &fakeWipeClock{}
	startedAt(f.b, clock, rec.Committed.Add(time.Minute))
	clock.set(rec.WipeAt.Add(-23 * time.Hour))
	f.b.wipePass(context.Background())
	if n := heard.noticeOf("alice", "tile.wipe-soon"); n.Link != "xbin/deleted#deleted="+id || strings.Contains(n.Body, "admin console") || !strings.Contains(n.Body, "/xbin/deleted") {
		t.Errorf("alice's notice a day before: %+v", n)
	}
	if n := heard.noticeOf("admin", "tile.wipe-soon"); n.Link != "c/tiles/admin/#deleted="+id || !strings.Contains(n.Body, "the admin console's Deleted tiles") {
		t.Errorf("the admin's notice a day before: %+v", n)
	}
}

// covers nx-fix-b B2 — the workspace agent's delete line names, in its
// effects and its undo by hand, where THIS person restores the tile: the
// deleted tiles page for a manager who is no admin, the admin console's
// Deleted tiles for a workspace admin.
func TestDangerLineNamesAPlaceThePersonHas(t *testing.T) {
	w := dangerWorld(t)
	for user, want := range map[string]string{"alice": "/xbin/deleted", "bob": "the admin console's Deleted tiles"} {
		code, body, cs := w.dangerPlan(t, user, `[{"kind":"tile.delete","args":{"tile":"apps/old"},"why":"asked"}]`)
		if code != 200 {
			t.Fatalf("%s: %d %s", user, code, body)
		}
		l := cs.Items[0]
		effects := strings.Join(l.Effects, "\n")
		if !strings.Contains(effects, want) || !strings.Contains(l.UndoByHand, want) || !strings.Contains(l.UndoByHand, "bx tile restore") {
			t.Errorf("%s's line: effects %q, undo by hand %q", user, effects, l.UndoByHand)
		}
		if user == "alice" && (strings.Contains(effects, "admin console") || strings.Contains(l.UndoByHand, "admin console")) {
			t.Errorf("alice is sent to the admin console: %q / %q", effects, l.UndoByHand)
		}
	}
}
