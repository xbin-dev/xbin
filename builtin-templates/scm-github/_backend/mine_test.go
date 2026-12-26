package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// seedMine: octocat (alice) wrote #1 (green, mergeable) and is asked to
// review hubot's #2; one issue of theirs. hubot is bob.
func seedMine(e *env) {
	f := e.gh
	yes := true
	f.mu.Lock()
	defer f.mu.Unlock()
	f.collab["acme/web|hubot"] = "write"
	f.ci.patch = "@@ -1,3 +1,4 @@\n a\n-b\n+c\n+d"
	f.ci.pulls["acme/web"] = []*fPull{
		{Number: 1, Title: "Retry the delivery\x07 on a 502", Body: "It gave up.\n\ntoken ghp_" + strings.Repeat("A", 36), Head: "feature", HeadSHA: shaB, Base: "main", State: "open", User: "octocat", Mergeable: &yes},
		{Number: 2, Title: "Dark mode", Head: "dark", HeadSHA: strings.Repeat("d", 40), Base: "main", State: "open", User: "hubot", Asked: []string{"octocat"}, Mergeable: &yes},
	}
	f.ci.checkRuns[shaB] = []map[string]any{{"id": 9, "name": "test", "status": "completed", "conclusion": "success", "html_url": "https://github.com/r/9"}}
	f.ci.issues["acme/web"] = []*fIssue{{Number: 7, Title: "Login loops", Body: "On Safari", State: "open", User: "octocat", At: e.clock.now()}}
}

func TestInbox(t *testing.T) {
	e := newEnv(t)
	e.setup()
	seedMine(e)
	alice, page := e.signIn("alice", "octocat").routes(), pageC("alice")
	inbox := func() (v inboxView) {
		t.Helper()
		r := e.call(alice, page, "GET", "/api/inbox?fresh=1", nil)
		ok(t, r, 200)
		decode(t, r, &v)
		return v
	}
	v := inbox()
	if v.Signin != "done" || v.Login != "octocat" || len(v.Items) != 3 || v.Waiting != 1 || v.Total != 3 {
		t.Fatalf("the inbox: %+v", v)
	}
	first := v.Items[0]
	if first.Number != 2 || !first.Asked || first.Waits != waitsReview || first.Unread || first.Mine {
		t.Fatalf("what waits stands first: %+v", first)
	}
	by := map[int]inboxItem{}
	for _, it := range v.Items {
		by[it.Number] = it
	}
	if !by[1].Mine || by[1].Waits != "" || by[1].Checks.State != "success" || by[1].Title != "Retry the delivery  on a 502" || by[1].Files != 2 {
		t.Fatalf("their own: %+v", by[1])
	}
	if by[7].Kind != "issue" || !by[7].Assigned || by[7].Checks != nil || strings.Join(by[7].Labels, "") != "bug" {
		t.Fatalf("the issue: %+v", by[7])
	}

	// approved and green: it waits for its author to merge it
	e.clock.advance(5 * time.Second)
	e.gh.mu.Lock()
	e.gh.ci.reviews["acme/web|1"] = []map[string]any{{"id": 1, "state": "APPROVED", "user": map[string]any{"login": "hubot"}, "submitted_at": "2026-10-03T11:30:00Z"}}
	e.gh.mu.Unlock()
	if v = inbox(); v.Waiting != 2 || v.Items[0].Waits == "" || v.Items[1].Waits == "" || v.Items[2].Number != 7 {
		t.Fatalf("ready to merge: %+v", v.Items)
	}

	// kept as new until it is opened
	ok(t, e.call(alice, page, "PUT", "/api/seen", map[string]any{"repo": "acme/web", "number": 7, "unread": true}), 200)
	unread := func(n int) bool {
		for _, it := range inbox().Items {
			if it.Number == n {
				return it.Unread
			}
		}
		return false
	}
	if !unread(7) || unread(1) {
		t.Fatal("marked to read")
	}
	ok(t, e.call(alice, page, "GET", "/api/issue?repo=acme/web&n=7", nil), 200)
	if unread(7) {
		t.Fatal("opened: read")
	}
	refusal(t, e.call(alice, page, "PUT", "/api/seen", map[string]any{"repo": "../x", "number": 7}), 400, refInvalid)

	// an account the policy no longer serves: not listed, not opened
	e.setPolicy(policy{BotForPeople: "off", BotRepos: []string{"*/*"}, AllowedAccounts: []string{"other"}, AllowRerun: true})
	e.clock.advance(5 * time.Second)
	if v = inbox(); len(v.Items) != 0 || v.Waiting != 0 {
		t.Fatalf("an account not served: %+v", v.Items)
	}
	refusal(t, e.call(alice, page, "GET", "/api/pull?repo=acme/web&n=1", nil), 403, refNotAllowed)
}

// Only the person's own page reaches these: not a consumer of theirs (the
// contract is /scm/*), not someone viewing as them, not their workspace
// agent, not another person, not the shared instance; and a preview of the
// page reads but changes nothing.
func TestMineIsThePersonsAlone(t *testing.T) {
	e := newEnv(t)
	e.setup()
	seedMine(e)
	s := e.signIn("alice", "octocat")
	alice, page := s.routes(), pageC("alice")
	routes := [][2]string{{"GET", "/api/inbox"}, {"GET", "/api/pull?repo=acme/web&n=1"}, {"GET", "/api/pull/files?repo=acme/web&n=1"}, {"GET", "/api/issue?repo=acme/web&n=7"},
		{"GET", "/api/checks/log?repo=acme/web&job=1"}, {"GET", "/api/checks/annotations?repo=acme/web&check=1"}, {"GET", "/api/tell"}, {"PUT", "/api/tell"}, {"PUT", "/api/seen"},
		{"POST", "/api/comment"}, {"POST", "/api/pull/review"}, {"POST", "/api/pull/merge"}, {"POST", "/api/pull/draft"}, {"POST", "/api/pull/rerun"}, {"POST", "/api/state"}}
	viewed := page
	viewed.viewedBy = "bob"
	low := page
	low.role = "reader"
	for _, rt := range routes {
		for name, c := range map[string]caller{"a consumer": personC("alice"), "viewed as": viewed, "bob": pageC("bob"), "a tile": agentC, "ingress": ingress, "no role": low} {
			if r := e.call(alice, c, rt[0], rt[1], map[string]any{}); r.Code != 403 {
				t.Errorf("%s %s by %s: %d %s", rt[0], rt[1], name, r.Code, r.Body)
			}
		}
		req := httptest.NewRequest(rt[0], rt[1], strings.NewReader("{}"))
		page.set(req)
		req.Header.Set("X-XBin-Agent", "xbin/agent")
		w := httptest.NewRecorder()
		alice.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("%s %s by their agent: %d", rt[0], rt[1], w.Code)
		}
		if r := e.call(e.gH, ownerC, rt[0], rt[1], map[string]any{}); r.Code != 404 {
			t.Errorf("%s %s at global: %d", rt[0], rt[1], r.Code)
		}
		if rt[0] != "GET" {
			pv := page
			pv.preview = true
			if r := e.call(alice, pv, rt[0], rt[1], map[string]any{"repo": "acme/web", "number": 1, "sha": shaB, "event": "comment", "body": "x"}); r.Code != 403 {
				t.Errorf("%s %s by a preview: %d", rt[0], rt[1], r.Code)
			}
		}
	}
	// the contract stays as it was: the page has none of its routes but its sign-in, and there is no merge in it
	refusal(t, e.call(alice, page, "GET", "/scm/pulls?repo=acme/web", nil), 403, refNotAllowed)
	refusal(t, e.call(alice, personC("alice"), "PATCH", "/scm/pulls/1", map[string]any{"repo": "acme/web", "state": "merged"}), 400, refInvalid)
	// not signed in: a sign-in to finish, never the bot
	refusal(t, e.call(e.user("bob").routes(), pageC("bob"), "POST", "/api/comment", map[string]any{"repo": "acme/web", "number": 1, "body": "x"}), 409, refSignin)
	if n := len(e.gh.ci.merges) + len(e.gh.ci.comments); n != 0 {
		t.Fatalf("something was done: %v %v", e.gh.ci.merges, e.gh.ci.comments)
	}
}

func TestPullView(t *testing.T) {
	e := newEnv(t)
	e.setup()
	seedMine(e)
	alice, page := e.signIn("alice", "octocat").routes(), pageC("alice")
	pull := func(n string) (v pullView) {
		t.Helper()
		r := e.call(alice, page, "GET", "/api/pull?repo=acme/web&n="+n, nil)
		ok(t, r, 200)
		decode(t, r, &v)
		return v
	}
	v := pull("1")
	if !v.Mine || v.State != "open" || v.Can.Review || !v.Can.Ready || !v.Can.Close || v.Can.Rerun || !v.Merge.Can || strings.Join(v.Merge.Methods, ",") != "merge,squash,rebase" ||
		v.Merge.Default != "merge" || v.Checks.State != "success" || v.Checks.OK != 1 || v.Base.Ref != "main" || v.Head.SHA != shaB {
		t.Fatalf("their own: %+v", v)
	}
	if strings.Contains(v.Body, "ghp_") || !strings.Contains(v.Body, "[redacted]") {
		t.Fatalf("a token in a description: %q", v.Body)
	}
	if v = pull("2"); v.Mine || !v.Can.Review || len(v.People) != 1 || v.People[0] != (reviewer{person: person{Login: "octocat"}, State: "asked"}) {
		t.Fatalf("someone's: %+v", v)
	}

	// the reviews add up to what the last of each says; a comment takes nothing back
	e.gh.mu.Lock()
	who := func(l string) map[string]any { return map[string]any{"login": l, "type": "User"} }
	e.gh.ci.reviews["acme/web|1"] = []map[string]any{
		{"id": 1, "state": "CHANGES_REQUESTED", "user": who("hubot"), "body": "Not yet", "submitted_at": "2026-10-03T10:30:00Z"},
		{"id": 2, "state": "APPROVED", "user": who("hubot"), "submitted_at": "2026-10-03T10:40:00Z"},
		{"id": 3, "state": "COMMENTED", "user": who("hubot"), "body": "Nice", "submitted_at": "2026-10-03T10:50:00Z"},
	}
	e.gh.ci.revComms["acme/web|1"] = []map[string]any{{"id": 44, "user": who("hubot"), "body": "why 3?", "path": "cmd/web/retry.go", "line": 9, "created_at": "2026-10-03T10:20:00Z"}}
	e.gh.ci.pulls["acme/web"][0].Protected = true
	e.gh.ci.checkRuns[shaB] = append(e.gh.ci.checkRuns[shaB], map[string]any{"id": 10, "name": "lint", "status": "in_progress"},
		map[string]any{"id": 11, "name": "e2e", "status": "completed", "conclusion": "failure", "output": map[string]any{"title": "2 of 40 failed"}})
	e.gh.mu.Unlock()
	e.clock.advance(6 * time.Second)
	v = pull("1")
	if v.Review != "approved" || len(v.People) != 1 || v.People[0].State != "approved" || len(v.Thread) != 4 || v.Thread[0].Path != "cmd/web/retry.go" || v.Thread[2].State != "approved" {
		t.Fatalf("the reviews: %q %+v %+v", v.Review, v.People, v.Thread)
	}
	if v.Merge.Can || v.Merge.State != "blocked" || v.RetryAfterMs == 0 {
		t.Fatalf("a rule holds it: %+v", v.Merge)
	}
	if names := v.Checks.List[0].Name + v.Checks.List[1].Name + v.Checks.List[2].Name; names != "e2elinttest" || v.Checks.List[0].State != "failed" || v.Checks.List[0].Words != "2 of 40 failed" ||
		v.Checks.List[1].State != "running" || v.Checks.State != "pending" {
		t.Fatalf("the checks, what failed first: %+v", v.Checks)
	}

	var f filesView
	decode(t, e.call(alice, page, "GET", "/api/pull/files?repo=acme/web&n=1", nil), &f)
	if len(f.Files) != 3 || f.Total != 3 || !strings.HasPrefix(f.Files[0].Patch, "@@ -1,3") || f.Files[0].Clipped || !f.Files[1].None || f.Files[2].Was != "cmd/web/old.go" || f.Files[2].None {
		t.Fatalf("the files: %+v", f)
	}
	e.gh.mu.Lock()
	e.gh.ci.patch = "@@ -1 +1 @@\n" + strings.Repeat("+a line of it\n", 8000)
	e.gh.mu.Unlock()
	decode(t, e.call(alice, page, "GET", "/api/pull/files?repo=acme/web&n=1", nil), &f)
	if p := f.Files[0]; !p.Clipped || len(p.Patch) > patchMax || !strings.HasSuffix(p.Patch, "+a line of it") {
		t.Fatalf("a long patch: %v, %d", p.Clipped, len(p.Patch))
	}
	refusal(t, e.call(alice, page, "GET", "/api/pull?repo=acme/web&n=0", nil), 400, refInvalid)
	refusal(t, e.call(alice, page, "GET", "/api/pull?repo=acme/web&n=99", nil), 404, refNotFound)
}

func TestActs(t *testing.T) {
	e := newEnv(t)
	e.setup()
	seedMine(e)
	s := e.signIn("alice", "octocat")
	alice, page := s.routes(), pageC("alice")
	do := func(path string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		if body["repo"] == nil {
			body["repo"] = "acme/web"
		}
		return e.call(alice, page, "POST", path, body)
	}

	// a comment, a notification's reply, and an answer on a line
	var said threadItem
	r := do("/api/comment", map[string]any{"number": 1, "body": "> why?\n\nBecause."})
	ok(t, r, 201)
	decode(t, r, &said)
	if !said.Mine || said.Author.Login != "octocat" || said.Body != "> why?\n\nBecause." {
		t.Fatalf("a comment is theirs, not the bot's: %+v", said)
	}
	ok(t, do("/api/comment", map[string]any{"number": 7, "text": "On it"}), 201)
	ok(t, do("/api/comment", map[string]any{"number": 1, "body": "Three tries", "replyTo": "rc:44"}), 201)
	refusal(t, do("/api/comment", map[string]any{"number": 1, "body": " "}), 400, refInvalid)
	refusal(t, do("/api/comment", map[string]any{"number": 1, "body": "x", "replyTo": "rc:4/../5"}), 400, refInvalid)
	if len(e.gh.ci.comments["acme/web|1"]) != 1 || len(e.gh.ci.comments["acme/web|7"]) != 1 || len(e.gh.ci.revComms["acme/web|1"]) != 1 {
		t.Fatalf("said: %+v %+v", e.gh.ci.comments, e.gh.ci.revComms)
	}

	// a review is about the commit that was read
	d := strings.Repeat("d", 40)
	refusal(t, do("/api/pull/review", map[string]any{"number": 2, "event": "approve"}), 400, refInvalid)
	refusal(t, do("/api/pull/review", map[string]any{"number": 2, "event": "approve", "sha": shaB}), 412, refPrecondition)
	refusal(t, do("/api/pull/review", map[string]any{"number": 2, "event": "changes", "sha": d}), 400, refInvalid)
	ok(t, do("/api/pull/review", map[string]any{"number": 2, "event": "approve", "sha": d}), 200)
	if rv := e.gh.ci.reviews["acme/web|2"]; len(rv) != 1 || rv[0]["state"] != "APPROVED" || rv[0]["commit_id"] != d {
		t.Fatalf("the review: %+v", rv)
	}

	// ready and draft
	ok(t, do("/api/pull/draft", map[string]any{"number": 1, "draft": true}), 200)
	ok(t, do("/api/pull/draft", map[string]any{"number": 1, "draft": false}), 200)

	// a merge is of the commit that was read, the way they chose, which is theirs from then on
	refusal(t, do("/api/pull/merge", map[string]any{"number": 1, "sha": d}), 412, refPrecondition)
	refusal(t, do("/api/pull/merge", map[string]any{"number": 1, "sha": shaB, "method": "force"}), 400, refInvalid)
	e.gh.mu.Lock()
	e.gh.ci.pulls["acme/web"][0].Protected = true
	e.gh.mu.Unlock()
	if x := refusal(t, do("/api/pull/merge", map[string]any{"number": 1, "sha": shaB}), 412, refPrecondition); !strings.Contains(x.Message, "approving review") {
		t.Fatalf("GitHub's own words: %q", x.Message)
	}
	e.gh.mu.Lock()
	e.gh.ci.pulls["acme/web"][0].Protected = false
	e.gh.mu.Unlock()
	ok(t, do("/api/pull/merge", map[string]any{"number": 1, "sha": shaB, "method": "squash"}), 200)
	refusal(t, do("/api/pull/merge", map[string]any{"number": 1, "sha": shaB, "method": "squash"}), 409, refExists)
	ok(t, do("/api/pull/merge", map[string]any{"number": 2, "sha": d}), 200) // a button names no way
	if got := strings.Join(e.gh.ci.merges, "; "); got != "acme/web#1 squash octocat; acme/web#2 squash octocat" {
		t.Fatalf("merged: %s", got)
	}

	// an issue closed and back
	ok(t, do("/api/state", map[string]any{"number": 7, "state": "closed", "reason": "not_planned"}), 200)
	if e.gh.ci.issues["acme/web"][0].State != "closed" {
		t.Fatal("still open")
	}
	ok(t, do("/api/state", map[string]any{"number": 7, "state": "open"}), 200)
	refusal(t, do("/api/state", map[string]any{"number": 7, "state": "merged"}), 400, refInvalid)
	refusal(t, do("/api/state", map[string]any{"number": 7, "state": "open", "repo": "evil/web"}), 403, refNotAllowed)
}

func TestRerunFailed(t *testing.T) {
	e := newEnv(t)
	e.gh.mu.Lock()
	e.gh.appPerms["actions"] = "write"
	e.gh.mu.Unlock()
	e.setup()
	seedCI(e)
	alice, page := e.signIn("alice", "octocat").routes(), pageC("alice")
	body := map[string]any{"repo": "acme/web", "number": 1, "sha": shaB}
	refusal(t, e.call(alice, page, "POST", "/api/pull/rerun", body), 409, refExists) // it still runs
	e.gh.mu.Lock()
	run := e.gh.ci.runByID["7001"]
	run["status"], run["conclusion"] = "completed", "failure"
	e.gh.mu.Unlock()
	var v pullView
	e.clock.advance(6 * time.Second)
	decode(t, e.call(alice, page, "GET", "/api/pull?repo=acme/web&n=1", nil), &v)
	if !v.Can.Rerun {
		t.Fatalf("what failed can run again: %+v", v.Can)
	}
	ok(t, e.call(alice, page, "POST", "/api/pull/rerun", body), 202)
	if got := strings.Join(e.gh.ci.reruns, ";"); got != "rerun-failed-jobs 7001 user" {
		t.Fatalf("run again: %s", got)
	}
	p := basePolicy()
	p.AllowRerun = false
	e.setPolicy(p)
	refusal(t, e.call(alice, page, "POST", "/api/pull/rerun", body), 501, refUnsupported)

	// the log and the annotations, as the person
	e.gh.mu.Lock()
	e.gh.ci.logs["88002"] = "line one\nline two\n"
	e.gh.ci.annots["88002"] = []map[string]any{{"path": "a.go", "start_line": 3, "annotation_level": "failure", "message": "unused"}}
	e.gh.mu.Unlock()
	var l jobLog
	decode(t, e.call(alice, page, "GET", "/api/checks/log?repo=acme/web&job=88002&as=bot", nil), &l)
	if l.Text != "line one\nline two\n" {
		t.Fatalf("the log: %+v", l)
	}
	r := e.call(alice, page, "GET", "/api/checks/annotations?repo=acme/web&check=88002", nil)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "unused") {
		t.Fatalf("the annotations: %d %s", r.Code, r.Body)
	}
}
