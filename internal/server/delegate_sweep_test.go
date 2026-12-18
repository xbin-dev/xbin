package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/events"
)

// The person's "always" answers with what it swept; taking the approval
// back answers with the unused tickets it voided, and announces each.
func TestDelegateSweepAndRevoke(t *testing.T) {
	w := delegateWorld(t)
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	a := w.ask(bob, "POST", "/api/apps/mail/send", `{"n":1}`)
	b := w.ask(bob, "POST", "/api/apps/mail/send", `{"n":2}`)
	c := w.ask(bob, "POST", "/api/apps/mail/send", `{"n":3}`)
	rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+a.ID+"/approve", `{"grant":"always","scope":"call"}`, person)
	var out struct {
		Approval delegation.Approval  `json:"approval"`
		Swept    []delegation.Request `json:"swept"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Swept) != 2 || out.Swept[0].ID != b.ID || out.Swept[1].ID != c.ID ||
		out.Swept[0].Under != "approval:"+out.Approval.ID {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	// b is used; c waits to be used
	if rec := w.do(w.inv, "POST", "/api/apps/mail/send", `{"n":2}`, bob, header(HeaderTicket, b.ID)); rec.Code != 200 {
		t.Fatalf("redeem b: %d %s", rec.Code, rec.Body.String())
	}
	ch, cancel := w.s.Hub.Subscribe(func(e events.Event) bool { return e.Type == "delegate" })
	defer cancel()
	rec = w.do(w.full, "DELETE", "/api/xbin/delegate/approvals/"+out.Approval.ID, "", person)
	var gone struct {
		Voided []delegation.Request `json:"voided"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &gone) != nil || len(gone.Voided) != 1 || gone.Voided[0].ID != c.ID {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	var seen []string
	for deadline := time.After(5 * time.Second); len(seen) < 2; {
		select {
		case e := <-ch:
			d, _ := json.Marshal(e.Data)
			seen = append(seen, string(d))
		case <-deadline:
			t.Fatalf("events: %v", seen)
		}
	}
	if !strings.Contains(strings.Join(seen, " "), `"id":"`+c.ID+`"`) {
		t.Fatalf("the voided ticket's request event: %v", seen)
	}
	if rec := w.do(w.inv, "POST", "/api/apps/mail/send", `{"n":3}`, bob, header(HeaderTicket, c.ID)); rec.Code != 403 {
		t.Fatalf("a voided ticket redeemed: %d", rec.Code)
	}
	// a revoke that voids nothing answers as before
	d := w.ask(bob, "PUT", "/api/apps/mail/x", "")
	w.do(w.full, "POST", "/api/xbin/delegate/requests/"+d.ID+"/approve", `{"grant":"hour","scope":"call"}`, person)
	aps, _ := w.store.Approvals("bob")
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/approvals/"+aps[0].ID, "", person); rec.Code != 204 {
		t.Fatalf("a revoke with nothing to void: %d %s", rec.Code, rec.Body.String())
	}
}
