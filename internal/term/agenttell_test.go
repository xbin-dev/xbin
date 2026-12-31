package term

import (
	"context"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/termwire"
)

// restOf waits for the let-go that ends a turn of id and answers AgentRest,
// asked where the hold's own hook asks it.
func restOf(t *testing.T, r *agentRig, h *holdRec, id string) (mark uint64, rests, inTurn bool) {
	t.Helper()
	for {
		if c := h.next(t); c.id == id && !c.on {
			return r.m.AgentRest(id)
		}
	}
}

func tellNow(r *agentRig, id string, mark uint64) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return r.m.AgentTell(ctx, id, mark, "apps/stock doesn't build")
}

// A turn that ended by itself: the agent is told, in a message marked as
// xbind's, and goes on; twice in a row, and again once its person wrote.
func TestAgentTell(t *testing.T) {
	r := newAgentRig(t)
	h := recordHolds(r)
	id := openFake(t, r, "")
	if _, rests, inTurn := r.m.AgentRest(id); rests || inTurn {
		t.Fatal("a session that never had a turn rests after one")
	}
	prompt := func(text string) uint64 {
		t.Helper()
		if _, err := r.m.AgentPrompt(context.Background(), id, text); err != nil {
			t.Fatal(err)
		}
		mark, rests, inTurn := restOf(t, r, h, id)
		if !rests || inTurn {
			t.Fatalf("after %q: rests %v, in a turn %v", text, rests, inTurn)
		}
		return mark
	}
	mark := prompt("hello")
	for i := range tellRow {
		if !tellNow(r, id, mark) {
			t.Fatalf("the agent wasn't told (%d)", i+1)
		}
		e := r.until(t, func(e SessionEvent) bool {
			return e.Type == agent.EvMessageDelta && edata(e.Event)["from"] == FromXbin
		})
		if d := edata(e.Event); d["role"] != "user" || d["text"] != "apps/stock doesn't build" {
			t.Fatalf("the transcript has %s", e.Data)
		}
		var rests bool
		if mark, rests, _ = restOf(t, r, h, id); !rests {
			t.Fatal("it doesn't rest after the turn xbind started")
		}
	}
	if tellNow(r, id, mark) {
		t.Fatal("told a third time in a row")
	}
	mark = prompt("try once more")
	if !tellNow(r, id, mark) {
		t.Fatal("not told after its person wrote")
	}
	restOf(t, r, h, id)
	if tellNow(r, id, mark) {
		t.Fatal("told with a mark from before the last message")
	}
}

// Who is not told: an agent its person stopped, one that waits for them, one
// they wrote to meanwhile or that works, one that ended.
func TestAgentTellNot(t *testing.T) {
	ctx := context.Background()
	t.Run("stopped", func(t *testing.T) {
		r := newAgentRig(t)
		h := recordHolds(r)
		id := openFake(t, r, "")
		if _, err := r.m.AgentPrompt(ctx, id, "stall"); err != nil {
			t.Fatal(err)
		}
		r.until(t, agentSays("stalling"))
		if err := r.m.AgentCancel(id); err != nil {
			t.Fatal(err)
		}
		mark, rests, inTurn := restOf(t, r, h, id)
		if rests || inTurn || tellNow(r, id, mark) {
			t.Fatalf("rests %v, in a turn %v, or was told", rests, inTurn)
		}
	})
	t.Run("asks", func(t *testing.T) {
		r := newAgentRig(t)
		h := recordHolds(r)
		id := openFake(t, r, "")
		if _, err := r.m.AgentPrompt(ctx, id, "hello"); err != nil { // a turn that ended well before
			t.Fatal(err)
		}
		restOf(t, r, h, id)
		if _, err := r.m.AgentPrompt(ctx, id, "perm"); err != nil {
			t.Fatal(err)
		}
		e := r.until(t, ofType(agent.EvPermissionRequest))
		mark, rests, inTurn := restOf(t, r, h, id)
		if rests || !inTurn || tellNow(r, id, mark) {
			t.Fatalf("rests %v, in a turn %v, or was told", rests, inTurn)
		}
		pid, _ := edata(e.Event)["pid"].(string)
		if err := r.m.AgentPermit(id, pid, "", agent.AllowOnce, "user:dev1"); err != nil {
			t.Fatal(err)
		}
		if _, rests, _ := restOf(t, r, h, id); !rests {
			t.Fatal("it doesn't rest once its turn ended")
		}
	})
	t.Run("written to", func(t *testing.T) {
		r := newAgentRig(t)
		h := recordHolds(r)
		id := openFake(t, r, "")
		if _, err := r.m.AgentPrompt(ctx, id, "hello"); err != nil {
			t.Fatal(err)
		}
		mark, _, _ := restOf(t, r, h, id)
		if _, err := r.m.AgentPrompt(ctx, id, "stall"); err != nil {
			t.Fatal(err)
		}
		r.until(t, agentSays("stalling"))
		if tellNow(r, id, mark) {
			t.Fatal("told while it works for its person")
		}
	})
	t.Run("ended", func(t *testing.T) {
		r := newAgentRig(t)
		h := recordHolds(r)
		id := openFake(t, r, "")
		if _, err := r.m.AgentPrompt(ctx, id, "crash"); err != nil {
			t.Fatal(err)
		}
		mark, rests, inTurn := restOf(t, r, h, id)
		if rests || inTurn || tellNow(r, id, mark) {
			t.Fatalf("rests %v, in a turn %v, or was told", rests, inTurn)
		}
		if tellNow(r, "nobody", 0) {
			t.Fatal("told nobody")
		}
	})
}

// The turn's end is logged before the status that says idle: what is to be
// told waits for it.
func TestAgentTellWaitsForIdle(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	st := &agentState{status: agent.StatusIdle, perms: agent.NewPermissions(), log: agent.NewLog(0, 0), ready: make(chan struct{}), done: make(chan struct{})}
	s := &Session{ID: "s1", tile: "apps/x", agent: st, hub: termwire.NewHub(0)}
	m.sessions["s1"] = s
	log := func(typ string, data any) { // as logOne orders it
		e := agent.New(typ, data)
		st.log.Append(e)
		st.noteSaid(e)
		if typ == agent.EvStatus {
			st.mu.Lock()
			st.status = data.(map[string]any)["status"].(string)
			st.mu.Unlock()
		}
		s.noteHold(m, e)
	}
	log(agent.EvMessageDelta, map[string]any{"role": "user", "text": "hi"})
	log(agent.EvStatus, map[string]any{"status": agent.StatusRunning})
	log(agent.EvTurnEnd, map[string]any{"turn": 1, "stopReason": "end_turn"})
	mark, rests, _ := m.AgentRest("s1")
	if !rests || mark != 1 {
		t.Fatalf("mark %d, rests %v", mark, rests)
	}
	told := make(chan bool, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { told <- m.AgentTell(ctx, "s1", mark, "x") }()
	select {
	case <-told:
		t.Fatal("told, or given up, before the session was idle")
	case <-time.After(50 * time.Millisecond):
	}
	log(agent.EvMessageDelta, map[string]any{"role": "user", "text": "wait"}) // its person was first
	log(agent.EvStatus, map[string]any{"status": agent.StatusRunning})
	if <-told {
		t.Fatal("told after its person wrote")
	}
}

// A turn that ended with messages held for the agent is followed by theirs:
// it doesn't rest, and what there is to tell is that turn's.
func TestAgentRestWithHeldMessages(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	st := &agentState{status: agent.StatusIdle, perms: agent.NewPermissions(), log: agent.NewLog(0, 0), ready: make(chan struct{}), done: make(chan struct{})}
	m.sessions["s1"] = &Session{ID: "s1", tile: "apps/x", agent: st, hub: termwire.NewHub(0)}
	st.hold.tell.well = true
	is := func(when string, wantRests, wantTurn bool) {
		t.Helper()
		if _, rests, inTurn := m.AgentRest("s1"); rests != wantRests || inTurn != wantTurn {
			t.Errorf("%s: rests %v, in a turn %v", when, rests, inTurn)
		}
	}
	is("its turn ended", true, false)
	st.queue = append(st.queue, queueItem{})
	is("a message is held", false, true)
	st.queue, st.flushing = nil, true
	is("it is being handed over", false, true)
	st.killed.Store(true)
	is("it is killed", false, false)
}

// Asked while its session is being opened again, AgentRest answers for the
// one that goes on, once there is one: the old one, on its way out, neither
// rests nor has a turn, and what the agent should be told would be dropped.
func TestAgentRestWhileOpenedAgain(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	add := func(id string) *Session {
		st := &agentState{status: agent.StatusIdle, perms: agent.NewPermissions(), log: agent.NewLog(0, 0), ready: make(chan struct{}), done: make(chan struct{})}
		st.hold.tell.well = true
		m.sessions[id] = &Session{ID: id, tile: "apps/x", agent: st, hub: termwire.NewHub(0)}
		return m.sessions[id]
	}
	old, next := add("s1"), add("s2")
	next.agent.hold.tell.heard = 7
	old.agent.mu.Lock()
	m.beginMoveLocked(old)
	old.agent.mu.Unlock()
	old.agent.killed.Store(true)
	type answer struct {
		mark   uint64
		rests  bool
		inTurn bool
	}
	got := make(chan answer, 1)
	go func() {
		mark, rests, inTurn := m.AgentRest("s1")
		got <- answer{mark, rests, inTurn}
	}()
	select {
	case a := <-got:
		t.Fatalf("answered %+v while it is being opened again", a)
	case <-time.After(50 * time.Millisecond):
	}
	m.endMove("s1", "s2")
	if a := <-got; a != (answer{7, true, false}) {
		t.Errorf("answered %+v, want what the session that goes on says", a)
	}
	if to := m.StandsFor("s1"); to != "s2" {
		t.Errorf("s2 goes on for s1, not %q", to)
	}
}

// The session that takes another's place is listed a moment before the restart is
// over. Who has seen it there and reads the old one hears where it went on.
func TestTheOldSessionLeadsToTheNewOneOnceThatIsListed(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	ana := auth.Principal{UserID: "ana"}
	old := &Session{ID: "s1", homeKey: HomeKey(ana), agent: &agentState{}}
	old.agent.mu.Lock()
	m.beginMoveLocked(old)
	next := old.agent.move.to
	old.agent.mu.Unlock()
	if to := m.WentOn(ana, "s1"); to != "" {
		t.Errorf("before there is another it goes on as %q", to)
	}
	m.mu.Lock()
	m.sessions[next] = &Session{ID: next}
	m.mu.Unlock()
	if to := m.WentOn(ana, "s1"); to != next {
		t.Errorf("with %s listed it goes on as %q", next, to)
	}
	m.endMove("s1", next)
	if to := m.WentOn(ana, "s1"); to != next {
		t.Errorf("once the restart is over it goes on as %q, want %s", to, next)
	}
}
