//go:build integration

package test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// covers D384–D386 end to end: a real backend (examples/calendar) called by
// a person and by another tile through its interface binding
// (examples/email's uses), then its history and peers read back.
func TestTileRuntimeHistoryAndPeers(t *testing.T) {
	for _, ex := range []string{"calendar", "email"} {
		installExample(t, ex)
	}
	today := time.Now().Format("2006-01-02")
	if !waitFor(func() bool {
		c, _ := req(t, "POST", "/api/apps/calendar/events", fmt.Sprintf(`{"day":%q,"time":"10:00","title":"hist"}`, today))
		return c == 200
	}, 120*time.Second) {
		t.Fatal("calendar backend never came up")
	}
	_, _ = req(t, "POST", "/api/xbin/grants", `{"from":"apps/email","target":"apps/calendar","role":"reader"}`) // approved already when another test ran first
	if !waitFor(func() bool {
		c, body := get(t, "/api/apps/email/today")
		return c == 200 && strings.Contains(body, "hist")
	}, 120*time.Second) {
		c, body := get(t, "/api/apps/email/today")
		t.Fatalf("email's call through its binding: %d %s", c, body)
	}

	c, body := get(t, "/api/xbin/tiles/runtime?tile=apps/calendar&range=1h")
	if c != 200 {
		t.Fatalf("history: %d %s", c, body)
	}
	var h struct {
		Step, T0, Now int64
		N             int
		Series        map[string][]*float64
		Marks         []struct{ Kind, Cause, By string }
		State         struct{ Running bool }
	}
	if err := json.Unmarshal([]byte(body), &h); err != nil {
		t.Fatal(err)
	}
	var reqs float64
	for _, v := range h.Series["req"] {
		if v != nil {
			reqs += *v
		}
	}
	started := false
	for _, m := range h.Marks {
		started = started || (m.Kind == "wake" || m.Kind == "start") && m.Cause != ""
	}
	if h.Step != 10 || h.N != 360 || reqs < 2 || !started || !h.State.Running {
		t.Fatalf("history: step %d n %d requests %v marks %+v running %v\n%s", h.Step, h.N, reqs, h.Marks, h.State.Running, firstN(body, 2000))
	}

	c, peers := get(t, "/api/xbin/tiles/runtime/peers?tile=apps/calendar&range=1h")
	if c != 200 {
		t.Fatalf("peers: %d %s", c, peers)
	}
	var p struct {
		In []struct {
			Peer, Kind string
			Req        int64
		}
	}
	if err := json.Unmarshal([]byte(peers), &p); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range p.In {
		got[r.Peer] = r.Req
	}
	if got["people"] < 1 || got["apps/email"] < 1 {
		t.Fatalf("calendar's callers: %v\n%s", got, peers)
	}
	if c, out := get(t, "/api/xbin/tiles/runtime/peers?tile=apps/email&range=1h"); c != 200 || !strings.Contains(out, `"peer":"apps/calendar"`) {
		t.Fatalf("email's out list: %d %s", c, out)
	}
	if c, _ := get(t, "/api/xbin/tiles/runtime?tile=apps/calendar&range=7d"); c != 400 {
		t.Fatalf("a bad range: %d", c)
	}
	if dir := os.Getenv("XBIN_KEEP_EVIDENCE"); dir != "" { // what the routes answered, for the record
		_ = os.WriteFile(filepath.Join(dir, "tiles-runtime.json"), []byte(body), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "tiles-runtime-peers.json"), []byte(peers), 0o644)
	}
}
