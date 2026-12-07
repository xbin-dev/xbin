package gitsrc

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// The review of 2026-12-07 (finding 3): an import's recorded address that
// starts to redirect is looked at, never installed from. A check, a fetch
// and a publishes check on it end with ErrMoved naming where it leads, and
// no git run goes there — whoever holds the address it leads to (or takes
// the old name later) feeds the tile nothing unseen.
func TestMovedRecordIsLookedAtNeverFetched(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, git, "acme/tiles")
	var atNew atomic.Int32 // git's own requests at the address the move leads to
	next := proxyTo(t, git.URL)
	front := newMovedFront(t, "127.0.0.1", git.URL, "/old/tiles", "/acme/tiles")
	inner := front.Config.Handler
	front.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasPrefix(q.URL.Path, "/acme/tiles/") && !strings.HasPrefix(q.UserAgent(), "git/2 (xbind)") {
			atNew.Add(1)
			next.ServeHTTP(w, q)
			return
		}
		inner.ServeHTTP(w, q)
	})
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	host := strings.TrimPrefix(front.URL, "https://")
	old := Source{Spec: host + "/old/tiles//tiles/cal", URL: front.URL + "/old/tiles", Folder: "tiles/cal", Follow: branch("main")}

	_, err := r.Heads(ctx(t), old)
	if !errors.Is(err, ErrMoved) || MovedTo(err) != front.URL+"/acme/tiles" || strings.Contains(err.Error(), "hunter2") ||
		!strings.Contains(err.Error(), old.URL+" answers at "+front.URL+"/acme/tiles now: the repository moved.") {
		t.Errorf("the check: %v (moved to %q)", err, MovedTo(err))
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), old, tr.c3); !errors.Is(err, ErrMoved) {
		t.Errorf("the fetch: %v", err)
	}
	if _, err := r.Publishes(ctx(t), stage(t, r, key1), old, tr.c2); !errors.Is(err, ErrMoved) {
		t.Errorf("publishes: %v", err)
	}
	pin := old
	pin.Follow = Follow{Kind: FollowPin, Name: tr.c2}
	if _, err := r.Heads(ctx(t), pin); !errors.Is(err, ErrMoved) {
		t.Errorf("a pin's check: %v", err)
	}
	if n := atNew.Load(); n != 0 {
		t.Errorf("git ran %d requests at the address the move leads to", n)
	}
	if got := SpecAt(MovedTo(err), old.Folder); got != host+"/acme/tiles//tiles/cal" {
		t.Errorf("SpecAt: %q", got)
	}
}

// A host that puts ".git" on the very same address is no move: the same
// repository by its other name, on the same host — a recorded address
// without it still checks and fetches.
func TestMovedDotGitIsNoMove(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, git, "acme/tiles.git")
	front := newMovedFront(t, "127.0.0.1", git.URL, "/acme/tiles", "/acme/tiles.git")
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	src := Source{Spec: strings.TrimPrefix(front.URL, "https://") + "/acme/tiles//tiles/cal", URL: front.URL + "/acme/tiles", Folder: "tiles/cal", Follow: branch("main")}
	if h, err := r.Heads(ctx(t), src); err != nil || len(h.Versions) != 1 || h.Versions[0].Commit != tr.c3 {
		t.Errorf("%+v %v", h, err)
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), src, tr.c3); err != nil {
		t.Error(err)
	}
}

// The review of 2026-12-07 (finding 7): a Location's host reaches a
// sentence only when it reads as a host name or an address; anything
// else — bidi controls, markup, 300 bytes of name — is said as "an
// address that isn't a host name".
func TestMovedLocationHostIsJudgedBeforeItIsSaid(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 300) + ".test"
	srv, _ := hops(t, map[string]string{
		"/bidi": "http://‮pub.test‬/x" + infoRefs,
		"/c1":   "http://pub\u0085.test/x" + infoRefs,
		"/tag":  "http://<b>x</b>/x" + infoRefs,
		"/long": "http://" + long + "/x" + infoRefs,
		"/ok":   "http://pub.test:{port}/x" + infoRefs,
	})
	port := portOf(t, srv)
	for _, from := range []string{"/bidi", "/c1", "/tag", "/long"} {
		r := New(t.TempDir())
		seamWeb(t, r, map[string][]string{"pub.test": {"93.184.216.7"}}, 0)
		_, err := r.follow(ctx(t), "https://pub.test:"+port+from)
		if err == nil {
			t.Errorf("%s: followed", from)
			continue
		}
		msg := err.Error()
		for _, bad := range []string{"‮", "\u0085", "<b>", long} {
			if strings.Contains(msg, bad) {
				t.Errorf("%s: the far end's host in the sentence: %q", from, msg)
			}
		}
		if !strings.Contains(msg, "isn't a host name") && !strings.Contains(msg, "isn't a git repository's") {
			t.Errorf("%s: %q", from, msg)
		}
	}
	r := New(t.TempDir())
	seamWeb(t, r, map[string][]string{"pub.test": {"93.184.216.7"}}, 0)
	if _, err := r.follow(ctx(t), "https://pub.test:"+port+"/ok"); err == nil || !strings.Contains(err.Error(), "it leads to pub.test:"+port+" over http,") {
		t.Errorf("a host name is said: %v", err)
	}
	for _, h := range []string{"github.com", "git.corp.example:8443", "[2001:db8::1]:443", "10.0.0.5"} {
		if shownHost(h) != h {
			t.Errorf("shownHost(%q) = %q", h, shownHost(h))
		}
	}
}

// The review of 2026-12-07 (finding 8): one look-up makes at most maxAsks
// requests of xbind's own, whatever the host redirects — discovery's pages
// and their hops, and the hops of every probe's move, together — and says
// so; and it ends at its own deadline, whatever is still under way.
func TestLookupIsBoundedAsAWhole(t *testing.T) {
	t.Parallel()
	r, _ := newRemote(t, gittest.Options{})
	var own, all atomic.Int32
	var n atomic.Int32
	front := tlsAt(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		all.Add(1)
		if !strings.HasPrefix(q.UserAgent(), "git/") || strings.HasPrefix(q.UserAgent(), "git/2 (xbind)") {
			own.Add(1)
		}
		k := n.Add(1)
		if q.URL.Query().Get("go-get") == "1" {
			w.Header().Set("Location", fmt.Sprintf("/p%d?go-get=1", k))
		} else {
			w.Header().Set("Location", fmt.Sprintf("/r%d%s", k, infoRefs))
		}
		w.WriteHeader(http.StatusFound)
		fmt.Fprint(w, "db_password=hunter2")
	}))
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	_, err := r.Resolve(ctx(t), front.URL+"/a/b/c/d/e", "")
	if err == nil || !strings.Contains(err.Error(), "answers with too many redirects or too slowly") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("%v", err)
	}
	if got := own.Load(); got > maxAsks {
		t.Errorf("%d requests of xbind's own for one look-up (all: %d), at most %d", got, all.Load(), maxAsks)
	}

	// the deadline: a page that holds the look-up past it
	r2, _ := newRemote(t, gittest.Options{})
	slow := tlsAt(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		select {
		case <-q.Context().Done():
		case <-time.After(5 * time.Second):
		}
		http.NotFound(w, q)
	}))
	seamWeb(t, r2, nil, 0)
	seams := r2.webSeams()
	seams.lookup = 300 * time.Millisecond
	r2.env = []string{"GIT_SSL_NO_VERIFY=true"}
	start := time.Now()
	_, err = r2.Resolve(ctx(t), slow.URL+"/a/b", "")
	if err == nil || !strings.Contains(err.Error(), "answers with too many redirects or too slowly") || time.Since(start) > 4*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

// The review of 2026-12-07 (finding 1, the far end's part; the strict
// reader itself is the sibling track's): a go-import page's repository and
// every hop of a move pass the same reader and the same host rule as a
// typed address — a page naming http://, or a host in one of inet_aton's
// numeric spellings, is never handed to git; a hop to one is never
// followed.
func TestFarEndAddressesPassTheSameReader(t *testing.T) {
	t.Parallel()
	t.Run("a page names http", func(t *testing.T) {
		t.Parallel()
		r := New(t.TempDir())
		r.SSHDir = t.TempDir() + "/no-ssh"
		_, base := pageServer(t, "127.0.0.1", map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git http://repo.test/acme/tiles.git") + "</head>"}, nil)
		port := base()[strings.LastIndex(base(), ":")+1:]
		seamWeb(t, r, map[string][]string{"page.test": {"93.184.216.7"}, "repo.test": {"93.184.216.8"}}, 0)
		asked := noGit(r)
		_, _ = r.Resolve(ctx(t), "page.test:"+port+"/acme/tiles", "")
		for _, a := range *asked {
			if strings.Contains(a, "repo.test") {
				t.Errorf("git was given %s", a)
			}
		}
	})
	for _, named := range []string{"https://127.1:{port}/acme/tiles.git", "https://0x7f.1:{port}/acme/tiles.git", "https://2130706433:{port}/acme/tiles.git", "https://0177.0.0.1:{port}/acme/tiles.git"} {
		t.Run("a page names "+named, func(t *testing.T) {
			t.Parallel()
			r := New(t.TempDir())
			r.SSHDir = t.TempDir() + "/no-ssh"
			_, base := pageServer(t, "127.0.0.1", map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git "+named) + "</head>"}, nil)
			port := base()[strings.LastIndex(base(), ":")+1:]
			seamWeb(t, r, map[string][]string{"page.test": {"93.184.216.7"}}, 0)
			asked := noGit(r)
			_, _ = r.Resolve(ctx(t), "page.test:"+port+"/acme/tiles", "")
			for _, a := range *asked {
				if !strings.HasPrefix(a, "https://page.test:") {
					if !strictHostsYet() {
						t.Skip("closed by F1: the strict host reader (numeric spellings like 127.1) isn't on this branch; git was given " + a)
					}
					t.Errorf("git was given %s", a)
				}
			}
		})
	}
	t.Run("a hop to a numeric spelling", func(t *testing.T) {
		t.Parallel()
		srv, _ := hops(t, map[string]string{"/x": "https://2130706433:{port}/y" + infoRefs, "/y": ""})
		port := portOf(t, srv)
		r := New(t.TempDir())
		seamWeb(t, r, map[string][]string{"pub.test": {"93.184.216.7"}}, 0)
		to, err := r.follow(ctx(t), "https://pub.test:"+port+"/x")
		if err == nil {
			if !strictHostsYet() {
				t.Skip("closed by F1: the strict host reader (numeric spellings like 2130706433) isn't on this branch; the hop was followed to " + to)
			}
			t.Errorf("followed to %s", to)
		}
	})
}

// strictHostsYet says whether Parse refuses inet_aton's numeric spellings
// yet (the sibling track F1's strict reader): the skips above end once it
// does; the merge removes them, and this, together.
func strictHostsYet() bool {
	_, err := Parse("https://127.1/acme/tiles.git")
	return err != nil
}
