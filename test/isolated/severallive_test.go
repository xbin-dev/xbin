//go:build linux && integration

package isolated

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/family"
	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// covers D441 — a session's tiles go live together on an isolated xbind: six
// backends in sandboxes of their own (Go built confined, Node, Python) change
// the API they share in one turn of a coding agent's session on all six,
// while people write through the first without a pause. No request fails, and
// after the turn everybody meets the new versions alone, with nothing
// pressed. XBIN_SEVERAL_ROUNDS=20 does it that often in a row and logs for
// how long new versions met old ones.
func TestSeveralTilesGoLive(t *testing.T) {
	a := xbindtest.Require(t)
	dir := xbindtest.TempRoot(t)
	ws := filepath.Join(dir, "ws")
	agentBin := filepath.Join(ws, family.Gate, ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	levels := map[string]string{}
	for _, tile := range family.Tiles() {
		d.WriteTile(t, tile, family.Files(tile))
		levels[tile] = "terminal"
	}
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	for _, tile := range family.Tiles() {
		d.WaitComponent(t, tile)
	}
	for from, deps := range family.Deps {
		for _, to := range deps {
			d.Grant(t, from, to, "writer")
		}
	}
	const pw = "password-family-1"
	d.AddUser(t, "alice", pw, "user", levels, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", pw))
	v := 1
	answers := func(within time.Duration) {
		t.Helper()
		xbindtest.Eventually(t, within, fmt.Sprintf("the family to answer in version %d", v), func() (bool, string) {
			r := d.Call(t, "POST", "/api/"+family.Gate+"/w", map[string]int{"n": 1})
			var out struct {
				V     int
				Mixed bool
			}
			if r.Status == 200 {
				r.Decode(t, &out)
			}
			return r.Status == 200 && out.V == v && !out.Mixed, r.String()
		})
	}
	answers(5 * time.Minute) // the first Go build compiles the standard library

	var s struct {
		ID    string
		Tiles []string
	}
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": family.Gate, "tiles": family.Tiles(), "kind": "agent",
		"provider": "fake", "mode": "yolo", "net": "none"}, 200, alice).Decode(t, &s)
	if len(s.Tiles) != 6 {
		t.Fatalf("the session has %q", s.Tiles)
	}
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+s.ID, nil, alice) })
	turns := func() (n int, last string) {
		var o struct {
			Session struct{ Status string }
			Events  []struct {
				Type string
				Data map[string]any
			}
		}
		d.Must(t, "GET", "/api/xbin/term/sessions/"+s.ID+"/events?since=0&limit=5000", nil, 200, alice).Decode(t, &o)
		for _, e := range o.Events {
			switch {
			case e.Type == "turn.end":
				n++
			case e.Type == "message.delta" && e.Data["from"] == "xbin":
				t.Errorf("the agent was told: %v", e.Data["text"])
			case e.Type == "status" && e.Data["status"] != nil:
				last, _ = e.Data["status"].(string)
			}
		}
		return n, last
	}
	xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) { _, st := turns(); return st == "idle", st })

	rounds := 1
	if n, err := strconv.Atoi(os.Getenv("XBIN_SEVERAL_ROUNDS")); err == nil {
		rounds = n
	}
	var all []*family.Press
	for range rounds {
		v++
		p := family.Start(d.URL, map[string]string{"Authorization": "Bearer " + d.Token()})
		var steps []string
		for _, tile := range family.Tiles() {
			rel, body := family.Source(tile, v)
			steps = append(steps, fmt.Sprintf(`printf %%s '%s' | base64 -d > "$XBIN_WORKSPACE/%s/%s"`, base64.StdEncoding.EncodeToString([]byte(body)), tile, rel))
		}
		was, _ := turns()
		d.Must(t, "POST", "/api/xbin/term/sessions/"+s.ID+"/prompt", map[string]any{"text": "fakeacp-steps: " + strings.Join(steps, "; ")}, 200, alice)
		xbindtest.Eventually(t, 2*time.Minute, "the end of the turn", func() (bool, string) { n, st := turns(); return n == was+1, st })
		answers(3 * time.Minute)
		p.End()
		for i, f := range p.Failed() {
			if i < 5 {
				t.Errorf("round %d: a request failed: %s", v-1, f)
			}
		}
		if n, _ := p.Seen(v - 1); n == 0 {
			t.Errorf("round %d: nobody was served by the version before", v-1)
		}
		all = append(all, p)
		if len(p.Failed()) > 0 {
			break
		}
	}
	t.Log(family.Report("isolated", all))
}
