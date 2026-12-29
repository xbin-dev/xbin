//go:build linux && integration

package isolated

import (
	"encoding/base64"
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

// notesPy keeps one note under a key that names its version, and moves it
// there when it starts: the version before it doesn't find it any more.
const notesPy = `import http.server, json, os, socketserver
FILE = os.path.join(os.environ["XBIN_RES_STORE"], "notes.json")
KEY = "@V@"
try:
    note = list(json.load(open(FILE)).values())[0]
except FileNotFoundError:
    note = "hello"
with open(FILE + ".new", "w") as f:
    json.dump({KEY: note}, f)
os.rename(FILE + ".new", FILE)
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        notes = json.load(open(FILE))
        body = (KEY + " " + notes.get(KEY, "has moved")).encode()
        self.send_response(200 if KEY in notes else 500)
        self.send_header("content-length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *a): pass
class S(socketserver.ThreadingMixIn, socketserver.UnixStreamServer): daemon_threads = True
try: os.unlink(os.environ["XBIN_SOCKET"])
except FileNotFoundError: pass
S(os.environ["XBIN_SOCKET"], H).serve_forever()
`

// covers D441 — a new version that moves its tile's stored data as it starts
// doesn't start while another tile of the session still builds: until then
// people read through the version before it, which finds its data. What takes
// long to build here is a setup script, which waits for the test.
func TestSeveralTilesDataWaitsForTheBuilds(t *testing.T) {
	a := xbindtest.Require(t)
	ws := filepath.Join(xbindtest.TempRoot(t), "ws")
	const notes, slow = "apps/sv-notes", "apps/sv-slow"
	agentBin := filepath.Join(ws, notes, ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	const manifest = `{"runtime": "python", "uses": [{"target": "res:%s/store", "role": "writer"}]@MORE@}`
	server := func(v string) string { return strings.ReplaceAll(notesPy, "@V@", v) }
	for _, tile := range []string{notes, slow} {
		d.WriteTile(t, tile, map[string]string{"xbin.json": strings.Replace(fmt.Sprintf(manifest, tile), "@MORE@", "", 1),
			"scope.json": `{"resources": {"store": {"type": "filesystem"}}}`, "backend/server.py": server("v1")})
		d.WaitComponent(t, tile)
	}
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	read := func(tile, want string) (bool, string) {
		r := d.Call(t, "GET", "/api/"+tile+"/", nil)
		return r.Status == 200 && string(r.Body) == want, r.String()
	}
	for _, tile := range []string{notes, slow} {
		xbindtest.Eventually(t, 2*time.Minute, tile+" to serve", func() (bool, string) { return read(tile, "v1 hello") })
	}

	var s struct{ ID string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": notes, "tiles": []string{notes, slow}, "kind": "agent",
		"provider": "fake", "mode": "yolo", "net": "none"}, 200).Decode(t, &s)
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+s.ID, nil) })
	xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) {
		r := d.Call(t, "GET", "/api/xbin/term/sessions/"+s.ID+"/events?since=0&limit=5000", nil)
		return strings.Contains(string(r.Body), `"status":"idle"`), r.String()
	})
	gate := filepath.Join(ws, slow, ".gate") // no save: xbind doesn't watch it
	if err := os.MkdirAll(gate, 0o755); err != nil {
		t.Fatal(err)
	}
	setup, _ := json.Marshal(`while [ ! -e .gate/go ]; do sleep 0.05; done`)
	var steps []string
	for path, body := range map[string]string{notes + "/backend/server.py": server("v2"), slow + "/backend/server.py": server("v2"),
		slow + "/xbin.json": strings.Replace(fmt.Sprintf(manifest, slow), "@MORE@", `, "setup": `+string(setup), 1)} {
		steps = append(steps, fmt.Sprintf(`printf %%s '%s' | base64 -d > "$XBIN_WORKSPACE/%s"`, base64.StdEncoding.EncodeToString([]byte(body)), path))
	}
	d.Must(t, "POST", "/api/xbin/term/sessions/"+s.ID+"/prompt", map[string]any{"text": "fakeacp-steps: " + strings.Join(steps, "; ")}, 200)

	state := func(tile string) string {
		var cs []struct {
			Path    string
			Backend struct{ State string }
		}
		d.Must(t, "GET", "/api/xbin/components", nil, 200).Decode(t, &cs)
		for _, c := range cs {
			if c.Path == tile {
				return c.Backend.State
			}
		}
		return "not listed"
	}
	xbindtest.Eventually(t, 2*time.Minute, "the setup script to run", func() (bool, string) {
		r := d.Call(t, "GET", "/api/xbin/logs?component="+slow, nil)
		return strings.Contains(string(r.Body), "--- env setup"), r.String()
	})
	for i := range 40 { // longer than a start takes
		for _, tile := range []string{notes, slow} {
			if ok, got := read(tile, "v1 hello"); !ok {
				t.Fatalf("%s, asked %d times while the other tile's setup runs: %s", tile, i+1, got)
			}
			if st := state(tile); st != "building" {
				t.Fatalf("%s is %q while the other tile's setup runs", tile, st)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := os.WriteFile(filepath.Join(gate, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tile := range []string{notes, slow} {
		xbindtest.Eventually(t, 2*time.Minute, tile+"'s new version", func() (bool, string) { return read(tile, "v2 hello") })
	}
}
