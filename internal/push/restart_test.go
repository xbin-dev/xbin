package push

import (
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// (testClock: activity_test.go; the inbox and the push plane share it.)

// A trail still pending longer than any push of a running xbind can be on
// its way (pendingFor, from the sender's own numbers) was cut off by a
// restart: it reads failed, restart — on the row, in the log and the
// status — and nothing is written for it.
func TestTrailPendingPastTheBoundReadsRestart(t *testing.T) {
	clk := &testClock{t: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)}
	ib, err := inbox.Open(inbox.Options{Dir: t.TempDir(), Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ib.Close() })
	r := newRig(t, func(o *Options) { o.Inbox, o.Now = ib, clk.now })
	r.statusRoutes()
	r.register(alice, "phone", "h-restart1", "agent")
	// a pending trail as a previous run left it: held for the agent's turn
	res, err := ib.Add(inbox.Note{User: "alice", Sender: inbox.SenderWSAgent, Kind: KindAgentApproval, Title: "waits", Ref: "agent-approval:9",
		Push: r.s.AgentBorn("alice", KindAgentApproval, true)})
	if err != nil {
		t.Fatal(err)
	}
	r.s.AgentHeld("alice", &res, KindAgentApproval, inbox.WhyTurn)
	read := func() (row inbox.Row, logged inbox.Push) {
		t.Helper()
		row, _ = ib.Get("alice", res.ID)
		_, st, _ := r.call(alice, "GET", "/push/status", nil)
		p := st["log"].([]any)[0].(map[string]any)["push"].(map[string]any)
		return row, inbox.Push{State: p["state"].(string), Why: p["why"].(string), Words: p["words"].(string)}
	}
	clk.advance(pendingFor)
	row, logged := read()
	if row.Push.State != inbox.PushPending || logged.State != inbox.PushPending || logged.Why != inbox.WhyTurn {
		t.Fatalf("within the bound: %+v %+v", row.Push, logged)
	}
	clk.advance(time.Second)
	row, logged = read()
	words := "Not known: xbin restarted before it had an answer."
	for what, p := range map[string]inbox.Push{"the row": *row.Push, "the log": logged} {
		if p.State != inbox.PushFailed || p.Why != inbox.WhyRestart || p.Words != words {
			t.Errorf("%s past the bound: %+v", what, p)
		}
	}
	page, _ := ib.List("alice", inbox.Query{})
	if len(page.Items) != 1 || page.Items[0].Push.Why != inbox.WhyRestart {
		t.Fatalf("the list: %+v", page.Items)
	}
	if again, _ := ib.Get("alice", res.ID); again.Seq != row.Seq {
		t.Fatalf("a read wrote the row: seq %d → %d", row.Seq, again.Seq)
	}
	if pendingFor < 4*time.Hour || pendingFor > 5*time.Hour {
		t.Fatalf("pendingFor %v: not the sender's retries", pendingFor)
	}
}

// The status sentence is for who reads it: push off and the caller can't
// turn it on says who can; an admin gets the short one (the page offers
// the switch).
func TestPushStatusWordsForWhoReadsThem(t *testing.T) {
	r := newRig(t, func(o *Options) { o.RelayKey = "" })
	r.statusRoutes()
	_, admin, _ := r.call(owner, "GET", "/push/status", nil)
	_, person, _ := r.call(alice, "GET", "/push/status", nil)
	if admin["words"] != "Phone notifications are off for this workspace." || admin["admin"] != true {
		t.Fatalf("the admin's: %v", admin)
	}
	if person["words"] != "Phone notifications are off for this workspace. A workspace admin turns them on." || person["admin"] != false ||
		person["why"] != "off" {
		t.Fatalf("a person's: %v", person)
	}
}
