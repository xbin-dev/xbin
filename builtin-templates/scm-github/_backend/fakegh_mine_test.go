// fakegh_mine_test.go — the fake GitHub as a person's own view uses it
// (inbox.go, mine.go, acts.go): the inbox query, a pull request's files,
// reviews and merges, a reply on a line, an issue closed. Only what the
// token may do: a review and a merge are a person's.
package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

func logins(l []string) []any {
	out := []any{}
	for _, x := range l {
		out = append(out, map[string]any{"login": x, "type": "User"})
	}
	return out
}

// inboxGQL answers inbox.go's query for the signed-in login: the open pull
// requests they wrote (involves:), those asking for their review, and the
// open issues they wrote; each pull request's checks rolled up as GitHub does
// (a failure fails it, anything unfinished keeps it pending).
func (f *fakeGH) inboxGQL(w http.ResponseWriter, r *http.Request, vars map[string]any) {
	u := f.userTok(r)
	if u == nil {
		f.reply(w, r, 200, map[string]any{"errors": []any{map[string]any{"type": "FORBIDDEN", "message": "a user's search"}}})
		return
	}
	mine, _ := vars["mine"].(string)
	asked, _ := vars["asked"].(string)
	issues, _ := vars["issues"].(string)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ci.searches = append(f.ci.searches, mine)
	repos := []string{}
	for repo := range f.ci.pulls {
		repos = append(repos, repo)
	}
	for repo := range f.ci.issues {
		if _, had := f.ci.pulls[repo]; !had {
			repos = append(repos, repo)
		}
	}
	sort.Strings(repos)
	set := func(nodes []any) map[string]any { return map[string]any{"issueCount": len(nodes), "nodes": nodes} }
	m, a, is := []any{}, []any{}, []any{}
	for _, repo := range repos {
		for _, p := range f.ci.pulls[repo] {
			if p.State != "open" {
				continue
			}
			if strings.Contains(mine, "involves:"+u.login) && p.User == u.login {
				m = append(m, f.gqlPullLocked(repo, p))
			}
			if strings.Contains(asked, "review-requested:"+u.login) && contains(p.Asked, u.login) {
				a = append(a, f.gqlPullLocked(repo, p))
			}
		}
		for _, i := range f.ci.issues[repo] {
			if i.PR || i.State != "open" || i.User != u.login || !strings.Contains(issues, "is:issue") {
				continue
			}
			is = append(is, map[string]any{"number": i.Number, "title": i.Title, "url": "https://github.com/" + repo + "/issues/" + strconv.Itoa(i.Number),
				"updatedAt": i.At.Format(time.RFC3339), "author": map[string]any{"login": i.User}, "repository": map[string]any{"nameWithOwner": repo},
				"comments": map[string]any{"totalCount": len(f.ci.comments[repo+"|"+strconv.Itoa(i.Number)])}, "assignees": map[string]any{"nodes": logins([]string{u.login})},
				"labels": map[string]any{"nodes": []any{map[string]any{"name": "bug"}}}})
		}
	}
	f.reply(w, r, 200, map[string]any{"data": map[string]any{"mine": set(m), "asked": set(a), "issues": set(is)}})
}

// gqlPullLocked is a pull request as GraphQL answers it; f.mu held.
func (f *fakeGH) gqlPullLocked(repo string, p *fPull) map[string]any {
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
	var roll any
	if len(ctx) > 0 {
		roll = map[string]any{"state": state, "contexts": map[string]any{"totalCount": len(ctx), "nodes": ctx}}
	}
	opinions := []any{}
	for _, rv := range f.ci.reviews[repo+"|"+strconv.Itoa(p.Number)] {
		if st, _ := rv["state"].(string); st == "APPROVED" || st == "CHANGES_REQUESTED" {
			opinions = append(opinions, map[string]any{"state": st})
		}
	}
	var decision any
	if len(opinions) == 0 {
		decision = "REVIEW_REQUIRED"
	}
	mergeable := "UNKNOWN"
	if p.Mergeable != nil {
		mergeable = map[bool]string{true: "MERGEABLE", false: "CONFLICTING"}[*p.Mergeable]
	}
	return map[string]any{"number": p.Number, "title": p.Title, "url": "https://github.com/" + repo + "/pull/" + strconv.Itoa(p.Number),
		"isDraft": p.Draft, "updatedAt": "2026-10-03T11:00:00Z", "reviewDecision": decision, "mergeable": mergeable, "additions": 12, "deletions": 3, "changedFiles": 2,
		"author": map[string]any{"login": p.User}, "repository": map[string]any{"nameWithOwner": repo}, "comments": map[string]any{"totalCount": 0},
		"latestOpinionatedReviews": map[string]any{"nodes": opinions},
		"commits":                  map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"statusCheckRollup": roll}}}}}
}

func (f *fakeGH) mineRoutes(mux *http.ServeMux) {
	repoOf := func(r *http.Request) string { return r.PathValue("o") + "/" + r.PathValue("r") }
	// person admits a person's token that may write there.
	person := func(perm string, h func(w http.ResponseWriter, r *http.Request, repo, login string, p *fPull)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			repo, u := repoOf(r), f.userTok(r)
			if u == nil || f.access(r, repo, perm) != "write" {
				f.msg(w, r, 403, "Resource not accessible by integration")
				return
			}
			n, _ := strconv.Atoi(r.PathValue("n"))
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, p := range f.ci.pulls[repo] {
				if p.Number == n {
					h(w, r, repo, u.login, p)
					return
				}
			}
			h(w, r, repo, u.login, nil)
		}
	}
	say := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /repos/{o}/{r}/pulls/{n}/files", func(w http.ResponseWriter, r *http.Request) {
		if f.access(r, repoOf(r), "pull_requests") == "" {
			f.msg(w, r, 404, "Not Found")
			return
		}
		f.paged(w, r, "", []any{
			map[string]any{"filename": "cmd/web/retry.go", "status": "modified", "additions": 11, "deletions": 3, "patch": f.ci.patch},
			map[string]any{"filename": "docs/logo.png", "status": "added", "additions": 0, "deletions": 0},
			map[string]any{"filename": "cmd/web/new.go", "previous_filename": "cmd/web/old.go", "status": "renamed", "additions": 0, "deletions": 0},
		})
	})
	mux.HandleFunc("POST /repos/{o}/{r}/pulls/{n}/reviews", person("pull_requests", func(w http.ResponseWriter, r *http.Request, repo, login string, p *fPull) {
		var b struct {
			Event, Body string
			CommitID    string `json:"commit_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch {
		case p == nil:
			say(w, 404, map[string]any{"message": "Not Found"})
			return
		case p.User == login && b.Event != "COMMENT":
			say(w, 422, map[string]any{"message": "Can not " + strings.ToLower(b.Event) + " your own pull request"})
			return
		}
		key := repo + "|" + r.PathValue("n")
		state := map[string]string{"APPROVE": "APPROVED", "REQUEST_CHANGES": "CHANGES_REQUESTED", "COMMENT": "COMMENTED"}[b.Event]
		rv := map[string]any{"id": 5000 + len(f.ci.reviews[key]), "user": map[string]any{"login": login, "type": "User"}, "body": b.Body, "state": state,
			"commit_id": b.CommitID, "html_url": "https://github.com/x", "submitted_at": f.now().Format(time.RFC3339)}
		f.ci.reviews[key] = append(f.ci.reviews[key], rv)
		say(w, 200, rv)
	}))
	mux.HandleFunc("PUT /repos/{o}/{r}/pulls/{n}/merge", person("contents", func(w http.ResponseWriter, r *http.Request, repo, login string, p *fPull) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch {
		case p == nil:
			say(w, 404, map[string]any{"message": "Not Found"})
			return
		case p.Protected:
			say(w, 405, map[string]any{"message": "At least 1 approving review is required by reviewers with write access."})
			return
		case b["sha"] != p.HeadSHA:
			say(w, 409, map[string]any{"message": "Head branch was modified. Review and try the merge again."})
			return
		}
		p.State, p.Merged, p.MergedAt = "closed", true, f.now()
		f.ci.merges = append(f.ci.merges, repo+"#"+r.PathValue("n")+" "+b["merge_method"]+" "+login)
		say(w, 200, map[string]any{"merged": true, "sha": p.HeadSHA})
	}))
	mux.HandleFunc("POST /repos/{o}/{r}/pulls/{n}/comments/{id}/replies", person("pull_requests", func(w http.ResponseWriter, r *http.Request, repo, login string, _ *fPull) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		key := repo + "|" + r.PathValue("n")
		c := map[string]any{"id": 7000 + len(f.ci.revComms[key]), "body": b["body"], "path": "cmd/web/retry.go", "line": 9, "user": map[string]any{"login": login, "type": "User"},
			"html_url": "https://github.com/x", "created_at": f.now().Format(time.RFC3339), "in_reply_to_id": r.PathValue("id")}
		f.ci.revComms[key] = append(f.ci.revComms[key], c)
		say(w, 201, c)
	}))
	mux.HandleFunc("PATCH /repos/{o}/{r}/issues/{n}", person("issues", func(w http.ResponseWriter, r *http.Request, repo, _ string, p *fPull) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		if p != nil {
			p.State = b["state"]
			say(w, 200, map[string]any{"number": p.Number, "state": p.State})
			return
		}
		for _, i := range f.ci.issues[repo] {
			if strconv.Itoa(i.Number) == r.PathValue("n") {
				i.State = b["state"]
				say(w, 200, map[string]any{"number": i.Number, "state": i.State, "state_reason": b["state_reason"]})
				return
			}
		}
		say(w, 404, map[string]any{"message": "Not Found"})
	}))
}
