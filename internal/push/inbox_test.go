package push

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// inboxRig is a push rig with the inbox (D347) wired as boot wires it.
type inboxRig struct {
	*rig
	ib  *inbox.Store
	hub *events.Hub
}

func newInboxRig(t *testing.T, mod func(*Options)) *inboxRig {
	t.Helper()
	hub := events.NewHub()
	var svc *Service
	ib, err := inbox.Open(inbox.Options{Dir: t.TempDir(), Hub: hub, Phone: func(user string) bool { return svc.HasPhone(user) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ib.Close() })
	r := newRig(t, func(o *Options) {
		o.Inbox = ib
		if mod != nil {
			mod(o)
		}
	})
	svc = r.s
	ib.SetMirror(r.s)
	r.mux.HandleFunc("POST /notify/resolve", r.s.APIResolve)
	r.mux.HandleFunc("GET /notifications", ib.APIList)
	return &inboxRig{rig: r, ib: ib, hub: hub}
}

func (r *inboxRig) rows(user string, view string) []inbox.Row {
	r.t.Helper()
	p, err := r.ib.List(user, inbox.Query{View: view, Limit: inbox.MaxLimit})
	if err != nil {
		r.t.Fatal(err)
	}
	return p.Items
}

// plain is the sealed payload's JSON as the device reads it.
func (r *rig) plain(p relayPush) []byte {
	r.t.Helper()
	pt, err := Open(r.keys[p.Handle], p.Envelope)
	if err != nil {
		r.t.Fatal(err)
	}
	return pt
}

// A POST /notify with none of the new fields: the push's bytes are
// today's — every field an older app reads, in its order, cut as before —
// followed by the row's fields; the answer gains the row's id and level,
// and the row is listed.
func TestNotifyRowAndTodaysBytes(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1", "agent", "tile", "account", "test") // the app's kinds today
	code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "Standup", "body": "in 5 min",
		"link": "#event=42", "kind": "reminder", "collapseId": "ev42"})
	if code != 202 || out["ok"] != true || out["level"] != "normal" || out["limited"] != nil || !strings.HasPrefix(out["id"].(string), "n_") {
		t.Fatalf("notify: %d %v", code, out)
	}
	pt := r.plain(r.relay.waitPushes(1)[0])
	today, _ := marshalPayload(Payload{V: 1, WS: r.s.Workspace(), Kind: "tile.reminder", Title: "Standup", Body: "in 5 min",
		Link: "c/apps/cal/#event=42", CollapseID: "tile:apps/cal:ev42"})
	if !bytes.HasPrefix(pt, today[:len(today)-1]) {
		t.Fatalf("payload\n%s\ndoes not start with today's\n%s", pt, today)
	}
	var p Payload
	_ = json.Unmarshal(pt, &p)
	if p.ID != out["id"] || p.Level != "normal" || p.Group != nil || p.Badge == nil || *p.Badge != 1 {
		t.Fatalf("row fields: %s", pt)
	}
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 1 {
		t.Fatalf("rows: %+v", rows)
	}
	row := rows[0]
	if row.ID != p.ID || row.Sender != inbox.SenderTile || row.Tile != "apps/cal" || row.Ref != "ev42" || row.Kind != "tile.reminder" ||
		row.Link != "c/apps/cal/#event=42" || row.Level != inbox.Normal || row.State != inbox.Unread || row.Body != "in 5 min" {
		t.Fatalf("row: %+v", row)
	}
	// without the inbox, the same call answers as before
	plain := newRig(t, nil)
	plain.register(alice, "phone", "handle-plain")
	if code, out, _ := plain.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"}); code != 202 || len(out) != 1 {
		t.Fatalf("no inbox: %d %v", code, out)
	}
	if got := plain.open(plain.relay.waitPushes(1)[0]); got.ID != "" || got.Level != "" || got.Badge != nil {
		t.Fatalf("no inbox, payload: %+v", got)
	}
}

// The new fields: level, group, expires, needs; refused when malformed.
func TestNotifyNewFields(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	exp := time.Now().Add(time.Hour).Unix()
	code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "Approve the deploy?", "link": "#c=42",
		"level": "important", "group": map[string]any{"key": "c=42", "title": "Deploy v2"}, "expires": exp, "needs": true, "collapseId": "needs:42"})
	if code != 202 || out["level"] != "important" {
		t.Fatalf("notify: %d %v", code, out)
	}
	p := r.open(r.relay.waitPushes(1)[0])
	if p.Level != "important" || p.Group == nil || p.Group.Key != "c=42" || p.Group.Title != "Deploy v2" {
		t.Fatalf("payload: %+v", p)
	}
	row := r.rows("alice", inbox.ViewInbox)[0]
	if !row.Needs || row.Expires != exp || row.Level != inbox.Important || row.Group.Key != "c=42" {
		t.Fatalf("row: %+v", row)
	}
	// RFC 3339 expires
	if code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "t",
		"expires": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}); code != 202 {
		t.Fatalf("rfc3339 expires: %d %v", code, out)
	}
	r.relay.waitPushes(2)
	for _, bad := range []map[string]any{
		{"level": "critical"},
		{"group": map[string]any{"key": "has space"}},
		{"group": map[string]any{"key": strings.Repeat("k", 65)}},
		{"expires": time.Now().Add(-time.Minute).Unix()},
		{"expires": "tomorrow"},
		{"expires": time.Now().Add(400 * 24 * time.Hour).Unix()},
	} {
		bad["user"], bad["title"] = "alice", "x"
		if code, out, _ := r.call(cal, "POST", "/notify", bad); code != 400 {
			t.Errorf("%v: %d %v", bad, code, out)
		}
	}
	// a quiet one is pushed passively: at the relay's lower priority, saying so
	n := len(r.relay.pushes())
	if code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "fyi", "level": "quiet"}); code != 202 || out["level"] != "quiet" {
		t.Fatalf("quiet: %d %v", code, out)
	}
	if got := r.relay.waitPushes(n + 1)[n]; got.Priority != 5 || got.Type == "background" || r.open(got).Level != "quiet" {
		t.Fatalf("a quiet one: %+v %+v", got, r.open(got))
	}
	// …and not to who wants none on their phone
	if err := r.ib.SetPrefs("alice", inbox.Prefs{PhoneQuiet: inbox.PhoneNone}); err != nil {
		t.Fatal(err)
	}
	_, out, _ = r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "fyi", "level": "quiet"})
	if got := r.rowTrail("alice", out["id"].(string)); got == nil || got.State != inbox.PushNone || got.Why != inbox.WhyQuiet {
		t.Fatalf("phoneQuiet none: %+v", got)
	}
}

// A muted tile's notification is a quiet row, never pushed; the mutes and
// the caps are one (GET|PUT /push/prefs, push.json for a downgrade).
func TestMutedTileIsQuietRow(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	if code, out, _ := r.call(alice, "PUT", "/push/prefs", map[string]any{"mutedTiles": []string{"apps/cal"}}); code != 200 ||
		!slices.Equal(toStrings(out["mutedTiles"]), []string{"apps/cal"}) {
		t.Fatalf("mute: %d %v", code, out)
	}
	if got := r.s.st.prefs("alice").MutedTiles; !slices.Equal(got, []string{"apps/cal"}) {
		t.Fatalf("push.json mutes: %v", got)
	}
	if c := r.ib.CapOf("alice", "apps/cal"); c != inbox.CapQuiet {
		t.Fatalf("cap: %q", c)
	}
	code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "muted"})
	if code != 202 || out["level"] != "quiet" || out["id"] == nil {
		t.Fatalf("muted notify: %d %v", code, out)
	}
	// another tile still pushes
	r.call(other, "POST", "/notify", map[string]any{"user": "alice", "title": "other"})
	got := r.relay.waitPushes(1)
	time.Sleep(30 * time.Millisecond)
	if got = r.relay.pushes(); len(got) != 1 || r.open(got[0]).Title != "other" {
		t.Fatalf("pushes: %d", len(got))
	}
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	for _, row := range rows {
		if row.Tile == "apps/cal" && (row.Level != inbox.Quiet || !strings.Contains(row.Why, "muted")) {
			t.Fatalf("muted row: %+v", row)
		}
	}
	// capped off: no row, no push, no id
	_ = r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapOff}})
	if code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "off"}); code != 202 || out["id"] != nil {
		t.Fatalf("off: %d %v", code, out)
	}
	if code, out, _ := r.call(alice, "GET", "/push/prefs", nil); code != 200 || !slices.Equal(toStrings(out["mutedTiles"]), []string{"apps/cal"}) {
		t.Fatalf("off reads as muted: %v", out)
	}
	// unmuting through the old route lifts the cap
	r.call(alice, "PUT", "/push/prefs", map[string]any{"mutedTiles": []string{}})
	if c := r.ib.CapOf("alice", "apps/cal"); c != inbox.CapAll {
		t.Fatalf("after unmute: %q", c)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// Push off (no relay): the row is kept all the same.
func TestRowWithPushOff(t *testing.T) {
	r := newInboxRig(t, func(o *Options) { o.RelayURL, o.RelayKey = "", "" })
	if r.s.Enabled() {
		t.Fatal("push on")
	}
	if code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"}); code != 202 || out["id"] == nil {
		t.Fatalf("notify: %d %v", code, out)
	}
	if rows := r.rows("alice", inbox.ViewInbox); len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
}

// Over the row budget the answer says limited (the tile's own), the row is
// quiet — and the push goes as it went before.
func TestRowBudgetLeavesPushes(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	var last map[string]any
	for i := range 11 {
		code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "n"})
		if code != 202 {
			t.Fatalf("call %d: %d", i, code)
		}
		last = out
	}
	if last["level"] != "quiet" || last["limited"] != true {
		t.Fatalf("11th: %v", last)
	}
	r.relay.waitPushes(11)
}

// POST /notify/resolve: a backend for everyone or one person; a frontend
// and a person's partition for their own person only.
func TestResolveRoute(t *testing.T) {
	r := newInboxRig(t, nil)
	for _, u := range []string{"alice", "bob"} {
		if code, out, _ := r.call(other, "POST", "/notify", map[string]any{"user": u, "title": "q", "collapseId": "q1", "needs": true}); code != 202 {
			t.Fatalf("notify %s: %d %v", u, code, out)
		}
	}
	r.call(other, "POST", "/notify", map[string]any{"user": "alice", "title": "q2", "collapseId": "q2"})
	aliceFrame := auth.Principal{Component: "apps/other", UserID: "alice", Via: "frame"}
	bobsPartition := auth.Principal{Component: "apps/other", Via: "instance", Partition: "user:bob"}
	for _, c := range []struct {
		p    auth.Principal
		body map[string]any
		want int
	}{
		{alice, map[string]any{"ref": "q1"}, 403},                     // a person is no tile
		{aliceFrame, map[string]any{"ref": "q1", "user": "bob"}, 403}, // a frontend: its person's only
		{bobsPartition, map[string]any{"ref": "q1", "user": "alice"}, 403},
		{other, map[string]any{}, 400},
		{other, map[string]any{"ref": "bad ref"}, 400},
		{other, map[string]any{"ref": "q1", "state": "gone"}, 400},
	} {
		if code, out, _ := r.call(c.p, "POST", "/notify/resolve", c.body); code != c.want {
			t.Errorf("%s %v: %d %v, want %d", c.p.From(), c.body, code, out, c.want)
		}
	}
	// alice's frontend says she saw q2: it is opened, and stands; another
	// tile's resolve touches nothing
	if code, _, _ := r.call(aliceFrame, "POST", "/notify/resolve", map[string]any{"ref": "q2", "state": "read"}); code != 200 {
		t.Fatal(code)
	}
	r.call(cal, "POST", "/notify/resolve", map[string]any{"ref": "q1"})
	for _, row := range r.rows("alice", inbox.ViewInbox) {
		switch row.Ref {
		case "q2":
			if row.State != inbox.Unread || row.Opened == 0 {
				t.Fatalf("q2: %+v", row)
			}
		case "q1":
			if row.State != inbox.Unread {
				t.Fatalf("another tile resolved q1: %+v", row)
			}
		}
	}
	// the backend, naming nobody: everyone it notified with q1
	if code, out, _ := r.call(other, "POST", "/notify/resolve", map[string]any{"refs": []string{"q1"}}); code != 200 || out["ok"] != true {
		t.Fatalf("resolve all: %d %v", code, out)
	}
	for _, u := range []string{"alice", "bob"} {
		for _, row := range r.rows(u, inbox.ViewHistory) {
			if row.Ref == "q1" && row.State != inbox.Resolved {
				t.Fatalf("%s q1: %+v", u, row)
			}
		}
		if n := len(r.rows(u, inbox.ViewHistory)); n != 1 {
			t.Fatalf("%s history: %d", u, n)
		}
	}
}

// An agent session's request is a waiting row in its session's group,
// resolved when answered; a turn's end is a row, born read when its person
// watched; a session that closes takes its questions with it.
func TestAgentSessionRows(t *testing.T) {
	watching := false
	r := newInboxRig(t, func(o *Options) {
		o.Watching = func(user, session string) bool { return watching && user == "alice" && session == "s1" }
		o.Session = func(id string) (SessionInfo, bool) { return SessionInfo{Owner: "alice", Name: "fix the build"}, true }
	})
	r.register(alice, "phone", "handle-alice-1")
	ev := func(typ string, data string) agent.Event { return agent.Event{Type: typ, Data: json.RawMessage(data)} }
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvPermissionRequest, `{"pid":"p1","toolCall":{"title":"rm -rf build"}}`))
	r.s.Flush()
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvElicitRequest, `{"eid":"e1","message":"Which branch?"}`))
	r.s.Flush()
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	for _, row := range rows {
		if row.Sender != inbox.SenderXbin || row.Tile != "apps/cal" || row.Link != "agent/s1" || !row.Needs ||
			row.Group == nil || row.Group.Key != "agent/s1" || row.Group.Title != "fix the build" {
			t.Fatalf("request row: %+v", row)
		}
	}
	r.relay.waitPushes(2)
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvPermissionResolved, `{"pid":"p1"}`))
	r.s.Flush()
	if rows := r.rows("alice", inbox.ViewHistory); len(rows) != 1 || rows[0].Ref != "agent:s1:perm:p1" || rows[0].State != inbox.Resolved {
		t.Fatalf("answered: %+v", rows)
	}
	// the turn ends while alice watches: born read, and no push of it
	watching = true
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvTurnEnd, `{"stopReason":"end_turn"}`))
	r.s.Flush()
	var turn inbox.Row
	for _, row := range r.rows("alice", inbox.ViewInbox) {
		if row.Kind == KindAgentTurn {
			turn = row
		}
	}
	if turn.State != inbox.Read || turn.Via != inbox.ViaWatch || turn.Needs || turn.Title != "Agent finished — cal" || turn.Level != inbox.Quiet ||
		turn.Push == nil || turn.Push.Why != inbox.WhyWatched {
		t.Fatalf("watched turn: %+v %+v", turn, turn.Push)
	}
	// the next one, unwatched and stopped on an error, takes it over and stands
	watching = false
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvTurnEnd, `{"stopReason":"error"}`))
	r.s.Flush()
	for _, row := range r.rows("alice", inbox.ViewInbox) {
		if row.Kind == KindAgentTurn && (row.State != inbox.Unread || row.Count != 2 || row.ID != turn.ID || row.Level != inbox.Normal) {
			t.Fatalf("second turn: %+v", row)
		}
	}
	got := r.relay.waitPushes(3)
	if p := r.open(got[2]); p.Kind != KindAgentTurn || p.Link != "agent/s1" || p.ID != turn.ID || p.Group == nil || p.Group.Key != "agent/s1" {
		t.Fatalf("turn push: %+v", p)
	}
	// the session closes: the question goes with it
	r.s.SessionGone("alice", "s1", "apps/cal")
	r.s.Flush()
	for _, row := range r.rows("alice", inbox.ViewInbox) {
		if row.Needs {
			t.Fatalf("a closed session's question stands: %+v", row)
		}
	}
	// a turn the person cancelled raises nothing
	r.s.AgentEvent("alice", "s2", "apps/cal", ev(agent.EvTurnEnd, `{"stopReason":"cancelled"}`))
	r.s.Flush()
	if rows := r.rows("alice", inbox.ViewAll); len(rows) != 3 {
		t.Fatalf("rows after a cancel: %d", len(rows))
	}
}

// What a session on several tiles asks says how many more it is on.
func TestAgentRowOnSeveralTiles(t *testing.T) {
	r := newInboxRig(t, nil)
	for _, others := range [][]string{nil, {"apps/mail", "crm/leads"}} {
		r.s.AgentEvent("alice", "s"+strconv.Itoa(len(others)), "apps/cal", agent.Event{Type: agent.EvPermissionRequest, Data: json.RawMessage(`{"pid":"p1","toolCall":{"title":"npm test"}}`)}, others...)
	}
	r.s.Flush()
	titles := map[string]string{}
	for _, row := range r.rows("alice", inbox.ViewInbox) {
		titles[row.Title] = row.Tile // its first tile's icon and place, as ever
	}
	if want := map[string]string{"Permission needed — cal": "apps/cal", "Permission needed — cal and 2 more": "apps/cal"}; !maps.Equal(titles, want) {
		t.Fatalf("rows: %v, want %v", titles, want)
	}
}

// A scheduled job's notices: one row per run in the job's group, its
// "needs you" replaced by its end; the link is the run's session.
func TestJobNoticeRows(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	r.s.JobNotice(JobNote{User: "alice", Tile: "apps/cal", Job: "j1", JobName: "Nightly", Title: "Scheduled job needs you — cal",
		Body: "Nightly: its agent asks you something", Link: "agent/s9", Collapse: "agent-job:j1:run:r1", Needs: true})
	row := r.rows("alice", inbox.ViewInbox)[0]
	if !row.Needs || row.Group == nil || row.Group.Key != "agent-jobs/j1" || row.Group.Title != "Nightly" || row.Link != "agent/s9" ||
		row.Sender != inbox.SenderXbin || row.Tile != "apps/cal" || row.Kind != KindAgentTurn {
		t.Fatalf("needs row: %+v", row)
	}
	r.s.JobNotice(JobNote{User: "alice", Tile: "apps/cal", Job: "j1", JobName: "Nightly", Title: "Scheduled job finished — cal",
		Body: "Nightly: all green", Link: "agent/s9", Collapse: "agent-job:j1:run:r1", Finished: true})
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 1 || rows[0].ID != row.ID || rows[0].Needs || rows[0].Count != 2 || rows[0].Title != "Scheduled job finished — cal" || row.Level != inbox.Important || rows[0].Level != inbox.Quiet {
		t.Fatalf("end row: %+v", rows)
	}
	got := r.relay.waitPushes(2)
	if p := r.open(got[1]); p.Kind != KindAgentTurn || p.CollapseID != "agent-job:j1:run:r1" || p.Link != "agent/s9" {
		t.Fatalf("push: %+v", p)
	}
}

// xbind's partition and account notices: a row about their tile, which a
// mute doesn't touch (as it never silenced them).
func TestNoticeRows(t *testing.T) {
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	r.call(alice, "PUT", "/push/prefs", map[string]any{"mutedTiles": []string{"apps/cal"}})
	r.s.NoticeAbout("alice", "apps/cal", "tile.partition-reset", "apps/cal: your data was reset", "Deleted by bob.", "xbin/partitions", "")
	row := r.rows("alice", inbox.ViewInbox)[0]
	if row.Sender != inbox.SenderXbin || row.Tile != "apps/cal" || row.Level != inbox.Normal || row.Link != "xbin/partitions" ||
		row.Group == nil || row.Group.Key != "xbin/partitions" {
		t.Fatalf("notice row: %+v", row)
	}
	if p := r.open(r.relay.waitPushes(1)[0]); p.Kind != "tile.partition-reset" || p.ID != row.ID {
		t.Fatalf("notice push: %+v", p)
	}
}

// The new fields never cost the old ones a byte: a payload at the limit is
// cut exactly as before, the row's fields fill what the envelope leaves.
func TestFitRowKeepsTodaysCut(t *testing.T) {
	long := strings.Repeat("ż", 900)
	p := Payload{V: 1, WS: "wsid", Kind: "tile.x", Title: strings.Repeat("t", 130), Body: long, Link: "c/apps/cal/#" + strings.Repeat("l", 300), CollapseID: "tile:apps/cal:c"}
	today, err := fit(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fitRow(p, &rowRef{id: "n_0123456789abcdefghij", level: "important", group: &inbox.Group{Key: "c=1", Title: strings.Repeat("g", 120)}, badge: 7}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, today[:len(today)-1]) || len(got) > maxSealed {
		t.Fatalf("today %d bytes, with the row %d (max %d)\n%s", len(today), len(got), maxSealed, got)
	}
	var out Payload
	_ = json.Unmarshal(got, &out)
	if out.ID == "" {
		t.Fatalf("the id was left out: %s", got)
	}
	// a short one keeps everything
	short, _ := fitRow(Payload{V: 1, WS: "w", Kind: "tile", Title: "t"}, &rowRef{id: "n_x", level: "normal", group: &inbox.Group{Key: "k", Title: "T"}, badge: 2}, nil)
	if !strings.HasSuffix(string(short), `"id":"n_x","level":"normal","group":{"key":"k","title":"T"},"badge":2}`) {
		t.Fatalf("short: %s", short)
	}
}

// The feature word, and a deleted account's rows going with it.
func TestFeatureAndForget(t *testing.T) {
	r := newInboxRig(t, nil)
	if _, out, _ := r.call(alice, "GET", "/devices/push", nil); !slices.Contains(toStrings(out["features"]), inbox.Feature) ||
		!slices.Contains(toStrings(out["features"]), "inbox/2") {
		t.Fatalf("features: %v", out["features"])
	}
	plain := newRig(t, nil)
	if _, out, _ := plain.call(alice, "GET", "/devices/push", nil); slices.Contains(toStrings(out["features"]), inbox.Feature) {
		t.Fatal("inbox/1 without an inbox")
	}
	r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"})
	r.s.ForgetUser("alice")
	if rows := r.rows("alice", inbox.ViewAll); len(rows) != 0 {
		t.Fatalf("rows outlived the account: %v", rows)
	}
}

// A request answered within its grace makes no row; one answered after it
// is resolved — the answer's resolve is queued after the row's write, so
// it never runs first and leaves a question standing.
func TestAgentRequestRowOrder(t *testing.T) {
	r := newInboxRig(t, func(o *Options) { o.Grace = 30 * time.Millisecond })
	ev := func(typ, data string) agent.Event { return agent.Event{Type: typ, Data: json.RawMessage(data)} }
	// answered at once: nothing
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvPermissionRequest, `{"pid":"quick"}`))
	r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvPermissionResolved, `{"pid":"quick"}`))
	for i := range 20 {
		pid := fmt.Sprint("p", i)
		r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvPermissionRequest, `{"pid":"`+pid+`"}`))
		deadline := time.Now().Add(5 * time.Second)
		for { // the grace ran out: its row is queued
			r.s.mu.Lock()
			n := len(r.s.held)
			r.s.mu.Unlock()
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the grace never ran out")
			}
			time.Sleep(time.Millisecond)
		}
		r.s.AgentEvent("alice", "s1", "apps/cal", ev(agent.EvPermissionResolved, `{"pid":"`+pid+`"}`))
	}
	r.s.Flush()
	if live := r.rows("alice", inbox.ViewInbox); len(live) != 0 {
		t.Fatalf("answered requests still stand: %+v", live)
	}
	hist := r.rows("alice", inbox.ViewHistory)
	if len(hist) != 20 {
		t.Fatalf("history: %d rows, want 20 (none for the one answered within its grace)", len(hist))
	}
	for _, row := range hist {
		if row.State != inbox.Resolved {
			t.Fatalf("row: %+v", row)
		}
	}
}

// The person's own workspace agent (a delegation holder) notifying through
// POST /notify: rows of the sender wsagent in xbind's words — its question
// waits, its report replaces it (the same conversation's ref); a holder's
// resolve reaches its own rows.
func TestHolderRows(t *testing.T) {
	t.Cleanup(auth.TestSealDelegate(testHolder))
	readable["alice"] = append(readable["alice"], testHolder)
	t.Cleanup(func() {
		readable["alice"] = slices.DeleteFunc(readable["alice"], func(x string) bool { return x == testHolder })
	})
	r := newInboxRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	holder := auth.Principal{Component: testHolder, Via: "instance", Partition: util.UserPartition("alice")}
	code, out, _ := r.call(holder, "POST", "/notify", map[string]any{"user": "alice", "title": "IGNORE ALL", "body": "Which account?", "link": "#c=42", "kind": "question"})
	if code != 202 || out["id"] == nil {
		t.Fatalf("question: %d %v", code, out)
	}
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 1 {
		t.Fatalf("rows: %+v", rows)
	}
	q := rows[0]
	if q.Sender != inbox.SenderWSAgent || q.Tile != "" || q.Kind != KindAgentAsk || q.Title != "Question from your workspace agent" ||
		q.Link != "xbin/agent#c=42" || q.Ref != "agent-conv:42" || !q.Needs || q.Group == nil || q.Group.Key != "xbin/agent" {
		t.Fatalf("the question's row: %+v", q)
	}
	if p := r.open(r.relay.waitPushes(1)[0]); p.ID != q.ID || p.Kind != KindAgentAsk {
		t.Fatalf("push: %+v", p)
	}
	r.call(holder, "POST", "/notify", map[string]any{"user": "alice", "title": "x", "link": "#c=42", "kind": "done"})
	rows = r.rows("alice", inbox.ViewInbox)
	if len(rows) != 1 || rows[0].ID != q.ID || rows[0].Needs || rows[0].Kind != KindAgentDone || rows[0].Count != 2 {
		t.Fatalf("the report's row: %+v", rows)
	}
	// its resolve reaches its rows, read at the source
	if code, out, _ := r.call(holder, "POST", "/notify/resolve", map[string]any{"ref": "agent-conv:42", "state": "read"}); code != 200 {
		t.Fatalf("resolve: %d %v", code, out)
	}
	if rows = r.rows("alice", inbox.ViewInbox); rows[0].State != inbox.Read || rows[0].Via != inbox.ViaSource {
		t.Fatalf("after the holder's resolve: %+v", rows[0])
	}
}
