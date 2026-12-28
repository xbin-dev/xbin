// Package family is six tiles that share one API, for tests of what several
// tiles do when they change together (D441): a gate people write through
// calls orders and mail, orders calls stock and prices, mail calls log; two
// backends each in Go, Node and Python. Each version of a service says its
// number in every call it makes, and answers whether any call beneath it met
// another number: a request that passed a new version and an old one says
// so. Press is the people: it writes through the gate without a pause and
// keeps what they saw.
package family

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Gate is the tile people write through, Stock the one whose new version
// can be kept from starting (HoldFile).
const (
	Gate  = "apps/fam-gate"
	Stock = "apps/fam-stock"
)

// HoldFile, in Stock, names a file its next version waits for before it
// listens; without it, it doesn't wait.
const HoldFile = "start-gate.txt"

// Deps is who calls whom.
var Deps = map[string][]string{
	Gate: {"apps/fam-orders", "apps/fam-mail"}, "apps/fam-orders": {Stock, "apps/fam-prices"},
	"apps/fam-mail": {"apps/fam-log"}, Stock: nil, "apps/fam-prices": nil, "apps/fam-log": nil,
}

var runtimes = map[string]string{Gate: "node", "apps/fam-log": "node", "apps/fam-orders": "go", "apps/fam-prices": "go",
	Stock: "python", "apps/fam-mail": "python"}

// Tiles is the family, sorted.
func Tiles() []string { return slices.Sorted(maps.Keys(Deps)) }

// Files is what tile is made of: its manifest, and what version 1 needs
// beside its source.
func Files(tile string) map[string]string {
	uses := []map[string]string{}
	for _, d := range Deps[tile] {
		uses = append(uses, map[string]string{"target": d, "role": "writer"})
	}
	man, _ := json.Marshal(map[string]any{"runtime": runtimes[tile], "uses": uses, "expose": map[string]any{"roles": map[string]string{"writer": "Write"}}})
	rel, body := Source(tile, 1)
	files := map[string]string{"xbin.json": string(man), rel: body}
	if runtimes[tile] == "go" {
		files["go.mod"] = "module " + path.Base(tile) + "\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n"
	}
	return files
}

// Source is tile's backend of version v.
func Source(tile string, v int) (rel, body string) {
	deps, _ := json.Marshal(append([]string{}, Deps[tile]...))
	fill := strings.NewReplacer("@V@", strconv.Itoa(v), "@DEPS@", string(deps), "@GODEPS@", strings.Trim(string(deps), "[]"))
	switch runtimes[tile] {
	case "go":
		return "backend/main.go", fill.Replace(goSource)
	case "node":
		return "backend/server.js", fill.Replace(nodeSource)
	}
	return "backend/server.py", fill.Replace(pySource)
}

// Press is people writing through the gate, and what they saw.
type Press struct {
	stop chan struct{}
	wg   sync.WaitGroup

	mu     sync.Mutex
	n      int
	failed []string
	mixed  []time.Time // when an answer came that had passed two versions
	vs     map[int]int // answers by the gate's version
}

// Start has eight people write through the gate of the xbind at base, with
// headers (a credential), until End.
func Start(base string, headers map[string]string) *Press {
	p := &Press{stop: make(chan struct{}), vs: map[int]int{}}
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 32}, Timeout: 60 * time.Second}
	for range 8 {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for {
				select {
				case <-p.stop:
					return
				default:
				}
				p.write(client, base, headers)
				time.Sleep(time.Millisecond)
			}
		}()
	}
	return p
}

func (p *Press) write(client *http.Client, base string, headers map[string]string) {
	req, _ := http.NewRequest(http.MethodPost, base+"/api/"+Gate+"/w", strings.NewReader(`{"n":1}`))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	at := time.Now()
	what := ""
	var out struct {
		V     int
		Mixed bool
	}
	if err != nil {
		what = err.Error()
	} else {
		b, rerr := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || rerr != nil || json.Unmarshal(b, &out) != nil {
			what = fmt.Sprintf("%d %s %v", res.StatusCode, b, rerr)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	if what != "" {
		p.failed = append(p.failed, what)
		return
	}
	p.vs[out.V]++
	if out.Mixed {
		p.mixed = append(p.mixed, at)
	}
}

// End stops the people and waits for their last answers.
func (p *Press) End() { close(p.stop); p.wg.Wait() }

// Seen is how many answers version v of the gate gave, and how many of all
// passed two versions.
func (p *Press) Seen(v int) (answers, mixed int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.vs[v], len(p.mixed)
}

// Failed is what went wrong, a line for each request that failed.
func (p *Press) Failed() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.failed)
}

// Window is from the first answer that passed two versions to the last.
func (p *Press) Window() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.mixed) == 0 {
		return 0
	}
	slices.SortFunc(p.mixed, time.Time.Compare)
	return p.mixed[len(p.mixed)-1].Sub(p.mixed[0])
}

// Report is what ps saw, in one line.
func Report(name string, ps []*Press) string {
	var ws []time.Duration
	n, mixed, failed := 0, 0, 0
	for _, p := range ps {
		ws = append(ws, p.Window().Round(100*time.Microsecond))
		p.mu.Lock()
		n, mixed, failed = n+p.n, mixed+len(p.mixed), failed+len(p.failed)
		p.mu.Unlock()
	}
	slices.Sort(ws)
	return fmt.Sprintf("%s: %d rounds, %d requests, %d failed, %d mixed answers; a new version met an old one for %v (median %v)",
		name, len(ps), n, failed, mixed, ws, ws[len(ws)/2])
}

const goSource = `package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const version = @V@

var deps = []string{@GODEPS@}

type call struct {
	V     int  ` + "`json:\"v\"`" + `
	Mixed bool ` + "`json:\"mixed\"`" + `
}

func main() {
	xbin.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in call
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		out := call{V: version, Mixed: in.V != 0 && in.V != version}
		for _, d := range deps {
			b, _ := json.Marshal(call{V: version})
			res, err := xbin.Client().Post("http://xbin/api/"+d+"/w", "application/json", bytes.NewReader(b))
			if err != nil {
				http.Error(w, d+": "+err.Error(), 502)
				return
			}
			var got call
			err = json.NewDecoder(res.Body).Decode(&got)
			res.Body.Close()
			if err != nil || res.StatusCode != 200 {
				http.Error(w, fmt.Sprintf("%s: %d %v", d, res.StatusCode, err), 502)
				return
			}
			out.Mixed = out.Mixed || got.Mixed || got.V != version
		}
		json.NewEncoder(w).Encode(out)
	}))
}
`

const nodeSource = `const http = require('http');
const version = @V@, deps = @DEPS@;
const ask = (d) => new Promise((ok, no) => {
  const body = JSON.stringify({ v: version });
  const req = http.request({ socketPath: process.env.XBIN_GATEWAY, path: '/api/' + d + '/w', method: 'POST', agent: false,
    headers: { host: 'xbin', authorization: 'Bearer ' + process.env.XBIN_TOKEN, 'content-type': 'application/json', 'content-length': body.length } }, (res) => {
    let s = '';
    res.on('data', (c) => { s += c; }).on('end', () => (res.statusCode === 200 ? ok(JSON.parse(s)) : no(new Error(d + ': ' + res.statusCode + ' ' + s))));
  });
  req.on('error', (e) => no(new Error(d + ': ' + e.message)));
  req.end(body);
});
const srv = http.createServer((req, res) => {
  let s = '';
  req.on('data', (c) => { s += c; }).on('end', async () => {
    try {
      const inn = JSON.parse(s), got = await Promise.all(deps.map(ask));
      const mixed = (inn.v && inn.v !== version) || got.some((g) => g.mixed || g.v !== version);
      res.setHeader('content-type', 'application/json');
      res.end(JSON.stringify({ v: version, mixed: !!mixed }));
    } catch (e) { res.statusCode = 502; res.end(e.message); }
  });
});
srv.listen(process.env.XBIN_SOCKET);
process.on('SIGTERM', () => { srv.close(() => process.exit(0)); });
`

const pySource = `import http.client, json, os, signal, socket, threading, time
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingMixIn, UnixStreamServer

VERSION, DEPS = @V@, @DEPS@
hold = open("` + HoldFile + `").read().strip() if os.path.exists("` + HoldFile + `") else ""
while hold and not os.path.exists(hold):
    time.sleep(0.005)

class Gateway(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.connect(os.environ["XBIN_GATEWAY"])

def ask(d):
    c = Gateway("xbin")
    c.request("POST", "/api/" + d + "/w", json.dumps({"v": VERSION}), {"Authorization": "Bearer " + os.environ["XBIN_TOKEN"], "Content-Type": "application/json"})
    r = c.getresponse()
    s = r.read()
    c.close()
    if r.status != 200:
        raise Exception("%s: %d %s" % (d, r.status, s[:200]))
    return json.loads(s)

class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        q = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        code = 200
        try:
            got = [ask(d) for d in DEPS]
            mixed = bool(q.get("v")) and q["v"] != VERSION or any(g["mixed"] or g["v"] != VERSION for g in got)
            body = json.dumps({"v": VERSION, "mixed": bool(mixed)}).encode()
        except Exception as e:
            code, body = 502, str(e).encode()
        self.send_response(code)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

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
`
