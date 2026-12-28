package push

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// scriptRelay is a relay whose POST /v1/push answers per handle, as
// scripted; a handle with no script is delivered. reached hears of each
// post's handle as it arrives.
type scriptRelay struct {
	srv     *httptest.Server
	mu      sync.Mutex
	by      map[string]func(w http.ResponseWriter)
	reached chan string
}

func newScriptRelay(t *testing.T) *scriptRelay {
	f := &scriptRelay{by: map[string]func(http.ResponseWriter){}, reached: make(chan string, 64)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/workspace", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"workspaceId":"w1"}`))
	})
	mux.HandleFunc("POST /v1/push", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Handle string `json:"handle"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.reached <- p.Handle
		f.mu.Lock()
		fn := f.by[p.Handle]
		f.mu.Unlock()
		if fn == nil {
			_, _ = w.Write([]byte(`{"ok":true,"apnsId":"11111111-2222-3333-4444-555555555555"}`))
			return
		}
		fn(w)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func answerWith(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func (r *rig) statusRoutes() {
	r.mux.HandleFunc("GET /push/status", r.s.APIStatus)
}

// POST /push/test waits for each registration's answer, all together and
// at most its bound, and says each: delivered, Apple's refusal with its
// reason, a handle the relay doesn't know, a phone gone, retries spent on a
// relay that is down — and the one that hasn't answered when the bound ran
// out (the bound is the test's: it ends once the others answered).
func TestPushTestAnswersPerDevice(t *testing.T) {
	sr := newScriptRelay(t)
	release := make(chan struct{})
	sr.by["h-apple-01"] = answerWith(400, `{"error":"APNs refused the notification: TopicDisallowed","code":"apns_refused","reason":"TopicDisallowed","apnsStatus":400}`)
	sr.by["h-unknown1"] = answerWith(404, `{"error":"unknown handle","code":"handle_unknown"}`)
	sr.by["h-gone-001"] = answerWith(410, `{"error":"handle gone (Unregistered)","code":"handle_gone"}`)
	sr.by["h-down-001"] = answerWith(503, `{"error":"this relay has no APNs key configured","code":"no_apns"}`)
	sr.by["h-slow-001"] = func(w http.ResponseWriter) { <-release; _, _ = w.Write([]byte(`{"ok":true}`)) }
	r := newRig(t, func(o *Options) { o.RelayURL = sr.srv.URL })
	t.Cleanup(func() { close(release) }) // before the rig closes (cleanups run last first)
	r.statusRoutes()
	bound := make(chan time.Time)
	r.s.testWait = func() <-chan time.Time { return bound }
	w := watchTrails(r)
	for _, d := range [][2]string{{"ok", "h-ok-00001"}, {"apple", "h-apple-01"}, {"unknown", "h-unknown1"}, {"gone", "h-gone-001"},
		{"down", "h-down-001"}, {"slow", "h-slow-001"}} {
		r.register(alice, d[0], d[1], "agent") // kinds don't filter a test
	}

	type answer struct {
		code int
		body []byte
	}
	got := make(chan answer, 1)
	go func() {
		req := httptest.NewRequest("POST", "/push/test", nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), alice))
		rec := httptest.NewRecorder()
		r.mux.ServeHTTP(rec, req)
		got <- answer{rec.Code, rec.Body.Bytes()}
	}()
	// the slow one is reached, and the five others have answered: the bound ends
	for h := range sr.reached {
		if h == "h-slow-001" {
			break
		}
	}
	w.until("five answers", "alice", func(l []logEntry) bool { return len(l) == 1 && len(l[0].Devices) == 5 })
	close(bound)
	a := <-got
	t.Logf("POST /push/test → %d %s", a.code, a.body)
	var out struct {
		Devices int          `json:"devices"`
		Results []testResult `json:"results"`
		Words   string       `json:"words"`
	}
	if err := json.Unmarshal(a.body, &out); err != nil || a.code != 202 || out.Devices != 6 || out.Words != "Sent to 1 phone." {
		t.Fatalf("the answer: %d %s", a.code, a.body)
	}
	want := []testResult{
		{"ok", resultOK, "Sent to this phone."},
		{"apple", inbox.WhyApple, "Not delivered: Apple refused it (TopicDisallowed)."},
		{"unknown", inbox.WhyStale, "Not sent to a phone: your phone has to register again (it does when the app next opens)."},
		{"gone", inbox.WhyGone, "Not delivered: your phone no longer accepts notifications from this app."},
		{"down", inbox.WhyRelay, "Not delivered: the notification relay refused it (no_apns)."},
		{"slow", inbox.PushPending, "No answer yet: it may still arrive."},
	}
	if !slices.Equal(out.Results, want) {
		t.Fatalf("results:\n%+v\nwant\n%+v", out.Results, want)
	}

	// each registration keeps its last result; the gone one went
	code, st, _ := r.call(alice, "GET", "/push/status", nil)
	if code != 200 {
		t.Fatal(code)
	}
	byID := map[string]map[string]any{}
	for _, d := range st["devices"].([]any) {
		m := d.(map[string]any)
		byID[m["deviceId"].(string)] = m
	}
	if _, ok := byID["gone"]; ok || len(byID) != 5 {
		t.Fatalf("registrations: %v", byID)
	}
	if d := byID["apple"]; d["lastResult"] != inbox.WhyApple || d["lastWords"] != want[1].Words || d["failed"] != float64(1) || d["lastTry"] == nil {
		t.Fatalf("the refused one: %v", d)
	}
	if d := byID["ok"]; d["lastResult"] != resultOK || d["sent"] != float64(1) {
		t.Fatalf("the delivered one: %v", d)
	}
	if d := byID["unknown"]; d["needsNewHandle"] != true || d["lastResult"] != inbox.WhyStale {
		t.Fatalf("the unknown handle: %v", d)
	}
	// the admin sees the failures: who, which device, the code, the words — nothing else
	r.relayFailuresAsAdmin(t, []string{inbox.WhyApple, inbox.WhyStale, inbox.WhyGone, inbox.WhyRelay})
}

// relayFailuresAsAdmin checks GET /push/config's errors hold codes and
// nothing of a notification.
func (r *rig) relayFailuresAsAdmin(t *testing.T, codes []string) {
	t.Helper()
	code, cfg, _ := r.call(owner, "GET", "/push/config", nil)
	if code != 200 {
		t.Fatal(code)
	}
	b, _ := json.Marshal(map[string]any{"errors": cfg["errors"], "stats": cfg["stats"]})
	t.Logf("GET /push/config → errors, stats: %s", b)
	if cfg["stats"].(map[string]any)["since"] == nil {
		t.Fatalf("stats.since: %v", cfg["stats"])
	}
	var seen []string
	for _, e := range cfg["errors"].([]any) {
		m := e.(map[string]any)
		keys := slices.Sorted(maps.Keys(m))
		if !slices.Equal(keys, []string{"at", "code", "deviceId", "user", "words"}) || m["user"] != "alice" {
			t.Fatalf("an error carries %v: %v", keys, m)
		}
		seen = append(seen, m["code"].(string))
	}
	for _, c := range codes {
		if !slices.Contains(seen, c) {
			t.Fatalf("errors %v lack %s", seen, c)
		}
	}
}

// POST /push/test's refusals keep 409 and say which with a code.
func TestPushTestRefusalCodes(t *testing.T) {
	off := newRig(t, func(o *Options) { o.RelayKey = "" })
	if code, out, _ := off.call(alice, "POST", "/push/test", nil); code != 409 || out["code"] != "off" || out["error"] == nil {
		t.Fatalf("push off: %d %v", code, out)
	}
	r := newRig(t, nil)
	if code, out, _ := r.call(alice, "POST", "/push/test", nil); code != 409 || out["code"] != "no-device" {
		t.Fatalf("no device: %d %v", code, out)
	}
	r.register(alice, "phone", "h-stale-02")
	r.relay.set(func() { r.relay.unknown["h-stale-02"] = true })
	if code, out, _ := r.call(alice, "POST", "/push/test", nil); code != 202 || out["results"].([]any)[0].(map[string]any)["result"] != inbox.WhyStale {
		t.Fatalf("the first test learns the handle is unknown: %d %v", code, out)
	}
	code, out, _ := r.call(alice, "POST", "/push/test", nil)
	t.Logf("POST /push/test (stale) → %d %v", code, out)
	if code != 409 || out["code"] != "stale" {
		t.Fatalf("every registration stale: %d %v", code, out)
	}
}

// GET /push/status and POST /push/test are the person's own, in their own
// session: never a tile's credential (instance, frame, terminal), an admin
// viewing as someone, a preview or a person's workspace agent; and a
// person reads only their own registrations and log — an admin too.
func TestPushStatusIsThePersonsOwn(t *testing.T) {
	r := newInboxRig(t, nil)
	r.statusRoutes()
	w := watchTrails(r.rig)
	r.register(alice, "alice-phone", "h-alice-01")
	r.register(bob, "bob-phone", "h-bob-0001")
	r.notifyAlice(nil)
	w.settled("alice's", "alice")
	if code, out, _ := r.call(other, "POST", "/notify", map[string]any{"user": "bob", "title": "for bob"}); code != 202 {
		t.Fatalf("bob's: %d %v", code, out)
	}
	w.settled("bob's", "bob")

	for name, p := range map[string]auth.Principal{
		"a tile's backend":          cal,
		"a tile's frame for alice":  {Component: "apps/cal", UserID: "alice", Via: "frame"},
		"alice's terminal":          aliceShell,
		"an admin viewing as alice": {UserID: "alice", Via: "session", Impersonator: "owner"},
		"alice's workspace agent":   {UserID: "alice", Via: "delegate", Agent: "xbin/agent"},
	} {
		for _, rt := range [][2]string{{"GET", "/push/status"}, {"POST", "/push/test"}} {
			if code, out, _ := r.call(p, rt[0], rt[1], nil); code != 403 {
				t.Errorf("%s: %s %s → %d %v", name, rt[0], rt[1], code, out)
			}
		}
	}

	code, out, _ := r.call(alice, "GET", "/push/status", nil)
	b, _ := json.Marshal(out)
	t.Logf("GET /push/status → %d %s", code, b)
	if code != 200 || out["enabled"] != true || out["why"] != "" || out["words"] != "Phone notifications are on for this workspace." || out["admin"] != false {
		t.Fatalf("alice's status: %d %v", code, out)
	}
	if s := string(b); strings.Contains(s, "bob") || !strings.Contains(s, "alice-phone") || strings.Contains(s, "Standup") || strings.Contains(s, "in 5 min") {
		t.Fatalf("alice reads someone else's, or a notification's text: %s", s)
	}
	if l := out["log"].([]any); len(l) != 1 || l[0].(map[string]any)["source"] != "apps/cal" {
		t.Fatalf("alice's log: %v", l)
	}
	_, out, _ = r.call(bob, "GET", "/push/status", nil)
	if b, _ := json.Marshal(out); strings.Contains(string(b), "alice") || len(out["log"].([]any)) != 1 {
		t.Fatalf("bob reads alice's: %s", b)
	}
	// an admin's own status is the admin's: not anyone else's
	_, out, _ = r.call(owner, "GET", "/push/status", nil)
	if len(out["devices"].([]any)) != 0 || len(out["log"].([]any)) != 0 || out["admin"] != false || out["why"] != "no-device" {
		t.Fatalf("the owner's: %v", out)
	}
	// alice's rows carry her trail; bob's rows are not hers to list
	rows := r.rows("alice", inbox.ViewInbox)
	if len(rows) != 1 || rows[0].Push == nil {
		t.Fatalf("alice's rows: %+v", rows)
	}
}

// The status of a workspace with push off, for an admin: why off, and
// that they may turn it on.
func TestPushStatusOff(t *testing.T) {
	r := newRig(t, func(o *Options) { o.RelayKey = "" })
	r.statusRoutes()
	code, out, _ := r.call(owner, "GET", "/push/status", nil)
	if code != 200 || out["enabled"] != false || out["why"] != "off" || out["words"] != "Phone notifications are off for this workspace." || out["admin"] != true {
		t.Fatalf("off: %d %v", code, out)
	}
}

// A sender learns nothing new: POST /notify answers the same whether push
// is on, the person has a phone, or it was delivered; the door's answer to
// an agent session says the same too.
func TestNotifyAnswerRevealsNothing(t *testing.T) {
	answers := map[string]map[string]any{}
	door := map[string]string{}
	for _, c := range []struct {
		name string
		mod  func(*Options)
		dev  bool
		fail bool
	}{
		{name: "push off", mod: func(o *Options) { o.RelayKey = "" }},
		{name: "no phone"},
		{name: "delivered", dev: true},
		{name: "refused", dev: true, fail: true},
	} {
		r := newDoorRig(t)
		if c.mod != nil {
			r2 := newInboxRig(t, c.mod)
			r.inboxRig = r2
			serve := func(w http.ResponseWriter, req *http.Request, p auth.Principal) {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
				req.URL.Path = strings.TrimPrefix(req.URL.Path, "/api/xbin")
				r2.mux.ServeHTTP(w, req)
			}
			r.tool = DoorTool(func() *Service { return r2.s }, func() Serve { return serve })
		}
		wt := watchTrails(r.rig)
		if c.dev {
			r.register(alice, "phone", "h-reveal-1")
		}
		if c.fail {
			r.relay.answer(fakeAnswer{400, `{"code":"apns_refused","reason":"BadTopic"}`}, fakeAnswer{400, `{"code":"apns_refused","reason":"BadTopic"}`})
		}
		code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "t"})
		if code != 202 {
			t.Fatalf("%s: %d", c.name, code)
		}
		delete(out, "id")
		answers[c.name] = out
		res := r.say(session(sesA, "apps/cal", aliceShell), map[string]any{"title": "t"})
		st := res.Structured.(map[string]any)
		delete(st, "ref")
		b, _ := json.Marshal(st)
		door[c.name] = res.Text + " " + string(b)
		wt.until("both settled", "alice", func(l []logEntry) bool {
			return len(l) == 2 && l[0].Push.State != inbox.PushPending && l[1].Push.State != inbox.PushPending
		})
	}
	for name, a := range answers {
		if !maps.Equal(a, answers["push off"]) {
			t.Errorf("POST /notify answers differently with %s: %v vs %v", name, a, answers["push off"])
		}
		if door[name] != door["push off"] {
			t.Errorf("notify_user answers differently with %s: %q vs %q", name, door[name], door["push off"])
		}
	}
	if !strings.HasPrefix(door["delivered"], "Listed in alice's notifications as normal.") {
		t.Fatalf("the door's: %q", door["delivered"])
	}
}

// lockedLog is a log sink the sender's goroutines write to.
type lockedLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// The trail is content-free: a marker in a notification's title and body
// is nowhere in the push state written to disk nor in xbind's log, at
// Debug, while every none and failed is logged once with its code, person
// and source.
func TestTrailHoldsNoContent(t *testing.T) {
	logs := &lockedLog{}
	r := newInboxRig(t, func(o *Options) {
		o.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	r.statusRoutes()
	w := watchTrails(r.rig)
	const title, body = "MARKER-T1TLE-7q", "MARKER-B0DY-7q"
	r.register(alice, "phone", "h-content1")
	r.relay.answer(fakeAnswer{200, `{"ok":true}`}, fakeAnswer{400, `{"code":"apns_refused","reason":"BadTopic"}`})
	for _, extra := range []map[string]any{{"collapseId": "a"}, {"collapseId": "b"}, {"collapseId": "c", "level": "quiet"}} {
		if extra["level"] != nil { // (who wants no quiet ones on a phone)
			_ = r.ib.SetPrefs("alice", inbox.Prefs{PhoneQuiet: inbox.PhoneNone})
		}
		extra["title"], extra["body"] = title, body
		r.notifyAlice(extra)
	}
	w.until("three", "alice", func(l []logEntry) bool {
		return len(l) == 3 && l[0].Push.State != inbox.PushPending && l[1].Push.State != inbox.PushPending && l[2].Push.State != inbox.PushPending
	})
	_, st, _ := r.call(alice, "GET", "/push/status", nil)
	r.s.Close()
	disk, err := os.ReadFile(r.s.st.path)
	if err != nil {
		t.Fatal(err)
	}
	status, _ := json.Marshal(st)
	for what, s := range map[string]string{"push.json": string(disk), "the log": logs.String(), "GET /push/status": string(status)} {
		if strings.Contains(s, "MARKER") {
			t.Errorf("%s carries a notification's text:\n%s", what, s)
		}
	}
	if !strings.Contains(string(disk), `"log"`) {
		t.Fatal("the log was not written")
	}
	got := logs.String()
	for _, want := range []string{"code=quiet user=alice source=apps/cal", "code=apple user=alice source=apps/cal"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("the Debug line %q, %d times:\n%s", want, strings.Count(got, want), got)
		}
	}
}
