// card.go — what the tile's card on the xbin app's mobile screens reads
// (card.js, docs/native.md §The control kit): GET /api/card, one small
// answer under an ETag (an unchanged one is a 304) — the App's state, the
// person's GitHub sign-in and, in their partition while signed in, their
// open pull requests (authored, assigned, review-requested, mentioned:
// GitHub's `involves:`) with each one's checks and review, read with their
// own sign-in in ONE GraphQL search and kept cardTTL, so cards reloading
// together cost GitHub one query. The changed signal: the global instance
// calls xbind's tile-changed when a webhook brings a pull request, a
// review or a finished check run (every card revalidates; each partition
// answers from its kept search until cardTTL passes), a person's partition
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

// cardTTL is how long a person's search is kept; cardPulls how many it reads.
const (
	cardTTL   = 20 * time.Second
	cardPulls = 8
)

const cardQuery = `query cardPulls($q: String!, $n: Int!) {
  search(query: $q, type: ISSUE, first: $n) {
    issueCount
    nodes { ... on PullRequest {
      number title url isDraft updatedAt reviewDecision
      author { login }
      repository { nameWithOwner }
      commits(last: 1) { nodes { commit { statusCheckRollup { state
        contexts(first: 30) { totalCount nodes { __typename
          ... on CheckRun { name status conclusion }
          ... on StatusContext { context state } } } } } } }
    } }
  }
}`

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
	Open       int        `json:"open"` // all their open pull requests (the list stops at cardPulls)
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
			if pulls, open, err := s.cardPulls(r.Context(), id.Login); err != nil {
				v.PullsError = errWords(err)
			} else {
				v.Pulls, v.Open = pulls, open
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

type cardPullsEntry struct {
	pulls []cardPull
	open  int
}

// cardPulls is the person's open pull requests, newest first, kept cardTTL.
func (s *srv) cardPulls(ctx context.Context, login string) ([]cardPull, int, error) {
	if v, ok := s.cardC.get(login, s.now(), cardTTL); ok {
		e := v.(cardPullsEntry)
		return e.pulls, e.open, nil
	}
	var d struct {
		Search struct {
			IssueCount int `json:"issueCount"`
			Nodes      []struct {
				Number         int    `json:"number"`
				Title          string `json:"title"`
				URL            string `json:"url"`
				IsDraft        bool   `json:"isDraft"`
				UpdatedAt      string `json:"updatedAt"`
				ReviewDecision string `json:"reviewDecision"`
				Author         *struct {
					Login string `json:"login"`
				} `json:"author"`
				Repository *struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							Rollup *struct {
								State    string `json:"state"`
								Contexts struct {
									TotalCount int `json:"totalCount"`
									Nodes      []struct {
										Type       string `json:"__typename"`
										Name       string `json:"name"`
										Status     string `json:"status"`
										Conclusion string `json:"conclusion"`
										Context    string `json:"context"`
										State      string `json:"state"`
									} `json:"nodes"`
								} `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"nodes"`
		} `json:"search"`
	}
	q := "is:pr is:open archived:false sort:updated-desc involves:" + login
	err := s.asPersonDo(ctx, func(a ghAuth) error {
		return s.gh.graphql(ctx, a, s.apiBase(), cardQuery, map[string]any{"q": q, "n": cardPulls}, &d)
	})
	if err != nil {
		return nil, 0, err
	}
	out := []cardPull{}
	for _, n := range d.Search.Nodes {
		if n.Repository == nil || n.Number == 0 || !validRepo(n.Repository.NameWithOwner) {
			continue // not a pull request (search answers issues too), or nothing to name
		}
		p := cardPull{Repo: n.Repository.NameWithOwner, Number: n.Number, Title: clipText(n.Title, 200), Draft: n.IsDraft,
			Review: map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes", "REVIEW_REQUIRED": "required"}[n.ReviewDecision],
			Checks: cardChecks{State: "none"}}
		if safeLink(n.URL) {
			p.URL = n.URL
		}
		if n.Author != nil {
			p.Author = n.Author.Login
		}
		if t, err := time.Parse(time.RFC3339, n.UpdatedAt); err == nil {
			p.Updated = t.UnixMilli()
		}
		if cs := n.Commits.Nodes; len(cs) > 0 && cs[0].Commit.Rollup != nil {
			ro := cs[0].Commit.Rollup
			p.Checks.State = map[string]string{"SUCCESS": "success", "FAILURE": "failure", "ERROR": "failure", "PENDING": "pending", "EXPECTED": "pending"}[ro.State]
			if p.Checks.State == "" {
				p.Checks.State = "pending"
			}
			p.Checks.Total = ro.Contexts.TotalCount
			for _, x := range ro.Contexts.Nodes {
				name := x.Name
				if x.Type == "StatusContext" {
					name = x.Context
				}
				switch {
				case x.Conclusion == "SUCCESS" || x.Conclusion == "NEUTRAL" || x.Conclusion == "SKIPPED" || x.State == "SUCCESS":
					p.Checks.Passed++
				case x.Conclusion == "FAILURE" || x.Conclusion == "TIMED_OUT" || x.Conclusion == "CANCELLED" || x.Conclusion == "ACTION_REQUIRED" ||
					x.Conclusion == "STARTUP_FAILURE" || x.State == "FAILURE" || x.State == "ERROR":
					if len(p.Checks.Failing) < 5 {
						p.Checks.Failing = append(p.Checks.Failing, clipText(name, 80))
					}
				}
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	s.cardC.put(login, cardPullsEntry{pulls: out, open: max(d.Search.IssueCount, len(out))}, s.now())
	return out, max(d.Search.IssueCount, len(out)), nil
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
