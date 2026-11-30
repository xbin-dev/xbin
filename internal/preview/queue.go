package preview

import (
	"context"
	"fmt"
	"time"
)

// queue.go — the line a render waits in for its slot (D270;
// docs/protocol/preview.md, "A busy workspace: the line").
//
// A render past the running caps (PerUser, Total) is not refused: it waits
// for a slot, and its caller for its own answer. The line is bounded — per
// person and in all — and so is each render's wait in it; only a full line
// or a wait that reached its bound is an error (*BusyError, errors.Is
// ErrBusy). A caller that goes away (its request's context ends) leaves the
// line at once.
//
// Fair across people: when a slot frees, the next render is the oldest one
// of the person who was given a slot longest ago, among those below their
// own running cap — round-robin over the people who wait, so one person's
// many renders never hold back another's one. Within a person, first come
// first served.
//
// What a waiting render costs is a request held open and a goroutine; the
// cost of a render — a Chromium of about 0.4 GB for 1.5 to 45 s — is the
// running caps', unchanged. The bounds are about time: at a typical render
// (1.5–3 s) a person's line of 8 drains in 12–24 s at one slot each, and
// the workspace's 16 in about 20 s at two slots, both well inside the
// wait bound; past that a caller is better told to come back than kept.

const (
	DefaultQueuePerUser = 8  // renders one person may have waiting
	DefaultQueueTotal   = 16 // …and the workspace in all
	// a render's wait in the line: at most a minute, and its wait and its
	// run together within callerPatience
	maxQueueWait = 60 * time.Second
	minQueueWait = 10 * time.Second
	// callerPatience is what a render's caller waits for its answer in all,
	// with room to spare: the workspace agent's tool gives up at 120 s
	// (bx preview at 3 min). With the default 45 s render, the wait is 60 s.
	callerPatience = 105 * time.Second
	// what a refused caller is told to wait before it asks again
	retryFull   = 10 * time.Second
	retryWaited = 30 * time.Second
)

// waiter is one render in the line.
type waiter struct {
	user string
	at   uint64        // when it joined (seq): the tie-break between people
	turn chan struct{} // closed when it is given its slot
}

// BusyError is a render that did not run because others were ahead of it:
// the line was full (Full), or it waited Waited — its whole bound — with
// Ahead renders still before it in the line's order. errors.Is(err,
// ErrBusy) holds for both.
//
// A full line has one text whether it was the person's or the workspace's:
// whether somebody else is waiting is not the caller's to learn. A render
// that waited is told its place — how many were ahead, whoever's they were.
type BusyError struct {
	Full   bool
	Ahead  int
	Waited time.Duration
}

func (e *BusyError) Error() string {
	if e.Full {
		return "previews are busy: the line of previews waiting to be rendered is full — try again in a minute"
	}
	secs := int(e.Waited / time.Second)
	if e.Ahead == 0 {
		return fmt.Sprintf("previews are busy: this one waited %d s in line and was next, but no render finished in that time — try again in a minute", secs)
	}
	return fmt.Sprintf("previews are busy: this one waited %d s in line and still had %d ahead of it — try again in a minute", secs, e.Ahead)
}

func (e *BusyError) Is(target error) bool { return target == ErrBusy }

// RetryAfter is when it is worth asking again.
func (e *BusyError) RetryAfter() time.Duration {
	if e.Full {
		return retryFull
	}
	return retryWaited
}

// queueLimits are the line's bounds in force: a person's never longer than
// the workspace's.
func (s *Service) queueLimits() (perUser, total int) {
	perUser, total = s.QueuePerUser, s.QueueTotal
	if total <= 0 {
		total = DefaultQueueTotal
	}
	if perUser <= 0 {
		perUser = DefaultQueuePerUser
	}
	return min(perUser, total), total
}

// queueWait is how long a render waits in the line at most.
func (s *Service) queueWait() time.Duration {
	timeout, _, _, _ := s.limits()
	return min(max(callerPatience-timeout, minQueueWait), maxQueueWait)
}

// acquire gives user's render a slot: at once when one is free, else after
// a wait in the line. release gives the slot back (and so the next render
// its turn).
func (s *Service) acquire(ctx context.Context, user string) (release func(), err error) {
	_, per, total, _ := s.limits()
	qPer, qTotal := s.queueLimits()
	release = func() { s.release(user) }
	s.mu.Lock()
	if s.byUser == nil {
		s.byUser, s.waiting, s.served = map[string]int{}, map[string][]*waiter{}, map[string]uint64{}
	}
	// a free slot is taken at once: the line holds no render that could
	// have it (each release gives every free slot to the line first; what
	// waits then is of people at their own cap — and this person would be
	// one of them only if they were at it too)
	if s.byUser[user] < per && s.all < total {
		s.take(user)
		s.mu.Unlock()
		return release, nil
	}
	if len(s.waiting[user]) >= qPer || s.nWaiting >= qTotal {
		s.mu.Unlock()
		return nil, &BusyError{Full: true}
	}
	s.seq++
	w := &waiter{user: user, at: s.seq, turn: make(chan struct{})}
	s.waiting[user] = append(s.waiting[user], w)
	s.nWaiting++
	s.mu.Unlock()

	bound := s.queueWait()
	after := s.after
	if after == nil {
		after = func(d time.Duration) (<-chan time.Time, func() bool) {
			t := time.NewTimer(d)
			return t.C, t.Stop
		}
	}
	expired, stop := after(bound)
	defer stop()
	if s.queued != nil {
		s.queued(user)
	}
	select {
	case <-w.turn:
		return release, nil
	case <-ctx.Done():
		if _, left := s.leave(w); !left { // its turn came as its caller went: the slot goes on
			s.release(user)
		}
		return nil, context.Cause(ctx)
	case <-expired:
		ahead, left := s.leave(w)
		if !left { // its turn came as its bound did: it renders
			return release, nil
		}
		return nil, &BusyError{Ahead: ahead, Waited: bound}
	}
}

// take gives user a slot (under mu).
func (s *Service) take(user string) {
	s.byUser[user]++
	s.all++
	s.seq++
	s.served[user] = s.seq
}

// release gives user's slot back and the free slots to the line.
func (s *Service) release(user string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all--
	if s.byUser[user]--; s.byUser[user] <= 0 {
		delete(s.byUser, user)
	}
	s.admit()
	s.forget(user)
}

// admit gives every free slot to the line, in turn (under mu).
func (s *Service) admit() {
	_, per, total, _ := s.limits()
	for s.all < total {
		var next string
		for u, ws := range s.waiting {
			if s.byUser[u] >= per {
				continue // at their own cap: passed over, not waited for
			}
			if next == "" || s.before(u, ws[0], next, s.waiting[next][0]) {
				next = u
			}
		}
		if next == "" {
			return
		}
		w := s.waiting[next][0]
		s.drop(w)
		s.take(next)
		close(w.turn)
	}
}

// before: user a's oldest render (wa) goes before user b's (wb) — a was
// given a slot longer ago (never, before ever), or as long ago and wa
// joined the line first.
func (s *Service) before(a string, wa *waiter, b string, wb *waiter) bool {
	if sa, sb := s.served[a], s.served[b]; sa != sb {
		return sa < sb
	}
	return wa.at < wb.at
}

// leave takes w out of the line unless it was given its slot already
// (left false), and says how many were ahead of it then — in the order the
// line goes: its own person's older ones, and from each other person as
// many as rounds before its own, one more for a person whose turn in a
// round comes first.
func (s *Service) leave(w *waiter) (ahead int, left bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mine := s.waiting[w.user]
	k := -1
	for i, o := range mine {
		if o == w {
			k = i
			break
		}
	}
	if k < 0 {
		return 0, false
	}
	ahead = k
	for u, ws := range s.waiting {
		if u == w.user {
			continue
		}
		rounds := k
		if s.before(u, ws[0], w.user, mine[0]) {
			rounds++
		}
		ahead += min(len(ws), rounds)
	}
	s.drop(w)
	s.forget(w.user)
	return ahead, true
}

// drop takes w out of its person's line (under mu).
func (s *Service) drop(w *waiter) {
	ws := s.waiting[w.user]
	for i, o := range ws {
		if o == w {
			ws = append(ws[:i:i], ws[i+1:]...)
			break
		}
	}
	if len(ws) == 0 {
		delete(s.waiting, w.user)
	} else {
		s.waiting[w.user] = ws
	}
	s.nWaiting--
}

// forget drops a person's turn once they have nothing running and nothing
// waiting (under mu): a person who comes back later is one never served —
// which is what they are to the people waiting then.
func (s *Service) forget(user string) {
	if s.byUser[user] == 0 && len(s.waiting[user]) == 0 {
		delete(s.served, user)
	}
}
