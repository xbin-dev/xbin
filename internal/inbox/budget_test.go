package inbox

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Over a source's budget nothing is lost: the row goes a level lower,
// limited, saying why with the numbers; the sender is told its own
// budget's word.
func TestBudgetsLowerNotLose(t *testing.T) {
	r := newStore(t, nil)
	// normal: 10 at once (30 an hour)
	for i := range 10 {
		if res := r.add(Note{User: "alice", Title: fmt.Sprint(i)}); res.Level != Normal || res.ToldLimited {
			t.Fatalf("normal %d: %+v", i, res)
		}
	}
	res := r.add(Note{User: "alice", Title: "eleventh"})
	row := r.row("alice", res.ID)
	if res.Level != Quiet || res.Told != Quiet || !res.ToldLimited || !row.Limited || row.Asked != Normal ||
		!strings.Contains(row.Why, "30 an hour") || !res.Push {
		t.Fatalf("over normal: %+v %+v", res, row)
	}
	// another source has its own budget
	if res := r.add(Note{User: "alice", Title: "x", Sender: SenderTile, Tile: "apps/other"}); res.Level != Normal {
		t.Fatalf("another source: %+v", res)
	}
	// and another person
	if res := r.add(Note{User: "bob", Title: "x"}); res.Level != Normal {
		t.Fatalf("another person: %+v", res)
	}
	// two minutes refill one (30/h)
	r.c.add(2 * time.Minute)
	if res := r.add(Note{User: "alice", Title: "later"}); res.Level != Normal {
		t.Fatalf("refilled: %+v", res)
	}
}

// Important: 6 an hour per source, then normal; a source that keeps going
// past it is held to normal for a day.
func TestImportantBudget(t *testing.T) {
	r := newStore(t, nil)
	for i := range 6 {
		if res := r.add(Note{User: "alice", Title: fmt.Sprint(i), Level: Important}); res.Level != Important {
			t.Fatalf("important %d: %+v", i, res)
		}
	}
	res := r.add(Note{User: "alice", Title: "7", Level: Important})
	row := r.row("alice", res.ID)
	if res.Level != Normal || res.Told != Normal || !res.ToldLimited || row.Asked != Important || !strings.Contains(row.Why, "6 an hour") {
		t.Fatalf("7th important: %+v %+v", res, row)
	}
	if c := r.counts("alice"); c.Important != 6 || c.Unread != 7 {
		t.Fatalf("counts: %+v", c)
	}
	// two more refusals: held to normal for a day, even once refilled
	r.add(Note{User: "alice", Title: "8", Level: Important})
	r.add(Note{User: "alice", Title: "9", Level: Important})
	r.c.add(3 * time.Hour)
	res = r.add(Note{User: "alice", Title: "later", Level: Important})
	if row := r.row("alice", res.ID); res.Level != Normal || !strings.Contains(row.Why, "until") {
		t.Fatalf("held to normal: %+v %+v", res, row)
	}
	r.c.add(22 * time.Hour)
	if res := r.add(Note{User: "alice", Title: "next day", Level: Important}); res.Level != Important {
		t.Fatalf("after the day: %+v", res)
	}
}

// All sources together: 40 important a day for one person. Past it the
// row is normal and limited, but the sender is told important and not
// limited — it learns nothing of what others sent.
func TestPersonWideImportant(t *testing.T) {
	r := newStore(t, nil)
	for i := range 40 {
		tile := fmt.Sprint("apps/t", i/5)
		if res := r.add(Note{User: "alice", Title: fmt.Sprint(i), Level: Important, Sender: SenderTile, Tile: tile}); res.Level != Important {
			t.Fatalf("important %d: %+v", i, res)
		}
	}
	res := r.add(Note{User: "alice", Title: "41st", Level: Important, Sender: SenderTile, Tile: "apps/fresh"})
	row := r.row("alice", res.ID)
	if res.Level != Normal || res.Told != Important || res.ToldLimited || !row.Limited || !strings.Contains(row.Why, "all sources") {
		t.Fatalf("person-wide: %+v %+v", res, row)
	}
}

// Past the quiet budget a source's rows of the hour collapse into one
// "N more" row.
func TestQuietOverflowCollapses(t *testing.T) {
	r := newStore(t, func(o *Options) {
		o.Budgets = DefaultBudgets
		o.Budgets.Quiet = Rate{Per: 3, Window: time.Hour, Burst: 3}
	})
	for i := range 3 {
		r.add(Note{User: "alice", Title: fmt.Sprint(i), Level: Quiet})
	}
	a := r.add(Note{User: "alice", Title: "fourth", Level: Quiet})
	b := r.add(Note{User: "alice", Title: "fifth", Level: Quiet})
	if a.ID != b.ID || !b.ToldLimited || b.Level != Quiet {
		t.Fatalf("overflow: %+v %+v", a, b)
	}
	row := r.row("alice", b.ID)
	if row.Count != 2 || row.Title != "2 more from apps/cal" || row.Body != "The latest: fifth" || !row.Limited {
		t.Fatalf("summary row: %+v", row)
	}
	if c := r.counts("alice"); c.Unread != 0 {
		t.Fatalf("quiet rows counted: %+v", c)
	}
	r.c.add(time.Hour)
	c := r.add(Note{User: "alice", Title: "next hour", Level: Quiet})
	if c.ID == b.ID {
		t.Fatal("the next hour's overflow joined the last hour's row")
	}
}

// A quiet row the sender asked for is never pushed; normal and important
// rows push as before.
func TestPushDecision(t *testing.T) {
	r := newStore(t, nil)
	for lvl, want := range map[Level]bool{Quiet: false, Normal: true, Important: true, "": true} {
		if res := r.add(Note{User: "alice", Title: string(lvl), Level: lvl}); res.Push != want {
			t.Errorf("%q: push %v", lvl, res.Push)
		}
	}
}

// The budgets under concurrent senders: every send is stored, none twice.
func TestConcurrentAdds(t *testing.T) {
	r := newStore(t, nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]int{}
	for w := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 40 {
				user := fmt.Sprint("u", (w+i)%3)
				res, err := r.s.Add(Note{User: user, Sender: SenderTile, Tile: fmt.Sprint("apps/t", w), Kind: "tile", Title: fmt.Sprint(w, i),
					Ref: fmt.Sprint("ref", i%5)})
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				seen[user+res.ID]++
				mu.Unlock()
				if i%7 == 0 {
					_, _, _, _ = r.s.SetState(user, Selector{All: true}, OpRead, ViaWeb)
				}
				if i%11 == 0 {
					_, _ = r.s.Resolve(user, SenderTile, fmt.Sprint("apps/t", w), []string{fmt.Sprint("ref", i%5)}, Resolved)
				}
				if _, err := r.s.List(user, Query{View: ViewAll}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	total := 0
	for _, u := range []string{"u0", "u1", "u2"} {
		items := r.list(u, Query{View: ViewAll, Limit: MaxLimit})
		for _, it := range items {
			total += it.Count
		}
		sw, err := r.s.Since(u, 0, 1000)
		if err != nil || len(sw.Items) != len(items) {
			t.Fatalf("%s: since has %d of %d rows (%v)", u, len(sw.Items), len(items), err)
		}
	}
	// 8 senders × 5 refs × their people, collapsing: each send counted once
	if total != 8*40 {
		t.Fatalf("counted %d sends, want %d", total, 8*40)
	}
}
