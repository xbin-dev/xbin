//go:build linux && integration

package isolated

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/volproc"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

const (
	vlTile  = "apps/last"       // has files and pictures
	vlSide  = "apps/last/side"  // a second tile of its scope, which has a tile sandbox
	vlTeam  = "apps/last-team"  // ["user", "global"]; its files are shared by all its people
	vlArch  = "apps/last-arch"  // an archiver that takes a bit of an archive whenever it is asked how far it is
	vlClock = "apps/last-clock" // its volume closes when the time has run out for the others'
)

// vlSource writes the next number into a file of its own every 20 ms, through to
// the disk, and says when it is stopped how many it wrote. GET / says so, too;
// /check looks at the files of all who write, and /xbin asks xbind in its name.
const vlSource = `import http.client, json, os, signal, socket, threading, time, urllib.parse
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingMixIn, UnixStreamServer

FILES = os.environ["XBIN_RES_FILES"]
WHO = os.environ.get("XBIN_PARTITION", "side").replace(":", "-")
DONE = {"wrote": 0, "failed": 0, "why": ""}

def write():
    name = os.path.join(FILES, "%s-%f" % (WHO, time.time()))
    n = 0
    while True:
        n += 1
        try:
            with open(name, "a") as f:
                f.write("%d\n" % n)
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

def check():
    out = {}
    for name in os.listdir(FILES):
        with open(os.path.join(FILES, name)) as f:
            lines = f.read().split("\n")[:-1]
        out[name] = [n for n, line in enumerate(lines, 1) if line != str(n)][:1]
    return out

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        u = urllib.parse.urlparse(self.path)
        if u.path == "/xbin":
            q = dict(urllib.parse.parse_qsl(u.query))
            c = http.client.HTTPConnection("xbin", timeout=120)
            c.sock = socket.socket(socket.AF_UNIX)
            c.sock.connect(os.environ["XBIN_GATEWAY"])
            c.request(q["method"], q["path"], self.rfile.read(int(self.headers.get("Content-Length") or 0)),
                      {"Authorization": "Bearer " + os.environ["XBIN_TOKEN"], "Content-Type": "application/json"})
            a = c.getresponse()
            self.answer(a.status, a.read())
        else:
            self.answer(200, json.dumps(check() if u.path == "/check" else DONE).encode())

    do_POST = do_GET

    def answer(self, status, body):
        self.send_response(status)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass

class Server(ThreadingMixIn, UnixStreamServer):
    daemon_threads = True

    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)

signal.signal(signal.SIGTERM, end)
threading.Thread(target=write, daemon=True).start()
Server(os.environ["XBIN_SOCKET"], Handler).serve_forever()
`

// vlArchSource is an archiver that takes 256 KiB of an archive for each GET /got,
// which says how much it has taken in all. After /got?quick=1 it takes what comes,
// until /got?quick=0.
const vlArchSource = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	var got atomic.Int64
	var quick atomic.Bool
	step := make(chan bool, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /archive/{key}", func(w http.ResponseWriter, r *http.Request) {
		var size, n int64
		for err := error(nil); err == nil; size += n {
			if !quick.Load() {
				<-step
			}
			n, err = io.CopyN(io.Discard, r.Body, 256<<10)
			got.Add(n)
		}
		json.NewEncoder(w).Encode(map[string]any{"version": "v1", "size": size})
	})
	mux.HandleFunc("GET /archive/{key}/versions", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "{\"versions\":[]}") })
	mux.HandleFunc("GET /got", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("quick"); q != "" {
			quick.Store(q == "1")
		}
		select {
		case step <- true:
		default:
		}
		fmt.Fprint(w, got.Load())
	})
	xbin.Serve(mux)
}
`

// vlUser is one of those who have volumes for a while.
type vlUser struct {
	who   string
	has   []string   // the volumes: files and pics of vlTile, team of vlTeam
	begin func()     // is at work when it returns
	end   func()     // has nothing any more when it returns
	done  func() int // how far its work is: more each time, while it is at work
	works bool
}

// Everybody who can have a volume has it here at the same time: a backend, a
// second tile of its scope, a tile sandbox, a slow download, a backup, a person's
// instance on a shared resource. Then all but one stop, each of them being the one
// once, and the time runs out after which a volume is unmounted that nobody has.
// The one's volumes stay as they are, served by the same gocryptfs, and the others
// are unmounted; and everybody begins again while it is at work. No write fails,
// nobody reads anything wrong, and no volume is ever served twice.
func TestAVolumeStaysWithItsLastUser(t *testing.T) {
	t.Parallel()
	a := xbindtest.Require(t)
	if a.Gocryptfs == "" {
		xbindtest.Skip(t, "no gocryptfs: a tile's files can't be mounted")
	}
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault", "XBIN_VOLUME_IDLE=300ms"}})
	e := &psEnv{d: d, sess: map[string]string{}, frames: map[string]xbindtest.Header{}}
	e.addPerson(t, "alice", "user")
	e.addPerson(t, "carol", "admin")

	files := func(tile string) string { return `{"target":"res:` + tile + `/files","role":"writer"}` }
	for tile, content := range map[string]map[string]string{
		vlTile: {"backend/server.py": vlSource, "xbin.json": `{"runtime":"python","uses":[` + files(vlTile) + `]}`,
			"scope.json": `{"resources":{"files":{"type":"filesystem"},"pics":{"type":"blob"}}}`},
		vlSide: {"backend/server.py": vlSource, "xbin.json": `{"runtime":"python","uses":[` + files(vlTile) + `,{"target":"cap:sandboxes","role":"use"}]}`},
		vlTeam: {"backend/server.py": vlSource, "xbin.json": `{"runtime":"python","partition":["user","global"],"uses":[` + files(vlTeam) + `]}`,
			"scope.json": `{"resources":{"files":{"type":"filesystem","shared":true}}}`, "index.html": "<p>team"},
		vlClock: {"scope.json": `{"resources":{"tick":{"type":"blob"}}}`, "xbin.json": `{}`, "index.html": "<p>a clock"},
		vlArch: {"backend/main.go": vlArchSource, "go.mod": "module probe/last-arch\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
			"xbin.json": `{"runtime":"go","provides":{"store":{"kind":"archive"}}}`},
	} {
		manifest := content["xbin.json"] // (last: no look at the tile finds half of it)
		delete(content, "xbin.json")
		if err := d.WriteFiles(tile, content); err != nil {
			t.Fatal(err)
		}
		d.WriteTile(t, tile, map[string]string{"xbin.json": manifest})
	}
	e.waitState(t, vlTeam, "partitioned")
	d.Grant(t, vlSide, "cap:sandboxes", "use")
	d.Bind(t, "*", "@archive", vlArch)
	picture := make([]byte, 48<<20)
	_, _ = rand.Read(picture)
	const pics = "/api/xbin/blob/res:" + vlTile + "/pics/big"
	d.Must(t, "PUT", pics, picture, 200)

	cipher := func(tile, name string) string {
		return filepath.Join(d.WS, "data", "resources-enc", strings.ReplaceAll(tile, "/", "~"), name)
	}
	volumes := map[string]string{"files": cipher(vlTile, "files"), "pics": cipher(vlTile, "pics"), "team": cipher(vlTeam, "files"), "tick": cipher(vlClock, "tick")}
	stopWatching := watchServing(t, volumes)
	defer stopWatching()

	// A backend writes as soon as it is asked for something.
	wrote := func(tile string, as ...xbindtest.Header) (n int) {
		xbindtest.Eventually(t, 2*time.Minute, tile+" writes", func() (bool, string) {
			var w struct{ Wrote int }
			r := d.Call(t, "GET", "/api/"+tile+"/", nil, as...)
			if r.Status == 200 {
				r.Decode(t, &w)
			}
			n = w.Wrote
			return n > 0, fmt.Sprint(r.Status, " ", r)
		})
		return n
	}
	stop := func(tile string) {
		d.Must(t, "POST", "/api/xbin/tiles/runtime/backend", map[string]string{"tile": tile, "action": "stop"}, 200, e.as("carol")...)
	}
	alice := e.fr(t, vlTeam, "alice")
	closes := func(name string) {
		xbindtest.Eventually(t, time.Minute, name+", which nobody has, is unmounted", func() (bool, string) {
			ps := volproc.Serving(volumes[name])
			return len(ps) == 0, fmt.Sprint(ps)
		})
	}

	sandbox := func(method, path string, body any, want int) (r xbindtest.Resp) {
		return d.Must(t, "POST", "/api/"+vlSide+"/xbin?method="+method+"&path="+url.QueryEscape("/api/xbin/sandboxes"+path), body, want)
	}
	wrote(vlSide)
	sandbox("POST", "", map[string]any{"name": "box", "mode": "namespace", "mounts": []any{map[string]string{"res": "res:" + vlTile + "/files", "at": "/files"}}}, 201)
	boxes := 0
	boxWrote := func() int { // (looked up in the view: to ask the sandbox would start its tile)
		fi, err := os.Stat(filepath.Join(d.WS, ".xbin", "resenc", strings.ReplaceAll(vlTile, "/", "~"), "files", fmt.Sprintf("box-%d", boxes)))
		if err != nil {
			return 0
		}
		return int(fi.Size())
	}

	var download struct {
		body io.ReadCloser
		read int
	}
	readOn := func(n int) int {
		b := make([]byte, n)
		n, err := io.ReadFull(download.body, b)
		if (err != nil && err != io.ErrUnexpectedEOF) || !bytes.Equal(b[:n], picture[download.read:download.read+n]) {
			t.Errorf("the download is wrong after %d bytes: %v", download.read, err)
		}
		download.read += n
		return download.read
	}
	backedUp := make(chan xbindtest.Resp, 1)
	archived := func(quick string) (n int) { // how much the archiver has taken so far
		xbindtest.Eventually(t, 4*time.Minute, "the archiver answers", func() (bool, string) { // (it is built first)
			r := d.Call(t, "GET", "/api/"+vlArch+"/got"+quick, nil)
			return r.Status == 200 && json.Unmarshal(r.Body, &n) == nil, r.String()
		})
		return n
	}

	backend := func(who, tile, volume string) *vlUser {
		return &vlUser{who: who, has: []string{volume}, begin: func() { wrote(tile) }, end: func() { stop(tile) }, done: func() int { return wrote(tile) }}
	}
	users := []*vlUser{
		backend("the backend", vlTile, "files"),
		backend("the second tile", vlSide, "files"),
		backend("the team's backend", vlTeam, "team"),
		{who: "alice's instance", has: []string{"team"}, begin: func() { wrote(vlTeam, alice) }, done: func() int { return wrote(vlTeam, alice) }, end: func() {
			d.Must(t, "POST", "/api/xbin/partitions/stop", map[string]string{"tile": vlTeam, "partition": "user:alice"}, 200, e.as("alice")...)
		}},
		{who: "the sandbox", has: []string{"files"}, done: boxWrote, begin: func() {
			boxes++
			sandbox("POST", "/box/start?wait=60", nil, 200)
			sandbox("POST", "/box/execs", map[string]string{"cmd": fmt.Sprintf("i=0; while :; do i=$((i+1)); echo $i >> /files/box-%d || echo lost $i; sleep 0.02; done", boxes)}, 201)
			xbindtest.Eventually(t, time.Minute, "the sandbox writes", func() (bool, string) { return boxWrote() > 0, "" })
		}, end: func() {
			d.Must(t, "POST", "/api/xbin/sandboxes/box/stop?wait=60&tile="+vlSide, nil, 200)
		}},
		{who: "a slow download", has: []string{"pics"}, done: func() int { return readOn(64 << 10) }, begin: func() {
			req, _ := http.NewRequest("GET", d.URL+pics, nil)
			req.Header.Set("Authorization", "Bearer "+d.Token())
			resp, err := http.DefaultClient.Do(req)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("the download: %v %v", resp, err)
			}
			download.body, download.read = resp.Body, 0
			readOn(64 << 10)
		}, end: func() {
			if n := readOn(len(picture) + 1 - download.read); n != len(picture) {
				t.Errorf("the download ended after %d bytes of %d", n, len(picture))
			}
			download.body.Close()
		}},
		{who: "a backup", has: []string{"files", "pics"}, begin: func() {
			before := archived("?quick=0")
			go func() { backedUp <- d.Call(t, "POST", "/api/xbin/backup", map[string]string{"component": vlTile}) }()
			xbindtest.Eventually(t, time.Minute, "the backup is on its way", func() (bool, string) { n := archived(""); return n > before+1<<20, fmt.Sprint(n) })
		}, done: func() int { return archived("") }, end: func() {
			archived("?quick=1")
			if r := <-backedUp; r.Status != 200 || strings.Contains(r.String(), "unreadable") {
				t.Errorf("the backup: %d %s", r.Status, r)
			}
		}},
	}
	endAllBut := func(one *vlUser) {
		for _, u := range users {
			if u.works && u != one {
				u.end()
				u.works = false
			}
		}
		// (the clock's volume was used last: once it is unmounted, the time is
		// over for every other that nobody has)
		d.Must(t, "PUT", "/api/xbin/blob/res:"+vlClock+"/tick/t", "t", 200)
		closes("tick")
	}
	one := func(name string) int {
		t.Helper()
		p := volproc.Serving(volumes[name])
		if len(p) != 1 {
			t.Fatalf("%d gocryptfs serve %s, want one", len(p), name)
		}
		return p[0].PID
	}
	for _, u := range users {
		for _, o := range users {
			if !o.works {
				o.begin()
				o.works = true
			}
		}
		was := map[string]int{"files": one("files"), "pics": one("pics"), "team": one("team")}
		endAllBut(u)
		for name, pid := range was {
			if !slices.Contains(u.has, name) {
				closes(name)
			} else if now := one(name); now != pid {
				t.Errorf("%s alone has %s, and it was mounted anew: served by %d, before by %d", u.who, name, now, pid)
			}
		}
		n := u.done()
		xbindtest.Eventually(t, 30*time.Second, u.who+" goes on", func() (bool, string) { return u.done() > n, fmt.Sprint(n) })
	}
	endAllBut(nil)
	for _, name := range []string{"files", "pics", "team"} {
		closes(name)
	}
	stopWatching()

	for tile, writers := range map[string]int{vlTile: 3, vlTeam: 2} {
		var gaps map[string][]int // file → the first line that isn't its own number
		d.Must(t, "GET", "/api/"+tile+"/check", nil, 200).Decode(t, &gaps)
		for name, gap := range gaps {
			if len(gap) > 0 {
				t.Errorf("%s: a write is missing in %s, at line %d", tile, name, gap[0])
			}
		}
		if len(gaps) < 2*writers {
			t.Errorf("%s: only %d files were written: %v", tile, len(gaps), gaps)
		}
	}
	var execs struct{ Execs []struct{ ID string } }
	sandbox("GET", "/box/execs", nil, 200).Decode(t, &execs)
	if len(execs.Execs) != boxes {
		t.Errorf("the sandbox remembers %d commands of %d", len(execs.Execs), boxes)
	}
	for _, x := range execs.Execs {
		if out := sandbox("GET", "/box/execs/"+x.ID+"/output?since=0&max=4096&encoding=text", nil, 200).String(); strings.Contains(out, "lost") {
			t.Errorf("the sandbox couldn't write: %s", out)
		}
	}
	for _, w := range []struct {
		who, tile string
		as        []xbindtest.Header
	}{{"the backend", vlTile, nil}, {"the second tile", vlSide, nil}, {"the team's backend", vlTeam, nil}, {"alice's instance", vlTeam, []xbindtest.Header{alice}}} {
		said, log := 0, d.Must(t, "GET", "/api/xbin/logs?component="+w.tile, nil, 200, w.as...).String()
		for line := range strings.Lines(log) {
			var did struct {
				Wrote, Failed int
				Why           string
			}
			if line, ok := strings.CutPrefix(line, "WRITER "); ok && json.Unmarshal([]byte(line), &did) == nil {
				said++
				if did.Failed > 0 {
					t.Errorf("%s wrote %d times and failed %d times: %s", w.who, did.Wrote, did.Failed, did.Why)
				}
			}
		}
		if said < 2 {
			t.Errorf("%s said %d times how it fared:\n%s", w.who, said, log)
		}
	}
}

// watchServing looks all the time at who serves each of the volumes, and fails
// the test when two do at once. The answer ends it.
func watchServing(t *testing.T, volumes map[string]string) (stop func()) {
	over, ended := make(chan struct{}), make(chan struct{})
	served := map[string][]int{} // volume → its gocryptfs, one after the other
	go func() {
		defer close(ended)
		for {
			for name, cipher := range volumes {
				ps := volproc.Serving(cipher)
				if len(ps) > 1 {
					t.Errorf("%s is served by %v at the same time", name, ps)
				}
				for _, p := range ps {
					if !slices.Contains(served[name], p.PID) {
						served[name] = append(served[name], p.PID)
					}
				}
			}
			select {
			case <-over:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(over)
		<-ended
		for name, pids := range served {
			t.Logf("%s was mounted %d times", name, len(pids))
		}
	})
}
