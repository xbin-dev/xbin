// inbox.go — a person's own inbox on GitHub, for the tile's own view in the
// xbin app (native.js) and its card: their open pull requests, the ones that
// ask for their review, their issues, and which of them wait for them —
// read with their own sign-in in ONE GraphQL query and kept inboxTTL. Only
// the person's own page in their own partition reaches these routes
// (mineGuard): never a bound consumer (the contract is /scm/*, which these
// don't change), never the bot, never an agent acting for the person.
//
// What is new since they last looked is theirs too: state "seen" of their
// partition.
package main

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// inboxTTL is how long the person's search is kept; inboxEach how many of
// each kind it reads; seenMax how many "seen" marks are kept.
const (
	inboxTTL  = 20 * time.Second
	inboxEach = 40
	seenMax   = 500
)

// What an item waits for the person to do.
const (
	waitsReview   = "review"   // their review was asked
	waitsChanges  = "changes"  // a reviewer asked for changes on theirs
	waitsFailing  = "failing"  // theirs fails its checks
	waitsConflict = "conflict" // theirs can't be merged: it conflicts
	waitsMerge    = "merge"    // theirs is approved and green
)

const inboxQuery = `query inbox($mine: String!, $asked: String!, $issues: String!, $n: Int!) {
  mine: search(query: $mine, type: ISSUE, first: $n) { issueCount nodes { ...pull } }
  asked: search(query: $asked, type: ISSUE, first: $n) { issueCount nodes { ...pull } }
  issues: search(query: $issues, type: ISSUE, first: $n) { issueCount nodes { ... on Issue {
    number title url updatedAt author { login } repository { nameWithOwner } comments { totalCount }
    assignees(first: 10) { nodes { login } } labels(first: 5) { nodes { name } } } } }
}
fragment pull on PullRequest {
  number title url isDraft updatedAt reviewDecision mergeable additions deletions changedFiles
  author { login }
  repository { nameWithOwner }
  comments { totalCount }
  latestOpinionatedReviews(first: 10) { nodes { state } }
  commits(last: 1) { nodes { commit { statusCheckRollup { state
    contexts(first: 30) { totalCount nodes { __typename
      ... on CheckRun { name status conclusion }
      ... on StatusContext { context state } } } } } } }
}`

// inboxItem is one open pull request or issue of the person's.
type inboxItem struct {
	Kind     string      `json:"kind"` // pull | issue
	Repo     string      `json:"repo"`
	Number   int         `json:"number"`
	Title    string      `json:"title"`
	URL      string      `json:"url,omitempty"`
	Author   string      `json:"author,omitempty"`
	Updated  int64       `json:"updated"`
	Comments int         `json:"comments,omitempty"`
	Labels   []string    `json:"labels,omitempty"`
	Draft    bool        `json:"draft,omitempty"`
	Review   string      `json:"review,omitempty"` // approved | changes | required | ""
	Checks   *cardChecks `json:"checks,omitempty"`
	Add      int         `json:"add,omitempty"`
	Del      int         `json:"del,omitempty"`
	Files    int         `json:"files,omitempty"`
	Mine     bool        `json:"mine,omitempty"`     // the person wrote it
	Asked    bool        `json:"asked,omitempty"`    // their review was asked
	Assigned bool        `json:"assigned,omitempty"` // an issue of theirs to do
	Waits    string      `json:"waits,omitempty"`    // what it waits for them to do ("" nothing)
	Unread   bool        `json:"unread,omitempty"`   // moved since they last looked
}

func (i *inboxItem) key() string { return strings.ToLower(i.Repo) + "#" + strconv.Itoa(i.Number) }

// inboxData is what one read of GitHub answers.
type inboxData struct {
	items []inboxItem // waiting first, then the newest
	pulls int         // all their open pull requests, those asking for their review too
	all   int         // everything open (the list stops at inboxEach of a kind)
}

// inboxView is GET /api/inbox.
type inboxView struct {
	Configured bool        `json:"configured"`
	Signin     string      `json:"signin"` // none | pending | done
	Login      string      `json:"login,omitempty"`
	Items      []inboxItem `json:"items"`
	Waiting    int         `json:"waiting"`
	Total      int         `json:"total"`
	Rerun      bool        `json:"rerun"`
	Error      string      `json:"error,omitempty"`
}

// mineGuard admits the person's own page in their own partition, acting for
// themselves: not a consumer, not someone viewing as them, not their
// workspace agent; and a preview of the page changes nothing.
func (s *srv) mineGuard(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.mode != modeUser {
			fail(w, refuse(refNotFound, "your pull requests and issues are in your own partition of this tile"))
			return
		}
		c := s.classify(r)
		if c.cls != clsPersonPage || c.c.ByAgent() || !contractRole(c.c) {
			fail(w, refuse(refNotAllowed, "only you, in this tile's own page, read and act on your GitHub here"))
			return
		}
		if c.c.Preview && r.Method != http.MethodGet {
			fail(w, refuse(refNotAllowed, "a preview of the page changes nothing on GitHub"))
			return
		}
		h(w, r, c)
	}
}

func (s *srv) handleInbox(w http.ResponseWriter, r *http.Request, c who) {
	v := inboxView{Configured: s.public().Configured, Signin: s.signinWord(), Items: []inboxItem{}, Rerun: s.rerunOffered()}
	if id := s.signedIn(); id != nil {
		v.Login = id.Login
		d, err := s.inbox(r.Context(), id.Login, r.URL.Query().Get("fresh") != "")
		if err != nil {
			v.Error = errWords(err)
		} else {
			v.Items, v.Total = s.markUnread(d.items, !c.c.Preview), d.all
		}
		for _, it := range v.Items {
			if it.Waits != "" {
				v.Waiting++
			}
		}
	}
	writeGET(w, r, v)
}

// gqlPull is a pull request as inboxQuery reads it.
type gqlPull struct {
	Number         int    `json:"number"`
	Title          string `json:"title"`
	URL            string `json:"url"`
	IsDraft        bool   `json:"isDraft"`
	UpdatedAt      string `json:"updatedAt"`
	ReviewDecision string `json:"reviewDecision"`
	Mergeable      string `json:"mergeable"`
	Additions      int    `json:"additions"`
	Deletions      int    `json:"deletions"`
	ChangedFiles   int    `json:"changedFiles"`
	Author         *struct {
		Login string `json:"login"`
	} `json:"author"`
	Repository *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Comments struct {
		TotalCount int `json:"totalCount"`
	} `json:"comments"`
	Reviews struct {
		Nodes []struct {
			State string `json:"state"`
		} `json:"nodes"`
	} `json:"latestOpinionatedReviews"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				Rollup *gqlRollup `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

type gqlRollup struct {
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
}

type gqlIssue struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	UpdatedAt string `json:"updatedAt"`
	Author    *struct {
		Login string `json:"login"`
	} `json:"author"`
	Repository *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Comments struct {
		TotalCount int `json:"totalCount"`
	} `json:"comments"`
	Assignees struct {
		Nodes []struct {
			Login string `json:"login"`
		} `json:"nodes"`
	} `json:"assignees"`
	Labels struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
}

// inbox is the person's open pull requests and issues, the waiting ones
// first, kept inboxTTL (fresh: asked again, at most every two seconds). One
// outside the accounts this tile serves is left out: it can't be opened here.
func (s *srv) inbox(ctx context.Context, login string, fresh bool) (*inboxData, error) {
	ttl := inboxTTL
	if fresh {
		ttl = 2 * time.Second
	}
	if v, ok := s.cardC.get(login, s.now(), ttl); ok {
		return v.(*inboxData), nil
	}
	var d struct {
		Mine struct {
			IssueCount int       `json:"issueCount"`
			Nodes      []gqlPull `json:"nodes"`
		} `json:"mine"`
		Asked struct {
			IssueCount int       `json:"issueCount"`
			Nodes      []gqlPull `json:"nodes"`
		} `json:"asked"`
		Issues struct {
			IssueCount int        `json:"issueCount"`
			Nodes      []gqlIssue `json:"nodes"`
		} `json:"issues"`
	}
	const open = " is:open archived:false sort:updated-desc "
	vars := map[string]any{"mine": "is:pr" + open + "involves:" + login, "asked": "is:pr" + open + "review-requested:" + login,
		"issues": "is:issue" + open + "involves:" + login, "n": inboxEach}
	err := s.asPersonDo(ctx, func(a ghAuth) error {
		return s.gh.graphql(ctx, a, s.apiBase(), inboxQuery, vars, &d)
	})
	if err != nil {
		return nil, err
	}
	pol := s.policy()
	out := &inboxData{pulls: max(d.Mine.IssueCount, len(d.Mine.Nodes))}
	at := map[string]int{}
	add := func(list []gqlPull, asked bool) {
		for i := range list {
			it, ok := pullItem(&list[i], login)
			if !ok || !pol.accountAllowed(ownerOf(it.Repo)) {
				continue
			}
			if k, dup := at[it.key()]; dup {
				out.items[k].Asked = out.items[k].Asked || asked
				continue
			}
			if asked {
				out.pulls++
			}
			it.Asked = asked
			at[it.key()] = len(out.items)
			out.items = append(out.items, it)
		}
	}
	add(d.Mine.Nodes, false)
	add(d.Asked.Nodes, true)
	for i := range out.items {
		out.items[i].Waits = waitsFor(&out.items[i], d.Mine.Nodes)
	}
	out.all = out.pulls + max(d.Issues.IssueCount, len(d.Issues.Nodes))
	for i := range d.Issues.Nodes {
		if it, ok := issueItem(&d.Issues.Nodes[i], login); ok && pol.accountAllowed(ownerOf(it.Repo)) {
			out.items = append(out.items, it)
		}
	}
	sort.SliceStable(out.items, func(i, j int) bool {
		a, b := &out.items[i], &out.items[j]
		if (a.Waits != "") != (b.Waits != "") {
			return a.Waits != ""
		}
		return a.Updated > b.Updated
	})
	s.cardC.put(login, out, s.now())
	return out, nil
}

// waitsFor: what a pull request waits for the person to do.
func waitsFor(it *inboxItem, nodes []gqlPull) string {
	if it.Asked && !it.Mine {
		return waitsReview
	}
	if !it.Mine || it.Draft {
		return ""
	}
	mergeable := ""
	for i := range nodes {
		if nodes[i].Number == it.Number && nodes[i].Repository != nil && nodes[i].Repository.NameWithOwner == it.Repo {
			mergeable = nodes[i].Mergeable
		}
	}
	switch {
	case it.Checks.State == "failure":
		return waitsFailing
	case it.Review == "changes":
		return waitsChanges
	case mergeable == "CONFLICTING":
		return waitsConflict
	case it.Review == "approved" && mergeable == "MERGEABLE" && (it.Checks.State == "success" || it.Checks.State == "none"):
		return waitsMerge
	}
	return ""
}

// pullItem checks and clips what GitHub answered of a pull request; false:
// it names nothing usable (the search answers issues too).
func pullItem(n *gqlPull, login string) (inboxItem, bool) {
	if n.Repository == nil || n.Number <= 0 || !validRepo(n.Repository.NameWithOwner) {
		return inboxItem{}, false
	}
	it := inboxItem{Kind: "pull", Repo: n.Repository.NameWithOwner, Number: n.Number, Title: clipText(n.Title, 200), Draft: n.IsDraft,
		Updated: ghTime(n.UpdatedAt), Comments: n.Comments.TotalCount, Add: n.Additions, Del: n.Deletions, Files: n.ChangedFiles,
		Review: map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes", "REVIEW_REQUIRED": "required"}[n.ReviewDecision],
		Checks: rollup(nil)}
	if safeLink(n.URL) {
		it.URL = n.URL
	}
	if n.Author != nil {
		it.Author = cleanLogin(n.Author.Login)
		it.Mine = strings.EqualFold(it.Author, login)
	}
	if it.Review == "" { // no rule asks for a review here: what the reviewers said all the same
		for _, rv := range n.Reviews.Nodes {
			switch rv.State {
			case "CHANGES_REQUESTED":
				it.Review = "changes"
			case "APPROVED":
				if it.Review == "" {
					it.Review = "approved"
				}
			}
		}
	}
	if cs := n.Commits.Nodes; len(cs) > 0 {
		it.Checks = rollup(cs[0].Commit.Rollup)
	}
	return it, true
}

func issueItem(n *gqlIssue, login string) (inboxItem, bool) {
	if n.Repository == nil || n.Number <= 0 || !validRepo(n.Repository.NameWithOwner) {
		return inboxItem{}, false
	}
	it := inboxItem{Kind: "issue", Repo: n.Repository.NameWithOwner, Number: n.Number, Title: clipText(n.Title, 200),
		Updated: ghTime(n.UpdatedAt), Comments: n.Comments.TotalCount}
	if safeLink(n.URL) {
		it.URL = n.URL
	}
	if n.Author != nil {
		it.Author = cleanLogin(n.Author.Login)
		it.Mine = strings.EqualFold(it.Author, login)
	}
	for _, a := range n.Assignees.Nodes {
		it.Assigned = it.Assigned || strings.EqualFold(a.Login, login)
	}
	for _, l := range n.Labels.Nodes {
		if w := cleanName(l.Name, 60); w != "" && len(it.Labels) < 3 {
			it.Labels = append(it.Labels, w)
		}
	}
	return it, true
}

// rollup is a head commit's checks as the lists show them.
func rollup(ro *gqlRollup) *cardChecks {
	c := &cardChecks{State: "none"}
	if ro == nil {
		return c
	}
	c.State = map[string]string{"SUCCESS": "success", "FAILURE": "failure", "ERROR": "failure", "PENDING": "pending", "EXPECTED": "pending"}[ro.State]
	if c.State == "" {
		c.State = "pending"
	}
	c.Total = ro.Contexts.TotalCount
	for _, x := range ro.Contexts.Nodes {
		name := x.Name
		if x.Type == "StatusContext" {
			name = x.Context
		}
		switch {
		case x.Conclusion == "SUCCESS" || x.Conclusion == "NEUTRAL" || x.Conclusion == "SKIPPED" || x.State == "SUCCESS":
			c.Passed++
		case x.Conclusion == "FAILURE" || x.Conclusion == "TIMED_OUT" || x.Conclusion == "CANCELLED" || x.Conclusion == "ACTION_REQUIRED" ||
			x.Conclusion == "STARTUP_FAILURE" || x.State == "FAILURE" || x.State == "ERROR":
			if len(c.Failing) < 5 {
				c.Failing = append(c.Failing, clipText(name, 80))
			}
		}
	}
	return c
}

// --- what is new since the person looked --------------------------------------------

// seenRec is state "seen": when the person first opened the inbox (nothing
// older is ever new) and when they last looked at an item; -1: they said it
// is still to read.
type seenRec struct {
	Since int64            `json:"since"`
	At    map[string]int64 `json:"at"`
}

func (s *srv) seenMarks() seenRec {
	var rec seenRec
	_ = s.state.Get("seen", &rec)
	if rec.At == nil {
		rec.At = map[string]int64{}
	}
	return rec
}

// markUnread answers the items with what is new marked (a copy: the kept
// ones are everyone's of this read). start: the first look sets the start.
func (s *srv) markUnread(items []inboxItem, start bool) []inboxItem {
	s.seenMu.Lock()
	rec := s.seenMarks()
	if rec.Since == 0 {
		rec.Since = s.now().UnixMilli()
		if start {
			_ = s.state.Put("seen", rec)
		}
	}
	s.seenMu.Unlock()
	out := make([]inboxItem, len(items))
	for i, it := range items {
		at := rec.At[it.key()]
		it.Unread = at < 0 || it.Updated > max(rec.Since, at)
		out[i] = it
	}
	return out
}

// look records that the person saw an item just now (unread: that they
// want it kept as new).
func (s *srv) look(repo string, n int, unread bool) error {
	it := inboxItem{Repo: repo, Number: n}
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	rec := s.seenMarks()
	if rec.Since == 0 {
		rec.Since = s.now().UnixMilli()
	}
	rec.At[it.key()] = s.now().UnixMilli()
	if unread {
		rec.At[it.key()] = -1
	}
	if len(rec.At) > seenMax {
		keys := make([]string, 0, len(rec.At))
		for k := range rec.At {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return rec.At[keys[i]] < rec.At[keys[j]] })
		for _, k := range keys[:len(keys)-seenMax] {
			delete(rec.At, k)
		}
	}
	return s.state.Put("seen", rec)
}

// handleSeen is PUT /api/seen {repo, number, unread?}.
func (s *srv) handleSeen(w http.ResponseWriter, r *http.Request, _ who) {
	var b struct {
		target
		Unread bool `json:"unread"`
	}
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	if err := b.check(); err != nil {
		fail(w, err)
		return
	}
	if err := s.look(b.Repo, b.Number, b.Unread); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// target is the pull request or issue a body names.
type target struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

func (t target) check() error {
	if !validRepo(t.Repo) {
		return refuse(refInvalid, "repo is owner/name")
	}
	if t.Number <= 0 {
		return refuse(refInvalid, "number is a pull request's or an issue's")
	}
	return nil
}
