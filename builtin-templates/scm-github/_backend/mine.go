// mine.go — one pull request or issue as the person reads it in the tile's
// own view (inbox.go has the list and mineGuard): GET /api/pull with its
// checks as they run, who reviewed it, whether and how it can be merged and
// what was said; its files with their patches; an issue with its comments.
// All of it with the person's own sign-in, from GitHub's REST API (each call
// conditional). Text people and CI wrote is untrusted: control characters
// and token shapes out, clipped where it says so. What they do about it is
// acts.go.
package main

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	bodyViewMax  = 64 << 10  // a description, a comment
	threadMax    = 100       // comments and reviews, the newest
	filesMax     = 300       // files of a pull request (3 pages)
	patchMax     = 48 << 10  // one file's patch
	patchesTotal = 768 << 10 // all of them in one answer
	checksMax    = 100
)

func (s *srv) mineRoutes(mux *http.ServeMux) {
	for pattern, h := range map[string]handler{
		"GET /api/inbox":              s.handleInbox,
		"PUT /api/seen":               s.handleSeen,
		"GET /api/pull":               s.handleMyPull,
		"GET /api/pull/files":         s.handleMyFiles,
		"GET /api/issue":              s.handleMyIssue,
		"GET /api/checks/log":         s.handleMyLog,
		"GET /api/checks/annotations": s.handleMyAnnotations,
		"POST /api/comment":           s.handleMyComment,
		"POST /api/pull/review":       s.handleMyReview,
		"POST /api/pull/merge":        s.handleMyMerge,
		"POST /api/pull/draft":        s.handleMyDraft,
		"POST /api/pull/rerun":        s.handleMyRerun,
		"POST /api/state":             s.handleMyState,
		"GET /api/tell":               s.handleMyTell,
		"PUT /api/tell":               s.handleMyTell,
	} {
		mux.HandleFunc(pattern, s.mineGuard(h))
	}
}

// person is someone on GitHub as the view names them.
type person struct {
	Login string `json:"login"`
	Bot   bool   `json:"bot,omitempty"`
}

func personOf(u ghUser) person { return person{Login: cleanLogin(u.Login), Bot: u.Type == "Bot"} }

type reviewer struct {
	person
	State string `json:"state"` // approved | changes_requested | commented | dismissed | asked
	At    int64  `json:"at,omitempty"`
}

type checkLine struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Group       string `json:"group,omitempty"` // the workflow it belongs to
	State       string `json:"state"`           // failed | running | queued | ok | skipped | cancelled
	Words       string `json:"words,omitempty"` // what it says of itself
	Started     int64  `json:"started,omitempty"`
	Completed   int64  `json:"completed,omitempty"`
	Job         string `json:"job,omitempty"` // its log: GET /api/checks/log?job=
	Annotations int    `json:"annotations,omitempty"`
	URL         string `json:"url,omitempty"`
}

type checksView struct {
	State string      `json:"state"` // success | failure | pending | none
	OK    int         `json:"ok"`
	Total int         `json:"total"`
	List  []checkLine `json:"list"`
	Error string      `json:"error,omitempty"`
}

type mergeView struct {
	State   string   `json:"state"` // clean | unstable | has_hooks | blocked | behind | dirty | draft | unknown
	Can     bool     `json:"can"`
	Methods []string `json:"methods,omitempty"` // of merge, squash, rebase: what the repo allows
	Default string   `json:"default,omitempty"` // the one the person used last there, else the repo's first
}

type canView struct {
	Review bool `json:"review,omitempty"` // approve or ask for changes: not their own
	Ready  bool `json:"ready,omitempty"`  // draft → ready, and back
	Close  bool `json:"close,omitempty"`
	Reopen bool `json:"reopen,omitempty"`
	Rerun  bool `json:"rerun,omitempty"` // finished runs that failed, and reruns are offered here
}

type threadItem struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // comment | review | review-comment
	Author person `json:"author"`
	Mine   bool   `json:"mine,omitempty"`
	Body   string `json:"body"`
	State  string `json:"state,omitempty"`
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line,omitempty"`
	URL    string `json:"url,omitempty"`
	At     int64  `json:"at"`
}

type pullView struct {
	Repo     string       `json:"repo"`
	Number   int          `json:"number"`
	Title    string       `json:"title"`
	Body     string       `json:"body"`
	Clipped  bool         `json:"clipped,omitempty"` // Body goes on, on GitHub
	State    string       `json:"state"`             // open | closed | merged
	Draft    bool         `json:"draft,omitempty"`
	URL      string       `json:"url,omitempty"`
	Author   person       `json:"author"`
	Mine     bool         `json:"mine,omitempty"`
	Head     refSide      `json:"head"`
	Base     refSide      `json:"base"`
	Add      int          `json:"add"`
	Del      int          `json:"del"`
	Files    int          `json:"files"`
	Commits  int          `json:"commits"`
	Created  int64        `json:"created"`
	Updated  int64        `json:"updated"`
	Ended    int64        `json:"ended,omitempty"` // merged or closed at
	MergedBy string       `json:"mergedBy,omitempty"`
	Labels   []string     `json:"labels,omitempty"`
	Review   string       `json:"review,omitempty"` // approved | changes | ""
	People   []reviewer   `json:"people"`           // who reviewed it and whose review is asked
	Checks   checksView   `json:"checks"`
	Merge    mergeView    `json:"merge"`
	Can      canView      `json:"can"`
	Thread   []threadItem `json:"thread"`
	Earlier  int          `json:"earlier,omitempty"` // comments before the first of thread
	// RetryAfterMs: GitHub still works out whether it can be merged, or
	// checks run: ask again after it.
	RetryAfterMs int64 `json:"retryAfterMs,omitempty"`
}

// named is the ?repo=&n= of a read.
func named(r *http.Request) (target, error) {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("n"))
	t := target{Repo: q.Get("repo"), Number: n}
	return t, t.check()
}

func (s *srv) handleMyPull(w http.ResponseWriter, r *http.Request, c who) {
	t, err := named(r)
	if err != nil {
		fail(w, err)
		return
	}
	v, err := s.pullView(r.Context(), c, t)
	if err != nil {
		fail(w, err)
		return
	}
	if !c.c.Preview {
		_ = s.look(t.Repo, t.Number, false)
	}
	writeGET(w, r, v)
}

func (s *srv) pullView(ctx context.Context, c who, t target) (*pullView, error) {
	ctx = withUpstreamLimit(ctx, 4)
	var g ghPull
	var repo ghRepo
	var thread []comment
	var checks *checksResp
	var checksErr error
	err := s.withAuth(ctx, c, asPerson, t.Repo, false, func(a ghAuth) error {
		base := s.repoBase(t.Repo)
		if _, err := s.gh.call(ctx, a, http.MethodGet, base+"/pulls/"+strconv.Itoa(t.Number), nil, &g); err != nil {
			return err
		}
		var wg sync.WaitGroup
		var repoErr, threadErr error
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, repoErr = s.gh.call(ctx, a, http.MethodGet, base, nil, &repo)
		}()
		go func() {
			defer wg.Done()
			thread, threadErr = s.timelineAs(ctx, a, t.Repo, t.Number, 0)
		}()
		go func() {
			defer wg.Done()
			checks, checksErr = s.checksAt(ctx, a, t.Repo, g.Head.SHA)
		}()
		wg.Wait()
		if repoErr != nil {
			return repoErr
		}
		return threadErr
	})
	if err != nil {
		return nil, err
	}
	p := s.pullOf(g, true)
	me := ""
	if id := s.signedIn(); id != nil {
		me = id.Login
	}
	v := &pullView{Repo: t.Repo, Number: g.Number, Title: clipText(p.Title, 300), State: p.State, Draft: p.Draft, URL: cleanURL(p.URL),
		Author: personOf(g.User), Mine: strings.EqualFold(g.User.Login, me), Head: p.Head, Base: p.Base,
		Add: g.Additions, Del: g.Deletions, Files: g.ChangedFiles, Commits: g.Commits, Created: ghTime(g.CreatedAt), Updated: p.UpdatedAt}
	v.Body, v.Clipped = clean(p.Body)
	for _, l := range p.Labels {
		if n := cleanName(l, 60); n != "" && len(v.Labels) < 10 {
			v.Labels = append(v.Labels, n)
		}
	}
	if g.MergedBy != nil {
		v.MergedBy = cleanLogin(g.MergedBy.Login)
	}
	v.Ended = ghTime(g.ClosedAt)
	v.People, v.Review = reviewers(&g, thread)
	v.Checks = checksOf(checks, checksErr)
	v.Thread, v.Earlier = threadOf(thread, me)
	open := p.State == "open"
	push := repo.Permissions["push"] || repo.Permissions["admin"] || repo.Permissions["maintain"]
	v.Can = canView{Review: open && !v.Mine, Ready: open && (v.Mine || push), Close: open && (v.Mine || push), Reopen: p.State == "closed" && (v.Mine || push),
		Rerun: open && s.rerunOffered() && len(failedRuns(checks)) > 0}
	v.Merge = s.mergeOf(&g, &repo, push && open)
	if open && (g.Mergeable == nil || v.Checks.State == "pending") {
		v.RetryAfterMs = 10000
		if g.Mergeable == nil {
			v.RetryAfterMs = 3000
		}
	}
	return v, nil
}

// clean is untrusted text for the view and whether it was cut.
func clean(t string) (string, bool) { return cleanText(t, bodyViewMax), len(t) > bodyViewMax }

// mergeOf: whether GitHub would merge it now (its own mergeable_state: what
// branch protection asks counts there), and how the repo allows it.
func (s *srv) mergeOf(g *ghPull, repo *ghRepo, may bool) mergeView {
	m := mergeView{State: cleanWord(g.MergeableState)}
	if g.Mergeable == nil {
		m.State = "unknown"
	}
	if g.Draft {
		m.State = "draft"
	}
	for _, x := range []struct {
		name string
		ok   *bool
	}{{"merge", repo.AllowMerge}, {"squash", repo.AllowSquash}, {"rebase", repo.AllowRebase}} {
		if x.ok == nil || *x.ok { // GitHub says it only to who can push; a refusal then says why
			m.Methods = append(m.Methods, x.name)
		}
	}
	m.Default = s.mergeMethod(repo.FullName, m.Methods)
	m.Can = may && len(m.Methods) > 0 && g.Mergeable != nil && *g.Mergeable && (m.State == "clean" || m.State == "unstable" || m.State == "has_hooks")
	if !may {
		m.Methods, m.Default = nil, ""
	}
	return m
}

// mergeMethod is how the person merged there last, while the repo still
// allows it, else the first it allows.
func (s *srv) mergeMethod(repo string, methods []string) string {
	var last map[string]string
	_ = s.state.Get("merge-method", &last)
	was := last[strings.ToLower(repo)]
	for _, m := range methods {
		if m == was {
			return m
		}
	}
	if len(methods) > 0 {
		return methods[0]
	}
	return ""
}

// reviewers: each person's last opinion, then who is still asked; and what
// they add up to. A comment never takes back an approval, as on GitHub.
func reviewers(g *ghPull, thread []comment) ([]reviewer, string) {
	at := map[string]int{}
	out := []reviewer{}
	for _, cm := range thread {
		if cm.Kind != "review" || cm.Author.Login == g.User.Login {
			continue
		}
		rv := reviewer{person: person{Login: cleanLogin(cm.Author.Login), Bot: cm.Author.Bot}, State: cleanWord(cm.State), At: cm.CreatedAt}
		if rv.Login == "" || rv.State == "" {
			continue
		}
		k, had := at[rv.Login]
		if !had {
			at[rv.Login] = len(out)
			out = append(out, rv)
		} else if rv.State != "commented" || out[k].State == "commented" {
			out[k] = rv
		}
	}
	for _, u := range g.RequestedReviewers {
		if k, had := at[u.Login]; had {
			out[k].State = "asked" // asked again
		} else if l := cleanLogin(u.Login); l != "" {
			out = append(out, reviewer{person: person{Login: l, Bot: u.Type == "Bot"}, State: "asked"})
		}
	}
	for _, t := range g.RequestedTeams {
		if n := cleanName(t.Name, 60); n != "" {
			out = append(out, reviewer{person: person{Login: n}, State: "asked"})
		}
	}
	sum := ""
	for _, rv := range out {
		switch {
		case rv.State == "changes_requested":
			sum = "changes"
		case rv.State == "approved" && sum == "":
			sum = "approved"
		}
	}
	return out, sum
}

// checkRank orders a view's checks: what failed, what runs, the rest.
var checkRank = map[string]int{"failed": 0, "running": 1, "queued": 2, "cancelled": 3, "ok": 4, "skipped": 5}

func checkState(status, conclusion string) string {
	switch {
	case status == "in_progress":
		return "running"
	case status != "completed":
		return "queued"
	}
	switch conclusion {
	case "failure", "timed_out", "action_required", "startup_failure", "error":
		return "failed"
	case "cancelled", "stale":
		return "cancelled"
	case "skipped", "neutral":
		return "skipped"
	}
	return "ok"
}

func checksOf(c *checksResp, err error) checksView {
	v := checksView{State: "none", List: []checkLine{}}
	if err != nil {
		v.Error = errWords(err)
	}
	if c == nil {
		return v
	}
	v.State = c.State
	group := map[string]string{}
	for _, run := range c.WorkflowRuns {
		for _, j := range run.Jobs {
			group[j.ID] = cleanName(run.Name, 120)
		}
	}
	for _, k := range c.Checks {
		v.List = append(v.List, checkLine{ID: k.ID, Name: cleanName(k.Name, 160), Group: group[k.Job], State: checkState(k.Status, k.Conclusion),
			Words: cleanName(k.Title, 300), Started: k.StartedAt, Completed: k.CompletedAt, Job: k.Job, Annotations: k.Annotations, URL: cleanURL(k.URL)})
	}
	for _, st := range c.Statuses {
		status, conclusion := "completed", st.State
		if st.State == "pending" {
			status = "in_progress"
		}
		v.List = append(v.List, checkLine{ID: "status:" + cleanName(st.Context, 160), Name: cleanName(st.Context, 160), State: checkState(status, conclusion),
			Words: cleanName(st.Description, 300), Completed: st.UpdatedAt, URL: cleanURL(st.URL)})
	}
	v.Total = len(v.List)
	for _, k := range v.List {
		if k.State == "ok" || k.State == "skipped" {
			v.OK++
		}
	}
	sort.SliceStable(v.List, func(i, j int) bool { return checkRank[v.List[i].State] < checkRank[v.List[j].State] })
	if len(v.List) > checksMax {
		v.List = v.List[:checksMax]
	}
	return v
}

// failedRuns are the finished workflow runs of a commit that failed: what a
// rerun runs again.
func failedRuns(c *checksResp) (ids []string) {
	if c == nil {
		return nil
	}
	for _, run := range c.WorkflowRuns {
		if run.Status == "completed" && checkState("completed", run.Conclusion) == "failed" {
			ids = append(ids, run.ID)
		}
	}
	return ids
}

// threadOf is what was said, the newest threadMax. A review without words
// is among the reviewers, not here — but for one that decided something.
func threadOf(all []comment, me string) ([]threadItem, int) {
	out := []threadItem{}
	for _, cm := range all {
		body, _ := clean(cm.Body)
		if strings.TrimSpace(body) == "" && (cm.Kind != "review" || cm.State == "commented") {
			continue
		}
		out = append(out, threadItem{ID: cm.ID, Kind: cm.Kind, Author: person{Login: cleanLogin(cm.Author.Login), Bot: cm.Author.Bot},
			Mine: strings.EqualFold(cm.Author.Login, me), Body: body, State: cleanWord(cm.State), Path: cleanName(cm.Path, 1024),
			Line: max(cm.Line, 0), URL: cleanURL(cm.URL), At: cm.CreatedAt})
	}
	if n := len(out) - threadMax; n > 0 {
		return out[n:], n
	}
	return out, 0
}

// --- the files -----------------------------------------------------------------------

type fileView struct {
	Path    string `json:"path"`
	Was     string `json:"was,omitempty"` // its name before
	Status  string `json:"status"`        // added | removed | modified | renamed | …
	Add     int    `json:"add"`
	Del     int    `json:"del"`
	Patch   string `json:"patch,omitempty"`
	Clipped bool   `json:"clipped,omitempty"` // the patch goes on, on GitHub
	None    bool   `json:"none,omitempty"`    // GitHub answers no patch: binary, or too large
}

type filesView struct {
	Files []fileView `json:"files"`
	Total int        `json:"total"` // of the pull request (the list stops at filesMax)
}

func (s *srv) handleMyFiles(w http.ResponseWriter, r *http.Request, c who) {
	t, err := named(r)
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	v := filesView{Files: []fileView{}}
	err = s.withAuth(ctx, c, asPerson, t.Repo, false, func(a ghAuth) error {
		base := s.repoBase(t.Repo) + "/pulls/" + strconv.Itoa(t.Number)
		var g ghPull
		if _, err := s.gh.call(ctx, a, http.MethodGet, base, nil, &g); err != nil {
			return err
		}
		list, err := getAll[struct {
			Filename string `json:"filename"`
			Previous string `json:"previous_filename"`
			Status   string `json:"status"`
			Add      int    `json:"additions"`
			Del      int    `json:"deletions"`
			Patch    string `json:"patch"`
		}](ctx, s.gh, a, base+"/files?per_page=100", "", filesMax)
		if err != nil {
			return err
		}
		v.Files, v.Total = []fileView{}, max(g.ChangedFiles, len(list))
		room := patchesTotal
		for _, f := range list {
			x := fileView{Path: cleanName(f.Filename, 1024), Was: cleanName(f.Previous, 1024), Status: cleanWord(f.Status), Add: f.Add, Del: f.Del, None: f.Patch == "" && f.Status != "renamed"}
			x.Patch, x.Clipped = clipPatch(cleanText(f.Patch, len(f.Patch)), min(patchMax, room))
			room -= len(x.Patch)
			v.Files = append(v.Files, x)
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeGET(w, r, v)
}

// clipPatch cuts a patch to n bytes, at a line's end.
func clipPatch(p string, n int) (string, bool) {
	if len(p) <= n {
		return p, false
	}
	p = clip(p, max(n, 0))
	if i := strings.LastIndexByte(p, '\n'); i >= 0 {
		return p[:i], true
	}
	return "", true
}

// --- an issue ------------------------------------------------------------------------

type issueView struct {
	Repo    string       `json:"repo"`
	Number  int          `json:"number"`
	Title   string       `json:"title"`
	Body    string       `json:"body"`
	Clipped bool         `json:"clipped,omitempty"`
	State   string       `json:"state"` // open | closed
	URL     string       `json:"url,omitempty"`
	Author  person       `json:"author"`
	Mine    bool         `json:"mine,omitempty"`
	Labels  []string     `json:"labels,omitempty"`
	Updated int64        `json:"updated"`
	Can     canView      `json:"can"`
	Thread  []threadItem `json:"thread"`
	Earlier int          `json:"earlier,omitempty"`
}

func (s *srv) handleMyIssue(w http.ResponseWriter, r *http.Request, c who) {
	t, err := named(r)
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	g, err := s.getIssue(ctx, c, t.Repo, t.Number, true, asPerson)
	if err != nil {
		fail(w, err)
		return
	}
	repo, err := s.getRepo(ctx, c, t.Repo, asPerson)
	if err != nil {
		fail(w, err)
		return
	}
	me := ""
	if id := s.signedIn(); id != nil {
		me = id.Login
	}
	v := issueView{Repo: t.Repo, Number: g.Number, Title: clipText(g.Title, 300), State: g.State, URL: cleanURL(g.URL),
		Author: person{Login: cleanLogin(g.Author.Login), Bot: g.Author.Bot}, Mine: strings.EqualFold(g.Author.Login, me), Updated: g.UpdatedAt}
	v.Body, v.Clipped = clean(g.Body)
	for _, l := range g.Labels {
		if n := cleanName(l, 60); n != "" && len(v.Labels) < 10 {
			v.Labels = append(v.Labels, n)
		}
	}
	v.Thread, v.Earlier = threadOf(g.Comments, me)
	may := v.Mine || repo.Permission == "write" || repo.Permission == "admin" || repo.Permission == "maintain" || repo.Permission == "triage"
	v.Can = canView{Close: may && g.State == "open", Reopen: may && g.State != "open"}
	if !c.c.Preview {
		_ = s.look(t.Repo, t.Number, false)
	}
	writeGET(w, r, v)
}

// --- CI's own words ------------------------------------------------------------------

// asMe makes a contract read (checks.go) answer as the person: the page's
// routes never name an identity, and never take one.
func asMe(r *http.Request) *http.Request {
	r = r.Clone(r.Context())
	q := r.URL.Query()
	q.Set("as", asPerson)
	r.URL.RawQuery = q.Encode()
	return r
}

func (s *srv) handleMyLog(w http.ResponseWriter, r *http.Request, c who) {
	r = asMe(r)
	r.SetPathValue("id", r.URL.Query().Get("job"))
	s.handleJobLog(w, r, c)
}

func (s *srv) handleMyAnnotations(w http.ResponseWriter, r *http.Request, c who) {
	r = asMe(r)
	r.SetPathValue("id", r.URL.Query().Get("check"))
	s.handleAnnotations(w, r, c)
}
