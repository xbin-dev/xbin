package inbox

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// heard records what the OnCleared hook was told.
type heard struct {
	mu  sync.Mutex
	got []Cleared
}

func (h *heard) hook(c Cleared) { h.mu.Lock(); h.got = append(h.got, c); h.mu.Unlock() }

// take returns what was heard since the last take.
func (h *heard) take() []Cleared {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.got
	h.got = nil
	return out
}

func clearedIDs(c Cleared) []string {
	var out []string
	for _, r := range c.Rows {
		out = append(out, r.ID)
	}
	return out
}

// The clearing push's source (the push plane's inbox.clear): a committed
// change names the rows whose alert is to go from the phones — done,
// expired, put away on a phone, past the bound; a quiet one read or put away
// anywhere — with who changed each and the badge and seq after it. Never one
// put away or opened on the web, one it added, one that was never pushed, or
// one that is off the phones already.
func TestClearedRows(t *testing.T) {
	r := newStore(t, func(o *Options) {
		o.Limits = Limits{Live: 4, History: 50, ReadTTL: 7 * 24 * time.Hour, HistoryTTL: 30 * 24 * time.Hour}
	})
	h := &heard{}
	r.s.OnCleared(h.hook)
	r.s.o.Phone = func(string) bool { return true }
	gate := PendingPush(2, r.c.now().Unix())
	add := func(n Note) string {
		r.c.add(time.Second)
		n.Push = &gate
		if n.Tile == "" {
			n.Sender, n.Tile = SenderTile, fmt.Sprintf("apps/t%d", r.c.now().Unix())
		}
		return r.add(n).ID
	}

	// a new row names nothing, nor one that lapsed in the very change that
	// added it
	a := add(Note{User: "alice", Title: "a"})
	q := add(Note{User: "alice", Title: "q", Level: Quiet})
	gone := add(Note{User: "alice", Title: "gone", Expires: r.c.now()})
	if got := h.take(); len(got) != 0 || r.row("alice", gone).State != Expired {
		t.Fatalf("an add named %+v", got)
	}
	// opened on the web: the quiet one, which that ends, with the badge and
	// seq after; the other stands
	_, c, seq, err := r.s.SetState("alice", Selector{All: true}, OpRead, ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	got := h.take()
	if len(got) != 1 || got[0].User != "alice" || !slices.Equal(clearedIDs(got[0]), []string{q}) || got[0].Rows[0].Via != ViaWeb ||
		got[0].Badge != 1 || c.Badge != 1 || got[0].Seq != seq {
		t.Fatalf("opened on the web: %+v (counts %+v seq %d), want only the quiet %s", got, c, seq, q)
	}
	// put away on the web: what a phone shows is put away on a phone
	_, c, _, _ = r.s.SetState("alice", Selector{IDs: []string{a}}, OpDismiss, ViaWeb)
	if got := h.take(); len(got) != 0 || c.Unread != 0 || c.Badge != 1 {
		t.Fatalf("put away on the web: %+v, %+v", got, c)
	}
	// then on a phone: that phone is named as who did it, for the others
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{a}}, OpDismiss, "device:ph-1")
	if got := h.take(); len(got) != 1 || got[0].Rows[0] != (ClearedRow{ID: a, Via: "device:ph-1"}) || got[0].Badge != 0 {
		t.Fatalf("put away on a phone: %+v", got)
	}
	// put away on a phone first, then done at its source: off the phones
	// already, so nothing goes; one that stood there is named
	b := add(Note{User: "alice", Title: "b", Sender: SenderTile, Tile: "apps/cal", Ref: "b"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{b}}, OpDismiss, "device:ph-1")
	h.take()
	e := add(Note{User: "alice", Title: "e", Sender: SenderTile, Tile: "apps/cal", Ref: "ev1"})
	if n, err := r.s.Resolve("alice", SenderTile, "apps/cal", []string{"b", "ev1"}, Resolved); n != 2 || err != nil {
		t.Fatalf("resolve: %d %v", n, err)
	}
	if got = h.take(); len(got) != 1 || !slices.Equal(got[0].Rows, []ClearedRow{{ID: e, Via: ViaSource}}) {
		t.Fatalf("done at its source: %+v", got)
	}
	// seen at its source: a quiet one goes, any other stands
	add(Note{User: "alice", Title: "s", Sender: SenderTile, Tile: "apps/cal", Ref: "s1"})
	s2 := add(Note{User: "alice", Title: "s", Sender: SenderTile, Tile: "apps/cal", Ref: "s2", Level: Quiet})
	_, _ = r.s.Resolve("alice", SenderTile, "apps/cal", []string{"s1", "s2"}, Read)
	if got = h.take(); len(got) != 1 || !slices.Equal(got[0].Rows, []ClearedRow{{ID: s2, Via: ViaSource}}) {
		t.Fatalf("seen at its source: %+v", got)
	}
	// a collapse into a row put away brings it back: nothing named
	f := add(Note{User: "alice", Title: "f", Sender: SenderTile, Tile: "apps/mail", Ref: "m1"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{f}}, OpDismiss, "device:ph-1")
	h.take()
	if again := add(Note{User: "alice", Title: "f again", Sender: SenderTile, Tile: "apps/mail", Ref: "m1"}); again != f {
		t.Fatalf("the collapse made a new row %s", again)
	}
	if got, row := h.take(), r.row("alice", f); len(got) != 0 || !row.stands(App) {
		t.Fatalf("a collapse named %+v", got)
	}
	// it expires: named by xbind (auto) at the person's next touch
	g := add(Note{User: "alice", Title: "g", Expires: r.c.now().Add(time.Minute)})
	r.c.add(2 * time.Minute)
	_ = r.list("alice", Query{})
	got = h.take()
	if len(got) != 1 || !slices.Contains(clearedIDs(got[0]), g) || got[0].Rows[slices.Index(clearedIDs(got[0]), g)].Via != ViaAuto {
		t.Fatalf("expired: %+v", got)
	}
	// past the bound (4 live): the add that pushes the oldest unread out
	// names it (by limit), never itself
	_, _, _, _ = r.s.SetState("alice", Selector{All: true}, OpDismiss, "device:ph-1")
	_, _, _, _ = r.s.SetState("alice", Selector{All: true}, OpDismiss, ViaWeb)
	h.take()
	var four []string
	for i := range 4 {
		four = append(four, add(Note{User: "alice", Title: fmt.Sprint("l", i)}))
	}
	fifth := add(Note{User: "alice", Title: "l4"})
	got = h.take()
	if len(got) != 1 || !slices.Equal(clearedIDs(got[0]), four[:1]) || got[0].Rows[0].Via != ViaLimit || slices.Contains(clearedIDs(got[0]), fifth) {
		t.Fatalf("past the bound: %+v", got)
	}
	// nil: no hook
	r.s.OnCleared(nil)
	z := add(Note{User: "alice", Title: "z"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{z}}, OpDismiss, "device:ph-1")
	if got := h.take(); len(got) != 0 {
		t.Fatalf("after OnCleared(nil): %+v", got)
	}
}

// A row a budget lowered to quiet is pushed (drawn quiet), so it is named;
// a source the person capped quiet is never pushed, so its rows aren't.
func TestClearedQuietRows(t *testing.T) {
	r := newStore(t, nil)
	h := &heard{}
	r.s.OnCleared(h.hook)
	var burst []string
	for i := range 11 { // the normal budget holds 10 at once from one source
		burst = append(burst, r.add(Note{User: "alice", Title: fmt.Sprint("n", i), Sender: SenderTile, Tile: "apps/noisy"}).ID)
	}
	limited := r.row("alice", burst[10])
	if limited.Level != Quiet || !limited.Limited || limited.Asked != Normal {
		t.Fatalf("the 11th: %+v", limited)
	}
	if err := r.s.SetPrefs("alice", Prefs{Sources: map[string]string{"apps/muted": CapQuiet}}); err != nil {
		t.Fatal(err)
	}
	capped := r.add(Note{User: "alice", Title: "muted", Sender: SenderTile, Tile: "apps/muted"})
	if capped.Push || capped.Level != Quiet {
		t.Fatalf("capped quiet: %+v", capped)
	}
	_, _, _, _ = r.s.SetState("alice", Selector{All: true}, OpDismiss, "device:ph-1")
	got := h.take()
	if len(got) != 1 || !slices.Equal(clearedIDs(got[0]), burst) {
		t.Fatalf("the budget's quiet row named, the capped one not: %+v", got)
	}
}

// A bulk change is one call naming every row, in id order, each once.
func TestClearedBulkIsOneCall(t *testing.T) {
	r := newStore(t, nil)
	h := &heard{}
	r.s.OnCleared(h.hook)
	var want []string
	for i := range 120 {
		want = append(want, r.add(Note{User: "alice", Title: fmt.Sprint(i), Sender: SenderTile, Tile: fmt.Sprintf("apps/t%d", i)}).ID)
	}
	n, _, _, err := r.s.SetState("alice", Selector{All: true}, OpDismiss, "device:ph-1")
	if err != nil || n != 120 {
		t.Fatalf("dismiss: %d %v", n, err)
	}
	got := h.take()
	if len(got) != 1 || !slices.Equal(clearedIDs(got[0]), want) || got[0].Badge != 0 {
		t.Fatalf("one call with the 120 rows in order: %d calls", len(got))
	}
}
