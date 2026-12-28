package push

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// What xbind says at which level, what ends each, and how a quiet one goes
// out (D438).

func (r *inboxRig) event(session, typ, data string) {
	r.s.AgentEvent("alice", session, "apps/cal", agent.Event{Type: typ, Data: json.RawMessage(data)})
	r.s.Flush()
}

// byRef is alice's row of xbind's own ref.
func (r *inboxRig) byRef(ref string) inbox.Row {
	r.t.Helper()
	for _, row := range r.rows("alice", inbox.ViewAll) {
		if row.Ref == ref {
			return row
		}
	}
	r.t.Fatalf("no row of ref %s", ref)
	return inbox.Row{}
}

// A turn that ended is quiet, one that stopped on an error stands; the
// session's next turn, whoever started it, ends either. A status that says
// nothing of a turn, and one of another session, end neither.
func TestTurnEndUntilTheNextTurn(t *testing.T) {
	r := newInboxRig(t, nil)
	for _, c := range []struct {
		stop  string
		level inbox.Level
		title string
	}{
		{"end_turn", inbox.Quiet, "Agent finished — cal"},
		{"error", inbox.Normal, "Agent stopped — cal"},
		{"max_tokens", inbox.Normal, "Agent stopped — cal"},
	} {
		r.event("s1", agent.EvStatus, `{"status":"running"}`)
		r.event("s1", agent.EvTurnEnd, `{"stopReason":"`+c.stop+`"}`)
		row := r.byRef(turnRef("s1"))
		if row.State != inbox.Unread || row.Level != c.level || row.Title != c.title || row.Needs {
			t.Fatalf("%s: %+v", c.stop, row)
		}
		r.event("s1", agent.EvStatus, `{"status":"idle"}`)
		r.event("s1", agent.EvStatus, `{"title":"renamed"}`)
		r.event("s2", agent.EvStatus, `{"status":"running"}`)
		if row = r.byRef(turnRef("s1")); row.State != inbox.Unread {
			t.Fatalf("%s: ended by a status that is no turn of its: %+v", c.stop, row)
		}
	}
	r.event("s1", agent.EvStatus, `{"status":"running"}`)
	if row := r.byRef(turnRef("s1")); row.State != inbox.Resolved || row.Via != inbox.ViaSource {
		t.Fatalf("the retry: %+v", row)
	}
}

// A session that closes ends what it still asked, and its last turn's error
// once its person had looked; one nobody saw stands.
func TestSessionCloseEndsWhatWasSeen(t *testing.T) {
	r := newInboxRig(t, func(o *Options) { o.Grace = -1 })
	for _, s := range []string{"seen", "unseen"} {
		r.event(s, agent.EvPermissionRequest, `{"pid":"p1"}`)
		r.event(s, agent.EvTurnEnd, `{"stopReason":"error"}`)
	}
	if _, _, _, err := r.ib.SetState("alice", inbox.Selector{Group: "agent/seen"}, inbox.OpRead, inbox.ViaWeb); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"seen", "unseen"} {
		r.s.SessionGone("alice", s, "apps/cal")
	}
	r.s.Flush()
	for ref, want := range map[string]inbox.State{"agent:seen:perm:p1": inbox.Resolved, "agent:unseen:perm:p1": inbox.Resolved,
		turnRef("seen"): inbox.Resolved, turnRef("unseen"): inbox.Unread} {
		if row := r.byRef(ref); row.State != want {
			t.Errorf("%s: %s, want %s", ref, row.State, want)
		}
	}
}

// An agent session's request and question are important and wait; answered —
// the session's own event, whoever answered and wherever — they are done.
func TestAskedUntilAnswered(t *testing.T) {
	r := newInboxRig(t, func(o *Options) { o.Grace = -1 })
	r.event("s1", agent.EvPermissionRequest, `{"pid":"p1","toolCall":{"title":"rm -rf build"}}`)
	r.event("s1", agent.EvElicitRequest, `{"eid":"e1","message":"Which one?"}`)
	for ref, resolved := range map[string]string{"agent:s1:perm:p1": agent.EvPermissionResolved, "agent:s1:q:e1": agent.EvElicitResolved} {
		if row := r.byRef(ref); row.Level != inbox.Important || !row.Needs || row.State != inbox.Unread {
			t.Fatalf("%s: %+v", ref, row)
		}
		r.event("s1", resolved, `{"pid":"p1","eid":"e1","by":"bx on another machine"}`)
		if row := r.byRef(ref); row.State != inbox.Resolved {
			t.Fatalf("%s answered: %+v", ref, row)
		}
	}
}

// The workspace agent's question is important and waits; its backend's word
// that the conversation went on — it calls it needs:<run> — ends it. Its
// report is quiet.
func TestHolderQuestionUntilAnswered(t *testing.T) {
	t.Cleanup(auth.TestSealDelegate(testHolder))
	readable["alice"] = append(readable["alice"], testHolder)
	t.Cleanup(func() {
		readable["alice"] = slices.DeleteFunc(readable["alice"], func(x string) bool { return x == testHolder })
	})
	r := newInboxRig(t, nil)
	holder := auth.Principal{Component: testHolder, Via: "instance", Partition: util.UserPartition("alice")}
	say := func(kind string) inbox.Row {
		t.Helper()
		if code, out, _ := r.call(holder, "POST", "/notify", map[string]any{"user": "alice", "title": "x", "body": "Which?", "link": "#c=42", "kind": kind, "collapseId": "needs:42"}); code != 202 {
			t.Fatal(code, out)
		}
		return r.byRef("agent-conv:42")
	}
	if row := say("question"); row.Level != inbox.Important || !row.Needs {
		t.Fatalf("the question: %+v", row)
	}
	resolve := func(ref, state string) inbox.Row {
		t.Helper()
		if code, out, _ := r.call(holder, "POST", "/notify/resolve", map[string]any{"ref": ref, "state": state}); code != 200 {
			t.Fatal(code, out)
		}
		return r.byRef("agent-conv:42")
	}
	if row := resolve("needs:42", "read"); row.State != inbox.Unread || row.Opened == 0 {
		t.Fatalf("looked at: %+v", row)
	}
	if row := resolve("needs:7", "resolved"); row.State != inbox.Unread {
		t.Fatalf("another conversation's: %+v", row)
	}
	if row := resolve("needs:42", "resolved"); row.State != inbox.Resolved {
		t.Fatalf("answered: %+v", row)
	}
	if row := say("done"); row.Level != inbox.Quiet || row.Needs || row.State != inbox.Unread {
		t.Fatalf("the report: %+v", row)
	}
}

// A scheduled job's notices by JobDone: one, what is stuck, or all of it —
// of that person, that job.
func TestJobDone(t *testing.T) {
	r := newInboxRig(t, nil)
	tell := func(job, ref string, needs, finished bool) {
		r.s.JobNotice(JobNote{User: "alice", Tile: "apps/cal", Job: job, JobName: "N", Title: "x", Collapse: ref, Needs: needs, Finished: finished})
	}
	live := func() string {
		var out []string
		for _, row := range r.rows("alice", inbox.ViewInbox) {
			out = append(out, row.Ref+":"+string(row.Level))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	tell("j1", "waits", true, false)
	tell("j1", "failed", false, false)
	tell("j1", "ran", false, true)
	tell("j2", "other", false, false)
	if got := live(); got != "failed:normal other:normal ran:quiet waits:important" {
		t.Fatalf("told: %s", got)
	}
	r.s.JobDone("bob", "apps/cal", "j1", "", true)
	r.s.JobDone("alice", "apps/cal", "j1", "waits", false)
	if got := live(); got != "failed:normal other:normal ran:quiet" {
		t.Fatalf("answered: %s", got)
	}
	r.s.JobDone("alice", "apps/cal", "j1", "", false)
	if got := live(); got != "other:normal ran:quiet" {
		t.Fatalf("a good run: %s", got)
	}
	r.s.JobDone("alice", "apps/cal", "j1", "", true)
	if got := live(); got != "other:normal" {
		t.Fatalf("the job is gone: %s", got)
	}
}

// xbind's notices about what is someone's: at their level, past the person's
// caps, never made quiet by a budget; done for everyone who was told, or one
// of them; one that isn't pushed says so in its trail.
func TestXbinNoticesUntilDone(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	if err := r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"xbin": inbox.CapOff}}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"alice", "bob"} {
		r.s.XbinNotice(XbinNote{User: u, Tile: "apps/cal", Kind: "tile.partition-switch", Title: "decide", Link: "xbin/partitions", Collapse: "sw",
			Level: inbox.Important, Needs: true, Unpushed: u == "alice"})
	}
	row := r.byRef("sw")
	if row.Level != inbox.Important || !row.Needs || row.Push == nil || row.Push.Why != inbox.WhyBudget {
		t.Fatalf("told: %+v %+v", row, row.Push)
	}
	r.s.ResolveXbin("alice", "apps/other", "sw") // another tile's
	if row = r.byRef("sw"); row.State != inbox.Unread {
		t.Fatal("ended by another tile's word")
	}
	r.s.ResolveXbin("", "apps/cal", "sw")
	if row = r.byRef("sw"); row.State != inbox.Resolved {
		t.Fatalf("done: %+v", row)
	}
	if rows := r.rows("bob", inbox.ViewInbox); len(rows) != 0 {
		t.Fatalf("bob's: %+v", rows)
	}
	// "" is no notice's name: it ends nothing
	r.s.NoticeAbout("alice", "apps/cal", "tile.partition-deleted", "gone", "b", "xbin/partitions", "")
	r.s.ResolveXbin("", "apps/cal", "")
	if rows := r.rows("alice", inbox.ViewInbox); len(rows) != 1 || rows[0].Level != inbox.Normal {
		t.Fatalf("what they must know: %+v", rows)
	}
}

// Quiet pushes go after every other that waits, one worker or more, and none
// of those waits for one: with two workers a quiet one held at the relay
// keeps one of them, never both.
func TestQuietGoesLast(t *testing.T) {
	titles := func(r *inboxRig, got []relayPush) string {
		var out []string
		for _, p := range got {
			out = append(out, r.open(p).Title)
		}
		return strings.Join(out, " ")
	}
	send := func(r *inboxRig, title, level string) {
		t.Helper()
		if code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": title, "level": level}); code != 202 {
			t.Fatal(code, out)
		}
	}
	block, held := make(chan struct{}), make(chan struct{}, 8)
	r := newInboxRig(t, func(o *Options) { o.Workers = 1 })
	r.register(alice, "phone", "handle-alice-1")
	r.relay.block, r.relay.held = block, held
	send(r, "first", "normal")
	<-held // the worker is at the relay with it: the rest waits
	send(r, "q1", "quiet")
	send(r, "q2", "quiet")
	send(r, "n1", "normal")
	send(r, "n2", "important")
	close(block)
	if got := titles(r, r.relay.waitPushes(5)); got != "first n1 n2 q1 q2" {
		t.Fatalf("one worker: %s", got)
	}

	block2, held2 := make(chan struct{}), make(chan struct{}, 8)
	r2 := newInboxRig(t, func(o *Options) { o.Workers = 2 })
	r2.register(alice, "phone", "handle-alice-1")
	r2.relay.block, r2.relay.held = block2, held2
	send(r2, "q1", "quiet")
	send(r2, "q2", "quiet")
	send(r2, "q3", "quiet")
	<-held2 // one worker has q1 at the relay…
	send(r2, "n1", "normal")
	<-held2 // …and the other took n1, not a quiet one
	r2.relay.mu.Lock()
	waiting := len(r2.s.snd.low)
	r2.relay.mu.Unlock()
	close(block2)
	if r2.relay.waitPushes(4); waiting != 2 {
		t.Fatalf("two workers: %d quiet ones wait, want 2", waiting)
	}
}

// A quiet push spends only the half of a budget nothing else needs, and is
// told as held back past it; what isn't quiet still has the rest.
func TestQuietLeavesTheBudget(t *testing.T) {
	r := newInboxRig(t, func(o *Options) {
		o.Limits = DefaultLimits
		o.Limits.User = Rate{PerHour: 1, Burst: 4}
		o.Limits.Tile = Rate{PerHour: 1, Burst: 100}
	})
	r.register(alice, "phone", "handle-alice-1")
	send := func(level string) string {
		t.Helper()
		_, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x", "level": level})
		return out["id"].(string)
	}
	var quiet []string
	for range 3 {
		quiet = append(quiet, send("quiet"))
	}
	r.relay.waitPushes(2)
	r.s.tw.flush("alice")
	if got := r.rowTrail("alice", quiet[2]); got == nil || got.Why != inbox.WhyBudget {
		t.Fatalf("the third quiet one: %+v", got)
	}
	send("normal")
	send("important")
	r.relay.waitPushes(4)
	over := send("normal")
	r.s.tw.flush("alice")
	if got := r.rowTrail("alice", over); got == nil || got.Why != inbox.WhyBudget {
		t.Fatalf("past the whole budget: %+v", got)
	}
	if n := len(r.relay.pushes()); n != 4 {
		t.Fatalf("%d pushes", n)
	}
}

// What a payload leaves out when the text needs the room, one after another:
// the icon first, the id with its count last; the text is never cut for any.
func TestPayloadLeavesOut(t *testing.T) {
	row := &rowRef{id: "n_0123456789abcdefghij", level: "important", group: &inbox.Group{Key: "c=1", Title: "Group title"}, badge: 7, count: 3,
		actions: `[{"id":"archive","label":"Archive"}]`, person: "Ann Smith", picture: strings.Repeat("T", 43)}
	icon := make([]byte, 300)
	var before []string
	for n := 0; n <= 2500; n++ {
		p := Payload{V: 1, WS: "wsid", Kind: "tile", Title: "t", Body: strings.Repeat("ż", n/2)}
		today, _ := fit(p)
		got, err := fitRow(p, row, icon)
		if err != nil || len(got) > maxSealed || !strings.HasPrefix(string(got), string(today[:len(today)-1])) {
			t.Fatalf("n=%d: %d bytes, %v", n, len(got), err)
		}
		var o Payload
		_ = json.Unmarshal(got, &o)
		var has []string
		for name, there := range map[string]bool{"icon": o.Icon != "", "title": o.Group != nil && o.Group.Title != "", "picture": o.Picture != "" && o.Person != nil,
			"actions": o.Actions != "", "group": o.Group != nil, "badge": o.Badge != nil, "level": o.Level != "", "id": o.ID != "" && o.Count == 3} {
			if there {
				has = append(has, name)
			}
		}
		if (o.Picture != "") != (o.Person != nil) || (o.ID != "") != (o.Count != 0) {
			t.Fatalf("n=%d: half of a pair: %s", n, got)
		}
		order := []string{"icon", "title", "picture", "actions", "group", "badge", "level", "id"}
		slices.SortFunc(has, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
		if !slices.Equal(has, order[len(order)-len(has):]) {
			t.Fatalf("n=%d: has %v", n, has)
		}
		if n == 0 {
			before = has
		}
	}
	if len(before) != 8 {
		t.Fatalf("a short text leaves out: %v", before)
	}
}

// Every notification about a tile carries its icon — the tile's, an agent
// session's, a job's, a notice's — and none that is about none.
func TestIconOfTheTileItIsAbout(t *testing.T) {
	r := newInboxRig(t, func(o *Options) {
		o.Grace = -1
		o.Icon = func(tile string) []byte { return []byte("icon of " + tile) }
	})
	r.register(alice, "phone", "handle-alice-1")
	n := 0
	next := func() string {
		n++
		var p Payload
		_ = json.Unmarshal(r.plain(r.relay.waitPushes(n)[n-1]), &p)
		b, err := b64std(p.Icon)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"})
	if got := next(); got != "icon of apps/cal" {
		t.Errorf("a tile's: %q", got)
	}
	r.event("s1", agent.EvPermissionRequest, `{"pid":"p1"}`)
	if got := next(); got != "icon of apps/cal" {
		t.Errorf("an agent session's: %q", got)
	}
	r.s.JobNotice(JobNote{User: "alice", Tile: "apps/other", Job: "j", Title: "x", Collapse: "c"})
	if got := next(); got != "icon of apps/other" {
		t.Errorf("a job's: %q", got)
	}
	r.s.NoticeAbout("alice", "apps/cal", "tile.partition-deleted", "x", "", "", "")
	if got := next(); got != "icon of apps/cal" {
		t.Errorf("a notice's: %q", got)
	}
	r.s.NoticeAbout("alice", "", "account.credential", "x", "", "", "")
	if got := next(); got != "" {
		t.Errorf("an account's: %q", got)
	}
}
