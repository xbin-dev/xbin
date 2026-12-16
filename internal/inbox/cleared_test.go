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

// The clearing push's source (D347, the push plane's inbox.clear): a
// committed change names the rows that left unread — read, dismissed,
// resolved, expired, put away past the bound — with who changed each and
// the badge and seq after it; never a row it added, a quiet row that was
// never pushed, or a row that was read already.
func TestClearedRows(t *testing.T) {
	r := newStore(t, func(o *Options) {
		o.Limits = Limits{Live: 4, History: 50, ReadTTL: 7 * 24 * time.Hour, HistoryTTL: 30 * 24 * time.Hour}
	})
	h := &heard{}
	r.s.OnCleared(h.hook)
	add := func(n Note) string {
		r.c.add(time.Second)
		if n.Tile == "" {
			n.Sender, n.Tile = SenderTile, fmt.Sprintf("apps/t%d", r.c.now().Unix())
		}
		return r.add(n).ID
	}

	// a new unread row names nothing; nor does a quiet one the sender asked,
	// nor one that lapsed in the very change that added it
	a := add(Note{User: "alice", Title: "a"})
	q := add(Note{User: "alice", Title: "q", Level: Quiet})
	gone := add(Note{User: "alice", Title: "gone", Expires: r.c.now()})
	if got := h.take(); len(got) != 0 || r.row("alice", gone).State != Expired {
		t.Fatalf("an add named %+v", got)
	}
	// read on the web: the pushed row, by web, with the badge and seq after
	_, c, seq, err := r.s.SetState("alice", Selector{All: true}, OpRead, ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	got := h.take()
	if len(got) != 1 || got[0].User != "alice" || !slices.Equal(clearedIDs(got[0]), []string{a}) || got[0].Rows[0].Via != ViaWeb ||
		got[0].Badge != c.Badge || got[0].Seq != seq {
		t.Fatalf("read on the web: %+v (counts %+v seq %d), want only %s (the quiet %s was never pushed)", got, c, seq, a, q)
	}
	// a read row dismissed: already off the phone
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{a}}, OpDismiss, ViaWeb)
	if got := h.take(); len(got) != 0 {
		t.Fatalf("a read row's dismissal named %+v", got)
	}
	// read by a device: that device is named as who did it
	b := add(Note{User: "alice", Title: "b"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{b}}, OpRead, "device:ph-1")
	if got := h.take(); len(got) != 1 || got[0].Rows[0] != (ClearedRow{ID: b, Via: "device:ph-1"}) {
		t.Fatalf("read by a device: %+v", got)
	}
	// an unread row dismissed; one resolved at its source
	d := add(Note{User: "alice", Title: "d"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{d}}, OpDismiss, ViaWeb)
	e := add(Note{User: "alice", Title: "e", Sender: SenderTile, Tile: "apps/cal", Ref: "ev1"})
	if n, err := r.s.Resolve("alice", SenderTile, "apps/cal", []string{"ev1"}, Resolved); n != 1 || err != nil {
		t.Fatalf("resolve: %d %v", n, err)
	}
	got = h.take()
	if len(got) != 2 || got[0].Rows[0] != (ClearedRow{ID: d, Via: ViaWeb}) || got[1].Rows[0] != (ClearedRow{ID: e, Via: ViaSource}) {
		t.Fatalf("dismissed, resolved: %+v", got)
	}
	// a collapse into a read row makes it unread again: an add, nothing named
	_, _, _, _ = r.s.SetState("alice", Selector{All: true}, OpRead, ViaWeb)
	h.take()
	f := add(Note{User: "alice", Title: "f", Sender: SenderTile, Tile: "apps/mail", Ref: "m1"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{f}}, OpRead, ViaWeb)
	h.take()
	if again := add(Note{User: "alice", Title: "f again", Sender: SenderTile, Tile: "apps/mail", Ref: "m1"}); again != f {
		t.Fatalf("the collapse made a new row %s", again)
	}
	if got := h.take(); len(got) != 0 {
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
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{z}}, OpRead, ViaWeb)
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
	_, _, _, _ = r.s.SetState("alice", Selector{All: true}, OpRead, ViaWeb)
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
	n, _, _, err := r.s.SetState("alice", Selector{All: true}, OpDismiss, ViaWeb)
	if err != nil || n != 120 {
		t.Fatalf("dismiss: %d %v", n, err)
	}
	got := h.take()
	if len(got) != 1 || !slices.Equal(clearedIDs(got[0]), want) || got[0].Badge != 0 {
		t.Fatalf("one call with the 120 rows in order: %d calls", len(got))
	}
}
