package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/picture"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// imageRig is a server with bob's real agent sessions (the scripted agent)
// on two tiles: apps/u, and apps/p, which keeps each person's data apart.
type imageRig struct {
	t    *testing.T
	h    http.Handler
	s    *Server
	m    *term.Manager
	root string
}

func newImageRig(t *testing.T) *imageRig {
	t.Helper()
	bx, fake := realAgentBins(t)
	t.Setenv(agent.FakeEnv, fake)
	t.Setenv(agent.RingEnv, "30")
	h, s := impServer(t)
	root := t.TempDir()
	tiles := map[string]string{}
	for _, d := range []string{"apps/p", "apps/u"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		tiles[d] = users.LevelTerminal
	}
	for _, id := range []string{"bob", "eve"} {
		if _, err := s.Auth.Users.Upsert(users.User{ID: id, Role: users.RoleUser, Tiles: tiles}, "pw"); err != nil {
			t.Fatal(err)
		}
	}
	m := term.NewManager(root, nil)
	m.BxPath, m.Tokens = bx, s.Auth
	m.SessionPartition = func(p auth.Principal, tile, dep string) (term.Partition, error) {
		if tile != "apps/p" {
			return term.Partition{}, nil
		}
		return term.Partition{Partitioned: true, Tile: tile, Part: "user:" + p.UserID, Key: "k-" + p.UserID}, nil
	}
	m.TilePartitioned = func(path string) (string, bool) { return path, path == "apps/p" }
	m.PersonPartitionKey = func(id string) string { return "k-" + id }
	m.OnEvent = s.SessionEvent
	s.Term, s.Hub = m, events.NewHub()
	t.Cleanup(func() { // Kill only signals: the history lands under root as the session ends — wait for it
		for tile := range tiles {
			if err := m.StopTileSessions(tile); err != nil {
				t.Error(err)
			}
		}
	})
	return &imageRig{t: t, h: h, s: s, m: m, root: root}
}

func (g *imageRig) do(sid, method, path, body string, header ...string) *httptest.ResponseRecorder {
	r := withCookie(method, "/api/xbin"+path, body, sid)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, r)
	return w
}

// open is a new session of sid's on tile that took each of the prompts.
func (g *imageRig) open(sid, tile string, prompts ...string) string {
	g.t.Helper()
	var info struct{ ID string }
	w := g.do(sid, "POST", "/term/sessions", `{"cwd":"`+tile+`","kind":"agent","provider":"fake"}`)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &info) != nil {
		g.t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	g.settled(info.ID, 0)
	for i, p := range prompts {
		if w := g.do(sid, "POST", "/term/sessions/"+info.ID+"/prompt", `{"text":"`+p+`"}`); w.Code != 200 {
			g.t.Fatalf("%s: %d %s", p, w.Code, w.Body)
		}
		g.settled(info.ID, uint64(i+1))
	}
	return info.ID
}

// settled waits until the session is idle after that many turns.
func (g *imageRig) settled(id string, turns uint64) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		next, done, err := g.m.AgentWait(id)
		if err != nil {
			g.t.Fatal(err)
		}
		p, err := g.m.AgentPage(id, 0, 1)
		if err != nil {
			g.t.Fatal(err)
		}
		evs, _, _, _ := g.m.AgentEvents(id, 0)
		ended := p.State.Turn
		status := ""
		for _, e := range evs {
			var d struct {
				Turn   uint64
				Status string
			}
			_ = json.Unmarshal(e.Data, &d)
			switch e.Type {
			case agent.EvTurnEnd:
				ended = max(ended, d.Turn)
			case agent.EvStatus:
				status = d.Status
			}
		}
		if ended >= turns && status == agent.StatusIdle {
			return
		}
		select {
		case <-next:
		case <-done:
			g.t.Fatal("the session ended")
		case <-ctx.Done():
			g.t.Fatalf("never idle after turn %d (%d ended, %s)", turns, ended, status)
		}
	}
}

// reads is what sid reads of a log through its `events`: every event, from
// its pages and from the whole read; the code and body of a refusal.
func (g *imageRig) reads(sid, base string) (seqs map[uint64]agent.Event, refusal *httptest.ResponseRecorder) {
	g.t.Helper()
	seqs = map[uint64]agent.Event{}
	add := func(path string) (hasOlder bool, before uint64) {
		w := g.do(sid, "GET", path, "")
		if w.Code != 200 {
			refusal = w
			return false, 0
		}
		var p agent.Page
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			g.t.Fatal(err)
		}
		for _, e := range p.Events {
			seqs[e.Seq] = e
		}
		return p.HasOlder, p.NextBefore
	}
	add(base + "/events")
	for more, before := add(base + "/events?limit=20"); more; {
		more, before = add(fmt.Sprintf("%s/events?limit=20&before=%d", base, before))
	}
	return seqs, refusal
}

// refsIn are the pictures of evs, ref → bytes, by their events' own data.
func refsIn(t *testing.T, evs map[uint64]agent.Event) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for seq, e := range evs {
		var d struct {
			Content []struct {
				Content struct{ Type, Data string }
			}
		}
		if e.Type != agent.EvToolCall && e.Type != agent.EvToolUpdate || json.Unmarshal(e.Data, &d) != nil {
			continue
		}
		i := 0
		for _, it := range d.Content {
			if it.Content.Type != "image" {
				continue
			}
			b, err := base64.StdEncoding.DecodeString(it.Content.Data)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := picture.Sniff(b); ok {
				out[fmt.Sprintf("%d.%d", seq, i)] = b
			}
			i++
		}
	}
	return out
}

// Who reads a picture is who reads its event: for every reader the events
// routes tell apart — the person, an admin's pass, view-as, another person,
// a person on a tile that keeps data apart — each picture of a session is
// served exactly where that reader's own `events` have the event it is in,
// live and past, and refused with the words events refuse with elsewhere.
func TestAgentImageReadersAreTheEventsReaders(t *testing.T) {
	g := newImageRig(t)
	bob, eve, alice := g.s.Auth.NewSession("bob", ""), g.s.Auth.NewSession("eve", ""), g.s.Auth.NewSession("alice", "")
	who := map[string]string{"bob": bob, "eve": eve, "an admin": alice, "an admin viewing as bob": viewAs(t, g.h, alice, "bob")}

	// two pictures' turns with a ring's worth of work between and after them
	u := g.open(bob, "apps/u", "media", "long 20", "media")
	p := g.open(bob, "apps/p", "media", "long 20", "media")

	// what each of them reads: how many of the pictures bob has
	check := func(kind string, base func(id string) string, want map[string][2]string) {
		t.Helper()
		for col, id := range []string{u, p} {
			all, _ := g.reads(bob, base(id))
			pics := refsIn(t, all)
			if len(pics) < 8 {
				t.Fatalf("%s %s: bob reads %d pictures, the script has more", kind, id, len(pics))
			}
			for name, sid := range who {
				theirs, refusal := g.reads(sid, base(id))
				got := 0
				for ref, bytes := range pics {
					w := g.do(sid, "GET", base(id)+"/image?ref="+ref, "")
					small := g.do(sid, "GET", base(id)+"/image?w=64&ref="+ref, "") // (a copy bob's own read may have made)
					seq, _, _ := agent.ParseRef(ref)
					_, reads := theirs[seq]
					switch {
					case refusal != nil:
						if w.Code != refusal.Code || w.Body.String() != refusal.Body.String() || small.Code != refusal.Code {
							t.Errorf("%s, %s, picture %s: %d %.120q; its events: %d %s", kind, name, ref, w.Code, w.Body, refusal.Code, refusal.Body)
						}
					case reads:
						got++
						if w.Code != 200 || w.Body.String() != string(bytes) || small.Code != 200 {
							t.Errorf("%s, %s reads event %d and not its picture: %d, %d", kind, name, seq, w.Code, small.Code)
						}
					default:
						if w.Code != http.StatusGone || small.Code != http.StatusGone {
							t.Errorf("%s, %s doesn't read event %d; its picture: %d, a copy %d", kind, name, seq, w.Code, small.Code)
						}
					}
				}
				// (so that the rule is not kept by everyone reading everything, or nothing)
				is := "all"
				switch {
				case refusal != nil:
					is = fmt.Sprint(refusal.Code)
				case got == 0:
					is = "none"
				case got < len(pics):
					is = "some"
				}
				if is != want[name][col] {
					t.Errorf("%s on %s: %s reads %s of the pictures, want %s", kind, []string{"apps/u", "apps/p"}[col], name, is, want[name][col])
				}
			}
		}
	}
	check("live", func(id string) string { return "/term/sessions/" + id }, map[string][2]string{
		"bob":                     {"all", "all"}, // from the kept log: his alone
		"an admin":                {"some", "403"},
		"an admin viewing as bob": {"all", "403"},
		"eve":                     {"403", "403"},
	})
	for _, tile := range []string{"apps/u", "apps/p"} {
		if err := g.m.StopTileSessions(tile); err != nil {
			t.Fatal(err)
		}
	}
	check("past", func(id string) string { return "/agent/history/" + id }, map[string][2]string{
		"bob":                     {"all", "all"},
		"an admin":                {"404", "404"},
		"an admin viewing as bob": {"all", "404"},
		"eve":                     {"404", "404"},
	})
}

// A past session on its person's saved sign-in, or on a home kept encrypted
// for them, is theirs alone: view-as gets for a picture of it the 403 it
// gets for its events. A session's own token reads one of its own kind of
// home only.
func TestAgentHistoryImageBars(t *testing.T) {
	g := newImageRig(t)
	bob, alice := g.s.Auth.NewSession("bob", ""), g.s.Auth.NewSession("alice", "")
	view := viewAs(t, g.h, alice, "bob")
	dir := filepath.Join(g.root, "data", "agent-history", "bob", util.CompKey("apps/u"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shot := pngOf(t, 40, 20, 255)
	for id, more := range map[string]string{"a1": `,"signin":true`, "a2": `,"homeKept":"encrypted:0123456789abcdef0123456789abcdef"`, "a3": `,"home":"fresh"`, "a4": ""} {
		ev, _ := json.Marshal(agent.New(agent.EvToolUpdate, map[string]any{"id": "t", "content": []any{imageItem(shot)}}).Data)
		f := fmt.Sprintf(`{"meta":{"id":%q,"cwd":"apps/u","provider":"fake","created":"x","ended":"y","turns":1%s},"events":[{"seq":7,"ts":1,"type":"tool.update","data":%s}]}`, id, more, ev)
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]int{"a1": 403, "a2": 403, "a3": 200, "a4": 200} {
		evs, img := g.do(view, "GET", "/agent/history/"+id+"/events", ""), g.do(view, "GET", "/agent/history/"+id+"/image?ref=7.0", "")
		if evs.Code != want || img.Code != want || (want == 403 && evs.Body.String() != img.Body.String()) {
			t.Errorf("view-as on %s: events %d, image %d %.200s; want %d", id, evs.Code, img.Code, img.Body, want)
		}
		if w := g.do(bob, "GET", "/agent/history/"+id+"/image?ref=7.0", ""); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), shot) {
			t.Errorf("bob on his own %s: %d", id, w.Code)
		}
	}
	// a terminal's token of the tile whose session is gone reads no entry (D255), and no picture of one
	tok := auth.Principal{Component: "apps/u", UserID: "bob", Via: "terminal", User: &users.User{ID: "bob", Role: users.RoleUser, Tiles: map[string]string{"apps/u": users.LevelTerminal}}}
	for _, id := range []string{"a3", "a4"} {
		serve := func(f http.HandlerFunc, q string) int {
			r := httptest.NewRequest("GET", "/x?"+q, nil)
			r.SetPathValue("id", id)
			w := httptest.NewRecorder()
			f(w, r.WithContext(auth.WithPrincipal(r.Context(), tok)))
			return w.Code
		}
		if e, i := serve(g.s.apiAgentHistoryEvents, ""), serve(g.s.apiAgentHistoryImage, "ref=7.0"); e != 404 || i != 404 {
			t.Errorf("a gone session's token on %s: events %d, image %d", id, e, i)
		}
	}
	// what isn't there: never was (404), was (410: this entry's log starts at 7), an event with fewer pictures
	for ref, want := range map[string]int{"8.0": 404, "6.0": 410, "7.1": 404} {
		if w := g.do(bob, "GET", "/agent/history/a4/image?ref="+ref, ""); w.Code != want || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s, want %d", ref, w.Code, w.Body, want)
		}
	}
}

func imageItem(b []byte) map[string]any {
	return map[string]any{"type": "content", "content": map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(b)}}
}

func pngOf(t *testing.T, w, h int, alpha uint8) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		m.SetNRGBA(i%w, i/w, color.NRGBA{uint8(i * 7), uint8(i * 13), uint8(i / w), alpha})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// entry writes a past session of bob's on apps/u whose log is one event, seq
// 7, with these image items.
func (g *imageRig) entry(id string, items ...any) {
	g.t.Helper()
	dir := filepath.Join(g.root, "data", "agent-history", "bob", util.CompKey("apps/u"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		g.t.Fatal(err)
	}
	f := fmt.Sprintf(`{"meta":{"id":%q,"cwd":"apps/u","provider":"fake","created":"x","ended":"y","turns":1},"events":[{"seq":7,"ts":1,"type":"tool.update","data":%s}]}`,
		id, agent.New(agent.EvToolUpdate, map[string]any{"id": "t", "content": items}).Data)
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(f), 0o644); err != nil {
		g.t.Fatal(err)
	}
}

// The answer: the bytes, typed by what they are and never by what was
// declared, with a header under which nothing in them runs, and a tag that
// spares them the second time, to whoever may still read them.
func TestAgentImageAnswer(t *testing.T) {
	g := newImageRig(t)
	bob, eve := g.s.Auth.NewSession("bob", ""), g.s.Auth.NewSession("eve", "")
	shot := pngOf(t, 900, 600, 255)
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x3f\x06\x00\x83\x03\x00"), make([]byte, 300<<10)...)
	torn := imageItem(shot)
	torn["content"].(map[string]any)["data"] = base64.StdEncoding.EncodeToString(shot) + "?"
	g.entry("b1", imageItem(shot), imageItem([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)), imageItem(webp), torn)
	const at = "/agent/history/b1/image"
	for q, want := range map[string]struct {
		code int
		body any // the bytes; a copy's Info; words of the refusal
	}{
		"?ref=7.0":        {200, shot},
		"?ref=7.0&w=200":  {200, picture.Info{Mime: picture.JPEG, W: 256, H: 171}},
		"?ref=7.0&w=256":  {200, picture.Info{Mime: picture.JPEG, W: 256, H: 171}},
		"?ref=7.0&w=9999": {200, shot},              // never enlarged, and light: itself
		"?ref=7.1":        {404, "no such picture"}, // an SVG is a document: it is served as nothing
		"?ref=7.2":        {200, webp},
		"?ref=7.2&w=64":   {422, "WebP"},
		"?ref=7.3":        {422, "not base64"},
		"?ref=7.3&w=64":   {422, "not base64"},
		"?ref=7.4":        {404, "no such picture"},
		"?ref=8.0":        {404, "no such event"},
		"?ref=6.0":        {410, "no longer kept"},
		"":                {400, "need ?ref="}, "?ref=7": {400, "need"}, "?ref=7.0&w=": {400, "need"}, "?ref=7.0&w=0": {400, "need"}, "?ref=7.0&w=x": {400, "need"},
	} {
		w := g.do(bob, "GET", at+q, "")
		h, b := w.Header(), w.Body.Bytes()
		if w.Code != want.code {
			t.Errorf("%s: %d %.200q, want %d", q, w.Code, b, want.code)
			continue
		}
		if want.code != 200 {
			if !strings.Contains(string(b), want.body.(string)) || h.Get("Content-Type") != "application/json" || h.Get("ETag") != "" {
				t.Errorf("%s: %q %v", q, b, h)
			}
			continue
		}
		info, _ := picture.Sniff(b)
		if raw, ok := want.body.([]byte); ok && !bytes.Equal(b, raw) || !ok && info != want.body {
			t.Errorf("%s: %d bytes, %+v", q, len(b), info)
		}
		tag := h.Get("ETag")
		if h.Get("Content-Type") != info.Mime || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" ||
			h.Get("Cache-Control") != "private, no-cache" || tag == "" || h.Get("Content-Length") != fmt.Sprint(len(b)) {
			t.Errorf("%s: its header: %v", q, h)
		}
		if w := g.do(bob, "GET", at+q, "", "If-None-Match", `"x", `+tag); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
			t.Errorf("%s again: %d, %d bytes, %v", q, w.Code, w.Body.Len(), w.Header())
		}
		if w := g.do(eve, "GET", at+q, "", "If-None-Match", tag); w.Code != 404 || w.Header().Get("ETag") != "" {
			t.Errorf("%s to someone else who knows its tag: %d %v", q, w.Code, w.Header())
		}
		if w := g.do(bob, "HEAD", at+q, ""); w.Code != 200 || w.Body.Len() != 0 {
			t.Errorf("HEAD %s: %d, %d bytes", q, w.Code, w.Body.Len())
		}
	}
	if a, b := g.do(bob, "GET", at+"?ref=7.0", "").Header().Get("ETag"), g.do(bob, "GET", at+"?ref=7.0&w=64", "").Header().Get("ETag"); a == b {
		t.Error("the picture and its copy have one tag")
	}
}

// Two copies are made at a time: a third request waits for its turn, holding
// nothing, and goes when its client does.
func TestAgentImageTwoAtATime(t *testing.T) {
	g := newImageRig(t)
	bob := g.s.Auth.NewSession("bob", "")
	g.entry("b1", imageItem(pngOf(t, 901, 601, 255)))
	defer func(c *copyCache) { imageCopies = c }(imageCopies)
	imageCopies = &copyCache{max: 1 << 20} // (a copy kept from another run is answered at once)
	for range cap(imagesScaled) {
		imagesScaled <- struct{}{}
	}
	ctx, gone := context.WithCancel(context.Background())
	done := make(chan *httptest.ResponseRecorder)
	go func() {
		w := httptest.NewRecorder()
		g.h.ServeHTTP(w, withCookie("GET", "/api/xbin/agent/history/b1/image?ref=7.0&w=64", "", bob).WithContext(ctx))
		done <- w
	}()
	for late := time.Now().Add(20 * time.Second); len(imagesInHand) == 0; runtime.Gosched() { // it is looked up, and comes to wait
		if time.Now().After(late) {
			t.Fatal("the request never began")
		}
	}
	// what needs no scaling is answered meanwhile
	if w := g.do(bob, "GET", "/agent/history/b1/image?ref=7.0", ""); w.Code != 200 {
		t.Errorf("the picture itself, while two copies are made: %d", w.Code)
	}
	select {
	case w := <-done:
		t.Fatalf("a third copy was made: %d", w.Code)
	default:
	}
	gone()
	if w := <-done; w.Body.Len() != 0 {
		t.Errorf("a request that went: %d %q", w.Code, w.Body)
	}
	for range cap(imagesScaled) {
		imagesScaled.give()
	}
	if w := g.do(bob, "GET", "/agent/history/b1/image?ref=7.0&w=64", ""); w.Code != 200 {
		t.Errorf("once the two are made: %d", w.Code)
	}
	if len(imagesScaled) != 0 || len(imagesInHand) != 0 {
		t.Errorf("slots still taken: %d scaling, %d in hand", len(imagesScaled), len(imagesInHand))
	}
}

// The copies kept are the last used, within their bytes.
func TestCopyCache(t *testing.T) {
	c := &copyCache{max: 10000}
	key := func(i int) copyKey { return copyKey{width: i} }
	for i := range 30 {
		c.put(&copyEntry{key: key(i), body: make([]byte, 744)}) // 1000 each, with itself
		c.put(&copyEntry{key: key(i), body: make([]byte, 744)}) // (made twice at once: kept once)
		c.get(key(0))
	}
	var kept []int
	for i := range 30 {
		if _, ok := c.byKey[key(i)]; ok {
			kept = append(kept, i)
		}
	}
	if fmt.Sprint(kept) != "[0 21 22 23 24 25 26 27 28 29]" || c.size != 10000 || c.order.Len() != 10 {
		t.Errorf("kept %v, %d bytes, %d entries", kept, c.size, c.order.Len())
	}
	if c.put(&copyEntry{key: key(99), body: make([]byte, 5000)}); c.order.Len() != 10 {
		t.Error("one copy took the place of many")
	}
}
