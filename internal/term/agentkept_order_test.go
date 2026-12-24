package term

import (
	"context"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
)

// covers D371 — a session's kept log starts off the prompt's path (a slow
// disk holds up no prompt), but the ring is held from the prompt on: here
// the start is held until the turn has streamed past the ring's bounds (a
// slow disk, a busy two-core runner), and the entry saved at xbind's stop
// still pages back to the session's first event. Before, the ring trimmed
// on while the start waited, and the kept log began at seq 21 ("ring").
func TestAgentKeptStartHeldBehindTheTurn(t *testing.T) {
	t.Setenv(agent.RingEnv, "20")
	r := newAgentRig(t)
	m := r.m
	idle := func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	}
	info, code, err := m.OpenAgent(keptCarol, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	id := info.ID
	r.until(t, func(e SessionEvent) bool { return e.ID == id && idle(e) })
	held, let := make(chan struct{}), make(chan struct{})
	testKeepLogStart = func(sid string) {
		if sid == id {
			close(held)
			<-let
		}
	}
	t.Cleanup(func() { testKeepLogStart = nil })
	if _, err := m.AgentPrompt(context.Background(), id, "long 10"); err != nil {
		t.Fatal(err)
	}
	<-held
	r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
	r.until(t, func(e SessionEvent) bool { return e.ID == id && idle(e) })
	s, _, _ := m.agentOf(id)
	if s.agent.log.Last() <= 21 {
		t.Fatalf("premise: the turn streamed past the ring's 20 events (last seq %d)", s.agent.log.Last())
	}
	close(let) // the disk answers: the journal starts now
	m.FlushAgents()
	_, p := pagesOf(t, func(b uint64) (agent.Page, error) {
		_, p, err := m.HistoryPage(OwnHistory("carol"), id, agent.PageAsk{Before: b, Limit: 15})
		return p, err
	})
	if p.Truncated || len(p.Events) == 0 || p.Events[0].Seq != 1 {
		t.Fatalf("the kept log, its start held behind the turn: oldest page from seq %d, truncated %v by %q", firstSeq(p), p.Truncated, p.TruncatedBy)
	}
}

func firstSeq(p agent.Page) uint64 {
	if len(p.Events) == 0 {
		return 0
	}
	return p.Events[0].Seq
}
