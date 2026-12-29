package runner

// linger.go — how a version that another replaced ends. A request is routed
// to the version that serves (EnsureGen), and reaches it a moment later:
// xbind connects, the backend accepts, or a kept connection carries it, and
// the backend begins to read. A stop signal in that moment loses it. The
// backend closes its listener, which resets what waits to be accepted, and
// closes the connections it finds idle, one that a request is just being
// written to among them. The proxy sends such a request again (rerouting,
// D173) unless it has a body: that is read once. So after a swap nothing new
// goes to the old version, and it takes connections for a moment more
// before it is told to stop.
//
// Nor is it told while it still answers a request that can't be sent again,
// ten seconds at most: many backends end the moment they are told. The proxy
// counts those requests (Gen.Answering). It doesn't count the others, which
// go to the next version, nor an open stream of events, which has no end of
// its own. A save is no slower for it: the next version serves by then.
//
// That is for a swap alone, where the next version serves already and nobody
// waits for the old one's end. A stop is told at once: an idle, disabled or
// deleted tile's, xbind's own end, a version nobody was sent to, and the old
// version of a VM with files, which has to be gone before the next starts
// (stopFirst).

import (
	"sync"
	"time"
)

// lingerFor is that moment. Measured with sixteen people at a tile saved
// forty times: at 5 ms a few requests were still lost, at 250 ms none, also
// on four cores that eight busy loops shared with them.
const lingerFor = 250 * time.Millisecond

// answersFor is how long its answers are waited for after that.
const answersFor = 10 * time.Second

// stopReplaced ends old, which by has replaced (nil: code without a backend
// has).
func (r *Runner) stopReplaced(old, by *instance) {
	r.linger(by)
	r.awaitAnswers(old, by)
	r.stopGen(old, drainDeadline)
	if by != nil {
		by.letNext() // together_room.go
	}
}

// linger waits until every request routed before by took over has reached
// the version it replaced, or by itself has ended: then its tile was stopped
// as well.
func (r *Runner) linger(by *instance) {
	d := lingerFor
	if e := r.engine; e != nil {
		d = e.linger
	}
	if d <= 0 {
		return
	}
	over := make(chan struct{})
	cancel := r.afterFunc(d, func() { close(over) })
	defer cancel()
	var ended chan struct{}
	if by != nil {
		ended = by.waitCh
	}
	select {
	case <-over:
	case <-ended:
	}
}

// awaitAnswers waits until old answers no request any more that is lost with
// it, or by has ended.
func (r *Runner) awaitAnswers(old, by *instance) {
	none := old.answers.none()
	if closed(none) {
		return
	}
	over := make(chan struct{})
	defer r.afterFunc(answersFor, func() { close(over) })()
	var ended chan struct{}
	if by != nil {
		ended = by.waitCh
	}
	select {
	case <-none:
	case <-over:
	case <-ended:
	case <-old.waitCh:
	}
}

// answering counts the requests a generation is answering that can't be sent
// again (the zero value is ready).
type answering struct {
	mu   sync.Mutex
	n    int
	idle chan struct{} // closed when n is 0 again; nil: nobody waits for that
}

func (a *answering) add(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.n += n; a.n == 0 && a.idle != nil {
		close(a.idle)
		a.idle = nil
	}
}

// none is closed once none is being answered.
func (a *answering) none() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.idle == nil {
		a.idle = make(chan struct{})
	}
	c := a.idle
	if a.n == 0 {
		close(c)
		a.idle = nil
	}
	return c
}

// Answering says that the generation is sent a request that can't be sent
// again, and done that this is answered. Until then the generation isn't told
// to stop when another replaces it.
func (g Gen) Answering() (done func()) {
	if g.inst == nil {
		return func() {}
	}
	g.inst.answers.add(1)
	return sync.OnceFunc(func() { g.inst.answers.add(-1) })
}
