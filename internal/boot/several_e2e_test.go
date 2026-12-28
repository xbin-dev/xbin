package boot

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// A family is six tiles that share one API: a gate people write through
// calls orders and mail, orders calls stock and prices, mail calls log. Each
// version of a service says its number in every call it makes and answers
// whether a call anywhere beneath it met another number, so a request that
// passed a new version and an old one says so.
var famDeps = map[string][]string{
	"apps/fam-gate": {"apps/fam-orders", "apps/fam-mail"}, "apps/fam-orders": {"apps/fam-stock", "apps/fam-prices"},
	"apps/fam-mail": {"apps/fam-log"}, "apps/fam-stock": nil, "apps/fam-prices": nil, "apps/fam-log": nil,
}

// famRuntime: two of each.
var famRuntime = map[string]string{"apps/fam-gate": "node", "apps/fam-log": "node", "apps/fam-orders": "go", "apps/fam-prices": "go",
	"apps/fam-stock": "python", "apps/fam-mail": "python"}

// famHold is the file fam-stock's new version waits for before it listens:
// the test's to open.
const famHold = "start-gate.txt"

func famTiles() []string { return slices.Sorted(maps.Keys(famDeps)) }

// famSource is tile's backend of version v.
func famSource(tile string, v int) (rel, body string) {
	deps, _ := json.Marshal(append([]string{}, famDeps[tile]...))
	fill := strings.NewReplacer("@V@", strconv.Itoa(v), "@DEPS@", string(deps), "@GODEPS@", strings.Trim(string(deps), "[]"))
	switch famRuntime[tile] {
	case "go":
		return "backend/main.go", fill.Replace(famGo)
	case "node":
		return "backend/server.js", fill.Replace(famNode)
	}
	return "backend/server.py", fill.Replace(famPy)
}

const famGo = `package main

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

const famNode = `const http = require('http');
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

const famPy = `import http.client, json, os, signal, socket, threading, time
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingMixIn, UnixStreamServer

VERSION, DEPS = @V@, @DEPS@
hold = open("` + famHold + `").read().strip() if os.path.exists("` + famHold + `") else ""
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

// family makes the six tiles in version 1, lets them call each other, and
// starts them.
func (x *holdE2E) family(t *testing.T) {
	t.Helper()
	letGo := x.st.watcher.Hold() // each tile whole, not file by file
	for _, tile := range famTiles() {
		rel, body := famSource(tile, 1)
		x.write(t, tile, rel, body)
		uses := []map[string]string{}
		for _, d := range famDeps[tile] {
			uses = append(uses, map[string]string{"target": d, "role": "writer"})
		}
		man, _ := json.Marshal(map[string]any{"runtime": famRuntime[tile], "uses": uses, "expose": map[string]any{"roles": []string{"writer"}}})
		if famRuntime[tile] == "go" {
			x.write(t, tile, "go.mod", "module "+filepath.Base(tile)+"\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n")
		}
		x.write(t, tile, "xbin.json", string(man))
	}
	letGo()
	x.waitFor(t, "the family to be registered", func() bool {
		for _, tile := range famTiles() {
			if _, ok := x.st.Reg.Component(tile); !ok {
				return false
			}
		}
		return true
	})
	for from, deps := range famDeps {
		for _, d := range deps {
			if code, b := x.post(t, "/api/xbin/grants", map[string]string{"from": from, "target": d, "role": "writer"}); code != 200 {
				t.Fatalf("grant %s → %s: %d %s", from, d, code, b)
			}
		}
	}
	x.settle(t)
	var last string
	if !x.poll(3*time.Minute, func() bool { // the first Go build is of the whole standard library
		code, b := x.post(t, "/api/apps/fam-gate/w", map[string]int{"n": 1})
		last = fmt.Sprintf("%d %s", code, b)
		return code == 200 && strings.Contains(string(b), `"v":1`)
	}) {
		t.Fatalf("the family never answered: %s", last)
	}
	x.settle(t)
}

// press is what people saw of the family while they wrote through its gate.
type press struct {
	stop chan struct{}
	wg   sync.WaitGroup

	mu     sync.Mutex
	n      int
	failed []string
	mixed  []time.Time // when an answer came that had passed two versions
	vs     map[int]int // answers by the gate's version
}

func (x *holdE2E) write8(t *testing.T) *press {
	p := &press{stop: make(chan struct{}), vs: map[int]int{}}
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
				res, err := client.Post(x.base+"/api/apps/fam-gate/w", "application/json", strings.NewReader(`{"n":1}`))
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
					if res.StatusCode != 200 || rerr != nil || json.Unmarshal(b, &out) != nil {
						what = fmt.Sprintf("%d %s %v", res.StatusCode, b, rerr)
					}
				}
				p.mu.Lock()
				p.n++
				if what != "" {
					p.failed = append(p.failed, what)
				} else {
					p.vs[out.V]++
					if out.Mixed {
						p.mixed = append(p.mixed, at)
					}
				}
				p.mu.Unlock()
				time.Sleep(time.Millisecond)
			}
		}()
	}
	return p
}

func (p *press) end() *press { close(p.stop); p.wg.Wait(); return p }

// window is from the first mixed answer to the last.
func (p *press) window() time.Duration {
	if len(p.mixed) == 0 {
		return 0
	}
	slices.SortFunc(p.mixed, time.Time.Compare)
	return p.mixed[len(p.mixed)-1].Sub(p.mixed[0])
}

// held holds or lets go of tiles for session id: all in one step, or, as
// before there were sessions on several, one by one.
func (x *holdE2E) hold(id string, oneByOne, on bool, tiles ...string) {
	var all []term.HeldTile
	for _, tile := range tiles {
		all = append(all, term.HeldTile{Tile: tile, Ref: "ref-" + tile})
	}
	if !oneByOne {
		x.st.Term.TurnHold(id, all, on)
		return
	}
	for _, h := range all {
		x.st.Term.TurnHold(id, []term.HeldTile{h}, on)
	}
}

// covers D441 — a session's tiles go live together: six backends (Go, Node,
// Python) change the API they share in one turn, while people write through
// the first without a pause. Until the last new version is up everybody is
// served by the old ones, and no request fails or passes both; then all take
// over. The slowest is held back by the test, so the order is exact.
//
// XBIN_SEVERAL_ROUNDS=20 runs that many rounds, half of them once more with
// the tiles let go one by one, and logs how long new versions met old ones
// in both.
func TestSeveralTilesGoLiveTogether(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and builds six backends")
	}
	for _, b := range []string{"python3", "node", "go"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("no %s", b)
		}
	}
	x := bootHold(t)
	if out, err := exec.Command("go", "env", "GOCACHE").Output(); err == nil { // else each run compiles the standard library
		_ = os.Remove(filepath.Join(x.ws, ".xbin", "cache", "go-build"))
		if err := os.Symlink(strings.TrimSpace(string(out)), filepath.Join(x.ws, ".xbin", "cache", "go-build")); err != nil {
			t.Fatal(err)
		}
	}
	x.family(t)
	rounds, measure := 2, false
	if n, err := strconv.Atoi(os.Getenv("XBIN_SEVERAL_ROUNDS")); err == nil {
		rounds, measure = n, true
	}
	v := 1
	change := func(oneByOne bool) *press {
		v++
		mark := x.mark()
		p := x.write8(t)
		id := fmt.Sprintf("s%d", v)
		x.hold(id, oneByOne, true, famTiles()...)
		up := x.gate(t)
		if !oneByOne {
			x.write(t, "apps/fam-stock", famHold, up.path)
		}
		for _, tile := range famTiles() {
			rel, body := famSource(tile, v)
			x.write(t, tile, rel, body)
		}
		for _, tile := range famTiles() {
			x.waitHold(t, tile, map[bool]int{true: 2, false: 1}[tile == "apps/fam-stock" && !oneByOne])
		}
		x.hold(id, oneByOne, false, famTiles()...)
		if !oneByOne {
			for _, tile := range famTiles() {
				if tile != "apps/fam-stock" {
					x.waitFor(t, tile+"'s new version to wait", func() bool { return x.st.Run.PrimaryState(tile) == "starting" && x.st.Run.WaitsTogether(tile) })
				}
			}
			for _, tile := range famTiles() {
				if n, r := x.count(mark, "build-ok", tile), x.count(mark, "reload", tile); n+r != 0 {
					t.Errorf("%s took over (%d) or reloaded (%d) before fam-stock was up", tile, n, r)
				}
			}
			p.mu.Lock()
			if p.vs[v] != 0 || len(p.mixed) != 0 {
				t.Errorf("before the switch %d answers of the new version, %d mixed", p.vs[v], len(p.mixed))
			}
			p.mu.Unlock()
			up.open(t)
		}
		x.waitFor(t, "every tile to take over", func() bool {
			for _, tile := range famTiles() {
				if x.count(mark, "build-ok", tile) == 0 {
					return false
				}
			}
			return true
		})
		x.settle(t)
		p.end()
		for _, tile := range famTiles() {
			if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n != 1 || r != 1 {
				t.Errorf("%s: %d builds and %d reloads, want one each", tile, n, r)
			}
		}
		if !oneByOne {
			last := 0
			for _, tile := range famTiles() {
				last = max(last, x.index(mark, "build-ok", tile))
			}
			for _, tile := range famTiles() {
				if i := x.index(mark, "reload", tile); i < last {
					t.Errorf("%s's pages reloaded before every tile had taken over", tile)
				}
			}
		}
		for i, f := range p.failed {
			if !oneByOne && i < 5 {
				t.Errorf("a request failed: %s", f)
			}
		}
		if code, b := x.post(t, "/api/apps/fam-gate/w", map[string]int{"n": 1}); code != 200 || !strings.Contains(string(b), fmt.Sprintf(`"v":%d`, v)) || !strings.Contains(string(b), `"mixed":false`) && !strings.Contains(string(b), `"mixed": false`) {
			t.Errorf("after the switch: %d %s", code, b)
		}
		return p
	}
	report := func(name string, ps []*press) {
		var ws []time.Duration
		n, mixed, failed := 0, 0, 0
		for _, p := range ps {
			ws = append(ws, p.window().Round(100*time.Microsecond))
			n, mixed, failed = n+p.n, mixed+len(p.mixed), failed+len(p.failed)
		}
		slices.Sort(ws)
		t.Logf("%s: %d rounds, %d requests, %d failed, %d mixed answers; a new version met an old one for %v (median %v)", name, len(ps), n, failed, mixed, ws, ws[len(ws)/2])
	}
	var together, apart []*press
	for range rounds {
		together = append(together, change(false))
	}
	report("together", together)
	if measure {
		for range max(rounds/2, 1) {
			apart = append(apart, change(true))
		}
		report("one by one", apart)
	}
}

// openSeveral opens a fake-agent session on tiles, the first first.
func (x *holdE2E) openSeveral(t *testing.T, tiles ...string) string {
	t.Helper()
	info, code, err := x.st.Term.OpenAgentWith(auth.Principal{Owner: true}, term.AgentOpen{Cwd: tiles[0], Tiles: tiles, Provider: "fake", Mode: "yolo"})
	if err != nil {
		t.Fatalf("open on %v: %d %v", tiles, code, err)
	}
	if !slices.Equal(info.Tiles, tiles) {
		t.Fatalf("the session has %v, want %v", info.Tiles, tiles)
	}
	x.waitFor(t, "the session to be idle", func() bool {
		i, ok := x.st.Term.Info(info.ID)
		return ok && i.Status == agent.StatusIdle
	})
	t.Cleanup(func() { x.st.Term.Kill(info.ID) })
	return info.ID
}

// toldBy is what went into session id from sender since mark.
func (x *holdE2E) toldBy(mark int, id, sender string) (out []string) {
	for _, e := range x.since(mark) {
		if ae, ok := session(e, id); ok && ae.Type == agent.EvMessageDelta {
			if d := evData(ae); d["role"] == "user" && d["from"] == sender {
				s, _ := d["text"].(string)
				out = append(out, s)
			}
		}
	}
	return out
}

// covers D441 — a coding agent's session on three tiles, end to end: what it
// writes goes live together at its turn's end, what doesn't start is told to
// it by xbind, its own requests and tile_build see all it wrote.
func TestSeveralTilesSession(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)
	three := func(t *testing.T, name string) (a, b, c string) {
		a, b, c = "apps/"+name+"-a", "apps/"+name+"-b", "apps/"+name+"-c"
		for _, tile := range []string{a, b, c} {
			x.pyTile(t, tile, "v0")
		}
		return a, b, c
	}
	in := func(tile string) string { return `"$XBIN_WORKSPACE/` + tile + `"` }

	t.Run("a turn's tiles go live together, and the agent is told of the one that doesn't", func(t *testing.T) {
		t.Parallel()
		a, b, c := three(t, "sv-turn")
		id := x.openSeveral(t, a, b, c)
		mark := x.mark()
		g := x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > "+in(a)+"/marker.txt; printf v1 > "+in(b)+"/marker.txt; printf 'raise SystemExit(\"no table\")' > "+in(c)+"/backend/server.py; "+g.wait)
		for _, tile := range []string{a, b, c} {
			x.waitHold(t, tile, 1)
			if st := x.st.turnHold.StatusOf(tile); st.Tiles != 3 {
				t.Errorf("%s says the session has %d tiles", tile, st.Tiles)
			}
		}
		g.open(t)
		x.waitFor(t, "xbind's message", func() bool { return len(x.toldBy(mark, id, term.FromXbin)) == 1 })
		x.turnEnds(t, id, 2) // its turn's end, and the end of the one xbind started
		x.settle(t)
		told := x.toldBy(mark, id, term.FromXbin)
		if len(told) != 1 || !strings.Contains(told[0], "except in "+c+".") || !strings.Contains(told[0], c+" doesn't start; its version from before serves on, beside the new versions of the others.") || !strings.Contains(told[0], "no table") {
			t.Fatalf("told %q", told)
		}
		x.served(t, a, "v1")
		x.served(t, b, "v1")
		x.served(t, c, "v0")
		failed := x.index(mark, "build-error", c)
		for _, tile := range []string{a, b, c} {
			if n := x.count(mark, "reload", tile); n != 1 {
				t.Errorf("%s reloaded %d times", tile, n)
			}
			if tile != c && (x.index(mark, "build-ok", tile) < failed || x.count(mark, "build-ok", tile) != 1) {
				t.Errorf("%s took over before %s had failed", tile, c)
			}
		}
	})

	t.Run("a request to one tile builds all of them first", func(t *testing.T) {
		t.Parallel()
		a, b, _ := three(t, "sv-first")
		id := x.openSeveral(t, a, b)
		mark := x.mark()
		g1, g2 := x.gate(t), x.gate(t)
		tok := `$(python3 -c 'import json,os; print(json.loads(os.environ["XBIN_TILES"])["` + b + `"])')`
		x.prompt(t, id, "fakeacp-steps: printf v1 > "+in(a)+"/marker.txt; printf v1 > "+in(b)+"/marker.txt; "+g1.wait+
			` ||| curl -s -D - -H "Authorization: Bearer `+tok+`" "$XBIN_URL/api/`+b+`/"; `+g2.wait)
		x.waitHold(t, a, 1)
		x.waitHold(t, b, 1)
		g1.open(t)
		x.waitFor(t, "both builds", func() bool { return x.count(mark, "build-ok", a) == 1 && x.count(mark, "build-ok", b) == 1 })
		x.served(t, a, "v1") // while the turn runs
		g2.open(t)
		x.turnEnds(t, id, 1)
		x.settle(t)
		said := x.said(id)
		if !strings.Contains(said, "tiles="+a+","+b) || !strings.HasSuffix(strings.TrimSpace(said), "v1") {
			t.Errorf("its request was answered with %q", said)
		}
		if n := x.count(mark, "build-start", a) + x.count(mark, "build-start", b); n != 2 {
			t.Errorf("%d builds, want one of each", n)
		}
		if told := x.toldBy(mark, id, term.FromXbin); len(told) != 0 {
			t.Errorf("told %q", told)
		}
	})

	t.Run("tile_build and tile_status", func(t *testing.T) {
		t.Parallel()
		a, b, c := three(t, "sv-tool")
		id := x.openSeveral(t, a, b, c)
		mark := x.mark()
		x.hold("other", false, true, a, b, c) // the saves wait for the call
		x.write(t, a, "marker.txt", "v1")
		x.write(t, c, "marker.txt", "v1") // taken in by the watcher or not: the call waits for them
		text := x.door(t, id, "tile_build", `{}`)
		for _, want := range []string{"Built and reloaded together", "  " + a + ": generation ", "  " + c + ": generation ", "Nothing saved since their last build: " + b + ".", "2 agent sessions work on " + a} {
			if !strings.Contains(text, want) {
				t.Errorf("tile_build: no %q in %q", want, text)
			}
		}
		x.served(t, a, "v1")
		x.served(t, c, "v1")
		if n := x.count(mark, "build-start", b); n != 0 {
			t.Errorf("%s was built %d times with nothing saved in it", b, n)
		}
		x.write(t, b, "marker.txt", "v1")
		x.waitHold(t, b, 1)
		text = x.door(t, id, "tile_status", `{}`)
		for _, want := range []string{"This session's 3 tiles:", a, b, c, "1 file(s) wait"} {
			if !strings.Contains(text, want) {
				t.Errorf("tile_status: no %q in %q", want, text)
			}
		}
		text = x.door(t, id, "tile_build", `{"tile":"`+b+`"}`)
		if !strings.Contains(text, "Built and reloaded "+b+": generation") {
			t.Errorf("tile_build of one: %q", text)
		}
		text = x.door(t, id, "tile_logs", `{"tile":"`+b+`","filter":"started"}`)
		if !strings.Contains(text, "started v1") {
			t.Errorf("tile_logs of the second: %q", text)
		}
		if text := x.door(t, id, "tile_logs", `{"tile":"apps/sv-turn-a"}`); !strings.Contains(text, "isn't one of this session's tiles") {
			t.Errorf("tile_logs of another's: %q", text)
		}
		x.hold("other", false, false, a, b, c)
	})
}
