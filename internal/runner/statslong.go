package runner

// statslong.go — the running sandboxes by class over the day (D323): the
// three counts once a minute from this xbind's start, the last 24 hours kept
// (1440 points of four small numbers, in memory, nothing on disk). Each
// point is one pass over the sandbox registry's own table, as the 2-second
// series beside it (stats.go); this one does not wait for a poll. Stopping
// xbind stops it, so the history starts at this xbind's start.

import (
	"sync"
	"time"
)

const (
	longInterval = time.Minute
	longHistory  = 24 * 60 // a day of points
)

// ActiveLong is the long series as the API carries it: its cadence, when
// it started (unix millis: this xbind's start), how many points it holds,
// and — only when asked (?long=1) — the points, oldest first.
type ActiveLong struct {
	IntervalSec float64       `json:"intervalSec"`
	Since       int64         `json:"since"`
	Points      int           `json:"points"`
	Series      []ActivePoint `json:"series,omitempty"`
}

// longState is the ring of minute points and the loop that fills it.
type longState struct {
	mu      sync.Mutex
	ring    [longHistory]ActivePoint
	next, n int       // where the next point goes; how many are held
	since   time.Time // the first point's time (zero: not started)
	stop    chan struct{}
	done    chan struct{}
	// tick is the clock the loop waits on (tests put their own in its
	// place): a channel of tick times and the function that stops it.
	tick func(time.Duration) (<-chan time.Time, func())
}

func realTicker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// StartActiveHistory begins the long series: a point now, then one a
// minute until StopActiveHistory. Called once, as xbind starts serving; a
// second call does nothing.
func (r *Runner) StartActiveHistory() {
	l := &r.long
	l.mu.Lock()
	if l.stop != nil {
		l.mu.Unlock()
		return
	}
	tick := l.tick
	if tick == nil {
		tick = realTicker
	}
	l.stop, l.done = make(chan struct{}), make(chan struct{})
	stop, done := l.stop, l.done
	l.mu.Unlock()
	r.longSample(time.Now())
	c, stopTick := tick(longInterval)
	go func() {
		defer close(done)
		defer stopTick()
		for {
			select {
			case <-stop:
				return
			case t := <-c:
				r.longSample(t)
			}
		}
	}()
}

// StopActiveHistory ends the long series' loop and waits for it; what it
// holds stays readable. Idempotent, and a no-op if it never started.
func (r *Runner) StopActiveHistory() {
	l := &r.long
	l.mu.Lock()
	stop, done := l.stop, l.done
	if stop != nil {
		select {
		case <-stop: // stopped already
		default:
			close(stop)
		}
	}
	l.mu.Unlock()
	if done != nil {
		<-done
	}
}

// longSample appends the counts at t, the oldest point giving way once a
// day is held.
func (r *Runner) longSample(t time.Time) {
	pt := ActivePoint{T: t.UnixMilli(), Counts: r.Sandboxes.Counts()}
	l := &r.long
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.since.IsZero() {
		l.since = t
	}
	l.ring[l.next] = pt
	l.next = (l.next + 1) % longHistory
	if l.n < longHistory {
		l.n++
	}
}

// activeLong is the long series' summary, with its points when withSeries;
// nil while it hasn't started (a runner no xbind serves: tests, tools).
func (r *Runner) activeLong(withSeries bool) *ActiveLong {
	l := &r.long
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.since.IsZero() {
		return nil
	}
	out := &ActiveLong{IntervalSec: longInterval.Seconds(), Since: l.since.UnixMilli(), Points: l.n}
	if withSeries {
		out.Series = make([]ActivePoint, 0, l.n)
		for i := 0; i < l.n; i++ {
			out.Series = append(out.Series, l.ring[(l.next-l.n+i+longHistory)%longHistory])
		}
	}
	return out
}
