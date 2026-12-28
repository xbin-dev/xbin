package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wireLog stands in for xbind's notification routes (POST /notify, POST
// /notify/resolve, the inbox feature): what was sent and resolved, and
// what xbind answers.
type wireLog struct {
	mu       sync.Mutex
	sent     []xbin.UserNotification
	resolves []string // user|ref|state
	// rows is what each person has in front of them, by xbind's own rules
	// (docs/protocol/notifications.md §States): "user|ref" → its row
	rows map[string]*wireRow
	// slow, when set, runs before a resolve is taken
	slow func(ref, state string)
	// answer is what xbind made of a notification (nil: stored as sent)
	answer     func(n xbin.UserNotification) (xbin.NotifyResult, error)
	resolveErr error
	noInbox    bool
	old        bool                          // an xbind from before D438: "inbox/1" alone
	onSend     func(n xbin.UserNotification) // runs as xbind takes it (before the template logs it)
}

// stays is how an answer ends about one that isn't quiet.
func stays(key string) string {
	return fmt.Sprintf(` It stays in front of them until it is done: when you find it settled, or they say so, end it with notify_user {"key": %q, "done": true}.`, key)
}

// wireRow is a person's row: over once it is done — or, a quiet one, seen.
type wireRow struct {
	xbin.UserNotification
	sends  int
	opened bool
	over   bool
}

// has is what user has in front of them, "kind ref" each, sorted: quiet ones,
// or those that aren't.
func (l *wireLog) has(user string, quiet bool) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.rows {
		if r.User == user && !r.over && (r.Level == xbin.NotificationQuiet) == quiet {
			out = append(out, r.Kind+" "+r.CollapseID)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// stands is has: what isn't quiet.
func (l *wireLog) stands(user string) string { return l.has(user, false) }

func (l *wireLog) row(user, ref string) *wireRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.rows[user+"|"+ref]
}

func withWire(ag *Agent, grace time.Duration) *wireLog {
	l := &wireLog{rows: map[string]*wireRow{}}
	p := newNeedsPusher(func(ctx context.Context, n xbin.UserNotification) error { _, err := l.result(ctx, n); return err })
	p.sendResult, p.resolve, p.grace, p.log = l.result, l.resolve, grace, ag.db
	p.probe = func(context.Context) (int, bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		switch {
		case l.noInbox:
			return inboxNone, true
		case l.old:
			return inboxOne, true
		}
		return inboxTwo, true
	}
	ag.needs = p
	return l
}

// xbindCollapse is xbind's own rule for a collapse id and a resolved ref
// (internal/push: collapseRe): the stand-in refuses what xbind refuses —
// a real model's first keyless notify_user met that refusal, which no
// test here had.
var xbindCollapse = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

func (l *wireLog) result(_ context.Context, n xbin.UserNotification) (xbin.NotifyResult, error) {
	if n.CollapseID != "" && !xbindCollapse.MatchString(n.CollapseID) {
		return xbin.NotifyResult{}, fmt.Errorf("notify: 400 Bad Request: collapseId: 1–64 of A–Z a–z 0–9 . _ : - (%q)", n.CollapseID)
	}
	l.mu.Lock()
	l.sent = append(l.sent, n)
	answer, on, noInbox := l.answer, l.onSend, l.noInbox
	key := n.User + "|" + n.CollapseID
	was := l.rows[key]
	if l.rows[key] = (&wireRow{UserNotification: n, sends: 1}); was != nil {
		l.rows[key].sends += was.sends
	}
	l.mu.Unlock()
	if on != nil {
		on(n)
	}
	if answer != nil {
		return answer(n)
	}
	if noInbox {
		return xbin.NotifyResult{}, nil
	}
	return xbin.NotifyResult{ID: "n_1", Level: orStr(n.Level, xbin.NotificationNormal)}, nil
}

func (l *wireLog) resolve(_ context.Context, user, ref, state string) error {
	if !xbindCollapse.MatchString(ref) {
		return fmt.Errorf("notify/resolve: 400 Bad Request: refs: each 1–64 of A–Z a–z 0–9 . _ : - (%q)", ref)
	}
	l.mu.Lock()
	slow := l.slow
	l.mu.Unlock()
	if slow != nil {
		slow(ref, state)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resolves = append(l.resolves, user+"|"+ref+"|"+state)
	if l.resolveErr != nil {
		return l.resolveErr
	}
	for _, r := range l.rows {
		if r.CollapseID == ref && (user == "" || r.User == user) {
			r.opened = r.opened || state == xbin.NotificationRead
			r.over = r.over || state != xbin.NotificationRead || r.Level == xbin.NotificationQuiet || l.old
		}
	}
	return nil
}

func (l *wireLog) all() []xbin.UserNotification {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]xbin.UserNotification(nil), l.sent...)
}

func (l *wireLog) resolved() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.resolves...)
}

// kinds is what was sent, as kind:level.
func (l *wireLog) notes(kind string) []xbin.UserNotification {
	var out []xbin.UserNotification
	for _, n := range l.all() {
		if n.Kind == kind {
			out = append(out, n)
		}
	}
	return out
}

func notifySpecNames(specs []toolSpec) map[string]bool {
	m := map[string]bool{}
	for _, s := range specs {
		m[s.Function.Name] = true
	}
	return m
}

// notify_user is offered to every top-level run of every class — and to no
// subagent, channel run, trigger answering into a chat, hosted
// conversation, tile agent session or workspace agent.
func TestNotifyUserOffered(t *testing.T) {
	for _, cls := range []string{classInternal, classWeb, classCoding} {
		cfg := defaultConfig()
		cfg.Class = cls
		if !notifySpecNames(toolSpecs(cfg, 0, nil))["notify_user"] {
			t.Errorf("class %s: a top-level run is not offered notify_user", cls)
		}
		if notifySpecNames(toolSpecs(cfg, 1, nil))["notify_user"] {
			t.Errorf("class %s: a subagent is offered notify_user", cls)
		}
	}
	ch := defaultConfig()
	ch.Channel = true
	if notifySpecNames(toolSpecs(ch, 0, nil))["notify_user"] {
		t.Error("a channel's run (or a trigger that answers into a chat) is offered notify_user")
	}
	prev := tileModeOn.Load()
	tileModeOn.Store(true)
	tile := notifySpecNames(toolSpecs(defaultConfig(), 0, nil))["notify_user"]
	tileModeOn.Store(prev)
	if tile {
		t.Error("a tile agent session is offered notify_user (xbind's door has its own)")
	}
	prevWS := wsModeOn.Load()
	wsModeOn.Store(true)
	ws := notifySpecNames(toolSpecs(defaultConfig(), 0, nil))["notify_user"]
	wsModeOn.Store(prevWS)
	if ws {
		t.Error("the sealed workspace agent is offered notify_user (its notices are xbind's, D241)")
	}
	hosted := &Run{ID: teamIDBase + 5}
	if notifySpecNames(hostedToolSpecs(hosted, toolSpecs(defaultConfig(), 0, nil)))["notify_user"] {
		t.Error("a hosted conversation is offered notify_user")
	}
	// and refused if called anyway
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	withWire(ag, 0)
	sub := &Run{ID: 9, Depth: 1, RootID: 1, ParentID: 1}
	if _, err := ag.runTool(context.Background(), sub, defaultConfig(), "notify_user", map[string]any{"title": "x"}); err == nil {
		t.Error("a subagent's notify_user call went through")
	}
	if _, err := ag.runTool(context.Background(), &Run{ID: 3}, ch, "notify_user", map[string]any{"title": "x"}); err == nil {
		t.Error("a channel run's notify_user call went through")
	}
}

// GET /tools shows it like any other built-in.
func TestNotifyUserInToolsView(t *testing.T) {
	_, mux := accessFixture(t)
	w := callAs(t, mux, asAlice, "GET", "/tools", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"notify_user","source":"builtin"`) {
		t.Fatalf("GET /tools: %d %s", w.Code, w.Body.String())
	}
}

// A chat's call reaches the conversation's owner — not its other members —
// linking and grouping the conversation, at the level asked, under its
// key's ref; the answer says what was sent.
func TestNotifyUserFromChat(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	l := withWire(ag, 0)
	f := fakeOf(ag)
	f.on(lastUser("tell me"), callTools(tc("n1", "notify_user", `{"title":"**Price** dropped","body":"ACME is at 99.","level":"important","key":"price-below-100"}`))).once()
	f.on(lastIs("tool", ""), say("told"))
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	send(t, ag, id, "tell me")
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "told") })
	got := l.notes("notify")
	if len(got) != 1 {
		t.Fatalf("sent %d notify_user notifications (carol and dave are members, not its person): %+v", len(got), got)
	}
	n := got[0]
	if n.User != "alice" || n.Title != "Price dropped" || n.Body != "ACME is at 99." || n.Link != fmt.Sprintf("#c=%d", id) ||
		n.Level != xbin.NotificationImportant || n.Group != fmt.Sprintf("c=%d", id) || n.GroupTitle != "t" ||
		n.CollapseID != fmt.Sprintf("notify:c%d:price-below-100", id) || n.Needs {
		t.Fatalf("notification: %+v", n)
	}
	res := toolResultOf(t, db, id, "n1")
	if res != "Listed in alice's notifications as important. Opening it opens this conversation. It stays in front of them until it is done: "+
		`when you find it settled, or they say so, end it with notify_user {"key": "price-below-100", "done": true}.` {
		t.Fatalf("answer: %q", res)
	}
}

// toolResultOf is the tool result of call id in run's transcript.
func toolResultOf(t *testing.T, db *DB, run int64, call string) string {
	t.Helper()
	var s string
	waitFor(t, "the result of "+call, func() bool {
		_ = db.q.QueryRow(`SELECT content FROM messages WHERE run_id=? AND role='tool' AND tool_call_id=?`, run, call).Scan(&s)
		return s != "" && s != "(running…)"
	})
	return s
}

// Who it reaches and where it leads, by the run: a schedule's, a
// watcher's and a trigger's runs reach their owner, and a key holds across
// an automation's runs; a conversation that belongs to no person, or to a
// tile, reaches nobody.
func TestNotifyUserTargets(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	withWire(ag, 0)
	cases := []struct {
		st         runStamp
		user, ref  string
		why        string
		placeIsRun bool
	}{
		{st: runStamp{Owner: "bob", Visibility: visPrivate, Origin: "schedule", OriginID: 7}, user: "bob", ref: "notify:schedule:7:k"},
		{st: runStamp{Owner: "bob", Visibility: visPrivate, Origin: "watcher", OriginID: 8}, user: "bob", ref: "notify:watcher:8:k"},
		{st: runStamp{Owner: "carol", Visibility: visPrivate, Origin: "trigger", OriginID: 2}, user: "carol", ref: "notify:trigger:2:k"},
		{st: runStamp{Owner: "alice", Visibility: visPrivate, Origin: "api"}, user: "alice", placeIsRun: true},
		{st: runStamp{Owner: "", Visibility: visTeam, Origin: "schedule", OriginID: 9}, why: "belongs to no one in particular"},
		{st: runStamp{Owner: "el:apps/other", Visibility: visPrivate, Origin: "api"}, why: "apps/other, a tile, not a person"},
	}
	for _, c := range cases {
		id := runAs(t, ag, c.st, false)
		root, _ := db.getRun(id)
		tgt := ag.notifyTargetOf(root)
		if c.why != "" {
			if tgt.user != "" || !strings.Contains(tgt.why, c.why) {
				t.Errorf("%+v: target %+v (want nobody: %s)", c.st, tgt, c.why)
			}
			out, err := ag.toolNotify(context.Background(), root, defaultConfig(), map[string]any{"title": "x"})
			if err != nil || !strings.HasPrefix(out, "Not sent: "+tgt.why) {
				t.Errorf("%+v: answer %q, %v", c.st, out, err)
			}
			continue
		}
		want := c.ref
		if c.placeIsRun {
			want = fmt.Sprintf("notify:c%d:k", id)
		}
		if tgt.user != c.user || tgt.link != fmt.Sprintf("#c=%d", id) || notifyCallRef(tgt, "k", 0) != want {
			t.Errorf("%+v: target %+v, ref %s (want %s to %s)", c.st, tgt, notifyCallRef(tgt, "k", 0), want, c.user)
		}
	}
}

// A watcher's round that tells the person is kept, like state_changed.
func TestNotifyUserKeepsWatcherRound(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	l := withWire(ag, 0)
	f := fakeOf(ag)
	f.on(lastUser(watcherCheck), callTools(tc("w1", "notify_user", `{"title":"It changed"}`))).once()
	f.on(lastIs("tool", ""), say("no change"))
	s := &Schedule{Name: "w", Cron: "@every 1h", Goal: "watch the price", Watcher: true, Owner: "bob", Visibility: visPrivate}
	sid, err := db.createSchedule(s)
	if err != nil {
		t.Fatal(err)
	}
	s.ID = sid
	ag.fireWatcher(s)
	waitFor(t, "a notification", func() bool { return len(l.notes("notify")) == 1 })
	s, _ = db.getSchedule(sid)
	waitStatus(t, db, s.RunID, statusIdle)
	if !strings.Contains(transcript(db, s.RunID), "no change") {
		t.Fatalf("the round that notified was discarded:\n%s", transcript(db, s.RunID))
	}
	if n := l.notes("notify")[0]; n.User != "bob" || n.CollapseID != fmt.Sprintf("notify:watcher:%d:_1", sid) {
		t.Fatalf("notification: %+v", n)
	}
}

// The template's budgets: three a turn, six an hour per place, two
// important an hour per place, six important a day per person — over one,
// the call is recorded quiet (an important over its own, normal) and the
// answer gives the numbers.
func TestNotifyUserBudgets(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	withWire(ag, 0)
	call := func(root *Run, level string) string {
		t.Helper()
		out, err := ag.toolNotify(context.Background(), root, defaultConfig(), map[string]any{"title": "x", "level": level})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	turn := func(id int64) *Run {
		_, _ = db.q.Exec(`UPDATE runs SET turn_started=? WHERE id=?`, now()+1, id) // a new turn (a second later)
		r, _ := db.getRun(id)
		return r
	}
	age := func(id int64) { _, _ = db.q.Exec(`UPDATE notify_log SET at_ms=at_ms-7200000 WHERE root=?`, id) } // two hours ago

	// per turn
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
	r, _ := db.getRun(id)
	for i := 0; i < 3; i++ {
		if out := call(r, "normal"); !strings.HasPrefix(out, "Listed in alice's notifications as normal.") {
			t.Fatalf("call %d: %q", i+1, out)
		}
	}
	if out := call(r, "normal"); out != "Kept in alice's inbox as quiet: no sound, not counted, and gone once they looked at it. You asked normal: "+
		"you already sent 3 notifications this turn (at most 3 a turn). Opening it opens this conversation." {
		t.Fatalf("the fourth of a turn: %q", out)
	}
	if out := call(r, "quiet"); !strings.HasPrefix(out, "Kept in alice's inbox as quiet") || strings.Contains(out, "You asked") {
		t.Fatalf("quiet is never over a budget: %q", out)
	}
	// per hour, over turns
	r = turn(id)
	_ = call(r, "normal")
	_ = call(r, "normal")
	r = turn(id)
	_ = call(r, "normal") // the sixth of the hour
	if out := call(r, "normal"); !strings.Contains(out, "this conversation already sent 6 notifications in the last hour (at most 6 an hour)") {
		t.Fatalf("the seventh of an hour: %q", out)
	}
	// important per place an hour: an hour later
	age(id)
	r = turn(id)
	_ = call(r, "important")
	_ = call(r, "important")
	if out := call(r, "important"); out != "Listed in alice's notifications as normal. You asked important: this conversation already sent 2 important "+
		"notifications in the last hour (at most 2 an hour). Opening it opens this conversation."+stays("_12") {
		t.Fatalf("the third important of an hour: %q", out)
	}
	// important per person a day, across conversations
	for i := 0; i < 2; i++ {
		other := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
		o, _ := db.getRun(other)
		_ = call(o, "important")
		_ = call(o, "important")
	}
	other := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
	o, _ := db.getRun(other)
	if out := call(o, "important"); !strings.Contains(out, "alice already got 6 important notifications from this agent in the last 24 hours (at most 6 a day)") {
		t.Fatalf("the seventh important of a day: %q", out)
	}
	// an automation's runs share its budget
	s1 := runAs(t, ag, runStamp{Owner: "bob", Visibility: visPrivate, Origin: "schedule", OriginID: 4}, false)
	s2 := runAs(t, ag, runStamp{Owner: "bob", Visibility: visPrivate, Origin: "schedule", OriginID: 4}, false)
	a, _ := db.getRun(s1)
	b, _ := db.getRun(s2)
	_ = call(a, "important")
	_ = call(a, "important")
	if out := call(b, "important"); !strings.Contains(out, "this automation already sent 2 important notifications in the last hour") {
		t.Fatalf("an automation's next run: %q", out)
	}
}

// Two calls at once see each other: a turn's fourth is quiet whatever runs
// beside it.
func TestNotifyUserBudgetConcurrent(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	withWire(ag, 0)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
	r, _ := db.getRun(id)
	var wg sync.WaitGroup
	outs := make([]string, 8)
	for i := range outs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outs[i], _ = ag.toolNotify(context.Background(), r, defaultConfig(), map[string]any{"title": "x"})
		}(i)
	}
	wg.Wait()
	sent := 0
	for _, o := range outs {
		if strings.HasPrefix(o, "Listed in alice's notifications as normal.") {
			sent++
		}
	}
	if sent != 3 {
		t.Fatalf("%d of 8 calls at once went out normal (want 3): %q", sent, outs)
	}
}

// covers D347 — past xbind's flood bound and its quiet room a call is
// refused: the answer gives xbind's words and how many of the turn's calls
// it refused (the real-model run's A4: "the agent stopped at 10", told no
// number); refused calls spend none of the template's budgets; a new turn
// counts afresh.
func TestNotifyUserRefusedCount(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	l := withWire(ag, 0)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
	r, _ := db.getRun(id)
	call := func() string {
		t.Helper()
		out, err := ag.toolNotify(context.Background(), r, defaultConfig(), map[string]any{"title": "x"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const words = "this tile is past xbin's flood bound (20 at once, 120 an hour as asked, then 120 at once, 120 an hour kept quiet); this one was refused, not stored"
	l.answer = func(xbin.UserNotification) (xbin.NotifyResult, error) {
		return xbin.NotifyResult{}, fmt.Errorf("%w: %s", xbin.ErrNotifyRateLimited, words)
	}
	call()
	call()
	if out := call(); out != "Not sent: "+words+". xbin has refused 3 notify_user calls of yours this turn: say what they held in your answer instead; it stays in this conversation." {
		t.Fatalf("the third refused: %q", out)
	}
	// they spent nothing: the next three still interrupt
	l.mu.Lock()
	l.answer = nil
	l.mu.Unlock()
	for i := 0; i < 3; i++ {
		if out := call(); !strings.HasPrefix(out, "Listed in alice's notifications as normal.") {
			t.Fatalf("after refusals, call %d: %q", i+1, out)
		}
	}
	// a new turn counts its own (the earlier calls a minute back, the turn started this second)
	_, _ = db.q.Exec(`UPDATE notify_log SET at_ms=at_ms-60000`)
	_, _ = db.q.Exec(`UPDATE runs SET turn_started=? WHERE id=?`, now(), id)
	r, _ = db.getRun(id)
	l.mu.Lock()
	l.answer = func(xbin.UserNotification) (xbin.NotifyResult, error) {
		return xbin.NotifyResult{}, fmt.Errorf("%w: %s", xbin.ErrNotifyRateLimited, words)
	}
	l.mu.Unlock()
	if out := call(); !strings.Contains(out, "xbin has refused 1 notify_user call of yours this turn") {
		t.Fatalf("a new turn's first refused: %q", out)
	}
}

// What xbind made of it is what the answer says: the person's cap, xbind's
// budget, the person's "off", a deployment that isn't the primary, the
// tile's call limit, an xbind with no inbox.
func TestNotifyUserAnswers(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	l := withWire(ag, 0)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
	r, _ := db.getRun(id)
	ask := func(level, key string) string {
		t.Helper()
		args := map[string]any{"title": "Done", "level": level}
		if key != "" {
			args["key"] = key
		}
		out, err := ag.toolNotify(context.Background(), r, defaultConfig(), args)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = db.q.Exec(`UPDATE notify_log SET at_ms=at_ms-90000000`)             // the budgets aside…
		_, _ = db.q.Exec(`UPDATE runs SET turn_started=? WHERE id=?`, now()+1, id) // …the turn's too
		return out
	}
	cases := []struct {
		answer     func(xbin.UserNotification) (xbin.NotifyResult, error)
		noInbox    bool
		old        bool
		level, key string
		want       string
	}{
		{answer: func(xbin.UserNotification) (xbin.NotifyResult, error) {
			return xbin.NotifyResult{ID: "n", Level: "normal"}, nil
		},
			level: "important", want: "Listed in alice's notifications as normal. You asked important: their settings hold this agent's notifications to normal. Opening it opens this conversation." + stays("_1")},
		{answer: func(xbin.UserNotification) (xbin.NotifyResult, error) {
			return xbin.NotifyResult{ID: "n", Level: "quiet", Limited: true}, nil
		}, level: "normal", want: "Kept in alice's inbox as quiet: no sound, not counted, and gone once they looked at it. You asked normal: xbin's budget for this agent's notifications to them is spent for now, so it was stored lower. Opening it opens this conversation."},
		{answer: func(xbin.UserNotification) (xbin.NotifyResult, error) { return xbin.NotifyResult{}, nil },
			level: "normal", want: "Not sent: alice has turned this agent's notifications off. Your answer stays in this conversation."},
		{answer: func(xbin.UserNotification) (xbin.NotifyResult, error) {
			return xbin.NotifyResult{Suppressed: true}, nil
		},
			level: "normal", want: "Not sent: this agent runs as a deployment that is not its tile's primary, which never notifies anyone (xbin lists it as would-notify)."},
		{answer: func(xbin.UserNotification) (xbin.NotifyResult, error) {
			return xbin.NotifyResult{}, fmt.Errorf("%w: slow down", xbin.ErrNotifyRateLimited)
		}, level: "normal", want: "Not sent: slow down. xbin has refused 1 notify_user call of yours this turn: say what they held in your answer instead; it stays in this conversation."},
		{answer: func(xbin.UserNotification) (xbin.NotifyResult, error) { // xbind's flood bound kept it quiet (D347): its words
			return xbin.NotifyResult{ID: "n", Level: "quiet", Limited: true, Why: "this tile sent more than xbin's flood bound (20 at once, 120 an hour), so it was stored quiet"}, nil
		}, level: "normal", want: "Kept in alice's inbox as quiet: no sound, not counted, and gone once they looked at it. You asked normal: this tile sent more than xbin's flood bound (20 at once, 120 an hour), so it was stored quiet. Opening it opens this conversation."},
		{noInbox: true, level: "important", want: "Handed to xbin for alice: this xbind keeps no notification inbox and no levels. Opening it opens this conversation."},
		{noInbox: true, level: "quiet", want: "Not sent: this xbind keeps no notification inbox, so a quiet notification has nowhere to go. Your answer stays in this conversation."},
		{level: "normal", key: "build", want: "Listed in alice's notifications as normal. Opening it opens this conversation." + stays("build")},
		{level: "normal", key: "build", want: "Listed in alice's notifications as normal. Opening it opens this conversation. It replaced your earlier notification with the key build." + stays("build")},
		{level: "quiet", want: "Kept in alice's inbox as quiet: no sound, not counted, and gone once they looked at it. Opening it opens this conversation."},
		// an xbind from before the two kinds: what it said there
		{old: true, level: "important", want: "Listed in alice's notifications as important. Opening it opens this conversation."},
		{old: true, level: "quiet", want: "Kept in alice's inbox as quiet: not pushed, not counted. Opening it opens this conversation."},
	}
	for i, c := range cases {
		l.mu.Lock()
		l.answer, l.noInbox, l.old = c.answer, c.noInbox, c.old
		l.mu.Unlock()
		ag.needs.mu.Lock()
		ag.needs.inboxAt = time.Time{} // asked again
		ag.needs.mu.Unlock()
		if got := ask(c.level, c.key); got != c.want {
			t.Errorf("case %d:\n got: %s\nwant: %s", i, got, c.want)
		}
	}
	// a call xbind didn't take spends no budget: rows not sent are 'unsent', the one past its flood bound 'refused'
	var unsent, refused int
	_ = db.q.QueryRow(`SELECT count(*) FROM notify_log WHERE state='unsent'`).Scan(&unsent)
	_ = db.q.QueryRow(`SELECT count(*) FROM notify_log WHERE state='refused'`).Scan(&refused)
	if unsent != 2 || refused != 1 { // the suppressed one, the one they turned off; the rate-limited one
		t.Fatalf("%d rows unsent (want 2), %d refused (want 1)", unsent, refused)
	}
	// bad arguments are the model's to fix
	for _, args := range []map[string]any{{}, {"title": "x", "level": "urgent"}, {"title": "x", "key": "Has Spaces"}} {
		if _, err := ag.toolNotify(context.Background(), r, defaultConfig(), args); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
	// long text is cut, and the answer says so
	out, _ := ag.toolNotify(context.Background(), r, defaultConfig(), map[string]any{"title": strings.Repeat("é", 90), "body": strings.Repeat("b", 500)})
	n := l.all()[len(l.all())-1]
	if len([]rune(n.Title)) != notifyTitleMax || len([]rune(n.Body)) != notifyBodyMax || !strings.Contains(out, "(Cut to 80 characters of title and 400 of body.)") {
		t.Fatalf("cut: %d %d %q", len([]rune(n.Title)), len([]rune(n.Body)), out)
	}
}

// The automatic notifications' levels: what finished is quiet, anything else
// isn't (D438) — and to an xbind from before that, the levels it always had
// (D347), or what finished would no longer reach a phone.
func TestAutoLevels(t *testing.T) {
	want := map[string][4]any{ // level, needs; before D438
		needQuestion: {"important", true, "important", true}, needApproval: {"important", true, "important", true}, needLogin: {"important", true, "important", true},
		needHosted: {"important", true, "normal", false},
		needHanded: {"normal", true, "normal", true}, needBlocked: {"normal", true, "normal", true}, needUnfinished: {"normal", true, "normal", false},
		needFailed: {"normal", false, "normal", false}, pushTaskFailed: {"normal", false, "normal", false}, pushCIStuck: {"normal", false, "normal", false},
		pushPRReady: {"normal", true, "normal", false}, pushFinished: {"quiet", false, "normal", false}, pushAllDone: {"quiet", false, "quiet", false},
	}
	for kind, w := range want {
		for i, inbox := range []int{inboxTwo, inboxOne} {
			if lvl, needs := autoLevel(kind, inbox); lvl != w[2*i] || needs != w[2*i+1] {
				t.Errorf("%s, inbox/%d: %s needs=%v (want %v needs=%v)", kind, inbox, lvl, needs, w[2*i], w[2*i+1])
			}
		}
	}
}

// A question goes out important and waiting, grouped by its conversation;
// answering it resolves it for everyone; reading the conversation then has
// nothing left to read.
func TestNeedsNotifyLevelAndResolveOnAnswer(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	l := withWire(ag, 0)
	f := fakeOf(ag)
	f.on(lastUser("book it"), callTools(tc("q1", "ask_user", `{"question":"Which day?"}`))).once()
	f.on(lastUser("monday"), say("booked"))
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	send(t, ag, id, "book it")
	waitStatus(t, db, id, statusWaiting)
	waitFor(t, "the question", func() bool { return len(l.notes(needQuestion)) == 1 })
	n := l.notes(needQuestion)[0]
	if n.Level != xbin.NotificationImportant || !n.Needs || n.Group != fmt.Sprintf("c=%d", id) || n.GroupTitle != "t" {
		t.Fatalf("question: %+v", n)
	}
	send(t, ag, id, "monday")
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "booked") })
	waitFor(t, "a resolve", func() bool { return len(l.resolved()) > 0 })
	waitQuiet(t, ag)
	ag.needs.notifyWait()
	want := fmt.Sprintf("|needs:%d|resolved", id)
	if r := l.resolved(); len(r) != 1 || r[0] != want {
		t.Fatalf("resolves %q (want %q once)", r, want)
	}
}

// Reading a conversation reads its notifications in the reader's inbox:
// theirs only, once, never an admin's view-as.
func TestNotifyResolveOnRead(t *testing.T) {
	ag, mux := accessFixture(t)
	l := withWire(ag, 0)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visTeam, TeamRole: roleViewer, Origin: "chat"}, false) // team: view-as sees it
	r, _ := ag.db.getRun(id)
	if out, _ := ag.toolNotify(context.Background(), r, defaultConfig(), map[string]any{"title": "x", "key": "k"}); !strings.HasPrefix(out, "Listed in alice's notifications") {
		t.Fatal(out)
	}
	read := func(c caller) {
		t.Helper()
		if w := callAs(t, mux, c, "POST", fmt.Sprintf("/runs/%d/read", id), nil); w.Code != 200 {
			t.Fatalf("read: %d %s", w.Code, w.Body.String())
		}
		ag.needs.notifyWait()
	}
	read(asViewAs)
	if r := l.resolved(); len(r) != 0 {
		t.Fatalf("an admin viewing as alice read her notifications: %q", r)
	}
	read(asAlice)
	want := fmt.Sprintf("alice|notify:c%d:k|read", id)
	if r := l.resolved(); len(r) != 1 || r[0] != want {
		t.Fatalf("resolves %q (want %q)", r, want)
	}
	read(asAlice)
	if r := l.resolved(); len(r) != 1 {
		t.Fatalf("a second read asked xbind again: %q", r)
	}
	// a deleted conversation's notifications no longer stand
	if w := callAs(t, mux, asAlice, "DELETE", fmt.Sprintf("/runs/%d", id), nil); w.Code/100 != 2 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	ag.needs.notifyWait()
	want = fmt.Sprintf("|notify:c%d:k|resolved", id)
	if r := l.resolved(); len(r) != 2 || r[1] != want {
		t.Fatalf("resolves after delete %q (want %q last)", r, want)
	}
}

// Answered while its notification went out (the status hook ran before the
// row was written): the pusher sees the run moved on and takes it back.
func TestNeedsNotifyAnsweredWhileSending(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	l := withWire(ag, 0)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}, false)
	if err := db.setStatus(id, statusWaiting, 0, "Which day?", ""); err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	l.onSend = func(xbin.UserNotification) { _ = db.setStatus(id, statusCanceled, 0, "", "") } // stopped as it goes out
	l.mu.Unlock()
	ag.needs.check(ag, id)
	ag.needs.notifyWait()
	want := fmt.Sprintf("|needs:%d|resolved", id)
	if r := l.resolved(); len(r) != 1 || r[0] != want {
		t.Fatalf("resolves %q (want %q)", r, want)
	}
}

// An xbind without the inbox: its "not supported" is no failure, and it is
// not asked again for a while.
func TestNotifyOlderXbind(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	l := withWire(ag, 0)
	l.mu.Lock()
	l.resolveErr = fmt.Errorf("%w (404 Not Found)", xbin.ErrNotificationsUnsupported)
	l.mu.Unlock()
	ag.needs.resolveRefs([]notifyRef{{ref: "a", user: "alice"}, {ref: "b", user: "alice"}}, xbin.NotificationRead)
	ag.needs.notifyWait()
	ag.needs.resolveRefs([]notifyRef{{ref: "c", user: "alice"}}, xbin.NotificationRead)
	ag.needs.notifyWait()
	if r := l.resolved(); len(r) != 1 {
		t.Fatalf("an xbind with no inbox was asked %d times: %q", len(r), r)
	}
	if !ag.needs.inboxGone() {
		t.Fatal("the pusher did not take note that xbind keeps no inbox")
	}
}

// xbin_call cannot reach xbind's notification and status routes — however
// the path is spelled — and says what to use instead.
func TestXbinCallSideDoorClosed(t *testing.T) {
	for _, p := range []string{"/api/xbin/notify", "/api/xbin/notify/resolve", "/api/xbin/tile-report", "/api/xbin//notify",
		"/api/xbin/./notify", "/api/xbin/%6Eotify", "/api/xbin/x/../notify", "/api/xbin/notify?x=1", "/api/xbin/tile-report/"} {
		why := xbinCallRefused(http.MethodPost, p)
		if why == "" || !strings.Contains(why, "notify_user") {
			t.Errorf("%s: %q", p, why)
		}
		db := newTestDB(t)
		ag := &Agent{db: db}
		if _, err := ag.toolXBinCall(context.Background(), map[string]any{"method": http.MethodPost, "path": p, "body": `{}`}); err == nil ||
			!strings.Contains(err.Error(), "notify_user") {
			t.Errorf("%s: xbin_call answered %v", p, err)
		}
	}
	for _, p := range []string{"/api/apps/calendar/events", "/api/xbin/whoami", "/api/xbin/notifyx", "/api/xbin/notifications"} {
		if why := xbinCallRefused(http.MethodPost, p); why != "" {
			t.Errorf("%s refused: %s", p, why)
		}
	}
	// reading the tiles' reports tells nobody anything: it stays, for every
	// spelling of a read; no method reaches /notify
	for _, m := range []string{http.MethodGet, http.MethodHead} {
		if why := xbinCallRefused(m, "/api/xbin/tile-report"); why != "" {
			t.Errorf("%s /tile-report refused: %s", m, why)
		}
		if why := xbinCallRefused(m, "/api/xbin/notify"); why == "" {
			t.Errorf("%s /notify was let through", m)
		}
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, "", "post"} {
		if why := xbinCallRefused(m, "/api/xbin/tile-report"); why == "" {
			t.Errorf("%q /tile-report was let through", m)
		}
	}
}

// Runs nobody watches are told how to tell the person; others are not.
func TestUnwatchedLine(t *testing.T) {
	cfg := defaultConfig()
	for origin, want := range map[string]string{"schedule": "your answer is kept under Automations either way", "trigger": "your answer is kept under Automations either way",
		"watcher": "the others are discarded", "chat": "", "api": "", "project": ""} {
		got := unwatchedLine(&Run{ID: 4, Origin: origin}, cfg)
		if (want == "") != (got == "") || !strings.Contains(got, want) || want != "" && !strings.Contains(got, notifyNothing) {
			t.Errorf("%s: %q", origin, got)
		}
	}
	for origin, next := range map[string]bool{"schedule": true, "watcher": true, "trigger": false} {
		if got := unwatchedLine(&Run{ID: 4, Origin: origin}, cfg); strings.Contains(got, "The next run looks again") != next {
			t.Errorf("%s, of the run after it: %q", origin, got)
		}
	}
	ch := defaultConfig()
	ch.Channel = true
	if unwatchedLine(&Run{ID: 4, Origin: "trigger"}, ch) != "" {
		t.Error("a trigger that answers into a chat is told of notify_user, which it doesn't have")
	}
	if unwatchedLine(&Run{ID: 5, Origin: "schedule", ParentID: 4, Depth: 1}, cfg) != "" {
		t.Error("a subagent is told of notify_user")
	}
}

// Every collapse id notify_user sends is one xbind takes — with a key of
// the longest kind or none, in a person's partition (conversation ids from
// 2^40) and in an automation's runs — and a call's own never equals a
// key's.
func TestNotifyRefsFitXbind(t *testing.T) {
	key := strings.Repeat("k", notifyKeyMax)
	for _, tgt := range []notifyTarget{{place: fmt.Sprintf("c%d", int64(1)<<40+5)}, {place: "schedule:12", placeIsAuto: true}, {place: "trigger:3", placeIsAuto: true}} {
		for _, ref := range []string{notifyCallRef(tgt, key, 0), notifyCallRef(tgt, "", int64(1)<<40+99), notifyCallRef(tgt, "", 1)} {
			if !xbindCollapse.MatchString(ref) {
				t.Errorf("%s: xbind refuses the collapse id %q", tgt.place, ref)
			}
		}
		if own := notifyCallRef(tgt, "", 7); notifyKeyRE.MatchString(strings.TrimPrefix(own, "notify:"+tgt.place+":")) {
			t.Errorf("a call's own ref %q could be a key's", own)
		}
	}
}

// The one rule of notifications, in the same words wherever an agent is told
// it: the model's own tool, a tile's coding agent, the workspace agent — and
// the SDK's page, which every other tile is built by.
func TestNotifyRuleSaidAlike(t *testing.T) {
	for where, text := range map[string]string{"notify_user": notifyUserDesc, "a tile's coding agent": tileBasePrompt, "the workspace agent": wsPromptText} {
		if !strings.Contains(text, notifyRule) {
			t.Errorf("%s isn't told the rule: %q", where, notifyRule)
		}
	}
	if !strings.Contains(notifyUserDesc, notifyNothing) {
		t.Error("the tool doesn't say that a check that finds nothing sends nothing")
	}
	if strings.Contains(notifyUserDesc, "never pushed") {
		t.Error("a quiet one is pushed too, without a sound (D438)")
	}
}
