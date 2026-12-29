//go:build linux && integration

package isolated

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// covers D441 — one tile saved again and again while people use it without
// a pause: each new version takes over from the one that serves, and no
// request is lost to that, whatever the tile is written in, with a sandbox
// and without. Before a replaced version took connections for a moment more
// (internal/runner/linger.go), each save lost some. XBIN_SWAP_ROUNDS=40
// saves that often and logs what was lost, by kind of request.
//
// python-at-once ends the moment it is told to stop, as many Python backends
// do: what it is still answering that had a body can't be sent again, so it
// isn't told before that is answered.
func TestASaveLosesNoRequest(t *testing.T) {
	a := xbindtest.Require(t)
	rounds := 3
	if n, err := strconv.Atoi(os.Getenv("XBIN_SWAP_ROUNDS")); err == nil {
		rounds = n
	}
	for _, isolated := range []bool{true, false} {
		mode := map[bool]string{true: "isolated", false: "without a sandbox"}[isolated]
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			o := xbindtest.Options{}
			if !isolated {
				o.Args = []string{"--isolate=false"}
			}
			d := xbindtest.Start(t, a, o)
			for _, runtime := range []string{"go", "node", "python", "python-at-once"} {
				t.Run(runtime, func(t *testing.T) {
					t.Parallel()
					tile := "apps/swap-" + runtime
					lang, _, _ := strings.Cut(runtime, "-")
					files := map[string]string{"xbin.json": `{"runtime":"` + lang + `"}`}
					if runtime == "go" {
						files["go.mod"] = "module swap\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n"
					}
					rel, body := swapSource(runtime, 1)
					files[rel] = body
					d.WriteTile(t, tile, files)
					d.WaitComponent(t, tile)
					xbindtest.Eventually(t, 5*time.Minute, "version 1", func() (bool, string) {
						r := d.Call(t, "GET", "/api/"+tile+"/v", nil)
						return r.Status == 200 && string(r.Body) == "1", r.String()
					})
					p := startSwapPress(d.URL + "/api/" + tile)
					for v := 2; v <= rounds+1; v++ {
						rel, body := swapSource(runtime, v)
						tmp := filepath.Join(d.WS, tile, ".next")
						if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
							t.Fatal(err)
						}
						if err := os.Rename(tmp, filepath.Join(d.WS, tile, rel)); err != nil {
							t.Fatal(err)
						}
						xbindtest.Eventually(t, 2*time.Minute, fmt.Sprintf("version %d", v), func() (bool, string) { return p.newest() >= v, fmt.Sprint(p.newest()) })
					}
					p.end()
					report, failed := p.report()
					t.Logf("%s, %s: %d saves\n%s", mode, runtime, rounds, report)
					if failed > 0 && os.Getenv("XBIN_SWAP_ROUNDS") == "" {
						t.Errorf("%d requests failed", failed)
					}
				})
			}
		})
	}
}

var swapSock = regexp.MustCompile(`(unix )?(@-\\u003e)?/\S+/g\d+\.sock`)

// swapPress is people using one tile: each kind of request from four of
// them at once, without a pause.
type swapPress struct {
	stop chan struct{}
	wg   sync.WaitGroup
	mu   sync.Mutex
	n    map[string]int
	bad  map[string]map[string]int // kind → what went wrong → how often
	v    int                       // the newest version that answered
}

func startSwapPress(base string) *swapPress {
	p := &swapPress{stop: make(chan struct{}), n: map[string]int{}, bad: map[string]map[string]int{}}
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 64}, Timeout: 60 * time.Second}
	body := bytes.Repeat([]byte("x"), 3000)
	for _, k := range []struct{ kind, method, path string }{
		{"GET short", "GET", "/v"}, {"POST short", "POST", "/v"}, {"GET long", "GET", "/slow"}, {"POST long", "POST", "/slow"},
	} {
		for range 4 {
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				for {
					select {
					case <-p.stop:
						return
					default:
					}
					var b io.Reader
					if k.method == "POST" {
						b = bytes.NewReader(body)
					}
					req, _ := http.NewRequest(k.method, base+k.path, b)
					p.took(k.kind, client, req)
				}
			}()
		}
	}
	return p
}

func (p *swapPress) took(kind string, client *http.Client, req *http.Request) {
	why, v := "", 0
	res, err := client.Do(req)
	if err != nil {
		why = err.Error()
	} else {
		b, rerr := io.ReadAll(res.Body)
		res.Body.Close()
		if v, _ = strconv.Atoi(string(b)); res.StatusCode != 200 || rerr != nil || v == 0 {
			why = fmt.Sprintf("%d %.200s %v", res.StatusCode, b, rerr)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n[kind]++
	p.v = max(p.v, v)
	if why != "" {
		if p.bad[kind] == nil {
			p.bad[kind] = map[string]int{}
		}
		p.bad[kind][swapSock.ReplaceAllString(why, "its socket")]++
	}
}

func (p *swapPress) newest() int { p.mu.Lock(); defer p.mu.Unlock(); return p.v }
func (p *swapPress) end()        { close(p.stop); p.wg.Wait() }

func (p *swapPress) report() (lines string, failed int) {
	var b strings.Builder
	for _, kind := range slices.Sorted(maps.Keys(p.n)) {
		n := 0
		for _, c := range p.bad[kind] {
			n += c
		}
		failed += n
		fmt.Fprintf(&b, "  %-10s %7d requests, %d failed\n", kind, p.n[kind], n)
		for _, why := range slices.SortedFunc(maps.Keys(p.bad[kind]), func(x, y string) int { return cmp.Compare(p.bad[kind][y], p.bad[kind][x]) }) {
			fmt.Fprintf(&b, "      %d× %s\n", p.bad[kind][why], strings.TrimSpace(why))
		}
	}
	return b.String(), failed
}

// swapSource is version v of a tile that answers its number, on /slow after
// 300 ms, and that stops as docs/elements.md asks.
func swapSource(runtime string, v int) (rel, body string) {
	src := map[string]string{
		"go": `package main

import (
	"io"
	"net/http"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	xbin.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/slow" {
			time.Sleep(300 * time.Millisecond)
		}
		_, _ = io.WriteString(w, "@V@")
	}))
}
`,
		"node": `const http = require('http');
const srv = http.createServer((req, res) => {
  req.resume().on('end', () => setTimeout(() => res.end('@V@'), req.url === '/slow' ? 300 : 0));
});
srv.listen(process.env.XBIN_SOCKET);
process.on('SIGTERM', () => srv.close(() => process.exit(0)));
`,
		"python": `import os, signal, threading, time
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingMixIn, UnixStreamServer

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/slow":
            time.sleep(0.3)
        self.send_response(200)
        self.send_header("Content-Length", str(len("@V@")))
        self.end_headers()
        self.wfile.write(b"@V@")

    do_POST = do_GET

    def log_message(self, *args):
        pass

class Server(ThreadingMixIn, UnixStreamServer):
    request_queue_size = 128

    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)

srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
srv.server_close()
`}
	rel = map[string]string{"go": "backend/main.go", "node": "backend/server.js", "python": "backend/server.py", "python-at-once": "backend/server.py"}[runtime]
	body = src[runtime]
	if runtime == "python-at-once" {
		body = strings.Replace(src["python"], "threading.Thread(target=srv.shutdown).start()", "os._exit(0)", 1)
	}
	return rel, strings.ReplaceAll(body, "@V@", strconv.Itoa(v))
}
