package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type tellLog struct {
	sent []xbin.UserNotification
	back []string // "<person> <kind>"
}

func (l *tellLog) take() []xbin.UserNotification { s := l.sent; l.sent = nil; return s }

func withTell(s *srv) *tellLog {
	l := &tellLog{}
	s.tell = &teller{sync: true, was: map[string]string{}, wait: func(time.Duration) {},
		send: func(_ context.Context, n xbin.UserNotification) error { l.sent = append(l.sent, n); return nil },
		resolve: func(_ context.Context, user, ref string) error {
			l.back = append(l.back, user+" "+ref[strings.LastIndex(ref, "-")+1:])
			return nil
		}}
	return l
}

// What a person is told of: nothing until they say so; then what waits for
// them, once, and a button only where the words say all of what it does.
func TestTell(t *testing.T) {
	ee := newEvEnv(t)
	seedMine(ee.env)
	log := withTell(ee.global)
	hook := func(event string, body map[string]any) {
		t.Helper()
		body["repository"] = map[string]any{"id": 55, "full_name": "acme/web", "private": true, "owner": map[string]any{"login": "acme"}}
		body["installation"] = map[string]any{"id": 100}
		b, _ := json.Marshal(body)
		ok(t, ee.hook(event, b), 202)
	}
	user := func(l string) map[string]any { return map[string]any{"login": l, "type": "User"} }
	pull := func(n int, author string) map[string]any {
		return map[string]any{"number": n, "title": "Dark mode", "state": "open", "user": user(author), "head": map[string]any{"sha": shaB, "ref": "x"}, "base": map[string]any{"ref": "main"}}
	}
	asked := func() {
		hook("pull_request", map[string]any{"action": "review_requested", "sender": user("hubot"), "pull_request": pull(2, "hubot"), "requested_reviewer": user("octocat")})
	}
	alice, page := ee.signIn("alice", "octocat").routes(), pageC("alice")
	asked()
	if n := log.take(); len(n) != 0 {
		t.Fatalf("told without having asked for it: %+v", n)
	}
	r := ee.call(alice, page, "GET", "/api/tell", nil)
	if strings.TrimSpace(r.Body.String()) != `{"reviews":false,"mine":false,"comments":false}` {
		t.Fatalf("off until they say so: %s", r.Body)
	}
	ok(t, ee.call(alice, page, "PUT", "/api/tell", map[string]any{"reviews": true, "mine": true, "comments": true}), 200)

	asked()
	n := log.take()
	if len(n) != 1 || n[0].User != "alice" || n[0].Title != "Review asked: Dark mode" || n[0].Body != "acme/web #2, by hubot" || n[0].Link != "#pr=acme/web/2" || len(n[0].Actions) != 0 || !n[0].Needs {
		t.Fatalf("a review asked: %+v", n)
	}
	asked()
	if n = log.take(); len(n) != 0 {
		t.Fatalf("said twice: %+v", n)
	}
	// their own act is no news; their review answers what they were told
	hook("pull_request_review", map[string]any{"action": "submitted", "sender": user("octocat"), "pull_request": pull(2, "hubot"), "review": map[string]any{"id": 1, "state": "approved"}})
	if len(log.take()) != 0 || !slices.Contains(log.back, "alice review") {
		t.Fatalf("reviewed: %v", log.back)
	}
	asked()
	if len(log.take()) != 1 {
		t.Fatal("asked again after they reviewed it: news")
	}

	// a comment on theirs: all of it, and a reply; a long one is cut, and has none; a bot's is noise
	say := func(by, words string) {
		hook("issue_comment", map[string]any{"action": "created", "sender": map[string]any{"login": by, "type": map[bool]string{true: "Bot", false: "User"}[strings.HasSuffix(by, "[bot]")]},
			"issue": map[string]any{"number": 1, "title": "Retry", "user": user("octocat"), "pull_request": map[string]any{"url": "x"}}, "comment": map[string]any{"id": 5, "body": words}})
	}
	say("hubot", "Why three?")
	n = log.take()
	if len(n) != 1 || n[0].Title != "hubot: Retry" || n[0].Body != "Why three?" || len(n[0].Actions) != 1 || n[0].Actions[0].Input == nil || n[0].Actions[0].Path != "api/comment" {
		t.Fatalf("a comment: %+v", n)
	}
	// the press: the tile's own API, as the person
	b := n[0].Actions[0].Body.(map[string]any)
	b["text"] = "One would do"
	ok(t, ee.call(alice, page, "POST", "/"+n[0].Actions[0].Path, b), 201)
	say("hubot", strings.Repeat("long ", 100))
	if n = log.take(); len(n) != 1 || len(n[0].Actions) != 0 || !strings.HasSuffix(n[0].Body, "…") {
		t.Fatalf("a long comment: %+v", n)
	}
	say("octocat", "mine")
	say("codecov[bot]", "62%")
	if n = log.take(); len(n) != 0 {
		t.Fatalf("their own words, a bot's: %+v", n)
	}

	// checks ended: failed, with a rerun only where one is offered
	suite := func() {
		ee.clock.advance(6 * time.Second)
		hook("check_suite", map[string]any{"action": "completed", "sender": user("hubot"), "check_suite": map[string]any{"id": 1, "head_sha": shaB, "conclusion": "failure",
			"pull_requests": []any{map[string]any{"number": 1, "base": map[string]any{"repo": map[string]any{"id": 55}}}}}})
	}
	set := func(name, status, conclusion string) {
		ee.gh.mu.Lock()
		ee.gh.ci.checkRuns[shaB] = []map[string]any{{"id": 9, "name": "test", "status": "completed", "conclusion": "success"}, {"id": 10, "name": name, "status": status, "conclusion": conclusion}}
		ee.gh.mu.Unlock()
	}
	set("lint", "in_progress", "")
	suite()
	if n = log.take(); len(n) != 0 {
		t.Fatalf("something still runs: %+v", n)
	}
	set("lint", "completed", "failure")
	suite()
	n = log.take()
	if len(n) != 1 || !strings.HasPrefix(n[0].Title, "Checks failed: ") || n[0].Body != "lint\nacme/web #1" || len(n[0].Actions) != 0 {
		t.Fatalf("failed: %+v", n)
	}
	// green again, no approval yet: that isn't so any more
	log.back = nil
	set("lint", "completed", "success")
	suite()
	if len(log.take()) != 0 || !slices.Contains(log.back, "alice state") {
		t.Fatalf("green again: %v", log.back)
	}

	// approved and green: a merge, of that commit
	ee.gh.mu.Lock()
	ee.gh.ci.reviews["acme/web|1"] = []map[string]any{{"id": 1, "state": "APPROVED", "user": user("hubot"), "submitted_at": "2026-10-03T11:30:00Z"}}
	ee.gh.mu.Unlock()
	hook("pull_request_review", map[string]any{"action": "submitted", "sender": user("hubot"), "pull_request": pull(1, "octocat"), "review": map[string]any{"id": 1, "state": "approved"}})
	n = log.take()
	if len(n) != 1 || !strings.HasPrefix(n[0].Title, "Ready to merge: Retry") || n[0].Body != "acme/web #1 into main, approved by hubot, 2 checks passed" || len(n[0].Actions) != 1 || n[0].Actions[0].Path != "api/pull/merge" {
		t.Fatalf("ready: %+v", n)
	}
	ok(t, ee.call(alice, page, "POST", "/"+n[0].Actions[0].Path, n[0].Actions[0].Body), 200)
	if len(ee.gh.ci.merges) != 1 {
		t.Fatal("the button merged nothing")
	}

	// a repo they can no longer read is told of no more; nor is anything once they forget their sign-in
	ee.gh.mu.Lock()
	ee.gh.collab["acme/web|octocat"] = "none"
	ee.gh.mu.Unlock()
	ee.global.dropAccess("octocat", "", "")
	say("hubot", "secret")
	if n = log.take(); len(n) != 0 {
		t.Fatalf("a repo they can't read: %+v", n)
	}
	ok(t, ee.call(alice, page, "DELETE", "/scm/signin", nil), 204)
	if keys, _ := ee.global.state.List("tell/"); len(keys) != 0 {
		t.Fatalf("forgotten: %v", keys)
	}
}
