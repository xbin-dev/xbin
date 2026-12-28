package push

import (
	"crypto/ecdh"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// trailWatch hears every trail change of a rig (Service.onTrail): a test
// waits for the state it wants on that, never on the clock.
type trailWatch struct {
	r  *rig
	ch chan struct{}
}

func watchTrails(r *rig) *trailWatch {
	w := &trailWatch{r: r, ch: make(chan struct{}, 4096)}
	r.s.onTrail = func(string, string, inbox.Push) {
		select {
		case w.ch <- struct{}{}:
		default:
		}
	}
	return w
}

// until waits for user's log to satisfy ok (a bound only for a test that
// fails).
func (w *trailWatch) until(what, user string, ok func(l []logEntry) bool) []logEntry {
	w.r.t.Helper()
	fail := time.After(10 * time.Second)
	for {
		l := w.r.s.st.logOf(user, maxLog)
		if ok(l) {
			return l
		}
		select {
		case <-w.ch:
		case <-fail:
			w.r.t.Fatalf("%s: the log is %+v", what, l)
		}
	}
}

// settled waits for user's newest notification to leave pending.
func (w *trailWatch) settled(what, user string) logEntry {
	w.r.t.Helper()
	return w.until(what, user, func(l []logEntry) bool { return len(l) > 0 && l[0].Push.State != inbox.PushPending })[0]
}

// rowTrails writes the trails the rig's writer gathered (its window ended
// at once) and answers user's row id's trail.
func (r *inboxRig) rowTrail(user, id string) *inbox.Push {
	r.t.Helper()
	r.s.tw.mu.Lock()
	var users []string
	for u := range r.s.tw.rows {
		users = append(users, u)
	}
	r.s.tw.mu.Unlock()
	for _, u := range users {
		r.s.tw.flush(u)
	}
	row, ok := r.ib.Get(user, id)
	if !ok {
		r.t.Fatalf("no row %s", id)
	}
	return row.Push
}

func (r *rig) notifyAlice(extra map[string]any) string {
	r.t.Helper()
	body := map[string]any{"user": "alice", "title": "Standup", "body": "in 5 min"}
	for k, v := range extra {
		body[k] = v
	}
	code, out, _ := r.call(cal, "POST", "/notify", body)
	if code != 202 {
		r.t.Fatalf("notify: %d %v", code, out)
	}
	id, _ := out["id"].(string)
	return id
}

// Each code of the trail from its real cause (D391): on the row, in the
// log, with xbind's words — the ones known when the row is made born with
// it, the relay's answers landing after.
func TestTrailCodes(t *testing.T) {
	type check struct {
		state, why, words string
	}
	none := func(why string) check { return check{inbox.PushNone, why, inbox.PushWords(why, "")} }
	failed := func(why, detail string) check { return check{inbox.PushFailed, why, inbox.PushWords(why, detail)} }
	cases := []struct {
		name  string
		mod   func(*Options)
		setup func(t *testing.T, r *inboxRig)
		send  func(r *inboxRig) string // the row id
		want  check
	}{
		{name: "pushed", setup: func(t *testing.T, r *inboxRig) { r.register(alice, "phone", "h-pushed-1") },
			want: check{inbox.PushPushed, "", "Sent to 1 phone."}},
		{name: "off", mod: func(o *Options) { o.RelayKey = "" }, setup: func(t *testing.T, r *inboxRig) {}, want: none(inbox.WhyOff)},
		{name: "no-device", setup: func(t *testing.T, r *inboxRig) {}, want: none(inbox.WhyNoDevice)},
		{name: "kinds", setup: func(t *testing.T, r *inboxRig) { r.register(alice, "phone", "h-kinds-01", "agent") }, want: none(inbox.WhyKinds)},
		{name: "stale", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-stale-01")
			r.relay.set(func() { r.relay.unknown["h-stale-01"] = true })
			w := watchTrails(r.rig)
			r.notifyAlice(nil) // the relay's 404 handle_unknown: this one failed, the registration needs a new handle
			if e := w.settled("the first", "alice"); e.Push.State != inbox.PushFailed || e.Push.Why != inbox.WhyStale {
				t.Fatalf("the relay's handle_unknown: %+v", e.Push)
			}
		}, want: none(inbox.WhyStale)},
		{name: "muted", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-muted-01")
			if code, _, _ := r.call(alice, "PUT", "/push/prefs", map[string]any{"mutedTiles": []string{"apps/cal"}}); code != 200 {
				t.Fatal(code)
			}
		}, want: none(inbox.WhyMuted)},
		{name: "quiet, pushed", setup: func(t *testing.T, r *inboxRig) { r.register(alice, "phone", "h-quiet-00") },
			send: func(r *inboxRig) string { return r.notifyAlice(map[string]any{"level": "quiet"}) }, want: check{inbox.PushPushed, "", "Sent to 1 phone."}},
		{name: "quiet", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-quiet-01")
			if err := r.ib.SetPrefs("alice", inbox.Prefs{PhoneQuiet: inbox.PhoneNone}); err != nil {
				t.Fatal(err)
			}
		},
			send: func(r *inboxRig) string { return r.notifyAlice(map[string]any{"level": "quiet"}) }, want: none(inbox.WhyQuiet)},
		{name: "budget (the person's)", mod: func(o *Options) {
			o.Limits = DefaultLimits
			o.Limits.User = Rate{PerHour: 1, Burst: 1}
		}, setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-budget-1")
			r.notifyAlice(map[string]any{"collapseId": "first"})
		}, want: none(inbox.WhyBudget)},
		{name: "budget (the flood bound)", mod: func(o *Options) {
			o.Limits = DefaultLimits
			o.Limits.Tile = Rate{PerHour: 1, Burst: 1}
		}, setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-flood-01")
			r.notifyAlice(map[string]any{"collapseId": "first"})
		}, want: none(inbox.WhyBudget)},
		{name: "queue", mod: func(o *Options) { o.Workers, o.QueueSize = 1, 1 }, setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-queue-01")
			block, held := make(chan struct{}), make(chan struct{}, 8)
			r.relay.block, r.relay.held = block, held
			t.Cleanup(func() { close(block) })
			r.notifyAlice(map[string]any{"collapseId": "a"}) // the worker's, held at the relay
			// Only then the next: sent before the worker takes this one, it is refused,
			// and the queue has room again for the one under test.
			select {
			case <-held:
			case <-time.After(10 * time.Second):
				t.Fatal("the worker never reached the relay with the first")
			}
			r.notifyAlice(map[string]any{"collapseId": "b"}) // the queue's one place
		}, want: none(inbox.WhyQueue)},
		{name: "relay", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-relay-01")
			r.relay.answer(fakeAnswer{401, `{"error":"unknown key","code":"bad_key"}`})
		}, want: failed(inbox.WhyRelay, "bad_key")},
		{name: "relay, no word of its own", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-relay-02")
			r.relay.answer(fakeAnswer{403, `<html>blocked</html>`})
		}, want: failed(inbox.WhyRelay, "HTTP 403")},
		{name: "relay, retries spent", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-relay-03")
			r.relay.answer(codes(503, 503, 503, 503, 503)...)
		}, want: failed(inbox.WhyRelay, "HTTP 503")},
		{name: "apple", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-apple-01")
			r.relay.answer(fakeAnswer{400, `{"error":"APNs refused the notification: BadTopic","code":"apns_refused","reason":"BadTopic","apnsStatus":400}`})
		}, want: failed(inbox.WhyApple, "BadTopic")},
		{name: "apple, retries spent", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-apple-02")
			for range maxAttempts {
				r.relay.answer(fakeAnswer{502, `{"error":"APNs unavailable","code":"apns_unavailable","reason":"InvalidProviderToken","apnsStatus":403}`})
			}
		}, want: failed(inbox.WhyApple, "InvalidProviderToken")},
		{name: "apple, a relay before D392", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-apple-03")
			r.relay.answer(fakeAnswer{400, `{"error":"APNs refused the notification: BadTopic","code":"apns_refused"}`})
		}, want: failed(inbox.WhyRelay, "apns_refused")},
		{name: "gone", setup: func(t *testing.T, r *inboxRig) {
			r.register(alice, "phone", "h-gone-001")
			r.relay.answer(fakeAnswer{410, `{"error":"handle gone (Unregistered)","code":"handle_gone"}`})
		}, want: failed(inbox.WhyGone, "")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newInboxRig(t, c.mod)
			c.setup(t, r)
			w := watchTrails(r.rig)
			send := c.send
			if send == nil {
				send = func(r *inboxRig) string { return r.notifyAlice(nil) }
			}
			id := send(r)
			e := w.settled(c.name, "alice")
			if e.Push.State != c.want.state || e.Push.Why != c.want.why || e.Push.Words != c.want.words || e.Row != id || e.Kind != KindTile ||
				e.Source != "apps/cal" {
				t.Fatalf("the log's: %+v %+v, want %+v", e, e.Push, c.want)
			}
			if got := r.rowTrail("alice", id); got == nil || got.State != c.want.state || got.Why != c.want.why || got.Words != c.want.words {
				t.Fatalf("the row's: %+v, want %+v", got, c.want)
			}
			if c.want.state == inbox.PushFailed {
				if len(e.Devices) != 1 || e.Devices[0].Result != c.want.why || e.Devices[0].Words != c.want.words || e.Push.Devices != 1 || e.Push.Delivered != 0 {
					t.Fatalf("the registration's result: %+v", e.Devices)
				}
			}
			if c.want.state == inbox.PushPushed && (e.Push.Devices != 1 || e.Push.Delivered != 1 || len(e.Devices) != 1 || e.Devices[0].Result != resultOK) {
				t.Fatalf("pushed: %+v %+v", e.Push, e.Devices)
			}
		})
	}
}

// xbind's own senders keep trails too: an agent session's turn, a notice
// to a person without a phone, the person's workspace agent.
func TestTrailOfXbindsSenders(t *testing.T) {
	r := newInboxRig(t, nil)
	w := watchTrails(r.rig)
	r.register(alice, "phone", "h-agent-01", "agent")
	r.s.AgentEvent("alice", "sess1", "apps/cal", agentTurn())
	r.s.Flush()
	e := w.settled("the turn's end", "alice")
	if e.Push.State != inbox.PushPushed || e.Kind != KindAgentTurn || e.Source != inbox.SenderXbin || e.Row == "" {
		t.Fatalf("an agent turn: %+v", e)
	}
	r.s.XbinNotice(XbinNote{User: "bob", Kind: "tile.deleted", Title: "x", Link: "xbin/deleted"})
	if l := r.s.st.logOf("bob", 5); len(l) != 1 || l[0].Push.Why != inbox.WhyNoDevice || l[0].Source != inbox.SenderXbin {
		t.Fatalf("a notice to bob: %+v", l)
	}
	// the workspace agent's row, written by the server: born on its way, then the push plane's word
	born := r.s.AgentBorn("alice", KindAgentApproval, false)
	res, err := r.ib.Add(inbox.Note{User: "alice", Sender: inbox.SenderWSAgent, Kind: KindAgentApproval, Title: "waits", Ref: "agent-approval:1",
		Push: born})
	if err != nil || res.Trail == nil || res.Trail.State != inbox.PushPending || res.Trail.Why != "" {
		t.Fatalf("a row whose push is decided by the server: %+v %v", res, err)
	}
	r.s.AgentNotice("alice", AgentNote{Kind: KindAgentApproval, Title: "waits", Collapse: "agent-approval:1", Row: &res})
	e = w.settled("the agent's", "alice")
	if e.Push.State != inbox.PushPushed || e.Source != inbox.SenderWSAgent || e.Row != res.ID {
		t.Fatalf("the workspace agent's: %+v", e)
	}
	if got := r.rowTrail("alice", res.ID); got == nil || got.State != inbox.PushPushed {
		t.Fatalf("its row: %+v", got)
	}
	// with nothing to push to, the server's row is born saying so
	if g := r.s.AgentBorn("bob", KindAgentApproval, true); g == nil || g.State != inbox.PushNone || g.Why != inbox.WhyNoDevice {
		t.Fatalf("bob's gate: %+v", g)
	}
}

// The workspace agent's notifications the server holds back (D383) or
// drops keep a trail: held for the agent's turn — born so, or said so after
// — then sent as any other, or never (it stopped waiting meanwhile); past
// the server's budget for the person. One log entry a row throughout.
func TestTrailOfTheAgentsHeldPushes(t *testing.T) {
	r := newInboxRig(t, nil)
	w := watchTrails(r.rig)
	r.register(alice, "phone", "h-held-001", "agent")
	add := func(ref string, turn bool) inbox.Result {
		res, err := r.ib.Add(inbox.Note{User: "alice", Sender: inbox.SenderWSAgent, Kind: KindAgentApproval, Title: "waits", Ref: ref,
			Push: r.s.AgentBorn("alice", KindAgentApproval, turn)})
		if err != nil || !res.Stored {
			t.Fatal(err)
		}
		return res
	}
	turnWords := "Waiting for your agent to finish its turn."
	held := add("agent-approval:1", true)
	if got := r.rowTrail("alice", held.ID); got.State != inbox.PushPending || got.Why != inbox.WhyTurn || got.Words != turnWords || got.Devices != 1 {
		t.Fatalf("born held: %+v", got)
	}
	// announced: it goes as any other, the same entry
	r.s.AgentHeld("alice", &held, KindAgentApproval, inbox.WhyTurn) // (said again: changes nothing)
	r.s.AgentNotice("alice", AgentNote{Kind: KindAgentApproval, Title: "waits", Collapse: "agent-approval:1", Row: &held})
	w.settled("announced", "alice")
	if l := r.s.st.logOf("alice", maxLog); len(l) != 1 || l[0].Row != held.ID || l[0].Push.State != inbox.PushPushed {
		t.Fatalf("one entry, pushed: %+v", l)
	}
	// held, said after it was written; then withdrawn before the turn ended
	gone := add("agent-approval:2", false)
	r.s.AgentHeld("alice", &gone, KindAgentApproval, inbox.WhyTurn)
	if got := r.rowTrail("alice", gone.ID); got.Why != inbox.WhyTurn || got.State != inbox.PushPending {
		t.Fatalf("held after: %+v", got)
	}
	r.s.AgentHeld("alice", &gone, KindAgentApproval, inbox.WhyResolved)
	want := "Not sent to a phone: it stopped waiting for you before your agent finished its turn."
	if got := r.rowTrail("alice", gone.ID); got.State != inbox.PushNone || got.Why != inbox.WhyResolved || got.Words != want {
		t.Fatalf("never sent: %+v", got)
	}
	// past the server's budget
	over := add("agent-approval:3", false)
	r.s.AgentHeld("alice", &over, KindAgentApproval, inbox.WhyBudget)
	if got := r.rowTrail("alice", over.ID); got.State != inbox.PushNone || got.Why != inbox.WhyBudget {
		t.Fatalf("over the budget: %+v", got)
	}
	if l := r.s.st.logOf("alice", maxLog); len(l) != 3 {
		t.Fatalf("one entry a row: %+v", l)
	}
}

// A notification with no row — its source turned off, or muted on an
// xbind without the inbox — is in the person's log as muted; a run of them
// from one source is one entry.
func TestTrailMutedWithoutARow(t *testing.T) {
	r := newRig(t, nil) // no inbox
	if code, _, _ := r.call(alice, "PUT", "/push/prefs", map[string]any{"mutedTiles": []string{"apps/cal"}}); code != 200 {
		t.Fatal(code)
	}
	r.notifyAlice(nil)
	r.notifyAlice(map[string]any{"kind": "reminder"})
	l := r.s.st.logOf("alice", maxLog)
	if len(l) != 1 || l[0].Row != "" || l[0].Source != "apps/cal" || l[0].Push.Why != inbox.WhyMuted || l[0].Kind != "tile.reminder" {
		t.Fatalf("muted without an inbox: %+v", l)
	}
	ri := newInboxRig(t, nil)
	if err := ri.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapOff}}); err != nil {
		t.Fatal(err)
	}
	if id := ri.notifyAlice(nil); id != "" {
		t.Fatalf("a row for a source turned off: %s", id)
	}
	if l := ri.s.st.logOf("alice", maxLog); len(l) != 1 || l[0].Row != "" || l[0].Push.Why != inbox.WhyMuted {
		t.Fatalf("turned off: %+v", l)
	}
}

// The alert taken back: once the relay takes the inbox.clear for a quiet row
// read on the web, its trail says cleared, via web, in the log and on the
// row.
func TestTrailClearedWhenTheClearIsSent(t *testing.T) {
	r, _ := clearRig(t, nil, "background")
	w := watchTrails(r.rig)
	r.register(alice, "phone", "handle-phone", appKinds...)
	id := r.notifyAlice(map[string]any{"level": "quiet"})
	if e := w.settled("the push", "alice"); e.Push.State != inbox.PushPushed {
		t.Fatalf("pushed: %+v", e.Push)
	}
	if code, _, _ := r.call(alice, "POST", "/notifications/read", map[string]any{"ids": []string{id}}); code != 200 {
		t.Fatal(code)
	}
	e := w.until("the clear", "alice", func(l []logEntry) bool { return len(l) > 0 && l[0].Push.Cleared != nil })[0]
	want := inbox.PushCleared{Via: inbox.ViaWeb, Words: "Taken back from your phone: handled on the web."}
	if c := e.Push.Cleared; c.Via != want.Via || c.Words != want.Words || c.At == 0 || e.Push.State != inbox.PushPushed {
		t.Fatalf("the log's: %+v", e.Push)
	}
	got := r.rowTrail("alice", id)
	if got == nil || got.Cleared == nil || got.Cleared.Via != inbox.ViaWeb || got.Cleared.Words != want.Words || got.State != inbox.PushPushed {
		t.Fatalf("the row's: %+v", got)
	}
	if row, _ := r.ib.Get("alice", id); row.State != inbox.Read {
		t.Fatalf("the row: %+v", row)
	}
}

// The person's log and the registrations' counters ride the push state's
// writes: none per notification — written with the state, or once 30 s
// after they changed (the clock is the test's).
func TestTrailStateWriteRate(t *testing.T) {
	r := newRig(t, nil)
	ft := &fakeTimers{}
	r.s.st.mu.Lock()
	r.s.st.after = ft.after
	r.s.st.mu.Unlock()
	w := watchTrails(r)
	r.register(alice, "phone", "h-rate-001")
	r.notifyAlice(nil)
	w.settled("the first", "alice")
	ft.advance(stateEvery) // the first delivery binds the handle (a write of its own), the log's write
	r.s.st.mu.Lock()
	base := r.s.st.saves
	r.s.st.mu.Unlock()
	saves := func() int {
		r.s.st.mu.Lock()
		defer r.s.st.mu.Unlock()
		return r.s.st.saves - base
	}
	for i := range 10 {
		r.notifyAlice(map[string]any{"collapseId": "c" + string(rune('a'+i))})
	}
	w.until("ten more", "alice", func(l []logEntry) bool {
		done := 0
		for _, e := range l {
			if e.Push.State == inbox.PushPushed {
				done++
			}
		}
		return done == 11
	})
	if n := saves(); n != 0 {
		t.Fatalf("%d writes for ten notifications", n)
	}
	ft.advance(stateEvery - time.Second)
	if n := saves(); n != 0 {
		t.Fatalf("written before 30 s: %d", n)
	}
	ft.advance(time.Second)
	if n := saves(); n != 1 {
		t.Fatalf("after 30 s: %d writes, want 1", n)
	}
	ft.advance(stateEvery)
	if n := saves(); n != 1 {
		t.Fatalf("nothing changed, yet %d writes", n)
	}
	// what was written is the log and the counters
	var st fileState
	b, _ := os.ReadFile(r.s.st.path)
	if err := json.Unmarshal(b, &st); err != nil || len(st.Log["alice"]) != 11 || st.Devices[0].Sent != 11 || st.Devices[0].LastResult != resultOK {
		t.Fatalf("the state: %d entries, %+v (%v)", len(st.Log["alice"]), st.Devices, err)
	}
}

// A push state written before D391 (no log, no counters) loads, and is
// written back with them; a person who goes takes their log along.
func TestTrailOldStateFile(t *testing.T) {
	dir := t.TempDir()
	key := newDeviceKey(t)
	old := `{"version":1,"workspace":"ws-old-1","devices":[{"user":"alice","deviceId":"phone","handle":"h-old-0001","publicKey":"` + key +
		`","created":1700000000,"updated":1700000000}],"prefs":{}}`
	if err := os.WriteFile(filepath.Join(dir, "push.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(o *Options) { o.Dir = dir })
	if r.s.Workspace() != "ws-old-1" {
		t.Fatalf("workspace: %s", r.s.Workspace())
	}
	r.mux.HandleFunc("GET /push/status", r.s.APIStatus)
	code, out, _ := r.call(alice, "GET", "/push/status", nil)
	if code != 200 || len(out["devices"].([]any)) != 1 || len(out["log"].([]any)) != 0 {
		t.Fatalf("status: %d %v", code, out)
	}
	w := watchTrails(r)
	r.notifyAlice(nil)
	w.settled("a push", "alice")
	r.s.Close()
	var st fileState
	b, _ := os.ReadFile(filepath.Join(dir, "push.json"))
	if err := json.Unmarshal(b, &st); err != nil || len(st.Log["alice"]) != 1 || st.Devices[0].Sent != 1 || st.Devices[0].LastTry == 0 {
		t.Fatalf("written back: %+v %v", st, err)
	}
	// an older xbind reads it: every field it knows is where it was
	var older struct {
		Version   int    `json:"version"`
		Workspace string `json:"workspace"`
		Devices   []struct {
			User, DeviceID, Handle, PublicKey string
		} `json:"devices"`
	}
	if err := json.Unmarshal(b, &older); err != nil || older.Workspace != "ws-old-1" || len(older.Devices) != 1 || older.Devices[0].Handle != "h-old-0001" {
		t.Fatalf("as an older xbind reads it: %+v %v", older, err)
	}
	// a deleted account's log goes with it
	r2 := newRig(t, func(o *Options) { o.Dir = dir })
	r2.s.ForgetUser("alice")
	if l := r2.s.st.logOf("alice", maxLog); len(l) != 0 {
		t.Fatalf("a deleted account's log: %+v", l)
	}
}

func newDeviceKey(t *testing.T) string {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return b64.EncodeToString(k.PublicKey().Bytes())
}

// A notify_user its session's own budget made quiet is held back by a
// budget, not a quiet the agent chose: its trail says budget.
func TestTrailDoorBudget(t *testing.T) {
	r := newDoorRig(t)
	ses := session(sesA, "apps/cal", aliceShell)
	for range DoorBudgets.PerTenMinutes {
		r.say(ses, map[string]any{"title": "x"})
	}
	if res := r.say(ses, map[string]any{"title": "one too many"}); !strings.HasPrefix(res.Text, "Kept in alice's inbox as quiet") {
		t.Fatalf("past the door's budget: %q", res.Text)
	}
	r.say(ses, map[string]any{"title": "an fyi", "level": "quiet"})
	l := r.s.st.logOf("alice", 2)
	if len(l) != 2 || l[0].Push.Why != inbox.WhyNoDevice || l[1].Push.Why != inbox.WhyBudget {
		t.Fatalf("the trails: %+v", l)
	}
	if got := r.rowTrail("alice", l[1].Row); got == nil || got.Why != inbox.WhyBudget {
		t.Fatalf("the row's: %+v", got)
	}
}
