package push

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/picture"
	"github.com/xbin-dev/xbin/internal/util"
)

func b64std(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	return string(b), err
}

func face(t *testing.T, w, h int) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func dataURL(b []byte) string {
	return "data:image/whatever;base64," + base64.StdEncoding.EncodeToString(b)
}

// A picture a tile sends, its bytes or a path of its own API: kept as
// xbind's own, at most 128 px, shown on the row and by the push's link. One
// that can't be used is left out and said; the notification goes all the
// same.
func TestNotifyPicture(t *testing.T) {
	src := face(t, 600, 300)
	var asked atomic.Value
	answer := func(status int, body []byte) func(context.Context, auth.Principal, string, int) (int, []byte) {
		return func(_ context.Context, p auth.Principal, path string, max int) (int, []byte) {
			asked.Store(p.Component + " " + p.Via + " " + path)
			return status, body[:min(len(body), max)]
		}
	}
	get := answer(200, src)
	r := newInboxRig(t, func(o *Options) {
		o.Limits = DefaultLimits
		o.Limits.Tile = Rate{PerHour: 1e6, Burst: 1000}
		o.Pictures.Get = func(ctx context.Context, p auth.Principal, path string, max int) (int, []byte) {
			return get(ctx, p, path, max)
		}
		o.Acts.Known = func() []string { return []string{"apps/cal", "apps/cal/nested"} }
	})
	r.register(alice, "phone", "handle-alice-1")
	send := func(pic any, extra map[string]any) (inbox.Row, string) {
		t.Helper()
		body := map[string]any{"user": "alice", "title": "x", "link": "#a", "picture": pic}
		for k, v := range extra {
			body[k] = v
		}
		code, out, _ := r.call(cal, "POST", "/notify", body)
		if code != 202 || out["id"] == nil {
			t.Fatalf("%.60v cost the notification: %d %v", pic, code, out)
		}
		row, _ := r.ib.Get("alice", out["id"].(string))
		hint, _ := out["hint"].(string)
		return row, hint
	}
	for name, pic := range map[string]string{"bytes": dataURL(src), "a path": "faces/ann?v=3", "a server path": "/api/apps/cal/faces/ann?v=3"} {
		row, hint := send(pic, map[string]any{"person": map[string]any{"name": "Ann\u202e \n  Smith\x00"}})
		got := r.ib.PictureOf("alice", row.ID)
		if got == nil || hint != "" || row.Person == nil || row.Person.Name != "Ann Smith" || row.Picture == "" {
			t.Fatalf("%s: %+v, %q", name, row, hint)
		}
		if s, ok := picture.Sniff(got.Data); !ok || s.Mime != got.Mime || s.W != 128 || s.H != 64 || bytes.Contains(src, got.Data[20:60]) {
			t.Fatalf("%s: kept %+v", name, s)
		}
	}
	if got := asked.Load(); got != "apps/cal instance /api/apps/cal/faces/ann?v=3" {
		t.Fatalf("asked %v", got)
	}
	n := len(r.relay.waitPushes(3))
	p := r.open(r.relay.pushes()[n-1])
	if p.Person == nil || p.Person.Name != "Ann Smith" || r.ib.LinkedPicture(p.Picture) == nil {
		t.Fatalf("the push: %+v", p)
	}

	for name, c := range map[string]struct {
		pic  string
		get  func(context.Context, auth.Principal, string, int) (int, []byte)
		says string
	}{
		"an SVG":                {pic: dataURL([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>")), says: "neither a PNG nor a JPEG"},
		"a WebP":                {pic: dataURL([]byte("RIFF\x00\x00\x00\x00WEBPVP8L" + strings.Repeat("\x00", 40))), says: "WebP"},
		"broken base64":         {pic: "data:image/png;base64,%%%%", says: "base64 is broken"},
		"not base64":            {pic: "data:image/png,x", says: "isn't base64"},
		"too heavy":             {pic: dataURL(make([]byte, 300<<10)), says: "over 256 KB"},
		"very heavy":            {pic: dataURL(make([]byte, 2<<20)), says: "over 256 KB"},
		"too large":             {pic: dataURL(face(t, 2049, 10)), says: "at most 2048 a side"},
		"another tile's path":   {pic: "/api/apps/other/x", says: "path of this tile's own API"},
		"a nested tile's":       {pic: "nested/x", says: "path of this tile's own API"},
		"xbind's own API":       {pic: "/api/xbin/whoami", says: "path of this tile's own API"},
		"out of the tile":       {pic: "../other/x", says: "path of this tile's own API"},
		"another host":          {pic: "https://example.com/x.png", says: "path of this tile's own API"},
		"a path not there":      {pic: "x", get: answer(404, nil), says: "its path answered 404"},
		"a path that redirects": {pic: "x", get: answer(302, src), says: "its path answered 302"},
		"a path that hangs":     {pic: "x", get: answer(0, nil), says: "didn't answer within 3 seconds"},
		"a path too heavy":      {pic: "x", get: answer(200, make([]byte, 1<<20)), says: "over 256 KB"},
	} {
		get = c.get
		row, hint := send(c.pic, nil)
		if row.Picture != "" || r.ib.PictureOf("alice", row.ID) != nil || !strings.HasPrefix(hint, "The picture was left out: ") || !strings.Contains(hint, c.says) {
			t.Errorf("%s: %q, %q; want %q", name, row.Picture, hint, c.says)
		}
		if strings.Contains(hint, c.pic) || r.s.NotifyHint("apps/cal") != hint {
			t.Errorf("%s: the hint for who builds the tile: %q", name, r.s.NotifyHint("apps/cal"))
		}
	}
	if code, _, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x", "body": strings.Repeat("x", maxNotifyBody)}); code != 413 {
		t.Errorf("a body past what is read: %d", code)
	}
}

// The answer's hint: a notification that stands and names no place to act,
// one that waits and that nothing can end. None for a quiet one, one that
// has a place, or an agent's through the door, which opens its session.
func TestNotifyHints(t *testing.T) {
	r := newInboxRig(t, nil)
	button := []any{map[string]any{"id": "a", "label": "A", "open": "#x"}}
	for name, c := range map[string]struct {
		body map[string]any
		want string
	}{
		"normal, no place":      {map[string]any{}, hintPlace},
		"important, no place":   {map[string]any{"level": "important", "collapseId": "k", "needs": true}, hintPlace},
		"a link":                {map[string]any{"link": "#x"}, ""},
		"a button":              {map[string]any{"actions": button}, ""},
		"quiet":                 {map[string]any{"level": "quiet"}, ""},
		"waits, and no key":     {map[string]any{"needs": true, "link": "#x"}, hintKey},
		"waits, nothing at all": {map[string]any{"needs": true}, hintPlace + " " + hintKey},
	} {
		c.body["user"], c.body["title"] = "alice", "x"
		code, out, _ := r.call(cal, "POST", "/notify", c.body)
		if got, _ := out["hint"].(string); code != 202 || got != c.want {
			t.Errorf("%s: %d %q, want %q", name, code, got, c.want)
		}
	}
	if h := r.s.NotifyHint("apps/other"); h != "" {
		t.Errorf("another tile's: %q", h)
	}
	// who turned the tile off is told of nothing, and the tile no more than that
	_ = r.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": inbox.CapOff}})
	if _, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"}); len(out) != 1 {
		t.Errorf("off: %v", out)
	}
}

// A caller that may notify one person needn't name them; one that notifies
// others must.
func TestNotifyOwnPersonUnnamed(t *testing.T) {
	r := newInboxRig(t, nil)
	for name, c := range map[string]struct {
		p    auth.Principal
		want int
	}{
		"alice's page":       {auth.Principal{Component: "apps/cal", UserID: "alice", Via: "frame"}, 202},
		"her terminal":       {auth.Principal{Component: "apps/cal", UserID: "alice", Via: "terminal"}, 202},
		"her partition":      {auth.Principal{Component: "apps/cal", Via: "instance", Partition: util.UserPartition("alice")}, 202},
		"the tile's backend": {cal, 400},
	} {
		if code, out, _ := r.call(c.p, "POST", "/notify", map[string]any{"title": name}); code != c.want {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if rows := r.rows("alice", inbox.ViewInbox); len(rows) != 3 {
		t.Fatalf("alice's rows: %d", len(rows))
	}
}

// The link's route, to anyone: the bytes, or one constant refusal whatever
// is wrong with the token, and a rate for each address and for all.
func TestPictureLinkRoute(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var addr atomic.Value
	addr.Store("192.0.2.1")
	r := newInboxRig(t, func(o *Options) {
		o.Now = func() time.Time { return now }
		o.Pictures.ClientIP = func(*http.Request) string { return addr.Load().(string) }
	})
	r.register(alice, "phone", "handle-alice-1")
	if code, out, _ := r.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "secret title", "picture": dataURL(face(t, 200, 200))}); code != 202 {
		t.Fatal(code, out)
	}
	token := r.open(r.relay.waitPushes(1)[0]).Picture
	get := func(token string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/push/picture/x", nil)
		req.SetPathValue("token", token)
		r.s.APIPicture(w, req)
		return w
	}
	ok := get(token)
	if ok.Code != 200 || ok.Header().Get("Content-Type") != "image/jpeg" || ok.Body.Len() == 0 || strings.Contains(ok.Body.String(), "secret") {
		t.Fatalf("the picture: %d %v", ok.Code, ok.Header())
	}
	want := fmt.Sprint(404, http.Header{"Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}, "Referrer-Policy": {"no-referrer"}, "Content-Type": {"application/json"}},
		`{"error":"no such picture"}`+"\n")
	for _, bad := range []string{"", "x", "../../notifications", strings.Repeat("A", 43), strings.Repeat("A", 4000), token[:42], token + "A", strings.ToLower(token) + "/", "n_00000000000000000000"} {
		w := get(bad)
		if got := fmt.Sprint(w.Code, w.Header(), w.Body.String()); got != want {
			t.Errorf("%.50q: %s", bad, got)
		}
	}
	for k, v := range map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'; sandbox",
		"Referrer-Policy": "no-referrer", "Cross-Origin-Resource-Policy": "same-origin", "Set-Cookie": "", "Location": ""} {
		if got := ok.Header().Get(k); got != v {
			t.Errorf("%s: %q", k, got)
		}
	}

	// one address past its rate is refused, before its token is looked at;
	// another isn't
	addr.Store("192.0.2.2")
	for i := range int(linkEach.Burst) {
		if w := get("x"); w.Code != 404 {
			t.Fatalf("%d: %d", i, w.Code)
		}
	}
	if w := get(token); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("past an address's rate: %d", w.Code)
	}
	addr.Store("192.0.2.3")
	if w := get(token); w.Code != 200 {
		t.Fatalf("another address: %d", w.Code)
	}
}

// The link's rate by address: an IPv6 network is one, addresses made up by
// the thousand share what is left, and one address can't spend everyone's.
func TestLinkLimit(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newLinkLimit(func() time.Time { return now })
	drain := func(addr string) (n int) {
		for {
			if ok, _ := l.allow(addr); !ok {
				return n
			}
			n++
		}
	}
	if n := drain("[2001:db8:1:2::1]:4000"); n != int(linkEach.Burst) {
		t.Fatalf("one address: %d", n)
	}
	if ok, _ := l.allow("2001:db8:1:2:ffff::9"); ok {
		t.Fatal("another address of the same network has a bucket of its own")
	}
	if ok, _ := l.allow("::ffff:192.0.2.9"); !ok {
		t.Fatal("another network")
	}
	if linkKeyOf("::ffff:192.0.2.9") != linkKeyOf("192.0.2.9:1") {
		t.Fatal("an IPv4 address, written as IPv6")
	}
	// everyone together
	n := int(linkEach.Burst) + 1
	for i := 0; ; i++ {
		if ok, _ := l.allow(fmt.Sprintf("10.0.%d.%d", i>>8, i&255)); !ok {
			break
		}
		n++
	}
	if n != int(linkAll.Burst) {
		t.Fatalf("all together: %d, want %g", n, linkAll.Burst)
	}
	for i := range 3 * maxLinkAddrs {
		l.allow(fmt.Sprintf("10.%d.%d.%d", 1+i>>16, i>>8&255, i&255))
	}
	if len(l.addrs) > maxLinkAddrs {
		t.Fatalf("%d buckets", len(l.addrs))
	}
	now = now.Add(time.Hour)
	if ok, _ := l.allow("2001:db8:1:2::1"); !ok {
		t.Fatal("an hour later")
	}
}
