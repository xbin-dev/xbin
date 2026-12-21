package server

import (
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// The workspace agent's notifications have no silent path (D391): a row is
// born with its push trail — held for its agent's turn while it waits to be
// announced (D383) — and what the server holds back or drops is said to
// the push plane: past the person's budget, and never sent because it
// stopped waiting while held.

type heldCall struct{ user, row, kind, why string }

type trailLog struct {
	mu   sync.Mutex
	born []bool // each row's turn
	held []heldCall
}

func (l *trailLog) wire(s *Server) {
	s.AgentTrail = AgentTrails{
		Born: func(user, kind string, turn bool) *inbox.Push {
			l.mu.Lock()
			l.born = append(l.born, turn)
			l.mu.Unlock()
			if turn {
				p := inbox.TurnPush(1, 0)
				return &p
			}
			p := inbox.PendingPush(1, 0)
			return &p
		},
		Held: func(user string, row *inbox.Result, kind, why string) {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.held = append(l.held, heldCall{user, row.ID, kind, why})
		},
	}
}

func (l *trailLog) snapshot() ([]bool, []heldCall) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]bool(nil), l.born...), append([]heldCall(nil), l.held...)
}

// Filed mid-turn: its row is born held for the turn; announced, it is
// pushed as any other; withdrawn or decided while held, its trail says it
// was never sent — the row resolved with it.
func TestDelegateTrailHeldForTheTurn(t *testing.T) {
	w, l, c, ib := announceWorld(t)
	tl := &trailLog{}
	tl.wire(w.s)
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	a, b, d := w.askTurn(bob, `{"n":1}`), w.askTurn(bob, `{"n":2}`), w.askTurn(bob, `{"n":3}`)
	c.advance(delegatePushGrace)
	rows := wsRows(t, ib, inbox.ViewInbox)
	if len(rows) != 3 {
		t.Fatalf("rows: %+v", rows)
	}
	for _, r := range rows {
		if r.Push == nil || r.Push.Why != inbox.WhyTurn || r.Push.Words != "Waiting for your agent to finish its turn." {
			t.Fatalf("born held: %+v", r.Push)
		}
	}
	rowOf := map[string]string{}
	for _, r := range rows {
		rowOf[r.Ref] = r.ID
	}
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+b.ID, "", bob); rec.Code != 200 {
		t.Fatalf("withdraw: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+d.ID+"/deny", "", person); rec.Code != 200 {
		t.Fatalf("deny: %d %s", rec.Code, rec.Body.String())
	}
	w.announce(bob, []string{a.ID}, nil)
	c.advance(delegatePushGrace)
	pushes, _ := l.snapshot()
	if len(pushes) != 1 || pushes[0].Collapse != collapseRequest+a.ID || pushes[0].Row == nil || pushes[0].Row.ID != rowOf[collapseRequest+a.ID] {
		t.Fatalf("the announced one: %+v", pushes)
	}
	born, held := tl.snapshot()
	if len(born) != 3 || !born[0] || !born[1] || !born[2] {
		t.Fatalf("born: %v", born)
	}
	want := map[string]bool{rowOf[collapseRequest+b.ID]: true, rowOf[collapseRequest+d.ID]: true}
	if len(held) != 2 {
		t.Fatalf("held: %+v", held)
	}
	for _, h := range held {
		if h.why != inbox.WhyResolved || !want[h.row] || h.user != "bob" || h.kind != "agent.approval" {
			t.Fatalf("held: %+v, want resolved for %v", held, want)
		}
	}
}

// Filed outside a turn: born on its way; past the person's budget each
// one held back says budget (the summary goes later).
func TestDelegateTrailBudget(t *testing.T) {
	w, l, c, ib := announceWorld(t)
	tl := &trailLog{}
	tl.wire(w.s)
	bob := delegateCred("d-bob")
	for i := 0; i < delegatePushBurst+2; i++ {
		w.ask(bob, "POST", "/api/apps/mail/send", `{"n":`+string(rune('a'+i))+`}`)
	}
	c.advance(delegatePushGrace + time.Second)
	if pushes, _ := l.snapshot(); len(pushes) != delegatePushBurst {
		t.Fatalf("%d pushes", len(pushes))
	}
	born, held := tl.snapshot()
	if len(born) != delegatePushBurst+2 || born[0] {
		t.Fatalf("born: %v", born)
	}
	if len(held) != 2 || held[0].why != inbox.WhyBudget || held[1].why != inbox.WhyBudget {
		t.Fatalf("held: %+v", held)
	}
	ids := map[string]bool{}
	for _, r := range wsRows(t, ib, inbox.ViewInbox) {
		ids[r.ID] = true
	}
	if !ids[held[0].row] || !ids[held[1].row] {
		t.Fatalf("held rows %+v are not bob's rows", held)
	}
}
