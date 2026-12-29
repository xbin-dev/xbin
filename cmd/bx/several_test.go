package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// severalRig is a session on three tiles as a sandbox shows it: a workspace
// with their directories, a $HOME in it, a token for each, and an xbind that
// writes down who asked what.
type severalRig struct {
	t    *testing.T
	ws   string
	url  string
	env  []string
	mu   sync.Mutex
	reqs []string
}

const severalTokens = `{"apps/orders":"t-orders","apps/shop":"t-shop","apps/shop/admin":"","tools/stock":"t-stock"}`

func newSeveralRig(t *testing.T, answer func(r *http.Request, body string) (int, string)) *severalRig {
	rig := &severalRig{t: t, ws: t.TempDir()}
	for _, d := range []string{".xbin", "homes/alice", "apps/orders/web", "apps/shop/admin/src", "apps/shop-old", "tools/stock"} {
		if err := os.MkdirAll(filepath.Join(rig.ws, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		rig.mu.Lock()
		rig.reqs = append(rig.reqs, strings.TrimSpace(firstOf(who, "-")+" "+r.Method+" "+strings.TrimPrefix(r.URL.RequestURI(), "/api/xbin")+" "+string(b)))
		rig.mu.Unlock()
		code, out := 200, "{}"
		if answer != nil {
			code, out = answer(r, string(b))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	}))
	t.Cleanup(srv.Close)
	rig.url = srv.URL
	rig.env = []string{"XBIN_URL=" + srv.URL, "XBIN_WORKSPACE=" + rig.ws, "HOME=" + rig.ws + "/homes/alice", "XBIN_COMPONENT=apps/orders", "XBIN_TOKEN=t-orders", "XBIN_DEPLOYMENT=dev"}
	return rig
}

// run runs bx in dir (below the workspace) and answers what it printed and
// what it asked of xbind.
func (rig *severalRig) run(dir string, several bool, args ...string) (out, errOut string, code int, reqs []string) {
	rig.t.Helper()
	env := slices.Clone(rig.env)
	if several {
		env = append(env, "XBIN_TILES="+severalTokens)
	}
	rig.mu.Lock()
	rig.reqs = nil
	rig.mu.Unlock()
	out, errOut, code = dlExec(rig.t, filepath.Join(rig.ws, filepath.FromSlash(dir)), env, args...)
	rig.mu.Lock()
	defer rig.mu.Unlock()
	return out, errOut, code, slices.Clone(rig.reqs)
}

// Which tile a command means, with which token, in a session on several:
// the one it names, else its directory's, else the one the session starts
// in. In an ordinary session the directory says nothing, as ever.
func TestSeveralWhichTile(t *testing.T) {
	rig := newSeveralRig(t, func(r *http.Request, _ string) (int, string) {
		if r.URL.Path == "/api/xbin/tile-build" {
			return 200, `{"tile":"x","ok":true}`
		}
		return 200, "{}"
	})
	for _, c := range []struct {
		dir, cmd, want string
	}{
		// no tile named: the directory's
		{"apps/orders", "build", "t-orders POST /tile-build"},
		{"apps/orders/web", "build", "t-orders POST /tile-build"},
		{"apps/shop", "build", "t-shop POST /tile-build"},
		{"apps/shop/admin/src", "build", "- POST /tile-build"}, // the inner tile, whose API this session lacks
		{"tools/stock", "build", "t-stock POST /tile-build"},
		{"tools/stock", "status", "t-stock GET /deployments?tile=tools%2Fstock"}, // (its own deployment is asked for first)
		{"tools/stock", "code prs", "t-stock GET /code/prs?target=tools/stock&state=open"},
		{"apps/shop", "code prs --from", "t-shop GET /code/prs?from=1&state=open"},
		{"apps/shop", "icon", "t-shop GET /tile-icon/check?tile=apps%2Fshop"},
		{"tools/stock", "logs", "t-stock GET /deployments?tile=tools%2Fstock"}, // (as status)
		// neither: the first
		{"homes/alice", "build", "t-orders POST /tile-build"},
		{"apps/shop-old", "build", "t-orders POST /tile-build"},
		{"", "code prs", "t-orders GET /code/prs?target=apps/orders&state=open"},
		// one named, however it is written
		{"homes/alice", "build apps/shop", "t-shop POST /tile-build?tile=apps%2Fshop"},
		{"apps/shop", "build tools/stock", "t-stock POST /tile-build?tile=tools%2Fstock"},
		{"apps/shop", "vault ls apps/orders", "t-orders GET /vault/apps/orders"},
		{"apps/orders", "vault set tools/stock KEY v", `t-stock PUT /vault/tools/stock/KEY {"value":"v"}`},
		{"apps/orders", "deployment log apps/shop+dev", "t-shop GET /deployments?deployment=dev&tile=apps%2Fshop"},
		{"apps/orders", "agent history --tile tools/stock", "t-stock GET /agent/history?cwd=tools/stock&several=1"},
		{"apps/orders", "vault ls apps/elsewhere", "t-orders GET /vault/apps/elsewhere"}, // none of the session's: the directory's asks
		{"tools/stock", "vault ls apps/elsewhere", "t-stock GET /vault/apps/elsewhere"},
		// -t, for a command that has no place for a tile
		{"apps/orders", "-t apps/shop build", "t-shop POST /tile-build"},
		{"apps/orders", "build -t apps/shop/", "t-shop POST /tile-build"},
		{"apps/orders", "-t @/tools/stock code prs --from", "t-stock GET /code/prs?from=1&state=open"},
		{"tools/stock", "-t apps/orders vault ls apps/shop", "t-orders GET /vault/apps/shop"},
		{"apps/orders", "-t tools/stock logs -f", "t-stock GET /deployments?tile=tools%2Fstock"},
		{"apps/orders", "logs apps/elsewhere", "t-orders GET /logs?component=apps%2Felsewhere&tail=1048576"},
	} {
		args := strings.Fields(strings.ReplaceAll(c.cmd, "@", rig.ws))
		_, errOut, _, reqs := rig.run(c.dir, true, args...)
		if len(reqs) == 0 || reqs[0] != c.want {
			t.Errorf("in %s, bx %s: %q (%s), want %q", c.dir, c.cmd, reqs, errOut, c.want)
		}
	}
	// one tile: the same whatever the directory
	for _, cmd := range []string{"build", "code prs", "status", "vault ls apps/shop", "icon"} {
		_, _, _, want := rig.run("apps/orders", false, strings.Fields(cmd)...)
		for _, dir := range []string{"apps/shop", "tools/stock", "homes/alice"} {
			if _, _, _, got := rig.run(dir, false, strings.Fields(cmd)...); !slices.Equal(got, want) || len(got) == 0 || !strings.HasPrefix(got[0], "t-orders ") {
				t.Errorf("an ordinary session, bx %s in %s: %q, want %q", cmd, dir, got, want)
			}
		}
	}
	for _, c := range []struct {
		several bool
		args    []string
		want    string
	}{
		{true, []string{"-t", "apps/elsewhere", "build"}, "-t apps/elsewhere: this session is on apps/orders, apps/shop, apps/shop/admin and tools/stock"},
		{true, []string{"-t"}, "-t needs a tile"},
		{false, []string{"-t", "apps/shop", "build"}, "-t apps/shop: this session is on apps/orders"},
	} {
		if _, errOut, code, reqs := rig.run("apps/orders", c.several, c.args...); code != 1 || len(reqs) != 0 || strings.TrimSpace(errOut) != "bx: "+c.want {
			t.Errorf("bx %q: %d %q %q", c.args, code, errOut, reqs)
		}
	}
	if _, _, _, reqs := rig.run("apps/orders", false, "-t", "apps/orders", "build"); len(reqs) != 1 || reqs[0] != "t-orders POST /tile-build" {
		t.Errorf("-t with an ordinary session's own tile: %q", reqs)
	}
}

// bx token prints the token of the tile meant, and says why there is none.
func TestSeveralToken(t *testing.T) {
	rig := newSeveralRig(t, nil)
	for _, c := range []struct {
		several   bool
		dir       string
		args      []string
		out, errs string
	}{
		{true, "apps/orders", nil, "t-orders\n", ""},
		{true, "apps/shop", nil, "t-shop\n", ""},
		{true, "homes/alice", []string{"tools/stock"}, "t-stock\n", ""},
		{true, "homes/alice", []string{"apps/shop/admin"}, "", "bx: this session has no API of apps/shop/admin, so no token for it\n"},
		{true, "apps/shop", []string{"apps/elsewhere"}, "", "bx: this session is on apps/orders, apps/shop, apps/shop/admin and tools/stock: it has no token for apps/elsewhere\n"},
		{false, "apps/shop", nil, "t-orders\n", ""},
		{false, "apps/shop", []string{"apps/shop"}, "", "bx: this session is on apps/orders: it has no token for apps/shop\n"},
	} {
		out, errs, code, reqs := rig.run(c.dir, c.several, append([]string{"token"}, c.args...)...)
		if out != c.out || errs != c.errs || (code == 0) != (c.errs == "") || len(reqs) != 0 {
			t.Errorf("several %v, in %s, bx token %q: %d %q %q %q", c.several, c.dir, c.args, code, out, errs, reqs)
		}
	}
	if _, errs, code := dlExec(t, t.TempDir(), []string{"XBIN_URL=" + rig.url}, "token"); code != 1 || errs != "bx: this is no tile's session: there is no token here\n" {
		t.Errorf("outside a session: %d %q", code, errs)
	}
}

// A refusal says which tiles the session has and which one the command
// acted as; an ordinary session's says what it said.
func TestSeveralRefusals(t *testing.T) {
	code := 403
	rig := newSeveralRig(t, func(*http.Request, string) (int, string) { return code, `{"error":"admin only"}` })
	for _, c := range []struct {
		several bool
		dir     string
		status  int
		want    string
	}{
		{true, "apps/shop", 403, "bx: admin only (403 Forbidden) — this session is scoped to its tiles (apps/orders, apps/shop, apps/shop/admin, tools/stock), and this command acted as apps/shop; admin/cross-tile ops need the admin tile or bx from the host\n"},
		{true, "apps/shop/admin", 401, "bx: admin only (401 Unauthorized) — this session has no API of apps/shop/admin\n"},
		{true, "apps/shop", 401, "bx: admin only (401 Unauthorized)\n"},
		{false, "apps/shop", 403, "bx: admin only (403 Forbidden) — this terminal is scoped to apps/orders; admin/cross-tile ops need the admin tile or bx from the host\n"},
		{false, "apps/shop", 401, "bx: admin only (401 Unauthorized)\n"},
	} {
		code = c.status
		if _, errs, _, _ := rig.run(c.dir, c.several, "grants"); errs != c.want {
			t.Errorf("several %v, in %s, %d: %q\nwant %q", c.several, c.dir, c.status, errs, c.want)
		}
	}
}

// $XBIN_DEPLOYMENT is the first tile's; a read command for another tile asks
// which deployment that tile's token is bound to.
func TestSeveralDeployment(t *testing.T) {
	rig := newSeveralRig(t, func(r *http.Request, _ string) (int, string) {
		if r.URL.Path == "/api/xbin/deployments" {
			bound := map[string]string{"apps/shop": "next", "tools/stock": ""}[r.URL.Query().Get("tile")]
			return 200, fmt.Sprintf(`{"tile":%q,"primary":"main","record":true,"view":"terminal","deployments":[{"name":"main","primary":true},{"name":"next"},{"name":"dev"}],"caller":{"bound":%q}}`, r.URL.Query().Get("tile"), bound)
		}
		return 200, `{"entries":[]}`
	})
	for _, c := range []struct{ dir, want string }{
		{"apps/orders", "t-orders GET /deployments/log?deployment=dev&tile=apps%2Forders"},
		{"apps/shop", "t-shop GET /deployments/log?deployment=next&tile=apps%2Fshop"},
		{"tools/stock", "t-stock GET /deployments/log?tile=tools%2Fstock"},
		{"apps/shop/admin", "- GET /deployments/log?tile=apps%2Fshop%2Fadmin"}, // no token to ask with, and not the first one's
	} {
		_, errs, _, reqs := rig.run(c.dir, true, "deployment", "log")
		if len(reqs) == 0 || reqs[len(reqs)-1] != c.want {
			t.Errorf("in %s: %q (%s), want %q", c.dir, reqs, errs, c.want)
		}
	}
}

// One session on every --tile, each named once; the lists show a session's
// other tiles; a resume asks for the set the conversation had.
func TestSeveralAgentCommands(t *testing.T) {
	const on = `{"id":"s1","provider":"claude","mode":"auto","cwd":"apps/orders","tiles":["apps/orders","apps/shop","tools/stock"]}`
	open := on
	rig := newSeveralRig(t, func(r *http.Request, _ string) (int, string) {
		switch {
		case r.URL.Path == "/api/xbin/term/sessions" && r.Method == "POST":
			return 200, open
		case r.URL.Path == "/api/xbin/term/sessions":
			return 200, `[{"id":"s1","kind":"agent","cwd":"apps/orders","tiles":["apps/orders","apps/shop"],"provider":"claude","mode":"auto","status":"idle","name":"Two"},` +
				`{"id":"s2","kind":"agent","cwd":"apps/shop","provider":"codex","mode":"","status":"idle","pending":1}]`
		case r.URL.Path == "/api/xbin/agent/history":
			return 200, `[{"id":"h1","cwd":"apps/orders","tiles":["apps/orders","apps/shop","tools/stock"],"provider":"claude","ended":"yesterday","turns":2,"loadable":true,"name":"Prices"},` +
				`{"id":"h2","cwd":"apps/shop","provider":"codex","ended":"today","turns":1,"preview":"hello"}]`
		case strings.HasSuffix(r.URL.Path, "/log"), strings.HasSuffix(r.URL.Path, "/events"):
			return 404, `{"error":"gone"}`
		}
		return 200, "{}"
	})
	_, errs, _, reqs := rig.run("apps/shop", false, "agent", "run", "--tile", "apps/orders", "--tile", "tools/stock", "--tile", "apps/shop", "--tile", "tools/stock", "go")
	if len(reqs) < 2 || reqs[0] != `t-orders POST /term/sessions {"cwd":"apps/orders","kind":"agent","mode":"","name":"","net":"","provider":"","tiles":["apps/orders","tools/stock","apps/shop"],"vm":false}` ||
		!strings.HasPrefix(errs, "session s1: claude on apps/orders, apps/shop and tools/stock (mode auto)\n") {
		t.Errorf("run on three: %q %q", reqs, errs)
	}
	if _, _, _, reqs := rig.run("apps/shop", true, "agent", "run", "go"); len(reqs) == 0 || !strings.HasPrefix(reqs[0], `t-shop POST /term/sessions {"cwd":"apps/shop"`) || strings.Contains(reqs[0], "tiles") {
		t.Errorf("run with no tile: %q", reqs)
	}
	// an xbind that never heard of it opened one on the first alone
	open = `{"id":"s1","provider":"claude","mode":"auto","cwd":"apps/orders"}`
	if _, errs, code, reqs := rig.run("apps/orders", false, "agent", "run", "--tile", "apps/orders", "--tile", "apps/shop", "go"); code != 1 || len(reqs) != 2 || reqs[1] != "t-orders DELETE /term/sessions/s1" || !strings.Contains(errs, "upgrade xbind") {
		t.Errorf("an older xbind: %d %q %q", code, reqs, errs)
	}
	open = on

	out, _, _, reqs := rig.run("apps/orders", false, "agent", "ls", "--tile", "apps/shop")
	if want := "s1         apps/orders              claude    auto           idle               Two  (also on apps/shop)\n" +
		"s2         apps/shop                codex     -              idle               -  1 permission(s) waiting\n"; out != want || reqs[0] != "t-orders GET /term/sessions?cwd=apps/shop&several=1" {
		t.Errorf("ls: %q\n%s\nwant\n%s", reqs, out, want)
	}
	if _, _, _, reqs := rig.run("apps/orders", false, "agent", "ls"); reqs[0] != "t-orders GET /term/sessions?cwd=" {
		t.Errorf("ls of everything: %q", reqs)
	}
	out, _, _, _ = rig.run("apps/orders", false, "agent", "history")
	if want := "h1         apps/orders              claude    yesterday             2 turn(s)  resumable  Prices  (also on apps/shop, tools/stock)\n" +
		"h2         apps/shop                codex     today                 1 turn(s)  read-only  hello\n"; out != want {
		t.Errorf("history:\n%s\nwant\n%s", out, want)
	}
	if _, _, _, reqs := rig.run("apps/orders", false, "agent", "resume", "h1"); len(reqs) != 2 || reqs[1] != `t-orders POST /term/sessions {"cwd":"apps/orders","kind":"agent","resume":"h1","tiles":["apps/orders","apps/shop","tools/stock"]}` {
		t.Errorf("resume: %q", reqs)
	}
	open = `{"id":"s1","provider":"codex","cwd":"apps/shop"}`
	if _, _, _, reqs := rig.run("apps/orders", false, "agent", "resume", "h2"); len(reqs) != 2 || reqs[1] != `t-orders POST /term/sessions {"cwd":"apps/shop","kind":"agent","resume":"h2"}` {
		t.Errorf("resume on one tile: %q", reqs)
	}
}

// What xbind starts in a sandbox itself (bx __agent-host and its kind)
// hands its environment on as it is.
func TestSeveralLeavesTheHostAlone(t *testing.T) {
	t.Setenv("XBIN_TILES", severalTokens)
	t.Setenv("XBIN_COMPONENT", "apps/orders")
	t.Setenv("XBIN_TOKEN", "t-orders")
	t.Cleanup(func() { tileTokens, tiles, firstTile = nil, nil, "" })
	args, err := actAs([]string{"__agent-host", "apps/shop"})
	if err != nil || !slices.Equal(args, []string{"__agent-host", "apps/shop"}) || os.Getenv("XBIN_COMPONENT") != "apps/orders" || os.Getenv("XBIN_TOKEN") != "t-orders" {
		t.Fatalf("%q %v, %s", args, err, os.Getenv("XBIN_COMPONENT"))
	}
	if got := tileNamed([]string{"code", "pr", "apps/shop", "--title", "x"}); got != "" {
		t.Errorf("bx code pr <target> acts as its target: %q", got)
	}
	if got := tileNamed([]string{"code", "pr", "show", "3", "apps/shop"}); got != "apps/shop" {
		t.Errorf("bx code pr show 3 <tile>: %q", got)
	}
}
