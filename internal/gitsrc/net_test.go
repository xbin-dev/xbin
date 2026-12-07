package gitsrc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// covers D293 — what the far end says is never shown (the hostile-remote
// review's finding 3, its probe p4). A host answers the first request with
// a redirect to an address inside the server's network, or with an error
// page of its own: git prints such a page's text as "remote:" lines, and a
// redirect that is followed makes xbind fetch — and quote — whatever is
// there. Redirects aren't followed, and no line the far end wrote reaches
// the sentence a person reads or a record keeps.
func TestRemoteTextIsNeverShown(t *testing.T) {
	t.Parallel()
	var inner atomic.Int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintln(w, "internal-only: db_password=hunter2 path="+r.URL.Path)
	}))
	defer internal.Close()
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/moved/"):
			http.Redirect(w, r, internal.URL+"/internal/secret-page", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/says/"):
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintln(w, "internal-only: db_password=hunter2")
		default:
			http.NotFound(w, r)
		}
	}))
	defer public.Close()
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.PrivateHosts = func() bool { return true } // (the test's hosts are this machine's)

	_, err := r.Resolve(ctx(t), public.URL+"/moved/x.git", "")
	if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "answers with a redirect") {
		t.Errorf("a repository that redirects: %v", err)
	}
	// an http address that redirects is nearly always one served over https: the sentence says what to type
	if want := "try https://" + strings.TrimPrefix(public.URL, "http://") + "/moved/x.git."; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("an http address that redirects doesn't say %q: %v", want, err)
	}
	if h := httpsHint("https://example.com/acme/x"); h != "" {
		t.Errorf("an https address got the hint: %q", h)
	}
	if inner.Load() != 0 {
		t.Errorf("the redirect was followed: %d requests reached the address it named", inner.Load())
	}
	_, err2 := r.Resolve(ctx(t), public.URL+"/says/x.git", "")
	for _, e := range []error{err, err2} {
		var ge *Error
		if e == nil || !errors.As(e, &ge) {
			t.Fatalf("err = %v", e)
		}
		for _, said := range []string{e.Error(), ge.Git} {
			if strings.Contains(said, "hunter2") || strings.Contains(said, "internal-only") || strings.Contains(strings.ToLower(said), "remote:") {
				t.Errorf("the far end's text is shown: %q", said)
			}
		}
	}
}

func TestGitLineDropsWhatTheFarEndWrote(t *testing.T) {
	for stderr, want := range map[string]string{
		"remote: internal-only: db_password=hunter2\nfatal: unable to access 'https://h/x/': The requested URL returned error: 403": "fatal: unable to access 'https://h/x/': The requested URL returned error: 403",
		"remote: Repository not found.\nfatal: repository 'https://h/x/' not found":                                                 "fatal: repository 'https://h/x/' not found",
		"remote: only this line\nremote: and this":                                                                                  "the repository's server answered with an error (its own words aren't shown)",
		"fatal: remote error: upload-pack: not our ref 00":                                                                          "the repository's server answered with an error (its own words aren't shown)",
		"hint: a hint\nwarning: a warning\nfatal: early EOF":                                                                        "fatal: early EOF",
		"fatal: protocol error: bad line length character: db_p":                                                                    "the repository's server didn't answer as a git server does",
		"fatal: invalid server response; got 'db_password=hunter2'":                                                                 "the repository's server didn't answer as a git server does",
		"error: RPC failed; HTTP 500 curl 22 The requested URL returned error: 500\nfatal: expected 'packfile', received 'secret'":  "error: RPC failed; HTTP 500 curl 22 The requested URL returned error: 500",
	} {
		if got := gitLine(&confine.ExitError{Code: 128, Stderr: stderr}); got != want {
			t.Errorf("gitLine(%q)\n got %q\nwant %q", stderr, got, want)
		}
	}
}

// covers D293 — imports are fetched from public hosts. A source whose host
// is this server itself, or inside its network — loopback, a private or
// link-local range (a cloud's metadata address is one), the unspecified
// address — is refused before anything is dialed, with a sentence that
// names the workspace setting an admin allows it with (imports.allowHosts
// since D295); an ssh source only when its host is the server itself. With
// imports.privateHosts on, as before. (git:// to a public host is D295's
// rule 3: allow_test.go.)
func TestPrivateHostsAreRefused(t *testing.T) {
	t.Parallel()
	var dialed atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { dialed.Add(1); http.NotFound(w, r) }))
	defer srv.Close()
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	names := map[string][]string{
		"public.example":   {"93.184.216.34"},
		"intranet.example": {"10.1.2.3"},
		"mixed.example":    {"93.184.216.34", "192.168.1.9"},
		"meta.example":     {"169.254.169.254"},
		"six.example":      {"fd00::5"},
		"mapped.example":   {"::ffff:127.0.0.1"},
		"self.example":     {"127.0.0.1"},
	}
	r.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, s := range names[host] {
			out = append(out, netip.MustParseAddr(s))
		}
		if out == nil {
			return nil, errors.New("no such host")
		}
		return out, nil
	}
	var nets []confine.Net
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Net != confine.NetNone {
			nets = append(nets, c.Net)
			return confine.Result{}, &confine.ExitError{Code: 128, Stderr: "fatal: unable to access: Could not resolve host"}
		}
		return confine.Run(ctx, c)
	}
	for source, refused := range map[string]bool{
		srv.URL + "/acme/x.git":                true,
		"http://localhost:1/acme/x.git":        true,
		"https://intranet.example/acme/x.git":  true,
		"https://mixed.example/acme/x.git":     true,
		"https://meta.example/acme/x.git":      true,
		"https://six.example/acme/x.git":       true,
		"https://mapped.example/acme/x.git":    true,
		"https://[::1]/acme/x.git":             true,
		"https://0.0.0.0/acme/x.git":           true,
		"git://10.0.0.8/acme/x.git":            true,
		"https://public.example/acme/x.git":    false,
		"ssh://git@127.0.0.1/srv/x.git":        true,
		"git@localhost:srv/x.git":              true,
		"git@self.example:srv/x.git":           true,
		"ssh://git@intranet.example/srv/x.git": false, // an ssh host is one the admin gave the daemon a key for
		"git@public.example:acme/x.git":        false,
		"127.0.0.1:1/acme/x/tile":              true, // several readings to probe: the host is refused once, as itself
	} {
		nets = nil
		_, err := r.Resolve(ctx(t), source, "")
		private := errors.Is(err, ErrPrivateHost)
		if private != refused {
			t.Errorf("%s: %v, want refused as a private host: %v", source, err, refused)
			continue
		}
		if refused {
			if len(nets) != 0 || !strings.Contains(err.Error(), "imports.allowHosts") || !errors.Is(err, ErrUnreachable) {
				t.Errorf("%s: dialed %v times; %v", source, len(nets), err)
			}
		} else if len(nets) == 0 {
			t.Errorf("%s was not dialed: %v", source, err)
		}
	}
	// a name xbind's resolver finds no address for is never taken as public
	// on the host's network (the review of 2026-12-07): refused, undialed
	nets = nil
	if _, err := r.Resolve(ctx(t), "https://unknown.example/acme/x.git", ""); !errors.Is(err, ErrNoAddress) || len(nets) != 0 ||
		!strings.Contains(err.Error(), "xbind can't find unknown.example") {
		t.Errorf("a name with no address: %v (dialed %d times)", err, len(nets))
	}
	if dialed.Load() != 0 {
		t.Errorf("%d requests reached this machine's own server", dialed.Load())
	}

	// under isolation a web source is dialed through the relay, which reaches
	// public addresses alone whatever a name resolves to later; ssh, and
	// everything once private hosts are allowed, on the host's network
	r.isolated = func() bool { return true }
	for source, want := range map[string]confine.Net{
		"https://public.example/acme/x.git": confine.NetInternet,
		"git@public.example:acme/x.git":     confine.NetHost,
	} {
		nets = nil
		_, _ = r.Resolve(ctx(t), source, "")
		if len(nets) == 0 || nets[0] != want {
			t.Errorf("%s under isolation ran on network %v, want %v", source, nets, want)
		}
	}
	r.PrivateHosts = func() bool { return true }
	nets = nil
	if _, err := r.Resolve(ctx(t), "https://intranet.example/acme/x.git", ""); errors.Is(err, ErrPrivateHost) || len(nets) == 0 || nets[0] != confine.NetHost {
		t.Errorf("with private hosts allowed: %v on %v", err, nets)
	}
}

func TestPublicAddr(t *testing.T) {
	for s, want := range map[string]bool{
		"93.184.216.34": true, "2606:2800:220:1:248:1893:25c8:1946": true, "8.8.8.8": true,
		"127.0.0.1": false, "127.9.9.9": false, "::1": false, "0.0.0.0": false, "::": false, "10.0.0.1": false, "172.16.5.5": false,
		"192.168.0.1": false, "169.254.169.254": false, "fe80::1": false, "fc00::1": false, "fd12::1": false, "224.0.0.1": false,
		"ff02::1": false, "::ffff:10.0.0.1": false, "::ffff:8.8.8.8": true, "100.64.0.1": false, "0.1.2.3": false,
	} {
		if got := publicAddr(netip.MustParseAddr(s)); got != want {
			t.Errorf("publicAddr(%s) = %v, want %v", s, got, want)
		}
	}
}

// A host that redirects a repository's address to the same address with
// ".git" (as GitLab does) is still that repository: git follows no
// redirect, xbind follows it (moved.go) — here an http address's, on its
// own host — and the source is the ".git" address, which reads back
// without one.
func TestRedirectToDotGit(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	back, _ := url.Parse(srv.URL)
	proxy := httputil.NewSingleHostReverseProxy(back)
	var redirects atomic.Int32
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasPrefix(q.URL.Path, "/acme/tiles/") {
			redirects.Add(1)
			http.Redirect(w, q, "/acme/tiles.git/"+strings.TrimPrefix(q.URL.Path, "/acme/tiles/")+"?"+q.URL.RawQuery, http.StatusMovedPermanently)
			return
		}
		proxy.ServeHTTP(w, q)
	}))
	defer front.Close()
	res, err := r.Resolve(ctx(t), front.URL+"/acme/tiles//tiles/cal@main", "")
	if err != nil {
		t.Fatal(err)
	}
	// (two redirects: git's ls-remote, then xbind's own request, which follows it: moved.go)
	if res.Source.URL != front.URL+"/acme/tiles.git" || res.Source.Folder != "tiles/cal" || res.Version.Commit != tr.c3 || res.MovedFrom != "" || redirects.Load() != 2 {
		t.Errorf("%+v (%d redirects answered)", res, redirects.Load())
	}
	// the recorded source reads back as itself, and fetches
	again, err := r.Resolve(ctx(t), res.Source.Text(), "")
	if err != nil || again.Source != res.Source {
		t.Errorf("typed again: %+v %v", again.Source, err)
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), res.Source, res.Version.Commit); err != nil {
		t.Error(err)
	}
}
