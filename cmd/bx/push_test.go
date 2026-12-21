package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// pushFixture reads one of the routes' answers in the contract's shapes
// (hack/fixtures/push-diag/, which the web's tests read too).
func pushFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "hack", "fixtures", "push-diag", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func capturePushOut(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	ferr := fn()
	os.Stdout = old
	_ = w.Close()
	return <-done, ferr
}

// pushServer answers the push routes from the fixtures a scenario names:
// status, config ("" none: 403), test (a fixture, with its status) — and
// records every request.
type pushScenario struct {
	status, config, test string
	testCode             int
	put                  int // PUT/DELETE /push/config's answer status (0: 200/204)
	putBody              string
	whoAdmin             bool // GET /whoami's admin
}

func pushServer(t *testing.T, sc *pushScenario) (*[]string, func()) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(b)))
		w.Header().Set("Content-Type", "application/json")
		send := func(code int, body []byte) { w.WriteHeader(code); _, _ = w.Write(body) }
		switch {
		case r.URL.Path == "/api/xbin/push/status" && sc.status == "":
			http.NotFound(w, r) // an xbind from before the diagnostics
		case r.URL.Path == "/api/xbin/push/status":
			send(200, pushFixture(t, sc.status))
		case r.URL.Path == "/api/xbin/push/config" && r.Method == "GET":
			if sc.config == "" {
				send(403, []byte(`{"error":"admin only"}`))
				return
			}
			send(200, pushFixture(t, sc.config))
		case r.URL.Path == "/api/xbin/push/config" && sc.put != 0:
			send(sc.put, []byte(sc.putBody))
		case r.URL.Path == "/api/xbin/push/config" && r.Method == "PUT":
			send(200, pushFixture(t, "config-admin"))
		case r.URL.Path == "/api/xbin/push/config" && r.Method == "DELETE":
			w.WriteHeader(204)
		case r.URL.Path == "/api/xbin/push/test":
			send(sc.testCode, pushFixture(t, sc.test))
		case r.URL.Path == "/api/xbin/devices":
			send(200, pushFixture(t, "devices"))
		case r.URL.Path == "/api/xbin/whoami":
			b, _ := json.Marshal(map[string]any{"user": "ada", "admin": sc.whoAdmin})
			send(200, b)
		default:
			send(404, []byte(`{"error":"no such route"}`))
		}
	}))
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	t.Setenv("XBIN_COMPONENT", "")
	old := pushTZ
	pushTZ = time.UTC
	return &got, func() { srv.Close(); pushTZ = old }
}

// bx push status: xbind's sentence, the person's phones by name with their
// last results, and for an admin the relay, the key's check, the counts
// and the last errors; a person who isn't one is never asked for the
// config. --json is both answers as xbind sent them.
func TestBxPushStatus(t *testing.T) {
	sc := &pushScenario{status: "status-admin", config: "config-admin"}
	got, stop := pushServer(t, sc)
	defer stop()
	out, err := capturePushOut(t, func() error { return cmdPush(nil) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Phone notifications are on for this workspace.\n",
		"relay: https://notif-fwd.xbin.dev\n",
		"key: checked 2026-12-21 04:00\n",
		"counts: 128 sent, 6 failed, 2 held back, 4 retried since 2026-12-20 10:00\n",
		"phones in the workspace: 5 registered, 1 needing a new handle\n",
		"Ada's iPhone", "Ada's iPad", "web-4c1e0b9a",
		"Not delivered: Apple refused it (BadDeviceToken).",
		"[needs a new handle]",
		"agent, tile.question, inbox",
		"last errors:", "dev1", "d_5e1f", "Not delivered: your phone no longer accepts notifications from this app.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("bx push status: no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "·") {
		t.Errorf("a middle dot in\n%s", out)
	}
	if want := []string{"GET /api/xbin/push/status", "GET /api/xbin/push/config", "GET /api/xbin/devices"}; !reflect.DeepEqual(*got, want) {
		t.Errorf("requests: %q, want %q", *got, want)
	}

	// a person who isn't an admin: their phones, no relay, no errors, no config asked for
	*sc = pushScenario{status: "status-person"}
	*got = nil
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"status"}) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "relay:") || strings.Contains(out, "last errors") || !strings.Contains(out, "d_5e1f") {
		t.Errorf("a person's status:\n%s", out)
	}
	for _, r := range *got {
		if strings.Contains(r, "/push/config") {
			t.Errorf("a person's status asked for the config: %q", *got)
		}
	}
	if !reflect.DeepEqual((*got)[:2], []string{"GET /api/xbin/push/status", "GET /api/xbin/whoami"}) {
		t.Errorf("a person's status: %q", *got)
	}

	// push off, the relay the admin's on would use; the environment's relay said so
	*sc = pushScenario{status: "status-off", config: "config-off"}
	out, _ = capturePushOut(t, func() error { return cmdPush(nil) })
	if !strings.Contains(out, "Phone notifications are off for this workspace.\n") || !strings.Contains(out, "relay: https://notif-fwd.xbin.dev (what bx push on uses)") {
		t.Errorf("push off:\n%s", out)
	}
	// xbind's status says admin: false there; an admin (GET /whoami) still reads the config
	*sc = pushScenario{status: "status-env", config: "config-env", whoAdmin: true}
	out, _ = capturePushOut(t, func() error { return cmdPush(nil) })
	if !strings.Contains(out, "relay: https://relay.example.com (set by the environment: XBIN_PUSH_RELAY, XBIN_PUSH_RELAY_KEY)") ||
		!strings.Contains(out, "key: the relay no longer knows this workspace's key: set a new XBIN_PUSH_RELAY_KEY (checked 2026-12-21 09:30)") {
		t.Errorf("the environment's relay:\n%s", out)
	}

	// --json: both answers as xbind sent them
	*sc = pushScenario{status: "status-admin", config: "config-admin"}
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"status", "--json"}) })
	var j map[string]json.RawMessage
	if err != nil || json.Unmarshal([]byte(out), &j) != nil || len(j["status"]) == 0 || len(j["config"]) == 0 {
		t.Fatalf("--json: %v %q", err, out)
	}

	// an xbind from before the diagnostics
	*sc = pushScenario{}
	if _, err := capturePushOut(t, func() error { return cmdPush(nil) }); err == nil || err.Error() != noPushStatusMsg {
		t.Errorf("an older xbind: %v", err)
	}
}

// bx push on / off: the admin's PUT {} and DELETE, then xbind's sentence;
// a refusal (the environment sets the relay: 409) is xbind's words, exit 1.
func TestBxPushOnOff(t *testing.T) {
	sc := &pushScenario{status: "status-admin", config: "config-admin"}
	got, stop := pushServer(t, sc)
	defer stop()
	out, err := capturePushOut(t, func() error { return cmdPush([]string{"on"}) })
	if err != nil || out != "Phone notifications are on for this workspace.\n" {
		t.Fatalf("on: %v %q", err, out)
	}
	sc.status = "status-off"
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"off"}) })
	if err != nil || out != "Phone notifications are off for this workspace.\n" {
		t.Fatalf("off: %v %q", err, out)
	}
	if want := []string{"PUT /api/xbin/push/config {}", "GET /api/xbin/push/status", "DELETE /api/xbin/push/config", "GET /api/xbin/push/status"}; !reflect.DeepEqual(*got, want) {
		t.Errorf("requests: %q, want %q", *got, want)
	}
	sc.put, sc.putBody = 409, `{"error":"the relay is configured by the environment (XBIN_PUSH_RELAY, XBIN_PUSH_RELAY_KEY)"}`
	_, err = capturePushOut(t, func() error { return cmdPush([]string{"off"}) })
	if err == nil || !strings.HasPrefix(err.Error(), "the relay is configured by the environment (XBIN_PUSH_RELAY, XBIN_PUSH_RELAY_KEY) (409 Conflict)") {
		t.Errorf("the environment's refusal: %v", err)
	}
	sc.put, sc.putBody = 502, `{"error":"registering with the relay: dial tcp: connection refused"}`
	if _, err = capturePushOut(t, func() error { return cmdPush([]string{"on"}) }); err == nil || !strings.Contains(err.Error(), "registering with the relay") {
		t.Errorf("an unreachable relay: %v", err)
	}
}

// bx push test: each phone's answer in xbind's words, exit 1 when no phone
// accepted it; a refusal (409) is its words.
func TestBxPushTest(t *testing.T) {
	sc := &pushScenario{status: "status-admin", test: "test-202", testCode: 202}
	got, stop := pushServer(t, sc)
	defer stop()
	out, err := capturePushOut(t, func() error { return cmdPush([]string{"test"}) })
	if err != nil {
		t.Fatalf("one phone accepted it: %v", err)
	}
	for _, want := range []string{"Sent to 1 phone.\n", "Ada's iPhone  Sent to this phone.", "Ada's iPad    Not delivered: Apple refused it (BadDeviceToken)."} {
		if !strings.Contains(out, want) {
			t.Errorf("test: no %q in\n%s", want, out)
		}
	}
	if (*got)[0] != "POST /api/xbin/push/test {}" {
		t.Errorf("requests: %q", *got)
	}
	sc.test = "test-202-none"
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"test"}) })
	if err == nil || !strings.Contains(out, "Not delivered: Apple refused it (BadDeviceToken).\n") {
		t.Errorf("none accepted it: %v\n%s", err, out)
	}
	// refused: xbind's status sentence when its why is the refusal's code, else the refusal's error
	sc.test, sc.testCode, sc.status = "test-409", 409, "status-off"
	_, err = capturePushOut(t, func() error { return cmdPush([]string{"test"}) })
	if err == nil || err.Error() != "Phone notifications are off for this workspace. (409 Conflict)" {
		t.Errorf("refused, push off: %v", err)
	}
	sc.status = "status-admin"
	_, err = capturePushOut(t, func() error { return cmdPush([]string{"test"}) })
	if err == nil || !strings.HasPrefix(err.Error(), "push is off on this workspace (an admin turns it on: PUT /api/xbin/push/config) (409 Conflict)") {
		t.Errorf("refused, the status moved on: %v", err)
	}
	sc.test, sc.testCode = "test-202-pending", 202
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"test"}) })
	if err != nil || !strings.Contains(out, "No answer yet: it may still arrive.") {
		t.Errorf("a phone with no answer yet: %v\n%s", err, out)
	}
	sc.test, sc.testCode = "test-202", 202
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"test", "--json"}) })
	if err != nil || strings.TrimSpace(out) != strings.TrimSpace(string(pushFixture(t, "test-202"))) {
		t.Errorf("--json: %v %q", err, out)
	}
}

// bx push log: when, from, what happened — an alert taken back and a
// phone a send missed on lines of their own; --json the log as xbind keeps it.
func TestBxPushLog(t *testing.T) {
	sc := &pushScenario{status: "status-admin"}
	_, stop := pushServer(t, sc)
	defer stop()
	out, err := capturePushOut(t, func() error { return cmdPush([]string{"log"}) })
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{
		"WHEN              FROM                  WHAT HAPPENED",
		"2026-12-21 09:55  xbin                  Sent to 1 phone.",
		"                                        Ada's iPad: Not delivered: Apple refused it (BadDeviceToken).",
		"2026-12-21 09:30  apps/leads            Sent to 1 phone.",
		"                                        Taken back from your phone: read on the web.",
		"2026-12-21 09:00  your workspace agent  On its way to your phone.",
		"2026-12-21 08:00  apps/crawler          Not sent to a phone: you muted this tile.",
	}
	if len(lines) < len(want) || !reflect.DeepEqual(lines[:len(want)], want) {
		t.Errorf("bx push log:\n%s\nwant it to start\n%s", out, strings.Join(want, "\n"))
	}
	out, err = capturePushOut(t, func() error { return cmdPush([]string{"log", "--json"}) })
	var log []map[string]any
	if err != nil || json.Unmarshal([]byte(out), &log) != nil || len(log) != 7 || log[0]["id"] != "pl_0108" {
		t.Errorf("--json: %v %q", err, out)
	}
	sc.status = "status-person-none"
	if out, _ = capturePushOut(t, func() error { return cmdPush([]string{"log"}) }); out != "nothing was sent to you yet\n" {
		t.Errorf("an empty log: %q", out)
	}
	if out, _ = capturePushOut(t, func() error { return cmdPush([]string{"log", "--json"}) }); strings.TrimSpace(out) != "[]" {
		t.Errorf("an empty log's --json: %q", out)
	}
}

// what bx push refuses before asking xbind anything
func TestBxPushUsage(t *testing.T) {
	got, stop := pushServer(t, &pushScenario{status: "status-admin"})
	defer stop()
	for _, args := range [][]string{{"nope"}, {"status", "extra"}, {"--verbose"}, {"on", "--json"}} {
		if err := cmdPush(args); err == nil {
			t.Errorf("bx push %q: no error", args)
		}
	}
	if len(*got) != 0 {
		t.Errorf("a usage error asked xbind: %q", *got)
	}
	if !strings.Contains(pushUsage, "bx push test") || !strings.Contains(pushUsage, "bx push log") {
		t.Errorf("usage: %s", pushUsage)
	}
}
