//go:build integration

package test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// writerSource is a backend that writes a line into its tile's files every 20
// ms, through to the disk, and says when it is stopped how many it wrote and
// how many it couldn't.
const writerSource = `import json, os, signal, threading, time
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

BORN = str(time.time())
DONE = {"born": BORN, "wrote": 0, "failed": 0, "why": ""}

def write():
    name = os.path.join(os.environ["XBIN_RES_FILES"], "log-" + BORN)
    while True:
        try:
            with open(name, "a") as f:
                f.write("a line\n")
                f.flush()
                os.fsync(f.fileno())
            DONE["wrote"] += 1
        except Exception as e:
            DONE["failed"] += 1
            DONE["why"] = DONE["why"] or repr(e)
        time.sleep(0.02)

def end(*_):
    print("WRITER " + json.dumps(DONE), flush=True)
    os._exit(0)

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = json.dumps(DONE).encode()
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

signal.signal(signal.SIGTERM, end)
threading.Thread(target=write, daemon=True).start()
Server(os.environ["XBIN_SOCKET"], Handler).serve_forever()
`

type writerDone struct {
	Born, Why     string
	Wrote, Failed int
}

// cap:containers is granted to a tile and withdrawn again while its backend
// and that of another tile in its scope write into the same files. That
// changes how the files are mounted, which no view can do under somebody who
// has it: both are stopped, and both start again by themselves with the files
// mounted the new way. No write fails, and there are never two gocryptfs on
// the same data.
func TestContainersSwitchUnderWriters(t *testing.T) {
	t.Parallel()
	if !gocryptfsAvailable() {
		t.Skip("no gocryptfs: the tiles' files can't be mounted")
	}
	if conf, _ := os.ReadFile("/etc/fuse.conf"); !slices.Contains(strings.Split(string(conf), "\n"), "user_allow_other") {
		t.Skip("/etc/fuse.conf has no user_allow_other line: a container store can't be mounted")
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_VAULT_PASSPHRASE=itest-switch"}})
	releaseMountsAtEnd(t, d)
	a := d.dl()
	const box, side = "apps/switch-box", "apps/switch-box/side"
	tiles := []string{box, side}
	for _, tile := range tiles {
		dir := filepath.Join(d.WS, filepath.FromSlash(tile))
		must(t, saveIfChanged(filepath.Join(dir, "backend", "server.py"), writerSource))
		if tile == box {
			must(t, saveIfChanged(filepath.Join(dir, "scope.json"), `{"resources":{"files":{"type":"filesystem"}}}`))
		}
		must(t, saveIfChanged(filepath.Join(dir, "xbin.json"), `{"runtime":"python","uses":[{"target":"res:`+box+`/files","role":"writer"}]}`))
	}
	cipher := filepath.Join(d.WS, "data", "resources-enc", "apps~switch-box", "files")
	seen := map[string]string{} // tile → the version that answers
	// next waits until each tile is answered by a version that wasn't seen yet
	// and has written for a while, and answers how the files are mounted
	next := func(what string) (single bool) {
		t.Helper()
		for _, tile := range tiles {
			var w writerDone
			var code int
			var body string
			if !waitFor(func() bool {
				if n, s := servesCipher(cipher); n > 1 {
					t.Fatalf("%s: %d gocryptfs serve the same data", what, n)
				} else if n == 1 {
					single = s
				}
				code, body = a.do("GET", "/api/"+tile+"/", "")
				return code == 200 && json.Unmarshal([]byte(body), &w) == nil && w.Born != seen[tile] && w.Wrote >= 20
			}, 2*time.Minute) {
				t.Fatalf("%s: no new version of %s writes: %d %.300s\n%s", what, tile, code, body, d.logTails())
			}
			seen[tile] = w.Born
		}
		return single
	}
	if next("at first") {
		t.Error("mounted single-tenant before the grant")
	}
	grant := `{"from":"` + box + `","target":"cap:containers","role":"writer"}`
	for _, c := range []struct {
		method string
		single bool
	}{{"POST", true}, {"DELETE", false}} {
		if code, b := a.do(c.method, "/api/xbin/grants", grant); code != 200 {
			t.Fatalf("%s cap:containers: %d %s", c.method, code, b)
		}
		if single := next(c.method + " cap:containers"); single != c.single {
			t.Errorf("%s cap:containers: mounted single-tenant %v, want %v", c.method, single, c.single)
		}
	}
	for _, tile := range tiles {
		if code, b := a.do("POST", "/api/xbin/lifecycle", `{"component":"`+tile+`","state":"disabled"}`); code != 200 {
			t.Fatalf("disabling %s: %d %s", tile, code, b)
		}
		_, log := a.do("GET", "/api/xbin/logs?component="+tile, "")
		versions := 0
		for sc := bufio.NewScanner(strings.NewReader(log)); sc.Scan(); {
			said, ok := strings.CutPrefix(sc.Text(), "WRITER ")
			var w writerDone
			if !ok || json.Unmarshal([]byte(said), &w) != nil {
				continue
			}
			versions++
			if w.Failed > 0 || w.Wrote == 0 {
				t.Errorf("a version of %s wrote %d lines, and %d failed: %s", tile, w.Wrote, w.Failed, w.Why)
			}
		}
		if versions < 3 {
			t.Errorf("%d versions of %s said how they fared, want 3:\n%s", versions, tile, log)
		}
	}
}

// servesCipher counts the gocryptfs that serve the volume at cipher, and says
// whether the last one it saw serves it single-tenant. gocryptfs starts itself
// again as its daemon, with -fg first: that one alone counts.
func servesCipher(cipher string) (n int, single bool) {
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := bytes.Split(b, []byte{0})
		if len(args) > 2 && string(args[1]) == "-fg" && slices.ContainsFunc(args, func(arg []byte) bool { return string(arg) == cipher }) {
			n++
			single = slices.ContainsFunc(args, func(arg []byte) bool { return string(arg) == "-xbin-single-tenant" })
		}
	}
	return n, single
}
