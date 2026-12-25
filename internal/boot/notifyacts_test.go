package boot

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// actNodeServer keeps every request it got, all its headers with it, and
// answers GET /log with them; /fail answers 500 with words of its own.
const actNodeServer = `const http = require('http');
const log = [];
http.createServer((req, res) => {
  let body = '';
  req.on('data', (d) => { body += d; });
  req.on('end', () => {
    if (req.url === '/log') { res.end(JSON.stringify(log)); return; }
    log.push({method: req.method, url: req.url, headers: req.headers, body});
    if (req.url.startsWith('/fail')) { res.statusCode = 500; res.end('{"error":"the secret of the tile"}'); return; }
    res.end('{"ok":true}');
  });
}).listen(process.env.XBIN_SOCKET);
`

type actLog struct {
	Method, URL, Body string
	Headers           map[string]string
}

// covers D423 — a button on a tile's notification, end to end on a booted
// xbind: the request the tile's backend gets when a person presses it is the
// one its own frame, open in front of them, makes — the same identity, role
// and level, no credential of theirs or xbind's — and reaches their
// partition of a partitioned tile. The tile's words never come back. And who
// can't press: a tile's credential, an admin viewing as the person, one who
// lost the tile since; a tile switched off, deleted, or made again at the
// path answers 409 and gets nothing.
func TestNotificationActs(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	ws := zsWorkspace(t)
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tile := range []string{"apps/mail", "apps/other", "apps/mail/admin"} {
		write(tile+"/xbin.json", `{"runtime":"node"}`)
		write(tile+"/backend/server.js", actNodeServer)
	}
	write("apps/part/xbin.json", `{"runtime":"node","partition":["user","global"]}`)
	write("apps/part/backend/server.js", actNodeServer)
	d := zsBoot(t, ws)
	set := func(level string) {
		t.Helper()
		tiles := map[string]string{"apps/other": users.LevelRead, "apps/part": users.LevelRead}
		if level != "" {
			tiles["apps/mail"] = level
		}
		if _, err := d.st.Users.Upsert(users.User{ID: "alice", Role: users.RoleUser, Tiles: tiles}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	set(users.LevelRead)
	if _, err := d.st.Users.Upsert(users.User{ID: "root", Role: users.RoleAdmin}, "password1"); err != nil {
		t.Fatal(err)
	}
	do := func(method, path string, hdr map[string]string, body string) (int, map[string]any, string) {
		t.Helper()
		req, err := http.NewRequest(method, d.url+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return resp.StatusCode, out, string(b)
	}
	cookie := func(sid string) map[string]string {
		return map[string]string{"Cookie": auth.CookieName + "=" + sid}
	}
	alice := cookie(d.st.Auth.NewSession("alice", "127.0.0.1"))
	for _, tile := range []string{"apps/mail", "apps/part"} {
		d.st.Auth.RegisterInstance("i-"+tile, tile)
	}
	notify := func(tile string, action string) inbox.Row {
		t.Helper()
		code, out, raw := do("POST", "/api/xbin/notify", map[string]string{"Authorization": "Bearer i-" + tile},
			`{"user":"alice","title":"Mail from Bo","collapseId":"m-1","actions":[`+action+`]}`)
		if code != 202 {
			t.Fatalf("notify: %d %s", code, raw)
		}
		row, ok := d.st.Inbox.Get("alice", out["id"].(string))
		if !ok {
			t.Fatal("no row")
		}
		return row
	}
	press := func(cred map[string]string, row inbox.Row, extra string) (int, map[string]any, string) {
		t.Helper()
		n, _ := json.Marshal(row.Count)
		return do("POST", "/api/xbin/notifications/"+row.ID+"/act", cred, `{"action":"a","count":`+string(n)+extra+`}`)
	}
	owner := map[string]string{"Authorization": "Bearer " + d.owner}
	logOf := func(path string) (out []actLog) {
		t.Helper()
		_, _, raw := do("GET", path, owner, "")
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("log %s: %s", path, raw)
		}
		return out
	}
	const archive = `{"id":"a","label":"Archive","call":{"path":"archive?id=m-1","body":{"id":"m-1"}}}`

	// what her open frame sends, and what a press sends
	_, tok, raw := do("GET", "/api/xbin/frame-token?component=apps/mail", alice, "")
	if tok["token"] == nil {
		t.Fatalf("frame token: %s", raw)
	}
	if code, _, raw := do("POST", "/api/apps/mail/archive?id=m-1", map[string]string{auth.FrameTokenHeader: tok["token"].(string), "Accept": "application/json"}, `{"id":"m-1"}`); code != 200 {
		t.Fatalf("her frame: %d %s", code, raw)
	}
	row := notify("apps/mail", archive)
	code, out, raw := press(alice, row, "")
	if code != 200 || out["row"].(map[string]any)["state"] != "resolved" {
		t.Fatalf("press: %d %s", code, raw)
	}
	log := logOf("/api/apps/mail/log")
	if len(log) != 2 {
		t.Fatalf("the tile heard %+v", log)
	}
	for _, l := range log { // the transport's own, the client's own
		delete(l.Headers, "user-agent")
		delete(l.Headers, "accept-encoding")
		delete(l.Headers, "x-forwarded-for")
	}
	if log[0].Method != log[1].Method || log[0].URL != log[1].URL || log[0].Body != log[1].Body || !maps.Equal(log[0].Headers, log[1].Headers) {
		t.Fatalf("her frame:\n%+v\na press:\n%+v", log[0], log[1])
	}
	if h := log[1].Headers; h["x-xbin-from"] != "apps/mail" || h["x-xbin-user"] != "alice" || h["x-xbin-user-level"] != "read" || h["cookie"] != "" || h["authorization"] != "" {
		t.Fatalf("a press's identity: %+v", h)
	}
	if code, out, _ := press(alice, row, ""); code != 409 || out["code"] != "acted" {
		t.Fatalf("again: %d %v", code, out)
	}

	// her words; the tile's 500 keeps the row, and its body stays in xbind
	row = notify("apps/mail", `{"id":"a","label":"Reply","input":{},"call":{"path":"fail/reply","body":{"id":"m-1"}}}`)
	code, out, raw = press(alice, row, `,"text":"On my way"`)
	got := out["row"].(map[string]any)
	if code != 200 || got["state"] != "unread" || got["acted"].(map[string]any)["why"] != "mail answered 500." || strings.Contains(raw, "secret") {
		t.Fatalf("a failure: %d %s", code, raw)
	}
	if log := logOf("/api/apps/mail/log"); log[len(log)-1].Body != `{"id":"m-1","text":"On my way"}` {
		t.Fatalf("her words: %+v", log[len(log)-1])
	}

	// a partitioned tile: her own partition, as her frame's call (no
	// isolation here, so neither starts) — and the global instance only as
	// her frame may address it: as her
	row = notify("apps/part", archive)
	code, out, raw = press(alice, row, "")
	if code != 200 || out["row"].(map[string]any)["acted"].(map[string]any)["why"] != "part couldn't be reached (503)." {
		t.Fatalf("her partition: %d %s", code, raw)
	}
	row = notify("apps/part", `{"id":"a","label":"Archive","call":{"path":"archive?xbin-partition=global"}}`)
	if code, _, raw = press(alice, row, ""); code != 200 {
		t.Fatalf("global: %d %s", code, raw)
	}
	u, _ := d.st.Users.Get("alice")
	h := logOf("/api/apps/part/log?xbin-partition=global")[0]
	if h.URL != "/archive" || h.Headers["x-xbin-partition"] != "user:alice" || h.Headers["x-xbin-partition-id"] != util.PartitionKey("alice", u.UID) || h.Headers["x-xbin-role"] != "reader" {
		t.Fatalf("global as her: %+v", h)
	}

	// a call out of the tile is refused as it is sent, on this workspace's
	// own list of tiles
	for _, path := range []string{"/api/apps/other/x", "/api/apps/mail/admin/x", "admin/x", "/api/xbin/notifications/read", "%2e%2e/other/x"} {
		if code, _, raw := do("POST", "/api/xbin/notify", map[string]string{"Authorization": "Bearer i-apps/mail"},
			`{"user":"alice","title":"x","actions":[{"id":"a","label":"A","call":{"path":"`+path+`"}}]}`); code != 400 {
			t.Errorf("%s: %d %s", path, code, raw)
		}
	}

	// who can't press
	row = notify("apps/mail", archive)
	heard := len(logOf("/api/apps/mail/log"))
	view := d.viewAs(t, "root", "alice")
	for name, cred := range map[string]map[string]string{
		"the tile's backend":  {"Authorization": "Bearer i-apps/mail"},
		"the tile's frame":    {auth.FrameTokenHeader: tok["token"].(string)},
		"an admin viewing as": view,
	} {
		if code, _, raw := press(cred, row, ""); code != 403 {
			t.Errorf("%s: %d %s", name, code, raw)
		}
	}
	for name, cred := range map[string]map[string]string{"an admin": cookie(d.st.Auth.NewSession("root", "127.0.0.1")), "the owner token": owner} {
		if code, _, raw := press(cred, row, ""); code != 404 {
			t.Errorf("%s, someone else's: %d %s", name, code, raw)
		}
	}
	if code, _, _ := press(nil, row, ""); code != 401 {
		t.Errorf("nobody: %d", code)
	}
	set("") // she lost the tile since
	if code, out, raw := press(alice, row, ""); code != 403 || out["code"] != "tile" {
		t.Errorf("lost access: %d %s", code, raw)
	}
	set(users.LevelRead)
	lifecycle := func(state string) {
		t.Helper()
		if code, _, raw := do("POST", "/api/xbin/lifecycle", owner, `{"component":"apps/mail","state":"`+state+`"}`); code != 200 {
			t.Fatalf("%s: %d %s", state, code, raw)
		}
	}
	lifecycle("disabled")
	if code, _, raw := press(alice, row, ""); code != 409 || !strings.Contains(raw, "mail is switched off") {
		t.Errorf("off: %d %s", code, raw)
	}
	lifecycle("enabled")
	if n := len(logOf("/api/apps/mail/log")); n > heard { // (switched off and on: a new process has heard nothing)
		t.Errorf("refused presses reached the tile")
	}
	// deleted, and another tile made at its path: not the one that sent it
	src := filepath.Join(ws, "apps", "mail")
	if err := os.Rename(src, filepath.Join(ws, "gone")); err != nil {
		t.Fatal(err)
	}
	d.st.Reg.Rescan()
	if code, out, raw := press(alice, row, ""); code != 409 || out["code"] != "tile" {
		t.Errorf("deleted: %d %s", code, raw)
	}
	write("apps/mail/xbin.json", `{"runtime":"node"}`)
	write("apps/mail/backend/server.js", actNodeServer)
	d.st.Reg.Rescan()
	if code, out, raw := press(alice, row, ""); code != 409 || out["code"] != "tile" {
		t.Errorf("made again: %d %s", code, raw)
	}
	if n := len(logOf("/api/apps/mail/log")); n != 0 {
		t.Errorf("another tile at the path heard %d calls", n)
	}
	if now, _ := d.st.Inbox.Get("alice", row.ID); now.Acted != nil || now.State != inbox.Unread {
		t.Errorf("refused presses changed the row: %+v", now)
	}
}

// viewAs is the cookie of admin looking at the workspace as user.
func (d *zsDaemon) viewAs(t *testing.T, admin, user string) map[string]string {
	t.Helper()
	sid := d.st.Auth.NewSession(admin, "127.0.0.1")
	req, _ := http.NewRequest("POST", d.url+"/api/xbin/impersonate", strings.NewReader(`{"user":"`+user+`"}`))
	req.Header.Set("Cookie", auth.CookieName+"="+sid)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ URL string }
	_ = json.NewDecoder(resp.Body).Decode(&m)
	resp.Body.Close()
	req, _ = http.NewRequest("GET", d.url+m.URL, nil)
	req.Header.Set("Cookie", auth.CookieName+"="+sid)
	resp, err = (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			return map[string]string{"Cookie": auth.CookieName + "=" + c.Value}
		}
	}
	t.Fatalf("no view-as cookie: %d %v", resp.StatusCode, resp.Header)
	return nil
}
