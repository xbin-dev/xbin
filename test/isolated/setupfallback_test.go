//go:build linux && integration

package isolated

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// A tile that asks for it (setupFallback) is up although its setup can't be run,
// also after a restart of xbind, with what its last good setup made; and it has the
// new one as soon as that can be had, without anybody doing anything. What a
// running backend has of its environment stays while a next one doesn't come up.
func TestSetupFallsBackToTheEnvironmentBefore(t *testing.T) {
	a := xbindtest.Require(t)
	ws := filepath.Join(xbindtest.TempRoot(t), "ws")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	const tile = "apps/door"
	const server = `
import http.server, os, socket, socketserver
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        b = open("/usr/local/program").read().encode()
        self.send_response(200); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def address_string(self): return ""
    def log_message(self, *a): pass
class S(socketserver.ThreadingMixIn, socketserver.UnixStreamServer): pass
S(os.environ["XBIN_SOCKET"], H).serve_forever()
`
	manifest := func(setup string) string {
		b, _ := json.Marshal(map[string]any{"runtime": "python", "setup": setup, "setupFallback": true})
		return string(b)
	}
	serves := func(want string) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, "the program to be "+want, func() (bool, string) {
			r := d.Call(t, "GET", "/api/"+tile+"/", nil)
			return r.Status == 200 && string(r.Body) == want, string(r.Body)
		})
	}
	setups := func() int {
		var out struct{ Text string }
		r := d.Must(t, "GET", "/api/xbin/logs?component="+tile, nil, 200)
		_ = json.Unmarshal([]byte(r.Body), &out)
		return strings.Count(string(r.Body), "--- env setup")
	}
	ran := func(n int) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, "the setup to run", func() (bool, string) { return setups() >= n, "" })
	}
	d.WriteTile(t, tile, map[string]string{"xbin.json": manifest("echo -n one > /usr/local/program"), "backend/server.py": server})
	d.WaitComponent(t, tile)
	serves("one")

	const later = "[ -e there ] && echo -n two > /usr/local/program"
	d.WriteTile(t, tile, map[string]string{"xbin.json": manifest(later)})
	ran(2)
	serves("one")
	d.Restart(t)
	serves("one")
	d.WriteTile(t, tile, map[string]string{"there": ""})
	serves("two")

	// the next one's setup ends well, and its backend doesn't come up
	n := setups()
	d.WriteTile(t, tile, map[string]string{"xbin.json": manifest("echo -n three > /usr/local/program"), "backend/server.py": "raise SystemExit(1)"})
	ran(n + 1)
	xbindtest.Eventually(t, 2*time.Minute, "the next backend to fail", func() (bool, string) {
		l := string(d.Must(t, "GET", "/api/xbin/logs?component="+tile, nil, 200).Body)
		return strings.Contains(l, "the start failed"), l
	})
	serves("two")
}
