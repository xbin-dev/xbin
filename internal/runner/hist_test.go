package runner

import (
	"context"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

// histClock is the fake engine's clock for a tile history; its timers
// never fire (nothing here needs the slow tick or the flush).
type histClock struct{ f *fakeEngine }

func (c histClock) Now() time.Time                              { return c.f.now() }
func (c histClock) AfterFunc(time.Duration, func()) func() bool { return func() bool { return true } }

// covers D386 — the runner's marks: a request to a stopped backend is a
// wake with cause request and the caller; the reaper's stop is stop/idle;
// cron's start is a wake by cron; Stop is stop/stop; a deploy's swap is a
// start with cause deploy, a deploy's admin restart says manual.
func TestHistMarksAndCauses(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	h := tilehist.New("", histClock{f})
	r.SetHistory(h)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := r.Ensure(WithStartCause(ctx, tilehist.CauseRequest, "apps/caller"), c); err != nil {
		t.Fatal(err)
	}
	f.advance(idleReap + time.Minute)
	r.reapOnce()
	if _, err := r.Ensure(WithStartCause(ctx, tilehist.CauseCron, ""), c); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Ensure(WithStartCause(ctx, tilehist.CauseRequest, "people"), c); err != nil { // running: no start
		t.Fatal(err)
	}
	f.advance(time.Minute)
	if err := r.Restart(WithStartCause(ctx, tilehist.CauseManual, ""), c, "main", nil); err != nil {
		t.Fatal(err)
	}
	f.advance(time.Minute)
	if err := r.Restart(ctx, c, "main", nil); err != nil {
		t.Fatal(err)
	}
	r.Stop(c.Path)

	v := h.View(c.Path, 1)
	var got []string
	for _, m := range v.Marks {
		got = append(got, m.Kind+" "+m.Cause+" "+m.By)
	}
	want := []string{
		"wake request apps/caller",
		"stop idle ",
		"wake cron ",
		"start manual ",
		"start deploy ",
		"stop stop ",
	}
	if !equalStrings(got, want) {
		t.Fatalf("marks:\n got %q\nwant %q", got, want)
	}
	if v.RunSince != 0 || r.HistRunning(c.Path) {
		t.Fatalf("stopped, yet running (since %d)", v.RunSince)
	}
	var wakes float64
	for _, w := range v.Series.Wakes {
		if w > 0 {
			wakes += w
		}
	}
	if wakes != 2 {
		t.Fatalf("wakes: %v", wakes)
	}
}

// A start without a cause (a path no caller marked) is xbind's own request;
// a crash is stop/crash.
func TestHistCrashAndUnmarkedStart(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	h := tilehist.New("", histClock{f})
	r.SetHistory(h)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := r.Ensure(ctx, c); err != nil {
		t.Fatal(err)
	}
	f.crash(c.Path, "main")
	settle(t, r, f)
	var got []string
	for _, m := range h.View(c.Path, 0).Marks {
		got = append(got, m.Kind+" "+m.Cause+" "+m.By)
	}
	if want := []string{"wake request xbind", "stop crash "}; !equalStrings(got, want) {
		t.Fatalf("marks:\n got %q\nwant %q", got, want)
	}
}
