package inbox

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
)

// clock is a test clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)} }

type rig struct {
	t   *testing.T
	s   *Store
	c   *clock
	dir string
	hub *events.Hub
}

func newStore(t *testing.T, mod func(*Options)) *rig {
	t.Helper()
	r := &rig{t: t, c: newClock(), dir: t.TempDir(), hub: events.NewHub()}
	o := Options{Dir: r.dir, Now: r.c.now, Hub: r.hub}
	if mod != nil {
		mod(&o)
	}
	s, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r.s = s
	return r
}

func (r *rig) add(n Note) Result {
	r.t.Helper()
	if n.Sender == "" {
		n.Sender, n.Tile = SenderTile, "apps/cal"
	}
	if n.Kind == "" {
		n.Kind = "tile"
	}
	res, err := r.s.Add(n)
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func (r *rig) list(user string, q Query) []Row {
	r.t.Helper()
	p, err := r.s.List(user, q)
	if err != nil {
		r.t.Fatal(err)
	}
	return p.Items
}

func (r *rig) row(user, id string) Row {
	r.t.Helper()
	row, ok := r.s.Get(user, id)
	if !ok {
		r.t.Fatalf("no row %s of %s", id, user)
	}
	return row
}

func (r *rig) counts(user string) Counts {
	r.t.Helper()
	c, err := r.s.Counts(user)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// A send with the ref of an earlier one takes its row over: new text, one
// more in count, at the top, unread again — out of history too.
func TestCollapseOnRef(t *testing.T) {
	r := newStore(t, nil)
	a := r.add(Note{User: "alice", Title: "first", Ref: "build"})
	if !a.Stored || a.Level != Normal || !a.Push || a.ID == "" || a.Counts.Unread != 1 {
		t.Fatalf("first add: %+v", a)
	}
	other := r.add(Note{User: "alice", Title: "other"})
	r.c.add(time.Second)
	b := r.add(Note{User: "alice", Title: "second", Body: "b", Ref: "build"})
	if b.ID != a.ID {
		t.Fatalf("collapse made a new row: %s vs %s", b.ID, a.ID)
	}
	row := r.row("alice", a.ID)
	if row.Title != "second" || row.Body != "b" || row.Count != 2 || row.State != Unread {
		t.Fatalf("collapsed row: %+v", row)
	}
	if items := r.list("alice", Query{}); len(items) != 2 || items[0].ID != a.ID || items[1].ID != other.ID {
		t.Fatalf("order after collapse: %v", ids(items))
	}
	// read, then dismissed: a later send brings it back unread
	if n, _, _, _ := r.s.SetState("alice", Selector{IDs: []string{a.ID}}, OpDismiss, ViaWeb); n != 1 {
		t.Fatal("dismiss")
	}
	if got := r.row("alice", a.ID); got.State != Dismissed || got.Via != ViaWeb {
		t.Fatalf("dismissed: %+v", got)
	}
	c := r.add(Note{User: "alice", Title: "third", Ref: "build"})
	if got := r.row("alice", c.ID); c.ID != a.ID || got.State != Unread || got.Count != 3 {
		t.Fatalf("collapse into history: %+v", got)
	}
	// the same ref from another tile, or from xbind about the same tile,
	// is another row: refs are the sender's own
	d := r.add(Note{User: "alice", Title: "x", Ref: "build", Sender: SenderTile, Tile: "apps/other"})
	e := r.add(Note{User: "alice", Title: "y", Ref: "build", Sender: SenderXbin, Tile: "apps/cal"})
	if d.ID == a.ID || e.ID == a.ID || d.ID == e.ID {
		t.Fatal("refs of other senders collapsed together")
	}
}

func ids(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

// read marks opened; dismiss → history; restore → back where it was asked;
// selectors by source, tile, group, all.
func TestStatesAndSelectors(t *testing.T) {
	r := newStore(t, nil)
	g1 := &Group{Key: "c=1", Title: "One"}
	a := r.add(Note{User: "alice", Title: "a", Group: g1})
	b := r.add(Note{User: "alice", Title: "b", Group: g1})
	c := r.add(Note{User: "alice", Title: "c", Sender: SenderTile, Tile: "apps/other"})
	x := r.add(Note{User: "alice", Title: "x", Sender: SenderXbin, Tile: "apps/cal", Group: &Group{Key: "agent/s1"}})
	if got := r.counts("alice"); got.Unread != 4 || got.Badge != 4 {
		t.Fatalf("counts: %+v", got)
	}
	n, cnt, _, err := r.s.SetState("alice", Selector{Group: "c=1"}, OpRead, "device:ph1")
	if err != nil || n != 2 || cnt.Unread != 4 {
		t.Fatalf("read group: %d %+v %v", n, cnt, err)
	}
	if got := r.row("alice", a.ID); got.State != Unread || got.Opened == 0 {
		t.Fatalf("opened row: %+v", got)
	}
	// reading again changes nothing
	if n, _, _, _ := r.s.SetState("alice", Selector{IDs: []string{a.ID}}, OpRead, ViaWeb); n != 0 {
		t.Fatal("read twice changed a row")
	}
	// tile matches rows about the tile from any sender; source the cap key
	if n, _, _, _ := r.s.SetState("alice", Selector{Tile: "apps/cal"}, OpDismiss, ViaWeb); n != 3 {
		t.Fatalf("dismiss tile apps/cal: %d", n)
	}
	if items := r.list("alice", Query{}); len(items) != 1 || items[0].ID != c.ID {
		t.Fatalf("inbox after dismiss: %v", ids(items))
	}
	if items := r.list("alice", Query{View: ViewHistory}); len(items) != 3 {
		t.Fatalf("history: %v", ids(items))
	}
	if n, _, _, _ := r.s.SetState("alice", Selector{Source: "xbin"}, OpRestore, ViaWeb); n != 1 {
		t.Fatal("restore source xbin")
	}
	if got := r.row("alice", x.ID); got.State != Unread || !got.stands(Web) || got.stands(App) {
		t.Fatalf("restored: %+v", got)
	}
	if n, cnt, _, _ := r.s.SetState("alice", Selector{All: true}, OpDismiss, ViaWeb); n != 2 || cnt != (Counts{}) {
		t.Fatalf("dismiss all: %d %+v", n, cnt)
	}
	_ = b
}

// A source's word: read (seen at the source) or resolved (no longer
// stands); for everyone who got the ref, through the index alone.
func TestResolve(t *testing.T) {
	r := newStore(t, nil)
	a := r.add(Note{User: "alice", Title: "q", Ref: "needs:1", Needs: true})
	b := r.add(Note{User: "bob", Title: "q", Ref: "needs:1", Needs: true})
	c := r.add(Note{User: "carol", Title: "q", Ref: "needs:2"})
	if got := r.counts("alice"); got.Needs != 1 || got.Badge != 1 {
		t.Fatalf("needs counted: %+v", got)
	}
	// a needs row opened is still waiting: it stands, counted as before
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{a.ID}}, OpRead, ViaWeb)
	if got := r.counts("alice"); got.Unread != 1 || got.Needs != 1 || got.Badge != 1 {
		t.Fatalf("opened needs row: %+v", got)
	}
	n, err := r.s.ResolveAll(SenderTile, "apps/cal", []string{"needs:1"}, Resolved)
	if err != nil || n != 2 {
		t.Fatalf("resolve all: %d %v", n, err)
	}
	for u, id := range map[string]string{"alice": a.ID, "bob": b.ID} {
		if got := r.row(u, id); got.State != Resolved || got.Via != ViaSource {
			t.Fatalf("%s: %+v", u, got)
		}
	}
	if got := r.row("carol", c.ID); got.State != Unread {
		t.Fatal("another ref was resolved")
	}
	// another tile can't resolve apps/cal's refs
	if n, _ := r.s.Resolve("carol", SenderTile, "apps/other", []string{"needs:2"}, Resolved); n != 0 {
		t.Fatal("another tile resolved the row")
	}
	// read: seen, which ends a quiet one alone; history stays
	q := r.add(Note{User: "carol", Title: "done", Ref: "done:2", Level: Quiet})
	if n, _ := r.s.Resolve("carol", SenderTile, "apps/cal", []string{"needs:2", "done:2"}, Read); n != 2 {
		t.Fatal("resolve read")
	}
	if got := r.row("carol", c.ID); got.State != Unread || got.Opened == 0 || !got.stands(Web) || !got.stands(App) {
		t.Fatalf("seen at its source: %+v", got)
	}
	if got := r.row("carol", q.ID); got.State != Read || got.Via != ViaSource {
		t.Fatalf("a quiet one seen at its source: %+v", got)
	}
	if n, _ := r.s.Resolve("carol", SenderTile, "apps/cal", []string{"needs:2", "done:2"}, Read); n != 0 {
		t.Fatal("seen twice changed a row")
	}
	if n, _ := r.s.Resolve("alice", SenderTile, "apps/cal", []string{"needs:1"}, Read); n != 0 {
		t.Fatal("resolve read touched a history row")
	}
}

// The bounds: past Live the oldest go to history (what waits last); a quiet
// row goes a week after it was read, or sent (no other does); history past its bound loses
// its oldest; history rows go after 30 days.
func TestBoundsAndPruning(t *testing.T) {
	r := newStore(t, func(o *Options) {
		o.Limits = Limits{Live: 3, History: 20, ReadTTL: 7 * 24 * time.Hour, HistoryTTL: 30 * 24 * time.Hour}
	})
	var all []string
	needs := r.add(Note{User: "alice", Title: "waits", Needs: true})
	for i := range 4 {
		r.c.add(time.Second)
		all = append(all, r.add(Note{User: "alice", Title: fmt.Sprint(i), Sender: SenderTile, Tile: fmt.Sprintf("apps/t%d", i)}).ID)
	}
	live := r.list("alice", Query{})
	if len(live) != 3 {
		t.Fatalf("live %d, want 3", len(live))
	}
	if !slices.ContainsFunc(live, func(x Row) bool { return x.ID == needs.ID }) {
		t.Fatal("the waiting row was dismissed before older ones")
	}
	for _, id := range all[:2] {
		if got := r.row("alice", id); got.State != Dismissed || got.Via != ViaLimit {
			t.Fatalf("oldest past the bound: %+v", got)
		}
	}
	// time ends what is quiet: a week after it was read, or sent when nobody
	// opened it; what stands stays, opened or not, and what waits
	_, _, _, _ = r.s.SetState("alice", Selector{All: true}, OpDismiss, ViaWeb)
	stands := r.add(Note{User: "alice", Title: "stands"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{stands.ID}}, OpRead, ViaWeb)
	read := r.add(Note{User: "alice", Title: "read", Level: Quiet, Tile: "apps/q1", Sender: SenderTile})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{read.ID}}, OpRead, ViaWeb)
	unread := r.add(Note{User: "alice", Title: "unread", Level: Quiet, Tile: "apps/q2", Sender: SenderTile})
	r.c.add(7*24*time.Hour - time.Second)
	if live = r.list("alice", Query{}); len(live) != 3 {
		t.Fatalf("within the week: %v", ids(live))
	}
	r.c.add(time.Second)
	live = r.list("alice", Query{})
	if len(live) != 1 || live[0].ID != stands.ID {
		t.Fatalf("after a week: %v", ids(live))
	}
	for _, id := range []string{read.ID, unread.ID} {
		if got := r.row("alice", id); got.State != Dismissed || got.Via != ViaAuto {
			t.Fatalf("auto dismissed: %+v", got)
		}
	}
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{stands.ID}}, OpDismiss, ViaWeb)
	// history past 20 loses its oldest down to 19 (95 %)
	for i := range 25 {
		res := r.add(Note{User: "alice", Title: fmt.Sprint("h", i), Sender: SenderTile, Tile: fmt.Sprintf("apps/h%d", i)})
		_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{res.ID}}, OpDismiss, ViaWeb)
	}
	hist := r.list("alice", Query{View: ViewHistory, Limit: 100})
	if len(hist) > 20 || len(hist) < 19 {
		t.Fatalf("history holds %d, want 19–20", len(hist))
	}
	if _, ok := r.s.Get("alice", all[0]); ok {
		t.Fatal("the oldest history row is still there")
	}
	// 30 days on, history is empty
	r.c.add(31 * 24 * time.Hour)
	if hist := r.list("alice", Query{View: ViewHistory}); len(hist) != 0 {
		t.Fatalf("history after 30 days: %d", len(hist))
	}
}

// An expired row goes to history by itself; restoring brings it back
// without its expiry.
func TestExpiry(t *testing.T) {
	r := newStore(t, nil)
	a := r.add(Note{User: "alice", Title: "meeting in 10 min", Expires: r.c.now().Add(10 * time.Minute)})
	if got := r.row("alice", a.ID); got.Expires == 0 {
		t.Fatal("no expires")
	}
	r.c.add(11 * time.Minute)
	if c := r.counts("alice"); c.Unread != 0 {
		t.Fatalf("expired row counted: %+v", c)
	}
	if got := r.row("alice", a.ID); got.State != Expired || got.Via != ViaAuto {
		t.Fatalf("expired: %+v", got)
	}
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{a.ID}}, OpRestore, ViaWeb)
	r.c.add(time.Hour)
	if got := r.row("alice", a.ID); got.State != Unread || got.Expires != 0 || !got.stands(Web) {
		t.Fatalf("restored: %+v", got)
	}
}

// One person's rows are theirs: another's list, counts, state changes and
// resolves never see them.
func TestPerPersonIsolation(t *testing.T) {
	r := newStore(t, nil)
	a := r.add(Note{User: "alice", Title: "for alice", Ref: "r1"})
	if items := r.list("bob", Query{View: ViewAll}); len(items) != 0 {
		t.Fatal("bob sees alice's rows")
	}
	if n, _, _, _ := r.s.SetState("bob", Selector{IDs: []string{a.ID}}, OpDismiss, ViaWeb); n != 0 {
		t.Fatal("bob dismissed alice's row")
	}
	if n, _, _, _ := r.s.SetState("bob", Selector{All: true}, OpRead, ViaWeb); n != 0 {
		t.Fatal("bob's all reached alice")
	}
	if n, _ := r.s.Resolve("bob", SenderTile, "apps/cal", []string{"r1"}, Resolved); n != 0 {
		t.Fatal("bob's resolve reached alice")
	}
	if _, ok := r.s.Get("bob", a.ID); ok {
		t.Fatal("bob got alice's row by id")
	}
	if got := r.row("alice", a.ID); got.State != Unread {
		t.Fatal("alice's row changed")
	}
}

// A deleted account's rows go (and its index entries); a new account with
// the same id never sees an earlier one's rows.
func TestAccountRemoval(t *testing.T) {
	created := map[string]int64{"alice": 100}
	r := newStore(t, func(o *Options) {
		o.Account = func(u string) (int64, bool) { c, ok := created[u]; return c, ok }
	})
	a := r.add(Note{User: "alice", Title: "x", Ref: "r"})
	if _, err := r.s.Add(Note{User: "mallory", Sender: SenderTile, Tile: "apps/cal", Title: "x"}); err != ErrNoAccount {
		t.Fatalf("unknown account: %v", err)
	}
	if err := r.s.ForgetUser("alice"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.s.Get("alice", a.ID); ok {
		t.Fatal("rows outlived the account")
	}
	if n, _ := r.s.ResolveAll(SenderTile, "apps/cal", []string{"r"}, Resolved); n != 0 {
		t.Fatal("the index outlived the account")
	}
	_ = r.s.viewDB(func(tx *bolt.Tx) error {
		if k, _ := tx.Bucket(bRefUsers).Cursor().First(); k != nil {
			t.Fatalf("refusers entry left: %q", k)
		}
		return nil
	})
	// an id given again: the earlier account's rows are not the new one's
	b := r.add(Note{User: "alice", Title: "old account's"})
	created["alice"] = 200
	if items := r.list("alice", Query{View: ViewAll}); len(items) != 0 {
		t.Fatalf("a new account sees an earlier one's rows: %v", ids(items))
	}
	if _, ok := r.s.Get("alice", b.ID); ok {
		t.Fatal("old row still there")
	}
}

// Opening the store reads nobody's rows: no work at boot proportional to
// people or rows.
func TestNoWorkAtOpen(t *testing.T) {
	r := newStore(t, func(o *Options) { o.Stands = func(string, Row) (bool, bool) { return true, true } })
	for p := range 40 {
		for i := range 15 {
			r.add(Note{User: fmt.Sprint("u", p), Title: fmt.Sprint(i), Needs: i%3 == 0, Sender: SenderXbin, Tile: "apps/x",
				Expires: r.c.now().Add(time.Minute)})
		}
	}
	r.s.Close()
	r.c.add(time.Hour) // everything expired: still nothing runs until a person is touched
	asked := map[string]int{}
	s, err := Open(Options{Dir: r.dir, Now: r.c.now, Stands: func(u string, _ Row) (bool, bool) { asked[u]++; return true, true }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n := s.decoded.Load(); n != 0 || len(asked) != 0 {
		t.Fatalf("open decoded %d rows, asked about %v", n, asked)
	}
	// touching one person reads theirs alone: a handful of passes over
	// their 15 rows, nothing of the 39 others' 585
	if _, err := s.Counts("u0"); err != nil {
		t.Fatal(err)
	}
	if n := s.decoded.Load(); n == 0 || n > 15*5 {
		t.Fatalf("one person's touch decoded %d rows", n)
	}
	if len(asked) != 1 || asked["u0"] == 0 {
		t.Fatalf("Stands asked about %v", asked)
	}
}

// An app's sweep: every change after the cursor, paged; a cursor older
// than deleted rows resets to the live rows.
func TestSince(t *testing.T) {
	r := newStore(t, func(o *Options) {
		o.Limits = Limits{Live: 300, History: 4, ReadTTL: time.Hour * 24 * 7, HistoryTTL: 30 * 24 * time.Hour}
	})
	a := r.add(Note{User: "alice", Title: "a"})
	sw, err := r.s.Since("alice", 0, 0)
	if err != nil || len(sw.Items) != 1 || sw.Items[0].ID != a.ID || sw.Reset {
		t.Fatalf("from 0: %+v %v", sw, err)
	}
	cur := sw.Seq
	b := r.add(Note{User: "alice", Title: "b"})
	_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{a.ID}}, OpRead, ViaWeb)
	sw, _ = r.s.Since("alice", cur, 0)
	if got := ids(sw.Items); len(got) != 2 || got[0] != b.ID || got[1] != a.ID || sw.Items[1].Opened == 0 {
		t.Fatalf("since %d: %+v", cur, sw)
	}
	// paging
	sw1, _ := r.s.Since("alice", cur, 1)
	if !sw1.More || len(sw1.Items) != 1 {
		t.Fatalf("page 1: %+v", sw1)
	}
	sw2, _ := r.s.Since("alice", sw1.Seq, 1)
	if sw2.More || len(sw2.Items) != 1 || sw2.Items[0].ID != a.ID {
		t.Fatalf("page 2: %+v", sw2)
	}
	// rows deleted from history after the cursor: reset
	old := sw2.Seq
	for i := range 8 {
		res := r.add(Note{User: "alice", Title: fmt.Sprint(i), Tile: fmt.Sprint("apps/t", i), Sender: SenderTile})
		_, _, _, _ = r.s.SetState("alice", Selector{IDs: []string{res.ID}}, OpDismiss, ViaWeb)
	}
	sw, _ = r.s.Since("alice", old, 0)
	if !sw.Reset || len(sw.Items) != 2 {
		t.Fatalf("reset: %+v", sw)
	}
}

// The event reaches the person's own connections alone.
func TestEventAudience(t *testing.T) {
	r := newStore(t, nil)
	type sub struct {
		name string
		p    auth.Principal
		want bool
		ch   <-chan events.Event
	}
	subs := []*sub{
		{name: "alice's browser", p: auth.Principal{UserID: "alice", Via: "session"}, want: true},
		{name: "alice's phone", p: auth.Principal{UserID: "alice", Via: "device", DeviceID: "ph"}, want: true},
		{name: "bob", p: auth.Principal{UserID: "bob", Via: "session"}},
		{name: "an admin", p: auth.Principal{UserID: "root-admin", Via: "session", Role: "admin"}},
		{name: "the root token", p: auth.Principal{Owner: true, Via: "bearer"}},
		{name: "a tile's frame for alice", p: auth.Principal{UserID: "alice", Component: "apps/cal", Via: "frame"}},
		{name: "an admin viewing as alice", p: auth.Principal{UserID: "alice", Impersonator: "owner", Via: "session"}},
		{name: "alice's workspace agent", p: auth.Principal{UserID: "alice", Agent: "xbin/agent", Via: "delegate"}},
	}
	for _, s := range subs {
		p := s.p
		ch, cancel := r.hub.Subscribe(func(e events.Event) bool {
			v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool })
			return ok && v.VisibleTo(p)
		})
		defer cancel()
		s.ch = ch
	}
	res := r.add(Note{User: "alice", Title: "x"})
	for _, s := range subs {
		select {
		case e := <-s.ch:
			if !s.want {
				t.Errorf("%s got %+v", s.name, e)
				continue
			}
			ev := e.Data.(Event)
			if e.Type != EventType || ev.Op != opAdd || len(ev.IDs) != 1 || ev.IDs[0] != res.ID || ev.Counts.Unread != 1 || ev.Seq == 0 {
				t.Errorf("%s: %+v", s.name, ev)
			}
		case <-time.After(50 * time.Millisecond):
			if s.want {
				t.Errorf("%s got nothing", s.name)
			}
		}
	}
	// the root token's own rows reach it
	ch, cancel := r.hub.Subscribe(func(e events.Event) bool {
		v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool })
		return ok && v.VisibleTo(auth.Principal{Owner: true, Via: "bearer"})
	})
	defer cancel()
	r.add(Note{User: OwnerUser, Title: "for the owner"})
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("the root token's event")
	}
}

// Stands: xbind's own waiting rows that no longer wait (a restart, a lost
// event) are resolved on the person's next read, at most every interval.
func TestStandsPass(t *testing.T) {
	asks := 0
	waiting := map[string]bool{"agent:s1:perm:1": true}
	r := newStore(t, func(o *Options) {
		o.Stands = func(user string, row Row) (bool, bool) {
			asks++
			return waiting[row.Ref], true
		}
	})
	a := r.add(Note{User: "alice", Title: "approve?", Ref: "agent:s1:perm:1", Needs: true, Sender: SenderXbin, Tile: "apps/x"})
	b := r.add(Note{User: "alice", Title: "question", Ref: "agent:s1:q:2", Needs: true, Sender: SenderXbin, Tile: "apps/x"})
	tile := r.add(Note{User: "alice", Title: "a tile's", Ref: "needs:1", Needs: true})
	c := r.counts("alice")
	if c.Needs != 2 || asks != 2 {
		t.Fatalf("after the pass: %+v, %d asks", c, asks)
	}
	if got := r.row("alice", b.ID); got.State != Resolved {
		t.Fatalf("gone question: %+v", got)
	}
	if got := r.row("alice", a.ID); got.State != Unread {
		t.Fatal("a standing request was resolved")
	}
	if got := r.row("alice", tile.ID); got.State != Unread {
		t.Fatal("a tile's row was asked about")
	}
	delete(waiting, "agent:s1:perm:1")
	r.counts("alice")
	if asks != 2 {
		t.Fatal("asked again within the interval")
	}
	r.c.add(31 * time.Second)
	if c := r.counts("alice"); c.Needs != 1 {
		t.Fatalf("after the interval: %+v", c)
	}
}

func TestIDsSortAndValidate(t *testing.T) {
	r := newStore(t, nil)
	prev := ""
	for range 1000 {
		id := r.s.newID()
		if !validID(id) || id <= prev {
			t.Fatalf("id %q after %q", id, prev)
		}
		prev = id
	}
	for _, bad := range []string{"", "n_", "x_00000000000000000000", "n_0000000000000000000w", strings.Repeat("a", 22)} {
		if validID(bad) {
			t.Errorf("valid %q", bad)
		}
	}
}

// A boot changes nothing on disk: no file until the first write, and an
// existing file is opened, read and closed without a byte written.
func TestOpenWritesNothing(t *testing.T) {
	r := newStore(t, nil)
	path := filepath.Join(r.dir, "inbox.db")
	if _, err := r.s.Counts("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.List("alice", Query{View: ViewAll}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Since("alice", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.s.ForgetUser("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("reads made the file: %v", err)
	}
	r.add(Note{User: "alice", Title: "x", Ref: "r"})
	r.s.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(Options{Dir: r.dir, Now: r.c.now})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.List("alice", Query{View: ViewAll}); err != nil {
			t.Fatal(err)
		}
		_, _ = s.Counts("bob")
		s.Close()
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("opening and reading the store rewrote it")
	}
	// a file of a newer schema is refused, and left as it is
	s, _ := Open(Options{Dir: r.dir, Now: r.c.now})
	_ = s.updateDB(func(tx *bolt.Tx) error { return tx.Bucket(bMeta).Put(kSchema, []byte("9")) })
	s.Close()
	newer, _ := os.ReadFile(path)
	if _, err := Open(Options{Dir: r.dir}); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("a newer schema: %v", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, newer) {
		t.Fatal("a newer schema's file was written")
	}
}
