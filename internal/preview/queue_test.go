package preview

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// line drives a Service whose renders are fakes: each one says it started
// and runs until the test ends it. Nothing here sleeps to synchronise — a
// render that joins the line says so (Service.queued), one that gets a
// slot says so (started), and the line's wait bound is a timer the test
// fires (Service.after).
type line struct {
	t       *testing.T
	s       *Service
	started chan string // a render's tag (Request.URL) as it starts
	joined  chan string // a person, as one of theirs joins the line
	mu      sync.Mutex
	finish  map[string]chan struct{}
	timers  []chan time.Time
	waits   []time.Duration
	timerOf map[string]int // a tag that joined the line → its timer
	ran     []string
}

type outcome struct {
	res *Result
	err error
}

func newLine(t *testing.T, s *Service) *line {
	l := &line{t: t, s: s, started: make(chan string, 64), joined: make(chan string, 64),
		finish: map[string]chan struct{}{}, timerOf: map[string]int{}}
	s.draw = func(ctx context.Context, req Request) (*Result, error) {
		done := l.gate(req.URL)
		l.mu.Lock()
		l.ran = append(l.ran, req.URL)
		l.mu.Unlock()
		l.started <- req.URL
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &Result{OK: true, URL: req.URL}, nil
	}
	s.after = func(d time.Duration) (<-chan time.Time, func() bool) {
		c := make(chan time.Time, 1)
		l.mu.Lock()
		l.timers, l.waits = append(l.timers, c), append(l.waits, d)
		l.mu.Unlock()
		return c, func() bool { return true }
	}
	s.queued = func(user string) { l.joined <- user }
	return l
}

func (l *line) gate(tag string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.finish[tag] == nil {
		l.finish[tag] = make(chan struct{})
	}
	return l.finish[tag]
}

// a test's bound on a step that is already due: never a synchroniser
const stuck = 10 * time.Second

// submit asks for user's render tag and waits until it has either started
// (want "started") or joined the line ("joined"), or was refused at once
// ("refused": the outcome is there).
func (l *line) submit(ctx context.Context, user, tag, want string) <-chan outcome {
	l.t.Helper()
	out := make(chan outcome, 1)
	go func() {
		res, err := l.s.Render(ctx, Request{UserID: user, URL: tag})
		out <- outcome{res, err}
	}()
	select {
	case got := <-l.started:
		if want != "started" || got != tag {
			l.t.Fatalf("%s: %s started — want %s", tag, got, want)
		}
	case who := <-l.joined:
		if want != "joined" || who != user {
			l.t.Fatalf("%s: %s joined the line — want %s", tag, who, want)
		}
		l.mu.Lock()
		l.timerOf[tag] = len(l.timers) - 1
		l.mu.Unlock()
	case o := <-out:
		if want != "refused" {
			l.t.Fatalf("%s: answered at once (%v) — want %s", tag, o.err, want)
		}
		out <- o
	case <-time.After(stuck):
		l.t.Fatalf("%s: neither started, joined nor refused", tag)
	}
	return out
}

// end finishes a running render, and next is the one that starts then.
func (l *line) end(tag string) { close(l.gate(tag)) }

func (l *line) next() string {
	l.t.Helper()
	select {
	case got := <-l.started:
		return got
	case <-time.After(stuck):
		l.t.Fatal("no render started")
		return ""
	}
}

// fire is tag's wait bound running out.
func (l *line) fire(tag string) {
	l.mu.Lock()
	i, ok := l.timerOf[tag]
	l.mu.Unlock()
	if !ok {
		l.t.Fatalf("%s never joined the line", tag)
	}
	l.mu.Lock()
	c := l.timers[i]
	l.mu.Unlock()
	c <- time.Now()
}

func wait(t *testing.T, o <-chan outcome) outcome {
	t.Helper()
	select {
	case got := <-o:
		return got
	case <-time.After(stuck):
		t.Fatal("no answer")
		return outcome{}
	}
}

func (l *line) idle() {
	l.t.Helper()
	if st := l.s.Status(); st.Running != 0 || st.Waiting != 0 {
		l.t.Fatalf("left behind: running %d, waiting %d", st.Running, st.Waiting)
	}
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	if len(l.s.byUser) != 0 || len(l.s.waiting) != 0 || len(l.s.served) != 0 || l.s.nWaiting != 0 {
		l.t.Fatalf("state left behind: %v %v %v %d", l.s.byUser, l.s.waiting, l.s.served, l.s.nWaiting)
	}
}

// A render past the caps waits its turn instead of being refused, and a
// person's renders go in the order they came.
func TestLineTakesTurns(t *testing.T) {
	l := newLine(t, &Service{PerUser: 1, Total: 1})
	ctx := t.Context()
	a1 := l.submit(ctx, "ann", "a1", "started")
	a2 := l.submit(ctx, "ann", "a2", "joined")
	a3 := l.submit(ctx, "ann", "a3", "joined")
	if st := l.s.Status(); st.Running != 1 || st.Waiting != 2 {
		t.Fatalf("status: %+v", st)
	}
	for _, step := range []struct {
		end, next string
		o         <-chan outcome
	}{{"a1", "a2", a1}, {"a2", "a3", a2}, {"a3", "", a3}} {
		l.end(step.end)
		if o := wait(t, step.o); o.err != nil || o.res.URL != step.end {
			t.Fatalf("%s: %+v", step.end, o)
		}
		if step.next != "" {
			if got := l.next(); got != step.next {
				t.Fatalf("after %s: %s started, want %s", step.end, got, step.next)
			}
		}
	}
	l.idle()
}

// Fair across people: when a slot frees, the person served longest ago
// goes next — one person's five waiting renders don't hold back another's
// one, and a person at their own running cap is passed over, not waited
// for.
func TestLineIsFair(t *testing.T) {
	t.Run("one slot", func(t *testing.T) {
		l := newLine(t, &Service{PerUser: 1, Total: 1})
		ctx := t.Context()
		outs := map[string]<-chan outcome{"a0": l.submit(ctx, "ann", "a0", "started")}
		for _, tag := range []string{"a1", "a2", "a3", "a4", "a5"} {
			outs[tag] = l.submit(ctx, "ann", tag, "joined")
		}
		outs["b1"] = l.submit(ctx, "bob", "b1", "joined")
		running := "a0"
		for _, want := range []string{"b1", "a1", "a2", "a3", "a4", "a5"} {
			l.end(running)
			if o := wait(t, outs[running]); o.err != nil {
				t.Fatalf("%s: %v", running, o.err)
			}
			if running = l.next(); running != want {
				t.Fatalf("%s started — want %s (ran %v)", running, want, l.ran)
			}
		}
		l.end(running)
		wait(t, outs[running])
		l.idle()
	})
	t.Run("two slots, three people", func(t *testing.T) {
		l := newLine(t, &Service{PerUser: 1, Total: 2})
		ctx := t.Context()
		outs := map[string]<-chan outcome{
			"a0": l.submit(ctx, "ann", "a0", "started"),
			"b0": l.submit(ctx, "bob", "b0", "started"),
		}
		for _, r := range [][2]string{{"ann", "a1"}, {"ann", "a2"}, {"bob", "b1"}, {"cy", "c1"}} {
			outs[r[1]] = l.submit(ctx, r[0], r[1], "joined")
		}
		// ann's slot frees: cy was never served → c1; then ann (bob is at
		// his cap with b0) → a1; bob's frees → b1 (ann is at hers); then a2
		for _, step := range [][2]string{{"a0", "c1"}, {"c1", "a1"}, {"b0", "b1"}, {"a1", "a2"}} {
			l.end(step[0])
			if o := wait(t, outs[step[0]]); o.err != nil {
				t.Fatalf("%s: %v", step[0], o.err)
			}
			if got := l.next(); got != step[1] {
				t.Fatalf("after %s: %s started — want %s (ran %v)", step[0], got, step[1], l.ran)
			}
		}
		for _, tag := range []string{"b1", "a2"} {
			l.end(tag)
			wait(t, outs[tag])
		}
		l.idle()
	})
}

// The line is bounded per person and in all, and a full one is refused at
// once — with one text for both: whether somebody else is waiting is not
// the caller's to learn.
func TestLineBounds(t *testing.T) {
	l := newLine(t, &Service{PerUser: 1, Total: 1, QueuePerUser: 2, QueueTotal: 3})
	ctx := t.Context()
	outs := []<-chan outcome{
		l.submit(ctx, "ann", "a0", "started"),
		l.submit(ctx, "ann", "a1", "joined"),
		l.submit(ctx, "ann", "a2", "joined"),
	}
	own := wait(t, l.submit(ctx, "ann", "a3", "refused"))
	outs = append(outs, l.submit(ctx, "bob", "b1", "joined"))
	all := wait(t, l.submit(ctx, "cy", "c1", "refused"))
	var be1, be2 *BusyError
	if !errors.As(own.err, &be1) || !errors.As(all.err, &be2) || !be1.Full || !be2.Full || !errors.Is(own.err, ErrBusy) || !errors.Is(all.err, ErrBusy) {
		t.Fatalf("a full line, the person's and the workspace's: %v / %v", own.err, all.err)
	}
	if own.err.Error() != all.err.Error() || strings.Contains(all.err.Error(), "workspace") || be1.RetryAfter() <= 0 {
		t.Errorf("the two refusals differ, name the workspace or say no time: %q / %q", own.err, all.err)
	}
	if st := l.s.Status(); st.Waiting != 3 || st.QueuePerUser != 2 || st.QueueTotal != 3 {
		t.Fatalf("status: %+v", st)
	}
	for _, tag := range []string{"a0", "b1", "a1", "a2"} { // b1 before ann's second: bob was never served
		l.end(tag)
		if tag != "a2" {
			if got, want := l.next(), map[string]string{"a0": "b1", "b1": "a1", "a1": "a2"}[tag]; got != want {
				t.Fatalf("after %s: %s — want %s", tag, got, want)
			}
		}
	}
	for _, o := range outs {
		if got := wait(t, o); got.err != nil {
			t.Fatal(got.err)
		}
	}
	l.idle()
}

// A render that waits its whole bound gives up, told how many were still
// ahead of it — in the order the line would have gone.
func TestLineGivesUpWithItsPlace(t *testing.T) {
	l := newLine(t, &Service{PerUser: 1, Total: 1})
	ctx := t.Context()
	a0 := l.submit(ctx, "ann", "a0", "started")
	a1 := l.submit(ctx, "ann", "a1", "joined")
	a2 := l.submit(ctx, "ann", "a2", "joined")
	b1 := l.submit(ctx, "bob", "b1", "joined")

	// the line's order now: b1 (bob never served), a1, a2
	l.fire("a2")
	var be *BusyError
	o := wait(t, a2)
	if !errors.As(o.err, &be) || be.Full || be.Ahead != 2 || be.Waited != l.waits[l.timerOf["a2"]] || be.Waited != l.s.queueWait() ||
		!errors.Is(o.err, ErrBusy) || !strings.Contains(o.err.Error(), "2 ahead") || be.RetryAfter() <= 0 {
		t.Fatalf("a2 gave up: %#v %v", be, o.err)
	}
	l.fire("b1")
	if o := wait(t, b1); !errors.As(o.err, &be) || be.Ahead != 0 || !strings.Contains(o.err.Error(), "next") {
		t.Fatalf("b1 gave up: %v", o.err)
	}
	if st := l.s.Status(); st.Waiting != 1 {
		t.Fatalf("waiting after two gave up: %+v", st)
	}
	l.end("a0")
	wait(t, a0)
	if got := l.next(); got != "a1" {
		t.Fatalf("%s started — want a1", got)
	}
	l.end("a1")
	if o := wait(t, a1); o.err != nil {
		t.Fatal(o.err)
	}
	l.idle()
}

// A caller that goes away leaves the line at once: its place is free, and
// it never renders.
func TestLineLeavesWhenTheCallerGoes(t *testing.T) {
	l := newLine(t, &Service{PerUser: 1, Total: 1, QueuePerUser: 1})
	ctx := t.Context()
	a0 := l.submit(ctx, "ann", "a0", "started")
	gone, cancel := context.WithCancel(ctx)
	a1 := l.submit(gone, "ann", "a1", "joined")
	wait(t, l.submit(ctx, "ann", "a1b", "refused")) // ann's line (one) is full
	b1 := l.submit(ctx, "bob", "b1", "joined")
	cancel()
	if o := wait(t, a1); !errors.Is(o.err, context.Canceled) {
		t.Fatalf("a1 after its caller went: %v", o.err)
	}
	if st := l.s.Status(); st.Waiting != 1 {
		t.Fatalf("waiting: %+v", st)
	}
	a2 := l.submit(ctx, "ann", "a2", "joined") // a1's place is free again
	l.end("a0")
	wait(t, a0)
	for _, want := range []string{"b1", "a2"} {
		got := l.next()
		if got != want {
			t.Fatalf("%s started — want %s", got, want)
		}
		l.end(got)
	}
	wait(t, b1)
	wait(t, a2)
	l.mu.Lock()
	ran := strings.Join(l.ran, " ")
	l.mu.Unlock()
	if ran != "a0 b1 a2" {
		t.Fatalf("ran %s", ran)
	}
	l.idle()
}

// Its turn and its bound, or its turn and its caller leaving, at the same
// moment: whichever wins, the render either ran or left, and nothing —
// a slot, a place, a person's turn — is left behind. Both orders happen
// under -count; each must hold the invariant.
func TestLineTurnAtTheEdge(t *testing.T) {
	for _, edge := range []string{"bound", "cancel"} {
		t.Run(edge, func(t *testing.T) {
			l := newLine(t, &Service{PerUser: 1, Total: 1})
			ctx := t.Context()
			a0 := l.submit(ctx, "ann", "a0", "started")
			gone, cancel := context.WithCancel(ctx)
			defer cancel()
			b1 := l.submit(gone, "bob", "b1", "joined")
			l.end("b1") // should it run, it ends at once
			go l.end("a0")
			if edge == "bound" {
				l.fire("b1")
			} else {
				cancel()
			}
			wait(t, a0)
			o := wait(t, b1)
			var be *BusyError
			switch {
			case o.err == nil, errors.Is(o.err, context.Canceled):
			case edge == "bound" && errors.As(o.err, &be) && be.Ahead == 0:
			default:
				t.Fatalf("b1: %v", o.err)
			}
			l.idle()
		})
	}
}

// The wait bound keeps a render's wait and its run inside what its callers
// wait for an answer (the workspace agent's tool: 120 s).
func TestLineWaitBound(t *testing.T) {
	for timeout, want := range map[time.Duration]time.Duration{
		0: 60 * time.Second, 10 * time.Second: 60 * time.Second, 45 * time.Second: 60 * time.Second,
		60 * time.Second: 45 * time.Second, 90 * time.Second: 15 * time.Second, 2 * time.Minute: 10 * time.Second,
	} {
		if got := (&Service{Timeout: timeout}).queueWait(); got != want {
			t.Errorf("timeout %s: waits %s, want %s", timeout, got, want)
		}
	}
	st := (&Service{}).Status()
	if st.QueuePerUser != DefaultQueuePerUser || st.QueueTotal != DefaultQueueTotal || st.QueueWaitMs != 60000 || st.PerUser != 1 || st.Total != 2 {
		t.Errorf("defaults: %+v", st)
	}
	if st := (&Service{QueuePerUser: 20, QueueTotal: 4}).Status(); st.QueuePerUser != 4 {
		t.Errorf("a person's line longer than the workspace's: %+v", st)
	}
}
