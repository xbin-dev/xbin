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
// That is for a swap alone, where the next version serves already and nobody
// waits for the old one's end. A stop is told at once: an idle, disabled or
// deleted tile's, xbind's own end, a version nobody was sent to, and the old
// version of a VM with files, which has to be gone before the next starts
// (stopFirst).

import "time"

// lingerFor is that moment. Measured with sixteen people at a tile saved
// forty times: at 5 ms a few requests were still lost, at 250 ms none, also
// on four cores that eight busy loops shared with them.
const lingerFor = 250 * time.Millisecond

// stopReplaced ends old, which by has replaced (nil: code without a backend
// has).
func (r *Runner) stopReplaced(old, by *instance) {
	r.linger(by)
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
