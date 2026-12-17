package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// tdXbind is a stand-in xbind for bx tile's delete family: each route
// answers what the test set (on), anything else Go's mux plain 404 — an
// xbind without the route. Every request is recorded.
type tdXbind struct {
	mu   sync.Mutex
	reqs []string // "METHOD URI body"
	auth []string // each request's Authorization
	h    map[string]http.HandlerFunc
}

func newTDXbind(t *testing.T) (*tdXbind, string) {
	x := &tdXbind{h: map[string]http.HandlerFunc{}}
	srv := httptest.NewServer(x)
	t.Cleanup(srv.Close)
	return x, srv.URL
}

func (x *tdXbind) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	line := r.Method + " " + r.URL.RequestURI()
	if len(body) > 0 {
		line += " " + string(body)
	}
	x.mu.Lock()
	x.reqs = append(x.reqs, line)
	x.auth = append(x.auth, r.Header.Get("Authorization"))
	f := x.h[r.Method+" "+r.URL.Path]
	x.mu.Unlock()
	if f == nil {
		http.NotFound(w, r)
		return
	}
	f(w, r)
}

// on answers route ("METHOD /path" under /api/xbin) with status and a JSON body.
func (x *tdXbind) on(route string, status int, body string) {
	m, p, _ := strings.Cut(route, " ")
	x.handle(m+" /api/xbin"+p, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
}

// handle answers the full path ("METHOD /api/xbin/…") with f.
func (x *tdXbind) handle(route string, f http.HandlerFunc) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.h[route] = f
}

func (x *tdXbind) take() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := x.reqs
	x.reqs = nil
	return out
}

// tdCmds are the commands without dcCommand's os.Exit.
var tdCmds = map[string]func([]string) error{"delete": cmdTileDelete, "deleted": cmdTileDeleted, "restore": cmdTileRestore,
	"wipe": cmdTileWipe, "postpone": cmdTilePostpone, "archive": cmdTileArchive}

var tdTestNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// tdRun runs bx tile <args> in-process against the xbind at url: on a
// terminal (tty) whose typed confirmations are answers, or not; stdin is
// what a pipe gives.
func tdRun(t *testing.T, url string, tty bool, answers []string, stdin string, args ...string) (dlResult, int) {
	t.Helper()
	t.Setenv("XBIN_URL", url)
	t.Setenv("XBIN_TOKEN", "td-token")
	t.Setenv("XBIN_COMPONENT", "")
	var out, errb bytes.Buffer
	oOut, oErr, oIn, oTTY, oNow, oConfirm := dcOut, dcErr, dcIn, dcIsTerminal, dcNow, tdConfirm
	defer func() { dcOut, dcErr, dcIn, dcIsTerminal, dcNow, tdConfirm = oOut, oErr, oIn, oTTY, oNow, oConfirm }()
	dcOut, dcErr, dcIn = &out, &errb, strings.NewReader(stdin)
	dcIsTerminal = func() bool { return tty }
	dcNow = func() time.Time { return tdTestNow }
	asked := 0
	tdConfirm = func(want string) bool {
		asked++
		if len(answers) == 0 {
			t.Errorf("bx %s asked a confirmation more than the test answers", strings.Join(args, " "))
			return false
		}
		a := answers[0]
		answers = answers[1:]
		return a == want
	}
	code := dcRun(tdCmds[args[0]], args[1:])
	return dlResult{code, out.String(), errb.String()}, asked
}

const tdPreviewJSON = `{"tile":"apps/x","consumers":[{"consumer":"apps/y","slot":"db","ref":"apps/x#main","provider":"apps/x"}],` +
	`"own":[{"consumer":"apps/x","slot":"web","ref":{"ref":"runtime","host":"x.example.com"},"provider":"runtime","mine":true}],` +
	`"grants":[{"from":"apps/y","target":"apps/x","role":"reader"}],"people":2,"names":["ana","org:acme"],"partitions":2,` +
	`"jobs":1,"sandboxes":0,"backupKeys":1,"stores":4,"wipesAt":"2026-12-23T12:00:00Z",` +
	`"warnings":["PEOPLE'S DATA: it holds people's partitions, which go with it"],"kept":["its git history in apps/x's backups"]}`

const tdDeleteAnswer = `{"id":"d20261216T120000Z-0a1b2c3d","tile":"apps/x","state":"deleted","wipesAt":"2026-12-23T12:00:00Z","wipeNow":false,` +
	`"unbound":{"bindings":[{"consumer":"apps/y","slot":"db","ref":"apps/x#main","provider":"apps/x"}],"grants":[{"from":"apps/y","target":"apps/x","role":"reader"}]},"moved":["apps/x"],"kept":[]}`

const tdPreviewGET = "GET /api/xbin/tiles/delete-preview?tile=apps%2Fx"

// covers D351 bx tile delete — the preview first (what it unbinds, both
// directions, by name; the people, partitions, warnings, wipe date and what
// is kept); then the path typed on a terminal, or --yes repeating it
// exactly; no terminal and no --yes is exit 4 with nothing deleted;
// --wipe-now asks twice and sends confirmWipe; a refusal stops before any
// question; --dry-run sends no delete.
func TestTileDeleteConfirms(t *testing.T) {
	x, url := newTDXbind(t)
	x.on("GET /tiles/delete-preview", 200, tdPreviewJSON)
	x.on("POST /tiles/delete", 200, tdDeleteAnswer)
	post := `POST /api/xbin/tiles/delete {"confirm":"apps/x","tile":"apps/x"}`
	postWipe := `POST /api/xbin/tiles/delete {"confirm":"apps/x","confirmWipe":"apps/x","tile":"apps/x","wipe":"now"}`
	for _, c := range []struct {
		name    string
		tty     bool
		answers []string
		args    []string
		code    int
		reqs    []string
		asked   int
		out     []string // in stdout
		err     string   // in stderr
	}{
		{"--yes repeats the path", false, nil, []string{"apps/x", "--yes", "apps/x"}, 0, []string{tdPreviewGET, post}, 0,
			[]string{"bound to it   apps/y db → apps/x#main", "its own       apps/x web → runtime (host x.example.com)",
				"grant         apps/y → apps/x : reader", "people with an entry for it: 2 (ana, org:acme)",
				"people's partitions held with it: 2", "⚠ PEOPLE'S DATA", "(in 7 days)", "its git history in apps/x's backups",
				"deleted apps/x (record d20261216T120000Z-0a1b2c3d)", "bx tile restore d20261216T120000Z-0a1b2c3d"}, ""},
		{"--yes=path, slashes trimmed", false, nil, []string{"/apps/x/", "--yes=apps/x"}, 0, []string{tdPreviewGET, post}, 0, nil, ""},
		{"a wrong --yes sends nothing", false, nil, []string{"apps/x", "--yes", "apps/y"}, exitUsage, nil, 0, nil, `--yes "apps/y" isn't apps/x`},
		{"no terminal, no --yes", false, nil, []string{"apps/x"}, exitNotConfirmed, []string{tdPreviewGET}, 0,
			[]string{"bound to it   apps/y db → apps/x#main"}, "add --yes apps/x when the user asked for it"},
		{"typed on a terminal", true, []string{"apps/x"}, []string{"apps/x"}, 0, []string{tdPreviewGET, post}, 1, nil, "Type the tile's path to delete it"},
		{"mistyped on a terminal", true, []string{"apps/xx"}, []string{"apps/x"}, exitNotConfirmed, []string{tdPreviewGET}, 1, nil, "nothing was deleted"},
		{"--wipe-now --yes", false, nil, []string{"apps/x", "--wipe-now", "--yes", "apps/x"}, 0, []string{tdPreviewGET, postWipe}, 0,
			[]string{"wipe: at once (--wipe-now): no restore, no recovery archive"}, ""},
		{"--wipe-now typed twice", true, []string{"apps/x", "apps/x"}, []string{"--wipe-now", "apps/x"}, 0, []string{tdPreviewGET, postWipe}, 2, nil,
			"its archived backups become unreadable"},
		{"--wipe-now, the second one mistyped", true, []string{"apps/x", "nope"}, []string{"apps/x", "--wipe-now"}, exitNotConfirmed, []string{tdPreviewGET}, 2, nil, "nothing was deleted"},
		{"--wipe-now without a terminal", false, nil, []string{"apps/x", "--wipe-now"}, exitNotConfirmed, []string{tdPreviewGET}, 0, nil, "not confirmed"},
		{"--dry-run", true, nil, []string{"apps/x", "--dry-run"}, 0, []string{tdPreviewGET}, 0, []string{"dry run: nothing deleted"}, ""},
		{"no tile", false, nil, nil, exitUsage, nil, 0, nil, "name the tile to delete"},
		{"an unknown flag", false, nil, []string{"apps/x", "--force"}, exitUsage, nil, 0, nil, "unknown flag --force"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, asked := tdRun(t, url, c.tty, c.answers, "", append([]string{"delete"}, c.args...)...)
			if res.code != c.code {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", res.code, c.code, res.out, res.err)
			}
			if got := x.take(); strings.Join(got, "\n") != strings.Join(c.reqs, "\n") {
				t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.reqs, "\n"))
			}
			if asked != c.asked {
				t.Errorf("asked %d confirmations, want %d", asked, c.asked)
			}
			for _, s := range c.out {
				if !strings.Contains(res.out, s) {
					t.Errorf("stdout lacks %q:\n%s", s, res.out)
				}
			}
			if !strings.Contains(res.err, c.err) {
				t.Errorf("stderr lacks %q:\n%s", c.err, res.err)
			}
		})
	}

	// --dry-run --json: the preview's bytes are stdout; the report goes to stderr.
	res, _ := tdRun(t, url, false, nil, "", "delete", "apps/x", "--dry-run", "--json")
	if res.code != 0 || res.out != tdPreviewJSON+"\n" || !strings.Contains(res.err, "bound to it") {
		t.Errorf("--dry-run --json: exit %d\nstdout %q\nstderr %q", res.code, res.out, res.err)
	}
	x.take()

	// A refusal: said, exit 1, nothing asked, no delete.
	x.on("GET /tiles/delete-preview", 200, `{"tile":"apps/x","refusal":"apps/x holds other tiles (apps/x/sub): delete or move them first","consumers":[],"own":[],"grants":[],"warnings":[],"kept":[]}`)
	res, asked := tdRun(t, url, true, nil, "", "delete", "apps/x")
	if res.code != exitFailed || asked != 0 || !strings.Contains(res.err, "apps/x can't be deleted: apps/x holds other tiles (apps/x/sub)") {
		t.Errorf("refusal: exit %d, asked %d, stderr %q", res.code, asked, res.err)
	}
	if got := x.take(); len(got) != 1 || got[0] != tdPreviewGET {
		t.Errorf("refusal: requests %q, want the preview only", got)
	}

	// A tile's credential: the server's 403, its words as they are, exit 3.
	const own = "a person's own act: sign in and do it yourself (the shell, the admin console, bx) — no tile's backend, frame, terminal or agent session, no cron or bus, and no workspace agent deletes or restores a tile"
	x.on("GET /tiles/delete-preview", 403, `{"error":"`+own+`","docs":"/docs/protocol/tiles.md"}`)
	res, _ = tdRun(t, url, false, nil, "", "delete", "apps/x", "--yes", "apps/x")
	if res.code != exitRefused || res.err != "bx: "+own+"\n" {
		t.Errorf("403: exit %d, stderr %q", res.code, res.err)
	}
	if got := x.take(); len(got) != 1 {
		t.Errorf("403: requests %q, want the preview only", got)
	}
	// ... and the delete's own 403 (wipe:"now" from someone not an admin).
	x.on("GET /tiles/delete-preview", 200, tdPreviewJSON)
	x.on("POST /tiles/delete", 403, `{"error":"wiping a deleted tile's data at once is a workspace admin's act"}`)
	res, _ = tdRun(t, url, false, nil, "", "delete", "apps/x", "--wipe-now", "--yes", "apps/x", "--json")
	if res.code != exitRefused || !strings.HasSuffix(res.err, "bx: wiping a deleted tile's data at once is a workspace admin's act\n") ||
		res.out != `{"error":"wiping a deleted tile's data at once is a workspace admin's act"}`+"\n" {
		t.Errorf("--wipe-now 403: exit %d\nstdout %q\nstderr %q", res.code, res.out, res.err)
	}
}

const tdID1, tdID2, tdID3 = "d20261216T120000Z-0a1b2c3d", "d20261210T080000Z-11112222", "d20261201T080000Z-33334444"

func tdRecordJSON(id, tile, state string) string {
	return `{"id":"` + id + `","tile":"` + tile + `","state":"` + state + `","at":"2026-12-16T11:00:00Z","by":{"user":"ana","via":"session"},` +
		`"committed":"2026-12-16T11:00:00Z","wipesAt":"2026-12-23T12:00:00Z","wipeNow":false,"owner":"user:ana",` +
		`"unbound":{"bindings":[{"consumer":"apps/y","slot":"db","ref":"apps/x#main","provider":"apps/x"}]},"kept":[],"partitions":0,"backupKeys":1,"stores":3}`
}

// covers D351 bx tile deleted — --json is the server's answer as it is;
// without it, each record's tile, id, state, who deleted it and when, and
// the wipe date with "in N days" and the wipe's state when it carries one.
func TestTileDeletedList(t *testing.T) {
	x, url := newTDXbind(t)
	withWipe := strings.TrimSuffix(tdRecordJSON(tdID1, "apps/x", "deleted"), "}") +
		`,"wipe":{"at":"2026-12-26T12:00:00Z","state":"scheduled","shred":{"viable":true}},"archive":{"available":true,"partitions":0,"mine":false}}`
	list := `{"deleted":[` + withWipe + `,` + tdRecordJSON(tdID2, "apps/old", "failed") + `],"unreadable":{"d20261101T000000Z-deadbeef":"record.json: unexpected EOF"}}`
	x.on("GET /tiles/deleted", 200, list)
	res, _ := tdRun(t, url, false, nil, "", "deleted", "--json")
	if res.code != 0 || res.out != list+"\n" {
		t.Errorf("--json: exit %d, stdout %q", res.code, res.out)
	}
	res, _ = tdRun(t, url, false, nil, "", "deleted")
	for _, s := range []string{
		"apps/x  " + tdID1 + "  deleted", "deleted by ana on ", "(in 10 days), scheduled", "recovery archive: bx tile archive " + tdID1,
		"apps/old  " + tdID2 + "  failed", "(in 7 days)\n", "1 binding and 0 grants unbound",
		"unreadable record d20261101T000000Z-deadbeef: record.json: unexpected EOF",
	} {
		if !strings.Contains(res.out, s) {
			t.Errorf("lacks %q:\n%s", s, res.out)
		}
	}
	x.on("GET /tiles/deleted", 200, `{"deleted":[]}`)
	if res, _ = tdRun(t, url, false, nil, "", "deleted"); res.out != "no deleted tiles\n" {
		t.Errorf("empty: %q", res.out)
	}
}

// covers D351 bx tile restore — the restore, then every offered binding
// re-applied through POST /bindings with add (host, zone and listen
// carried from an object ref) and every grant through POST /grants, one
// line each: re-applied, or the server's words; a row refused fails the
// command (exit 1) after every row was tried. --no-rebind applies nothing.
// offer.admin is said as only an admin's.
func TestTileRestoreRebinds(t *testing.T) {
	x, url := newTDXbind(t)
	offer := `{"bindings":[` +
		`{"consumer":"apps/y","slot":"db","ref":"apps/x#main","provider":"apps/x"},` +
		`{"consumer":"apps/x","slot":"web","ref":{"ref":"runtime","host":"x.example.com"},"provider":"runtime","mine":true},` +
		`{"consumer":"apps/x","slot":"game","ref":{"ref":"runtime","listen":":2456"},"provider":"runtime","mine":true},` +
		`{"consumer":"apps/z","slot":"db","ref":"apps/x","provider":"apps/x"}],` +
		`"grants":[{"from":"apps/y","target":"apps/x","role":"reader"},{"from":"apps/x","target":"res:apps/cal/bus","role":"writer"}],` +
		`"admin":["the default visibility: everyone"]}`
	x.on("POST /tiles/deleted/"+tdID1+"/restore", 200, `{"id":"`+tdID1+`","tile":"apps/x","restored":true,"lifecycle":"disabled","offer":`+offer+`,"note":"…"}`)
	x.handle("POST /api/xbin/bindings", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.ContentLength > 0 && strings.Contains(tdLastBody(x), `"component":"apps/z"`) {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":"not approvable by you — bindings are wired by a workspace admin"}`)
			return
		}
		io.WriteString(w, `{}`)
	})
	x.handle("POST /api/xbin/grants", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(tdLastBody(x), `res:apps/cal/bus`) {
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"res:apps/cal/bus is no resource"}`)
			return
		}
		io.WriteString(w, `{"warning":"apps/y reaches apps/x's people's data"}`)
	})
	res, _ := tdRun(t, url, false, nil, "", "restore", tdID1)
	want := []string{
		"POST /api/xbin/tiles/deleted/" + tdID1 + "/restore",
		`POST /api/xbin/bindings {"add":true,"component":"apps/y","provider":"apps/x#main","slot":"db"}`,
		`POST /api/xbin/bindings {"add":true,"component":"apps/x","host":"x.example.com","provider":"runtime","slot":"web"}`,
		`POST /api/xbin/bindings {"add":true,"component":"apps/x","listen":":2456","provider":"runtime","slot":"game"}`,
		`POST /api/xbin/bindings {"add":true,"component":"apps/z","provider":"apps/x","slot":"db"}`,
		`POST /api/xbin/grants {"from":"apps/y","role":"reader","target":"apps/x"}`,
		`POST /api/xbin/grants {"from":"apps/x","role":"writer","target":"res:apps/cal/bus"}`,
	}
	if got := x.take(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if res.code != exitFailed || !strings.Contains(res.err, "the tile is restored, but 2 of 6 bindings and grants weren't re-applied") {
		t.Errorf("exit %d, stderr %q", res.code, res.err)
	}
	for _, s := range []string{
		"restored apps/x (disabled)\n",
		"re-applied binding apps/y db → apps/x#main\n",
		"re-applied binding apps/x web → runtime (host x.example.com)\n",
		"not re-applied: binding apps/z db → apps/x — not approvable by you — bindings are wired by a workspace admin\n",
		"re-applied grant apps/y → apps/x : reader\n",
		"not re-applied: grant apps/x → res:apps/cal/bus : writer — res:apps/cal/bus is no resource\n",
		"only a workspace admin puts this back: the default visibility: everyone\n",
	} {
		if !strings.Contains(res.out, s) {
			t.Errorf("stdout lacks %q:\n%s", s, res.out)
		}
	}
	if !strings.Contains(res.err, "⚠ apps/y reaches apps/x's people's data") {
		t.Errorf("the grant's warning isn't said: %q", res.err)
	}

	// --no-rebind: the restore alone; the offer listed.
	res, _ = tdRun(t, url, false, nil, "", "restore", "--no-rebind", tdID1)
	if got := x.take(); len(got) != 1 {
		t.Errorf("--no-rebind sent %q", got)
	}
	if res.code != 0 || !strings.Contains(res.out, "offered back, not applied (--no-rebind)") ||
		!strings.Contains(res.out, "  binding apps/x web → runtime (host x.example.com)\n") || !strings.Contains(res.out, "  grant apps/y → apps/x : reader\n") ||
		!strings.Contains(res.out, "only a workspace admin puts this back") {
		t.Errorf("--no-rebind: exit %d\n%s", res.code, res.out)
	}

	// --json: the restore's answer is stdout; the lines go to stderr.
	res, _ = tdRun(t, url, false, nil, "", "restore", tdID1, "--json", "--no-rebind")
	if res.code != 0 || !strings.HasPrefix(res.out, `{"id":"`+tdID1+`"`) || strings.Count(res.out, "\n") != 1 || !strings.Contains(res.err, "restored apps/x") {
		t.Errorf("--json: exit %d\nstdout %q\nstderr %q", res.code, res.out, res.err)
	}
	x.take()

	// The restore refused: the server's words.
	x.on("POST /tiles/deleted/"+tdID1+"/restore", 409, `{"error":"apps/x is taken: a tile stands there now — delete or move it first, or download the deleted one's archive"}`)
	res, _ = tdRun(t, url, false, nil, "", "restore", tdID1)
	if res.code != exitFailed || res.err != "bx: apps/x is taken: a tile stands there now — delete or move it first, or download the deleted one's archive\n" {
		t.Errorf("409: exit %d, stderr %q", res.code, res.err)
	}
	if got := x.take(); len(got) != 1 {
		t.Errorf("409: requests %q", got)
	}
}

// covers nx-fix-b B1 bx tile restore — an entry xbind's offer says the
// caller may not re-apply (may: false) is never sent: it is listed with
// xbind's words — "needs a workspace admin" when an admin may — and is no
// failure (exit 0 when the rest were re-applied); one the offer allows is
// re-applied as before. --no-rebind lists them apart the same way.
func TestTileRestoreHeldEntries(t *testing.T) {
	x, url := newTDXbind(t)
	offer := `{"bindings":[` +
		`{"consumer":"apps/x","slot":"llm","ref":"xbin:llm","provider":"xbin:llm","mine":true,"may":false,"needsAdmin":true,"why":"binding the workspace's LLM connector (xbin:llm) is a workspace-admin act"},` +
		`{"consumer":"apps/x","slot":"notes","ref":"apps/w","provider":"apps/w","mine":true,"may":true}],` +
		`"grants":[{"from":"apps/x","target":"apps/y","role":"reader","may":false,"needsAdmin":true,"why":"not approvable by you"},` +
		`{"from":"apps/x","target":"apps/gone","role":"reader","may":false,"why":"no such tile"}]}`
	x.on("POST /tiles/deleted/"+tdID1+"/restore", 200, `{"id":"`+tdID1+`","tile":"apps/x","restored":true,"lifecycle":"enabled","offer":`+offer+`,"note":"…"}`)
	x.on("POST /bindings", 200, `{}`)
	res, _ := tdRun(t, url, false, nil, "", "restore", tdID1)
	want := []string{
		"POST /api/xbin/tiles/deleted/" + tdID1 + "/restore",
		`POST /api/xbin/bindings {"add":true,"component":"apps/x","provider":"apps/w","slot":"notes"}`,
	}
	if got := x.take(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q", res.code, res.err)
	}
	for _, s := range []string{
		"re-applied binding apps/x notes → apps/w\n",
		"left unbound: binding apps/x llm → xbin:llm — needs a workspace admin: binding the workspace's LLM connector (xbin:llm) is a workspace-admin act\n",
		"not granted again: grant apps/x → apps/y : reader — needs a workspace admin: not approvable by you\n",
		"not granted again: grant apps/x → apps/gone : reader — can't be re-applied as things stand: no such tile\n",
	} {
		if !strings.Contains(res.out, s) {
			t.Errorf("stdout lacks %q:\n%s", s, res.out)
		}
	}
	res, _ = tdRun(t, url, false, nil, "", "restore", "--no-rebind", tdID1)
	x.take()
	if res.code != 0 || strings.Contains(res.out, "  binding apps/x llm") || !strings.Contains(res.out, "  binding apps/x notes → apps/w\n") ||
		!strings.Contains(res.out, "left unbound: binding apps/x llm → xbin:llm — needs a workspace admin") {
		t.Errorf("--no-rebind: exit %d\n%s", res.code, res.out)
	}
}

func tdLastBody(x *tdXbind) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.reqs[len(x.reqs)-1]
}

// covers D351 — a tile's path stands for its one record in state deleted,
// whatever other records of the path say; two deleted records are a usage
// error listing their ids, and nothing is sent.
func TestTileResolveByPath(t *testing.T) {
	x, url := newTDXbind(t)
	x.on("GET /tiles/deleted", 200, `{"deleted":[`+tdRecordJSON(tdID1, "apps/x", "restoring")+`,`+tdRecordJSON(tdID2, "apps/x", "deleted")+
		`,`+tdRecordJSON(tdID3, "apps/y", "deleted")+`]}`)
	x.on("POST /tiles/deleted/"+tdID2+"/restore", 200, `{"id":"`+tdID2+`","tile":"apps/x","restored":true,"lifecycle":"enabled","offer":{}}`)
	res, _ := tdRun(t, url, false, nil, "", "restore", "apps/x")
	if got := x.take(); res.code != 0 || len(got) != 2 || got[1] != "POST /api/xbin/tiles/deleted/"+tdID2+"/restore" {
		t.Errorf("exit %d, requests %q\n%s", res.code, got, res.err)
	}
	x.on("GET /tiles/deleted", 200, `{"deleted":[`+tdRecordJSON(tdID1, "apps/x", "deleted")+`,`+tdRecordJSON(tdID2, "apps/x", "deleted")+`]}`)
	for _, args := range [][]string{{"restore", "apps/x"}, {"wipe", "apps/x", "--yes", "apps/x"}, {"postpone", "apps/x", "--days", "3"}} {
		res, _ = tdRun(t, url, false, nil, "", args...)
		if got := x.take(); res.code != exitUsage || len(got) != 1 || !strings.Contains(res.err, "apps/x has 2 deleted records: name one by its id") ||
			!strings.Contains(res.err, tdID1) || !strings.Contains(res.err, tdID2) {
			t.Errorf("%s: exit %d, requests %q, stderr %q", args[0], res.code, got, res.err)
		}
	}
	res, _ = tdRun(t, url, false, nil, "", "restore", "apps/nope")
	if res.code != exitFailed || !strings.Contains(res.err, "no deleted tile at apps/nope") {
		t.Errorf("none: exit %d, %q", res.code, res.err)
	}
}

// covers D352 bx tile wipe — the plain words of what is destroyed, the
// path typed or --yes repeating it, exit 4 without either; the route's
// confirm is the path.
func TestTileWipeConfirms(t *testing.T) {
	x, url := newTDXbind(t)
	x.on("GET /tiles/deleted/"+tdID1, 200, tdRecordJSON(tdID1, "apps/x", "deleted"))
	x.on("POST /tiles/deleted/"+tdID1+"/wipe", 202, `{}`)
	get, post := "GET /api/xbin/tiles/deleted/"+tdID1, "POST /api/xbin/tiles/deleted/"+tdID1+`/wipe {"confirm":"apps/x"}`
	for _, c := range []struct {
		tty     bool
		answers []string
		args    []string
		code    int
		reqs    []string
	}{
		{false, nil, []string{tdID1, "--yes", "apps/x"}, 0, []string{get, post}},
		{false, nil, []string{tdID1}, exitNotConfirmed, []string{get}},
		{false, nil, []string{tdID1, "--yes", "apps/y"}, exitUsage, []string{get}},
		{true, []string{"apps/x"}, []string{tdID1}, 0, []string{get, post}},
		{true, []string{"apps"}, []string{tdID1}, exitNotConfirmed, []string{get}},
	} {
		res, _ := tdRun(t, url, c.tty, c.answers, "", append([]string{"wipe"}, c.args...)...)
		if got := x.take(); res.code != c.code || strings.Join(got, "\n") != strings.Join(c.reqs, "\n") {
			t.Errorf("%v: exit %d (want %d), requests %q (want %q)\n%s", c.args, res.code, c.code, got, c.reqs, res.err)
		}
		if c.code != exitUsage && (!strings.Contains(res.err, "its encryption keys are destroyed") || !strings.Contains(res.err, "its archived backups become unreadable") ||
			!strings.Contains(res.err, "This can't be undone")) {
			t.Errorf("%v: the words aren't said:\n%s", c.args, res.err)
		}
	}
}

// covers D352 bx tile postpone — --days is 1 to 30, refused locally
// otherwise with nothing sent.
func TestTilePostponeDays(t *testing.T) {
	x, url := newTDXbind(t)
	x.on("GET /tiles/deleted/"+tdID1, 200, tdRecordJSON(tdID1, "apps/x", "deleted"))
	x.on("POST /tiles/deleted/"+tdID1+"/postpone", 200, `{"id":"`+tdID1+`","wipe":{"at":"2026-12-30T12:00:00Z","state":"scheduled"}}`)
	for _, d := range []string{"0", "31", "-1", "1.5", "x", ""} {
		res, _ := tdRun(t, url, false, nil, "", "postpone", tdID1, "--days="+d)
		if got := x.take(); res.code != exitUsage || len(got) != 0 {
			t.Errorf("--days %q: exit %d, requests %q", d, res.code, got)
		}
	}
	if res, _ := tdRun(t, url, false, nil, "", "postpone", tdID1); res.code != exitUsage || x.take() != nil {
		t.Errorf("no --days: exit %d", res.code)
	}
	for _, d := range []string{"1", "30"} {
		res, _ := tdRun(t, url, false, nil, "", "postpone", tdID1, "--days", d)
		got := x.take()
		if res.code != 0 || len(got) != 2 || got[1] != "POST /api/xbin/tiles/deleted/"+tdID1+`/postpone {"days":`+d+`}` {
			t.Errorf("--days %s: exit %d, requests %q\n%s", d, res.code, got, res.err)
		}
		if !strings.Contains(res.out, "apps/x's wipe is postponed: ") || !strings.Contains(res.out, "(in 14 days)") {
			t.Errorf("--days %s: %q", d, res.out)
		}
	}
}

// covers D352 — a route this xbind doesn't have (Go's plain 404, a 405, a
// 501) is "this xbind does not offer … yet (update xbind)", exit 6; a JSON
// 404 is the server's words, exit 1.
func TestTileNotOfferedYet(t *testing.T) {
	x, url := newTDXbind(t)
	x.on("GET /tiles/deleted/"+tdID1, 200, tdRecordJSON(tdID1, "apps/x", "deleted"))
	res, _ := tdRun(t, url, false, nil, "", "postpone", tdID1, "--days", "2") // no route: http.NotFound
	if res.code != exitNotOffered || res.err != "bx: this xbind does not offer postponing a wipe yet (update xbind)\n" {
		t.Errorf("plain 404: exit %d, %q", res.code, res.err)
	}
	x.handle("POST /api/xbin/tiles/deleted/"+tdID1+"/wipe", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
	})
	res, _ = tdRun(t, url, false, nil, "", "wipe", tdID1, "--yes", "apps/x")
	if res.code != exitNotOffered || !strings.HasSuffix(res.err, "bx: this xbind does not offer wiping a deleted tile yet (update xbind)\n") {
		t.Errorf("405: exit %d, %q", res.code, res.err)
	}
	x.on("POST /tiles/deleted/"+tdID1+"/wipe", 501, `{"error":"the wipe service isn't running"}`)
	res, _ = tdRun(t, url, false, nil, "", "wipe", tdID1, "--yes", "apps/x")
	if res.code != exitNotOffered || !strings.HasSuffix(res.err, "bx: this xbind does not offer wiping a deleted tile yet (update xbind): the wipe service isn't running\n") {
		t.Errorf("501: exit %d, %q", res.code, res.err)
	}
	x.on("POST /tiles/deleted/"+tdID1+"/wipe", 404, `{"error":"no such deleted tile","docs":"/docs/protocol/tiles.md"}`)
	res, _ = tdRun(t, url, false, nil, "", "wipe", tdID1, "--yes", "apps/x")
	if res.code != exitFailed || !strings.HasSuffix(res.err, "\nbx: no such deleted tile\n") {
		t.Errorf("JSON 404: exit %d, %q", res.code, res.err)
	}
	x.on("POST /tiles/deleted/"+tdID1+"/archive", 501, `{"error":"not implemented"}`)
	res, _ = tdRun(t, url, false, nil, "", "archive", tdID1, "-o", filepath.Join(t.TempDir(), "a.tar"))
	if res.code != exitNotOffered || !strings.HasPrefix(res.err, "bx: this xbind does not offer recovery archives yet (update xbind)") {
		t.Errorf("archive 501: exit %d, %q", res.code, res.err)
	}
	key := filepath.Join(t.TempDir(), "k.asc")
	os.WriteFile(key, []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n\nmQENBF…\n-----END PGP PUBLIC KEY BLOCK-----\n"), 0o600)
	res, _ = tdRun(t, url, false, nil, "", "archive", tdID1, "--gpg-key-file", key, "-o", filepath.Join(t.TempDir(), "a.tar"))
	if res.code != exitNotOffered || !strings.HasPrefix(res.err, "bx: this xbind does not encrypt to a GPG key") {
		t.Errorf("archive 501 to a key: exit %d, %q", res.code, res.err)
	}
	if got := x.take(); !strings.Contains(got[len(got)-1], `"recipient":"-----BEGIN PGP PUBLIC KEY BLOCK-----`) {
		t.Errorf("the key isn't the recipient: %q", got[len(got)-1])
	}
	// The phase-1 routes on an xbind before them.
	y, url2 := newTDXbind(t)
	res, _ = tdRun(t, url2, false, nil, "", "delete", "apps/x")
	if res.code != exitNotOffered || res.err != "bx: this xbind does not offer deleting tiles yet (update xbind)\n" || len(y.take()) != 1 {
		t.Errorf("an older xbind: exit %d, %q", res.code, res.err)
	}
}

// tdArchiveXbind answers the archive's POST with a one-time link and its GET
// with content, or with a stream cut short (cut).
func tdArchiveXbind(t *testing.T, content string, cut bool, disposition string) (*tdXbind, string) {
	x, url := newTDXbind(t)
	x.on("GET /tiles/deleted/"+tdID1, 200, tdRecordJSON(tdID1, "apps/x", "deleted"))
	x.on("GET /tiles/deleted", 200, `{"deleted":[`+tdRecordJSON(tdID1, "apps/x", "deleted")+`]}`)
	x.on("POST /tiles/deleted/"+tdID1+"/archive", 200, `{"url":"/api/xbin/tiles/deleted/`+tdID1+`/archive/tk-0123456789","expires":"2026-12-16T12:01:00Z"}`)
	x.handle("GET /api/xbin/tiles/deleted/"+tdID1+"/archive/tk-0123456789", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-tar")
		if disposition != "" {
			w.Header().Set("Content-Disposition", disposition)
		}
		if cut {
			w.Header().Set("Content-Length", "100000")
		}
		io.WriteString(w, content) // cut: fewer bytes than said, the connection closes
	})
	return x, url
}

// tdNoPartials fails when dir holds anything but want.
func tdNoPartials(t *testing.T, dir string, want ...string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("%s holds %q, want %q", dir, names, want)
	}
}

// covers D352 bx tile archive — no password flag; --password-file (and -
// for stdin) sent only in the POST body, never in the link's URL; the link
// fetched with bx's credential and streamed to -o through a temporary file
// (a stream cut short leaves nothing); an existing file refused before
// anything is sent unless --force; the default name from
// Content-Disposition, else <tile>-<id>.tar; --mine sends part "mine".
func TestTileArchive(t *testing.T) {
	const secret = "correct horse battery staple"
	dir := t.TempDir()
	pw := filepath.Join(dir, "pw")
	os.WriteFile(pw, []byte(secret+"\n"), 0o600)
	out := filepath.Join(t.TempDir(), "x.tar")
	link := "GET /api/xbin/tiles/deleted/" + tdID1 + "/archive/tk-0123456789"

	for _, args := range [][]string{{"--password", secret}, {"--password=" + secret}} {
		x, url := tdArchiveXbind(t, "tar", false, "")
		res, _ := tdRun(t, url, false, nil, "", append([]string{"archive", tdID1, "-o", out}, args...)...)
		if res.code != exitUsage || len(x.take()) != 0 || strings.Contains(res.err, secret) || !strings.Contains(res.err, "no password on the command line") {
			t.Errorf("%q: exit %d, stderr %q", args, res.code, res.err)
		}
	}

	x, url := tdArchiveXbind(t, "the tar's bytes", false, `attachment; filename="apps-x.tar"`)
	res, _ := tdRun(t, url, false, nil, "", "archive", tdID1, "--password-file", pw, "-o", out, "--mine")
	want := []string{"GET /api/xbin/tiles/deleted/" + tdID1,
		"POST /api/xbin/tiles/deleted/" + tdID1 + `/archive {"part":"mine","password":"` + secret + `"}`, link}
	if got := x.take(); res.code != 0 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("exit %d, requests:\n%s\nwant:\n%s\n%s", res.code, strings.Join(got, "\n"), strings.Join(want, "\n"), res.err)
	}
	if x.auth[2] != "Bearer td-token" {
		t.Errorf("the link was fetched with %q, not bx's credential", x.auth[2])
	}
	if b, _ := os.ReadFile(out); string(b) != "the tar's bytes" || !strings.Contains(res.out, "wrote "+out) || strings.Contains(res.out+res.err, secret) {
		t.Errorf("-o holds %q\nstdout %q\nstderr %q", b, res.out, res.err)
	}
	tdNoPartials(t, filepath.Dir(out), "x.tar")

	// An existing file: refused before anything is sent, unless --force.
	x, url = tdArchiveXbind(t, "newer bytes", false, "")
	res, _ = tdRun(t, url, false, nil, secret+"\n", "archive", tdID1, "-o", out, "--password-file", "-")
	if got := x.take(); res.code != exitFailed || len(got) != 0 || !strings.Contains(res.err, "exists") {
		t.Errorf("no --force: exit %d, requests %q, %q", res.code, got, res.err)
	}
	res, _ = tdRun(t, url, false, nil, secret+"\r\n", "archive", tdID1, "-o", out, "--password-file", "-", "--force")
	if got := x.take(); res.code != 0 || len(got) != 3 || !strings.HasSuffix(got[1], `{"password":"`+secret+`"}`) || strings.Contains(got[2], "password") {
		t.Errorf("--force, the password on stdin: exit %d, requests %q\n%s", res.code, got, res.err)
	}
	if b, _ := os.ReadFile(out); string(b) != "newer bytes" {
		t.Errorf("--force: %q", b)
	}

	// A stream cut short: nothing is left, not even a partial file.
	cutDir := t.TempDir()
	x, url = tdArchiveXbind(t, strings.Repeat("x", 1000), true, "")
	res, _ = tdRun(t, url, false, nil, "", "archive", tdID1, "-o", filepath.Join(cutDir, "x.tar"))
	if res.code != exitFailed || !strings.Contains(res.err, "nothing of it is left") {
		t.Errorf("cut: exit %d, %q", res.code, res.err)
	}
	tdNoPartials(t, cutDir)

	// The default name: Content-Disposition's, else <tile>-<id>.tar, here;
	// a tile's path names the record.
	here := t.TempDir()
	t.Chdir(here)
	x, url = tdArchiveXbind(t, "a", false, `attachment; filename="apps-x-`+tdID1+`.tar.age"`)
	if res, _ = tdRun(t, url, false, nil, "", "archive", "apps/x"); res.code != 0 {
		t.Errorf("Content-Disposition: exit %d, %q", res.code, res.err)
	}
	x, url = tdArchiveXbind(t, "b", false, `attachment; filename="../../etc/passwd"`)
	if res, _ = tdRun(t, url, false, nil, "", "archive", tdID1); res.code != 0 {
		t.Errorf("a name with a directory: exit %d, %q", res.code, res.err)
	}
	if res, _ = tdRun(t, url, false, nil, "", "archive", tdID1); res.code != exitFailed || !strings.Contains(res.err, "exists") {
		t.Errorf("the default name taken: exit %d, %q", res.code, res.err)
	}
	tdNoPartials(t, here, "apps-x-"+tdID1+".tar", "apps-x-"+tdID1+".tar.age")
}

// covers D352 bx tile archive --generate-password — the password goes in
// the POST body and is printed once, on stderr, with the words that xbin
// doesn't keep it; the generator draws ≥128 bits from an unambiguous
// alphabet, grouped, by rejection sampling.
func TestTileArchiveGeneratedPassword(t *testing.T) {
	x, url := tdArchiveXbind(t, "tar", false, "")
	out := filepath.Join(t.TempDir(), "x.tar")
	res, _ := tdRun(t, url, false, nil, "", "archive", tdID1, "--generate-password", "-o", out)
	got := x.take()
	if res.code != 0 || len(got) != 3 {
		t.Fatalf("exit %d, %q\n%s", res.code, got, res.err)
	}
	var body struct{ Password string }
	json.Unmarshal([]byte(strings.SplitN(got[1], " ", 3)[2]), &body)
	pwRe := regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{5}(-[0-9a-hjkmnp-tv-z]{5}){5}$`)
	if !pwRe.MatchString(body.Password) {
		t.Fatalf("the password sent %q isn't 6 groups of 5", body.Password)
	}
	if strings.Count(res.err, body.Password) != 1 || strings.Contains(res.out, body.Password) || strings.Contains(got[2], body.Password) ||
		!strings.Contains(res.err, "xbin does not keep it: store it now; without it the archive can't be opened") {
		t.Errorf("the password isn't said once on stderr only:\nstdout %q\nstderr %q\nlink %q", res.out, res.err, got[2])
	}
	if res, _ := tdRun(t, url, false, nil, "", "archive", tdID1, "--generate-password", "--password-file", "f", "-o", out+"2"); res.code != exitUsage {
		t.Errorf("both: exit %d", res.code)
	}

	// The generator.
	if strings.ContainsAny(tdPasswordAlphabet, "ilou") || len(tdPasswordAlphabet) != 32 {
		t.Errorf("alphabet %q", tdPasswordAlphabet)
	}
	if bits := float64(tdPasswordGroups*tdPasswordGroup) * math.Log2(float64(len(tdPasswordAlphabet))); bits < 128 {
		t.Errorf("%v bits", bits)
	}
	seen := map[string]bool{}
	for range 200 {
		p, err := tdPassword(rand.Reader, tdPasswordAlphabet, tdPasswordGroups, tdPasswordGroup)
		if err != nil || !pwRe.MatchString(p) || seen[p] {
			t.Fatalf("%q %v (seen: %v)", p, err, seen[p])
		}
		seen[p] = true
	}
	// Rejection: with 31 symbols, bytes 248..255 are drawn again.
	alpha := tdPasswordAlphabet[:31]
	p, err := tdPassword(bytes.NewReader([]byte{255, 248, 7, 250, 37}), alpha, 1, 2)
	if err != nil || p != string(alpha[7])+string(alpha[37%31]) {
		t.Errorf("rejection sampling: %q %v", p, err)
	}
	if _, err := tdPassword(bytes.NewReader([]byte{255, 255}), alpha, 1, 1); err == nil {
		t.Error("a reader that runs dry isn't an error")
	}
}

// covers D351 — every subcommand's -h is its usage on stdout (exit 0); an
// unknown flag is a usage error (exit 2); bx tile disable|enable are bx
// disable|enable.
func TestTileHelpAndAliases(t *testing.T) {
	x, url := newTDXbind(t)
	for name := range tdCmds {
		res, _ := tdRun(t, url, false, nil, "", name, "--help")
		if res.code != 0 || !strings.HasPrefix(res.out, "usage: bx tile "+name) {
			t.Errorf("%s --help: exit %d, %q", name, res.code, res.out)
		}
		res, _ = tdRun(t, url, false, nil, "", name, "x", "--bogus")
		if res.code != exitUsage || !strings.Contains(res.err, "unknown flag --bogus") || !strings.Contains(res.err, "usage: bx tile "+name) {
			t.Errorf("%s --bogus: exit %d, %q", name, res.code, res.err)
		}
	}
	if got := x.take(); len(got) != 0 {
		t.Errorf("help and usage errors sent %q", got)
	}
	x.on("POST /lifecycle", 200, `{}`)
	t.Setenv("XBIN_URL", url)
	for word, state := range map[string]string{"disable": "disabled", "enable": "enabled"} {
		if err := tileCmds[word]([]string{"apps/x"}); err != nil {
			t.Fatal(err)
		}
		if got := x.take(); len(got) != 1 || got[0] != fmt.Sprintf(`POST /api/xbin/lifecycle {"component":"apps/x","state":"%s"}`, state) {
			t.Errorf("tile %s: %q", word, got)
		}
		if err := tileCmds[word]([]string{"apps/x", "--now"}); err == nil || !strings.Contains(err.Error(), "unknown flag --now") {
			t.Errorf("tile %s --now: %v", word, err)
		}
		var out bytes.Buffer
		oOut := dcOut
		dcOut = &out
		err := tileCmds[word]([]string{"-h"})
		dcOut = oOut
		if err != nil || !strings.HasPrefix(out.String(), "usage: bx tile "+word+" <tile>") {
			t.Errorf("tile %s -h: %v %q", word, err, out.String())
		}
		if got := x.take(); len(got) != 0 {
			t.Errorf("tile %s -h sent %q", word, got)
		}
	}
}

// covers D351 — through bx itself (main → bx tile → the family's exit
// codes): no terminal and no --yes exits 4 having sent the preview alone;
// --yes deletes; bx tile ls is the catalog still.
func TestTileDeleteThroughBx(t *testing.T) {
	if testing.Short() {
		t.Skip("runs bx")
	}
	x, url := newTDXbind(t)
	x.on("GET /tiles/delete-preview", 200, tdPreviewJSON)
	x.on("POST /tiles/delete", 200, tdDeleteAnswer)
	x.on("GET /builtins", 200, `[]`)
	env := []string{"XBIN_URL=" + url, "XBIN_TOKEN=td-token"}
	dir := t.TempDir()
	_, errOut, code := dlExec(t, dir, env, "tile", "delete", "apps/x")
	if got := x.take(); code != exitNotConfirmed || len(got) != 1 || got[0] != tdPreviewGET || !strings.Contains(errOut, "not confirmed") {
		t.Errorf("no terminal: exit %d, requests %q, %q", code, got, errOut)
	}
	out, _, code := dlExec(t, dir, env, "tile", "delete", "apps/x", "--yes", "apps/x")
	if got := x.take(); code != 0 || len(got) != 2 || !strings.Contains(out, "deleted apps/x") {
		t.Errorf("--yes: exit %d, requests %q, %q", code, got, out)
	}
	if _, _, code = dlExec(t, dir, env, "tile", "ls"); code != 0 {
		t.Errorf("tile ls: exit %d", code)
	}
	if got := x.take(); len(got) != 1 || got[0] != "GET /api/xbin/builtins" {
		t.Errorf("tile ls: %q", got)
	}
}
