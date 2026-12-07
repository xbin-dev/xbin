package gitsrc

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// The leak tests of D296: a token the workspace keeps reaches git for the
// one https host it was made for, and nothing else — no argv, no error
// text (even when the server echoes the Authorization header back into its
// error page), no log line, no other host (a redirect, a run that dials
// elsewhere), no plain-http address.

// The fake secret: long, with characters a shell or a URL would treat
// specially, so an encoding of it shows up too.
const (
	testUser  = "ana"
	testToken = "ghp_S3cr3t+t0k/en=$(x)`y`'z\"w"
)

// basicServer is an https front of a gittest server that requires Basic
// auth (user, token) and echoes every Authorization header it gets into
// the body of the error it answers with — what a hostile or careless host
// does. seen records every Authorization header that reached it.
type basicServer struct {
	URL  string
	mu   sync.Mutex
	seen []string
	// redirectTo, when set, answers an authorised request with a redirect
	// there instead of the repository.
	redirectTo string
	status     int // the refusal's status (401 default)
	hits       int // requests answered
}

func (b *basicServer) auths() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.seen...)
}

func newBasicServer(t *testing.T, backend string, user, token string) *basicServer {
	t.Helper()
	target, _ := url.Parse(backend)
	proxy := httputil.NewSingleHostReverseProxy(target)
	b := &basicServer{status: http.StatusUnauthorized}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		b.mu.Lock()
		b.hits++
		if h != "" {
			b.seen = append(b.seen, h)
		}
		redirect, status := b.redirectTo, b.status
		b.mu.Unlock()
		u, p, ok := r.BasicAuth()
		if !ok || u != user || p != token {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(status)
			// the echo: the header as sent, and the password it carries
			fmt.Fprintf(w, "denied: Authorization: %s\ndenied: password=%s user=%s\n", h, p, u)
			return
		}
		if redirect != "" {
			http.Redirect(w, r, redirect+r.URL.Path+"?"+r.URL.RawQuery, http.StatusFound)
			return
		}
		r.Header.Del("Authorization")
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	b.URL = srv.URL
	return b
}

// fakeSignIns hands out what its function says.
type fakeSignIns func(s Scope, url string) (*Auth, string, error)

func (f fakeSignIns) Use(s Scope, url string) (*Auth, string, error) { return f(s, url) }

// hostToken is a store that has one token sign-in for host, and hands it
// to every run that dials there over https.
func hostToken(host, user, token string) fakeSignIns {
	return func(_ Scope, raw string) (*Auth, string, error) {
		d, ok := Dialed(raw)
		if !ok || d.Host != host || d.Scheme != "https" {
			return nil, "", nil
		}
		return TokenAuth(Ref{ID: "sg_000000000001", Scope: "workspace", Host: host, Username: user}, []byte(token)), "sg_000000000001", nil
	}
}

// captured is every confined run's argv and the error each answered.
type captured struct {
	mu   sync.Mutex
	argv [][]string
	env  [][]string
	net  []confine.Net
}

func capture(r *Remote) *captured {
	c := &captured{}
	r.run = func(ctx context.Context, cmd confine.Cmd) (confine.Result, error) {
		c.mu.Lock()
		c.argv = append(c.argv, append([]string(nil), cmd.Argv...))
		c.env = append(c.env, append([]string(nil), cmd.Env...))
		c.net = append(c.net, cmd.Net)
		c.mu.Unlock()
		return confine.Run(ctx, cmd)
	}
	return c
}

// secretForms is every spelling of the test's secret a leak would take.
func secretForms(user, token string) []string {
	basic := user + ":" + token
	return []string{token, base64.StdEncoding.EncodeToString([]byte(basic)), base64.RawStdEncoding.EncodeToString([]byte(basic)),
		base64.StdEncoding.EncodeToString([]byte(token)), url.QueryEscape(token), "ghp_S3cr3t"}
}

// leaks names where a secret shows in s.
func leaks(s string, forms []string) []string {
	var out []string
	for _, f := range forms {
		if f != "" && strings.Contains(s, f) {
			out = append(out, f)
		}
	}
	return out
}

// errText is everything an error says, down its whole chain.
func errText(err error) string {
	var b strings.Builder
	seen := map[error]bool{}
	var walk func(error)
	walk = func(e error) {
		if e == nil || seen[e] {
			return
		}
		seen[e] = true
		fmt.Fprintf(&b, "%v\n%+v\n%#v\n", e, e, e)
		var ge *Error
		if errors.As(e, &ge) {
			b.WriteString(ge.Msg + "\n" + ge.Git + "\n")
		}
		var ee *confine.ExitError
		if errors.As(e, &ee) {
			b.WriteString(ee.Stderr + "\n")
		}
		switch u := e.(type) {
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		case interface{ Unwrap() []error }:
			for _, x := range u.Unwrap() {
				walk(x)
			}
		}
	}
	walk(err)
	return b.String()
}

// logCapture makes slog's default write into a buffer for the test.
func logCapture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	var mu sync.Mutex
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedWriter{&buf, &mu}, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

type lockedWriter struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func tlsRemote(t *testing.T) *Remote {
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.PrivateHosts = func() bool { return true } // (the test's hosts are this machine's)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	return r
}

// covers D296 — a token sign-in opens a private https repository, and
// leaves the run with nothing of it anywhere a person, a log or another
// host could read.
func TestTokenSignInNeverLeaks(t *testing.T) { // not parallel: it captures the default logger
	logs := logCapture(t)
	backend := gittest.NewServer(t, gittest.Options{})
	tr := newTileRepo(t, backend, "acme/tiles")
	front := newBasicServer(t, backend.URL, testUser, testToken)
	host := strings.TrimPrefix(front.URL, "https://")
	repoURL := front.URL + "/acme/tiles.git"
	forms := secretForms(testUser, testToken)

	// anonymous: refused, and the error says a token sign-in would help
	r := tlsRemote(t)
	_, err := r.Resolve(ctx(t), repoURL+"@main", "")
	var ge *Error
	if !errors.As(err, &ge) || ge.NeedsSignIn == nil || ge.NeedsSignIn.Host != host || ge.NeedsSignIn.Prefix != "acme/tiles" ||
		len(ge.NeedsSignIn.Kinds) != 1 || ge.NeedsSignIn.Kinds[0] != KindToken || ge.SignIn != nil {
		t.Fatalf("anonymous: %v (%+v)", err, ge)
	}
	if !strings.Contains(ge.Msg, "a sign-in for "+host) {
		t.Errorf("the sentence offers no sign-in: %s", ge.Msg)
	}

	// the right sign-in: resolves and fetches
	r = tlsRemote(t)
	r.SignIns = hostToken(host, testUser, testToken)
	runs := capture(r)
	res, err := r.Resolve(ctx(t), repoURL+"@main", "")
	if err != nil || res.Version.Commit != tr.c3 {
		t.Fatalf("with the sign-in: %+v %v", res, err)
	}
	st := stage(t, r, key1)
	if _, err := r.Fetch(ctx(t), st, src(repoURL, "tiles/cal", branch("main")), tr.c3); err != nil {
		t.Fatalf("fetch with the sign-in: %v", err)
	}
	if len(front.auths()) == 0 {
		t.Fatal("the sign-in never reached the host it was made for")
	}

	// a wrong token: the sentence says the sign-in was refused, by its kind
	// and user name — with the server echoing what it got into its errors
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		front.mu.Lock()
		front.status = status
		front.mu.Unlock()
		bad := tlsRemote(t)
		bad.SignIns = hostToken(host, testUser, testToken+"-wrong")
		badRuns := capture(bad)
		_, err = bad.Resolve(ctx(t), repoURL+"@main", "")
		ge = nil
		if !errors.As(err, &ge) || ge.SignIn == nil || ge.SignIn.Username != testUser || ge.SignIn.Kind != KindToken ||
			!strings.Contains(ge.Msg, "refused the token sign-in of "+testUser) {
			t.Errorf("%d: a refused sign-in: %v (%+v)", status, err, ge)
		}
		wrongForms := append(secretForms(testUser, testToken+"-wrong"), forms...)
		if l := leaks(errText(err), wrongForms); len(l) > 0 {
			t.Errorf("%d: the error carries the secret (%q): %s", status, l, errText(err))
		}
		for _, argv := range badRuns.argv {
			if l := leaks(strings.Join(argv, "\x00"), wrongForms); len(l) > 0 {
				t.Errorf("%d: an argv carries the secret: %q", status, argv)
			}
		}
	}
	front.mu.Lock()
	front.status = http.StatusUnauthorized
	front.mu.Unlock()

	// no argv of any run carried it; the helper names variables only
	attached := false
	for _, argv := range runs.argv {
		if l := leaks(strings.Join(argv, "\x00"), forms); len(l) > 0 {
			t.Errorf("an argv carries the secret: %q", argv)
		}
		for _, a := range argv {
			if strings.HasPrefix(a, "credential.https://"+host+".helper=") {
				attached = true
			}
			if strings.HasPrefix(a, "credential.") && strings.Contains(a, ".helper=") && !strings.HasPrefix(a, "credential.https://"+host+".helper=") && a != "credential.helper=" {
				t.Errorf("a helper for anything but the host: %q", a)
			}
		}
	}
	if !attached {
		t.Error("no run had the host's credential helper")
	}
	// a run that dials nothing (reading the stage) never has one
	local := 0
	for i, n := range runs.net {
		if n != confine.NetNone {
			continue
		}
		local++
		all := strings.Join(runs.argv[i], "\x00") + strings.Join(runs.env[i], "\x00")
		if strings.Contains(all, "credential.https") || strings.Contains(all, envSecret) || len(leaks(all, forms)) > 0 {
			t.Errorf("a run that dials nothing has the sign-in: %q", runs.argv[i])
		}
	}
	if local == 0 {
		t.Error("the test saw no run that dials nothing")
	}
	if l := leaks(logs.String(), forms); len(l) > 0 {
		t.Errorf("a log line carries the secret: %s", logs.String())
	}
}

// covers D296 — a redirect never carries the token to another server, and
// a run that dials another host never gets it, whatever the store says.
func TestTokenSignInStaysWithItsHost(t *testing.T) {
	t.Parallel()
	backend := gittest.NewServer(t, gittest.Options{})
	newTileRepo(t, backend, "acme/tiles")
	other := newBasicServer(t, backend.URL, "nobody", "nothing") // host B: records every Authorization it gets
	front := newBasicServer(t, backend.URL, testUser, testToken)
	front.mu.Lock()
	front.redirectTo = other.URL
	front.mu.Unlock()
	host := strings.TrimPrefix(front.URL, "https://")
	otherHost := strings.TrimPrefix(other.URL, "https://")

	r := tlsRemote(t)
	r.SignIns = hostToken(host, testUser, testToken)
	_, err := r.Resolve(ctx(t), front.URL+"/acme/tiles.git@main", "")
	if err == nil {
		t.Fatal("a redirect was followed")
	}
	if got := other.auths(); len(got) > 0 {
		t.Errorf("the redirect's target got credentials: %q", got)
	}
	// and were a redirect followed (a git that did, a later xbind that
	// resolves one itself), the helper answers for host A alone
	r = tlsRemote(t)
	r.SignIns = hostToken(host, testUser, testToken)
	followed := 0
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		for i, a := range c.Argv {
			if a == "http.followRedirects=false" {
				c.Argv[i], followed = "http.followRedirects=true", followed+1
			}
		}
		return confine.Run(ctx, c)
	}
	other.mu.Lock()
	before := other.hits
	other.mu.Unlock()
	_, _ = r.Resolve(ctx(t), front.URL+"/acme/tiles.git@main", "")
	other.mu.Lock()
	reached := other.hits - before
	other.mu.Unlock()
	if followed == 0 || len(front.auths()) == 0 || reached == 0 {
		t.Fatalf("the test's redirect wasn't exercised (%d runs changed, %d sign-ins at host A, %d requests at host B)", followed, len(front.auths()), reached)
	}
	if got := other.auths(); len(got) > 0 {
		t.Errorf("a followed redirect carried the token to another host: %q", got)
	}

	// a store that hands host A's sign-in to a run that dials host B: the
	// run doesn't take it
	r = tlsRemote(t)
	r.SignIns = fakeSignIns(func(Scope, string) (*Auth, string, error) {
		return TokenAuth(Ref{ID: "sg_000000000001", Host: host, Username: testUser}, []byte(testToken)), "sg_000000000001", nil
	})
	runs := capture(r)
	_, _ = r.Resolve(ctx(t), other.URL+"/acme/tiles.git@main", "")
	if got := other.auths(); len(got) > 0 {
		t.Errorf("host B got credentials of host A's sign-in: %q", got)
	}
	for i, env := range runs.env {
		if l := leaks(strings.Join(env, "\x00")+strings.Join(runs.argv[i], "\x00"), secretForms(testUser, testToken)); len(l) > 0 {
			t.Errorf("a run to host B was given host A's token: %q", runs.argv[i])
		}
	}
	_ = otherHost

	// over plain http: never, whatever the store says
	plain := tlsRemote(t)
	plain.SignIns = fakeSignIns(func(_ Scope, raw string) (*Auth, string, error) {
		d, _ := Dialed(raw)
		return TokenAuth(Ref{ID: "sg_000000000001", Host: d.Host, Username: testUser}, []byte(testToken)), "sg_000000000001", nil
	})
	runs = capture(plain)
	_, _ = plain.Resolve(ctx(t), backend.URL+"/acme/tiles.git@main", "")
	for i, env := range runs.env {
		if l := leaks(strings.Join(env, "\x00")+strings.Join(runs.argv[i], "\x00"), secretForms(testUser, testToken)); len(l) > 0 {
			t.Errorf("a plain-http run was given a token: %q", runs.argv[i])
		}
	}
}

// covers D296 — a sign-in the store can't hand out now (the vault sealed)
// fails the run with the store's sentence, before anything is dialed.
func TestSignInUnavailable(t *testing.T) {
	t.Parallel()
	r := tlsRemote(t)
	r.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}
	r.SignIns = fakeSignIns(func(Scope, string) (*Auth, string, error) {
		return nil, "", errors.New("the workspace vault is sealed: an admin unseals it before the sign-in of this import can be used")
	})
	dialed := 0
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Net != confine.NetNone {
			dialed++
		}
		return confine.Run(ctx, c)
	}
	_, err := r.Resolve(ctx(t), "https://example.invalid/acme/tiles.git", "")
	if !errors.Is(err, ErrSignInUnavailable) || !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "vault is sealed") || dialed != 0 {
		t.Errorf("%v (dialed %d)", err, dialed)
	}
}

// covers D296 — what git prints is scrubbed of every spelling of the token.
func TestScrub(t *testing.T) {
	t.Parallel()
	a := TokenAuth(Ref{Username: testUser}, []byte(testToken))
	forms := secretForms(testUser, testToken)
	in := strings.Join(append(forms[:len(forms)-1], "Basic "+base64.StdEncoding.EncodeToString([]byte(testUser+":"+testToken))), " | ") // (not the bare prefix: that is a marker, not a spelling)
	out := string(a.scrub([]byte(in)))
	if l := leaks(out, secretForms(testUser, testToken)); len(l) > 0 {
		t.Errorf("left %q in %q", l, out)
	}
}

func TestDialed(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]Dial{
		"https://GitHub.com/acme/tiles.git":    {Scheme: "https", Host: "github.com", Path: "acme/tiles"},
		"https://git.example:443/a/b":          {Scheme: "https", Host: "git.example", Path: "a/b"},
		"https://git.example:8443/a/b/":        {Scheme: "https", Host: "git.example:8443", Path: "a/b"},
		"ssh://git@git.example:2222/srv/x.git": {Scheme: "ssh", Host: "git.example:2222", Path: "srv/x", User: "git"},
		"ssh://git@git.example:22/srv/x.git":   {Scheme: "ssh", Host: "git.example", Path: "srv/x", User: "git"},
		"git@github.com:acme/tiles.git":        {Scheme: "ssh", Host: "github.com", Path: "acme/tiles", User: "git"},
		"git@[::1]:srv/x.git":                  {Scheme: "ssh", Host: "[::1]", Path: "srv/x", User: "git"},
		"https://[::1]:8443/a/b.git":           {Scheme: "https", Host: "[::1]:8443", Path: "a/b"},
		"http://git.example/a/b.git":           {Scheme: "http", Host: "git.example", Path: "a/b"},
		"git://git.example/a/b.git":            {Scheme: "git", Host: "git.example", Path: "a/b"},
		"git@git.example:/srv/repos/tiles.git": {Scheme: "ssh", Host: "git.example", Path: "srv/repos/tiles", User: "git"},
	} {
		got, ok := Dialed(raw)
		if !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", raw, got, ok, want)
		}
	}
	for _, bad := range []string{"", "github.com/acme/x", "file:///srv/x", "ext::sh"} {
		if d, ok := Dialed(bad); ok {
			t.Errorf("%q read as %+v", bad, d)
		}
	}
}
