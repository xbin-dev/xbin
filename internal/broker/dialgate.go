package broker

// dialgate.go — the routes that make xbind dial a git host for a person
// (D293): GET /imports/resolve, POST /imports, POST /imports/attach and the
// older GET /git/remote-info. Each runs git on the host's network, with the
// daemon's ssh key, against an address the caller chose; so each is held to
// two things here, after its own authority and before it dials.
//
// Whose request it is (ownRequest), for the two GETs. A GET is what a
// browser sends by itself: a link on any page, a redirect or a typed address
// is a top-level navigation that carries the session cookie (SameSite=Lax
// lets navigations through, and so does auth.TileContext), so without this
// any web page could make a signed-in person's xbind dial a host of its
// choosing. The rule:
//
//   - A navigation is refused, whoever asks: Sec-Fetch-Mode navigate, or a
//     document or frame as Sec-Fetch-Dest. No client of these routes
//     navigates to them.
//   - A request whose only credential is the browser's cookie (a person's
//     session, the root token's cookie) must say it comes from this
//     workspace's own page: Sec-Fetch-Site same-origin. Another site, a
//     sibling host, a request a person started (none), and a browser that
//     doesn't say at all are refused — a browser that sends no Fetch
//     Metadata gives a forged navigation and the page's own fetch the same
//     shape, and a dial is not worth the guess.
//   - A request with a credential of its own — a bearer (bx, a terminal,
//     the app), a tile frame's token — isn't one a browser attaches by
//     itself, and is judged by its authority alone: a sandboxed tile's frame
//     is cross-site by construction, and a tool sends no Fetch Metadata.
//   - With --no-auth nothing is a credential: what Fetch Metadata there is
//     must be same-origin, and a request without any is a tool's.
//
// How much (dialFor), for all four: a person's dials are counted — a burst
// of dialBurst, one more every dialEvery, and dialAtOnce at a time — and
// answered 429 with when to try again; and every dial takes one of the
// update service's remote slots (imports.Service.DialSlot: at most four git
// conversations at once in the whole daemon, the daily checks included), or
// answers 503 when none comes free in dialWait.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
)

const (
	dialBurst  = 12               // dials a person may make at once
	dialEvery  = 5 * time.Second  // one more this often
	dialAtOnce = 2                // dials of one person under way together
	dialWait   = 20 * time.Second // how long a dial waits for a remote slot
	dialOwn    = 4                // slots of the broker's own, when no update service lends its
	dialIdle   = 10 * time.Minute // a person's count is forgotten once full again this long
)

// dialSlots is the update service's side of the global limit
// (*imports.Service): one slot per git conversation, shared with its checks
// and installs.
type dialSlots interface {
	DialSlot(ctx context.Context) (release func(), err error)
}

// dialGate counts the dials people make.
type dialGate struct {
	mu     sync.Mutex
	people map[string]*dialCount
	own    chan struct{}
	// seams
	now  func() time.Time
	wait time.Duration
}

type dialCount struct {
	tokens float64
	at     time.Time // when tokens was last brought up to date
	flying int
}

func (g *dialGate) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// take counts one dial of who: ok, or how long until one may be made.
func (g *dialGate) take(who string) (ok bool, retry time.Duration, busy bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clock()
	if g.people == nil {
		g.people = map[string]*dialCount{}
	}
	c := g.people[who]
	if c == nil {
		if len(g.people) > 4096 { // nobody's count outlives its use: drop the settled ones
			for k, o := range g.people {
				if o.flying == 0 && now.Sub(o.at) > dialIdle {
					delete(g.people, k)
				}
			}
		}
		c = &dialCount{tokens: dialBurst, at: now}
		g.people[who] = c
	}
	if d := now.Sub(c.at); d > 0 {
		c.tokens = math.Min(dialBurst, c.tokens+float64(d)/float64(dialEvery))
	}
	c.at = now
	switch {
	case c.flying >= dialAtOnce:
		return false, 0, true
	case c.tokens < 1:
		return false, time.Duration((1 - c.tokens) * float64(dialEvery)), false
	}
	c.tokens--
	c.flying++
	return true, 0, false
}

func (g *dialGate) landed(who string) {
	g.mu.Lock()
	if c := g.people[who]; c != nil && c.flying > 0 {
		c.flying--
	}
	g.mu.Unlock()
}

// dialer names who a dial is counted for: the person, whatever they act
// through (their session, their agent, a tile's frame they drive); else the
// tile; else the root token.
func dialer(p auth.Principal) string {
	switch {
	case p.UserID != "":
		return "user:" + p.UserID
	case p.Component != "":
		return "tile:" + p.Component
	}
	return "owner"
}

// dialFor admits one dial for r's caller, or answers why not: 429 when they
// dial too often (with Retry-After, and the sentence says when), 503 when
// xbind talks to as many repositories as it does at once. done ends the
// dial; it is the caller's to call, once.
func (b *Broker) dialFor(w http.ResponseWriter, r *http.Request) (done func(), ok bool) {
	g := &b.dials
	who := dialer(auth.PrincipalOf(r))
	admitted, retry, busy := g.take(who)
	if !admitted {
		secs := int(math.Ceil(retry.Seconds()))
		msg := fmt.Sprintf("You have asked xbind to look at repositories %d times in a row, and it looks at one more every %d seconds: try again in %d s.",
			dialBurst, int(dialEvery/time.Second), max(secs, 1))
		if busy {
			secs = 5
			msg = fmt.Sprintf("xbind is already looking at %d repositories for you: wait for one of them to finish, then try again.", dialAtOnce)
		}
		w.Header().Set("Retry-After", strconv.Itoa(max(secs, 1)))
		server.WriteJSON(w, http.StatusTooManyRequests, map[string]any{"error": msg, "refusal": "rate-limited", "retryAfter": max(secs, 1), "docs": importsDocs})
		return nil, false
	}
	wait := g.wait
	if wait == 0 {
		wait = dialWait
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	release, err := b.dialSlot(ctx)
	cancel()
	if err != nil {
		g.landed(who)
		if r.Context().Err() == nil { // (a caller who left gets no answer)
			w.Header().Set("Retry-After", "10")
			server.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"refusal": "busy", "retryAfter": 10, "docs": importsDocs,
				"error": "xbind is talking to as many repositories as it does at once: try again in a moment."})
		}
		return nil, false
	}
	var once sync.Once
	return func() { once.Do(func() { release(); g.landed(who) }) }, true
}

// dialSlot takes one of the daemon's remote slots: the update service's,
// shared with its checks and installs; on an xbind without one, the broker's
// own.
func (b *Broker) dialSlot(ctx context.Context) (func(), error) {
	if s, ok := b.ImportActs.(dialSlots); ok {
		return s.DialSlot(ctx)
	}
	g := &b.dials
	g.mu.Lock()
	if g.own == nil {
		g.own = make(chan struct{}, dialOwn)
	}
	own := g.own
	g.mu.Unlock()
	select {
	case own <- struct{}{}:
		return func() { <-own }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ownRequest refuses a dial-out GET that a browser may have been made to
// send (the file's header has the rule): it answers 403 and false.
func ownRequest(w http.ResponseWriter, r *http.Request) bool {
	site, mode, dest := r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Sec-Fetch-Mode"), r.Header.Get("Sec-Fetch-Dest")
	refuse := func(why string) bool {
		server.WriteJSON(w, http.StatusForbidden, map[string]any{"refusal": "not-a-page-request", "docs": importsDocs,
			"error": "This look-up makes xbind dial a repository, so it answers only this workspace's own pages and tools with a credential of their own: " + why})
		return false
	}
	switch dest {
	case "document", "iframe", "frame", "embed", "object":
		mode = "navigate"
	}
	if mode == "navigate" {
		return refuse("not a link, a typed address or a redirect. Use the import dialog, or bx import.")
	}
	switch auth.PrincipalOf(r).Via {
	case "cookie", "session": // the browser's own cookie, and nothing else
		switch site {
		case "same-origin":
		case "":
			return refuse("this browser doesn't say where its requests come from (it sends no Sec-Fetch-Site). Use a current browser, or bx import.")
		default:
			return refuse("not another site's page. Use the import dialog, or bx import.")
		}
	case "dev": // --no-auth: nothing is a credential
		if site != "" && site != "same-origin" {
			return refuse("not another site's page. Use the import dialog, or bx import.")
		}
	}
	return true
}
