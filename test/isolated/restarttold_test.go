//go:build linux && integration

package isolated

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// A tile that other people can change, added to a running session on
// somebody's own tile, in their own home. The question which home comes at
// the press, with the turn running on; the answer moves the session to a
// fresh home once the turn is over, where its coding agent has nothing of the
// conversation: it is told what was said, with the message that waited, and
// the session names the one it goes on from.
func TestRestartInAFreshHomeKeepsTheConversation(t *testing.T) {
	a := xbindtest.Require(t)
	dir := xbindtest.TempRoot(t)
	ws := filepath.Join(dir, "ws")
	agentBin := filepath.Join(ws, "apps", "shared", ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	const mine, shared, pw = "apps/mine", "apps/shared", "password-told-1"
	d.AddUser(t, "alice", pw, "user", map[string]string{shared: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	d.Must(t, "POST", "/api/xbin/create", map[string]any{"path": shared}, 200)
	d.Must(t, "POST", "/api/xbin/create", map[string]any{"path": mine, "owner": "user:alice"}, 200)
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", pw))
	type session struct {
		ID, Status string
		Tiles, Was []string
		Home       struct{ Mode string }
	}
	row := func(id string) (s session) {
		var rows []session
		d.Must(t, "GET", "/api/xbin/term/sessions?cwd="+mine, nil, 200, alice).Decode(t, &rows)
		for _, r := range rows {
			if r.ID == id || len(r.Was) > 0 && r.Was[0] == id {
				s = r
			}
		}
		return s
	}
	idle := func(id string) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) { s := row(id); return s.Status == "idle", s.Status })
	}
	var s session
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": mine, "kind": "agent", "provider": "fake", "mode": "yolo", "net": "none"}, 200, alice).Decode(t, &s)
	idle(s.ID)
	if s = row(s.ID); s.Home.Mode != "own" {
		t.Fatalf("on her own tile her session has home %q", s.Home.Mode)
	}
	path := "/api/xbin/term/sessions/" + s.ID
	d.Must(t, "POST", path+"/prompt", map[string]any{"text": "the number is seven"}, 200, alice)
	idle(s.ID)
	d.Must(t, "POST", path+"/prompt", map[string]any{"text": "run: until [ -e go ]; do sleep 0.05; done"}, 200, alice)

	more := map[string]any{"when": "idle", "home": "ask", "tiles": []string{mine, shared}, "net": "none"}
	var asks struct {
		NeedsHome struct{ Basis, Tile string }
	}
	d.Must(t, "POST", path+"/restart", more, 409, alice).Decode(t, &asks)
	if s := row(s.ID); asks.NeedsHome.Tile != shared || s.Status != "running" || len(s.Was) != 0 {
		t.Fatalf("asked about %q, the session %+v", asks.NeedsHome.Tile, s)
	}
	d.Must(t, "PUT", "/api/xbin/agent/signins/home", map[string]any{"tile": shared, "choice": "fresh", "basis": asks.NeedsHome.Basis}, 200, alice)
	d.Must(t, "POST", path+"/restart", more, 202, alice)
	d.Must(t, "POST", path+"/queue", map[string]any{"text": "which number was it"}, 200, alice)
	d.WriteTile(t, mine, map[string]string{"go": ""})

	xbindtest.Eventually(t, 2*time.Minute, "the session on both tiles", func() (bool, string) { n := row(s.ID); return n.ID != s.ID && n.Status == "idle", n.Status })
	next := row(s.ID)
	if next.Home.Mode != "fresh" || strings.Join(next.Tiles, " ") != mine+" "+shared {
		t.Fatalf("it went on as %+v", next)
	}
	xbindtest.Eventually(t, time.Minute, "the answer to the message that waited", func() (bool, string) {
		var log struct {
			Events []struct {
				Type string
				Data json.RawMessage
			}
		}
		d.Must(t, "GET", "/api/xbin/term/sessions/"+next.ID+"/events?since=0", nil, 200, alice).Decode(t, &log)
		from, asked, given := false, false, ""
		for _, e := range log.Events {
			var x struct{ Role, Text, From string }
			_ = json.Unmarshal(e.Data, &x)
			switch {
			case e.Type == "notice" && x.From == s.ID:
				from = true
			case e.Type == "message.delta" && x.Role == "user":
				asked = asked || x.Text == "which number was it"
			case e.Type == "message.delta":
				given += x.Text // (the scripted agent echoes what it was given)
			}
		}
		ok := from && asked && strings.Contains(given, "[the person]\nthe number is seven") && strings.Contains(given, "which number was it")
		return ok, given
	})
	if past := d.Call(t, "GET", "/api/xbin/agent/history/"+s.ID+"/events?limit=5", nil, alice); past.Status != 200 {
		t.Errorf("the session it names can't be opened: %s", past.String())
	}
}
