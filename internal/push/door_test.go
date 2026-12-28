package push

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// aliceShell is alice's terminal token on apps/cal: what her agent
// session there authenticates as (its `bx`, its door).
var aliceShell = auth.Principal{Component: "apps/cal", UserID: "alice", Via: "terminal"}

// doorRig is the door's notify_user over an inbox rig: the tool's request
// served as the server would (ServeAPIAs: the principal, /api/xbin
// stripped) by the rig's routes.
type doorRig struct {
	*inboxRig
	tool agenttools.Tool
}

func newDoorRig(t *testing.T) *doorRig {
	r := newInboxRig(t, nil)
	serve := func(w http.ResponseWriter, req *http.Request, p auth.Principal) {
		req = req.WithContext(auth.WithPrincipal(req.Context(), p))
		req.URL.Path = strings.TrimPrefix(req.URL.Path, "/api/xbin")
		r.mux.ServeHTTP(w, req)
	}
	return &doorRig{inboxRig: r, tool: DoorTool(func() *Service { return r.s }, func() Serve { return serve })}
}

func session(id, tile string, p auth.Principal) agenttools.Session {
	return agenttools.Session{ID: id, Tile: tile, API: true, Person: p.UserID, Provider: "fake",
		Principal: func() (auth.Principal, bool) { return p, true }}
}

func (r *doorRig) say(ses agenttools.Session, args map[string]any) agenttools.Result {
	r.t.Helper()
	b, _ := json.Marshal(args)
	res, err := r.tool.Handle(context.Background(), ses, b)
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

const sesA = "0123456789abcdef"

// The session's person gets a row that opens the session and joins its
// group — the tile's row (its cap is the tile's), kind tile.notify — and a
// push with the same link; the answer says what was sent.
func TestDoorNotifyRow(t *testing.T) {
	r := newDoorRig(t)
	r.register(alice, "phone", "handle-alice-1")
	res := r.say(session(sesA, "apps/cal", aliceShell), map[string]any{"title": "**Nightly** check failed", "body": "2 of 40 tests", "level": "important", "key": "nightly"})
	if res.IsError || res.Text != "Listed in alice's notifications as important. Opening it opens this session. A later call with the key nightly replaces it; with done: true it says it is done." {
		t.Fatalf("answer: %+v", res)
	}
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 1 {
		t.Fatalf("rows: %+v", rows)
	}
	row := rows[0]
	if row.Sender != inbox.SenderTile || row.Tile != "apps/cal" || row.Source != "apps/cal" || row.Kind != "tile.notify" ||
		row.Link != "agent/"+sesA || row.Group == nil || row.Group.Key != "agent/"+sesA || row.Group.Title != "cal" ||
		row.Ref != "agent:"+sesA+":nightly" || row.Title != "Nightly check failed" || row.Level != inbox.Important {
		t.Fatalf("row: %+v %+v", row, row.Group)
	}
	if p := r.open(r.relay.waitPushes(1)[0]); p.Link != "agent/"+sesA || p.Kind != "tile.notify" || p.Level != "important" {
		t.Fatalf("payload: %+v", p)
	}
	// the same key again replaces it
	r.say(session(sesA, "apps/cal", aliceShell), map[string]any{"title": "Nightly check failed again", "key": "nightly"})
	if rows := r.rows("alice", inbox.ViewInbox); len(rows) != 1 || rows[0].Count != 2 {
		t.Fatalf("a key's second call: %+v", rows)
	}
	// a scheduled job's key holds across its runs
	job := session("fedcba9876543210", "apps/cal", aliceShell)
	job.Job = "00aa11bb22cc33dd"
	if res := r.say(job, map[string]any{"title": "x", "key": "k"}); res.Structured.(map[string]any)["ref"] != "job:00aa11bb22cc33dd:k" {
		t.Fatalf("a job's ref: %+v", res)
	}
}

// Only the door's own call opens the session: the same token's POST
// /notify, and the door's marker on any other principal, link the tile.
func TestDoorMarkerIsTheSessions(t *testing.T) {
	r := newDoorRig(t)
	if code, out, _ := r.call(aliceShell, "POST", "/notify", map[string]any{"user": "alice", "title": "from bx"}); code != 202 {
		t.Fatalf("a terminal's notify: %d %v", code, out)
	}
	for _, p := range []auth.Principal{cal, {Component: "apps/other", UserID: "alice", Via: "terminal"}} {
		req, _ := http.NewRequestWithContext(context.WithValue(context.Background(), doorKey{}, doorCall{session: sesA, tile: "apps/cal"}),
			http.MethodPost, "/notify", strings.NewReader(`{"user":"alice","title":"marked"}`))
		req = req.WithContext(auth.WithPrincipal(req.Context(), p))
		w := &doorAnswer{header: http.Header{}}
		r.mux.ServeHTTP(w, req)
	}
	for _, row := range r.rows("alice", inbox.ViewInbox) {
		if strings.HasPrefix(row.Link, "agent/") {
			t.Fatalf("a row not the door's links a session: %+v", row)
		}
	}
}

// The door's budgets: three in ten minutes and six an hour a session, two
// important an hour a session and six a day a person; over one the call
// goes quiet (an important one normal), with the numbers. A call that
// wasn't sent costs nothing.
func TestDoorBudgets(t *testing.T) {
	r := newDoorRig(t)
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	prev := doorNow
	doorNow = clock
	t.Cleanup(func() { doorNow = prev })
	s1 := session(sesA, "apps/cal", aliceShell)
	for i := 0; i < 3; i++ {
		if res := r.say(s1, map[string]any{"title": "x"}); !strings.HasPrefix(res.Text, "Listed in alice's notifications as normal.") {
			t.Fatalf("call %d: %s", i+1, res.Text)
		}
	}
	if res := r.say(s1, map[string]any{"title": "x"}); res.Text != "Kept in alice's inbox as quiet: no sound, not counted. You asked normal: "+
		"this session already sent 3 notifications in the last ten minutes (at most 3). Opening it opens this session." {
		t.Fatalf("the fourth in ten minutes: %s", res.Text)
	}
	advance(11 * time.Minute)
	r.say(s1, map[string]any{"title": "x"})
	r.say(s1, map[string]any{"title": "x"})
	r.say(s1, map[string]any{"title": "x"})
	advance(11 * time.Minute)
	if res := r.say(s1, map[string]any{"title": "x"}); !strings.Contains(res.Text, "this session already sent 6 notifications in the last hour (at most 6 an hour)") {
		t.Fatalf("the seventh in an hour: %s", res.Text)
	}
	// important: per session an hour, then per person a day
	advance(2 * time.Hour)
	r.say(s1, map[string]any{"title": "x", "level": "important"})
	r.say(s1, map[string]any{"title": "x", "level": "important"})
	if res := r.say(s1, map[string]any{"title": "x", "level": "important"}); !strings.HasPrefix(res.Text, "Listed in alice's notifications as normal. You asked important: "+
		"this session already sent 2 important notifications in the last hour (at most 2 an hour).") {
		t.Fatalf("the third important of a session's hour: %s", res.Text)
	}
	for i := 0; i < 2; i++ {
		s := session(fmt.Sprintf("%016x", i+1), "apps/cal", aliceShell)
		r.say(s, map[string]any{"title": "x", "level": "important"})
		r.say(s, map[string]any{"title": "x", "level": "important"})
	}
	if res := r.say(session("00000000000000ff", "apps/cal", aliceShell), map[string]any{"title": "x", "level": "important"}); !strings.Contains(res.Text,
		"alice already got 6 important notifications from agent sessions in the last 24 hours (at most 6 a day)") {
		t.Fatalf("the seventh important of a day: %s", res.Text)
	}
	// refused by the route (bob may not read apps/cal): nothing sent, nothing spent
	bobShell := auth.Principal{Component: "apps/cal", UserID: "bob", Via: "terminal"}
	sb := session("00000000000000bb", "apps/cal", bobShell)
	for i := 0; i < 4; i++ {
		if res := r.say(sb, map[string]any{"title": "x"}); res.Text != "Not sent: that user cannot read this tile." {
			t.Fatalf("bob's call %d: %s", i+1, res.Text)
		}
	}
	readable["bob"] = append(readable["bob"], "apps/cal")
	t.Cleanup(func() { readable["bob"] = []string{"apps/other"} })
	if res := r.say(sb, map[string]any{"title": "x"}); !strings.HasPrefix(res.Text, "Listed in bob's notifications as normal.") {
		t.Fatalf("refused calls were counted: %s", res.Text)
	}
}

// Two calls at once see each other.
func TestDoorBudgetConcurrent(t *testing.T) {
	b := &doorBudget{now: time.Now}
	var wg sync.WaitGroup
	levels := make([]string, 10)
	for i := range levels {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			levels[i], _, _ = b.take(sesA, "alice", "important")
		}(i)
	}
	wg.Wait()
	n := map[string]int{}
	for _, l := range levels {
		n[l]++
	}
	if n["important"] != 2 || n["normal"] != 1 || n["quiet"] != 7 {
		t.Fatalf("ten important calls at once: %v", n)
	}
}

// What the person's settings make of it, and who is offered the tool.
func TestDoorAnswersAndOffer(t *testing.T) {
	r := newDoorRig(t)
	if err := r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapNormal}}); err != nil {
		t.Fatal(err)
	}
	s := session(sesA, "apps/cal", aliceShell)
	if res := r.say(s, map[string]any{"title": "x", "level": "important"}); res.Text != "Listed in alice's notifications as normal. You asked important: "+
		"their settings hold this tile's notifications to normal. Opening it opens this session. "+
		"It stays in front of them until they put it away: without a key you can't say it is done." {
		t.Fatalf("capped: %s", res.Text)
	}
	if err := r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapOff}}); err != nil {
		t.Fatal(err)
	}
	if res := r.say(s, map[string]any{"title": "x"}); res.Text != "Not sent: alice has turned this tile's notifications off." {
		t.Fatalf("off: %s", res.Text)
	}
	for _, args := range []string{`{}`, `{"title":"x","level":"urgent"}`, `{"title":"x","key":"Not A Key"}`, `{"title":"x","to":"bob"}`} {
		if res, err := r.tool.Handle(context.Background(), s, json.RawMessage(args)); err == nil && !res.IsError {
			t.Errorf("%s: %+v", args, res)
		}
	}
	codeOnly := s
	codeOnly.API = false
	gone := s
	gone.Principal = func() (auth.Principal, bool) { return auth.Principal{}, false }
	for name, ses := range map[string]agenttools.Session{"a code-only session": codeOnly, "a session whose token is gone": gone} {
		if r.tool.Offered(ses) {
			t.Errorf("%s is offered notify_user", name)
		}
	}
	sub, job := s, s
	sub.Parent, job.Job = "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"
	if !r.tool.Offered(s) || !r.tool.Offered(sub) || !r.tool.Offered(job) {
		t.Error("a session, a sub-agent or a scheduled run is not offered notify_user")
	}
	if DoorTool(func() *Service { return nil }, nil).Offered(s) {
		t.Error("offered without a push plane")
	}
}

// done with a key ends what the session told its person under it (D438) —
// and nothing of another session's or of another person's on the tile —
// at no cost to its budgets.
func TestDoorDone(t *testing.T) {
	r := newDoorRig(t)
	const sesB = "00000000000000bb"
	a, b := session(sesA, "apps/cal", aliceShell), session(sesB, "apps/cal", aliceShell)
	for i, ses := range []agenttools.Session{a, b, a} {
		r.say(ses, map[string]any{"title": "Pick a date", "key": []string{"date", "date", "place"}[i]})
	}
	for range 2 { // (again: there is nothing left to end, and that is what it says)
		if res := r.say(a, map[string]any{"key": "date", "done": true}); res.IsError || res.Text != "Done: nothing under the key date stands in front of them any more." {
			t.Fatalf("done: %+v", res)
		}
	}
	// something to tell, with done: nothing goes, and the answer says so
	if res := r.say(a, map[string]any{"key": "export", "done": true, "title": "The export is ready"}); !strings.HasSuffix(res.Text, " Its title and body were not sent: done only ends what you told them before.") {
		t.Fatalf("done with a title: %+v", res)
	}
	for ref, want := range map[string]inbox.State{"agent:" + sesA + ":date": inbox.Resolved, "agent:" + sesB + ":date": inbox.Unread, "agent:" + sesA + ":place": inbox.Unread} {
		if row := r.byRef(ref); row.State != want {
			t.Errorf("%s: %s, want %s", ref, row.State, want)
		}
	}
	for _, bad := range []map[string]any{{"done": true}, {"done": true, "key": "Not A Key"}} {
		if res := r.say(a, bad); !res.IsError || !strings.Contains(res.Text, "done needs the key") {
			t.Errorf("%v: %+v", bad, res)
		}
	}
	// a third in ten minutes still goes as asked: done spent nothing
	if res := r.say(a, map[string]any{"title": "Third"}); res.Structured.(map[string]any)["level"] != "normal" {
		t.Fatalf("after two calls and two dones: %+v", res)
	}
}

// What a scheduled job's runs told, for the next one: what none has said is
// done — opened, put away or not, which it doesn't say — and what they told
// quietly in the last week; not another job's, a session's, another person's
// or another tile's.
func TestJobToldByItsRuns(t *testing.T) {
	r := newDoorRig(t)
	run := func(session_, job string) agenttools.Session {
		ses := session(session_, "apps/cal", aliceShell)
		ses.Job = job
		return ses
	}
	for i, x := range []struct {
		ses  agenttools.Session
		args map[string]any
	}{
		{run("a1", "job1"), map[string]any{"title": "Sell ACME?", "key": "acme", "level": "normal"}},
		{run("a2", "job1"), map[string]any{"title": "Renew the key", "key": "key"}},
		{run("a2", "job1"), map[string]any{"title": "The report is ready", "key": "report", "level": "quiet"}},
		{run("a3", "job1"), map[string]any{"title": "Settled since", "key": "old"}},
		{run("a4", "job1"), map[string]any{"key": "old", "done": true}},
		{run("b1", "job10"), map[string]any{"title": "Another job's", "key": "acme"}},
		{run("job1", ""), map[string]any{"title": "A session's", "key": "acme"}},
	} {
		if res := r.say(x.ses, x.args); res.IsError {
			t.Fatalf("%d: %+v", i, res)
		}
	}
	keys := func(in []JobTold) (out []string) {
		for _, x := range in {
			out = append(out, x.Key+": "+x.Title)
		}
		slices.Sort(out)
		return out
	}
	check := func(when string) {
		t.Helper()
		open, quiet := r.s.JobTold("alice", "apps/cal", "job1")
		if !slices.Equal(keys(open), []string{"acme: Sell ACME?", "key: Renew the key"}) || !slices.Equal(keys(quiet), []string{"report: The report is ready"}) {
			t.Fatalf("%s: %v, quietly %v", when, open, quiet)
		}
	}
	check("told")
	if _, _, _, err := r.ib.SetState("alice", inbox.Selector{All: true}, inbox.OpDismiss, inbox.ViaWeb); err != nil {
		t.Fatal(err)
	}
	if n := len(r.rows("alice", inbox.ViewInbox)); n != 0 {
		t.Fatalf("%d not put away", n)
	}
	check("put away") // as before: it isn't told what she did
	for _, of := range [][3]string{{"bob", "apps/cal", "job1"}, {"alice", "apps/other", "job1"}, {"alice", "apps/cal", ""}, {"", "apps/cal", "job1"}} {
		if open, quiet := r.s.JobTold(of[0], of[1], of[2]); len(open)+len(quiet) != 0 {
			t.Errorf("%v: %v %v", of, open, quiet)
		}
	}
	// done by a later run, after she put it away: it is said no more
	r.say(run("a5", "job1"), map[string]any{"key": "acme", "done": true})
	if open, _ := r.s.JobTold("alice", "apps/cal", "job1"); !slices.Equal(keys(open), []string{"key: Renew the key"}) {
		t.Fatalf("after its end: %v", open)
	}
}

// Everyone who learns how to notify reads one rule in its words: an agent
// at its door, one that builds a tile, an author in the docs.
func TestNotifyRuleEverywhere(t *testing.T) {
	plain := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(s, "**", "")), " "))
	}
	rule := plain(NotifyRule)
	for _, f := range []string{"workspace-template/AGENTS.md", "docs/sdk.md", "docs/agent-tools.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", f))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plain(string(b)), rule) {
			t.Errorf("%s doesn't say the rule in its words: %s", f, NotifyRule)
		}
	}
	tool := DoorTool(nil, nil)
	if !strings.Contains(tool.Description, "a check that finds nothing sends nothing, not even a quiet one") {
		t.Error("the door's tool doesn't say it of a scheduled run that found nothing")
	}
	if !strings.Contains(tool.Description, NotifyRule) || !strings.Contains(tool.Rules, NotifyRule) {
		t.Error("the door's tool doesn't say the rule")
	}
}
