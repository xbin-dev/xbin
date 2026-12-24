package main

// queue.go — who goes to the provider, and when: at most so many requests
// at once, so many prompt tokens at once, the clients in turns, nobody
// while the provider asked for quiet, nobody once the tokens are spent.

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

const (
	// beatEvery is how often a request that waits says so (proxy.go): well
	// under the 90 s an agent gives a model for its first byte.
	beatEvery = 15 * time.Second
	// minPause floors a stated wait: "Retry-After: 0" is asked again soon,
	// not at once and in a loop.
	minPause = 250 * time.Millisecond
)

// limits are the owner's.
type limits struct {
	Requests int   // upstream at once
	Tokens   int64 // prompt tokens upstream at once, estimated
	Budget   int64 // tokens in all, the cached ones counted
	Answer   int64 // of the budget, held for what each request upstream will write
	MaxPause time.Duration
}

// gate is the one queue of every rig.
type gate struct {
	lim    limits
	book   *book
	jitter func() float64

	mu      sync.Mutex
	clients map[string]*client
	flying  int
	tokens  int64  // estimated prompt tokens of those upstream
	turns   uint64 // counts requests sent: whose turn it is
	seq     uint64 // counts requests come: their order

	// The provider's refusal shuts the gate until its wait is over. Then
	// one request goes, the probe; the others follow once it is answered.
	shut    *refusal
	until   time.Time
	strikes int // refusals in a row: the backoff's step
	probe   *ticket
	timer   *time.Timer
}

type client struct {
	name    string
	waiting []*ticket // by seq
	flying  int
	served  uint64 // the turn it was last sent in
}

// ticket is one request at the gate.
type ticket struct {
	cl    *client
	seq   uint64
	est   int64      // its prompt's tokens, estimated
	ready chan error // nil: go
}

// refusal is a provider's 429 or 5xx.
type refusal struct {
	status int
	text   string
	wait   time.Duration
	stated bool // the provider said how long
}

// budgetError: the tokens are spent.
type budgetError struct{ spent, held, est, budget int64 }

func (e budgetError) Error() string {
	return fmt.Sprintf("the test allowance of %d tokens (cached ones counted) is used up: %d spent, %d held by requests under way, about %d asked for now. Nothing was sent. More is the owner's to give (llmgate -budget)",
		e.budget, e.spent, e.held, e.est)
}

// pauseError: the provider wants quiet for longer than a request is held.
type pauseError struct {
	refusal
	until time.Time
}

func (e pauseError) Error() string {
	return fmt.Sprintf("the provider refused with %d and wants no request until %s: %s", e.status, e.until.UTC().Format(time.RFC3339), e.text)
}

func newGate(lim limits, b *book, jitter func() float64) *gate {
	return &gate{lim: lim, book: b, jitter: jitter, clients: map[string]*client{}}
}

func (g *gate) ticket(name string, est int64) *ticket {
	g.mu.Lock()
	defer g.mu.Unlock()
	cl := g.clients[name]
	if cl == nil {
		cl = &client{name: name}
		g.clients[name] = cl
	}
	g.seq++
	return &ticket{cl: cl, seq: g.seq, est: est, ready: make(chan error, 1)}
}

// wait returns nil when t may be sent; then land follows. beat is called
// every beatEvery until it returns. A request the provider refused waits
// again at its old place.
func (g *gate) wait(ctx context.Context, t *ticket, beat func()) error {
	g.mu.Lock()
	at, _ := slices.BinarySearchFunc(t.cl.waiting, t.seq, func(o *ticket, seq uint64) int { return int(int64(o.seq - seq)) })
	t.cl.waiting = slices.Insert(t.cl.waiting, at, t)
	g.pump()
	g.mu.Unlock()
	tick := time.NewTicker(beatEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-t.ready:
			return err
		case <-tick.C:
			beat()
		case <-ctx.Done():
			g.mu.Lock()
			defer g.mu.Unlock()
			select {
			case err := <-t.ready: // let through as it went away
				if err == nil {
					g.landed(t)
				}
			default:
				t.cl.waiting = slices.DeleteFunc(t.cl.waiting, func(o *ticket) bool { return o == t })
			}
			g.pump()
			return ctx.Err()
		}
	}
}

// answered: the provider took t. Said at the answer's start, so that those
// who wait don't wait for its end too.
func (g *gate) answered(t *ticket) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.probe == t {
		g.shut, g.probe, g.strikes = nil, nil, 0
		g.pump()
	}
}

// land: t is no longer upstream; what it used is in the book by now.
func (g *gate) land(t *ticket) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.landed(t)
	g.pump()
}

// refused: the provider refused t, which is no longer upstream.
func (g *gate) refused(t *ticket, r refusal) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shut == nil || g.probe == t { // not the others' that were upstream with it
		g.strikes++
	}
	g.landed(t)
	if !r.stated {
		r.wait = llm.Backoff(g.strikes-1, g.jitter())
	}
	if until := time.Now().Add(max(r.wait, minPause)); until.After(g.until) {
		g.until = until
	}
	g.shut = &r
	g.pump()
}

func (g *gate) landed(t *ticket) {
	g.flying--
	t.cl.flying--
	g.tokens -= t.est
	if g.probe == t { // it says nothing any more: the next one goes in its place
		g.probe = nil
	}
}

// pump sends whoever may go now. Called with the lock, at every change.
func (g *gate) pump() {
	if g.shut != nil {
		if g.probe != nil {
			return
		}
		if d := time.Until(g.until); d > g.lim.MaxPause {
			for _, cl := range g.clients {
				for _, t := range cl.waiting {
					t.ready <- pauseError{*g.shut, g.until}
				}
				cl.waiting = nil
			}
			return
		} else if d > 0 {
			if g.timer != nil {
				g.timer.Stop()
			}
			g.timer = time.AfterFunc(d, func() {
				g.mu.Lock()
				defer g.mu.Unlock()
				g.pump()
			})
			return
		}
	}
	for g.flying < g.lim.Requests {
		cl := g.next()
		if cl == nil {
			return
		}
		t := cl.waiting[0]
		held := g.tokens + int64(g.flying)*g.lim.Answer
		if spent := g.book.spent(); spent+held+t.est+g.lim.Answer > g.lim.Budget {
			cl.waiting = cl.waiting[1:]
			t.ready <- budgetError{spent, held, t.est + g.lim.Answer, g.lim.Budget}
			continue
		}
		// One that doesn't fit is waited for, not passed by: small requests
		// would keep a large one out for good.
		if g.flying > 0 && g.tokens+t.est > g.lim.Tokens {
			return
		}
		cl.waiting = cl.waiting[1:]
		g.turns++
		g.flying++
		cl.flying++
		cl.served = g.turns
		g.tokens += t.est
		t.ready <- nil
		if g.shut != nil {
			g.probe = t
			return
		}
	}
}

// next is the client whose turn it is: the one with the fewest upstream,
// of those the one that has waited longest since it was served.
func (g *gate) next() *client {
	var best *client
	for _, cl := range g.clients {
		if len(cl.waiting) == 0 {
			continue
		}
		if best == nil || cl.flying < best.flying || cl.flying == best.flying && (cl.served < best.served ||
			cl.served == best.served && cl.waiting[0].seq < best.waiting[0].seq) {
			best = cl
		}
	}
	return best
}

func (g *gate) inFlight() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.flying
}

// view is what GET /gate says.
type view struct {
	Requests     int                    `json:"requests"` // the most at once
	InFlight     int                    `json:"inFlight"`
	Queued       int                    `json:"queued"`
	Tokens       int64                  `json:"tokens"` // the most prompt tokens at once
	TokensFlying int64                  `json:"tokensInFlight"`
	Budget       int64                  `json:"budget"`
	Spent        int64                  `json:"spent"`
	Left         int64                  `json:"left"`
	Paused       string                 `json:"paused,omitempty"`  // until when
	Refusal      string                 `json:"refusal,omitempty"` // why
	Clients      map[string]*clientView `json:"clients"`
	File         string                 `json:"file"` // the spend file
}

type clientView struct {
	InFlight int `json:"inFlight"`
	Queued   int `json:"queued"`
	tally
}

func (g *gate) view() view {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := view{Requests: g.lim.Requests, InFlight: g.flying, Tokens: g.lim.Tokens, TokensFlying: g.tokens, Budget: g.lim.Budget,
		Spent: g.book.spent(), Clients: map[string]*clientView{}, File: g.book.path}
	v.Left = max(v.Budget-v.Spent, 0)
	for name, t := range g.book.byClient() {
		v.Clients[name] = &clientView{tally: t}
	}
	for name, cl := range g.clients {
		c := v.Clients[name]
		if c == nil {
			c = &clientView{}
			v.Clients[name] = c
		}
		c.InFlight, c.Queued = cl.flying, len(cl.waiting)
		v.Queued += len(cl.waiting)
	}
	if g.shut != nil {
		v.Paused, v.Refusal = g.until.UTC().Format(time.RFC3339), fmt.Sprintf("%d %s", g.shut.status, g.shut.text)
	}
	return v
}
