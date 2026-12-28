package term

import (
	"context"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// An agent session holds its tile while it works (D344, agenthold.go):
// Manager.TurnHold is told on and off, once per change, in order — against
// the real agent host and the scripted agent (hack/fakeacp).

type holdCall struct {
	tile, id, ref string
	on            bool
}

func (c holdCall) String() string {
	if c.on {
		return c.id + ":on"
	}
	return c.id + ":off"
}

// holdRec records what TurnHold is told.
type holdRec struct{ ch chan holdCall }

func recordHolds(r *agentRig) *holdRec {
	h := &holdRec{ch: make(chan holdCall, 256)}
	r.m.TurnHold = func(id string, tiles []HeldTile, on bool) { h.ch <- holdCall{tiles[0].Tile, id, tiles[0].Ref, on} }
	return h
}

// next is the next call, within 10 s.
func (h *holdRec) next(t *testing.T) holdCall {
	t.Helper()
	select {
	case c := <-h.ch:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("TurnHold was told nothing for 10 s")
	}
	return holdCall{}
}

// expect: the next calls are exactly these ("<id>:on"…).
func (h *holdRec) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		if got := h.next(t).String(); got != w {
			t.Fatalf("TurnHold told %s, want %s (of %v)", got, w, want)
		}
	}
}

// quiet: nothing is told for d.
func (h *holdRec) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case c := <-h.ch:
		t.Fatalf("TurnHold told %s, want nothing", c)
	case <-time.After(d):
	}
}

func TestAgentHoldFollowsTheTurn(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	h.quiet(t, 100*time.Millisecond) // an idle session holds nothing
	if _, err := r.m.AgentPrompt(context.Background(), id, "slow"); err != nil {
		t.Fatal(err)
	}
	c := h.next(t)
	s, _, _ := r.m.agentOf(id)
	if !c.on || c.id != id || c.tile != "apps/x" || c.ref != auth.TerminalRef(s.token) {
		t.Fatalf("the turn's start: %+v", c)
	}
	r.until(t, ofType(agent.EvTurnEnd))
	h.expect(t, id+":off")
	h.quiet(t, 300*time.Millisecond)
}

// A turn that ends with a message held: the next turn starts at once, and
// the tile stays held across the gap — one on, one off, at the second end.
func TestAgentHoldQueuedFollowUp(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := r.m.AgentPrompt(ctx, id, "slow"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on")
	res, err := r.m.AgentQueue(ctx, id, agent.Prompt{Text: "slow again"}, false)
	if err != nil || res.Outcome != QueueHeld {
		t.Fatalf("held: %+v %v", res, err)
	}
	r.until(t, ofType(agent.EvTurnEnd)) // the first turn's
	r.until(t, func(e SessionEvent) bool { return e.Type == EvQueue && len(queueOf(e).Sent) == 1 })
	h.quiet(t, 200*time.Millisecond)    // the second turn runs: no let-go in between
	r.until(t, ofType(agent.EvTurnEnd)) // the second turn's
	h.expect(t, id+":off")
	h.quiet(t, 200*time.Millisecond)
}

// A cancelled turn lets go when it ends.
func TestAgentHoldCancelled(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	if _, err := r.m.AgentPrompt(context.Background(), id, "stall"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on")
	r.until(t, agentSays("stalling"))
	if err := r.m.AgentCancel(id); err != nil {
		t.Fatal(err)
	}
	e := r.until(t, ofType(agent.EvTurnEnd))
	if edata(e.Event)["stopReason"] != "cancelled" {
		t.Fatalf("the turn's end: %s", e.Data)
	}
	h.expect(t, id+":off")
}

// An agent that crashes mid-turn never says turn.end: the session's end lets go.
func TestAgentHoldCrash(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	if _, err := r.m.AgentPrompt(context.Background(), id, "crash"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on", id+":off")
	h.quiet(t, 200*time.Millisecond)
}

// The agent stops to ask the person: it lets go; the answer holds again.
func TestAgentHoldPermission(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	if _, err := r.m.AgentPrompt(context.Background(), id, "perm"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on")
	e := r.until(t, ofType(agent.EvPermissionRequest))
	h.expect(t, id+":off") // waiting_permission
	pid, _ := edata(e.Event)["pid"].(string)
	if err := r.m.AgentPermit(id, pid, "", agent.AllowOnce, "user:dev1"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on", id+":off") // running again, then the turn's end
}

// A question waits for the person too.
func TestAgentHoldQuestion(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	if _, err := r.m.AgentPrompt(context.Background(), id, "ask"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on")
	e := r.until(t, ofType(agent.EvElicitRequest))
	h.expect(t, id+":off")
	eid, _ := edata(e.Event)["eid"].(string)
	if err := r.m.AgentElicit(id, eid, "decline", nil, "user:dev1"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, id+":on", id+":off")
}

// codex's detached turn: the agent's own turn holds while it runs.
func TestAgentHoldDetachedTurn(t *testing.T) {
	setDetachedQuiet(t, 400*time.Millisecond)
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "--steer")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	detach(t, r, ctx, id, "slow")
	// the prompt's turn: on, its end (end_turn): off; the agent's own: on
	h.expect(t, id+":on", id+":off", id+":on")
	r.until(t, isDetachedEnd("end_turn"))
	h.expect(t, id+":off")
}

// Two sessions on one tile hold it each.
func TestAgentHoldTwoSessions(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	a := openFake(t, r, "")
	b := openFake(t, r, "")
	if _, err := r.m.AgentPrompt(context.Background(), a, "stall"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, a+":on")
	if _, err := r.m.AgentPrompt(context.Background(), b, "stall"); err != nil {
		t.Fatal(err)
	}
	h.expect(t, b+":on")
	if err := r.m.AgentCancel(a); err != nil {
		t.Fatal(err)
	}
	h.expect(t, a+":off")
	// a session that ends lets go too
	r.m.Kill(b)
	if c := h.next(t); c.String() != b+":off" {
		t.Fatalf("the second session's end: %s", c)
	}
	if a == b {
		t.Fatal("two sessions, one id")
	}
}

// The orders a loaded machine can log a turn's events in, driven by hand
// on a session with no agent: a short turn ends before the prompt's caller
// runs again; an idle status rides in after the next prompt was taken; a
// refused prompt; the person asked and answering; a queued follow-up.
// TurnHold hears exactly one on and one off per stretch of work.
func TestAgentHoldEventOrders(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	h := &holdRec{ch: make(chan holdCall, 64)}
	m.TurnHold = func(id string, tiles []HeldTile, on bool) { h.ch <- holdCall{tiles[0].Tile, id, tiles[0].Ref, on} }
	logged := func(s *Session, typ string, data any) {
		e := agent.New(typ, data)
		if typ == agent.EvStatus {
			s.agent.mu.Lock()
			s.agent.status = data.(map[string]any)["status"].(string)
			s.agent.mu.Unlock()
		}
		s.noteHold(m, e)
	}
	status := func(s *Session, st string) { logged(s, agent.EvStatus, map[string]any{"status": st}) }
	end := func(s *Session) { logged(s, agent.EvTurnEnd, map[string]any{"turn": 1, "stopReason": "end_turn"}) }
	fresh := func() *Session {
		return &Session{ID: "s1", tile: "apps/x", agent: &agentState{status: agent.StatusIdle, perms: agent.NewPermissions()}}
	}

	// a short turn, wholly logged before Prompt returns
	s := fresh()
	_ = s.takePrompt(m, func() error { status(s, agent.StatusRunning); end(s); status(s, agent.StatusIdle); return nil })
	h.expect(t, "s1:on", "s1:off")
	h.quiet(t, 50*time.Millisecond)

	// an idle status logged after the prompt was taken, before its running
	s = fresh()
	_ = s.takePrompt(m, func() error { status(s, agent.StatusIdle); return nil })
	status(s, agent.StatusIdle) // a title riding the old word
	h.expect(t, "s1:on")
	h.quiet(t, 50*time.Millisecond)
	status(s, agent.StatusRunning)
	end(s)
	status(s, agent.StatusIdle)
	h.expect(t, "s1:off")

	// a refused prompt: held for the attempt, let go
	s = fresh()
	if err := s.takePrompt(m, func() error { return agent.ErrBusy }); err == nil {
		t.Fatal("the refusal was lost")
	}
	h.expect(t, "s1:on", "s1:off")
	// …and refused while a turn runs: nothing moves
	status(s, agent.StatusRunning)
	h.expect(t, "s1:on")
	_ = s.takePrompt(m, func() error { return agent.ErrBusy })
	h.quiet(t, 50*time.Millisecond)

	// the agent asks its person, the answer, the end
	status(s, agent.StatusWaiting)
	h.expect(t, "s1:off")
	status(s, agent.StatusRunning)
	h.expect(t, "s1:on")
	end(s)
	status(s, agent.StatusIdle)
	h.expect(t, "s1:off")

	// a message held for the turn's end: no let-go until the turn it makes ends
	s = fresh()
	_ = s.takePrompt(m, func() error { status(s, agent.StatusRunning); return nil })
	h.expect(t, "s1:on")
	s.agent.mu.Lock()
	s.agent.queue = append(s.agent.queue, queueItem{q: Queued{ID: "q1"}})
	s.agent.mu.Unlock()
	logged(s, EvQueue, queueData{})
	end(s)
	status(s, agent.StatusIdle)
	s.agent.mu.Lock()
	s.agent.queue, s.agent.flushing = nil, true // flushQueue took it
	s.agent.mu.Unlock()
	_ = s.takePrompt(m, func() error { status(s, agent.StatusIdle); return nil }) // a late idle again
	s.agent.mu.Lock()
	s.agent.flushing = false
	s.agent.mu.Unlock()
	logged(s, EvQueue, queueData{Sent: []string{"q1"}})
	h.quiet(t, 50*time.Millisecond)
	status(s, agent.StatusRunning)
	end(s)
	status(s, agent.StatusIdle)
	h.expect(t, "s1:off")

	// the session ends mid-turn: let go, and nothing holds again
	s = fresh()
	status(s, agent.StatusRunning)
	h.expect(t, "s1:on")
	s.letGo(m)
	h.expect(t, "s1:off")
	status(s, agent.StatusRunning)
	h.quiet(t, 50*time.Millisecond)
}
