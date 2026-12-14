package main

// D334's record of a tile agent's failure and what resolved it, driven
// through the reconcile as xbind's reads move: a failed row stays followed
// while its session is open; a later turn that ended well resolves it — by
// the agent's preset, by its approved message, by its person, by a resume
// of it — one whose session ended without one stays unresolved; the newest
// eight are kept; a row from before has none and the cards do without.

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func (fx *wsFix) failures(t *testing.T, row *wsAgentRow) []wsTurnFailure {
	t.Helper()
	return fx.ag.db.wsFailuresOf(row.ID)
}

// a failure, its record, and the person sending it on from the tile's
// Agent tab: xbind's next read shows a later turn that ended well
func TestWsFailureResolvedByPerson(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	fx.x.endTurn(sid, "failed", "provider unavailable (503)")
	fx.notify(t)
	if fs := fx.failures(t, row); len(fs) != 1 || fs[0].Error != "provider unavailable (503)" || fs[0].Turn != 1 || fs[0].Resolved != 0 || fs[0].At == 0 {
		t.Fatalf("the record: %+v", fs)
	}
	if r := fx.agentRow(t, row.ID); r.Status != "failed" {
		t.Fatalf("the row: %+v", r)
	}
	// the same read again changes nothing: one record per failed turn
	fx.notify(t)
	if fs := fx.failures(t, row); len(fs) != 1 {
		t.Fatalf("a reread made another record: %+v", fs)
	}
	// the person sends it on themselves (a turn this backend didn't begin), and it ends well
	fx.x.setAgent(sid, func(a *wsAgent) { a.Status, a.Turn, a.Last = "running", 2, "" })
	fx.notify(t)
	fx.x.endTurn(sid, "idle", "Done.")
	fx.notify(t)
	fs := fx.failures(t, row)
	if len(fs) != 1 || fs[0].Resolved == 0 || fs[0].By != "person" {
		t.Fatalf("resolved by its person: %+v", fs)
	}
	if r := fx.agentRow(t, row.ID); r.Status != "idle" {
		t.Fatalf("the row: %+v", r)
	}
}

// the agent's own message, its person's approval of it, and a good turn
func TestWsFailureResolvedByApprovedMessage(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	fx.x.endTurn(sid, "failed", "the tests fail: TestExport")
	f.on(forRun(s.Run, lastIs("user", "failed")), callTools(tc("m1", "tile_agent_message", fmt.Sprintf(`{"agent":"#%d","text":"TestExport fails because the date is in UTC: use the local zone"}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_message")), say("I asked to tell it how to fix the test.")).once()
	fx.notify(t)
	fx.rest(t, s)
	req := fx.x.pending(t)
	if req.Kind != "message" {
		t.Fatalf("what waits: %+v", req.wsRequest)
	}
	f.on(forRun(s.Run, lastIs("user", "workspace updates")), say("ok")).times = 0
	fx.x.decide(req.ID, "approved")
	fx.notify(t)
	fx.x.setAgent(sid, func(a *wsAgent) { a.Turn = 2 }) // (the message began its second turn)
	fx.x.endTurn(sid, "idle", "Fixed TestExport.")
	fx.notify(t)
	if fs := fx.failures(t, row); len(fs) != 1 || fs[0].By != "message" || fs[0].Resolved == 0 {
		t.Fatalf("resolved by the approved message: %+v", fs)
	}
}

// a failure whose session ended without another turn stays unresolved — and
// its end is no news (the failure was told); a resume of it that ends a
// turn well resolves it, by the resume
func TestWsFailureEndedThenResumed(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastIs("user", "failed")), say("Invoices' agent failed: the provider is down.")).once()
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	fx.x.endTurn(sid, "failed", "provider unavailable (503)")
	fx.notify(t)
	fx.rest(t, s)
	fx.x.endTurn(sid, "ended", "provider unavailable (503)")
	fx.notify(t)
	fx.rest(t, s)
	if up := fx.updates(t, s); len(up) != 1 {
		t.Fatalf("the end of a failed tile agent was news: %q", up)
	}
	if r := fx.agentRow(t, row.ID); r.Status != "ended" {
		t.Fatalf("the row: %+v", r)
	}
	if fs := fx.failures(t, row); len(fs) != 1 || fs[0].Resolved != 0 {
		t.Fatalf("a failure whose session ended: %+v", fs)
	}
	// a resume of it: the person approves it, it runs, and its turn ends well
	f.on(forRun(s.Run, lastUser("continue it")), callTools(tc("r1", "tile_agent_start", fmt.Sprintf(`{"resume":"#%d"}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("I asked to continue it.")).once()
	f.on(forRun(s.Run, lastIs("user", "workspace updates")), say("ok")).times = 0
	fx.say(t, s, "continue it")
	fx.idle(t, s)
	fx.x.decide(fx.x.pending(t).ID, "approved")
	fx.notify(t)
	var resumed *wsAgentRow
	for _, a := range fx.ag.db.wsAgents(`WHERE run_id=? AND id<>? ORDER BY id`, s.Run, row.ID) {
		resumed = a
	}
	if resumed == nil || fx.ag.db.wsAgentResumes(resumed.ID) != row.ID {
		t.Fatalf("the resume's row: %+v", resumed)
	}
	fx.x.endTurn(resumed.Session, "idle", "Picked up where it stopped; done.")
	fx.notify(t)
	if fs := fx.failures(t, row); len(fs) != 1 || fs[0].By != "resume" || fs[0].Resolved == 0 {
		t.Fatalf("resolved by the resume: %+v", fs)
	}
}

// the newest eight per tile agent are kept; a row from before the records
// has none, and the cards carry no failures for it
func TestWsFailureBoundAndOldRows(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	for i := 1; i <= 10; i++ {
		fx.x.setAgent(sid, func(a *wsAgent) { a.Turn = i })
		fx.x.endTurn(sid, "failed", fmt.Sprintf("error %d", i))
		fx.notify(t)
		fx.x.setAgent(sid, func(a *wsAgent) { a.Status = "running" })
		fx.notify(t)
	}
	fs := fx.failures(t, row)
	if len(fs) != wsFailuresKept || fs[0].Error != "error 10" || fs[len(fs)-1].Error != "error 3" {
		t.Fatalf("kept: %d, newest %q, oldest %q", len(fs), fs[0].Error, fs[len(fs)-1].Error)
	}
	if n := fx.ag.db.wsOne(`SELECT count(*) FROM ws_failures WHERE agent_id=?`, row.ID); n != wsFailuresKept {
		t.Fatalf("rows in the table: %d", n)
	}
	// a tile agent from before: no records, the card as it was (no key at all)
	old, _ := fx.idleAgent(t, s, "apps/orders", time.Now())
	var cards struct {
		Agents []map[string]json.RawMessage
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/cards", s.Run), nil), 200, &cards)
	seen := 0
	for _, a := range cards.Agents {
		var id int64
		_ = json.Unmarshal(a["id"], &id)
		_, has := a["failures"]
		switch id {
		case row.ID:
			seen++
			if !has {
				t.Error("the failed tile agent's card has no failures")
			}
		case old.ID:
			seen++
			if has {
				t.Errorf("a row from before carries failures: %s", a["failures"])
			}
		}
	}
	if seen != 2 {
		t.Fatalf("the cards: %+v", cards)
	}
}
