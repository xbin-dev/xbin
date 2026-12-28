package boot

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/users"
)

// faceServer answers a picture, and a redirect to it.
const faceServer = `const http = require('http'), fs = require('fs'), path = require('path');
http.createServer((req, res) => {
  if (req.url === '/faces/ann?v=3') { res.setHeader('Content-Type', 'text/plain'); res.end(fs.readFileSync(path.join(__dirname, 'face.png'))); return; }
  if (req.url === '/moved') { res.statusCode = 302; res.setHeader('Location', '/faces/ann?v=3'); res.end(); return; }
  res.statusCode = 404; res.end();
}).listen(process.env.XBIN_SOCKET);
`

// phoneOf is an enrolled device as the app is one: its login key, its
// session, its push key and the relay's handle.
type phoneOf struct {
	id, bearer, handle string
	key                *ecdh.PrivateKey
}

// covers D438 — a notification and its two surfaces on a booted xbind, with
// the sessions people have: a browser's, and two phones' enrolled and signed
// in with their keys. A tile's backend sends one with a picture it names by a
// path of its own API; both phones get it sealed, with the tile's icon and a
// link anyone opens without signing in, for that picture alone. Swiped away
// on one phone it goes from the other and stands on the web; put away on the
// web, another stands on the phones; done, it goes from everywhere, and so
// does what a list of what waits no longer names.
func TestAttentionOnEachSurface(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node: the tile's backend is one")
	}
	var mu sync.Mutex
	type sent struct {
		Handle   string        `json:"handle"`
		Type     string        `json:"type"`
		Priority int           `json:"priority"`
		Envelope push.Envelope `json:"envelope"`
	}
	var got []sent
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"workspaceId":"w","features":["background"]}`)
			return
		}
		var s sent
		_ = json.NewDecoder(r.Body).Decode(&s)
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer relay.Close()

	ws := zsWorkspace(t)
	dir := filepath.Join(ws, "apps", "mail")
	var face bytes.Buffer
	m := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for i := range m.Pix {
		m.Pix[i] = 0xff
	}
	m.SetNRGBA(1, 1, color.NRGBA{1, 2, 3, 255})
	if err := png.Encode(&face, m); err != nil {
		t.Fatal(err)
	}
	for rel, body := range map[string]string{"xbin.json": `{"runtime":"node"}`, "backend/server.js": faceServer, "backend/face.png": face.String()} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d := zsBootWith(t, ws, func(c *Config) { c.PushRelay, c.PushRelayKey = relay.URL, "k-test" })
	if _, err := d.st.Users.Upsert(users.User{ID: "alice", Role: users.RoleUser, Tiles: map[string]string{"apps/mail": users.LevelRead}}, "password1"); err != nil {
		t.Fatal(err)
	}
	if err := d.st.Users.SetDeviceLimit(2); err != nil {
		t.Fatal(err)
	}
	type cred map[string]string
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path string, hdr cred, body any) (int, map[string]any, *http.Response, []byte) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, err := http.NewRequest(method, d.url+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out, resp, raw
	}
	must := func(method, path string, hdr cred, body any) map[string]any {
		t.Helper()
		code, out, _, raw := do(method, path, hdr, body)
		if code/100 != 2 {
			t.Fatalf("%s %s: %d %s", method, path, code, raw)
		}
		return out
	}
	web := cred{"Cookie": auth.CookieName + "=" + d.st.Auth.NewSession("alice", "127.0.0.1")}
	d.st.Auth.RegisterInstance("i-mail", "apps/mail")
	mail := cred{"Authorization": "Bearer i-mail"}

	enroll := func(name string) phoneOf {
		t.Helper()
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
		code := must("POST", "/api/xbin/devices/enroll-code", web, map[string]any{})
		en := must("POST", "/api/xbin/devices/enroll", nil, map[string]any{"code": code["code"], "name": name, "platform": "ios", "publicKey": base64.RawURLEncoding.EncodeToString(der)})
		id, origin := en["deviceId"].(string), en["origin"].(string)
		nonce := must("POST", "/login/device/challenge", nil, map[string]any{"deviceId": id})["nonce"].(string)
		sum := sha256.Sum256(auth.DeviceLoginMessage(origin, id, nonce))
		sig, err := ecdsa.SignASN1(rand.Reader, k, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		tok := must("POST", "/login/device", nil, map[string]any{"deviceId": id, "nonce": nonce, "signature": base64.RawURLEncoding.EncodeToString(sig)})["token"].(string)
		pk, _ := ecdh.X25519().GenerateKey(nil)
		p := phoneOf{id: id, bearer: tok, handle: "handle-" + name + "-1", key: pk}
		must("POST", "/api/xbin/devices/push", cred{"Authorization": "Bearer " + tok}, map[string]any{"deviceId": id, "handle": p.handle,
			"publicKey": base64.RawURLEncoding.EncodeToString(pk.PublicKey().Bytes()), "kinds": []string{"tile", "agent", "inbox"}})
		return p
	}
	a, b := enroll("phone-a"), enroll("phone-b")
	onA, onB := cred{"Authorization": "Bearer " + a.bearer}, cred{"Authorization": "Bearer " + b.bearer}
	// pushed waits for the n-th push p gets, and opens it
	pushed := func(p phoneOf, n int) (sent, push.Payload) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			var mine []sent
			for _, s := range got {
				if s.Handle == p.handle {
					mine = append(mine, s)
				}
			}
			mu.Unlock()
			if len(mine) >= n {
				raw, err := push.Open(p.key, mine[n-1].Envelope)
				var pl push.Payload
				if err != nil || json.Unmarshal(raw, &pl) != nil {
					t.Fatalf("a push doesn't open: %v", err)
				}
				return mine[n-1], pl
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s got %d pushes, want %d", p.handle, len(mine), n)
			}
		}
	}
	row := func(c cred, id string) (state string, counts map[string]any) {
		t.Helper()
		out := must("GET", "/api/xbin/notifications?view=all", c, nil)
		for _, r := range out["items"].([]any) {
			if r := r.(map[string]any); r["id"] == id {
				state = r["state"].(string)
			}
		}
		return state, out["counts"].(map[string]any)
	}

	n1 := must("POST", "/api/xbin/notify", mail, map[string]any{"user": "alice", "title": "Ann: lunch?", "link": "#m=1", "collapseId": "m-1", "level": "important", "needs": true,
		"picture": "faces/ann?v=3", "person": map[string]any{"name": "Ann Smith"}})
	id := n1["id"].(string)
	if n1["hint"] != nil {
		t.Fatalf("the picture: %v", n1["hint"])
	}
	first, pl := pushed(a, 1)
	if _, on := pushed(b, 1); on.ID != id || on.Picture != pl.Picture {
		t.Fatalf("the other phone: %+v", on)
	}
	if first.Priority == 5 || pl.ID != id || pl.Count != 1 || pl.Person == nil || pl.Person.Name != "Ann Smith" || pl.Icon == "" || len(pl.Picture) != 43 {
		t.Fatalf("the push: %+v", pl)
	}

	// its picture: by the link, without signing in and whatever comes with it…
	link := "/api/xbin/push/picture/" + pl.Picture
	for name, h := range map[string]cred{"nobody": nil, "a browser that isn't signed in": {"Accept": "text/html"}, "a wrong bearer": {"Authorization": "Bearer nonsense"}, "a tile": mail} {
		code, _, resp, raw := do("GET", link, h, nil)
		if img, _, err := image.Decode(bytes.NewReader(raw)); code != 200 || err != nil || img.Bounds().Dx() != 128 || bytes.Contains(raw, face.Bytes()[40:80]) {
			t.Fatalf("%s: %d, %v", name, code, err)
		}
		if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" || len(resp.Cookies()) != 0 {
			t.Errorf("%s: headers %v", name, resp.Header)
		}
	}
	for _, bad := range []string{strings.Repeat("A", 43), pl.Picture + "x", "x", "", "a/b", "..%2fx", id} {
		if code, _, _, raw := do("GET", "/api/xbin/push/picture/"+bad, cred{"Accept": "text/html"}, nil); code != 404 || string(raw) != `{"error":"no such picture"}`+"\n" {
			t.Errorf("%q: %d %s", bad, code, raw)
		}
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "HEAD"} { // nothing but reading it
		if code, _, _, _ := do(m, link, nil, nil); code != 401 {
			t.Errorf("%s of the link: %d", m, code)
		}
	}
	// …and by its row, for her alone
	pic := must("GET", "/api/xbin/notifications", web, nil)["items"].([]any)[0].(map[string]any)["picture"].(string)
	for name, c := range map[string]struct {
		h    cred
		want int
	}{"her browser": {web, 200}, "her phone": {onA, 200}, "the tile": {mail, 403}, "the root token": {cred{"Authorization": "Bearer " + d.owner}, 404}, "nobody": {nil, 401}} {
		if code, _, _, _ := do("GET", pic, c.h, nil); code != c.want {
			t.Errorf("%s reads the picture: %d, want %d", name, code, c.want)
		}
	}

	// a socket each: the counts it hears are its own surface's
	listen := func(c cred) *websocket.Conn {
		t.Helper()
		h := http.Header{}
		for k, v := range c {
			h.Set(k, v)
		}
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(d.url, "http")+"/ws/events", h)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	heard := func(c *websocket.Conn) map[string]any {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(15 * time.Second))
		for {
			var e struct {
				Type string
				Data map[string]any
			}
			if err := c.ReadJSON(&e); err != nil {
				t.Fatal(err)
			}
			if e.Type == "notifications" && e.Data["op"] == "state" {
				return e.Data["counts"].(map[string]any)
			}
		}
	}
	sweb, sb := listen(web), listen(onB)

	// opened on the web, on a phone: it stands on both
	must("POST", "/api/xbin/notifications/"+id+"/read", web, nil)
	if s, c := row(onA, id); s != "unread" || c["badge"] != 1.0 {
		t.Fatalf("opened on the web, on the phone: %s %v", s, c)
	}
	heard(sweb)
	heard(sb)
	// swiped away on phone A: from its session, and from B; the web's stands
	out := must("POST", "/api/xbin/notifications/dismiss", onA, map[string]any{"ids": []string{id}, "seen": map[string]int{id: pl.Count}})
	if c := out["counts"].(map[string]any); out["changed"] != 1.0 || c["unread"] != 0.0 || c["badge"] != 0.0 || c["web"] != 1.0 {
		t.Fatalf("swiped away: %v", out)
	}
	for name, c := range map[string]struct {
		h    cred
		want string
	}{"phone A": {onA, "dismissed"}, "phone B": {onB, "dismissed"}, "the web": {web, "unread"}} {
		if s, _ := row(c.h, id); s != c.want {
			t.Errorf("swiped away on A, on %s: %s", name, s)
		}
	}
	if w, p := heard(sweb), heard(sb); w["unread"] != 1.0 || p["unread"] != 0.0 {
		t.Fatalf("the sockets heard: web %v, phone B %v", w, p)
	}
	if s, clear := pushed(b, 2); s.Type != "background" || clear.Kind != push.KindInboxClear || !slices.Equal(clear.Inbox.IDs, []string{id}) || *clear.Badge != 0 {
		t.Fatalf("the clearing push to B: %+v %+v", s, clear)
	}

	// another, put away on the web: it stands on the phones, badge and all,
	// and nothing tells them; then its tile says it is done, which does
	id2 := must("POST", "/api/xbin/notify", mail, map[string]any{"user": "alice", "title": "two", "link": "#m=2", "collapseId": "m-2"})["id"].(string)
	pushed(a, 2)
	must("POST", "/api/xbin/notifications/dismiss", web, map[string]any{"ids": []string{id2}})
	if s, _ := row(web, id2); s != "dismissed" {
		t.Fatalf("put away on the web, there: %s", s)
	}
	if s, c := row(onB, id2); s != "unread" || c["badge"] != 1.0 {
		t.Fatalf("put away on the web, on a phone: %s %v", s, c)
	}
	must("POST", "/api/xbin/notify/resolve", mail, map[string]any{"refs": []string{"m-1", "m-2"}})
	for _, c := range []cred{web, onA, onB} {
		for _, id := range []string{id, id2} {
			if s, n := row(c, id); s != "resolved" || n["badge"] != 0.0 || n["unread"] != 0.0 {
				t.Errorf("done: %s %v", s, n)
			}
		}
	}
	if _, clear := pushed(a, 3); clear.Kind != push.KindInboxClear || !slices.Equal(clear.Inbox.IDs, []string{id2}) {
		t.Fatalf("the clearing push to A, which never had one for what the web put away: %+v", clear.Inbox)
	}

	// what waits right now: the whole list, said twice and told once; put away
	// on her phone it stands on the web, whatever is said again; off the list
	// it is done on both. No page says it, and no other tile's list is touched
	req := map[string]any{"user": "alice", "key": "req-17", "title": "Approve or reject: Oslo", "link": "#requests/17"}
	say := func(c cred, things ...any) (int, map[string]any) {
		t.Helper()
		code, out, _, _ := do("POST", "/api/xbin/notify/waiting", c, map[string]any{"list": "approvals", "waiting": append([]any{}, things...)})
		return code, out
	}
	if code, out := say(mail, req, map[string]any{"user": "nobody", "key": "req-17", "title": "x"}); code != 200 || out["told"] != 1.0 || len(out["refused"].([]any)) != 1 {
		t.Fatalf("what waits: %d %v", code, out)
	}
	_, pl = pushed(a, 4)
	if pl.Title != "Approve or reject: Oslo" || pl.Level != "important" || pl.Link != "c/apps/mail/#requests/17" {
		t.Fatalf("its push: %+v", pl)
	}
	must("POST", "/api/xbin/notifications/dismiss", onA, map[string]any{"ids": []string{pl.ID}, "seen": map[string]int{pl.ID: pl.Count}})
	if code, out := say(mail, req); code != 200 || out["told"] != 0.0 || out["standing"] != 1.0 || out["done"] != 0.0 {
		t.Fatalf("said again: %d %v", code, out)
	}
	if on, _ := row(web, pl.ID); on != "unread" {
		t.Fatalf("on the web: %s", on)
	}
	if on, _ := row(onB, pl.ID); on != "dismissed" {
		t.Fatalf("on her phones: %s", on)
	}
	frame := must("GET", "/api/xbin/frame-token?component=apps/mail", web, nil)["token"].(string)
	d.st.Auth.RegisterInstance("i-else", "apps/else")
	for name, c := range map[string]cred{"its page": {auth.FrameTokenHeader: frame}, "her browser": web, "nobody": nil} {
		if code, _ := say(c); code/100 != 4 {
			t.Errorf("%s says what waits: %d", name, code)
		}
	}
	say(cred{"Authorization": "Bearer i-else"})
	if on, _ := row(web, pl.ID); on != "unread" {
		t.Fatalf("after who may not end it: %s", on)
	}
	if code, out := say(mail); code != 200 || out["done"] != 1.0 {
		t.Fatalf("nothing waits: %d %v", code, out)
	}
	for _, c := range []cred{web, onA, onB} {
		if on, _ := row(c, pl.ID); on != "resolved" {
			t.Errorf("off the list: %s", on)
		}
	}

	// what it could do better: to who builds the tile, not to its page
	moved := must("POST", "/api/xbin/notify", mail, map[string]any{"user": "alice", "title": "three", "picture": "moved"})
	hint, _ := moved["hint"].(string)
	if !strings.Contains(hint, "names no place to act") || !strings.Contains(hint, "its path answered 302") {
		t.Fatalf("the hint: %q", hint)
	}
	if got := must("GET", "/api/xbin/tile-status", mail, nil)["notifyHint"]; got != hint {
		t.Errorf("tile-status to the tile's backend: %v", got)
	}
	if got, there := must("GET", "/api/xbin/tile-status", cred{auth.FrameTokenHeader: frame}, nil)["notifyHint"]; there {
		t.Errorf("tile-status to its page: %v", got)
	}
}
