package term

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
)

// usageTail: the scripted agent's usage, after the script's last word
// (acptest).
func usageTail(e SessionEvent) bool {
	return e.Type == agent.EvStatus && edata(e.Event)["usage"] != nil
}

// titleTail: the scripted agent's last event of a session's first turn —
// the title it gives the session, after the usage (acptest).
func titleTail(e SessionEvent) bool {
	return e.Type == agent.EvStatus && edata(e.Event)["title"] != nil
}

// afterAnswer waits for every event an answer in the agent's own turn, the
// session's first, brings, in whichever order they come: the client's status
// restated as running (it has no prompt of its own: it says idle; no usage
// in it), the script's last word, the agent's usage after it and the title
// after that (the turn's last event of the agent's: missed, it came once the
// clock had moved, and the turn was not quiet since). The client's status comes from the answering
// goroutine, the rest from the agent: either may be last. Once all are in,
// the turn has been quiet since — and the test's clock may move.
func afterAnswer(t *testing.T, r *agentRig, says string) {
	t.Helper()
	restated, said, used, titled := false, false, false, false
	for !restated || !said || !used || !titled {
		e := r.until(t, func(e SessionEvent) bool {
			return isStatus(agent.StatusRunning)(e) || agentSays(says)(e) || titleTail(e)
		})
		switch {
		case agentSays(says)(e):
			said = true
		case usageTail(e):
			used = true
		case titleTail(e):
			titled = true
		default:
			restated = true
		}
	}
}

// quietEnd moves the test's clock to the agent's own turn's deadline and
// looks, until the turn is over: an event the agent still sends (its title
// after a first turn, say) is noted at the clock's time and puts the
// deadline off, and the look before it is not the end — the turn is over
// once a whole quiet period passed with no event, as the rule says.
func quietEnd(t *testing.T, r *agentRig, m *Manager, s *Session, clock *detClock) {
	t.Helper()
	st := s.agent
	for looks := 0; ; looks++ {
		st.mu.Lock()
		on, d := st.det.Running(), st.det.Deadline()
		st.mu.Unlock()
		if !on {
			break
		}
		if looks > 100 {
			t.Fatal("the agent's own turn never went quiet")
		}
		if now := clock.now(); now.Before(d) {
			clock.add(d.Sub(now))
		}
		s.quietDue(m)
	}
	r.until(t, isDetachedEnd("end_turn"))
}

// detClock is a clock the test moves (detachedNow).
type detClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *detClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *detClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// covers D374's detached turn — the agent's own turn waits on a person (a
// permission, a question); the answer comes late in a quiet period (1 ms
// before the next look), and the agent's next events — the client's
// resolution of the request, the step it then takes — reach the turn only
// after that look (held in the pump). The look must not end the turn: the
// quiet time starts again from the answer. Before, it found a turn that
// waited on nothing and had been quiet since the look before, and ended it
// under the running agent (its status after the answer said idle, never
// running). The clock is the test's and the looks are made by the test; the
// real quiet is an hour, so no timer of the session's looks meanwhile.
func TestAgentDetachedQuietStartsAgainAtTheAnswer(t *testing.T) {
	for _, c := range []struct {
		name, script, reqType, says string
		answer                      func(m *Manager, id string, req SessionEvent) error
	}{
		{"permission", "perm please", agent.EvPermissionRequest, "listed", func(m *Manager, id string, req SessionEvent) error {
			return m.AgentPermit(id, edata(req.Event)["pid"].(string), "once", "", "user:test")
		}},
		{"question", "ask", agent.EvElicitRequest, "answers:", func(m *Manager, id string, req SessionEvent) error {
			return m.AgentElicit(id, edata(req.Event)["eid"].(string), "accept", json.RawMessage(`{"question_0":"SQLite"}`), "user:test")
		}},
	} {
		t.Run(c.name, func(t *testing.T) { detachedAnswerCase(t, c.script, c.reqType, c.says, c.answer) })
	}
}

func detachedAnswerCase(t *testing.T, script, reqType, says string, answer func(m *Manager, id string, req SessionEvent) error) {
	const q = time.Hour
	setDetachedQuiet(t, q)
	clock := &detClock{t: time.Now()}
	detachedNow = clock.now
	t.Cleanup(func() { detachedNow = time.Now })
	r := newAgentRig(t)
	m := r.m
	id := openFake(t, r, "--steer")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	detach(t, r, ctx, id, script)
	req := r.until(t, ofType(reqType))
	r.until(t, isStatus(agent.StatusWaiting))
	s, st, _ := m.agentOf(id)
	running := func() bool { st.mu.Lock(); defer st.mu.Unlock(); return st.det.Running() }

	clock.add(q) // a look while it waits: the turn goes on
	s.quietDue(m)
	if !running() {
		t.Fatal("a turn that waits on a person ended at a look")
	}
	// the agent's next events are held in the pump from the answer on
	held, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	hold := func(agent.Event) { once.Do(func() { close(held) }); <-release }
	testDetachedEvent.Store(&hold)
	t.Cleanup(func() { testDetachedEvent.Store(nil) })
	clock.add(q - time.Millisecond) // the answer, 1 ms before the next look
	if err := answer(m, id, req); err != nil {
		t.Fatal(err)
	}
	<-held // the request's resolution is in the pump, not yet noted
	clock.add(time.Millisecond)
	s.quietDue(m) // the look, before any event after the answer
	if !running() {
		close(release)
		t.Fatal("the agent's own turn was declared over 1 ms after a person's answer, before the agent's next event came: the quiet time after an answer must be whole")
	}
	close(release) // (the hook passes everything from here on)
	afterAnswer(t, r, says)
	quietEnd(t, r, m, s, clock) // and quiet after its last event: over
	r.until(t, isStatus(agent.StatusIdle))
}

// covers D374's detached turn — its end is logged before anything that
// follows it: a status of the client's that says idle, logged while the
// end is under way (here forced at its start: as the pump would log one
// the client restated), still reads running, and the message held for the
// turn's end goes in only after the turn's end and its idle. Before, the
// turn stopped first and its end was logged after: an idle of the client's
// in between let the held message go in inside the turn, and the turn's
// own idle came after the new prompt's running (a session read idle while
// a turn ran).
func TestAgentDetachedEndIsLoggedBeforeWhatWasHeld(t *testing.T) {
	setDetachedQuiet(t, time.Hour) // the test ends the turn itself
	r := newAgentRig(t)
	m := r.m
	id := openFake(t, r, "--steer")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	detach(t, r, ctx, id, "stall here")
	r.until(t, agentSays("stalling"))
	held, err := m.AgentQueue(ctx, id, agent.Prompt{Text: "after"}, false)
	if err != nil || held.Outcome != QueueHeld {
		t.Fatalf("a message while the agent's own turn runs: %+v %v", held, err)
	}
	r.until(t, ofType(EvQueue))
	s, _, _ := m.agentOf(id)
	testDetachedEnding = func() { s.logEvent(m, agent.New(agent.EvStatus, map[string]any{"status": agent.StatusIdle})) }
	t.Cleanup(func() { testDetachedEnding = nil })
	if err := m.AgentCancel(id); err != nil {
		t.Fatal(err)
	}
	ended := false
	for {
		e := r.until(t, func(e SessionEvent) bool {
			return e.Type == EvQueue && len(queueOf(e).Sent) > 0 || isDetachedEnd("cancelled")(e) || isStatus(agent.StatusIdle)(e)
		})
		switch {
		case isDetachedEnd("cancelled")(e):
			ended = true
		case isStatus(agent.StatusIdle)(e) && !ended:
			t.Fatal("an idle status was logged before the agent's own turn's end")
		case e.Type == EvQueue && !ended:
			t.Fatal("the held message went in before the agent's own turn's end was logged")
		case e.Type == EvQueue:
			return // after the end and its idle
		}
	}
}

// A look that saw the request waiting before the answer and notes only
// after the answer and a whole quiet period since — held there by
// testDetachedLook, as a look descheduled between what it saw and its note
// — notes it as of when it looked: a whole quiet period after the answer
// and the agent's events after it, the turn is over. Before, it noted at
// the clock of its note, and the turn went on a quiet period more.
func TestAgentDetachedLookHeldAcrossTheAnswer(t *testing.T) {
	const q = time.Hour
	setDetachedQuiet(t, q)
	clock := &detClock{t: time.Now()}
	detachedNow = clock.now
	t.Cleanup(func() { detachedNow = time.Now })
	r := newAgentRig(t)
	m := r.m
	id := openFake(t, r, "--steer")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	detach(t, r, ctx, id, "perm please")
	req := r.until(t, ofType(agent.EvPermissionRequest))
	r.until(t, isStatus(agent.StatusWaiting))
	s, st, _ := m.agentOf(id)

	clock.add(q)
	reached, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var armed atomic.Bool
	armed.Store(true)
	hold := func(waits bool) func() {
		if !waits || !armed.CompareAndSwap(true, false) {
			return nil
		}
		close(reached)
		<-release
		return func() { close(done) }
	}
	testDetachedLook.Store(&hold)
	var let sync.Once
	letGo := func() { let.Do(func() { close(release) }) }
	t.Cleanup(func() { testDetachedLook.Store(nil); letGo() }) // a failure before the release holds nothing
	// a look: it sees the request waiting, and is held before it notes that
	go s.quietDue(m)
	waitClosed(t, "the look held after it saw the request", reached)
	clock.add(q - time.Millisecond) // the answer
	if err := m.AgentPermit(id, edata(req.Event)["pid"].(string), "once", "", "user:test"); err != nil {
		t.Fatal(err)
	}
	afterAnswer(t, r, "listed") // its events, noted at the answer's time: quiet since
	clock.add(q)                // a whole quiet period after them
	letGo()
	waitClosed(t, "the held look's note", done)
	s.quietDue(m)
	st.mu.Lock()
	over := !st.det.Running() || st.detEnding
	st.mu.Unlock()
	if !over {
		t.Fatal("a whole quiet period after the answer, the agent's own turn goes on: a look that saw the request before the answer noted it after")
	}
	r.until(t, isDetachedEnd("end_turn"))
	r.until(t, isStatus(agent.StatusIdle))
}

// waitClosed waits (up to 30 s) for ch to close.
func waitClosed(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}
