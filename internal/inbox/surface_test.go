package inbox

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
)

const phone = "device:ph-1"

func withPhone(o *Options) { o.Phone = func(string) bool { return true } }

func (r *rig) state(user string, op Op, via string, ids ...string) int {
	r.t.Helper()
	n, _, _, err := r.s.SetState(user, Selector{IDs: ids}, op, via)
	if err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *rig) countsOn(user string, on Surface) Counts {
	r.t.Helper()
	c, _, err := r.s.CountsOn(user, on)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// inbox is what surface on lists as live, and its history.
func (r *rig) inbox(user string, on Surface) (live, hist []string) {
	r.t.Helper()
	return ids(r.list(user, Query{On: on})), ids(r.list(user, Query{On: on, View: ViewHistory}))
}

// Put away on one surface, a row that isn't quiet stands on the other: each
// is answered its own state, list and counts; put away on both it is over.
func TestPutAwayOnEachSurface(t *testing.T) {
	for _, first := range []string{ViaWeb, phone} {
		here, there, second := SurfaceOf(first), App, phone
		if here == App {
			there, second = Web, ViaWeb
		}
		r := newStore(t, withPhone)
		a := r.add(Note{User: "alice", Title: "a", Level: Important, Needs: true}).ID
		before := r.countsOn("alice", Web)
		if before != (Counts{Unread: 1, Needs: 1, Important: 1, Badge: 1, Web: 1, App: 1}) || r.countsOn("alice", App) != before {
			t.Fatalf("before: %+v", before)
		}
		// opening it on either, and its place on screen, end nothing
		if r.state("alice", OpRead, first, a) != 1 || r.state("alice", OpRead, second, a) != 0 || r.countsOn("alice", Web) != before {
			t.Fatal("opening it")
		}
		r.c.add(time.Minute)
		at := r.c.now().Unix()
		if r.state("alice", OpDismiss, first, a) != 1 || r.state("alice", OpDismiss, first, a) != 0 {
			t.Fatal("put away, once")
		}
		row := r.row("alice", a)
		if row.State != Unread || row.away(here) != at || row.away(there) != 0 || row.Opened == 0 {
			t.Fatalf("the row: %+v", row)
		}
		if x := row.On(here); x.State != Dismissed || x.At != at || x.Via != first {
			t.Fatalf("as %v has it: %+v", first, x)
		}
		if x := row.On(there); x.State != Unread || x.Away == nil {
			t.Fatalf("as the other has it: %+v", x)
		}
		if live, hist := r.inbox("alice", here); len(live) != 0 || !slices.Equal(hist, []string{a}) {
			t.Fatalf("its lists here: %v %v", live, hist)
		}
		if live, hist := r.inbox("alice", there); !slices.Equal(live, []string{a}) || len(hist) != 0 {
			t.Fatalf("its lists there: %v %v", live, hist)
		}
		c, o := r.countsOn("alice", here), r.countsOn("alice", there)
		if c.Unread != 0 || c.Needs != 0 || c.Important != 0 || o.Unread != 1 || o.Needs != 1 || o.Important != 1 ||
			c.Web != o.Web || c.App != o.App || c.Web+c.App != 1 || c.Badge != c.App || o.Badge != c.App {
			t.Fatalf("counts: here %+v, there %+v", c, o)
		}
		// a sweep says the same: what an app takes off, the other keeps
		sh, _ := r.s.SinceOn("alice", here, 0, 0)
		so, _ := r.s.SinceOn("alice", there, 0, 0)
		if sh.Items[0].State != Dismissed || so.Items[0].State != Unread || sh.Counts != c || so.Counts != o {
			t.Fatalf("sweeps: %+v %+v", sh, so)
		}
		// back here: as it was
		if r.state("alice", OpRestore, first, a) != 1 || r.countsOn("alice", here) != before || r.row("alice", a).Away != nil {
			t.Fatalf("restored: %+v", r.row("alice", a))
		}
		// on both: over
		r.state("alice", OpDismiss, first, a)
		r.state("alice", OpDismiss, second, a)
		if row := r.row("alice", a); row.State != Dismissed || row.Via != second {
			t.Fatalf("on both: %+v", row)
		}
		if n := r.countsOn("alice", here); n != (Counts{}) {
			t.Fatalf("counts after: %+v", n)
		}
		// brought back from history: where it was asked, not on the other
		r.state("alice", OpRestore, second, a)
		if row := r.row("alice", a); !row.stands(there) || row.stands(here) {
			t.Fatalf("restored from history: %+v", row)
		}
	}
}

// A person with no phone here has one surface: put away on the web is over.
// So is a row they put away there while they had one, once it is gone.
func TestPutAwayWithoutAPhone(t *testing.T) {
	has := true
	r := newStore(t, func(o *Options) { o.Phone = func(string) bool { return has } })
	a := r.add(Note{User: "alice", Title: "a", Needs: true}).ID
	b := r.add(Note{User: "alice", Title: "b"}).ID
	r.state("alice", OpDismiss, ViaWeb, a)
	if row := r.row("alice", a); row.State != Unread {
		t.Fatalf("with a phone: %+v", row)
	}
	has = false
	r.state("alice", OpDismiss, ViaWeb, b)
	if row := r.row("alice", b); row.State != Dismissed || row.Via != ViaWeb {
		t.Fatalf("without one: %+v", row)
	}
	if row := r.row("alice", a); row.State != Dismissed || row.Via != ViaWeb {
		t.Fatalf("the phone went: %+v", row)
	}
}

// A quiet row is one for both surfaces: opened or put away on either, it is
// so on both.
func TestQuietIsOneForBoth(t *testing.T) {
	r := newStore(t, withPhone)
	for _, via := range []string{ViaWeb, phone} {
		a := r.add(Note{User: "alice", Title: "a", Level: Quiet}).ID
		b := r.add(Note{User: "alice", Title: "b", Level: Quiet}).ID
		r.state("alice", OpRead, via, a)
		r.state("alice", OpDismiss, via, b)
		for _, on := range []Surface{Web, App} {
			if x := r.row("alice", a).On(on); x.State != Read || x.Opened == 0 || x.Via != via {
				t.Fatalf("read by %s: %+v", via, x)
			}
			if x := r.row("alice", b).On(on); x.State != Dismissed {
				t.Fatalf("put away by %s: %+v", via, x)
			}
		}
	}
	if c := r.counts("alice"); c != (Counts{}) {
		t.Fatalf("quiet ones counted: %+v", c)
	}
}

// Its sender's word ends it everywhere, wherever it was put away; a new send
// is a new notification, put away nowhere and unopened.
func TestDoneAndSentAgain(t *testing.T) {
	r := newStore(t, withPhone)
	a := r.add(Note{User: "alice", Title: "a", Ref: "k"}).ID
	r.state("alice", OpRead, ViaWeb, a)
	r.state("alice", OpDismiss, ViaWeb, a)
	r.add(Note{User: "alice", Title: "again", Ref: "k"})
	if row := r.row("alice", a); !row.stands(Web) || !row.stands(App) || row.Opened != 0 || row.Away != nil || row.Count != 2 {
		t.Fatalf("sent again: %+v", row)
	}
	r.state("alice", OpDismiss, phone, a)
	if n, err := r.s.ResolveAll(SenderTile, "apps/cal", []string{"k"}, Resolved); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	for _, on := range []Surface{Web, App} {
		if x := r.row("alice", a).On(on); x.State != Resolved {
			t.Fatalf("done: %+v", x)
		}
	}
}

// Told late, a dismissal acts on what the person saw: a row sent again since
// (its count is higher) is left; said twice, or of rows that are gone or not
// theirs, it changes nothing and is no error.
func TestDismissedLate(t *testing.T) {
	r := newStore(t, withPhone)
	a := r.add(Note{User: "alice", Title: "a", Ref: "k"}).ID
	b := r.add(Note{User: "alice", Title: "b"}).ID
	bob := r.add(Note{User: "bob", Title: "bob's"}).ID
	r.add(Note{User: "alice", Title: "a again", Ref: "k"}) // while the phone was offline
	sel := Selector{IDs: []string{a, b, bob, "n_00000000000000000000", "nonsense"}, Seen: map[string]int{a: 1, b: 1, bob: 1}}
	for i, want := range []int{1, 0} {
		if n, _, _, err := r.s.SetState("alice", sel, OpDismiss, phone); err != nil || n != want {
			t.Fatalf("telling %d: %d %v", i, n, err)
		}
	}
	x, y := r.row("alice", a), r.row("alice", b)
	if !x.stands(App) || y.stands(App) || !y.stands(Web) {
		t.Fatalf("sent again: %+v; seen: %+v", x, y)
	}
	if row := r.row("bob", bob); !row.stands(App) {
		t.Fatal("bob's was put away")
	}
	// without the count it is taken as it is
	r.state("alice", OpDismiss, phone, a)
	if x = r.row("alice", a); x.stands(App) {
		t.Fatalf("no count given: %+v", x)
	}
}

// What the inbox's bound puts away first: what is over, what was put away
// somewhere, what was opened; then the oldest; what waits last.
func TestBoundKeepsWhatStands(t *testing.T) {
	r := newStore(t, func(o *Options) {
		withPhone(o)
		o.Limits = Limits{Live: 5, History: 100, ReadTTL: 7 * 24 * time.Hour, HistoryTTL: 30 * 24 * time.Hour}
	})
	add := func(n Note) string {
		r.c.add(time.Second)
		n.User, n.Title, n.Sender, n.Tile = "alice", "x", SenderTile, fmt.Sprint("apps/t", r.c.now().Unix())
		return r.add(n).ID
	}
	needs := add(Note{Needs: true})
	fresh := add(Note{})
	opened, away, quiet := add(Note{}), add(Note{}), add(Note{Level: Quiet})
	r.state("alice", OpRead, ViaWeb, opened)
	r.state("alice", OpDismiss, ViaWeb, away)
	for i, first := range []string{quiet, away, opened, fresh} {
		add(Note{Needs: i == 3})
		if row := r.row("alice", first); row.State != Dismissed || row.Via != ViaLimit {
			t.Fatalf("round %d: %+v", i, row)
		}
	}
	if row := r.row("alice", needs); row.State != Unread {
		t.Fatalf("what waits: %+v", row)
	}
}

// Each socket's event has the counts of the surface it signed in on.
func TestEventCountsBySurface(t *testing.T) {
	r := newStore(t, withPhone)
	a := r.add(Note{User: "alice", Title: "a"}).ID
	ch, cancel := r.hub.Subscribe(nil)
	defer cancel()
	r.state("alice", OpDismiss, phone, a)
	var e events.Event
	select {
	case e = <-ch:
	default:
		t.Fatal("no event")
	}
	web := e.Data.(Event).DataFor(auth.Principal{UserID: "alice", Via: "session"}).(Event)
	app := e.Data.(Event).DataFor(auth.Principal{UserID: "alice", Via: "device", DeviceID: "ph-2"}).(Event)
	if web.Counts != (Counts{Unread: 1, Web: 1}) || app.Counts != (Counts{Web: 1}) || web.Seq != app.Seq {
		t.Fatalf("web %+v, app %+v", web.Counts, app.Counts)
	}
}

// oldRow is a row as an xbind before D438 stored it (v0.3.79 to v0.3.109):
// the fields it knew, in its JSON.
type oldRow struct {
	ID      string `json:"id"`
	Sender  string `json:"sender"`
	Source  string `json:"source"`
	Tile    string `json:"tile,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Level   Level  `json:"level"`
	Needs   bool   `json:"needs,omitempty"`
	State   State  `json:"state"`
	At      int64  `json:"at"`
	Via     string `json:"via,omitempty"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	Count   int    `json:"count"`
	Seq     uint64 `json:"seq"`
}

// asOld rewrites user's live rows in the file as such an xbind writes them,
// mod applied: what it doesn't know is gone.
func (r *rig) asOld(user string, mod func(*oldRow)) {
	r.t.Helper()
	err := r.s.updateDB(func(tx *bolt.Tx) error {
		b := tx.Bucket(personKey(user)).Bucket(bLive)
		rows := map[string][]byte{}
		_ = b.ForEach(func(k, v []byte) error {
			var o oldRow
			if err := json.Unmarshal(v, &o); err != nil {
				return err
			}
			mod(&o)
			raw, err := json.Marshal(&o)
			rows[string(k)] = raw
			return err
		})
		for k, v := range rows {
			if err := b.Put([]byte(k), v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

// Rows from before are read by the rules of then: one that was read is over
// (listed for its week, counted nowhere), one that waits stood and stands,
// an unread "Agent finished" is quiet; any other unread one stands. Nothing
// is written for it, and an older xbind that took the store over after a
// downgrade leaves rows that read the same way.
func TestRowsFromBefore(t *testing.T) {
	r := newStore(t, withPhone)
	id := map[string]string{}
	add := func(name string, n Note) {
		n.User, n.Title = "alice", cmpStr(n.Title, name)
		id[name] = r.add(n).ID
	}
	add("read", Note{})
	add("read and waiting", Note{Needs: true})
	add("unread", Note{})
	add("finished", Note{Sender: SenderXbin, Tile: "apps/x", Kind: "agent.turn", Title: "Agent finished — x"})
	add("a job's", Note{Sender: SenderXbin, Tile: "apps/x", Kind: "agent.turn", Title: "Scheduled job finished — x"})
	add("stopped", Note{Sender: SenderXbin, Tile: "apps/x", Kind: "agent.turn", Title: "Agent stopped — x"})
	add("a report", Note{Sender: SenderWSAgent, Kind: "agent.done"})
	add("a tile's word", Note{Title: "Agent finished — not xbin's"})
	r.state("alice", OpDismiss, phone, id["unread"]) // forgotten by the older xbind: it stands again, never lost
	old := map[string]bool{id["read"]: true, id["read and waiting"]: true}
	r.asOld("alice", func(o *oldRow) {
		if old[o.ID] {
			o.State, o.At, o.Via = Read, r.c.now().Unix(), ViaWeb
		}
	})
	_, seq, _ := r.s.CountsOn("alice", Web)
	want := map[string]struct {
		state  State
		level  Level
		stands bool
	}{
		"read": {Read, Normal, false}, "read and waiting": {Unread, Normal, true}, "unread": {Unread, Normal, true},
		"finished": {Unread, Quiet, false}, "a job's": {Unread, Quiet, false}, "stopped": {Unread, Normal, true},
		"a report": {Unread, Quiet, false}, "a tile's word": {Unread, Normal, true},
	}
	for name, w := range want {
		row := r.row("alice", id[name])
		if row.State != w.state || row.Level != w.level || row.stands(Web) != w.stands || row.stands(App) != w.stands {
			t.Errorf("%s: %+v", name, row)
		}
	}
	if row := r.row("alice", id["read and waiting"]); row.Opened == 0 {
		t.Errorf("read and waiting: not opened: %+v", row)
	}
	c, now, _ := r.s.CountsOn("alice", App)
	if c != (Counts{Unread: 4, Needs: 1, Badge: 4, Web: 4, App: 4}) || now != seq {
		t.Fatalf("counts %+v; seq %d → %d (a read wrote)", c, seq, now)
	}
	// dismissed on either surface, one that was read is over on both
	r.state("alice", OpDismiss, ViaWeb, id["read"])
	if row := r.row("alice", id["read"]); row.State != Dismissed {
		t.Fatalf("a read one dismissed: %+v", row)
	}
	// a week on, the quiet ones are gone; what stands isn't
	r.c.add(8 * 24 * time.Hour)
	if live := r.list("alice", Query{}); len(live) != 4 {
		t.Fatalf("a week on: %v", ids(live))
	}
}

func cmpStr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
