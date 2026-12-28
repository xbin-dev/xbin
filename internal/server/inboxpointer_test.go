package server

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// covers D347 — the alert that names /xbin/inbox for a shell without the
// inbox's chip: raised for a person only while something there matters (an
// unread important row, a row that waits for them), never for a normal or
// quiet row alone, and never again once they found the page (opened it, or
// dismissed the alert) — whatever arrives after. No inbox here: none.
func TestInboxPageNotice(t *testing.T) {
	s := &Server{}
	if _, ok := s.InboxPageNotice("bob"); ok {
		t.Fatal("an alert without an inbox")
	}
	if err := s.InboxPageSeen("bob"); err == nil {
		t.Fatal("dismissed without an inbox")
	}
	s.Inbox = openInbox(t, events.NewHub())
	add := func(n inbox.Note) inbox.Result {
		t.Helper()
		n.User, n.Sender, n.Tile, n.Kind = "bob", inbox.SenderTile, "apps/cal", "tile"
		res, err := s.Inbox.Add(n)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	notice := func() bool {
		t.Helper()
		m, ok := s.InboxPageNotice("bob")
		return ok && strings.Contains(m, InboxPagePath)
	}
	if notice() {
		t.Fatal("an alert for an empty inbox")
	}
	add(inbox.Note{Title: "quiet", Level: inbox.Quiet, Ref: "q"})
	add(inbox.Note{Title: "normal", Level: inbox.Normal, Ref: "n"})
	if notice() {
		t.Fatal("an alert for normal and quiet rows alone")
	}
	imp := add(inbox.Note{Title: "important", Level: inbox.Important, Ref: "i"})
	if !notice() {
		t.Fatal("no alert with an important row standing")
	}
	if _, _, _, err := s.Inbox.SetState("bob", inbox.Selector{IDs: []string{imp.ID}}, inbox.OpDismiss, inbox.ViaWeb); err != nil {
		t.Fatal(err)
	}
	if notice() {
		t.Fatal("an alert once the important row is put away")
	}
	add(inbox.Note{Title: "a question", Level: inbox.Normal, Ref: "w", Needs: true})
	if !notice() {
		t.Fatal("no alert with a row that waits")
	}
	if _, ok := s.InboxPageNotice("carol"); ok {
		t.Fatal("carol has nothing: no alert")
	}
	if err := s.InboxPageSeen("bob"); err != nil {
		t.Fatal(err)
	}
	if notice() {
		t.Fatal("an alert after bob found the page")
	}
	add(inbox.Note{Title: "important again", Level: inbox.Important, Ref: "i2"})
	if notice() {
		t.Fatal("raised again after bob found the page")
	}
	if !s.Inbox.PointerDone("bob") || s.Inbox.PointerDone("carol") {
		t.Fatal("the pointer is bob's alone")
	}
}
