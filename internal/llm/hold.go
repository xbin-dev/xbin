package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// hold.go — a call that meets a short-term rate limit is held and tried
// again by the connector, not refused (D333). The rule:
//
//   - Held: an upstream's 429, or its 503/529 that says when to come back,
//     unless its body says a limit only a person lifts
//     (sdkllm.Throttled). Only a refusal: nothing of the answer was relayed
//     yet, and a stream that fails midway is never made again.
//   - The wait: what the refusal states (sdkllm.RetryAfter), else a backoff
//     of 1, 2, 4, 8, 15, 30, 30… s with jitter (sdkllm.Backoff). A wait that
//     would end past the call's budget is not waited for: the refusal is
//     answered at once, as it came.
//   - One gate per upstream, key and model, not one loop per call: a held
//     refusal shuts it until its wait is over; a call that comes meanwhile
//     waits at it instead of spending a round trip on a refusal. When the
//     time comes one waiting call, the earliest, goes as the probe; when it
//     passes the rest follow, in arrival order; when it is refused the gate
//     shuts again from then on.
//   - A held call is metered once — what its last try used — and holds its
//     caller's slot while it waits; a client that goes away ends the wait at
//     once, and nothing more is sent for it.
//   - The final answer — the upstream's, or the refusal the budget ran out
//     on — carries sdkllm.HeldHeader.

// holdClock is the time a hold runs on: the wall clock, or a test's.
type holdClock interface {
	Now() time.Time
	// After is a channel that receives once d has passed, and the stop
	// that releases it early.
	After(d time.Duration) (<-chan time.Time, func())
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }
func (wallClock) After(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTimer(d)
	return t.C, func() { t.Stop() }
}

// Hold says a call may be held at its upstream's gate (Call.Hold).
type Hold struct {
	// Budget is what is left of the call's hold: Settings.RateLimitHold,
	// less what it waited for its caller's slot. 0 never waits — but the
	// call still meets its gate and tells it what it met.
	Budget time.Duration
	// Held is how long it was held before it reached the plane (waiting
	// for its caller's slot): counted in what HeldHeader says.
	Held time.Duration
	// Model is the upstream's name of the model. Limits are per model at
	// most providers, so a refusal of one model never holds another's calls.
	Model string
}

// minHoldWait floors a stated wait: an upstream that answers "Retry-After:
// 0" is asked again soon, not at once and in a loop.
const minHoldWait = 250 * time.Millisecond

func (p *Proxy) clock() holdClock {
	if p.Clock != nil {
		return p.Clock
	}
	return wallClock{}
}

func (p *Proxy) jitter() float64 {
	if p.Jitter != nil {
		return p.Jitter()
	}
	return rand.Float64()
}

// relayHeld is Relay for a call that may be held (c.Hold set).
func (p *Proxy) relayHeld(ctx context.Context, w http.ResponseWriter, c Call) Outcome {
	clock := p.clock()
	g, seq := p.gates.join(c.Target, c.Hold.Model, clock.Now())
	// probing: this call is the gate's probe and has not said yet what it met. A probe that never says — a panic
	// below it, which net/http recovers per request — would leave the gate shut on it for good: every later call
	// of the model would wait out its whole budget. Its place passes on instead.
	probing := false
	defer func() {
		if probing {
			p.gates.abandoned(g, clock.Now())
		}
		p.gates.leave(g, clock.Now())
	}()
	deadline := clock.Now().Add(max(c.Hold.Budget, 0))
	held, tries := max(c.Hold.Held, 0), 0
	call := c
	call.Answer = c.Answer.Clone()
	if call.Answer == nil {
		call.Answer = http.Header{}
	}
	say := func() {
		if held > 0 || tries > 1 {
			call.Answer.Set(sdkllm.HeldHeader, sdkllm.HeldValue(held, tries))
		}
	}
	var kept *upRefusal // the refusal the call was last held on
	for {
		t0 := clock.Now()
		pass := p.gates.wait(ctx, g, seq, deadline, clock)
		held += clock.Now().Sub(t0)
		switch {
		case pass == passGone:
			say()
			copyHeader(w.Header(), call.Answer)
			sdkllm.WriteError(w, 499, sdkllm.Error{Message: "the call was cancelled", Code: "xbin_llm_canceled"})
			return Outcome{Status: 499, Canceled: true, Held: held, Tries: tries, Err: "the client went away while the call was held"}
		case pass == passLate && kept != nil:
			// the gate opens past the budget: the refusal is answered, saying when the gate opens
			kept.h.Set("Retry-After", strconv.FormatInt(max(int64((p.gates.until(g).Sub(clock.Now())+time.Second-1)/time.Second), 1), 10))
			say()
			out := p.answerRefusal(w, *kept, call)
			out.Held, out.Tries = held, tries
			return out
		}
		probe := pass == passProbe
		probing = probe
		tries++
		say()
		var throttled, refused bool // held on a refusal; refused, and the refusal answered
		call.throttled = func(status int, h http.Header, body []byte) bool {
			if !sdkllm.Throttled(status, h, body) {
				return false
			}
			now := clock.Now()
			stated, ok := sdkllm.RetryAfter(h, now)
			held := p.gates.refusal(g, probe, stated, ok, p.jitter(), now, deadline)
			probing = false // (refusal took the probe's place back, held or not)
			if !held {
				refused = true
				return false // not waited for: answered as it came (its Retry-After passed on)
			}
			throttled, kept = true, &upRefusal{status: status, line: strconv.Itoa(status) + " " + http.StatusText(status), h: h.Clone(), body: body}
			return true
		}
		if call.Observe != nil {
			call.Observe.Try(held)
		}
		out := p.relayOnce(ctx, w, call)
		if throttled {
			continue // held: back to the gate
		}
		if probe && !refused { // (a refused probe's place has passed on: refusal)
			probing = false
			if out.Canceled && !out.Upstream {
				p.gates.abandoned(g, clock.Now()) // it learnt nothing: the next waiting call goes in its place
			} else {
				p.gates.passed(g)
			}
		}
		out.Held, out.Tries = held, tries
		return out
	}
}

// ---- the gates ------------------------------------------------------------------

// gateSet holds the gates of a plane, one per upstream (its address and
// key) and model.
type gateSet struct {
	mu    sync.Mutex
	gates map[string]*gate
	seq   uint64 // calls' arrival order
}

type gate struct {
	key                      string
	upstream, baseURL, model string
	users                    int       // calls between join and leave
	notBefore                time.Time // nobody goes before this but the probe
	strikes                  int       // refusals in a row that shut it: the backoff's step
	probing                  bool      // a probe is out: the one call let through while it is shut
	queue                    []*gateWaiter
	changed                  chan struct{} // closed, and replaced, at every change
}

type gateWaiter struct {
	seq             uint64
	admitted, probe bool
}

// pass is how a call leaves its gate.
type pass int

const (
	passFree  pass = iota // the gate was open, a probe passed, or the call goes on its own
	passProbe             // the one call let through while the gate is shut
	passLate              // the gate won't open before the call's budget ends
	passGone              // the client went away
)

func gateKey(t Target, model string) string {
	sum := sha256.Sum256([]byte(t.Key)) // a key is told apart without being kept twice
	return t.Name + "\x00" + t.BaseURL + "\x00" + hex.EncodeToString(sum[:8]) + "\x00" + model
}

func (g *gate) broadcast() {
	close(g.changed)
	g.changed = make(chan struct{})
}

// shut: nobody goes straight through.
func (g *gate) shut(now time.Time) bool {
	return g.probing || len(g.queue) > 0 || now.Before(g.notBefore)
}

// admit lets the earliest waiting call through as the probe when the time
// has come and no probe is out.
func (g *gate) admit(now time.Time) {
	if g.probing || len(g.queue) == 0 || now.Before(g.notBefore) {
		return
	}
	h := g.queue[0]
	g.queue = g.queue[1:]
	h.admitted, h.probe, g.probing = true, true, true
	g.broadcast()
}

func (g *gate) enqueue(w *gateWaiter) {
	i := len(g.queue)
	for i > 0 && g.queue[i-1].seq > w.seq {
		i--
	}
	g.queue = append(g.queue, nil)
	copy(g.queue[i+1:], g.queue[i:])
	g.queue[i] = w
}

func (g *gate) remove(w *gateWaiter) {
	for i, x := range g.queue {
		if x == w {
			g.queue = append(g.queue[:i], g.queue[i+1:]...)
			return
		}
	}
}

// join is a call arriving at the gate of t's model; seq is its place in
// arrival order, kept through every wait. Gates nobody uses and nothing
// shuts any more are forgotten on the way.
func (gs *gateSet) join(t Target, model string, now time.Time) (*gate, uint64) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	if gs.gates == nil {
		gs.gates = map[string]*gate{}
	}
	for k, g := range gs.gates {
		if g.users <= 0 && !g.shut(now) {
			delete(gs.gates, k)
		}
	}
	k := gateKey(t, model)
	g := gs.gates[k]
	if g == nil {
		g = &gate{key: k, upstream: t.Name, baseURL: t.BaseURL, model: model, changed: make(chan struct{})}
		gs.gates[k] = g
	}
	g.users++
	gs.seq++
	return g, gs.seq
}

// leave is a call done with its gate: one nobody uses and nothing shuts is
// forgotten.
func (gs *gateSet) leave(g *gate, now time.Time) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	if g.users--; g.users <= 0 && !g.shut(now) && gs.gates[g.key] == g {
		delete(gs.gates, g.key)
	}
}

// wait holds a call at its gate until it may go, the client goes away, or
// the gate can't open before deadline.
func (gs *gateSet) wait(ctx context.Context, g *gate, seq uint64, deadline time.Time, clock holdClock) pass {
	if ctx.Err() != nil {
		return passGone
	}
	gs.mu.Lock()
	now := clock.Now()
	if !g.shut(now) {
		gs.mu.Unlock()
		return passFree
	}
	w := &gateWaiter{seq: seq}
	g.enqueue(w)
	for {
		g.admit(now)
		if w.admitted {
			gs.mu.Unlock()
			if w.probe {
				return passProbe
			}
			return passFree
		}
		if g.notBefore.After(deadline) || !now.Before(deadline) {
			g.remove(w)
			gs.mu.Unlock()
			return passLate
		}
		changed, wake := g.changed, deadline
		if g.notBefore.After(now) && g.notBefore.Before(wake) {
			wake = g.notBefore
		}
		gs.mu.Unlock()
		timer, stop := clock.After(wake.Sub(now))
		select {
		case <-ctx.Done():
			stop()
			gs.mu.Lock()
			switch {
			case w.admitted && w.probe: // let through as it went: the probe's place passes on
				g.probing = false
				g.admit(clock.Now())
				g.broadcast()
			case !w.admitted:
				g.remove(w)
			}
			gs.mu.Unlock()
			return passGone
		case <-changed:
		case <-timer:
		}
		stop()
		gs.mu.Lock()
		now = clock.Now()
	}
}

// refusal is a short-term refusal met at g (by its probe, or by a call
// that went through an open gate): it answers whether the call is held —
// its wait ends by deadline — and shuts the gate until then. The wait is
// the stated one; else, for a call that met a gate already shut, the
// gate's; else the backoff's next step. A refusal that isn't held changes
// nothing but the probe's place, which passes on.
func (gs *gateSet) refusal(g *gate, probe bool, stated time.Duration, isStated bool, jitter float64, now, deadline time.Time) bool {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	episode := g.shut(now) && !probe // the gate shut while this call was out: the same limit
	var at time.Time
	switch {
	case isStated:
		at = now.Add(max(stated, minHoldWait))
	case episode && g.notBefore.After(now):
		at = g.notBefore
	default:
		at = now.Add(sdkllm.Backoff(g.strikes, jitter))
	}
	if at.After(deadline) {
		if probe {
			g.probing = false
			g.admit(now)
			g.broadcast()
		}
		return false
	}
	if !episode {
		g.strikes++
	}
	if probe {
		g.probing = false
	}
	if at.After(g.notBefore) {
		g.notBefore = at
	}
	g.broadcast()
	return true
}

// passed is the probe's answer that was no held refusal: the gate opens and
// every waiting call follows, in arrival order.
func (gs *gateSet) passed(g *gate) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	g.probing, g.notBefore, g.strikes = false, time.Time{}, 0
	for _, w := range g.queue {
		w.admitted = true
	}
	g.queue = nil
	g.broadcast()
}

// abandoned is a probe that ended learning nothing (its client went away
// before an answer): the next waiting call goes in its place.
func (gs *gateSet) abandoned(g *gate, now time.Time) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	g.probing = false
	g.admit(now)
	g.broadcast()
}

func (gs *gateSet) until(g *gate) time.Time {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	return g.notBefore
}

// HoldState is a gate that holds calls now: how many wait at it, and the
// time it opens (zero when it waits for its probe's answer).
type HoldState struct {
	Upstream, BaseURL, Model string
	Waiting                  int
	Until                    time.Time
	Probing                  bool
}

// Holds are the plane's gates that hold calls now.
func (p *Proxy) Holds() []HoldState {
	now := p.clock().Now()
	p.gates.mu.Lock()
	defer p.gates.mu.Unlock()
	var out []HoldState
	for _, g := range p.gates.gates {
		if !g.shut(now) {
			continue
		}
		h := HoldState{Upstream: g.upstream, BaseURL: g.baseURL, Model: g.model, Waiting: len(g.queue), Probing: g.probing}
		if now.Before(g.notBefore) {
			h.Until = g.notBefore
		}
		out = append(out, h)
	}
	return out
}
