// acts.go — what a person does about a pull request or an issue from the
// tile's own view, or from a notification's button: comment, review, merge,
// ready or draft, close and reopen, run failed checks again. Each is GitHub's
// own call with the person's own sign-in (mineGuard, inbox.go): GitHub
// decides what they may do, and says it was them. An approval and a merge
// name the commit the person saw; when the head moved since, neither happens.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const wordsMax = 65536 // a comment, as GitHub takes it

// acted: what is kept of the item is old now, for the views and the card,
// and the person knows what they just did.
func (s *srv) acted(repo string, n int) {
	s.cardC.clear()
	s.checksC.clear()
	_ = s.look(repo, n, false)
	s.changed.note("pulls")
}

// commentReq is POST /api/comment. Text is what a notification's reply
// sends (docs/protocol/notifications.md §Buttons).
type commentReq struct {
	target
	Body    string `json:"body"`
	Text    string `json:"text"`
	ReplyTo string `json:"replyTo"` // a comment on a line ("rc:<id>"): answered in its own thread
}

func (s *srv) handleMyComment(w http.ResponseWriter, r *http.Request, c who) {
	var b commentReq
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	if b.Body == "" {
		b.Body = b.Text
	}
	err := b.check()
	if err == nil && (strings.TrimSpace(b.Body) == "" || len(b.Body) > wordsMax) {
		err = refuse(refInvalid, "body is required (at most %d bytes)", wordsMax)
	}
	path := "/issues/" + strconv.Itoa(b.Number) + "/comments"
	if id, ok := strings.CutPrefix(b.ReplyTo, "rc:"); ok && err == nil {
		if _, perr := strconv.ParseInt(id, 10, 64); perr != nil {
			err = refuse(refInvalid, "replyTo is a line comment's id")
		}
		path = "/pulls/" + strconv.Itoa(b.Number) + "/comments/" + id + "/replies"
	}
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	var g ghComment
	err = s.withAuth(ctx, c, asPerson, b.Repo, true, func(a ghAuth) error {
		_, err := s.gh.call(ctx, a, http.MethodPost, s.repoBase(b.Repo)+path, map[string]string{"body": b.Body}, &g)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.acted(b.Repo, b.Number)
	kind := "comment"
	if b.ReplyTo != "" {
		kind = "review-comment"
	}
	cm := s.commentOf(g, kind)
	list, _ := threadOf([]comment{cm}, cm.Author.Login)
	if len(list) == 0 {
		list = []threadItem{{ID: cm.ID, Kind: kind, At: cm.CreatedAt}}
	}
	writeJSON(w, http.StatusCreated, list[0])
}

// reviewEvents: a review's word here → GitHub's.
var reviewEvents = map[string]string{"approve": "APPROVE", "changes": "REQUEST_CHANGES", "comment": "COMMENT"}

func (s *srv) handleMyReview(w http.ResponseWriter, r *http.Request, c who) {
	var b struct {
		target
		SHA   string `json:"sha"` // the commit the person read
		Event string `json:"event"`
		Body  string `json:"body"`
	}
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	err := b.check()
	switch ev := reviewEvents[b.Event]; {
	case err != nil:
	case ev == "":
		err = refuse(refInvalid, "event is approve, changes or comment")
	case !hexSHA(b.SHA):
		err = refuse(refInvalid, "sha is the commit you read")
	case b.Event != "approve" && strings.TrimSpace(b.Body) == "":
		err = refuse(refInvalid, "GitHub wants words with it")
	case len(b.Body) > wordsMax:
		err = refuse(refInvalid, "body is at most %d bytes", wordsMax)
	}
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	err = s.withAuth(ctx, c, asPerson, b.Repo, true, func(a ghAuth) error {
		u := s.repoBase(b.Repo) + "/pulls/" + strconv.Itoa(b.Number)
		if err := s.stillAt(ctx, a, u, b.SHA); err != nil {
			return err
		}
		body := map[string]any{"event": reviewEvents[b.Event], "commit_id": b.SHA}
		if strings.TrimSpace(b.Body) != "" {
			body["body"] = b.Body
		}
		_, err := s.gh.call(ctx, a, http.MethodPost, u+"/reviews", body, nil)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.acted(b.Repo, b.Number)
	s.resolveMine(b.Repo, b.Number, tellReview)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// stillAt: the pull request is open and its head is the commit the person
// saw; pushed to since, what they decided was about something else.
func (s *srv) stillAt(ctx context.Context, a ghAuth, pullURL, sha string) error {
	var g ghPull
	if _, err := s.gh.call(ctx, a, http.MethodGet, pullURL, nil, &g); err != nil {
		return err
	}
	if g.State != "open" {
		return refuse(refExists, "it isn't open any more")
	}
	if g.Head.SHA != sha {
		return refuse(refPrecondition, "new commits were pushed since you looked: read them first")
	}
	return nil
}

var mergeMethods = map[string]bool{"merge": true, "squash": true, "rebase": true}

// handleMyMerge merges it, by method, or — a notification's button names
// none — as the person did there last.
func (s *srv) handleMyMerge(w http.ResponseWriter, r *http.Request, c who) {
	var b struct {
		target
		SHA    string `json:"sha"`
		Method string `json:"method"`
	}
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	err := b.check()
	switch {
	case err != nil:
	case !hexSHA(b.SHA):
		err = refuse(refInvalid, "sha is the commit you read")
	case b.Method != "" && !mergeMethods[b.Method]:
		err = refuse(refInvalid, "method is merge, squash or rebase")
	}
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	method := b.Method
	err = s.withAuth(ctx, c, asPerson, b.Repo, true, func(a ghAuth) error {
		base := s.repoBase(b.Repo)
		if method == "" {
			var repo ghRepo
			if _, err := s.gh.call(ctx, a, http.MethodGet, base, nil, &repo); err != nil {
				return err
			}
			yes := true
			if method = s.mergeOf(&ghPull{Mergeable: &yes, MergeableState: "clean"}, &repo, true).Default; method == "" {
				return refuse(refNotAllowed, "this repository allows no way of merging")
			}
		}
		u := base + "/pulls/" + strconv.Itoa(b.Number)
		if err := s.stillAt(ctx, a, u, b.SHA); err != nil {
			return err
		}
		_, err := s.gh.call(ctx, a, http.MethodPut, u+"/merge", map[string]string{"sha": b.SHA, "merge_method": method}, nil)
		var e *scmErr
		if errors.As(err, &e) && e.Upstream != nil && e.Upstream.Status == http.StatusMethodNotAllowed {
			return refuse(refPrecondition, "GitHub doesn't merge it now: %s", e.Upstream.Message)
		}
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	if b.Method != "" {
		var last map[string]string
		if _ = s.state.Get("merge-method", &last); last == nil {
			last = map[string]string{}
		}
		if last[strings.ToLower(b.Repo)] != method {
			if len(last) >= 200 {
				last = map[string]string{}
			}
			last[strings.ToLower(b.Repo)] = method
			_ = s.state.Put("merge-method", last)
		}
	}
	s.acted(b.Repo, b.Number)
	s.resolveMine(b.Repo, b.Number, tellState, tellTalk, tellReview)
	writeJSON(w, http.StatusOK, map[string]any{"merged": true, "method": method})
}

// handleMyDraft marks it ready for review, or a draft again.
func (s *srv) handleMyDraft(w http.ResponseWriter, r *http.Request, c who) {
	var b struct {
		target
		Draft bool `json:"draft"`
	}
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	if err := b.check(); err != nil {
		fail(w, err)
		return
	}
	if _, err := s.patchPull(r.Context(), c, b.Number, pullPatch{Repo: b.Repo, As: asPerson, Draft: &b.Draft}); err != nil {
		fail(w, err)
		return
	}
	s.acted(b.Repo, b.Number)
	writeJSON(w, http.StatusOK, map[string]bool{"draft": b.Draft})
}

// handleMyState closes or reopens a pull request or an issue.
func (s *srv) handleMyState(w http.ResponseWriter, r *http.Request, c who) {
	var b struct {
		target
		State  string `json:"state"`
		Reason string `json:"reason"` // an issue's: completed | not_planned
	}
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	err := b.check()
	patch := map[string]string{"state": b.State}
	switch {
	case err != nil:
	case b.State != "open" && b.State != "closed":
		err = refuse(refInvalid, "state is open or closed")
	case b.Reason != "" && b.Reason != "completed" && b.Reason != "not_planned":
		err = refuse(refInvalid, "reason is completed or not_planned")
	case b.Reason != "" && b.State == "closed":
		patch["state_reason"] = b.Reason
	}
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	err = s.withAuth(ctx, c, asPerson, b.Repo, true, func(a ghAuth) error {
		_, err := s.gh.call(ctx, a, http.MethodPatch, s.repoBase(b.Repo)+"/issues/"+strconv.Itoa(b.Number), patch, nil)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.acted(b.Repo, b.Number)
	writeJSON(w, http.StatusOK, map[string]string{"state": b.State})
}

// handleMyRerun runs the failed jobs of a commit's finished workflow runs
// again (what a rerun is offered for: handleRerun).
func (s *srv) handleMyRerun(w http.ResponseWriter, r *http.Request, c who) {
	var b struct {
		target
		SHA string `json:"sha"`
	}
	if err := readBody(r, &b); err != nil {
		fail(w, err)
		return
	}
	err := b.check()
	if err == nil && !hexSHA(b.SHA) {
		err = refuse(refInvalid, "sha is the commit whose checks failed")
	}
	if err == nil && !s.rerunOffered() {
		err = refuse(refUnsupported, "this scm-github doesn't offer reruns (the App needs actions: write — preset ci — and the policy allowRerun)")
	}
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	n := 0
	err = s.withAuth(ctx, c, asPerson, b.Repo, true, func(a ghAuth) error {
		s.checksC.clear() // as it is now
		checks, err := s.checksAt(ctx, a, b.Repo, b.SHA)
		if err != nil {
			return err
		}
		ids := failedRuns(checks)
		if len(ids) == 0 {
			return refuse(refExists, "no finished run failed on that commit")
		}
		n = 0
		for _, id := range ids {
			if _, err := s.gh.call(ctx, a, http.MethodPost, s.repoBase(b.Repo)+"/actions/runs/"+id+"/rerun-failed-jobs", map[string]any{}, nil); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.acted(b.Repo, b.Number)
	s.resolveMine(b.Repo, b.Number, tellState)
	writeJSON(w, http.StatusAccepted, map[string]int{"runs": n})
}

// handleMyTell is the person's switches for what they are told of: kept at
// global (tell.go), where GitHub's webhooks arrive.
func (s *srv) handleMyTell(w http.ResponseWriter, r *http.Request, _ who) {
	var in, out tellPrefs
	var body any
	if r.Method == http.MethodPut {
		if err := readBody(r, &in); err != nil {
			fail(w, err)
			return
		}
		body = in
	}
	if err := s.relay(r.Context(), r.Method, "partition/tell", body, &out); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// resolveMine takes back what the person was told of an item they just
// answered here (best effort: GitHub's webhook does it for the others).
func (s *srv) resolveMine(repo string, n int, kinds ...string) {
	if s.tell == nil {
		return
	}
	user := s.user
	s.tell.run(tellAbout(repo, n), true, func(ctx context.Context) {
		for _, k := range kinds {
			if err := s.tell.resolve(ctx, user, tellRef(repo, n, k)); err != nil {
				log.Printf("resolve %s: %v", k, err)
				return
			}
		}
	}, 20*time.Second)
}
