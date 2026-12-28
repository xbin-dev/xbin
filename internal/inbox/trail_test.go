package inbox

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
)

// A row is born with its sender's trail when it is pushed, and with why it
// isn't otherwise: a quiet one they watched, or whose sender gives a reason,
// the person's quiet cap, the flood bound. A sender that gives none leaves
// the row without one; a send that takes a row over replaces its trail.
func TestRowBornWithItsTrail(t *testing.T) {
	r := newStore(t, nil)
	now := r.c.now().Unix()
	gate := PendingPush(2, now)
	pushed := r.add(Note{User: "alice", Title: "a", Push: &gate})
	if got := r.row("alice", pushed.ID).Push; got == nil || got.State != PushPending || got.Devices != 2 || got.Words != PendingWords ||
		pushed.Trail == nil || *pushed.Trail != *got {
		t.Fatalf("a pushed row: %+v %+v", got, pushed.Trail)
	}
	for _, c := range []struct {
		name string
		n    Note
		why  string
	}{
		{"a quiet one they watched", Note{User: "alice", Title: "q", Level: Quiet, Read: true, Push: &gate, Tile: "apps/q"}, WhyWatched},
		{"quiet for a budget of its own", Note{User: "alice", Title: "q", Level: Quiet, QuietWhy: WhyBudget, Push: &gate, Tile: "apps/d"}, WhyBudget},
		{"the flood bound", Note{User: "alice", Title: "f", Flood: "Stored as quiet: …", Push: &gate, Tile: "apps/f"}, WhyBudget},
	} {
		c.n.Sender = SenderTile
		res := r.add(c.n)
		if got := r.row("alice", res.ID).Push; got == nil || got.State != PushNone || got.Why != c.why || got.Words != PushWords(c.why, "") {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if err := r.s.SetPrefs("alice", Prefs{Sources: map[string]string{"apps/m": CapQuiet}}); err != nil {
		t.Fatal(err)
	}
	if got := r.row("alice", r.add(Note{User: "alice", Title: "m", Tile: "apps/m", Sender: SenderTile, Push: &gate}).ID).Push; got == nil || got.Why != WhyMuted {
		t.Errorf("a muted tile's: %+v", got)
	}
	if got := r.row("alice", r.add(Note{User: "alice", Title: "n", Tile: "apps/n", Sender: SenderTile}).ID).Push; got != nil {
		t.Errorf("no trail given: %+v", got)
	}
	off := NonePush(WhyOff, now)
	r.add(Note{User: "alice", Title: "1", Tile: "apps/c", Sender: SenderTile, Ref: "k", Push: &gate})
	again := r.add(Note{User: "alice", Title: "2", Tile: "apps/c", Sender: SenderTile, Ref: "k", Push: &off})
	if got := r.row("alice", again.ID).Push; got == nil || got.Why != WhyOff {
		t.Errorf("a send taking the row over: %+v", got)
	}
}

// A trail change is heard as a change (a new seq, the event with op push)
// and nothing else: the row's state, at, updated and place in the list stay,
// the counts don't move, and a trail that says the same writes nothing.
func TestTrailChangeMovesNothingElse(t *testing.T) {
	r := newStore(t, nil)
	gate := PendingPush(1, r.c.now().Unix())
	a := r.add(Note{User: "alice", Title: "older", Tile: "apps/a", Push: &gate})
	r.c.add(1e9)
	b := r.add(Note{User: "alice", Title: "newer", Tile: "apps/b", Push: &gate})
	before, counts := r.row("alice", a.ID), r.counts("alice")
	order := ids(r.list("alice", Query{}))
	ch, cancel := r.hub.Subscribe(nil)
	defer cancel()

	r.c.add(5e9)
	pushed := Push{State: PushPushed, Words: PushedWords(1), Devices: 1, Delivered: 1, At: r.c.now().Unix()}
	if n, err := r.s.SetPush("alice", []PushChange{{ID: a.ID, Push: &pushed}, {ID: "n_00000000000000000000", Push: &pushed}}); err != nil || n != 1 {
		t.Fatalf("SetPush: %d %v", n, err)
	}
	after := r.row("alice", a.ID)
	if after.Push == nil || after.Push.State != PushPushed || after.Seq <= before.Seq || after.Updated != before.Updated ||
		after.At != before.At || after.State != before.State || after.Count != before.Count {
		t.Fatalf("the row: %+v → %+v", before, after)
	}
	if got := ids(r.list("alice", Query{})); len(got) != 2 || got[0] != order[0] || got[1] != order[1] || got[0] != b.ID {
		t.Fatalf("the order moved: %v → %v", order, got)
	}
	if c := r.counts("alice"); c != counts {
		t.Fatalf("the counts moved: %+v → %+v", counts, c)
	}
	select {
	case e := <-ch:
		ev := e.Data.(Event)
		if e.Type != EventType || ev.Op != opPush || len(ev.IDs) != 1 || ev.IDs[0] != a.ID || ev.Seq != after.Seq || ev.Counts != counts {
			t.Fatalf("the event: %+v", ev)
		}
	default:
		t.Fatal("no event")
	}
	// a sweep from before re-sends it
	sw, err := r.s.Since("alice", before.Seq, 0)
	if err != nil || len(sw.Items) != 2 || sw.Items[1].ID != a.ID || sw.Items[1].Push == nil {
		t.Fatalf("the sweep: %+v %v", sw, err)
	}

	// the same trail again (another time) writes nothing; a clearing does
	again := pushed
	again.At += 3
	if n, _ := r.s.SetPush("alice", []PushChange{{ID: a.ID, Push: &again}}); n != 0 || r.row("alice", a.ID).Seq != after.Seq {
		t.Fatal("an unchanged trail was written")
	}
	cl := &PushCleared{At: again.At, Via: ViaWeb, Words: ClearedWords(ViaWeb)}
	if n, _ := r.s.SetPush("alice", []PushChange{{ID: a.ID, Cleared: cl}}); n != 1 {
		t.Fatal("the clearing")
	}
	got := r.row("alice", a.ID).Push
	if got.Cleared == nil || got.Cleared.Via != ViaWeb || got.Cleared.Words != "Taken back from your phone: handled on the web." || got.State != PushPushed {
		t.Fatalf("cleared: %+v", got)
	}
	// a later trail keeps the clearing
	if _, err := r.s.SetPush("alice", []PushChange{{ID: a.ID, Push: &Push{State: PushPushed, Words: PushedWords(2), Devices: 2, Delivered: 2}}}); err != nil {
		t.Fatal(err)
	}
	if got := r.row("alice", a.ID).Push; got.Delivered != 2 || got.Cleared == nil {
		t.Fatalf("a later trail: %+v", got)
	}
	drain(ch)
	// nobody's rows: no write, no bucket
	if n, err := r.s.SetPush("bob", []PushChange{{ID: a.ID, Push: &pushed}}); n != 0 || err != nil {
		t.Fatalf("bob: %d %v", n, err)
	}
}

func drain(ch <-chan events.Event) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// Put away, a row is named to the other phones by its trail where it has
// one — pushed or on its way — else by the guess from its level.
func TestClearedFollowsTheTrail(t *testing.T) {
	h := &heard{}
	r := newStore(t, nil)
	r.s.OnCleared(h.hook)
	now := r.c.now().Unix()
	pending, none, failed := PendingPush(1, now), NonePush(WhyNoDevice, now), Push{State: PushFailed, Why: WhyApple, Words: PushWords(WhyApple, "BadTopic")}
	var want []string
	for i, p := range []*Push{&pending, &none, &failed, nil} {
		res := r.add(Note{User: "alice", Title: "x", Tile: "apps/t" + string(rune('a'+i)), Push: p})
		if p == nil || p.State == PushPending {
			want = append(want, res.ID)
		}
	}
	if _, _, _, err := r.s.SetState("alice", Selector{All: true}, OpDismiss, "device:ph-1"); err != nil {
		t.Fatal(err)
	}
	got := h.take()
	if len(got) != 1 || len(clearedIDs(got[0])) != len(want) || clearedIDs(got[0])[0] != want[0] || clearedIDs(got[0])[1] != want[1] {
		t.Fatalf("cleared %+v, want %v", got, want)
	}
}

// A pending trail older than the push plane's bound reads failed, restart
// in every answer (a list, a sweep, one row) — nothing is written for it —
// and never without a bound.
func TestPendingTrailReadsRestart(t *testing.T) {
	r := newStore(t, nil)
	gate := PendingPush(1, r.c.now().Unix())
	res := r.add(Note{User: "alice", Title: "a", Push: &gate})
	r.c.add(2 * 3600e9)
	if got := r.row("alice", res.ID).Push; got.State != PushPending {
		t.Fatalf("no bound: %+v", got)
	}
	r.s.SetPushStale(3600e9)
	before := r.row("alice", res.ID)
	sw, _ := r.s.Since("alice", 0, 0)
	for what, p := range map[string]*Push{"a row": before.Push, "the list": r.list("alice", Query{})[0].Push, "a sweep": sw.Items[0].Push} {
		if p.State != PushFailed || p.Why != WhyRestart || p.Words != "Not known: xbin restarted before it had an answer." || p.Delivered != 0 {
			t.Errorf("%s: %+v", what, p)
		}
	}
	if after := r.row("alice", res.ID); after.Seq != before.Seq {
		t.Fatalf("a read wrote: %d → %d", before.Seq, after.Seq)
	}
	// a trail that is not pending reads as it is
	done := Push{State: PushPushed, Words: PushedWords(1), Devices: 1, Delivered: 1, At: gate.At}
	if p := done.Shown(gate.At+1e6, 3600); p.State != PushPushed {
		t.Fatalf("pushed: %+v", p)
	}
}
