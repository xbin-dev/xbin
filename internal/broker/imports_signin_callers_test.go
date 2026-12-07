package broker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
)

// scopeSpy notes the scope each Resolve of the import source ran with.
type scopeSpy struct {
	ImportSource
	mu     sync.Mutex
	scopes []gitsrc.Scope
}

func (s *scopeSpy) Resolve(ctx context.Context, text, ref string) (gitsrc.Resolved, error) {
	s.mu.Lock()
	s.scopes = append(s.scopes, gitsrc.ScopeOf(ctx))
	s.mu.Unlock()
	return s.ImportSource.Resolve(ctx, text, ref)
}

func (s *scopeSpy) carried() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := ""
	for _, sc := range s.scopes {
		if sc.SignIn != "" {
			out = sc.SignIn
		}
	}
	s.scopes = nil
	return out
}

// covers the review of 2026-12-07, finding 5 — signin= on resolve, create
// and attach is taken only from the callers the sign-in routes take: a
// person in their own session, or the admin tile's frame standing in for
// them. A tile's own credential — its terminal (a coding agent in it), its
// frame, its backend — and a person's workspace agent are refused (403,
// the routes' own sentence), before any run carries the draft; before,
// alice's terminal and frame in a tile holding the xbin writer grant used
// her draft.
func TestNamedSignInIsAPersonsOwn(t *testing.T) {
	w := accessWorld(t)
	gittest.HTTPBackend(t)
	ensureImports(t, w.b)
	dp := w.b.ImportPlane.(*deployments.Plane)
	w.b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers, RewriteDeploymentOwner: dp.RewriteDeploymentOwner, DeploymentSummary: dp.PrimarySummary}
	dp.AdminFrameDriver = w.b.AdminFrameDriver
	x := newE2EOn(t, w.b, w.b.Users, dp)
	const tile, admTile, mgrTile = "apps/imp", "apps/adm", "apps/mgr"
	x.importAs("alice", "calendar", tile, "")
	for rel, body := range map[string]string{admTile + "/index.html": "<h1>admin</h1>\n", mgrTile + "/index.html": "<h1>manager</h1>\n"} {
		p := filepath.Join(w.b.Reg.Root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(body), 0o644)
	}
	if err := w.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	_ = w.b.Users.SetUserTile("alice", mgrTile, users.LevelTerminal)
	_ = w.b.Users.SetUserTile("alice", admTile, users.LevelTerminal)
	if err := w.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: admTile, Target: "xbin", Role: "admin"}, registry.Grant{From: mgrTile, Target: "xbin", Role: "writer"})
	}); err != nil {
		t.Fatal(err)
	}
	store := gitauth.New(gitauth.Options{Dir: filepath.Join(w.b.Reg.Root, "data", "imports"), Vault: &signInSealer{}})
	w.b.ImportSignIns, w.b.ImportKeys = store, &fakeKeys{}
	spy := &scopeSpy{ImportSource: w.b.ImportSource}
	w.b.ImportSource = spy

	page := func(cred func(*http.Request)) func(*http.Request) {
		return func(r *http.Request) {
			cred(r)
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Sec-Fetch-Mode", "cors")
		}
	}
	sessionOf := func(user string) func(*http.Request) { _, c := w.session(user); return c }
	principalOf := func(cred func(*http.Request)) auth.Principal {
		r := httptest.NewRequest("GET", "/", nil)
		cred(r)
		p, _ := w.a.FromRequest(r)
		return p
	}
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	frameOf := func(user, comp string) func(*http.Request) {
		tok := w.a.MintFrameTokenFor(principalOf(sessionOf(user)), comp, time.Hour)
		return func(r *http.Request) { r.Header.Set(auth.FrameTokenHeader, tok) }
	}
	w.a.RegisterInstance("inst-imp", tile)
	w.a.RegisterInstance("inst-mgr", mgrTile)

	code, body := w.do("POST", "/imports/signins", `{"kind":"token","scope":"draft","source":"github.com/alice/private","username":"alice","secret":"ghp_F1_SECRET_0123456789"}`, page(sessionOf("alice")))
	if code != 201 {
		t.Fatalf("alice's draft: %d %s", code, body)
	}
	var made struct{ Signin gitauth.SignIn }
	_ = json.Unmarshal([]byte(body), &made)
	draft := made.Signin.ID

	// passes: the caller gets past every gate of resolve and create with
	// the draft; xbinWriter: a tile credential every other gate takes (its
	// tile holds the xbin writer grant), so the sign-in's own refusal is
	// what stops it. Every other caller is refused by some gate — never
	// with the draft in a run.
	for who, c := range map[string]struct {
		cred               func(*http.Request)
		passes, xbinWriter bool
	}{
		"alice's own session":                     {cred: page(sessionOf("alice")), passes: true},
		"the admin tile's frame, for alice":       {cred: page(frameOf("alice", admTile)), passes: true},
		"alice's frame of an xbin-writer tile":    {cred: page(frameOf("alice", mgrTile)), xbinWriter: true},
		"alice's terminal in an xbin-writer tile": {cred: page(bearer(w.a.MintTerminal(mgrTile, "alice"))), xbinWriter: true},
		"alice's terminal in her tile":            {cred: page(bearer(w.a.MintTerminal(tile, "alice")))},
		"alice's frame of her tile":               {cred: frameOf("alice", tile)},
		"the tile's backend":                      {cred: bearer("inst-imp")},
		"an xbin-writer tile's backend":           {cred: bearer("inst-mgr")},
		"alice's workspace agent":                 {cred: agentOf("alice")},
	} {
		for _, rt := range []struct{ name, method, path, body string }{
			{"resolve", "GET", "/imports/resolve?source=" + url.QueryEscape(x.source("mail")) + "&signin=" + draft, ""},
			{"create", "POST", "/imports", `{"source":"` + x.source("mail") + `","path":"apps/zz1","dryRun":true,"signin":"` + draft + `"}`},
			{"attach", "POST", "/imports/attach", `{"tile":"` + tile + `","source":"` + x.source("mail") + `","dryRun":true,"signin":"` + draft + `"}`},
		} {
			w.b.dials = dialGate{}
			code, out := w.do(rt.method, rt.path, rt.body, c.cred)
			x.settle()
			ran := spy.carried()
			switch {
			case c.passes && rt.name != "attach" && (code == http.StatusForbidden || code == http.StatusNotFound || (rt.name == "resolve" && ran != draft)):
				t.Errorf("%s, %s: %d %s (run carried %q)", who, rt.name, code, clipText(out, 200), ran)
			case c.passes:
			case ran != "" || code < 400:
				t.Errorf("%s, %s: %d %s — a run carried %q", who, rt.name, code, clipText(out, 200), ran)
			case c.xbinWriter && rt.name != "attach" && (code != http.StatusForbidden || !strings.Contains(out, "not a tile's credential")):
				t.Errorf("%s, %s: %d %s, want the sign-in routes' own 403", who, rt.name, code, clipText(out, 200))
			}
		}
	}
}
