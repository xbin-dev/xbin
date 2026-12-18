package obs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/prefsfile"
	"github.com/xbin-dev/xbin/internal/screenlayout"
)

var alice = auth.Principal{UserID: "alice", Via: "session"}

const (
	scrBefore = `{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384}],"arrange":{"tiling":{"leaf":"a"}}}`
	scrAfter  = `{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384},{"path":"b","x":576,"y":0,"w":576,"h":384}],"arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"a"},"b":{"leaf":"b"}}}}`
	scrOther  = `{"id":"o","name":"Other","tiles":[]}`
)

func layoutOf(screens ...string) string {
	return `{"screens":[` + strings.Join(screens, ",") + `],"active":"s","tabOrder":[],"recent":[]}`
}

func compact(s string) string {
	var b bytes.Buffer
	_ = json.Compact(&b, []byte(s))
	return b.String()
}

// stored is the person's layout as the bucket holds it.
func stored(t *testing.T, o *Plane, user string) string {
	t.Helper()
	m, err := prefsfile.Read(prefsfile.Path(o.Root, user, prefsfile.Root))
	if err != nil {
		t.Fatal(err)
	}
	return string(m[LayoutPref])
}

func screenIn(t *testing.T, layout, id string) string {
	t.Helper()
	l, err := screenlayout.ParseLayout(json.RawMessage(layout))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := l.Screen(id)
	if !ok {
		return ""
	}
	return string(mustJSON(s))
}

// applyLine is what the broker's ApplyOwnScreen does: one screen changed
// (before "" : made) under the lock.
func applyLine(t *testing.T, o *Plane, user, before, after string) {
	t.Helper()
	err := o.UpdateOwnLayout(user, func(cur json.RawMessage) (json.RawMessage, LayoutChange, error) {
		l, err := screenlayout.ParseLayout(cur)
		if err != nil {
			return nil, LayoutChange{}, err
		}
		s, _ := screenlayout.ParseScreen(json.RawMessage(after))
		ch := LayoutChange{Screen: s.ID(), After: json.RawMessage(after)}
		if before != "" {
			ch.Before = json.RawMessage(before)
		}
		return mustJSON(l.Put(s)), ch, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func mendPlane(t *testing.T) (*Plane, *clock) {
	o := testPlane(t)
	c := &clock{time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	o.mends().now = c.now
	return o, c
}

// The stale-save rule (D363), one rule a row: who wrote, what the body
// holds, when.
func TestLayoutStaleSaveRules(t *testing.T) {
	type put struct {
		writer, body string
		after        time.Duration // since the line was applied
	}
	for _, c := range []struct {
		name    string
		before  string // "" the line made the screen
		puts    []put  // earlier saves, then the one judged
		want    string // the screen "s" stored after the last put ("" absent)
		mended  bool   // the last put's body was changed
		openNew bool   // the last stored layout keeps a tile only the body had
	}{
		{name: "1 no writer id: the app's body stands", before: scrBefore,
			puts: []put{{"", layoutOf(scrBefore, scrOther), 0}}, want: scrBefore},
		{name: "1 a writer that has seen it", before: scrBefore,
			puts: []put{{"tab1", layoutOf(`{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384},{"path":"b","x":0,"y":0,"w":9,"h":9}]}`), 0},
				{"tab1", layoutOf(scrBefore), time.Minute}}, want: scrBefore},
		{name: "1 no writer id, the screen closed: forgotten", before: scrBefore,
			puts: []put{{"", layoutOf(scrOther), 0}, {"tab1", layoutOf(scrBefore), 0}}, want: scrBefore},
		{name: "2 exactly what was before: stale", before: scrBefore,
			puts: []put{{"tab1", layoutOf(scrOther, scrBefore), 5 * time.Hour}}, want: scrAfter, mended: true},
		{name: "2 before, keys in another order", before: scrBefore,
			puts: []put{{"tab1", layoutOf(`{"tiles":[{"h":384,"w":576,"y":0,"x":0,"path":"a"}],"arrange":{"tiling":{"leaf":"a"}},"mode":"tiled","name":"Home","id":"s"}`), 0}}, want: scrAfter, mended: true},
		{name: "3 the result's mode and tiles: seen, stands", before: scrBefore,
			puts: []put{{"tab1", layoutOf(`{"id":"s","name":"Renamed","mode":"tiled","tiles":[{"path":"a"},{"path":"b"}]}`), 0}},
			want: `{"id":"s","name":"Renamed","mode":"tiled","tiles":[{"path":"a"},{"path":"b"}]}`},
		{name: "4 the line made it, the body lacks it: added", before: "",
			puts: []put{{"tab1", layoutOf(scrOther), time.Hour}}, want: scrAfter, mended: true},
		{name: "4 the line changed it, the body lacks it: closed, forgotten", before: scrBefore,
			puts: []put{{"tab1", layoutOf(scrOther), 0}, {"tab2", layoutOf(scrBefore), 0}}, want: scrBefore},
		{name: "5 differs from both, on its way: the result, and the tile it opened", before: scrBefore,
			puts:   []put{{"tab1", layoutOf(`{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384},{"path":"c","x":0,"y":384,"w":576,"h":384}],"arrange":{"tiling":{"split":"col","ratio":0.5,"a":{"leaf":"a"},"b":{"leaf":"c"}}}}`), 20 * time.Second}},
			mended: true, openNew: true},
		{name: "5 differs from both, later: the person's edit stands", before: scrBefore,
			puts: []put{{"tab1", layoutOf(`{"id":"s","name":"Home","mode":"doc","tiles":[{"path":"a"}]}`), 31 * time.Second},
				{"tab1", layoutOf(scrBefore), time.Minute}}, want: scrBefore},
		{name: "expired after a day", before: scrBefore,
			puts: []put{{"tab1", layoutOf(scrBefore), 24*time.Hour + time.Second}}, want: scrBefore},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, clk := mendPlane(t)
			start := layoutOf(scrOther)
			if c.before != "" {
				start = layoutOf(c.before, scrOther)
			}
			if code := prefsReq(t, o, alice, "PUT", LayoutPref, start, ""); code != 200 {
				t.Fatal(code)
			}
			applyLine(t, o, "alice", c.before, scrAfter)
			t0 := clk.t
			ch, cancel := o.Hub.Subscribe(func(e events.Event) bool { return e.Type == "prefs" })
			defer cancel()
			for i, p := range c.puts {
				clk.t = t0.Add(p.after)
				if code := prefsReq(t, o, alice, "PUT", LayoutPref, p.body, p.writer); code != 200 {
					t.Fatalf("put %d: %d", i, code)
				}
				e := <-ch
				last := i == len(c.puts)-1
				w := e.Data.(prefsChange).Writer
				if last && c.mended != (w == "") && p.writer != "" {
					t.Errorf("event writer %q, mended %v", w, c.mended)
				}
				// (the bucket file is written indented, the value as it was: compacted, the same bytes)
				if last && !c.mended && compact(stored(t, o, "alice")) != compact(p.body) {
					t.Errorf("a body xbind did not change is stored as sent:\n%s\n%s", compact(stored(t, o, "alice")), compact(p.body))
				}
			}
			got := screenIn(t, stored(t, o, "alice"), "s")
			switch {
			case c.openNew:
				if !strings.Contains(got, `"path":"b"`) || !strings.Contains(got, `"path":"c"`) || !strings.Contains(got, `"leaf":"c"`) {
					t.Errorf("the result with the opened tile: %s", got)
				}
			case !screenlayout.Equal(json.RawMessage(got), json.RawMessage(c.want)):
				t.Errorf("screen s:\n got %s\nwant %s", got, c.want)
			}
			if strings.Contains(c.puts[len(c.puts)-1].body, `"id":"o"`) && screenIn(t, stored(t, o, "alice"), "o") == "" {
				t.Error("another screen of the body was lost")
			}
		})
	}
}

// Only the key layout of the person's own bucket is ever looked at — not
// another key, not a tile's bucket, not another person's — and nothing is
// looked at once they have no entries.
func TestLayoutMendTouchesNothingElse(t *testing.T) {
	o, _ := mendPlane(t)
	prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "")
	applyLine(t, o, "alice", scrBefore, scrAfter)
	stale := layoutOf(scrBefore, scrOther)
	bob := auth.Principal{UserID: "bob", Via: "session"}
	inTile := auth.Principal{UserID: "alice", Component: "apps/calendar", Via: "frame"}
	for _, c := range []struct {
		name string
		p    auth.Principal
		key  string
		file string
	}{
		{"another key", alice, "notLayout", prefsfile.Path(o.Root, "alice", prefsfile.Root)},
		{"another person", bob, LayoutPref, prefsfile.Path(o.Root, "bob", prefsfile.Root)},
		{"a tile's bucket", inTile, LayoutPref, prefsfile.Path(o.Root, "alice", "apps/calendar")},
	} {
		if code := prefsReq(t, o, c.p, "PUT", c.key, stale, "tab1"); code != 200 {
			t.Fatalf("%s: %d", c.name, code)
		}
		m, err := prefsfile.Read(c.file)
		if err != nil {
			t.Fatal(err)
		}
		if compact(string(m[c.key])) != compact(stale) {
			t.Errorf("%s: changed: %s", c.name, m[c.key])
		}
	}
	// alice's entry is still there: her own stale save is mended
	prefsReq(t, o, alice, "PUT", LayoutPref, stale, "tab1")
	if !screenlayout.Equal(json.RawMessage(screenIn(t, stored(t, o, "alice"), "s")), json.RawMessage(scrAfter)) {
		t.Error("alice's own stale save")
	}
	// bob has no entries: none is made by his writes
	o.mend.mu.Lock()
	_, has := o.mend.by["bob"]
	o.mend.mu.Unlock()
	if has {
		t.Error("bob has entries")
	}
}

// The entries are bounded: at most mendPerPerson a person, the oldest
// going first, and a day each, whoever's.
func TestLayoutMendBound(t *testing.T) {
	o, clk := mendPlane(t)
	prefsReq(t, o, auth.Principal{UserID: "carol", Via: "session"}, "PUT", LayoutPref, layoutOf(scrBefore), "")
	applyLine(t, o, "carol", scrBefore, scrAfter)
	for i := 0; i < 40; i++ {
		s := fmt.Sprintf(`{"id":"n%d","name":"N","tiles":[]}`, i)
		applyLine(t, o, "alice", "", s)
	}
	o.mend.mu.Lock()
	n, first := len(o.mend.by["alice"]), o.mend.by["alice"][0].Screen
	o.mend.mu.Unlock()
	if n != mendPerPerson || first != "n8" {
		t.Fatalf("%d entries, first %s", n, first)
	}
	clk.t = clk.t.Add(mendTTL + time.Minute)
	applyLine(t, o, "alice", "", `{"id":"late","name":"L","tiles":[]}`)
	o.mend.mu.Lock()
	n, _, carol := len(o.mend.by["alice"]), 0, len(o.mend.by["carol"])
	o.mend.mu.Unlock()
	if n != 1 || carol != 0 {
		t.Fatalf("after a day: alice %d, carol %d", n, carol)
	}
}

// UpdateOwnLayout writes the person's own bucket, publishes the event with
// no writer id to them alone, and writes nothing when fn refuses.
func TestUpdateOwnLayout(t *testing.T) {
	o, _ := mendPlane(t)
	prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "")
	ch, cancel := o.Hub.Subscribe(func(e events.Event) bool {
		v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool })
		return e.Type == "prefs" && ok && v.VisibleTo(alice)
	})
	defer cancel()
	bobCh, cancelBob := o.Hub.Subscribe(func(e events.Event) bool {
		v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool })
		return e.Type == "prefs" && ok && v.VisibleTo(auth.Principal{UserID: "bob", Via: "session"})
	})
	defer cancelBob()
	applyLine(t, o, "alice", scrBefore, scrAfter)
	if bts, _ := json.Marshal(<-ch); string(bts) != `{"type":"prefs","component":"root","data":{"key":"layout"}}` {
		t.Errorf("event %s", bts)
	}
	select {
	case e := <-bobCh:
		t.Errorf("bob saw %v", e)
	case <-time.After(30 * time.Millisecond):
	}
	before := stored(t, o, "alice")
	err := o.UpdateOwnLayout("alice", func(json.RawMessage) (json.RawMessage, LayoutChange, error) {
		return json.RawMessage(`{"screens":[]}`), LayoutChange{}, fmt.Errorf("stale")
	})
	if err == nil || stored(t, o, "alice") != before {
		t.Errorf("a refusal wrote: %v", err)
	}
	if o.UpdateOwnLayout("", nil) == nil {
		t.Error("a layout with no person")
	}
}

// A line applied while a stale tab saves, in either order: the line's
// result is what stays (the entry is remembered under the bucket's lock,
// with the write).
func TestLayoutLineRacesStaleSave(t *testing.T) {
	for i := 0; i < 50; i++ {
		o, _ := mendPlane(t)
		prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "")
		done := make(chan struct{})
		go func() {
			defer close(done)
			for k := 0; k < 5; k++ {
				prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "tab1")
			}
		}()
		applyLine(t, o, "alice", scrBefore, scrAfter)
		<-done
		if got := screenIn(t, stored(t, o, "alice"), "s"); !screenlayout.Equal(json.RawMessage(got), json.RawMessage(scrAfter)) {
			t.Fatalf("round %d: a stale save undid the line: %s", i, got)
		}
	}
}
