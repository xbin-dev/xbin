package push

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// covers D347 "each thing once" — a turn whose own notify_user (the door)
// reached its person, a quiet one too (D438), raises no automatic "Agent
// finished" row and no second push: the agent's opens the same session
// (the real-model run's B5/B7: two pushes for one finish). A turn that sent
// nothing, was lowered to quiet (a door budget, the person's mute) or
// refused raises it as before; one that ends in an error still says
// "Agent stopped"; a mark never outlives its turn.
func TestDoorNotifyTakesTheTurnsEnd(t *testing.T) {
	r := newDoorRig(t)
	r.register(alice, "phone", "handle-alice-1")
	ses := session(sesA, "apps/cal", aliceShell)
	end := func(stop string) {
		r.s.AgentEvent("alice", sesA, "apps/cal", agent.Event{Type: agent.EvTurnEnd, Data: json.RawMessage(`{"turn":1,"stopReason":"` + stop + `"}`)})
		r.s.Flush()
	}
	turnRow := func() (inbox.Row, bool) {
		for _, row := range r.rows("alice", inbox.ViewAll) {
			if row.Kind == KindAgentTurn && row.Link == "agent/"+sesA {
				return row, true
			}
		}
		return inbox.Row{}, false
	}
	pushes := 0
	expectPushes := func(n int, what string) {
		t.Helper()
		pushes += n
		r.relay.waitPushes(pushes)
		if got := len(r.relay.pushes()); got != pushes {
			t.Fatalf("%s: %d pushes, want %d", what, got, pushes)
		}
	}

	// the agent notifies at normal, then its turn ends: one row, one push
	if res := r.say(ses, map[string]any{"title": "Tests finished: all 5 passed"}); !strings.HasPrefix(res.Text, "Listed in alice's notifications as normal.") {
		t.Fatalf("notify: %s", res.Text)
	}
	end("end_turn")
	if row, ok := turnRow(); ok {
		t.Fatalf("an automatic turn end beside the agent's own notification: %+v", row)
	}
	expectPushes(1, "notify + its turn's end")

	// the next turn notified nothing: its end is said as before (the mark was the last turn's)
	end("end_turn")
	row, ok := turnRow()
	if !ok || row.Title != "Agent finished — cal" || row.State != inbox.Unread {
		t.Fatalf("a turn that sent nothing: %+v %v", row, ok)
	}
	expectPushes(1, "a turn that sent nothing")

	// quiet, as a result it finished is told: that is the turn's end
	r.say(ses, map[string]any{"title": "All 5 passed", "level": "quiet"})
	end("end_turn")
	if row, _ := turnRow(); row.Count != 1 {
		t.Fatalf("after a quiet notify: %+v", row)
	}
	expectPushes(1, "a quiet notify, and its turn's end")

	// a notify, then the turn ends in an error: "Agent stopped" is news the notification didn't carry
	r.say(ses, map[string]any{"title": "Half done", "level": "important"})
	end("error")
	if row, _ := turnRow(); row.Count != 2 || row.Title != "Agent stopped — cal" {
		t.Fatalf("an error after a notify: %+v", row)
	}
	expectPushes(2, "an important notify, then an error")

	// a notify, then the person stops the turn: nothing, and the mark doesn't reach the next turn
	r.say(ses, map[string]any{"title": "Started"})
	end("cancelled")
	expectPushes(1, "a notify, then cancelled")
	end("end_turn")
	if row, _ := turnRow(); row.Count != 3 {
		t.Fatalf("the turn after a cancelled one: %+v", row)
	}
	expectPushes(1, "the turn after a cancelled one")

	// the person muted the tile: the agent's row is quiet, so xbind's own end still reaches them
	if err := r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapQuiet}}); err != nil {
		t.Fatal(err)
	}
	r.say(ses, map[string]any{"title": "muted"})
	end("end_turn")
	if row, _ := turnRow(); row.Count != 4 {
		t.Fatalf("a muted tile's notify: %+v", row)
	}
	expectPushes(1, "a muted tile's turn end")

	// turned off: nothing stored, so the automatic end goes out
	if err := r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapOff}}); err != nil {
		t.Fatal(err)
	}
	if res := r.say(ses, map[string]any{"title": "off"}); !strings.HasPrefix(res.Text, "Not sent:") {
		t.Fatalf("off: %s", res.Text)
	}
	end("end_turn")
	if row, _ := turnRow(); row.Count != 5 {
		t.Fatalf("an off tile's notify: %+v", row)
	}
	expectPushes(1, "an off tile's turn end")

	// a session that closes forgets its mark
	if err := r.ib.SetPrefs("alice", inbox.Prefs{}); err != nil {
		t.Fatal(err)
	}
	r.say(ses, map[string]any{"title": "last words"})
	r.s.SessionClosed(sesA)
	if r.s.told.take(sesA) {
		t.Fatal("a closed session's mark is kept")
	}
}

// A turn whose notify_user a door budget lowered to quiet still gets its
// automatic end (it never interrupted them).
func TestDoorQuietByBudgetKeepsTheTurnsEnd(t *testing.T) {
	r := newDoorRig(t)
	ses := session(sesA, "apps/cal", aliceShell)
	for i := 0; i < DoorBudgets.PerTenMinutes; i++ {
		r.say(ses, map[string]any{"title": "x"})
	}
	r.s.told.take(sesA) // those were earlier turns'
	if res := r.say(ses, map[string]any{"title": "x"}); !strings.HasPrefix(res.Text, "Kept in alice's inbox as quiet") {
		t.Fatalf("over the door's budget: %s", res.Text)
	}
	if r.s.told.take(sesA) {
		t.Fatal("a notification its budget lowered to quiet counts as having reached them")
	}
}
