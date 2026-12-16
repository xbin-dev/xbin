package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// cardPullsGQL is GitHub's answer to card.go's search: the open pull
// requests the signed-in login authored, with their head commit's checks
// rolled up as GitHub does (a failure fails it, anything unfinished keeps it
// pending). Only a person's token may search.
func (f *fakeGH) cardPullsGQL(w http.ResponseWriter, r *http.Request, vars map[string]any) {
	u := f.userTok(r)
	if u == nil {
		f.reply(w, r, 200, map[string]any{"errors": []any{map[string]any{"type": "FORBIDDEN", "message": "a user's search"}}})
		return
	}
	q, _ := vars["q"].(string)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ci.searches = append(f.ci.searches, q)
	repos := make([]string, 0, len(f.ci.pulls))
	for repo := range f.ci.pulls {
		repos = append(repos, repo)
	}
	sort.Strings(repos)
	nodes := []any{}
	for _, repo := range repos {
		for _, p := range f.ci.pulls[repo] {
			if p.State != "open" || !strings.Contains(q, "involves:"+u.login) || p.User != u.login {
				continue
			}
			ctx := []any{}
			state := "SUCCESS"
			for _, cr := range f.ci.checkRuns[p.HeadSHA] {
				c, _ := cr["conclusion"].(string)
				st, _ := cr["status"].(string)
				ctx = append(ctx, map[string]any{"__typename": "CheckRun", "name": cr["name"], "status": strings.ToUpper(st), "conclusion": strings.ToUpper(c)})
				switch {
				case c == "failure":
					state = "FAILURE"
				case st != "completed" && state != "FAILURE":
					state = "PENDING"
				}
			}
			for _, sx := range f.ci.statuses[p.HeadSHA] {
				st, _ := sx["state"].(string)
				ctx = append(ctx, map[string]any{"__typename": "StatusContext", "context": sx["context"], "state": strings.ToUpper(st)})
				if st == "pending" && state == "SUCCESS" {
					state = "PENDING"
				}
			}
			nodes = append(nodes, map[string]any{"number": p.Number, "title": p.Title, "url": "https://github.com/" + repo + "/pull/" + strconv.Itoa(p.Number),
				"isDraft": p.Draft, "updatedAt": "2026-10-03T11:00:00Z", "reviewDecision": "REVIEW_REQUIRED", "author": map[string]any{"login": p.User},
				"repository": map[string]any{"nameWithOwner": repo},
				"commits": map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"statusCheckRollup": map[string]any{"state": state,
					"contexts": map[string]any{"totalCount": len(ctx), "nodes": ctx}}}}}}})
		}
	}
	f.reply(w, r, 200, map[string]any{"data": map[string]any{"search": map[string]any{"issueCount": len(nodes), "nodes": nodes}}})
}

// The card's read (GET /api/card): in a person's partition, signed in, their
// open pull requests with each one's checks and review — one GitHub search,
// kept: cards reloading together ask GitHub once, and an unchanged answer is
// a 304 — their sign-in's state otherwise; at global the App's state and no
// person. The changed signal: a sign-in started, a webhook's pull request.
func TestCard(t *testing.T) {
	e := newEnv(t)
	e.setup()
	seedCI(e)
	var mu sync.Mutex
	var said []string
	rec := &changeNote{every: time.Millisecond, send: func(k []string) { mu.Lock(); said = append(said, k...); mu.Unlock() }}
	heard := func(key string) bool { mu.Lock(); defer mu.Unlock(); return slices.Contains(said, key) }

	// at global: the App, no person
	var v cardView
	decode(t, e.call(e.gH, ownerC, "GET", "/api/card", nil), &v)
	if v.Mode != modeGlobal || !v.Configured || v.App == "" || v.Signin != "" || len(v.Pulls) != 0 || !v.Manager {
		t.Fatalf("global's card: %+v", v)
	}
	// a person not signed in: none, no pulls
	bob := e.user("bob")
	bob.changed = rec
	v = cardView{}
	decode(t, e.call(bob.routes(), pageC("bob"), "GET", "/api/card", nil), &v)
	if v.Signin != "none" || v.Login != "" || len(v.Pulls) != 0 {
		t.Fatalf("bob's card: %+v", v)
	}
	ok(t, e.call(bob.routes(), pageC("bob"), "POST", "/scm/signin", nil), 200)
	if !waitFor(func() bool { return heard("signin") }) {
		t.Fatal("a sign-in started: no changed signal")
	}
	decode(t, e.call(bob.routes(), pageC("bob"), "GET", "/api/card", nil), &v)
	if v.Signin != "pending" {
		t.Fatalf("bob waiting on GitHub: %+v", v)
	}

	// signed in: the open pull request, its checks rolled up
	u := e.signIn("alice", "octocat").routes()
	v = cardView{}
	r := e.call(u, pageC("alice"), "GET", "/api/card", nil)
	decode(t, r, &v)
	if v.Signin != "done" || v.Login != "octocat" || v.Open != 1 || len(v.Pulls) != 1 || v.PullsError != "" {
		t.Fatalf("alice's card: %+v", v)
	}
	p := v.Pulls[0]
	if p.Repo != "acme/web" || p.Number != 1 || p.URL != "https://github.com/acme/web/pull/1" || p.Review != "required" || p.Author != "octocat" ||
		p.Checks.State != "failure" || p.Checks.Total != 6 || p.Checks.Passed != 2 || strings.Join(p.Checks.Failing, ",") != "lint,codecov/patch" {
		t.Fatalf("the pull request: %+v", p)
	}
	searches := func() int { e.gh.mu.Lock(); defer e.gh.mu.Unlock(); return len(e.gh.ci.searches) }
	n := searches()
	etag := r.Header().Get("ETag")
	req := httptest.NewRequest("GET", "/api/card", nil)
	pageC("alice").set(req)
	req.Header.Set("If-None-Match", etag)
	w := httptest.NewRecorder()
	u.ServeHTTP(w, req)
	if etag == "" || w.Code != 304 || searches() != n {
		t.Fatalf("a second read: %d (etag %q), searches %d → %d", w.Code, etag, n, searches())
	}

	// global hears a pull request from GitHub: every card refreshes
	e.global.changed = rec
	e.global.cardEvents([]*event{{Kind: "push"}})
	if waitFor(func() bool { return heard("pulls") }) {
		t.Fatal("a push changes no card")
	}
	e.global.cardEvents([]*event{{Kind: "push"}, {Kind: "pull", Action: "opened"}})
	if !waitFor(func() bool { return heard("pulls") }) {
		t.Fatal("a pull request opened: no changed signal")
	}
}

// waitFor polls cond for a little while (the changed signal is sent after its
// coalescing timer).
func waitFor(cond func() bool) bool {
	for i := 0; i < 50; i++ {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}
