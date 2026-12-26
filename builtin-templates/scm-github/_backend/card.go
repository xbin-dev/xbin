// card.go — what the tile's card on the xbin app's mobile screens reads
// (card.js, docs/native.md §The control kit): GET /api/card, one small
// answer under an ETag (an unchanged one is a 304) — the App's state, the
// person's GitHub sign-in and, in their partition while signed in, their
// open pull requests with each one's checks and review — from their inbox
// (inbox.go), one GraphQL query kept inboxTTL, so cards and views reloading
// together cost GitHub one. The changed signal: the global instance
// calls xbind's tile-changed when a webhook brings a pull request, a
// review or a finished check run (every card revalidates; each partition
// answers from its kept search until inboxTTL passes), a person's partition
// when their sign-in starts, ends or is forgotten.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// cardPulls is how many pull requests the card's answer lists.
const cardPulls = 8

// cardPull is one open pull request as the card shows it.
type cardPull struct {
	Repo    string     `json:"repo"`
	Number  int        `json:"number"`
	Title   string     `json:"title"`
	URL     string     `json:"url"`
	Author  string     `json:"author,omitempty"`
	Draft   bool       `json:"draft,omitempty"`
	Updated int64      `json:"updated"`          // unix ms
	Review  string     `json:"review,omitempty"` // approved | changes | required | ""
	Checks  cardChecks `json:"checks"`
	Waits   string     `json:"waits,omitempty"` // what it waits for the person to do (inbox.go)
}

// cardChecks is a pull request's head commit's checks, rolled up.
type cardChecks struct {
	State   string   `json:"state"` // success | failure | pending | none
	Passed  int      `json:"passed"`
	Total   int      `json:"total"`
	Failing []string `json:"failing,omitempty"` // the failed ones' names, at most 5
}

// cardView is GET /api/card.
type cardView struct {
	Mode       string     `json:"mode"`
	Configured bool       `json:"configured"`
	App        string     `json:"app,omitempty"` // the App's slug
	Webhooks   string     `json:"webhooks"`      // active | inactive | unknown
	Healthy    bool       `json:"healthy"`
	Manager    bool       `json:"manager"`
	Signin     string     `json:"signin"`          // none | pending | done | "" (no person here: global, unpartitioned)
	Login      string     `json:"login,omitempty"` // the person's GitHub login
	Pulls      []cardPull `json:"pulls"`
	Open       int        `json:"open"`    // all their open pull requests (the list stops at cardPulls)
	Waiting    int        `json:"waiting"` // how many of them wait for the person
	PullsError string     `json:"pullsError,omitempty"`
}

func (s *srv) handleCard(w http.ResponseWriter, r *http.Request, c who) {
	pub := s.public()
	ev := eventsHealth(s)
	v := cardView{Mode: s.mode, Configured: pub.Configured, App: pub.Slug, Webhooks: ev.Webhooks, Healthy: ev.Healthy,
		Manager: s.manager(c), Pulls: []cardPull{}}
	if s.mode != modeUser {
		if a, _ := s.app(); a != nil {
			v.Configured, v.App = true, a.Slug
		}
	}
	if s.mode == modeUser {
		v.Signin = s.signinWord()
		if id := s.signedIn(); id != nil {
			v.Login = id.Login
			if pulls, open, waiting, err := s.cardPulls(r.Context(), id.Login); err != nil {
				v.PullsError = errWords(err)
			} else {
				v.Pulls, v.Open, v.Waiting = pulls, open, waiting
			}
		}
	}
	writeGET(w, r, v)
}

// signinWord: the person's sign-in here — done, pending (a device flow
// waits for them), none.
func (s *srv) signinWord() string {
	if s.signedIn() != nil {
		return "done"
	}
	f := s.signin
	f.mu.Lock()
	cur := f.cur
	f.mu.Unlock()
	if cur != nil && s.now().UnixMilli() < cur.ExpiresAt {
		return "pending"
	}
	return "none"
}

// cardPulls is the person's open pull requests from their inbox (inbox.go),
// the ones that wait for them first, then the newest; at most cardPulls of
// them, how many there are, and how many wait.
func (s *srv) cardPulls(ctx context.Context, login string) (out []cardPull, open, waiting int, err error) {
	d, err := s.inbox(ctx, login, false)
	if err != nil {
		return nil, 0, 0, err
	}
	out = []cardPull{}
	for _, it := range d.items {
		if it.Kind != "pull" {
			continue
		}
		if it.Waits != "" {
			waiting++
		}
		if len(out) < cardPulls {
			out = append(out, cardPull{Repo: it.Repo, Number: it.Number, Title: it.Title, URL: it.URL, Author: it.Author, Draft: it.Draft,
				Updated: it.Updated, Review: it.Review, Checks: *it.Checks, Waits: it.Waits})
		}
	}
	return out, d.pulls, waiting, nil
}

// clipText: control characters gone, at most n runes (untrusted text people wrote).
func clipText(t string, n int) string {
	t = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, t)
	if r := []rune(t); len(r) > n {
		return string(r[:n]) + "…"
	}
	return t
}

// safeLink: an https link without credentials (a pull request's page).
func safeLink(u string) bool {
	return strings.HasPrefix(u, "https://") && !strings.Contains(strings.SplitN(u[len("https://"):], "/", 2)[0], "@")
}

// errWords: a refusal's words for the card.
func errWords(err error) string {
	var e *scmErr
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return err.Error()
}

// cardKinds are the events that change what a card shows: a pull request,
// a review, a check suite's end.
var cardKinds = map[string]bool{"pull": true, "review": true, "checks": true}

// cardEvents is the changed signal for a webhook's events (hook.go).
func (s *srv) cardEvents(evs []*event) {
	for _, e := range evs {
		if e != nil && cardKinds[e.Kind] {
			s.changed.note("pulls")
			return
		}
	}
}

// changeNote coalesces the changed signal: the keys of a burst go out in
// one call, at most one a second (xbind merges to one a second anyway; this
// saves the calls). nil, or send nil: nothing is said (tests).
type changeNote struct {
	mu      sync.Mutex
	keys    map[string]bool
	pending bool
	every   time.Duration
	send    func(keys []string)
}

func (n *changeNote) note(keys ...string) {
	if n == nil || n.send == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.keys == nil {
		n.keys = map[string]bool{}
	}
	for _, k := range keys {
		n.keys[k] = true
	}
	if n.pending {
		return
	}
	n.pending = true
	time.AfterFunc(n.every, n.flush)
}

func (n *changeNote) flush() {
	n.mu.Lock()
	keys := make([]string, 0, len(n.keys))
	for k := range n.keys {
		keys = append(keys, k)
	}
	n.keys, n.pending = nil, false
	n.mu.Unlock()
	sort.Strings(keys)
	n.send(keys)
}

// tileChanged is the changed signal through xbind (best effort: an xbind
// before D349 answers 404, said once in the log).
func tileChanged() func(keys []string) {
	var once sync.Once
	return func(keys []string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := xbin.TileChanged(ctx, keys...); err != nil {
			once.Do(func() { log.Printf("tile-changed: %v (the app's card refreshes when pulled)", err) })
		}
	}
}
