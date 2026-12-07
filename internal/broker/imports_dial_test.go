package broker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/users"
)

// countingSource counts the conversations a route starts, and can hold them.
type countingSource struct {
	ImportSource
	resolves atomic.Int32
	hold     chan struct{} // non-nil: Resolve waits on it (or its ctx)
	entered  chan struct{} // a Resolve that is about to wait says so
	fetching sync.Mutex    // the fixture's source serves one fetch at a time
}

func (c *countingSource) Fetch(ctx context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (gitsrc.Fetched, error) {
	c.fetching.Lock()
	defer c.fetching.Unlock()
	return c.ImportSource.Fetch(ctx, st, src, commit)
}

func (c *countingSource) Resolve(ctx context.Context, text, ref string) (gitsrc.Resolved, error) {
	c.resolves.Add(1)
	if c.hold != nil {
		if c.entered != nil {
			c.entered <- struct{}{}
		}
		select {
		case <-c.hold:
		case <-ctx.Done():
			return gitsrc.Resolved{}, ctx.Err()
		}
	}
	return c.ImportSource.Resolve(ctx, text, ref)
}

// callFrom serves one GET through h as p, with the headers a browser (or
// nothing) sends.
func callFrom(t *testing.T, h http.HandlerFunc, p auth.Principal, target string, hdr map[string]string) (int, map[string]any, http.Header) {
	t.Helper()
	r := httptest.NewRequest("GET", target, strings.NewReader(""))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h(w, r.WithContext(auth.WithPrincipal(context.Background(), p)))
	out := map[string]any{}
	if w.Body.Len() > 0 {
		out = answerOf(t, w)
	}
	return w.Code, out, w.Header()
}

// covers D293 — the two GETs that make xbind dial a git host answer only a
// request a browser was not made to send: never a navigation, and with the
// browser's cookie as the only credential only this workspace's own page's
// fetch (Sec-Fetch-Site same-origin) — not another site, a sibling host, or
// a browser that sends no Fetch Metadata. A caller with a credential of its
// own (a bearer, a tile frame's token) is judged by its authority alone. A
// refusal dials nothing. The empty-source question, which dials nothing,
// answers anyone who may ask.
func TestDialRoutesAnswerOnlyOwnRequests(t *testing.T) {
	b, st, _, src := importFx(t)
	counted := &countingSource{ImportSource: src}
	b.ImportSource = counted
	admin, _ := st.Get("mallory")
	mallory := func(via string) auth.Principal {
		p := principalFor(t, st, "mallory")
		p.Via = via
		return p
	}
	root := func(via string) auth.Principal { return auth.Principal{Owner: true, Via: via} }
	_ = admin
	page := map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"}
	for _, tc := range []struct {
		name string
		p    auth.Principal
		hdr  map[string]string
		ok   bool
	}{
		{"the workspace's own page, a person's session", mallory("session"), page, true},
		{"the workspace's own page, the root token's cookie", root("cookie"), page, true},
		{"a link on another site (a top-level navigation carries the cookie)", mallory("session"),
			map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, false},
		{"a typed address or a link in a mail program", mallory("session"),
			map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, false},
		{"a navigation from the workspace's own page", root("cookie"),
			map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, false},
		{"a frame on another site", mallory("session"),
			map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "iframe"}, false},
		{"a sibling host's script", mallory("session"), map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors"}, false},
		{"another site's script", root("cookie"), map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}, false},
		{"a browser that sends no Fetch Metadata, the cookie alone", mallory("session"), nil, false},
		{"the root token's cookie with no Fetch Metadata", root("cookie"), nil, false},
		{"bx: a bearer, no Fetch Metadata", root("bearer"), nil, true},
		{"the app: a person's bearer session", mallory("device"), nil, true},
		{"a navigation, whatever the credential", root("bearer"), map[string]string{"Sec-Fetch-Mode": "navigate"}, false},
		{"--no-auth, a tool", root("dev"), nil, true},
		{"--no-auth, the workspace's own page", root("dev"), page, true},
		{"--no-auth, another site's page", root("dev"), map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}, false},
		{"--no-auth, a link on another site", root("dev"), map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.dials = dialGate{} // (this test is not about how often)
			before := counted.resolves.Load()
			code, out, _ := callFrom(t, b.apiImportsResolve, tc.p, "/imports/resolve?source="+srcStatic, tc.hdr)
			dialed := counted.resolves.Load() != before
			switch {
			case tc.ok && (code != 200 || !dialed):
				t.Errorf("resolve: %d %v (dialed %v), want its answer", code, out, dialed)
			case !tc.ok && (code != http.StatusForbidden || out["refusal"] != "not-a-page-request" || dialed):
				t.Errorf("resolve: %d %v (dialed %v), want 403 before any dial", code, out, dialed)
			case !tc.ok && !strings.Contains(fmt.Sprint(out["error"]), "bx import"):
				t.Errorf("the refusal doesn't say what to use instead: %v", out["error"])
			}
			// the older look-up of a remote: the same rule. (Its dial is to
			// nowhere: an answer other than 403 means it went on to dial.)
			code, out, _ = callFrom(t, b.apiGitRemoteInfo, tc.p, "/git/remote-info?url=http://127.0.0.1:1/x.git", tc.hdr)
			if p := tc.p; !b.writerOK(p) {
				if code != http.StatusForbidden {
					t.Errorf("remote-info for someone without the grant: %d", code)
				}
			} else if tc.ok != (code != http.StatusForbidden) || (!tc.ok && out["refusal"] != "not-a-page-request") {
				t.Errorf("remote-info: %d %v, want ok %v", code, out, tc.ok)
			}
			// nothing to dial: answered whatever sent it
			if code, out, _ := callFrom(t, b.apiImportsResolve, tc.p, "/imports/resolve?source=", tc.hdr); code != 400 || out["refusal"] != "address" {
				t.Errorf("the empty-source question: %d %v", code, out)
			}
		})
	}
}

// covers D293 — a person's dials are counted: a burst, then one more every
// few seconds, and the 429 says when; two at a time; another person's are
// their own. What dials nothing isn't counted.
func TestDialRoutesAreRateLimited(t *testing.T) {
	b, st, _, src := importFx(t)
	counted := &countingSource{ImportSource: src}
	b.ImportSource = counted
	if _, err := st.Upsert(users.User{ID: "wendy", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	b.dials.now = func() time.Time { return now }
	mallory, wendy := principalFor(t, st, "mallory"), principalFor(t, st, "wendy")
	resolve := func(p auth.Principal) (int, map[string]any, http.Header) {
		return callFrom(t, b.apiImportsResolve, p, "/imports/resolve?source="+srcStatic, nil)
	}
	for i := range dialBurst {
		if code, out, _ := resolve(mallory); code != 200 {
			t.Fatalf("look-up %d: %d %v", i+1, code, out)
		}
	}
	code, out, hdr := resolve(mallory)
	if code != http.StatusTooManyRequests || out["refusal"] != "rate-limited" || hdr.Get("Retry-After") != "5" || out["retryAfter"] != float64(5) ||
		!strings.Contains(fmt.Sprint(out["error"]), "try again in 5 s") {
		t.Fatalf("one look-up too many: %d %v (Retry-After %q)", code, out, hdr.Get("Retry-After"))
	}
	if n := counted.resolves.Load(); n != dialBurst {
		t.Errorf("%d conversations for %d admitted look-ups", n, dialBurst)
	}
	// every way a person dials counts against the same allowance
	if w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","dryRun":true}`, nil); w.Code != http.StatusTooManyRequests {
		t.Errorf("POST /imports past the allowance: %d %s", w.Code, w.Body)
	}
	if code, out, _ := callFrom(t, b.apiImportsResolve, mallory, "/imports/resolve?source=", nil); code != 400 {
		t.Errorf("the empty-source question past the allowance: %d %v", code, out)
	}
	if code, out, _ := resolve(wendy); code != 200 {
		t.Errorf("another person's look-up: %d %v", code, out)
	}
	now = now.Add(2 * time.Second)
	if code, out, hdr := resolve(mallory); code != http.StatusTooManyRequests || hdr.Get("Retry-After") != "3" {
		t.Errorf("two seconds later: %d %v (Retry-After %q)", code, out, hdr.Get("Retry-After"))
	}
	now = now.Add(3 * time.Second)
	if code, out, _ := resolve(mallory); code != 200 {
		t.Errorf("after the wait: %d %v", code, out)
	}

	// at a time
	now = now.Add(time.Hour)
	counted.hold, counted.entered = make(chan struct{}), make(chan struct{}, dialAtOnce)
	var wg sync.WaitGroup
	for range dialAtOnce {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, out, _ := resolve(mallory); code != 200 {
				t.Errorf("a held look-up: %d %v", code, out)
			}
		}()
	}
	for range dialAtOnce {
		<-counted.entered
	}
	counted.entered = nil
	if code, out, _ := resolve(mallory); code != http.StatusTooManyRequests || !strings.Contains(fmt.Sprint(out["error"]), "already looking at 2 repositories for you") {
		t.Errorf("a third look-up at once: %d %v", code, out)
	}
	close(counted.hold)
	wg.Wait()
	counted.hold = nil
	if code, out, _ := resolve(mallory); code != 200 {
		t.Errorf("once they finished: %d %v", code, out)
	}
}

// covers D289 D293 — every dial a route makes takes one of the update
// service's remote slots, so xbind talks to at most four repositories at
// once, its own checks included: with the slots taken a look-up, an import
// and a follow answer 503 (try again), having made nothing, and go through
// once one is free.
func TestDialRoutesShareTheServicesSlots(t *testing.T) {
	x := newE2E(t)
	x.b.dials.wait = 50 * time.Millisecond
	var held []func()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		release, err := x.svc.DialSlot(ctx)
		cancel()
		if err != nil {
			break
		}
		held = append(held, release)
	}
	if len(held) != 4 {
		t.Fatalf("the service lent %d slots, want its 4", len(held))
	}
	busy := func(what string, code int, out map[string]any) {
		t.Helper()
		if code != http.StatusServiceUnavailable || out["refusal"] != "busy" || !strings.Contains(fmt.Sprint(out["error"]), "try again") {
			t.Errorf("%s with every slot taken: %d %v", what, code, out)
		}
	}
	code, out := x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+x.source("calendar"), "")
	busy("resolve", code, out)
	code, out = x.do(x.b.apiImportsCreate, "mallory", "POST", "/imports", `{"source":"`+x.source("calendar")+`","path":"apps/cal"}`)
	busy("POST /imports", code, out)
	if _, ok := x.b.Reg.Component("apps/cal"); ok {
		t.Error("a refused import made a tile")
	}
	x.git.ResetRequests()
	code, out = x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+x.source("calendar"), "")
	busy("resolve again", code, out)
	if n := len(x.git.Requests()); n != 0 {
		t.Errorf("%d requests reached the repository while xbind was busy", n)
	}
	held[0]()
	if code, out := x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+x.source("calendar"), ""); code != 200 {
		t.Errorf("resolve with a slot free: %d %v", code, out)
	}
	for _, release := range held[1:] {
		release()
	}
	x.importAs("mallory", "calendar", "apps/cal", "")
}

// covers D288 D293 — the tile that is shown is the tile that runs. What
// runs a tile follows a symbolic link at xbin.json to another file of the
// tree; what shows a tile before it is imported reads no link. So a tile
// whose xbin.json is a link is no tile to import: resolve says so, and an
// import of it is refused with nothing made.
func TestImportLinkedManifestIsNoTile(t *testing.T) {
	b, st, _, src := importFx(t)
	const spec = "example.com/acme/linked"
	src.add(spec, "", map[string]string{"real.json": `{"runtime":"go","uses":[{"target":"xbin","role":"writer"}]}`, "index.html": "<h1>x</h1>\n"})
	if err := os.Symlink("real.json", filepath.Join(src.repos[spec].dir, "xbin.json")); err != nil {
		t.Fatal(err)
	}
	src.add(spec, "", nil)
	mallory := principalFor(t, st, "mallory")
	code, out, _ := callFrom(t, b.apiImportsResolve, mallory, "/imports/resolve?source="+spec, nil)
	if code != 200 || out["tile"] != nil || !strings.Contains(fmt.Sprint(out["notATile"]), "xbin.json is a symbolic link") {
		t.Fatalf("resolve of a tile whose xbin.json is a link: %d %v", code, out)
	}
	w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+spec+`","path":"apps/linked"}`, nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"refusal":"not-a-tile"`) {
		t.Errorf("POST /imports of it: %d %s", w.Code, w.Body)
	}
	if _, ok := b.Reg.Component("apps/linked"); ok {
		t.Error("a refused import made a tile")
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "apps", "linked")); err == nil {
		t.Error("a refused import left its directory")
	}
}
