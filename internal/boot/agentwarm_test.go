package boot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// TestWhoseAgentStartsAhead: a person's workspace agent is asked for ahead
// the moment they are given one by name, when agents are turned on, and
// whenever they read whether they have one — and never for somebody without
// one, who paused theirs, or whose agent can't run. Of those with one it
// starts for who was given it by name or has used it: a workspace that
// gives everyone one makes nothing for the rest.
func TestWhoseAgentStartsAhead(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	quiet(t)
	ws := probeWorkspace(t)
	d := startSealed(t, ws, releaseTable(t), production(filepath.Join(t.TempDir(), "no-sealed-bin")))
	var mu sync.Mutex
	var asked []string
	held := ""
	d.st.Server.AgentHeld = func() (string, string) { mu.Lock(); defer mu.Unlock(); return held, "" } // (this install has no build of it)
	d.st.Server.AgentWarm = func(u string) bool { mu.Lock(); defer mu.Unlock(); asked = append(asked, u); return true }
	since := func() []string { mu.Lock(); defer mu.Unlock(); out := asked; asked = nil; return out }
	// comes: user is asked for, now or as soon as the event that says so is handled
	comes := func(when, user string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			if got := since(); slices.Contains(got, user) {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s: %s's agent was not asked for", when, user)
			}
		}
	}
	must := func(method, path string, body any, tok ...string) {
		t.Helper()
		if code, b := d.do(method, path, body, tok...); code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, code, b)
		}
	}
	none := func(when, tok string) {
		t.Helper()
		since()
		must("GET", "/api/xbin/delegate/state", nil, tok) // (it asks before it answers)
		if got := since(); len(got) != 0 {
			t.Errorf("%s: asked for %v", when, got)
		}
	}
	admin, alice, bob := d.addUser("adm", nil), d.addUser("alice", nil), d.addUser("bob", nil)
	must("PATCH", "/api/xbin/users/adm", map[string]any{"role": "admin"})

	none("agents are off", admin)
	must("PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true}, admin)
	none("on, and nobody was given one", admin)
	must("PUT", "/api/xbin/delegate/workspace", map[string]any{"who": "me"}, admin)
	comes("the admin gave themselves one", "adm")
	none("alice has none", alice)
	must("PUT", "/api/xbin/access", map[string]any{"tile": wsAgentPath, "kind": "user", "id": "alice", "level": "read"}, admin)
	comes("alice was given one", "alice")
	must("GET", "/api/xbin/delegate/state", nil, alice)
	comes("her shell loads", "alice")

	must("PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": false}, admin)
	none("off again", alice)
	must("PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true}, admin)
	comes("on again", "alice")
	must("PUT", "/api/xbin/delegate/state", map[string]any{"paused": true}, alice)
	none("she paused it", alice)
	must("PUT", "/api/xbin/delegate/state", map[string]any{"paused": false}, alice)
	mu.Lock()
	held = "locked"
	mu.Unlock()
	none("the vault is locked", alice)

	// everyone has one: bob's is his to open, and nothing of it is made before
	must("PUT", "/api/xbin/delegate/workspace", map[string]any{"who": "everyone"}, admin)
	if d.st.startsAhead("bob") {
		t.Error("bob never opened his and was not given it by name: it would start all the same")
	}
	if !d.st.startsAhead("alice") {
		t.Error("alice was given hers by name: it would not start")
	}
	must("GET", "/api/xbin/delegate/state", nil, bob)
	// …until he has used it: its record is there
	u, _ := d.st.Users.Get("bob")
	if u.UID == "" {
		uid, err := d.st.Users.EnsureUID("bob", "")
		if err != nil {
			t.Fatal(err)
		}
		u.UID = uid
	}
	dir := filepath.Join(ws, "data", "partitions", util.TileKey(wsAgentPath), "main", util.PartitionKey("bob", u.UID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rec, _ := json.Marshal(map[string]any{"schema": 1, "tile": wsAgentPath, "dep": "main", "user": "bob", "uid": u.UID, "state": "active"})
	if err := os.WriteFile(filepath.Join(dir, "partition.json"), rec, 0o600); err != nil {
		t.Fatal(err)
	}
	if !d.st.startsAhead("bob") {
		t.Error("bob has used his: it would not start")
	}
}
