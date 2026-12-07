package gitsrc

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

func goImport(content string) string { return `<meta name="go-import" content="` + content + `">` }

// Go's own reading of the page (cmd/go/internal/vcs parseMetaGoImports).
func TestParseMetaGoImports(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		page string
		want []metaImport
		err  bool
	}{
		{page: `<html><head>` + goImport("example.org/x git https://example.org/x.git") + `</head></html>`,
			want: []metaImport{{"example.org/x", "git", "https://example.org/x.git", ""}}},
		// a fourth field: the subdirectory the path's root is in
		{page: `<head>` + goImport("example.org/x git https://h/mono tiles/x") + `</head>`,
			want: []metaImport{{"example.org/x", "git", "https://h/mono", "tiles/x"}}},
		// several; the attribute's name in any case, its value exactly go-import; fields of 3 or 4 only
		{page: `<head><META NAME="go-import" CONTENT="a.org/x git https://a.org/x">` + `<meta name="Go-Import" content="b.org/y git https://b.org/y">` +
			goImport("c.org/z git") + goImport("d.org/w git https://d.org/w sub extra") + goImport("e.org/v hg https://e.org/v") + `</head>`,
			want: []metaImport{{"a.org/x", "git", "https://a.org/x", ""}, {"e.org/v", "hg", "https://e.org/v", ""}}},
		// mod entries are ignored
		{page: `<head>` + goImport("a.org/x mod https://proxy.example") + goImport("a.org/x git https://a.org/x") + `</head>`,
			want: []metaImport{{"a.org/x", "git", "https://a.org/x", ""}}},
		// reading ends at </head> or <body>
		{page: `<head></head>` + goImport("a.org/x git https://a.org/x"), want: nil},
		{page: `<html><body>` + goImport("a.org/x git https://a.org/x") + `</body>`, want: nil},
		// HTML as it is written: void elements never closed, entities, an
		// attribute without a value
		{page: `<!DOCTYPE html><html><head><meta charset="utf-8"><link rel="stylesheet" href="/x.css" async><meta name="go-import" content="a.org/x git https://a.org/x?&amp;"><body>`,
			want: []metaImport{{"a.org/x", "git", "https://a.org/x?&", ""}}},
		// what Go's reading can't make out ends it: no tags (the page is no answer)
		{page: `<head><link href=/x.css>` + goImport("a.org/x git https://a.org/x") + `</head>`, err: true},
		// a character set Go doesn't read, declared in an XML prolog: no tags
		{page: `<?xml version="1.0" encoding="iso-8859-2"?><head>` + goImport("a.org/x git https://a.org/x") + `</head>`, err: true},
		// garbage
		{page: "\x00\x01\x02 not html at all <<<>>>", err: true},
		{page: "just words, no markup", want: nil},
		{page: "", want: nil},
	} {
		got, err := parseMetaGoImports(strings.NewReader(c.page))
		if (err != nil) != c.err || (!c.err && !slices.Equal(got, c.want)) {
			t.Errorf("%q:\n got %+v %v\nwant %+v (error %v)", c.page, got, err, c.want, c.err)
		}
	}
}

// Go's matching: the prefix is the path or whole leading segments of it,
// and one tag matches.
func TestMatchGoImport(t *testing.T) {
	t.Parallel()
	tags := []metaImport{{Prefix: "example.org/tiles", VCS: "git"}, {Prefix: "example.org/til", VCS: "git"}, {Prefix: "example.org/other", VCS: "git"}}
	for path, want := range map[string]string{
		"example.org/tiles":       "example.org/tiles",
		"example.org/tiles/cal":   "example.org/tiles",
		"example.org/tilesx":      "",
		"example.org/til/x":       "example.org/til",
		"example.org":             "",
		"other.org/tiles":         "",
		"example.org/other/a/b/c": "example.org/other",
	} {
		mi, err := matchGoImport(tags, path)
		if (err == nil) != (want != "") || mi.Prefix != want {
			t.Errorf("%s: %+v %v, want %q", path, mi, err, want)
		}
	}
	if _, err := matchGoImport(append(tags, metaImport{Prefix: "example.org", VCS: "git"}), "example.org/tiles/x"); err == nil || errors.Is(err, errNoMatch) {
		t.Errorf("two tags match: %v", err)
	}
}

// A page's tags are read from its first MiB alone.
func TestDiscoverReadsAMiB(t *testing.T) {
	t.Parallel()
	pad := strings.Repeat(`<meta name="x" content="`+strings.Repeat("p", 100)+`">`, (3<<20)/120)
	var read atomic.Int64
	body := io.TeeReader(strings.NewReader("<head>"+pad+goImport("a.org/x git https://a.org/x")+"</head>"), writerFunc(func(b []byte) { read.Add(int64(len(b))) }))
	got, _ := metaOf(body)
	if len(got) != 0 || read.Load() > webMaxBody+4096 {
		t.Errorf("read %d bytes: %+v", read.Load(), got)
	}
}

type writerFunc func([]byte)

func (f writerFunc) Write(b []byte) (int, error) { f(b); return len(b), nil }

// pageServer answers go-get pages from a table (path → page; {base} is
// its host:port, {port} its port), and everything else from next (nil:
// 404). It counts the pages asked.
func pageServer(t *testing.T, ip string, pages map[string]string, next http.Handler) (*atomicCount, func() string) {
	t.Helper()
	n := &atomicCount{}
	var base string
	srv := tlsAt(t, ip, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Query().Get("go-get") == "1" {
			n.Add(1)
			if page, ok := pages[q.URL.Path]; ok {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, port, _ := strings.Cut(base, ":")
				fmt.Fprint(w, strings.NewReplacer("{base}", base, "{port}", port).Replace(page))
				return
			}
			http.NotFound(w, q)
			return
		}
		if next != nil {
			next.ServeHTTP(w, q)
			return
		}
		http.NotFound(w, q)
	}))
	base = strings.TrimPrefix(srv.URL, "https://")
	return n, func() string { return base }
}

type atomicCount = atomic.Int32

// GitLab: a repository in a subgroup, any number of segments deep, whose
// host says where it ends — the folder is the rest of the path. The page is
// read once for the path, once for its prefix (Go doesn't take a longer
// path's page's word for a shorter one), and no probe runs.
func TestDiscoverSubgroup(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, git, "group/sub/repo")
	tag := goImport("{base}/group/sub/repo git https://{base}/group/sub/repo.git")
	asked, base := pageServer(t, "127.0.0.1", map[string]string{
		"/group/sub/repo/tiles/cal": "<html><head>" + tag + "</head></html>",
		"/group/sub/repo":           "<html><head>" + tag + "</head></html>",
	}, proxyTo(t, git.URL))
	seamWeb(t, r, nil, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	git.ResetRequests()
	res, err := r.Resolve(ctx(t), base()+"/group/sub/repo/tiles/cal@main", "")
	if err != nil {
		t.Fatal(err)
	}
	want := Source{Spec: base() + "/group/sub/repo/tiles/cal", URL: "https://" + base() + "/group/sub/repo.git", Folder: "tiles/cal", Follow: branch("main")}
	if res.Source != want || res.Version.Commit != tr.c3 || res.MovedFrom != "" {
		t.Errorf("%+v\nwant %+v", res, want)
	}
	if asked.Load() != 2 {
		t.Errorf("%d pages asked", asked.Load())
	}
	for _, q := range git.Requests() {
		if !strings.HasPrefix(q.Path, "/group/sub/repo.git/") {
			t.Errorf("a probe: %s", q.Path)
		}
	}
	// the source reads back as itself (the page asked again), and fetches
	again, err := r.Resolve(ctx(t), res.Source.Text(), "")
	if err != nil || again.Source != res.Source {
		t.Errorf("typed again: %+v %v", again.Source, err)
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), res.Source, tr.c3); err != nil {
		t.Error(err)
	}
}

// A vanity domain names a repository on another host — with a
// subdirectory, as Go 1.25's fourth field does.
func TestDiscoverVanity(t *testing.T) {
	t.Parallel()
	r, git := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, git, "acme/mono")
	front := tlsAt(t, "127.0.0.1", proxyTo(t, git.URL))
	_, base := pageServer(t, "127.0.0.1", map[string]string{
		"/tiles/cal": "<head>" + goImport("go.acme.test:{port}/tiles git "+front.URL+"/acme/mono tiles") + "</head>",
		"/tiles":     "<head>" + goImport("go.acme.test:{port}/tiles git "+front.URL+"/acme/mono tiles") + "</head>",
	}, nil)
	port := base()[strings.LastIndex(base(), ":")+1:]
	seamWeb(t, r, map[string][]string{"go.acme.test": {"93.184.216.7"}}, 0)
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	typed := "go.acme.test:" + port + "/tiles/cal"
	res, err := r.Resolve(ctx(t), typed+"@main", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Source.Spec != typed || res.Source.URL != front.URL+"/acme/mono" || res.Source.Folder != "tiles/cal" || res.Version.Commit != tr.c3 {
		t.Errorf("%+v", res)
	}
}

// discoverCase is a page set up for one look-up: what the host of
// page.test answers, and where its redirects lead.
type discoverCase struct {
	name  string
	pages map[string]string // path → page; {base} is the server's host:port, {port} its port
	typed string            // path after page.test:<port>
	want  string            // the address the look-up dials with git: "" none found (the probes run)
	slow  bool
}

// What a page may name and how it may lead there: everything that isn't
// a usable answer is no answer — the probes run, as they did before
// discovery, and nothing the page named is dialed.
func TestDiscoverFallsThrough(t *testing.T) {
	t.Parallel()
	ok := "<head>" + goImport("page.test:{port}/acme/tiles git https://repo.test/acme/tiles.git") + "</head>"
	cases := []discoverCase{
		{name: "a usable page", pages: map[string]string{"/acme/tiles": ok}, typed: "/acme/tiles", want: "https://repo.test/acme/tiles.git"},
		{name: "the folder is the rest", pages: map[string]string{"/acme/tiles/a/b": ok, "/acme/tiles": ok}, typed: "/acme/tiles/a/b", want: "https://repo.test/acme/tiles.git"},
		{name: "a redirect within the rule", pages: map[string]string{"/acme/tiles": "redirect:https://other.test:{port}/x/acme/tiles?go-get=1", "/x/acme/tiles": ok}, typed: "/acme/tiles", want: "https://repo.test/acme/tiles.git"},
		{name: "no page", pages: map[string]string{}, typed: "/acme/tiles"},
		{name: "no tag", pages: map[string]string{"/acme/tiles": "<html><head><title>x</title></head><body>hello</body></html>"}, typed: "/acme/tiles"},
		{name: "garbage", pages: map[string]string{"/acme/tiles": "\x00\x01\xff<<<meta>>>&&&"}, typed: "/acme/tiles"},
		{name: "a prefix that isn't a prefix", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tilesx git https://repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "a prefix of letters, not segments", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/til git https://repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "another host's prefix", pages: map[string]string{"/acme/tiles": "<head>" + goImport("elsewhere.test/acme/tiles git https://repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "a shorter prefix its own page doesn't confirm", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme git https://repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "a vcs that isn't git", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles hg https://repo.test/x") + "</head>"}, typed: "/acme/tiles"},
		{name: "mod alone", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles mod https://proxy.test") + "</head>"}, typed: "/acme/tiles"},
		{name: "two tags", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git https://repo.test/a.git") + goImport("page.test:{port}/acme/tiles git https://repo.test/b.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "an http repository", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git http://repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "an ssh repository", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git ssh://git@repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "a credential in the repository", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git https://u:p@repo.test/x.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "a repository with a query", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git https://repo.test/x.git?a=b") + "</head>"}, typed: "/acme/tiles"},
		{name: "a host alone", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git https://repo.test") + "</head>"}, typed: "/acme/tiles"},
		{name: "a subdirectory that climbs out", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git https://repo.test/x.git ../etc") + "</head>"}, typed: "/acme/tiles"},
		{name: "a subdirectory that starts with -", pages: map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git https://repo.test/x.git -x") + "</head>"}, typed: "/acme/tiles"},
		{name: "a redirect to http", pages: map[string]string{"/acme/tiles": "redirect:http://other.test:{port}/x/acme/tiles?go-get=1", "/x/acme/tiles": ok}, typed: "/acme/tiles"},
		{name: "a redirect into this server's network", pages: map[string]string{"/acme/tiles": "redirect:https://intranet.test:{port}/x/acme/tiles?go-get=1", "/x/acme/tiles": ok}, typed: "/acme/tiles"},
		{name: "six redirects", pages: map[string]string{"/acme/tiles": "redirect:/h1/acme/tiles?go-get=1", "/h1/acme/tiles": "redirect:/h2/acme/tiles?go-get=1",
			"/h2/acme/tiles": "redirect:/h3/acme/tiles?go-get=1", "/h3/acme/tiles": "redirect:/h4/acme/tiles?go-get=1", "/h4/acme/tiles": "redirect:/h5/acme/tiles?go-get=1",
			"/h5/acme/tiles": "redirect:/h6/acme/tiles?go-get=1", "/h6/acme/tiles": ok}, typed: "/acme/tiles"},
		{name: "five redirects", pages: map[string]string{"/acme/tiles": "redirect:/h1/acme/tiles?go-get=1", "/h1/acme/tiles": "redirect:/h2/acme/tiles?go-get=1",
			"/h2/acme/tiles": "redirect:/h3/acme/tiles?go-get=1", "/h3/acme/tiles": "redirect:/h4/acme/tiles?go-get=1", "/h4/acme/tiles": "redirect:/h5/acme/tiles?go-get=1",
			"/h5/acme/tiles": ok}, typed: "/acme/tiles", want: "https://repo.test/acme/tiles.git"},
		{name: "the tag past a MiB", pages: map[string]string{"/acme/tiles": "<head>" + strings.Repeat("<meta name=\"x\" content=\"padding padding\">", (1<<20)/40) + goImport("page.test:{port}/acme/tiles git https://repo.test/acme/tiles.git") + "</head>"}, typed: "/acme/tiles"},
		{name: "a slow page", slow: true, pages: map[string]string{"/acme/tiles": ok}, typed: "/acme/tiles"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := New(t.TempDir())
			r.SSHDir = t.TempDir() + "/no-ssh"
			var port string
			var tiles atomic.Int32
			srv := tlsAt(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				if c.slow {
					select {
					case <-q.Context().Done():
					case <-time.After(5 * time.Second):
					}
					return
				}
				page, ok := c.pages[q.URL.Path]
				if !ok || q.URL.Query().Get("go-get") != "1" {
					http.NotFound(w, q)
					return
				}
				tiles.Add(1)
				page = strings.ReplaceAll(page, "{port}", port)
				if to, ok := strings.CutPrefix(page, "redirect:"); ok {
					w.Header().Set("Location", to)
					w.WriteHeader(http.StatusFound)
					fmt.Fprint(w, "db_password=hunter2")
					return
				}
				fmt.Fprint(w, page)
			}))
			port = portOf(t, srv)
			timeout := time.Duration(0)
			if c.slow {
				timeout = 300 * time.Millisecond
			}
			w := seamWeb(t, r, map[string][]string{
				"page.test": {"93.184.216.7"}, "other.test": {"93.184.216.8"}, "repo.test": {"93.184.216.9"},
				"intranet.test": {"10.1.2.3"}, "elsewhere.test": {"93.184.216.10"},
			}, timeout)
			asked := noGit(r)
			start := time.Now()
			_, err := r.Resolve(ctx(t), "page.test:"+port+c.typed, "")
			if err == nil || errors.Is(err, ErrPrivateHost) || strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("%v", err)
			}
			if c.want != "" {
				if len(*asked) != 1 || (*asked)[0] != c.want {
					t.Errorf("git was given %v, want %s alone", *asked, c.want)
				}
				return
			}
			// the probes, as before: the path's readings on its own host
			if len(*asked) == 0 || !strings.HasPrefix((*asked)[0], "https://page.test:"+port+"/acme/tiles") {
				t.Errorf("probed %v", *asked)
			}
			for _, d := range w.dials() {
				if strings.HasPrefix(d, "10.") {
					t.Errorf("dialed %s", d)
				}
			}
			if c.slow && time.Since(start) > 3*time.Second {
				t.Errorf("a slow page held the look-up %v", time.Since(start))
			}
		})
	}
}

// A page that names a repository on a host imports may not reach: that is
// the answer, said with where the page and the repository are; nothing is
// dialed there, and nothing is probed.
func TestDiscoverNamesAPrivateHost(t *testing.T) {
	t.Parallel()
	for _, named := range []string{"https://10.1.2.3/acme/tiles.git", "https://intranet.test/acme/tiles.git", "https://localhost/acme/tiles.git"} {
		r := New(t.TempDir())
		r.SSHDir = t.TempDir() + "/no-ssh"
		_, base := pageServer(t, "127.0.0.1", map[string]string{"/acme/tiles": "<head>" + goImport("page.test:{port}/acme/tiles git "+named) + "</head>"}, nil)
		port := base()[strings.LastIndex(base(), ":")+1:]
		w := seamWeb(t, r, map[string][]string{"page.test": {"93.184.216.7"}, "intranet.test": {"10.1.2.3"}}, 0)
		asked := noGit(r)
		_, err := r.Resolve(ctx(t), "page.test:"+port+"/acme/tiles", "")
		// a host the page named, not the person: refused as such, with no
		// words a one-click allow is offered for (the review of 2026-12-07)
		var hr *HostRefusal
		if !errors.Is(err, ErrPrivateHost) || !errors.Is(err, ErrUnreachable) || len(*asked) != 0 || !errors.As(err, &hr) || hr.Marker != MarkerNamedHost ||
			!strings.HasPrefix(err.Error(), "The page at https://page.test:"+port+"/acme/tiles names its repository at "+named+", which is ") ||
			!strings.Contains(err.Error(), "can add it to the hosts imports may reach, in the admin console") ||
			strings.Contains(err.Error(), "imports.allowHosts") || strings.Contains(err.Error(), "can allow imports from") {
			t.Errorf("%s: %v (git given %v)", named, err, *asked)
		}
		for _, d := range w.dials() {
			if !strings.HasPrefix(d, "93.184.216.7:") {
				t.Errorf("%s: dialed %s", named, d)
			}
		}
	}
}

// Nothing is asked of a host whose paths say where a repository ends: a
// known host, a path with .git or //, an address that isn't https.
func TestDiscoverOnlyWhereThePathDoesntSay(t *testing.T) {
	t.Parallel()
	for _, typed := range []string{"github.com/acme/tiles/cal", "https://codeberg.org/acme/tiles", "page.test/acme/tiles.git/cal",
		"page.test/acme/tiles//cal", "http://page.test/acme/tiles", "git://page.test/acme/tiles", "ssh://git@page.test/acme/tiles",
		"https://gitlab.com/acme/tiles/-/tree/main/cal"} {
		r := New(t.TempDir())
		r.SSHDir = t.TempDir() + "/no-ssh"
		w := seamWeb(t, r, map[string][]string{"page.test": {"93.184.216.7"}, "github.com": {"93.184.216.1"}, "codeberg.org": {"93.184.216.2"}, "gitlab.com": {"93.184.216.3"}}, 0)
		noGit(r)
		_, _ = r.Resolve(ctx(t), typed, "")
		if d := w.dials(); len(d) != 0 {
			t.Errorf("%s: a page was asked (%v)", typed, d)
		}
	}
}
