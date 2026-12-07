package gitsrc

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// movedFront is an https server in front of a test git server that answers
// every request under from with a redirect to the same request under to
// (GitHub's answer for a renamed repository), with a body that must never
// reach a person; it counts the redirects it answered, and those of
// xbind's own requests (its User-Agent): one a move followed.
type movedFront struct {
	*httptest.Server
	followed, redirects atomic.Int32
	mu                  sync.Mutex
	headers             []http.Header
}

func newMovedFront(t *testing.T, ip, backend, from, to string) *movedFront {
	t.Helper()
	f := &movedFront{}
	next := proxyTo(t, backend)
	f.Server = tlsAt(t, ip, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		own := strings.HasPrefix(q.UserAgent(), "git/2 (xbind)")
		if own {
			f.mu.Lock()
			f.headers = append(f.headers, q.Header.Clone())
			f.mu.Unlock()
		}
		if rest, ok := strings.CutPrefix(q.URL.Path, from+"/"); ok && from != "" {
			f.redirects.Add(1)
			if own {
				f.followed.Add(1)
			}
			target := to + "/" + rest
			if q.URL.RawQuery != "" {
				target += "?" + q.URL.RawQuery
			}
			w.Header().Set("Location", target)
			w.Header().Set("Set-Cookie", "session=s3cret")
			w.WriteHeader(http.StatusMovedPermanently)
			fmt.Fprint(w, "remote: db_password=hunter2\n")
			return
		}
		next.ServeHTTP(w, q)
	}))
	return f
}

// A repository renamed on its host: a look-up follows the redirect itself
// and answers where it is — the source in that address's canonical form,
// MovedFrom what was typed (the review of 2026-12-07: a record never keeps
// an address that redirects) — and every run of an operation on the new
// address goes straight there.
func TestMovedSameHost(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, git, "acme/tiles")
	front := newMovedFront(t, "127.0.0.1", git.URL, "/old/tiles", "/acme/tiles")
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	host := strings.TrimPrefix(front.URL, "https://")

	res, err := r.Resolve(ctx(t), front.URL+"/old/tiles//tiles/cal@main", "")
	if err != nil {
		t.Fatal(err)
	}
	want := Source{Spec: host + "/acme/tiles//tiles/cal", URL: front.URL + "/acme/tiles", Folder: "tiles/cal", Follow: branch("main")}
	if res.Source != want || res.MovedFrom != host+"/old/tiles//tiles/cal" || res.Version.Commit != tr.c3 {
		t.Errorf("%+v", res)
	}
	front.followed.Store(0)
	h, err := r.Heads(ctx(t), res.Source)
	if err != nil || len(h.Versions) != 1 || h.Versions[0].Commit != tr.c3 {
		t.Errorf("the check: %+v %v", h, err)
	}
	st := stage(t, r, key1)
	if _, err := r.Fetch(ctx(t), st, res.Source, tr.c3); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.Publishes(ctx(t), st, res.Source, tr.c2); !ok || err != nil {
		t.Errorf("publishes: %v %v", ok, err)
	}
	if n := front.followed.Load(); n != 0 {
		t.Errorf("the recorded address was asked where it went %d times", n)
	}
	// nothing of a person's in xbind's own request, nor what the far end set
	for _, hd := range front.headers {
		if hd.Get("Cookie") != "" || hd.Get("Authorization") != "" {
			t.Errorf("xbind's own request carried %v", hd)
		}
	}
}

// A repository that moved to another host: a look-up follows it there,
// under the same rule (here both hosts are this machine's, and private
// hosts allowed), and answers that host's address.
func TestMovedToAnotherHost(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, git, "acme/tiles")
	second := tlsAt(t, "127.0.0.2", proxyTo(t, git.URL))
	front := newMovedFront(t, "127.0.0.1", git.URL, "/old/tiles", second.URL+"/acme/tiles")
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	res, err := r.Resolve(ctx(t), front.URL+"/old/tiles//tiles/cal@main", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Source.URL != second.URL+"/acme/tiles" || res.Source.Spec != strings.TrimPrefix(second.URL, "https://")+"/acme/tiles//tiles/cal" ||
		res.MovedFrom != strings.TrimPrefix(front.URL, "https://")+"/old/tiles//tiles/cal" || res.Version.Commit != tr.c3 {
		t.Errorf("%+v", res)
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), res.Source, tr.c3); err != nil {
		t.Error(err)
	}
}

// hops is a host whose answers to git's first request are a table: path →
// Location ("" a plain answer, 200; {port} its own port). Its redirects
// carry a body that must never reach a person.
func hops(t *testing.T, table map[string]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := tlsAt(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n.Add(1)
		p := strings.TrimSuffix(q.URL.Path, "/info/refs")
		loc, ok := table[p]
		if !ok || q.URL.RawQuery != "service=git-upload-pack" {
			http.Error(w, "db_password=hunter2", http.StatusForbidden)
			return
		}
		if loc == "" {
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
			fmt.Fprint(w, "001e# service=git-upload-pack\n0000")
			return
		}
		_, port, _ := net.SplitHostPort(q.Host)
		w.Header().Set("Location", strings.ReplaceAll(loc, "{port}", port))
		w.WriteHeader(http.StatusFound)
		fmt.Fprint(w, "db_password=hunter2")
	}))
	return srv, &n
}

const infoRefs = gitRefsTail

// Each hop of a move, judged: at most 5, https only (an http address may
// stay http on its own host), never twice, never into this server's own
// network unless an admin allows private hosts, and only a redirect of
// this request's shape; the far end's words never in a sentence.
func TestMovedHops(t *testing.T) {
	t.Parallel()
	var port string
	srv, _ := hops(t, map[string]string{
		"/c0": "/c1" + infoRefs, "/c1": "/c2" + infoRefs, "/c2": "/c3" + infoRefs, "/c3": "/c4" + infoRefs, "/c4": "/c5" + infoRefs, "/c5": "",
		"/d0": "/d1" + infoRefs, "/d1": "/d2" + infoRefs, "/d2": "/d3" + infoRefs, "/d3": "/d4" + infoRefs, "/d4": "/d5" + infoRefs, "/d5": "/d6" + infoRefs, "/d6": "",
		"/plain":    "http://pub.test:{port}/x" + infoRefs,
		"/private":  "https://intranet.test:{port}/new" + infoRefs,
		"/new":      "",
		"/loop-a":   "/loop-b" + infoRefs,
		"/loop-b":   "/loop-a" + infoRefs,
		"/self":     "/self" + infoRefs,
		"/receive":  "/x/info/refs?service=git-receive-pack",
		"/login":    "/login?next=/x",
		"/bare":     "/x",
		"/cred":     "https://u:p@pub.test:{port}/x" + infoRefs,
		"/query":    "/x?a=b" + infoRefs,
		"/frag":     "/x" + infoRefs + "#y",
		"/answered": "",
		"/ftp":      "ftp://pub.test/x" + infoRefs,
	})
	port = portOf(t, srv)
	fix := func(s string) string { return strings.ReplaceAll(s, "{port}", port) }
	for _, c := range []struct {
		from, to, why string
		allow, priv   bool
	}{
		{from: "/c0", to: "https://pub.test:{port}/c5"},
		{from: "/d0", why: "it leads on more than 5 times"},
		{from: "/plain", why: "it leads to pub.test:{port} over http, and xbind follows a repository over https only"},
		{from: "/ftp", why: "over ftp"},
		{from: "/private", priv: true},
		{from: "/private", allow: true, to: "https://intranet.test:{port}/new"},
		{from: "/loop-a", why: "it leads in a circle"},
		{from: "/self", why: "it leads in a circle"},
		{from: "/receive", why: "it leads to an address that isn't a git repository's"},
		{from: "/login", why: "it leads to an address that isn't a git repository's"},
		{from: "/bare", why: "it leads to an address that isn't a git repository's"},
		{from: "/cred", why: "it leads to an address that isn't a git repository's"},
		{from: "/query", why: "it leads to an address that isn't a git repository's"},
		{from: "/frag", why: "it leads to an address that isn't a git repository's"},
		{from: "/answered", why: "it doesn't redirect xbind's own request"},
		{from: "/missing", why: "it doesn't redirect xbind's own request"},
	} {
		r := New(t.TempDir())
		if c.allow {
			r.PrivateHosts = func() bool { return true }
		}
		w := seamWeb(t, r, map[string][]string{"pub.test": {"93.184.216.7"}, "intranet.test": {"10.1.2.3"}}, 0)
		from := "https://pub.test:" + port + c.from
		to, err := r.follow(ctx(t), from)
		switch {
		case c.to != "":
			if err != nil || to != fix(c.to) {
				t.Errorf("%s: %q %v, want %s", c.from, to, err, fix(c.to))
			}
			continue
		case err == nil:
			t.Errorf("%s: followed to %s", c.from, to)
			continue
		case strings.Contains(err.Error(), "hunter2"):
			t.Errorf("%s: the far end's words: %v", c.from, err)
		case !errors.Is(err, ErrUnreachable):
			t.Errorf("%s: %v", c.from, err)
		}
		if c.priv {
			// a host the far end named: its own marker, who named it, and no
			// words a one-click allow is offered for (the review of 2026-12-07)
			var hr *HostRefusal
			if !errors.Is(err, ErrPrivateHost) || !errors.As(err, &hr) || hr.Marker != MarkerNamedHost || hr.Host != "intranet.test" ||
				!strings.HasPrefix(err.Error(), from+" redirects to intranet.test:"+port+", which is inside this server's network: xbind doesn't go there.") ||
				!strings.Contains(err.Error(), "A workspace admin who trusts intranet.test can add it to the hosts imports may reach, in the admin console") ||
				strings.Contains(err.Error(), "imports.allowHosts") || strings.Contains(err.Error(), "can allow imports from") {
				t.Errorf("%s: %v", c.from, err)
			}
			for _, d := range w.dials() {
				if strings.HasPrefix(d, "10.") {
					t.Errorf("%s: dialed %s", c.from, d)
				}
			}
			continue
		}
		if !strings.Contains(err.Error(), from+" answers with a redirect xbind doesn't follow: ") || !strings.Contains(err.Error(), fix(c.why)) ||
			!strings.HasSuffix(err.Error(), "The repository has moved, or this isn't its git address: type the address it has now.") {
			t.Errorf("%s: %v", c.from, err)
		}
	}
}

// An http address (a host an admin allows) may stay http on its own host:
// nothing gets less safe than what was typed. Another host, over http, is
// refused.
func TestMovedHTTPStaysOnItsHost(t *testing.T) {
	t.Parallel()
	var port string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch strings.TrimSuffix(q.URL.Path, "/info/refs") {
		case "/old":
			w.Header().Set("Location", "/acme/tiles.git"+infoRefs)
			w.WriteHeader(http.StatusMovedPermanently)
		case "/away":
			w.Header().Set("Location", "http://other.test:"+port+"/x"+infoRefs)
			w.WriteHeader(http.StatusMovedPermanently)
		default:
			fmt.Fprint(w, "ok")
		}
	}))
	t.Cleanup(srv.Close)
	port = portOf(t, srv)
	r := New(t.TempDir())
	r.PrivateHosts = func() bool { return true }
	seamWeb(t, r, map[string][]string{"git.corp.test": {"10.0.0.5"}, "other.test": {"10.0.0.6"}}, 0)
	if to, err := r.follow(ctx(t), "http://git.corp.test:"+port+"/old"); err != nil || to != "http://git.corp.test:"+port+"/acme/tiles.git" {
		t.Errorf("%q %v", to, err)
	}
	if _, err := r.follow(ctx(t), "http://git.corp.test:"+port+"/away"); err == nil || !strings.Contains(err.Error(), "over http, and xbind follows a repository over https only") {
		t.Errorf("%v", err)
	}
}

// git's own run never follows: a redirect it meets is followed by xbind
// alone, and one xbind can't follow ends the look-up with its sentence —
// whatever text the far end sent along.
func TestMovedNotFollowedSaysWhy(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	newTileRepo(t, git, "acme/tiles")
	front := newMovedFront(t, "127.0.0.1", git.URL, "/old/tiles", "http://elsewhere.test/acme/tiles")
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	_, err := r.Resolve(ctx(t), front.URL+"/old/tiles//cal", "")
	if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "over http, and xbind follows a repository over https only") {
		t.Errorf("%v", err)
	}
	if n := front.redirects.Load(); n != 2 {
		t.Errorf("%d redirects answered (git's, then xbind's own request)", n)
	}
}
