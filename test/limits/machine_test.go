//go:build linux && integration

package limits

// machine_test.go — tiles of one session go live together in a machine
// without much memory: here the cgroup of an isolated xbind, all of whose
// sandboxes are in it, without swap.
//
//   - Where they don't fit twice they take over one after the other, and
//     nothing is ended.
//   - Where memory does run out, the kernel ends a tile's backend, never
//     xbind, and the alert says which.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// ballast is a backend that holds 60 MiB and answers what its v.txt says.
const ballast = `import os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer
V = open("v.txt").read().strip()
hold = bytearray(60 << 20)
for i in range(0, len(hold), 4096): hold[i] = 1
class H(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.send_header("Content-Length", str(len(V))); self.end_headers(); self.wfile.write(V.encode())
    def log_message(self, *a): pass
class S(UnixStreamServer):
    def get_request(self):
        r, _ = self.socket.accept(); return r, ("xbin", 0)
s = S(os.environ["XBIN_SOCKET"], H)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=s.shutdown).start())
s.serve_forever()
`

func TestTogetherInASmallMachine(t *testing.T) {
	a := xbindtest.Require(t)
	base := xbindCgroup(t)
	ws := filepath.Join(xbindtest.TempRoot(t), "ws")
	var tiles []string
	for i := range 10 {
		tiles = append(tiles, fmt.Sprintf("apps/m%d", i))
	}
	agent := filepath.Join(ws, tiles[0], ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{WS: ws, Cgroup: base, Env: []string{"XBIN_AGENT_FAKE=" + agent}})
	for _, tile := range tiles {
		d.WriteTile(t, tile, map[string]string{"backend/server.py": ballast, "v.txt": "v1", "xbin.json": `{"runtime":"python"}`})
	}
	if err := prebuilt.Build(a.Repo, agent, "./hack/fakeacp", true); err != nil {
		t.Fatal(err)
	}
	says := func(tile string) string { return string(d.Call(t, http.MethodGet, "/api/"+tile+"/", nil).Body) }
	all := func(want string) {
		t.Helper()
		for _, tile := range tiles {
			xbindtest.Eventually(t, 2*time.Minute, tile, func() (bool, string) { s := says(tile); return s == want, s })
		}
	}
	for _, tile := range tiles {
		d.WaitComponent(t, tile)
	}
	all("v1")
	mib := func(f string) int { n, _ := strconv.Atoi(readStr(filepath.Join(base, f))); return n >> 20 }
	kills := func() (n int) {
		for _, l := range strings.Split(readStr(filepath.Join(base, "memory.events")), "\n") {
			if s, ok := strings.CutPrefix(l, "oom_kill "); ok {
				n, _ = strconv.Atoi(s)
			}
		}
		return n
	}
	// ten versions more are 600 MiB at least: room for some of them
	// what a file of Go's own writes the kernel only heeds at the next
	// allocation: it is opened without waiting, and this has to
	room := func(mib int) {
		fd, err := syscall.Open(filepath.Join(base, "memory.max"), syscall.O_WRONLY, 0)
		if err == nil {
			_, err = syscall.Write(fd, []byte(strconv.Itoa(mib<<20)))
			_ = syscall.Close(fd)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	limit := mib("memory.current") + 300
	room(limit)
	var s struct{ ID string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tiles[0], "tiles": tiles, "kind": "agent", "provider": "fake", "mode": "yolo", "net": "none"}, 200).Decode(t, &s)
	events := func() string {
		return string(d.Call(t, "GET", "/api/xbin/term/sessions/"+s.ID+"/events?since=0&limit=1000", nil).Body)
	}
	xbindtest.Eventually(t, 2*time.Minute, "the session to be idle", func() (bool, string) { e := events(); return strings.Contains(e, `"idle"`), e })
	var steps []string
	for _, tile := range tiles {
		steps = append(steps, `printf v2 > "$XBIN_WORKSPACE/`+tile+`/v.txt"`)
	}
	d.Must(t, "POST", "/api/xbin/term/sessions/"+s.ID+"/prompt", map[string]any{"text": "fakeacp-steps: " + strings.Join(steps, "; ")}, 200)
	began, old := time.Now(), map[string]bool{}
	xbindtest.Eventually(t, 2*time.Minute, "the new versions", func() (bool, string) {
		n := 0
		for _, tile := range tiles {
			switch v := says(tile); v {
			case "v1":
				old[tile] = true
			case "v2":
				n++
			default:
				t.Errorf("%s answers %q", tile, v)
			}
		}
		return n == len(tiles), fmt.Sprint(n, " of ", len(tiles))
	})
	t.Logf("in %d MiB, of which %d are in use now, ten tiles took over within %v", limit, mib("memory.current"), time.Since(began).Round(time.Millisecond))
	if n := kills(); n != 0 {
		t.Errorf("the kernel ended %d processes: %s", n, readStr(filepath.Join(base, "memory.events")))
	}

	// memory runs out, a little more each time: xbind holds more than any backend
	for m := mib("memory.current"); kills() == 0 && m > 0; m -= 40 {
		room(m)
	}
	room(limit)
	ended := ""
	xbindtest.Eventually(t, time.Minute, "a backend's log that says so", func() (bool, string) {
		for _, tile := range tiles {
			b := readStr(filepath.Join(d.WS, ".xbin", "log", util.CompKey(tile)+".log"))
			if strings.Contains(b, ": ended by the kernel: the machine had no memory left ---") {
				ended = tile
			}
		}
		return ended != "", readStr(filepath.Join(base, "memory.events"))
	})
	xbindtest.Eventually(t, 2*time.Minute, "the alert that names "+ended, func() (bool, string) {
		b := string(d.Must(t, http.MethodGet, "/api/xbin/alerts", nil, 200).Body)
		return strings.Contains(b, "ran out of memory, and the kernel ended the backend of "+ended), b
	})
	all("v2") // xbind goes on, and starts it again
}
