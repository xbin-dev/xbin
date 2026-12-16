//go:build linux && integration

package isolated

// tiletools_test.go — the door's tile tools (D343, D344) on a real `xbind
// --isolate` with owner auth on: a person with terminal access opens a
// scripted coding agent's session with network scope none (xbind is out of
// its reach but for the door), and the agent calls xbind's MCP server — the
// daemon's own bx __agent-mcp bound into its sandbox — for a python backend
// tile: status, the log after the backend printed, a deployment added with
// its own build, a change built onto it, its log and deploy log, a promote
// refused without the person's word and done with it, a roll back, and the
// deployment removed.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

const ttServer = `import os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

MARKER = open("marker.txt").read().strip()
print("serving", MARKER, flush=True)

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = MARKER.encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass

class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)

srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
`

func TestTileToolsIsolated(t *testing.T) {
	a := xbindtest.Require(t)
	dir, err := os.MkdirTemp("", "xbindtest-tiletools-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	ws := filepath.Join(dir, "ws")
	const tile = "apps/tools"
	agentBin := filepath.Join(ws, tile, ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime": "python"}`, "backend/server.py": ttServer, "marker.txt": "v0",
		"index.html": "<!doctype html><title>tools</title>"})
	d.WaitComponent(t, tile)
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	d.AddUser(t, "alice", "password-tiletools-1", "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "password-tiletools-1"))
	served := func(path, want string) {
		t.Helper()
		xbindtest.Eventually(t, 3*time.Minute, path+" answers "+want, func() (bool, string) {
			r := d.Call(t, "GET", path, nil)
			return r.Status == 200 && string(r.Body) == want, r.String()
		})
	}
	served("/api/"+tile+"/", "v0")

	r := d.Call(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": "fake", "mode": "yolo", "net": "none"}, alice)
	var info struct{ ID string }
	if r.Status != 200 || json.Unmarshal(r.Body, &info) != nil || info.ID == "" {
		t.Fatalf("opening the session: %s", r)
	}
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil, alice) })
	d.FollowSession(t, info.ID, alice)
	type ev struct {
		Seq  uint64
		Type string
		Data map[string]any
	}
	events := func(since uint64) []ev {
		var out struct{ Events []ev }
		r := d.Call(t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=%d", info.ID, since), nil, alice)
		_ = json.Unmarshal(r.Body, &out)
		return out.Events
	}
	xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) {
		for _, e := range events(0) {
			if e.Type == "status" && e.Data["status"] == "idle" {
				return true, ""
			}
		}
		return false, "not idle"
	})
	door := func(tool, args string, wants ...string) string {
		t.Helper()
		since := uint64(0)
		if all := events(0); len(all) > 0 {
			since = all[len(all)-1].Seq
		}
		if r := d.Call(t, "POST", "/api/xbin/term/sessions/"+info.ID+"/prompt", map[string]any{"text": "mcp " + tool + " " + args}, alice); r.Status != 200 {
			t.Fatalf("prompt: %s", r)
		}
		var said strings.Builder
		xbindtest.Eventually(t, 4*time.Minute, "the turn calling "+tool, func() (bool, string) {
			done := false
			for _, e := range events(since) {
				since = e.Seq
				if e.Type == "message.delta" && e.Data["role"] == "agent" {
					s, _ := e.Data["text"].(string)
					said.WriteString(s)
				}
				done = done || e.Type == "turn.end"
			}
			return done, said.String()
		})
		text := said.String()
		for _, w := range wants {
			if !strings.Contains(text, w) {
				t.Fatalf("%s %s: %q lacks %q", tool, args, text, w)
			}
		}
		return text
	}

	door("tile_status", `{}`, "tools=xbin_docs,tile_status,tile_build,tile_logs,tile_deploy,tile_deployment",
		"| tile_status: apps/tools, main (the primary): backend healthy", "Saves reach everyone: apps/tools has no deployments")
	door("tile_logs", `{"filter":"serving"}`, "| tile_logs: apps/tools log: 1 of 1 matching lines", "serving v0")
	door("tile_deployment", `{"action":"add","name":"dev","attach":true}`, "| tile_deployment: Added dev at /c/apps/tools+dev/", "Its build (deploy ")
	d.WriteTile(t, tile, map[string]string{"marker.txt": "v1"})
	time.Sleep(2 * time.Second) // the watcher's debounce: the save reaches dev (live reload follows it)
	door("tile_build", `{}`, "| tile_build: Built and reloaded apps/tools+dev: generation", "serving v1")
	served("/api/"+tile+"+dev/", "v1")
	served("/api/"+tile+"/", "v0") // main runs what it ran
	door("tile_logs", `{"deployment":"dev","filter":"serving"}`, "| tile_logs: apps/tools+dev log:", "serving v1")
	door("tile_deploy", `{"to":"main","action":"promote","from":"dev"}`, "| tile_deploy: error Not done: this moves code onto main, the primary of apps/tools")
	door("tile_deploy", `{"to":"main","action":"promote","from":"dev","person_asked":true}`, "main now runs c:", "promoted from dev")
	served("/api/"+tile+"/", "v1")
	door("tile_deployment", `{"action":"log","name":"main"}`, "apps/tools+main deploy log, newest first:", "promote")
	door("tile_deploy", `{"to":"main","action":"rollback","person_asked":true}`, "main now runs c:", "again (rolled back")
	served("/api/"+tile+"/", "v0")
	door("tile_deployment", `{"action":"remove","name":"dev","person_asked":true}`, "Removed dev")
	door("tile_status", `{}`, "main (the primary)")
}
