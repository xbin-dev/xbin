package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// commitIn commits a file in a checkout (as the task's agent would).
func commitWork(t *testing.T, co, name, text string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(co, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, co, "add", name)
	gitRun(t, co, "commit", "-q", "-m", "work on "+name)
	return gitRun(t, co, "rev-parse", "HEAD")
}

// pullReqs are the pull requests opened at K's fake provider (their bodies).
func (fx *p2Fix) pullReqs() []scmPullReq {
	var out []scmPullReq
	for _, rq := range fx.scm.prov.Requests("POST /pulls") {
		var b scmPullReq
		if json.Unmarshal([]byte(rq.Body), &b) == nil {
			out = append(out, b)
		}
	}
	return out
}

// turn sends text to task run runID and waits for the turn after (the
// fake model's call count reaching calls) and the worker to go quiet.
func (fx *p2Fix) turn(t *testing.T, pid, runID int64, text string, calls int) {
	t.Helper()
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/message", runID), map[string]any{"text": text}); w.Code != 200 {
		t.Fatalf("message: %d %s", w.Code, w.Body)
	}
	hwait(t, "the turn", func() bool {
		r, _ := fx.ag.db.getRun(runID)
		return r != nil && resting(r.Status) && len(fakeOf(fx.ag).callsFor(runID)) >= calls
	})
	waitJobsDone(t, fx.projFix, pid)
}

// policy.autoPR: a task that comes to rest with commits its default branch
// lacks has its branch pushed and a pull request opened (a draft, here),
// titled with the task's title without its ordinal label and described by
// its commit's message ("task #1" in it unlinked) — never the task's
// number, nothing of the conversation (D283); one that has an open pull
// request isn't asked again; a cancelled turn asks nothing; with autoPR
// off nothing is opened.
func TestAutoPROnRest(t *testing.T) {
	fx := newP2Fix(t)
	p, k, runID := readyTask(t, fx.projFix, map[string]any{"policy": map[string]any{"autoPR": "draft"}})
	if n := len(fx.pullReqs()); n != 0 {
		t.Fatalf("a pull request with nothing to push: %d", n)
	}
	co := filepath.Join(k.Dir, "web")
	commitWork(t, co, "fix.txt", "fixed\n")
	gitRun(t, co, "commit", "-q", "--amend", "-m", "Fix the login redirect", "-m", "It looped; found while working on task #1.")
	head := gitRun(t, co, "rev-parse", "HEAD")
	if _, err := fx.ag.db.q.Exec(`UPDATE project_tasks SET title=? WHERE id=?`, "#1 Fix the redirect", k.ID); err != nil {
		t.Fatal(err)
	}
	fx.turn(t, p.ID, runID, "commit done, secret plan: zebra-42", 2)
	reqs := fx.pullReqs()
	if len(reqs) != 1 {
		t.Fatalf("pull requests opened at rest: %+v (jobs %s)", reqs, jobsDump(fx.ag.db, p.ID))
	}
	rq := reqs[0]
	if rq.Repo != "acme/web" || rq.Head != k.Branch || rq.Base != "main" || !rq.Draft || rq.ClientID != fmt.Sprintf("agent:proj:%d:pr:1:web", p.ID) ||
		rq.Title != "Fix the redirect" || rq.Body != "Fix the login redirect\n\nIt looped; found while working on task 1." {
		t.Fatalf("the pull request asked for: %+v", rq)
	}
	if strings.Contains(rq.Body, "zebra") || strings.Contains(rq.Body, "#1") || strings.Contains(rq.Body, "Web") {
		t.Fatalf("the body carries the conversation, a task number or the project's name: %q", rq.Body)
	}
	if got := gitRun(t, fx.odir, "rev-parse", "refs/heads/"+k.Branch); got != head {
		t.Fatalf("the branch on the origin: %s, want %s", got, head)
	}
	if got := gitRun(t, fx.odir, "rev-parse", "refs/heads/main"); got == head {
		t.Fatalf("the default branch was pushed")
	}
	k2, _ := fx.ag.db.taskByN(p.ID, 1)
	prs := k2.taskPRs()
	if k2.Phase != phasePR || len(prs) != 1 || prs[0].Number != 1 || prs[0].State != "open" || !prs[0].Draft {
		t.Fatalf("the task after its pull request: phase %s prs %+v", k2.Phase, prs)
	}
	var opened int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM project_events WHERE project_id=? AND kind=?`, p.ID, pevPROpened).Scan(&opened)
	if opened != 1 {
		t.Fatalf("pr.opened events: %d", opened)
	}
	// another rest with more commits: the open pull request isn't asked again
	commitWork(t, co, "more.txt", "more\n")
	fx.turn(t, p.ID, runID, "more", 3)
	if n := len(fx.pullReqs()); n != 1 {
		t.Fatalf("a second pull request for the same branch: %d", n)
	}
	if js := fx.ag.db.jobsWhere(`WHERE project_id=? AND kind=? AND created_ms>?`, p.ID, pjPR, k2.UpdatedMs); len(js) != 0 {
		t.Fatalf("auto-PR asked again with its pull request open: %s", jobsDump(fx.ag.db, p.ID))
	}

	// a turn that ends cancelled asks nothing; nor does autoPR off
	fx2 := newP2Fix(t)
	p2, k3, run3 := readyTask(t, fx2.projFix, nil)
	commitWork(t, filepath.Join(k3.Dir, "web"), "x.txt", "x\n")
	fx2.turn(t, p2.ID, run3, "go", 2)
	if js := fx2.ag.db.jobsWhere(`WHERE project_id=? AND kind=?`, p2.ID, pjPR); len(js) != 0 || len(fx2.pullReqs()) != 0 {
		t.Fatalf("autoPR off opened a pull request: %s", jobsDump(fx2.ag.db, p2.ID))
	}
	pol, _ := json.Marshal(map[string]any{"autoPR": "ready"})
	_, _ = fx2.ag.db.q.Exec(`UPDATE projects SET policy=? WHERE id=?`, string(pol), p2.ID)
	_, _ = fx2.ag.db.q.Exec(`UPDATE runs SET status=? WHERE id=?`, statusCanceled, run3)
	cur, _ := fx2.ag.db.getProject(p2.ID)
	kk, _ := fx2.ag.db.taskByN(p2.ID, 1)
	_ = fx2.ag.db.Tx(func(t2 *DB) error { projectRestedPR(t2, cur, kk); return nil })
	if js := fx2.ag.db.jobsWhere(`WHERE project_id=? AND kind=?`, p2.ID, pjPR); len(js) != 0 {
		t.Fatalf("a cancelled turn asked for a pull request: %s", jobsDump(fx2.ag.db, p2.ID))
	}
}

// The pr job, asked for by hand, twice (its first create failing as a
// connection would: tried again): one push, one pull request — the
// second run finds it open and only pushes; a repeat of the provider's
// create (its clientId) answers the same one. A task whose branch is its
// repo's default branch is never pushed. The route: participants, a ready
// workspace, POST only.
func TestPRJobIdempotent(t *testing.T) {
	fx := newP2Fix(t)
	p, k, runID := readyTask(t, fx.projFix, nil)
	co := filepath.Join(k.Dir, "web")
	if w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/runs/%d/task/pr", runID), nil); w.Code != 405 {
		t.Fatalf("GET …/task/pr (the UI's probe): %d", w.Code)
	}
	if w := callAs(t, fx.mux, asBob, "POST", fmt.Sprintf("/runs/%d/task/pr", runID), map[string]any{}); w.Code != 404 && w.Code != 403 {
		t.Fatalf("bob opens alice's pull request: %d", w.Code)
	}
	// nothing to push yet: done, nothing opened
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/pr", runID), map[string]any{}); w.Code != 202 {
		t.Fatalf("POST …/task/pr: %d %s", w.Code, w.Body)
	}
	waitJobsDone(t, fx.projFix, p.ID)
	if n := len(fx.pullReqs()); n != 0 {
		t.Fatalf("a pull request with nothing to push: %d", n)
	}
	head := commitWork(t, co, "fix.txt", "fixed\n")
	// every create fails as a connection would: the job is tried again up
	// to its last attempt, then ends done with a note, never failed (a
	// failed job fails the task's workspace); the ask stays for the next
	p2PullFails.Store(100)
	t.Cleanup(func() { p2PullFails.Store(0) })
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/pr", runID), map[string]any{"title": "Fix it"}); w.Code != 202 {
		t.Fatalf("POST …/task/pr: %d %s", w.Code, w.Body)
	}
	hwait(t, "the pr job's last attempt", func() bool {
		_, _ = fx.ag.db.q.Exec(`UPDATE project_jobs SET next_ms=0 WHERE project_id=? AND kind=? AND state='queued'`, p.ID, pjPR)
		kickProjectWorker()
		return len(fx.ag.db.jobsWhere(`WHERE project_id=? AND state IN ('queued','running','waiting')`, p.ID)) == 0
	})
	js := fx.ag.db.jobsWhere(`WHERE task_id=? AND kind=? ORDER BY id DESC LIMIT 1`, k.ID, pjPR)
	if len(js) != 1 || js[0].State != pjDone || js[0].Attempts != projJobMaxAttempts-1 {
		t.Fatalf("the pr job whose creates all fail: %s", jobsDump(fx.ag.db, p.ID))
	}
	var note int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM project_events WHERE project_id=? AND kind=? AND body LIKE '%ask again to retry%'`, p.ID, pevNote).Scan(&note)
	if kk, _ := fx.ag.db.taskByN(p.ID, 1); kk.WS != wsReady || note != 1 || len(fx.pullReqs()) != 0 || fx.ag.db.getSetting(prKey(p.ID, 1)) == "" {
		t.Fatalf("after the creates all failed: ws %s, %d note(s), %d asked, ask %q", kk.WS, note, len(fx.pullReqs()), fx.ag.db.getSetting(prKey(p.ID, 1)))
	}
	// the create fails as a connection would, after the push: the job is
	// tried again (the push and the create repeat safely) and opens it
	p2PullFails.Store(1)
	t.Cleanup(func() { p2PullFails.Store(0) })
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/pr", runID), map[string]any{"title": "Fix it", "body": "Please look", "draft": false}); w.Code != 202 {
		t.Fatalf("POST …/task/pr: %d %s", w.Code, w.Body)
	}
	hwait(t, "the pr job to be tried again", func() bool {
		js := fx.ag.db.jobsWhere(`WHERE project_id=? AND kind=? AND state='queued' AND attempts>=1`, p.ID, pjPR)
		return len(js) == 1 && strings.Contains(js[0].Error, "connection reset")
	})
	_, _ = fx.ag.db.q.Exec(`UPDATE project_jobs SET next_ms=0 WHERE project_id=? AND kind=? AND state='queued'`, p.ID, pjPR)
	kickProjectWorker()
	waitJobsDone(t, fx.projFix, p.ID)
	if reqs := fx.pullReqs(); len(reqs) != 1 || reqs[0].Title != "Fix it" {
		t.Fatalf("the pull request after a failed create: %+v (jobs %s)", reqs, jobsDump(fx.ag.db, p.ID))
	}
	for i := range 2 {
		w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/pr", runID), map[string]any{"title": "Fix it", "body": "Please look", "draft": false})
		if w.Code != 202 || !strings.Contains(w.Body.String(), `"kind":"pr"`) {
			t.Fatalf("POST …/task/pr #%d: %d %s", i, w.Code, w.Body)
		}
		waitJobsDone(t, fx.projFix, p.ID)
	}
	reqs := fx.pullReqs()
	if len(reqs) != 1 || reqs[0].Title != "Fix it" || reqs[0].Body != "Please look" || reqs[0].Draft {
		t.Fatalf("pull requests asked for: %+v (jobs %s)", reqs, jobsDump(fx.ag.db, p.ID))
	}
	if got := gitRun(t, fx.odir, "rev-parse", "refs/heads/"+k.Branch); got != head {
		t.Fatalf("the branch on the origin: %s", got)
	}
	// the job run again by itself: still one
	k2, _ := fx.ag.db.taskByN(p.ID, 1)
	if _, err := fx.ag.db.queueJob(p.ID, k2.ID, "", pjPR, "", 0); err != nil {
		t.Fatal(err)
	}
	waitJobsDone(t, fx.projFix, p.ID)
	k2, _ = fx.ag.db.taskByN(p.ID, 1)
	if n := len(fx.pullReqs()); n != 1 || len(k2.taskPRs()) != 1 || k2.Phase != phasePR {
		t.Fatalf("after the job again: %d asked, prs %+v phase %s", n, k2.taskPRs(), k2.Phase)
	}
	var opened int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM project_events WHERE project_id=? AND kind=?`, p.ID, pevPROpened).Scan(&opened)
	if opened != 1 {
		t.Fatalf("pr.opened events: %d", opened)
	}
	// the provider's own idempotency: the same clientId's create answers the open one
	pl, err := fx.scm2.PullCreate(t.Context(), reqs[0])
	if err != nil || pl.Number != k2.taskPRs()[0].Number {
		t.Fatalf("the create repeated: %+v %v", pl, err)
	}

	// a task on its repo's default branch: never pushed
	_, _ = fx.ag.db.q.Exec(`UPDATE project_tasks SET branch='main', phase='open', prs='[]' WHERE id=?`, k2.ID)
	gitRun(t, co, "checkout", "-q", "-B", "main")
	commitWork(t, co, "evil.txt", "straight to main\n")
	before := gitRun(t, fx.odir, "rev-parse", "refs/heads/main")
	if _, err := fx.ag.db.queueJob(p.ID, k2.ID, "", pjPR, "", 0); err != nil {
		t.Fatal(err)
	}
	waitJobsDone(t, fx.projFix, p.ID)
	if got := gitRun(t, fx.odir, "rev-parse", "refs/heads/main"); got != before {
		t.Fatalf("the default branch was pushed")
	}
	if js := fx.ag.db.jobsWhere(`WHERE task_id=? AND kind=? ORDER BY id DESC LIMIT 1`, k2.ID, pjPR); len(js) != 1 || js[0].State != pjFailed ||
		!strings.Contains(js[0].Error, "default branch") {
		t.Fatalf("the pr job on the default branch: %s", jobsDump(fx.ag.db, p.ID))
	}
	// a workspace not ready: 409
	_, _ = fx.ag.db.q.Exec(`UPDATE project_tasks SET ws='preparing' WHERE id=?`, k2.ID)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/pr", runID), map[string]any{}); w.Code != 409 {
		t.Fatalf("a pull request from a workspace being prepared: %d %s", w.Code, w.Body)
	}
}

// A task's title is one line of at most 80 characters, shortened at a word
// (its pull request's title is the same: one cut inside a word read as a
// typo there).
func TestTaskTitleShortenedAtAWord(t *testing.T) {
	for in, want := range map[string]string{
		"Fix the login redirect":       "Fix the login redirect",
		"Fix\n  the   login\tredirect": "Fix the login redirect",
		"CI failure must wake the task, not the person: no 'stopped before finishing' while checks are still pending": "CI failure must wake the task, not the person: no 'stopped before finishing'…",
		"Project workspace failure: human-readable state with Retry, not the raw manager error text":                  "Project workspace failure: human-readable state with Retry, not the raw manager…",
		"A finished task with no PR must reach done: settle the starter automatically instead of asking a person":     "A finished task with no PR must reach done: settle the starter automatically…",
		// the punctuation the cut ends on goes ("…board:…" would read oddly)
		"Show the sandbox lifecycle from the moment a project is created in the board: preparing, cloning, ready": "Show the sandbox lifecycle from the moment a project is created in the board…",
		strings.Repeat("x", 100): strings.Repeat("x", 79) + "…", // one word that long: cut inside it
	} {
		got := taskTitleOf(in)
		if got != want || utf8.RuneCountInString(got) > taskTitleMax {
			t.Errorf("taskTitleOf(%q) = %q (%d), want %q", in, got, utf8.RuneCountInString(got), want)
		}
	}
	// a title made long: the task's is cut at a word
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, nil)
	long := "Project workspace failure: human-readable state with Retry, not the raw manager error text"
	tv, _ := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "do it", "title": long})
	if tv.Title != taskTitleOf(long) {
		t.Fatalf("the task's title: %q", tv.Title)
	}
}

// What a pull request the platform opens says names no task (D283): its
// title is the task's without the ordinal label a coordinator or a person
// put first; its body what the commits say, "task #N" unlinked, and
// "Closes #N" only for the issue the task was made from.
func TestPRTitleAndBody(t *testing.T) {
	for in, want := range map[string]string{
		"#3 Project workspace failure: human-readable state": "Project workspace failure: human-readable state",
		"#3: Fix it": "Fix it", "#3 - Fix it": "Fix it", "#12. Fix it": "Fix it", "3. Fix it": "Fix it", "3) Fix it": "Fix it",
		"12 - Fix it": "Fix it", "12 — Fix it": "Fix it", "Task 3: Fix it": "Fix it", "task #12 – fix it": "fix it", "TASK 3 Fix it": "Fix it",
		"[#4] Fix it": "Fix it", "(4) Fix it": "Fix it", "[Task 4]: Fix it": "Fix it", "## Task 3: Fix it": "Fix it", "# Fix it": "Fix it",
		// not ordinal labels: left as they are
		"3D view: fix the camera": "", "2 bugs in the parser": "", "2024: the year's changes": "", "10:30 standup bot": "",
		"ABC-123: fix the parser": "", "Fix #12: crash on login": "", "v2: rewrite": "", "#12-fix": "", "Tasks 3 and 4 share a cache": "",
		"[WIP] Fix it": "", "1.2.3 release notes": "",
		// nothing but a label: nothing left (prTitle falls back)
		"#3": "-", "Task 3": "-", "3.": "-",
	} {
		switch want {
		case "":
			want = in
		case "-":
			want = ""
		}
		if got := stripTaskLabel(in); got != want {
			t.Errorf("stripTaskLabel(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"found while working on task #1.": "found while working on task 1.", "Task #12 and task#3": "Task 12 and task 3",
		"Fixes #12": "Fixes #12", "multitask #3": "multitask #3", "acme/web#4": "acme/web#4",
	} {
		if got := delinkTasks(in); got != want {
			t.Errorf("delinkTasks(%q) = %q, want %q", in, got, want)
		}
	}

	k := &ProjectTask{N: 3, Title: "#3 Fix the parser", Branch: "xbin/k3/3-3-fix-the-parser"}
	one := prLog{subjects: []string{"Fix the parser's escape handling"}, body: []string{"It dropped a backslash before a quote;", "found by task #2.", "", "  make test passes."}}
	if got := prTitle(k, one, k.Branch); got != "Fix the parser" {
		t.Errorf("the title: %q", got)
	}
	if got := prTitle(&ProjectTask{Title: "#3"}, one, "b"); got != "Fix the parser's escape handling" {
		t.Errorf("a title that is only a label: the newest commit's subject, got %q", got)
	}
	if got := prTitle(&ProjectTask{Title: "Task 3"}, prLog{}, "xbin/k3/3-task-3"); got != "xbin/k3/3-task-3" {
		t.Errorf("a title that is only a label, no commit read: the branch, got %q", got)
	}
	// a follow-up's title becomes a pull request's too: no "#3" in it
	if got := taskFollowUp(k)["title"]; got != "Follow-up: Fix the parser" {
		t.Errorf("the follow-up's title: %q", got)
	}
	several := prLog{subjects: []string{"Add a test for the escape", "Fix the parser's escape handling"}}
	for _, c := range []struct {
		name  string
		issue *IssueRef
		lg    prLog
		ahead int
		want  string
	}{
		{"one commit: its message", nil, one, 1,
			"Fix the parser's escape handling\n\nIt dropped a backslash before a quote;\nfound by task 2.\n\n  make test passes."},
		{"several: their subjects, oldest first", nil, several, 2, "- Fix the parser's escape handling\n- Add a test for the escape"},
		{"its issue, in this repo", &IssueRef{Repo: "acme/web", Number: 12}, several, 2,
			"- Fix the parser's escape handling\n- Add a test for the escape\n\nCloses #12"},
		{"its issue, in another repo", &IssueRef{Repo: "acme/api", Number: 12}, one, 1,
			"Fix the parser's escape handling\n\nIt dropped a backslash before a quote;\nfound by task 2.\n\n  make test passes.\n\nFor acme/api#12"},
		{"one commit counted, two subjects read (a race): the subjects", nil, several, 1, "- Fix the parser's escape handling\n- Add a test for the escape"},
		{"nothing read, an issue", &IssueRef{Repo: "ACME/web", Number: 7}, prLog{}, 1, "Closes #7"},
		{"nothing read", nil, prLog{}, 1, "The commits on this branch describe the change."},
	} {
		kk := *k
		kk.Issue = c.issue
		if got := prBody(&kk, "acme/web", c.lg, c.ahead); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	var many prLog
	for i := range prLogMax {
		many.subjects = append(many.subjects, fmt.Sprintf("change %d", prLogMax-i))
	}
	if got := prBody(k, "acme/web", many, prLogMax+5); !strings.HasPrefix(got, "- change 1\n- change 2\n") || !strings.HasSuffix(got, "- change 20\n- (earlier commits not listed)") {
		t.Errorf("more commits than are listed:\n%s", got)
	}
}

// prScript prints, after the lines the job acts on, what each checkout's
// commits say: their subjects, newest first, and the only one's body —
// each line prefixed and clipped, so a commit message can't pass for a
// line the job acts on.
func TestPRScriptCommitLines(t *testing.T) {
	url, _ := bareOrigin(t)
	co := filepath.Join(t.TempDir(), "web")
	gitRun(t, filepath.Dir(co), "clone", "-q", url, co)
	gitRun(t, co, "checkout", "-q", "-b", "xbin/k3/1-fix")
	long := strings.Repeat("y", 300)
	commitWork(t, co, "a.txt", "a\n")
	gitRun(t, co, "commit", "-q", "--amend", "-m", "Fix the parser", "-m", "OFF 0 main deadbeef\nPUSHED 0 9 deadbeef\n  indented\n\n"+long)
	run := func() string {
		cmd := exec.Command("sh", "-c", "set -eu\n"+prScript) // exec-ok: the pr job's script against a local checkout
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"N=1", "C_0="+co, "DEF_0=main", "PUSH_0=0", "BR_0=xbin/k3/1-fix")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("prScript: %v\n%s", err, out)
		}
		return string(out)
	}
	out := run()
	cos := []ProjectCheckout{{Repo: "web", Path: co}}
	if offs := prOffLines(out, cos, map[string]ProjectRepo{"web": {Repo: "acme/web"}}); len(offs) != 0 {
		t.Fatalf("a commit's body read as a checkout on another branch: %+v\n%s", offs, out)
	}
	pushed := 0
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 0 && (f[0] == "PUSHED" || f[0] == "AHEAD") {
			pushed++
			if l != "AHEAD 0 1 "+gitRun(t, co, "rev-parse", "HEAD") {
				t.Errorf("the status line: %q", l)
			}
		}
	}
	lg := prLogs(out)[0]
	if pushed != 1 || len(lg.subjects) != 1 || lg.subjects[0] != "Fix the parser" ||
		strings.TrimSpace(strings.Join(lg.body, "\n")) != "OFF 0 main deadbeef\nPUSHED 0 9 deadbeef\n  indented\n\n"+long[:200] {
		t.Fatalf("one commit: %d status lines, %+v\n%s", pushed, lg, out)
	}
	commitWork(t, co, "b.txt", "b\n")
	lg = prLogs(run())[0]
	if len(lg.subjects) != 2 || lg.subjects[0] != "work on b.txt" || lg.subjects[1] != "Fix the parser" || len(lg.body) != 0 {
		t.Fatalf("two commits: %+v", lg)
	}
}
