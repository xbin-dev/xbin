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

	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// saysPy answers what its module word says.
const saysPy = `import http.server, os, socketserver
from word import WORD
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("content-length", str(len(WORD)))
        self.end_headers()
        self.wfile.write(WORD.encode())
    def log_message(self, *a): pass
class S(socketserver.ThreadingMixIn, socketserver.UnixStreamServer): daemon_threads = True
try: os.unlink(os.environ["XBIN_SOCKET"])
except FileNotFoundError: pass
S(os.environ["XBIN_SOCKET"], H).serve_forever()
`

// covers D441 — an agent's turn ends, and before all of its tiles are built
// the next one begins and writes half of its first change into one that waits
// for them. A backend that is read as it starts isn't started from that: its
// version from before serves on, nobody is told of a failure, and it goes
// live when that turn ends. The others go live meanwhile. What takes long to
// build here is a setup script, which waits for the test.
func TestSeveralTilesTheNextTurnWritesAlready(t *testing.T) {
	a := xbindtest.Require(t)
	ws := filepath.Join(xbindtest.TempRoot(t), "ws")
	const says, slow = "apps/sn-says", "apps/sn-slow"
	agentBin := filepath.Join(ws, says, ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	for _, tile := range []string{says, slow} {
		d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime": "python"}`, "backend/server.py": saysPy, "backend/word.py": `WORD = "one"`})
		d.WaitComponent(t, tile)
	}
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	served := func(tile, want string) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, tile+" to answer "+want, func() (bool, string) {
			r := d.Call(t, "GET", "/api/"+tile+"/", nil)
			return r.Status == 200 && string(r.Body) == want, r.String()
		})
	}
	served(says, "one")
	served(slow, "one")

	var s struct{ ID string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": says, "tiles": []string{says, slow}, "kind": "agent",
		"provider": "fake", "mode": "yolo", "net": "none"}, 200).Decode(t, &s)
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+s.ID, nil) })
	idle := func(turns int) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, fmt.Sprint("the end of turn ", turns), func() (bool, string) {
			r := d.Call(t, "GET", "/api/xbin/term/sessions/"+s.ID+"/events?since=0&limit=5000", nil)
			return strings.Count(string(r.Body), `"turn.end"`) >= turns && strings.Contains(string(r.Body), `"status":"idle"`), r.String()
		})
	}
	idle(0)
	turn := func(steps ...string) {
		t.Helper()
		d.Must(t, "POST", "/api/xbin/term/sessions/"+s.ID+"/prompt", map[string]any{"text": "fakeacp-steps: " + strings.Join(steps, "; ")}, 200)
	}
	write := func(path, body string) string {
		return fmt.Sprintf(`printf %%s '%s' | base64 -d > "$XBIN_WORKSPACE/%s"`, base64.StdEncoding.EncodeToString([]byte(body)), path)
	}
	gates := filepath.Join(ws, slow, ".gate") // no save: xbind doesn't watch it
	if err := os.MkdirAll(gates, 0o755); err != nil {
		t.Fatal(err)
	}
	open := func(gate string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(gates, gate), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	log := func(tile string) string {
		b, _ := os.ReadFile(filepath.Join(ws, ".xbin", "log", util.CompKey(tile)+".log"))
		return string(b)
	}

	setup, _ := json.Marshal(`while [ ! -e .gate/built ]; do sleep 0.05; done`)
	turn(write(says+"/backend/word.py", `WORD = "two"`), write(slow+"/backend/word.py", `WORD = "two"`), write(slow+"/xbin.json", `{"runtime": "python", "setup": `+string(setup)+`}`))
	idle(1)
	xbindtest.Eventually(t, 2*time.Minute, "the setup script to run", func() (bool, string) {
		l := log(slow)
		return strings.Contains(l, "--- env setup"), l
	})
	turn(write(says+"/backend/server.py", "import later\n"+saysPy), `while [ ! -e "$XBIN_WORKSPACE/`+slow+`/.gate/written" ]; do sleep 0.05; done`,
		write(says+"/backend/later.py", ""), write(says+"/backend/word.py", `WORD = "three"`))
	xbindtest.Eventually(t, 2*time.Minute, "the next turn's first file", func() (bool, string) {
		b, _ := os.ReadFile(filepath.Join(ws, says, "backend", "server.py"))
		return strings.HasPrefix(string(b), "import later"), string(b)
	})
	open("built")
	served(slow, "two") // it went live without the other
	served(says, "one")
	if l := log(says); strings.Contains(l, "--- gen 2 ") || strings.Contains(l, "ModuleNotFoundError") {
		t.Errorf("it was started from half of the next turn:\n%s", l)
	}
	open("written")
	idle(2)
	served(says, "three")
}
