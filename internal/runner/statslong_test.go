package runner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sbx"
)

// manualTicker is the long series' clock in a test: ticks are sent by hand,
// with the time each one says, and the loop's stop is recorded.
type manualTicker struct {
	c       chan time.Time
	asked   time.Duration
	stopped bool
}

func (m *manualTicker) tick(d time.Duration) (<-chan time.Time, func()) {
	m.asked = d
	return m.c, func() { m.stopped = true }
}

// waitPoints is how a test waits for the loop to have taken its ticks: on
// the condition, never a sleep of its own.
func waitPoints(t *testing.T, r *Runner, n int) *ActiveLong {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if l := r.activeLong(true); l != nil && l.Points >= n {
			return l
		}
		if time.Now().After(deadline) {
			t.Fatalf("the long series never held %d points (%+v)", n, r.activeLong(false))
		}
		time.Sleep(time.Millisecond) // polling the condition, not waiting for time
	}
}

// The day-long series (D323): a point at the start, then one per tick of
// its minute clock, the counts the registry's own; a day held, the oldest
// giving way; stopped with xbind, idempotent; the summary always, the points
// only when asked.
func TestActiveHistoryCadenceAndRetention(t *testing.T) {
	reg := sbx.New()
	r := &Runner{Sandboxes: reg}
	if r.activeLong(false) != nil {
		t.Fatal("a long series before it started")
	}
	m := &manualTicker{c: make(chan time.Time)}
	r.long.tick = m.tick
	reg.Add(sbx.Entry{ID: "b1", Kind: sbx.Backend, Tile: "apps/a"})
	r.StartActiveHistory()
	r.StartActiveHistory() // a second start does nothing
	if m.asked != time.Minute {
		t.Fatalf("the clock ticks every %v, want a minute", m.asked)
	}
	l := waitPoints(t, r, 1)
	if l.Points != 1 || l.Series[0].Apps != 1 || l.IntervalSec != 60 || l.Since == 0 || l.Since != l.Series[0].T {
		t.Fatalf("started: a point at the start, since then (%+v)", l)
	}
	since := l.Since
	t0 := time.UnixMilli(since)
	reg.Add(sbx.Entry{ID: "t1", Kind: sbx.Terminal, Tile: "apps/a"})
	for i := 1; i <= 3; i++ {
		m.c <- t0.Add(time.Duration(i) * time.Minute)
	}
	l = waitPoints(t, r, 4)
	if l.Points != 4 || l.Series[3].Terminals != 1 || l.Series[3].T != t0.Add(3*time.Minute).UnixMilli() || l.Since != since {
		t.Fatalf("three ticks: %+v", l)
	}
	// a day and more: 1440 kept, the oldest gone, in order
	for i := 4; i <= longHistory+100; i++ {
		m.c <- t0.Add(time.Duration(i) * time.Minute)
	}
	lastT := t0.Add(time.Duration(longHistory+100) * time.Minute).UnixMilli()
	for l = waitPoints(t, r, longHistory); l.Series[len(l.Series)-1].T != lastT; l = waitPoints(t, r, longHistory) {
		time.Sleep(time.Millisecond) // the last tick's point lands: polling the condition
	}
	if l.Points != longHistory || len(l.Series) != longHistory {
		t.Fatalf("held %d points, want %d", l.Points, longHistory)
	}
	if first := l.Series[0].T; first != t0.Add(101*time.Minute).UnixMilli() {
		t.Fatalf("the oldest point after the wrap is %v, want the 101st minute's", time.UnixMilli(first).Sub(t0))
	}
	for i := 1; i < len(l.Series); i++ {
		if l.Series[i].T-l.Series[i-1].T != time.Minute.Milliseconds() {
			t.Fatalf("points %d and %d are not a minute apart", i-1, i)
		}
	}
	if l.Since != since {
		t.Fatal("since moved with the wrap: it is when the series started")
	}
	// the summary rides every answer; the points only when asked
	if s := r.activeLong(false); s.Series != nil || s.Points != longHistory {
		t.Fatalf("summary: %+v", s)
	}
	r.stats.once.Do(func() {})
	if a := r.ActiveSandboxes(false); a.Long == nil || a.Long.Series != nil {
		t.Fatalf("active without long=1: %+v", a.Long)
	}
	if a := r.ActiveSandboxes(true); a.Long == nil || len(a.Long.Series) != longHistory {
		t.Fatal("active with long=1 carries the points")
	}
	b, _ := json.Marshal(r.ActiveSandboxes(false))
	var w struct {
		Long map[string]any `json:"long"`
	}
	if err := json.Unmarshal(b, &w); err != nil || w.Long["intervalSec"] != 60.0 || w.Long["points"] != float64(longHistory) || w.Long["series"] != nil {
		t.Fatalf("wire: %s", b)
	}
	// stopped with xbind: the loop ends and its clock with it; what it holds stays
	r.StopActiveHistory()
	r.StopActiveHistory()
	if !m.stopped {
		t.Fatal("the clock was not stopped")
	}
	if r.activeLong(false).Points != longHistory {
		t.Fatal("stopping dropped the history")
	}
}

// A runner that never started the series answers without it, and stopping
// it is a no-op.
func TestActiveHistoryNeverStarted(t *testing.T) {
	r := &Runner{Sandboxes: sbx.New()}
	r.StopActiveHistory()
	r.stats.once.Do(func() {})
	if a := r.ActiveSandboxes(true); a.Long != nil {
		t.Fatalf("%+v", a.Long)
	}
}
