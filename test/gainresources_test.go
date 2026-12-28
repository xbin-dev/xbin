//go:build integration

package test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// startProbe is a Python tile whose backend uses every resource it declares
// before it listens, as code that opens its database at its start does. A
// missing one ends it with KeyError: 'XBIN_RES_…'.
type startProbe struct {
	Marker string
	Res    map[string]string // name → type, each in scope.json and in uses
	Die    bool              // it exits once it has used them, never listening
}

// files are the probe's files, by their path in the tile.
func (p startProbe) files(tile string) map[string]string {
	res, uses := map[string]any{}, []map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(p.Res)) {
		res[name] = map[string]string{"type": p.Res[name]}
		uses = append(uses, map[string]string{"target": "res:" + tile + "/" + name, "role": "writer"})
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) + "\n" }
	files := map[string]string{
		"xbin.json":         js(map[string]any{"runtime": "python", "uses": uses}),
		"start.json":        js(map[string]any{"marker": p.Marker, "res": p.Res, "die": p.Die}),
		"backend/server.py": startProbeSource,
	}
	if p.Res != nil {
		files["scope.json"] = js(map[string]any{"resources": res})
	}
	return files
}

func (p startProbe) write(t *testing.T, ws, tile string) {
	t.Helper()
	files := p.files(tile)
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		must(t, saveIfChanged(filepath.Join(ws, filepath.FromSlash(tile), filepath.FromSlash(rel)), files[rel]))
	}
}

const startProbeSource = `import http.client, json, os, signal, socket, sqlite3, sys, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

START = json.load(open("start.json"))
MARKER = START["marker"]

class Gateway(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.connect(os.environ["XBIN_GATEWAY"])

def ask(method, path, body=None):
    c = Gateway("xbin")
    c.request(method, path, body, {"Authorization": "Bearer " + os.environ["XBIN_TOKEN"], "Content-Type": "application/json"})
    r = c.getresponse()
    return r.status, r.read()

def call(method, path, body=None):
    code, text = ask(method, path, body)
    if code != 200:
        sys.exit("%s %s answered %d: %s" % (method, path, code, text))
    return text

def use(name, typ):
    v = os.environ["XBIN_RES_" + name.upper()]
    if typ == "sqlite":
        db = sqlite3.connect(v)
        db.execute("create table if not exists t (v text)")
        db.execute("insert into t values (?)", (MARKER,))
        db.commit()
        return [r[0] for r in db.execute("select v from t order by rowid")]
    if typ == "filesystem":
        open(os.path.join(v, MARKER), "w").close()
        return sorted(os.listdir(v))
    if typ == "kv":
        call("PUT", "/api/xbin/kv/" + v + "/" + MARKER, "x")
        return json.loads(call("GET", "/api/xbin/kv/" + v + "/"))["keys"]
    if typ == "blob":
        call("PUT", "/api/xbin/blob/" + v + "/" + MARKER, "x")
        return json.loads(call("GET", "/api/xbin/blob/" + v + "/"))["entries"]
    if typ == "cron":
        call("PUT", "/api/xbin/cron/jobs", json.dumps({"name": name, "resource": v, "schedule": "@every 1h", "path": "/tick"}))
    if typ == "bus":
        call("PUT", "/api/xbin/bus/subscriptions", json.dumps({"name": name, "resource": v, "path": "/on"}))
        call("POST", "/api/xbin/bus/publish", json.dumps({"resource": v, "topic": "up", "data": MARKER}))
    return [MARKER]

def use_all():
    return {name: use(name, typ) for name, typ in sorted((START["res"] or {}).items())}

HAS = use_all()
SEEN = []
if START["die"]:
    sys.exit("this version dies at its start")

class Handler(BaseHTTPRequestHandler):
    def answer(self, code, body):
        self.send_response(code)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == "/v":
            return self.answer(200, MARKER.encode())
        if self.path == "/has":
            return self.answer(200, json.dumps(HAS).encode())
        if self.path == "/seen":
            return self.answer(200, json.dumps(SEEN).encode())
        self.answer(404, b"no such path")

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/publish":
            return self.answer(*ask("POST", "/api/xbin/bus/publish", body))
        if self.path == "/again":
            try:
                return self.answer(200, json.dumps(use_all()).encode())
            except (Exception, SystemExit) as e:
                return self.answer(500, repr(e).encode())
        SEEN.append(self.path)
        self.answer(200, b"{}")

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

// probeHas is what ref's start probe found in each of its resources once it
// had used them: the markers of the versions that used it, in order.
func (a dlAPI) probeHas(t *testing.T, ref string) map[string][]string {
	t.Helper()
	code, body := a.api("GET", ref, "/has", "")
	var has map[string][]string
	if code != 200 || json.Unmarshal([]byte(body), &has) != nil {
		t.Fatalf("%s's resources: %d %s", ref, code, body)
	}
	return has
}

// wantHas fails unless ref's resource name holds exactly the marks of versions.
func (a dlAPI) wantHas(t *testing.T, ref, name string, versions ...string) {
	t.Helper()
	if got := a.probeHas(t, ref)[name]; !slices.Equal(got, versions) {
		t.Errorf("%s's %s holds the marks of %v, want %v", ref, name, got, versions)
	}
}

// wantUsable fails unless ref's backend, as it runs, can still use each of
// its resources.
func (a dlAPI) wantUsable(t *testing.T, ref string) {
	t.Helper()
	if code, body := a.api("POST", ref, "/again", ""); code != 200 {
		t.Errorf("%s uses its resources once more: %d %s", ref, code, body)
	}
}

// wantRegs fails unless the cron jobs and bus subscriptions of tile's main
// are those named.
func (a dlAPI) wantRegs(t *testing.T, tile string, names ...string) {
	t.Helper()
	got := []string{}
	for _, route := range []string{"cron/jobs", "bus/subscriptions"} {
		code, body := a.do("GET", "/api/xbin/"+route, "")
		var out struct {
			Jobs, Subscriptions []struct{ Name, Component string }
		}
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("GET %s: %d %s", route, code, body)
		}
		for _, r := range append(out.Jobs, out.Subscriptions...) {
			if r.Component == tile {
				got = append(got, r.Name)
			}
		}
	}
	if !slices.Equal(got, names) {
		t.Errorf("%s's jobs and subscriptions: %v, want %v", tile, got, names)
	}
}

// refuses fails unless a deploy of what is saved at tile, which declares
// resource name with a type the running version can't share, ends with that
// reason, and tile's version runs on as the process it was, also after a
// restart, with everything it uses.
func (a dlAPI) refuses(t *testing.T, tile, name, marker string) {
	t.Helper()
	pid := backendPID(t, a, tile)
	if _, e := a.op(t, "live-reload/now", tile); e.Result != "failed" || !strings.Contains(e.Error, "res:"+tile+"/"+name) || !strings.Contains(e.Error, "a new name") {
		t.Errorf("a version that would take %s from the running one: %+v", name, e)
	}
	if now := backendPID(t, a, tile); now != pid || pid == 0 {
		t.Errorf("%s's process went from %d to %d", tile, pid, now)
	}
	a.wantUsable(t, tile)
	if _, e := a.op(t, "deploy", tile, "restart", true); e.Result != "ok" {
		t.Errorf("restarting %s after the refused deploy: %+v", marker, e)
	}
	a.waitAPI(t, tile, "/v", marker, 20*time.Second)
	a.wantUsable(t, tile)
}

// wantDelivery publishes on ref's own bus "abus" and waits until the
// subscription ref's probe made at its start got it.
func (a dlAPI) wantDelivery(t *testing.T, ref, tile string) {
	t.Helper()
	if code, b := a.api("POST", ref, "/publish", `{"resource":"res:`+tile+`/abus","topic":"now","data":1}`); code != 200 {
		t.Errorf("%s's publish: %d %s", ref, code, b)
	}
	if !waitFor(func() bool { _, b := a.api("GET", ref, "/seen", ""); return strings.Contains(b, "/on") }, 20*time.Second) {
		t.Errorf("%s's subscription, made at its start, gets no event", ref)
	}
}

// allKinds is one resource of every type, named after it.
func allKinds() map[string]string {
	return map[string]string{"asqlite": "sqlite", "afilesystem": "filesystem", "ablob": "blob", "akv": "kv", "acron": "cron", "abus": "bus"}
}

// pausedProbe writes probe p at tile, waits until it runs and pauses its live
// reload, so its main is pinned to p.
func pausedProbe(t *testing.T, d *isoDaemon, tile string, p startProbe) dlAPI {
	t.Helper()
	a := d.dl()
	p.write(t, d.WS, tile)
	a.waitAPI(t, tile, "/v", p.Marker, time.Minute)
	if _, e := a.op(t, "live-reload/pause", tile); e.Result != "ok" {
		t.Fatalf("pausing %s: %+v", tile, e)
	}
	return a
}

// ship saves probe p and ships it with one act (reload now, a deploy …),
// which must end ok with p answering.
func ship(t *testing.T, d *isoDaemon, tile string, p startProbe, route string, kv ...any) {
	t.Helper()
	a := d.dl()
	p.write(t, d.WS, tile)
	if _, e := a.op(t, route, tile, kv...); e.Result != "ok" {
		t.Fatalf("%s of %s, which declares %v: %s (%s) %s\n%s", route, p.Marker, p.Res, e.Result, e.Phase, e.Error, d.logTails())
	}
	a.waitAPI(t, tile, "/v", p.Marker, 20*time.Second)
}

// covers D440 D127n — a pinned main gains resources: a version that declares
// one more resource of each type, and uses it before it listens, starts at
// every way new code reaches a pinned main or a pinned deployment beside it.
// A version that dies leaves the running one as it is, and one that would take
// something from the running one isn't started.
func TestPinnedTileGainsResources(t *testing.T) {
	t.Parallel()
	if !gocryptfsAvailable() {
		t.Skip("no gocryptfs: the file-backed resources can't be made")
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_VAULT_PASSPHRASE=itest-gain"}})
	releaseMountsAtEnd(t, d)

	t.Run("reload now", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-now"
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: map[string]string{"db": "sqlite"}})
		res := allKinds()
		res["db"] = "sqlite"
		ship(t, d, tile, startProbe{Marker: "m2", Res: res}, "live-reload/now")
		for name := range allKinds() {
			a.wantHas(t, tile, name, "m2")
		}
		if has := a.probeHas(t, tile)["db"]; !slices.Contains(has, "m1") || has[len(has)-1] != "m2" {
			t.Errorf("the database both versions declare holds %v, want m1's rows before m2's", has)
		}
		a.wantDelivery(t, tile, tile)
	})

	t.Run("the first scope.json", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-first"
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1"})
		ship(t, d, tile, startProbe{Marker: "m2", Res: allKinds()}, "deploy")
		for name := range allKinds() {
			a.wantHas(t, tile, name, "m2")
		}
	})

	t.Run("a main that followed the work tree", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-live"
		a := d.dl()
		startProbe{Marker: "m1", Res: map[string]string{"db": "sqlite"}}.write(t, d.WS, tile)
		a.waitAPI(t, tile, "/v", "m1", time.Minute)
		if _, e := a.op(t, "add", tile, "deployment", "dev"); e.Result != "ok" { // a record: main goes on following
			t.Fatalf("adding dev: %+v", e)
		}
		res := allKinds()
		res["db"] = "sqlite"
		ship(t, d, tile, startProbe{Marker: "m2", Res: res}, "deploy")
		if a.state(t, tile).pinned("main") == "" {
			t.Error("the deploy left main following the work tree")
		}
		for name := range allKinds() {
			if has := a.probeHas(t, tile)[name]; len(has) == 0 || slices.ContainsFunc(has, func(m string) bool { return m != "m2" }) {
				t.Errorf("%s holds the marks of %v", name, has) // the save may have started m2 before the deploy did
			}
		}
	})

	t.Run("a version that dies", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-dies"
		db := map[string]string{"db": "sqlite"}
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: db})
		before, rows := backendPID(t, a, tile), a.probeHas(t, tile)["db"]
		more := allKinds()
		more["db"] = "sqlite"
		startProbe{Marker: "m2", Res: more, Die: true}.write(t, d.WS, tile)
		if _, e := a.op(t, "live-reload/now", tile); e.Result != "failed" || strings.Contains(e.Error, "XBIN_RES") {
			t.Fatalf("a version that dies at its start: %+v", e)
		}
		if code, v := a.api("GET", tile, "/v", ""); code != 200 || v != "m1" {
			t.Errorf("after the failed start %s answers %d %q, want m1", tile, code, v)
		}
		if pid := backendPID(t, a, tile); pid != before || pid == 0 {
			t.Errorf("main's process went from %d to %d: the running version was started again", before, pid)
		}
		a.wantUsable(t, tile)
		a.wantRegs(t, tile) // what the dead version registered is gone with it
		ship(t, d, tile, startProbe{Marker: "m3", Res: more}, "live-reload/now")
		a.wantHas(t, tile, "asqlite", "m2", "m3") // made for m2, and kept
		a.wantHas(t, tile, "db", append(rows, "m2", "m1", "m3")...)
		a.wantRegs(t, tile, "acron", "abus")
		a.wantDelivery(t, tile, tile)
	})

	t.Run("a changed type", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-type"
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: map[string]string{"data": "kv", "store": "sqlite"}})
		ship(t, d, tile, startProbe{Marker: "m2", Res: map[string]string{"data": "sqlite", "store": "kv"}}, "live-reload/now")
		a.wantHas(t, tile, "data", "m2")
		a.wantHas(t, tile, "store", "m2")
	})

	t.Run("a blob that becomes a directory", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-blob"
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: map[string]string{"pics": "blob"}})
		startProbe{Marker: "m2", Res: map[string]string{"pics": "filesystem"}, Die: true}.write(t, d.WS, tile)
		a.refuses(t, tile, "pics", "m1")
		ship(t, d, tile, startProbe{Marker: "m3", Res: map[string]string{"pics": "blob", "shots": "filesystem"}}, "live-reload/now")
		a.wantHas(t, tile, "pics", "m1", "m3")
		a.wantHas(t, tile, "shots", "m3")
	})

	t.Run("a container store that becomes a database", func(t *testing.T) {
		t.Parallel()
		if conf, _ := os.ReadFile("/etc/fuse.conf"); !slices.Contains(strings.Split(string(conf), "\n"), "user_allow_other") {
			t.Skip("/etc/fuse.conf has no user_allow_other line: a container store can't be mounted")
		}
		const tile = "apps/gain-store"
		a := d.dl()
		startProbe{Marker: "m1", Res: map[string]string{"store": "filesystem"}}.write(t, d.WS, tile)
		a.waitAPI(t, tile, "/v", "m1", time.Minute)
		if code, b := a.do("POST", "/api/xbin/grants", `{"from":"`+tile+`","target":"cap:containers","role":"writer"}`); code != 200 {
			t.Fatalf("granting cap:containers: %d %s", code, b)
		}
		if _, e := a.op(t, "live-reload/pause", tile); e.Result != "ok" {
			t.Fatalf("pausing: %+v", e)
		}
		a.waitAPI(t, tile, "/v", "m1", 20*time.Second)
		a.wantUsable(t, tile)
		startProbe{Marker: "m2", Res: map[string]string{"store": "sqlite"}, Die: true}.write(t, d.WS, tile)
		a.refuses(t, tile, "store", "m1")
	})

	t.Run("a removed one, and back", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-back"
		both := map[string]string{"db": "sqlite", "old": "sqlite", "keys": "kv"}
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: both})
		rows := a.probeHas(t, tile)["old"]
		ship(t, d, tile, startProbe{Marker: "m2", Res: map[string]string{"db": "sqlite"}}, "live-reload/now")
		if _, there := a.probeHas(t, tile)["old"]; there {
			t.Error("m2 has a resource it doesn't declare")
		}
		if _, e := a.op(t, "rollback", tile); e.Result != "ok" {
			t.Fatalf("rolling back to the version that had it: %+v\n%s", e, d.logTails())
		}
		a.waitAPI(t, tile, "/v", "m1", 20*time.Second)
		a.wantHas(t, tile, "old", append(rows, "m1")...)
	})

	t.Run("a save that drops a use", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-kept"
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: map[string]string{"db": "sqlite", "keys": "kv"}})
		startProbe{Marker: "m2", Res: map[string]string{}}.write(t, d.WS, tile)
		if !waitFor(func() bool { s := a.state(t, tile); return s.WorkTree != nil && s.WorkTree.Changed > 0 }, 15*time.Second) {
			t.Fatal("the work tree's change was never seen")
		}
		if _, e := a.op(t, "deploy", tile, "restart", true); e.Result != "ok" {
			t.Fatalf("restarting the pinned version after a save dropped its resources: %+v\n%s", e, d.logTails())
		}
		if v := a.probeHas(t, tile)["db"]; len(v) < 2 {
			t.Errorf("the restarted version's database holds %v", v)
		}
	})

	t.Run("beside the primary, then promoted", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-dev"
		db := map[string]string{"db": "sqlite"}
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: db})
		if _, e := a.op(t, "add", tile, "deployment", "dev"); e.Result != "ok" {
			t.Fatalf("adding dev: %+v", e)
		}
		a.waitAPI(t, tile+"+dev", "/v", "m1", 20*time.Second)
		res := allKinds()
		res["db"] = "sqlite"
		startProbe{Marker: "m2", Res: res}.write(t, d.WS, tile)
		if _, e := a.op(t, "deploy", tile, "deployment", "dev"); e.Result != "ok" {
			t.Fatalf("a deploy of m2 onto dev: %+v\n%s", e, d.logTails())
		}
		a.waitAPI(t, tile+"+dev", "/v", "m2", 20*time.Second)
		for name := range allKinds() {
			a.wantHas(t, tile+"+dev", name, "m2")
		}
		a.wantDelivery(t, tile+"+dev", tile) // a bus only dev declares
		if v, _ := a.probeHas(t, tile)["akv"]; v != nil {
			t.Errorf("main has dev's resource: %v", v)
		}
		if _, e := a.op(t, "promote", tile, "from", "dev", "to", "main"); e.Result != "ok" {
			t.Fatalf("promoting dev to main: %+v\n%s", e, d.logTails())
		}
		a.waitAPI(t, tile, "/v", "m2", 20*time.Second)
		for name := range allKinds() {
			a.wantHas(t, tile, name, "m2")
		}
	})

	t.Run("a protected main", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/gain-guard"
		a := pausedProbe(t, d, tile, startProbe{Marker: "m1", Res: map[string]string{"db": "sqlite"}})
		if ans := a.mustPost(t, "protect", dlBody(tile, "on", true)); ans.Deploy != nil {
			a.settle(t, tile, ans)
		}
		res := allKinds()
		res["db"] = "sqlite"
		startProbe{Marker: "m2", Res: res}.write(t, d.WS, tile)
		if _, e := a.op(t, "add", tile, "deployment", "dev"); e.Result != "ok" {
			t.Fatalf("adding dev: %+v", e)
		}
		st := a.state(t, tile)
		if _, e := a.op(t, "promote", tile, "from", "dev", "to", "main", "expect", st.pinned("dev"), "seq", st.Seq); e.Result != "ok" {
			t.Fatalf("a reviewed promote onto a protected main: %+v\n%s", e, d.logTails())
		}
		a.waitAPI(t, tile, "/v", "m2", 20*time.Second)
		for name := range allKinds() {
			a.wantHas(t, tile, name, "m2")
		}
	})
}

// covers D440 — a sealed vault: a version that declares its tile's first
// encrypted resource isn't started, with that reason, and the running one
// goes on; unsealed, it starts.
func TestPinnedTileGainsResourceSealed(t *testing.T) {
	t.Parallel()
	if !gocryptfsAvailable() {
		t.Skip("no gocryptfs: the file-backed resources can't be made")
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_VAULT_PASSPHRASE=itest-gain"}})
	releaseMountsAtEnd(t, d)
	const tile = "apps/gain-sealed"
	a := pausedProbe(t, d, tile, startProbe{Marker: "m1"})
	if code, b := a.do("POST", "/api/xbin/vault-seal", ""); code != 200 {
		t.Fatalf("sealing: %d %s", code, b)
	}
	startProbe{Marker: "m2", Res: map[string]string{"db": "sqlite"}}.write(t, d.WS, tile)
	_, e := a.op(t, "live-reload/now", tile)
	if e.Result != "failed" || !strings.Contains(e.Error, "the vault is sealed") || !strings.Contains(e.Error, "res:"+tile+"/db") {
		t.Fatalf("a version with a first database, the vault sealed: %+v", e)
	}
	if code, v := a.api("GET", tile, "/v", ""); code != 200 || v != "m1" {
		t.Errorf("%s answers %d %q, want m1", tile, code, v)
	}
	if code, b := a.do("POST", "/api/xbin/vault-unseal", `{"passphrase":"itest-gain"}`); code != 200 {
		t.Fatalf("unsealing: %d %s", code, b)
	}
	if _, e := a.op(t, "live-reload/now", tile); e.Result != "ok" {
		t.Fatalf("the same version, unsealed: %+v\n%s", e, d.logTails())
	}
	a.waitAPI(t, tile, "/v", "m2", 20*time.Second)
	a.wantHas(t, tile, "db", "m2")
}

// covers D440 — the vault sealed: a paused tile whose database a save renamed,
// and a deployment with a database only its own code has, are stopped by the
// seal, held with that reason, and back by themselves once it is unsealed;
// the same after xbind starts sealed, asked before the unseal.
func TestPinnedTileHeldByWhatItsCodeUses(t *testing.T) {
	t.Parallel()
	if !gocryptfsAvailable() {
		t.Skip("no gocryptfs: the file-backed resources can't be made")
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_VAULT_PASSPHRASE=itest-gain"}})
	releaseMountsAtEnd(t, d)
	const renamed, beside = "apps/hold-renamed", "apps/hold-dev"
	a := pausedProbe(t, d, renamed, startProbe{Marker: "m1", Res: map[string]string{"db": "sqlite"}})
	startProbe{Marker: "m2", Res: map[string]string{"store": "sqlite"}}.write(t, d.WS, renamed)

	pausedProbe(t, d, beside, startProbe{Marker: "m1", Res: map[string]string{}})
	if _, e := a.op(t, "add", beside, "deployment", "dev"); e.Result != "ok" {
		t.Fatalf("adding dev: %+v", e)
	}
	startProbe{Marker: "m2", Res: map[string]string{"extra": "sqlite"}}.write(t, d.WS, beside)
	if _, e := a.op(t, "deploy", beside, "deployment", "dev"); e.Result != "ok" {
		t.Fatalf("a deploy of m2 onto dev: %+v\n%s", e, d.logTails())
	}
	startProbe{Marker: "m3", Res: map[string]string{}}.write(t, d.WS, beside) // the work tree went on without it
	for _, tile := range []string{renamed, beside} {
		if !waitFor(func() bool { s := a.state(t, tile); return s.WorkTree != nil && s.WorkTree.Changed > 0 }, 15*time.Second) {
			t.Fatalf("%s: the work tree's change was never seen", tile)
		}
	}

	refs := map[string]string{renamed: "m1", beside + "+dev": "m2"}
	held := func(when string) {
		t.Helper()
		for ref, why := range map[string]string{renamed: "and the vault is sealed", beside + "+dev": "is not enabled"} {
			if code, b := a.api("GET", ref, "/v", ""); code != 502 || !strings.Contains(b, why) {
				t.Errorf("%s, %s answers %d %s, want it held", when, ref, code, b)
			}
		}
	}
	unseal := func() {
		t.Helper()
		if code, b := a.do("POST", "/api/xbin/vault-unseal", `{"passphrase":"itest-gain"}`); code != 200 {
			t.Fatalf("unsealing: %d %s", code, b)
		}
		for ref, marker := range refs {
			a.waitAPI(t, ref, "/v", marker, 20*time.Second)
			a.wantUsable(t, ref)
		}
	}
	for ref, marker := range refs {
		a.waitAPI(t, ref, "/v", marker, 20*time.Second)
	}
	if code, b := a.do("POST", "/api/xbin/vault-seal", ""); code != 200 {
		t.Fatalf("sealing: %d %s", code, b)
	}
	held("sealed")
	unseal()

	d.stop(t)
	d.opts.Env = []string{"XBIN_VAULT_PASSPHRASE="}
	d.start(t)
	a = d.dl()
	held("started sealed")
	unseal()
}

// covers D440 D288 — an imported tile's update that brings its first
// resources, and one more later: each version starts with what it declares,
// though the running one, whose xbin.json says what the tile uses, has never
// heard of it.
func TestImportedTileGainsResources(t *testing.T) {
	t.Parallel()
	if !gocryptfsAvailable() {
		t.Skip("no gocryptfs: the file-backed resources can't be made")
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_VAULT_PASSPHRASE=itest-gain"}})
	releaseMountsAtEnd(t, d)
	srv := gittest.NewServer(t, gittest.Options{})
	x := &impFx{d: d, a: d.dl(), repo: srv.Repo(t, "acme/tiles")}
	allowPrivateHosts(t, x.a)
	commit := func(p startProbe) string {
		files := map[string]string{}
		for rel, content := range p.files(impTile) {
			files["calendar/"+rel] = content
		}
		return x.repo.Commit(t, files, gittest.Msg(p.Marker))
	}
	commit(startProbe{Marker: "v1"})
	code, body := x.a.do("POST", "/api/xbin/imports", `{"source":"`+x.repo.URL+`/calendar","path":"`+impTile+`","policy":{"mode":"auto","wait":"0s"}}`)
	var out struct{ Deploy int64 }
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil || out.Deploy == 0 {
		t.Fatalf("POST /imports: %d %s", code, body)
	}
	if e := x.deploy(t, out.Deploy); e.Result != "ok" {
		t.Fatalf("the import's first deploy: %+v", e)
	}
	x.serves(t, "v1", time.Minute)
	more := allKinds()
	more["second"] = "sqlite"
	for i, res := range []map[string]string{allKinds(), more} {
		p := startProbe{Marker: fmt.Sprintf("v%d", i+2), Res: res}
		it := x.checkFor(t, commit(p))
		if it.Deploy == 0 {
			t.Fatalf("a check after a push started no install: %s", it.raw)
		}
		if e := x.deploy(t, it.Deploy); e.Result != "ok" {
			t.Fatalf("the update to %s, which declares %v: %+v\n%s", p.Marker, res, e, d.logTails())
		}
		x.serves(t, p.Marker, time.Minute)
	}
	x.a.wantHas(t, impTile, "asqlite", "v2", "v3")
	x.a.wantHas(t, impTile, "second", "v3")
}
