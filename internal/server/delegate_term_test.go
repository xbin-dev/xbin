package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/users"
)

// termWorld is a real delegate world with sessions of every kind on apps/x:
// one alice's agent started (agent), one alice opened herself (her
// terminal: shell; her coding agent: own), and dave's terminal (another
// person's).
type termWorld struct {
	*dWorld
	agentCred, person        cred
	agent, shell, own, daves string
}

// openShell opens a terminal session for p on tile, as a browser's /ws/term
// does (the upgrade fails here: it runs with no client).
func (w *dWorld) openShell(p auth.Principal, tile string) string {
	w.t.Helper()
	before := map[string]bool{}
	for _, si := range w.s.Term.ListFor(p.UserID, "", nil) {
		before[si.ID] = true
	}
	r := httptest.NewRequest("GET", "/ws/term?cwd="+tile, nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))
	w.s.Term.ServeWS(httptest.NewRecorder(), r)
	for _, si := range w.s.Term.ListFor(p.UserID, "", nil) {
		if !before[si.ID] && si.Kind != "agent" {
			return si.ID
		}
	}
	w.t.Fatalf("no terminal opened for %s on %s", p.UserID, tile)
	return ""
}

// agentStart starts a tile agent as c's agent, approved by alice.
func (w *dWorld) agentStart(c cred, tile, brief string) string {
	w.t.Helper()
	b := startBody(tile, brief, "provider", "fake")
	r := w.ask(c, "POST", "/api/xbin/term/sessions", b)
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r.ID+"/approve", w.seen("alice", r.ID, `{"harness":"fake","mode":"ask"}`), w.cookie("alice")); rec.Code != 200 {
		w.t.Fatalf("approve the start: %d %s", rec.Code, rec.Body.String())
	}
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", b, c, header(HeaderTicket, r.ID))
	var x struct{ ID string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &x) != nil || x.ID == "" {
		w.t.Fatalf("a start on %s: %d %s", tile, rec.Code, rec.Body.String())
	}
	return x.ID
}

func newTermWorld(t *testing.T) *termWorld {
	t.Helper()
	w := realDelegateWorld(t)
	tw := &termWorld{dWorld: w, agentCred: delegateCred("d-alice"), person: w.cookie("alice")}
	tw.agent = w.agentStart(tw.agentCred, "apps/x", "Goal: a game.")
	waitIdle(t, w, tw.agent)
	alice := auth.Principal{UserID: "alice", Via: "session", User: &users.User{ID: "alice", Role: users.RoleAdmin}}
	dave := auth.Principal{UserID: "dave", Via: "session", User: &users.User{ID: "dave", Role: users.RoleAdmin}}
	tw.shell = w.openShell(alice, "apps/x")
	tw.daves = w.openShell(dave, "apps/x")
	own := w.do(w.full, "POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","mode":"ask"}`, tw.person)
	var o struct{ ID string }
	if json.Unmarshal(own.Body.Bytes(), &o) != nil || o.ID == "" {
		t.Fatalf("alice's own agent session: %d %s", own.Code, own.Body.String())
	}
	tw.own = o.ID
	waitIdle(t, w, tw.own)
	t.Cleanup(func() { w.s.Term.Kill(tw.daves); w.s.Term.Kill(tw.shell) })
	return tw
}

type termListing struct {
	Sessions  []openSession
	Open      int
	Limit     int
	NotListed int
}

func (tw *termWorld) list(c cred) termListing {
	tw.t.Helper()
	rec := tw.do(tw.full, "GET", "/api/xbin/delegate/term-sessions", "", c)
	if rec.Code != 200 {
		tw.t.Fatalf("the listing: %d %s", rec.Code, rec.Body.String())
	}
	return decode[termListing](tw.t, rec)
}

func rowOf(l termListing, id string) (openSession, bool) {
	i := slices.IndexFunc(l.Sessions, func(o openSession) bool { return o.ID == id })
	if i < 0 {
		return openSession{}, false
	}
	return l.Sessions[i], true
}

// gone waits until session id has left the directory (a kill tears down
// asynchronously).
func gone(t *testing.T, w *dWorld, id string) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, live := w.s.Term.Info(id); !live {
			return
		}
	}
	t.Fatalf("session %s is still in the directory", id)
}

// The listing (D321): the person's open sessions on the conversation's
// tiles — terminals and coding-agent sessions — as metadata, who opened
// each by xbind's own record, the count against the limit; another
// person's never; outside the conversation's scope counted only; an
// element principal refused.
func TestDelegateTermSessionsListing(t *testing.T) {
	tw := newTermWorld(t)
	l := tw.list(tw.agentCred)
	a, ok := rowOf(l, tw.agent)
	if !ok || a.By != "this agent" || a.Kind != "agent" || a.Provider != "fake" || a.Tile != "apps/x" || a.Status != "idle" || a.Working || a.Waits || a.LastIO == "" || a.Started == "" {
		t.Fatalf("the agent's own tile agent: %+v (%v)", a, ok)
	}
	sh, ok := rowOf(l, tw.shell)
	if !ok || sh.By != "person" || sh.Kind != "terminal" || sh.Status != "" || sh.Working || sh.Waits || sh.LastIO == "" {
		t.Fatalf("the person's terminal: %+v (%v)", sh, ok)
	}
	if o, ok := rowOf(l, tw.own); !ok || o.By != "person" || o.Kind != "agent" {
		t.Fatalf("the person's own coding agent: %+v (%v)", o, ok)
	}
	if _, ok := rowOf(l, tw.daves); ok {
		t.Fatal("another person's session is listed")
	}
	if l.Open != 3 || l.Limit != 32 || l.NotListed != 0 || len(l.Sessions) != 3 {
		t.Fatalf("open %d of %d, not listed %d, rows %d: want 3 of 32, 0, 3", l.Open, l.Limit, l.NotListed, len(l.Sessions))
	}
	raw := tw.do(tw.full, "GET", "/api/xbin/delegate/term-sessions", "", tw.agentCred).Body.String()
	for _, never := range []string{`"last"`, `"label"`, `"scopes"`, `"net"`, `"title"`} {
		if strings.Contains(raw, never) {
			t.Errorf("the listing carries %s: %s", never, raw)
		}
	}
	// a conversation connected to apps/mail alone: apps/x's sessions are counted, never named
	h, err := tw.store.NewAgentSession("alice", dHolder, &delegation.SessionScope{Tiles: []string{"apps/mail"}}, "local/test")
	if err != nil {
		t.Fatal(err)
	}
	scoped := func(r *http.Request) { delegateCredBare("d-alice")(r); r.Header.Set(HeaderAgentSession, h.ID) }
	if l := tw.list(scoped); len(l.Sessions) != 0 || l.Open != 3 || l.NotListed != 3 {
		t.Fatalf("out of scope: %+v", l)
	}
	// …and ending one of them is the refusal of a session it can't see
	if rec := tw.do(tw.full, "POST", "/api/xbin/delegate/term-sessions/end", `{"ids":["`+tw.agent+`"]}`, scoped); rec.Code != 404 || !strings.Contains(rec.Body.String(), `"refusal":"session"`) {
		t.Fatalf("ending a session outside the conversation's scope: %d %s", rec.Code, rec.Body.String())
	}
	// an element principal — a tile's frame for alice — reaches neither
	for _, c := range []cred{tw.frame("apps/x", "alice"), tw.loginFrame("apps/x", "alice")} {
		if rec := tw.do(tw.full, "GET", "/api/xbin/delegate/term-sessions", "", c); rec.Code != 403 {
			t.Fatalf("an element's listing: %d %s", rec.Code, rec.Body.String())
		}
		if rec := tw.do(tw.full, "POST", "/api/xbin/delegate/term-sessions/end", `{"ids":["`+tw.shell+`"]}`, c); rec.Code != 403 {
			t.Fatalf("an element's end: %d %s", rec.Code, rec.Body.String())
		}
	}
	// the person themselves: these are their agent's routes, not theirs
	if rec := tw.do(tw.full, "GET", "/api/xbin/delegate/term-sessions", "", tw.person); rec.Code != 403 {
		t.Fatalf("the person's own listing: %d %s", rec.Code, rec.Body.String())
	}
}

// Ending (D321): the agent ends a session it opened with no ticket — gone
// from the directory, the count down, the audit row says which; the
// person's own terminal needs their approval — one request, kind end — and
// with the ticket exactly the ticked ids end; another person's session is
// the refusal of one that isn't there; a forged origin changes nothing.
func TestDelegateEndSessions(t *testing.T) {
	tw := newTermWorld(t)
	end := func(body string, c ...cred) *httptest.ResponseRecorder {
		return tw.do(tw.full, "POST", "/api/xbin/delegate/term-sessions/end", body, c...)
	}
	// its own: ended at once
	rec := end(`{"ids":["`+tw.agent+`"]}`, tw.agentCred)
	if rec.Code != 200 {
		t.Fatalf("ending its own: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Ended   []endedRow
		Skipped []skippedRow
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Ended) != 1 || out.Ended[0].ID != tw.agent || out.Ended[0].By != "this agent" || out.Ended[0].Interrupted != "" {
		t.Fatalf("ended: %+v", out)
	}
	gone(t, tw.dWorld, tw.agent)
	if l := tw.list(tw.agentCred); l.Open != 2 {
		t.Fatalf("the count after: %d", l.Open)
	}
	rows, _ := tw.store.Audit.Read("alice", time.Time{}, 50)
	if !slices.ContainsFunc(rows, func(c delegation.Call) bool {
		return c.Path == "/api/xbin/delegate/term-sessions/end" && c.Agent == dHolder && c.Effect && c.Ticket == "" && slices.Equal(c.Sessions, []string{tw.agent})
	}) {
		t.Fatalf("no audit row names the ended session: %+v", rows)
	}

	// the person's terminal: refused with the words of an approval, nothing ended
	rec = end(`{"ids":["`+tw.shell+`"]}`, tw.agentCred)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"refusal":"needs-approval"`) || !strings.Contains(rec.Body.String(), "needs alice's approval") {
		t.Fatalf("the person's terminal without a ticket: %d %s", rec.Code, rec.Body.String())
	}
	if _, live := tw.s.Term.Info(tw.shell); !live {
		t.Fatal("refused, and the terminal ended anyway")
	}
	// a forged origin is no part of an end, and the dry run says the same
	if rec := end(`{"ids":["`+tw.shell+`"],"origin":"agent"}`, tw.agentCred); rec.Code != 400 {
		t.Fatalf("a body that claims an origin: %d %s", rec.Code, rec.Body.String())
	}
	if rec := end(`{"ids":["`+tw.shell+`"]}`, tw.agentCred, header("X-XBin-Origin", "agent"), header(HeaderDryRun, "1")); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"needsApproval":true`) {
		t.Fatalf("the dry run: %d %s", rec.Code, rec.Body.String())
	}
	// a request naming its own is refused (it ends those itself); one naming the person's is filed
	in, _ := json.Marshal(map[string]string{"method": "POST", "path": "/api/xbin/delegate/term-sessions/end", "body": `{"ids":["` + tw.agent + `"]}`})
	if rec := tw.do(tw.full, "POST", "/api/xbin/delegate/requests", string(in), tw.agentCred); rec.Code != 404 {
		t.Fatalf("a request for an ended session: %d %s", rec.Code, rec.Body.String())
	}
	body := `{"ids":["` + tw.shell + `","` + tw.own + `"]}`
	req := tw.ask(tw.agentCred, "POST", "/api/xbin/delegate/term-sessions/end", body)
	if req.Kind != delegation.KindEnd || len(endSessionIDs(req)) != 2 || endSessionIDs(req)[0] != tw.shell {
		t.Fatalf("the request: %+v", req)
	}
	// approved only from a sheet that shows the sessions, with at least one ticked, among those named
	approve := func(b string) *httptest.ResponseRecorder {
		return tw.do(tw.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", b, tw.person)
	}
	if rec := approve(`{}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"review":true`) {
		t.Fatalf("an approve that doesn't say it showed the sessions: %d %s", rec.Code, rec.Body.String())
	}
	if rec := approve(`{"knows":["end"],"end":[]}`); rec.Code != 400 {
		t.Fatalf("nothing ticked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := approve(`{"knows":["end"],"end":["` + tw.daves + `"]}`); rec.Code != 400 {
		t.Fatalf("a tick of a session the request doesn't name: %d %s", rec.Code, rec.Body.String())
	}
	if rec := approve(`{"knows":["end"],"end":["` + tw.shell + `"]}`); rec.Code != 200 {
		t.Fatalf("approve with the terminal ticked: %d %s", rec.Code, rec.Body.String())
	}
	// another body under the ticket: refused, spending nothing
	if rec := end(`{"ids":["`+tw.shell+`"]}`, tw.agentCred, header(HeaderTicket, req.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"refusal":"ticket"`) {
		t.Fatalf("a narrower body under the ticket: %d %s", rec.Code, rec.Body.String())
	}
	rec = end(body, tw.agentCred, header(HeaderTicket, req.ID))
	if rec.Code != 200 {
		t.Fatalf("the approved end: %d %s", rec.Code, rec.Body.String())
	}
	out.Ended, out.Skipped = nil, nil
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Ended) != 1 || out.Ended[0].ID != tw.shell || out.Ended[0].Kind != "terminal" || len(out.Skipped) != 1 || out.Skipped[0].ID != tw.own || out.Skipped[0].Why != "kept" {
		t.Fatalf("the approved end: %+v", out)
	}
	gone(t, tw.dWorld, tw.shell)
	if _, live := tw.s.Term.Info(tw.own); !live {
		t.Fatal("the session the person unticked ended")
	}
	if r, _ := tw.store.Request("alice", req.ID); r.State != delegation.Used || !slices.Equal(r.Ticked, []string{tw.shell}) {
		t.Fatalf("the request after: %+v", r)
	}
	// another person's session, and one that isn't there: the same refusal, nothing told apart
	for _, id := range []string{tw.daves, "nope"} {
		rec := end(`{"ids":["`+id+`"]}`, tw.agentCred)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"refusal":"session"`) {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	if _, live := tw.s.Term.Info(tw.daves); !live {
		t.Fatal("dave's terminal ended")
	}
	in, _ = json.Marshal(map[string]string{"method": "POST", "path": "/api/xbin/delegate/term-sessions/end", "body": `{"ids":["` + tw.daves + `"]}`})
	if rec := tw.do(tw.full, "POST", "/api/xbin/delegate/requests", string(in), tw.agentCred); rec.Code != 404 {
		t.Fatalf("a request for another person's session: %d %s", rec.Code, rec.Body.String())
	}
}

// A session that works ends only when the end says so (D321), and the
// answer says what it interrupted; the older DELETE holds to the same rule.
// An org that keeps agents off the tile keeps ending off it.
func TestDelegateEndWorkingSession(t *testing.T) {
	w := realDelegateWorld(t)
	alice := delegateCred("d-alice")
	busy := w.agentStart(alice, "apps/x", "stall until cancelled")
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if info, _ := w.s.Term.Info(busy); info.Status == "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the stalling session never ran")
		}
	}
	end := func(body string) *httptest.ResponseRecorder {
		return w.do(w.full, "POST", "/api/xbin/delegate/term-sessions/end", body, alice)
	}
	if rec := end(`{"ids":["` + busy + `"]}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"refusal":"working"`) {
		t.Fatalf("a working session without evenIfWorking: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "DELETE", "/api/xbin/term/sessions/"+busy, "", alice); rec.Code != 409 {
		t.Fatalf("the older DELETE of a working session: %d %s", rec.Code, rec.Body.String())
	}
	w.policy.set(func(d *dPolicy) { d.deny["apps/x"] = errExample })
	if rec := end(`{"ids":["` + busy + `"],"evenIfWorking":true}`); rec.Code != 404 {
		t.Fatalf("an org that keeps agents off the tile: %d %s", rec.Code, rec.Body.String())
	}
	w.policy.set(func(d *dPolicy) { delete(d.deny, "apps/x") })
	rec := end(`{"ids":["` + busy + `"],"evenIfWorking":true}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"interrupted":"a turn was running"`) {
		t.Fatalf("evenIfWorking: %d %s", rec.Code, rec.Body.String())
	}
	gone(t, w, busy)
}

var errExample = &OffError{Code: "org", Msg: "the org keeps workspace agents out of apps/x"}

// A start that would open a session past the person's limit is refused by
// its dry run, pointing at the listing and the end (D321).
func TestDelegateStartAtTheLimit(t *testing.T) {
	w := realDelegateWorld(t)
	alice := auth.Principal{UserID: "alice", Via: "session", User: &users.User{ID: "alice", Role: users.RoleAdmin}}
	if err := os.MkdirAll(filepath.Join(w.s.Term.Root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	var ids []string
	t.Cleanup(func() {
		for _, id := range ids {
			w.s.Term.Kill(id)
		}
	})
	for len(ids) < w.s.Term.PerUserLimit(alice) {
		ids = append(ids, w.openShell(alice, "apps/x"))
	}
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", startBody("apps/x", "Goal: x.", "provider", "fake"), delegateCred("d-alice"), header(HeaderDryRun, "1"))
	var d struct {
		Allowed     bool
		Refusal     string
		RefusalCode string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.Allowed || d.RefusalCode != "limit" || !strings.Contains(d.Refusal, "32 of 32 sessions open") || !strings.Contains(d.Refusal, "/api/xbin/delegate/term-sessions") {
		t.Fatalf("a start at the limit, dry: %d %s", rec.Code, rec.Body.String())
	}
	// the open itself, at the limit: 409 with the limit's own code and which limit it was (D320) — what the
	// person's agent reads instead of the words, which name the limit and change with it
	rec = w.do(w.full, "POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","mode":"ask"}`, w.cookie("alice"))
	var e struct{ Error, Refusal, Cap string }
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != http.StatusConflict || e.Refusal != "limit" || e.Cap != "person" || !strings.Contains(e.Error, "32") {
		t.Fatalf("an open at the limit: %d %s — want 409 {refusal: limit, cap: person}", rec.Code, rec.Body.String())
	}
}
