package inbox

import (
	"slices"
	"testing"
	"time"
)

var decide = List{Tile: "apps/cal", Name: "decide", Of: "t1"}

// tell is a new entry of l for user, as the push plane adds one.
func (r *rig) tell(l List, user, key, title string) Result {
	r.t.Helper()
	return r.add(Note{User: user, Title: title, Level: Important, Needs: true, Ref: l.Ref(key), List: &l, ListKey: key})
}

func (r *rig) onList(l List, user string) (out []string) {
	r.t.Helper()
	marks, err := r.s.ListOf(l, user)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, m := range marks {
		s := m.User + " " + m.Key
		if !m.Known {
			s += " unknown"
		}
		out = append(out, s)
	}
	return out
}

// Who was told is known for as long as the thing waits: past the day the row
// they put away is deleted, and by nobody who only shares a prefix with
// them or with the list. What is done is forgotten, whether its row is there
// or not.
func TestListOutlivesItsRows(t *testing.T) {
	r := newStore(t, nil)
	longer := List{Tile: "apps/cal", Name: "decide-2", Of: "t1"}
	own := List{Tile: "apps/cal", Name: "decide", Of: "t1", Own: true}
	id := r.tell(decide, "al", "k", "Decide").ID
	r.tell(decide, "alice", "k", "Decide")
	r.tell(longer, "al", "other", "x")
	r.tell(own, "al", "mine", "x")
	if got := r.onList(decide, ""); !slices.Equal(got, []string{"al k", "alice k"}) {
		t.Fatal(got)
	}
	if got := r.onList(decide, "al"); !slices.Equal(got, []string{"al k"}) {
		t.Fatal(got)
	}
	r.state("al", OpDismiss, ViaWeb, id)
	r.c.add(31 * 24 * time.Hour)
	if n := len(r.list("al", Query{View: ViewAll})); n != 2 {
		t.Fatalf("%d rows a month later, want the two that stand", n)
	}
	if got := r.onList(decide, "al"); !slices.Equal(got, []string{"al k"}) {
		t.Fatalf("its row gone: %v", got)
	}
	x := Listed{User: "al", Key: "k", Title: "Decide now"}
	if err := r.s.Relist(decide, "al", []Listed{x}, nil); err != nil {
		t.Fatal(err)
	}
	if marks, _ := r.s.ListOf(decide, "al"); len(marks) != 1 || !marks[0].Same(x) || marks[0].Same(Listed{Title: "Decide"}) {
		t.Fatalf("changed without a row: %+v", marks)
	}
	if err := r.s.Relist(decide, "al", nil, []string{"k"}); err != nil {
		t.Fatal(err)
	}
	if got := r.onList(decide, ""); !slices.Equal(got, []string{"alice k"}) {
		t.Fatalf("after its end: %v", got)
	}
	for own, want := range map[bool][]string{false: {"decide", "decide-2"}, true: {"decide"}} {
		if got, err := r.s.Lists("apps/cal", own, 5); err != nil || !slices.Equal(got, want) {
			t.Fatalf("lists (own %v): %v %v", own, got, err)
		}
	}
	if got, _ := r.s.Lists("apps/cal", false, 1); len(got) != 1 {
		t.Fatalf("at most one: %v", got)
	}
}

// Another account with a person's id was told nothing, and neither did
// another tile at the path tell anyone; an account that is gone keeps no list
// from ending.
func TestListOfAnotherAccount(t *testing.T) {
	created, there := int64(100), true
	r := newStore(t, func(o *Options) { o.Account = func(string) (int64, bool) { return created, there } })
	r.tell(decide, "al", "k", "Decide")
	if got := r.onList(decide, ""); !slices.Equal(got, []string{"al k"}) {
		t.Fatal(got)
	}
	other := decide
	other.Of = "t2"
	if got := r.onList(other, ""); !slices.Equal(got, []string{"al k unknown"}) {
		t.Fatalf("another tile: %v", got)
	}
	created = 200
	if got := r.onList(decide, ""); !slices.Equal(got, []string{"al k unknown"}) {
		t.Fatalf("another account: %v", got)
	}
	there = false
	if err := r.s.Relist(decide, "al", nil, []string{"k"}); err != nil {
		t.Fatal(err)
	}
	if got := r.onList(decide, ""); len(got) != 0 {
		t.Fatalf("no account: %v", got)
	}
}

// What its person put away and is then done says so in history, once; a
// quiet one stays as they left it.
func TestDoneAfterPutAway(t *testing.T) {
	r := newStore(t, nil)
	id := r.add(Note{User: "al", Title: "a", Ref: "a"}).ID
	quiet := r.add(Note{User: "al", Title: "q", Ref: "q", Level: Quiet}).ID
	r.state("al", OpDismiss, ViaWeb, id, quiet)
	r.c.add(time.Hour)
	for _, want := range []int{1, 0} {
		if n, err := r.s.ResolveAll(SenderTile, "apps/cal", []string{"a", "q"}, Resolved); err != nil || n != want {
			t.Fatalf("resolved %d, want %d: %v", n, want, err)
		}
	}
	if x := r.row("al", id); x.State != Resolved || x.Via != ViaSource || x.At != r.c.now().Unix() {
		t.Fatalf("%+v", x)
	}
	if x := r.row("al", quiet); x.State != Dismissed {
		t.Fatalf("the quiet one: %+v", x)
	}
}
