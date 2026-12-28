// tell.go — telling a person that something on GitHub waits for them, by a
// notification they can answer where it stands. The global instance hears
// GitHub's webhooks and knows which xbin person is which login (relay.go);
// each person says in the tile's view what they want to be told of, nothing
// until they do. What they are told, one of a kind for each pull request, and
// what ends it — it stands in front of them until then
// (docs/protocol/notifications.md), wherever the thing is done:
//
//	review   their review was asked: they reviewed it, it is asked no more
//	failed   theirs fails its checks (Run again): they pass; new commits
//	changes  changes are asked of theirs: whoever asked approves, or takes the review back; new commits
//	ready    theirs is approved and green (Merge): it no longer is; merged. Approved, but held up otherwise: quiet
//	talk     someone wrote on theirs (Reply, where all of it is shown): they wrote back
//
// and any of them when it is closed, or the person no longer wants to be told
// of that. What GitHub says decides, never what this process remembers.
//
// A button is there only where the words say all of what it does: never an
// approval, which wants the change read. It calls the tile's own API as the
// person, in their partition (acts.go): the merge and the rerun name the
// commit the words were about, so a push since makes them nothing.
//
// A private repo is told of only while the person can read it (as events
// are, subs.go), and only what the policy lets the tile read is read.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// tellMine are what a person's own pull request is, one at a time.
var tellMine = []string{tellFailed, tellChanges, tellReady}

const (
	tellReview  = "review"
	tellFailed  = "failed"
	tellChanges = "changes"
	tellReady   = "ready"
	tellTalk    = "talk"
	tellState   = "state" // failed, changes and ready under one name, before they had each their own end

	tellAtWork = 4   // at once
	tellWaits  = 200 // more than this waiting, and what only tells is left out
	tellWords  = 280 // characters of a comment shown; a longer one is cut, and has no Reply
)

// tellPrefs is what a person is told of (state "tell/<person>" at global).
type tellPrefs struct {
	Reviews  bool `json:"reviews"`  // their review is asked
	Mine     bool `json:"mine"`     // theirs: failing, changes asked, ready to merge
	Comments bool `json:"comments"` // someone answers on theirs
}

type tellRec struct {
	tellPrefs
	PID string `json:"pid"`
}

func tellKey(person string) string { return "tell/" + person }

func init() {
	wipePerson = append(wipePerson, func(s *srv, person string) {
		s.untell(person, tellPrefs{})
		_ = s.state.Delete(tellKey(person))
	})
}

// teller sends and takes back notifications (xbind's), a few at a time and
// never in a request's way.
type teller struct {
	send    func(ctx context.Context, n xbin.UserNotification) error
	resolve func(ctx context.Context, user, ref string) error
	wait    func(time.Duration) // between two looks at what GitHub still works out
	sync    bool                // tests: in line

	sem   chan struct{}
	mu    sync.Mutex
	was   map[string]string        // ref → what was last said (the commit and the state), so it is said once
	lines map[string]chan struct{} // what (a pull request) → closed once the last that was asked about it is over
	waits int
}

func newTeller() *teller {
	return &teller{
		send:    xbin.NotifyUserWith,
		resolve: func(ctx context.Context, user, ref string) error { return xbin.ResolveNotification(ctx, user, ref, "") },
		wait:    time.Sleep, sem: make(chan struct{}, tellAtWork), was: map[string]string{},
	}
}

// run does f after the request, a few at once. What is asked about one thing
// (a pull request) goes one after another, in the order GitHub told of it: a
// slow look at one that is merged meanwhile never tells of it after its end,
// where nothing would end it again. ends: f may end something, and is never
// left out; what only tells is, when far too much waits.
func (t *teller) run(what string, ends bool, f func(ctx context.Context), limit time.Duration) {
	do := func() {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		f(ctx)
	}
	if t.sync {
		do()
		return
	}
	mine := make(chan struct{})
	t.mu.Lock()
	if !ends && t.waits >= tellWaits {
		t.mu.Unlock()
		log.Printf("notifications: %d wait already, one left out", tellWaits)
		return
	}
	if t.lines == nil {
		t.lines = map[string]chan struct{}{}
	}
	before := t.lines[what]
	t.lines[what] = mine
	t.waits++
	t.mu.Unlock()
	go func() {
		defer func() {
			t.mu.Lock()
			if t.lines[what] == mine {
				delete(t.lines, what)
			}
			t.waits--
			t.mu.Unlock()
			close(mine)
		}()
		if before != nil {
			<-before
		}
		t.sem <- struct{}{}
		defer func() { <-t.sem }()
		do()
	}()
}

// tellAbout is the line (run) of what is asked about one pull request or issue.
func tellAbout(repo string, n int) string { return strings.ToLower(repo) + "#" + strconv.Itoa(n) }

// once says whether ref was not yet told in these words.
func (t *teller) once(ref, words string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if was, ok := t.was[ref]; ok && was == words {
		return false
	}
	if len(t.was) > 2000 {
		t.was = map[string]string{}
	}
	t.was[ref] = words
	return true
}

// forget: what ref said is over for person ("" everyone).
func (t *teller) forget(person, ref string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.was {
		if who, r, _ := strings.Cut(k, " "); r == ref && (person == "" || who == person) {
			delete(t.was, k)
		}
	}
}

// said are the refs of what person was told, of the kinds want takes.
func (t *teller) said(person string, want func(kind string) bool) (refs []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.was {
		if who, ref, _ := strings.Cut(k, " "); who == person && want(ref[strings.LastIndex(ref, "-")+1:]) {
			refs = append(refs, ref)
		}
	}
	return refs
}

// tellRef names what was told of a pull request (a CollapseID: no slash, at
// most 64 characters, so the repo is a hash).
func tellRef(repo string, n int, kind string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(repo)))
	return "gh-" + hex.EncodeToString(sum[:8]) + "-" + strconv.Itoa(n) + "-" + kind
}

// handleRelayTell is a person's own switches (GET, PUT).
func (s *srv) handleRelayTell(w http.ResponseWriter, r *http.Request, c who) {
	s.relayStart(c)
	var rec tellRec
	if r.Method == http.MethodPut {
		if err := readBody(r, &rec.tellPrefs); err != nil {
			fail(w, err)
			return
		}
		s.untell(c.person, rec.tellPrefs)
		rec.PID = c.pid
		var err error
		if rec.tellPrefs == (tellPrefs{}) {
			err = s.state.Delete(tellKey(c.person))
		} else {
			err = s.state.Put(tellKey(c.person), rec)
		}
		if err != nil {
			fail(w, err)
			return
		}
	} else if s.state.Get(tellKey(c.person), &rec) != nil || rec.PID != c.pid {
		rec = tellRec{}
	}
	writeJSON(w, http.StatusOK, rec.tellPrefs)
}

// told are the xbin people who are this GitHub login and want to be told.
func (s *srv) told(login string, want func(tellPrefs) bool) (people []string) {
	if login == "" {
		return nil
	}
	keys, err := s.state.List(tellKey(""))
	if err != nil {
		return nil
	}
	for _, k := range keys {
		person := strings.TrimPrefix(k, tellKey(""))
		var rec tellRec
		id := s.ident(person)
		if s.state.Get(k, &rec) == nil && id != nil && id.PID == rec.PID && strings.EqualFold(id.Login, login) && want(rec.tellPrefs) {
			people = append(people, person)
		}
	}
	return people
}

// tellHook looks at one webhook: whom it concerns, and whether what they
// were told still stands.
func (s *srv) tellHook(ghEvent string, h *ghHook) {
	if s.tell == nil || h.Repository == nil || !validRepo(h.Repository.FullName) {
		return
	}
	repo, private := h.Repository.FullName, h.Repository.Private
	by := ""
	bot := false
	if h.Sender != nil {
		by, bot = cleanLogin(h.Sender.Login), h.Sender.Type == "Bot"
	}
	tells := func(n int, f func(ctx context.Context)) { s.tell.run(tellAbout(repo, n), false, f, time.Minute) }
	ends := func(n int, f func(ctx context.Context)) { s.tell.run(tellAbout(repo, n), true, f, time.Minute) }
	switch p := h.PullRequest; {
	case ghEvent == "pull_request" && p != nil && h.Action == "review_requested" && h.RequestedReviewer != nil:
		login := cleanLogin(h.RequestedReviewer.Login)
		if strings.EqualFold(login, by) {
			return
		}
		tells(p.Number, func(ctx context.Context) {
			s.say(ctx, login, repo, private, p.Number, tellReview, p.Head.SHA, func(t tellPrefs) bool { return t.Reviews }, xbin.UserNotification{
				Title: "Review asked: " + cleanName(p.Title, titleMax), Body: fmt.Sprintf("%s #%d, by %s", repo, p.Number, cleanLogin(p.User.Login)), Needs: true})
		})
	case ghEvent == "pull_request" && p != nil && (h.Action == "review_request_removed" && h.RequestedReviewer != nil):
		ends(p.Number, func(ctx context.Context) {
			s.unsay(ctx, cleanLogin(h.RequestedReviewer.Login), repo, p.Number, tellReview)
		})
	case ghEvent == "pull_request" && p != nil && h.Action == "closed":
		ends(p.Number, func(ctx context.Context) {
			s.over(ctx, "", repo, p.Number, append([]string{tellReview, tellTalk}, tellMine...)...)
		})
	case ghEvent == "pull_request" && p != nil && h.Action == "synchronize":
		ends(p.Number, func(ctx context.Context) { s.over(ctx, "", repo, p.Number, tellMine...) })
	case ghEvent == "pull_request_review" && p != nil && h.Action == "dismissed":
		ends(p.Number, func(ctx context.Context) { s.tellHowItStands(ctx, repo, private, p.Number) })
	case ghEvent == "pull_request_review" && p != nil && h.Review != nil && h.Action == "submitted":
		author, state := cleanLogin(p.User.Login), cleanWord(strings.ToLower(h.Review.State))
		ends(p.Number, func(ctx context.Context) {
			s.unsay(ctx, by, repo, p.Number, tellReview)
			if strings.EqualFold(author, by) {
				s.unsay(ctx, by, repo, p.Number, tellTalk) // (a reply on a line comes as a review of theirs)
				return
			}
			words := cleanText(h.Review.Body, bodyMax)
			switch {
			case state == "changes_requested":
				s.sayMine(ctx, author, repo, private, p.Number, tellChanges, p.Head.SHA, xbin.UserNotification{
					Title: by + " asks for changes: " + cleanName(p.Title, titleMax), Body: strings.TrimSpace(cut(words) + "\n" + fmt.Sprintf("%s #%d", repo, p.Number)), Needs: true, Person: by})
			case state == "approved":
				s.tellHowItStands(ctx, repo, private, p.Number)
			case strings.TrimSpace(words) != "" && !bot:
				s.talk(ctx, author, by, repo, private, p.Number, "", cleanName(p.Title, titleMax), words, "")
			}
		})
	case (ghEvent == "issue_comment" || ghEvent == "pull_request_review_comment") && h.Action == "created" && h.Comment != nil && !bot:
		n, title, author, reply, link := 0, "", "", "", ""
		if h.Issue != nil {
			n, title, author = h.Issue.Number, h.Issue.Title, h.Issue.User.Login
			if pr := string(h.Issue.PullRequest); pr == "" || pr == "null" {
				link = fmt.Sprintf("#issue=%s/%d", repo, n)
			}
		} else if p != nil {
			n, title, author, reply = p.Number, p.Title, p.User.Login, "rc:"+idStr(h.Comment.ID)
		}
		if n <= 0 {
			return
		}
		if strings.EqualFold(author, by) { // they wrote back, here or on GitHub
			ends(n, func(ctx context.Context) { s.unsay(ctx, by, repo, n, tellTalk) })
			return
		}
		tells(n, func(ctx context.Context) {
			s.talk(ctx, cleanLogin(author), by, repo, private, n, link, cleanName(title, titleMax), cleanText(h.Comment.Body, bodyMax), reply)
		})
	case ghEvent == "check_suite" && h.CheckSuite != nil && h.Action == "completed":
		for i, pr := range h.CheckSuite.PullRequests {
			if i < 3 && pr.Number > 0 && pr.Base.in(h.Repository.ID) {
				ends(pr.Number, func(ctx context.Context) { s.tellHowItStands(ctx, repo, private, pr.Number) })
			}
		}
	}
}

// cut is a comment's words as a notification shows them.
func cut(t string) string {
	t = strings.TrimSpace(t)
	if r := []rune(t); len(r) > tellWords {
		return string(r[:tellWords]) + "…"
	}
	return t
}

// talk: someone said something on a pull request of theirs, or an issue
// (link: where that is).
func (s *srv) talk(ctx context.Context, author, by, repo string, private bool, n int, link, title, words, reply string) {
	if by == "" || strings.TrimSpace(words) == "" {
		return
	}
	shown := cut(words)
	note := xbin.UserNotification{Title: by + ": " + title, Body: shown, Link: link, Person: by} // (their message)
	if shown == strings.TrimSpace(words) {                                                       // all of it: it can be answered from here
		body := map[string]any{"repo": repo, "number": n}
		if reply != "" {
			body["replyTo"] = reply
		}
		note.Actions = []xbin.NotificationAction{{ID: "reply", Label: "Reply…", Icon: "reply", Path: "api/comment", Body: body,
			Input: &xbin.NotificationInput{Placeholder: "Comment on #" + strconv.Itoa(n), Button: "Comment"}}}
	}
	s.say(ctx, author, repo, private, n, tellTalk, "", func(t tellPrefs) bool { return t.Comments }, note)
}

// tellHowItStands reads a pull request whose checks ended or that was
// approved, as the tile's own bot, and tells its author what they have to
// do about it, if anything: only once nothing runs any more.
func (s *srv) tellHowItStands(ctx context.Context, repo string, private bool, n int) {
	if !s.policy().botRepoAllowed(repo) {
		return
	}
	a, err := s.instAuth(ctx, ownerOf(repo), nameOf(repo), "read")
	if err != nil {
		return
	}
	var g ghPull
	read := func() bool {
		_, err := s.gh.call(ctx, a, http.MethodGet, s.repoBase(repo)+"/pulls/"+strconv.Itoa(n), nil, &g)
		return err == nil
	}
	mine := func(t tellPrefs) bool { return t.Mine }
	if !read() || g.State != "open" || g.Draft || len(s.told(cleanLogin(g.User.Login), mine)) == 0 {
		return
	}
	checks, err := s.checksAt(ctx, a, repo, g.Head.SHA)
	if err != nil {
		return
	}
	author, title := cleanLogin(g.User.Login), cleanName(g.Title, titleMax)
	where := fmt.Sprintf("%s #%d", repo, n)
	at := map[string]any{"repo": repo, "number": n, "sha": g.Head.SHA}
	v := checksOf(checks, nil)
	var failed []string
	for _, k := range v.List {
		switch {
		case (k.State == "running" || k.State == "queued") && !strings.HasPrefix(k.ID, "status:"):
			return // the rest may still fail, or pass
		case k.State == "failed":
			failed = append(failed, k.Name)
		}
	}
	if len(failed) > 0 {
		names := strings.Join(failed[:min(3, len(failed))], ", ")
		if len(failed) > 3 {
			names += fmt.Sprintf(" and %d more", len(failed)-3)
		}
		note := xbin.UserNotification{Title: "Checks failed: " + title, Body: names + "\n" + where, Needs: true}
		if s.public().Rerun && len(failedRuns(checks)) > 0 {
			note.Actions = []xbin.NotificationAction{{ID: "rerun", Label: "Run failed checks again", Icon: "refresh", Path: "api/pull/rerun", Body: at}}
		}
		s.sayMine(ctx, author, repo, private, n, tellFailed, g.Head.SHA+" "+names, note)
		return
	}
	s.unsay(ctx, author, repo, n, tellFailed) // green again
	thread, err := s.timelineAs(ctx, a, repo, n, 0)
	if err != nil {
		return
	}
	people, sum := reviewers(&g, thread)
	if sum != "changes" {
		s.unsay(ctx, author, repo, n, tellChanges)
	}
	if sum != "approved" || v.State == "pending" {
		s.unsay(ctx, author, repo, n, tellReady) // nothing for them to do yet
		return
	}
	for i := 0; i < 3 && g.Mergeable == nil; i++ { // GitHub works it out after each change
		s.tell.wait(3 * time.Second)
		if !read() {
			return
		}
	}
	by := ""
	for _, p := range people {
		if p.State == "approved" {
			by = p.Login
		}
	}
	words := "approved by " + by
	if v.OK > 0 {
		words += fmt.Sprintf(", %d checks passed", v.OK)
	}
	if g.Mergeable == nil || !*g.Mergeable || (g.MergeableState != "clean" && g.MergeableState != "has_hooks") {
		s.sayMine(ctx, author, repo, private, n, tellReady, g.Head.SHA+" approved", xbin.UserNotification{Title: "Approved: " + title, Body: where + ", " + words, Level: xbin.NotificationQuiet})
		return
	}
	s.sayMine(ctx, author, repo, private, n, tellReady, g.Head.SHA+" ready", xbin.UserNotification{Title: "Ready to merge: " + title,
		Body: fmt.Sprintf("%s into %s, %s", where, cleanBranch(g.Base.Ref), words), Needs: true,
		Actions: []xbin.NotificationAction{{ID: "merge", Label: "Merge #" + strconv.Itoa(n), Icon: "branch", Destructive: true, Path: "api/pull/merge", Body: at}}})
}

// say sends one notification to the people a login is, once for the same
// words of the same commit (state ""): always.
func (s *srv) say(ctx context.Context, login, repo string, private bool, n int, kind, state string, want func(tellPrefs) bool, note xbin.UserNotification) {
	for _, person := range s.told(login, want) {
		if private {
			if perm, err := s.personRead(ctx, login, repo, false); err != nil || perm == "none" {
				return
			}
		}
		ref := tellRef(repo, n, kind)
		if !s.tell.once(person+" "+ref, state) && state != "" {
			continue
		}
		note.User, note.CollapseID, note.Kind = person, ref, "github"
		if note.Link == "" {
			note.Link = fmt.Sprintf("#pr=%s/%d", repo, n)
		}
		note.Group, note.GroupTitle = "repo="+tellRef(repo, 0, "")[3:19], repo
		if err := s.tell.send(ctx, note); err != nil {
			log.Printf("notify: %v", err)
		}
		if !slices.Contains(s.told(login, want), person) { // no longer wanted, as it went out (untell)
			s.over(ctx, person, repo, n, kind)
		}
	}
}

// sayMine is say for what a person's own pull request is now: what it was
// before is over.
func (s *srv) sayMine(ctx context.Context, login, repo string, private bool, n int, kind, state string, note xbin.UserNotification) {
	for _, k := range tellMine {
		if k != kind {
			s.unsay(ctx, login, repo, n, k)
		}
	}
	s.say(ctx, login, repo, private, n, kind, state, func(t tellPrefs) bool { return t.Mine }, note)
}

// unsay: what a login was told of a pull request, of these kinds, is over.
func (s *srv) unsay(ctx context.Context, login, repo string, n int, kinds ...string) {
	for _, person := range s.told(login, func(tellPrefs) bool { return true }) {
		s.over(ctx, person, repo, n, kinds...)
	}
}

// over is unsay for a person ("": for everyone it was told to).
func (s *srv) over(ctx context.Context, person, repo string, n int, kinds ...string) {
	mine := false
	for _, k := range kinds {
		mine = mine || slices.Contains(tellMine, k)
	}
	if mine {
		kinds = append(slices.Clone(kinds), tellState)
	}
	for _, k := range kinds {
		ref := tellRef(repo, n, k)
		s.tell.forget(person, ref) // the same again is news again
		_ = s.tell.resolve(ctx, person, ref)
	}
}

// untell: a person no longer wants to be told of some of it: what of that
// this process told them is over.
func (s *srv) untell(person string, want tellPrefs) {
	if s.tell == nil {
		return
	}
	off := map[string]bool{tellReview: !want.Reviews, tellTalk: !want.Comments}
	for _, k := range tellMine {
		off[k] = !want.Mine
	}
	refs := s.tell.said(person, func(kind string) bool { return off[kind] })
	if len(refs) == 0 {
		return
	}
	s.tell.run("person "+person, true, func(ctx context.Context) {
		for _, ref := range refs {
			s.tell.forget(person, ref)
			_ = s.tell.resolve(ctx, person, ref)
		}
	}, time.Minute)
}
