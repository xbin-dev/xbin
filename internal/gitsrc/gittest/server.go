// Package gittest serves local bare repositories over HTTP on 127.0.0.1 for
// tests of code that dials a git remote (internal/gitsrc and its callers):
// smart HTTP through `git http-backend`, or dumb HTTP as static files, with
// switches for what the server allows, so every path a client takes —
// partial fetches, fetches of a commit no ref names, a server that only
// serves files — is exercised without the network.
//
// It is for Go tests only: NewServer takes a testing.TB, starts the server
// on a free port and stops it when the test ends. Repositories are built in
// place with Repo's helpers (Commit, Tag, Branch, ForcePush, …), which run
// the host's git with no configuration of the developer's.
//
// Tests that need `git http-backend` skip, saying so, where it is absent.
package gittest

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Options are what the server allows. The zero value allows everything a
// large host does (GitHub, GitLab): protocol v2, partial fetches, a fetch of
// any commit by its id.
type Options struct {
	// NoFilter refuses partial fetches (uploadpack.allowFilter off): git
	// warns "filtering not recognized by server" and fetches everything.
	NoFilter bool
	// NoByID serves protocol v0 only, with every uploadpack.allow*SHA1InWant
	// off: a commit no ref names can't be fetched by its id ("Server does
	// not allow request for unadvertised object"); a ref's tip still can.
	NoByID bool
	// Dumb serves the repositories as static files (dumb HTTP), as a plain
	// web server or xbind's own checkpoint remote does: no shallow fetch,
	// no filter, no git-upload-pack.
	Dumb bool
	// Push accepts pushes over smart HTTP (http.receivepack on), from anyone,
	// as a test of a client that pushes a branch needs (`bx import
	// upstream`). Off, the server refuses every push, as before; Dumb
	// serves no push either way.
	Push bool
	// StallAfter, when positive, makes the server a hostile one for fetches
	// (smart HTTP): it sends that many bytes of a fetch's answer and then
	// holds the connection, sending nothing more, until the client goes
	// away. What it lists (the refs) it answers as ever.
	StallAfter int64
	// FetchError, when set, makes every fetch (smart HTTP) fail with that
	// text, as the remote's own error (git prints "remote error: <text>"):
	// the words a remote chooses for a fetch it refuses.
	FetchError string
}

// Request is one request the server answered.
type Request struct {
	Method   string
	Path     string // the URL path as asked
	Query    string
	Protocol string // the Git-Protocol header ("version=2"), as sent
	Body     []byte // the request body, gunzipped, at most 4 MiB
	Status   int
	Bytes    int64 // the response body's length
}

// Server serves the bare repositories under Root.
type Server struct {
	Root string // the directory the repositories live in
	URL  string // http://127.0.0.1:<port> (https:// for NewTLSServer)

	backend string
	srv     *httptest.Server

	mu    sync.Mutex
	opt   Options
	reqs  []Request
	moved map[string]string // a path prefix ("/acme/tiles.git") → the one it redirects to (Rename)
}

// NewServer starts a server for t, stopped when t ends. It skips t when git
// or `git http-backend` is not on this host.
func NewServer(t testing.TB, opt Options) *Server { return start(t, opt, false) }

// NewTLSServer is NewServer over https, with httptest's self-signed
// certificate: a client must not verify it (GIT_SSL_NO_VERIFY=true), which
// is what a test of an https-only form (host/owner/repo) needs.
func NewTLSServer(t testing.TB, opt Options) *Server { return start(t, opt, true) }

func start(t testing.TB, opt Options, tls bool) *Server {
	t.Helper()
	backend := HTTPBackend(t)
	s := &Server{Root: t.TempDir(), backend: backend, opt: opt}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.srv.Listener = l
	if tls {
		s.srv.StartTLS()
	} else {
		s.srv.Start()
	}
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// HTTPBackend is the path of this host's `git http-backend`; it skips t
// when there is none.
func HTTPBackend(t testing.TB) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("gittest: no git on this host")
	}
	out, err := exec.Command("git", "--exec-path").Output() // exec-ok: test helper: asks the host's git where its programs are
	if err != nil {
		t.Skipf("gittest: git --exec-path failed (%v): no git http-backend to serve test repositories with", err)
	}
	p := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if fi, err := os.Stat(p); err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
		t.Skipf("gittest: %s is not there: this host's git has no http-backend to serve test repositories with", p)
	}
	return p
}

// Set changes what the server allows, from the next request on.
func (s *Server) Set(opt Options) {
	s.mu.Lock()
	s.opt = opt
	s.mu.Unlock()
}

// Options is what the server allows now.
func (s *Server) Options() Options {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opt
}

// Requests is every request answered since the start or the last
// ResetRequests, in order.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// ResetRequests forgets the requests answered so far.
func (s *Server) ResetRequests() {
	s.mu.Lock()
	s.reqs = nil
	s.mu.Unlock()
}

// Served is the response bytes of every request answered since the last
// ResetRequests: what a client downloaded.
func (s *Server) Served() int64 {
	var n int64
	for _, r := range s.Requests() {
		n += r.Bytes
	}
	return n
}

// counter counts a response's status and body bytes.
type counter struct {
	http.ResponseWriter
	status int
	n      int64
}

func (c *counter) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *counter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	return n, err
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 256<<20))
	logged := body
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		if zr, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			logged, _ = io.ReadAll(io.LimitReader(zr, 4<<20))
		}
	}
	if len(logged) > 4<<20 {
		logged = logged[:4<<20]
	}
	c := &counter{ResponseWriter: w}
	opt := s.Options()
	if to, ok := s.movedTo(r.URL.Path); ok { // a renamed repository: GitHub's answer
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		c.Header().Set("Location", to)
		c.WriteHeader(http.StatusMovedPermanently)
		s.mu.Lock()
		s.reqs = append(s.reqs, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Protocol: r.Header.Get("Git-Protocol"), Status: c.status})
		s.mu.Unlock()
		return
	}
	repo, rest, ok := s.locate(r.URL.Path)
	switch {
	case !ok:
		http.NotFound(c, r)
	case opt.Dumb:
		s.serveFile(c, r, repo, rest)
	default:
		s.serveSmart(c, r, body, repo, rest, opt)
	}
	s.mu.Lock()
	s.reqs = append(s.reqs, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
		Protocol: r.Header.Get("Git-Protocol"), Body: logged, Status: c.status, Bytes: c.n})
	s.mu.Unlock()
}

// Rename moves the repository named from to to, its history with it, and
// answers every request under from's addresses (with and without .git)
// with a redirect to the same request under to's, as GitHub answers for a
// renamed repository while nobody takes the old name. → the repository at
// its new name.
func (s *Server) Rename(t testing.TB, from, to string) *Repo {
	t.Helper()
	from, to = strings.TrimSuffix(strings.Trim(from, "/"), ".git"), strings.TrimSuffix(strings.Trim(to, "/"), ".git")
	dst := filepath.Join(s.Root, filepath.FromSlash(to)+".git")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(s.Root, filepath.FromSlash(from)+".git"), dst); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	if s.moved == nil {
		s.moved = map[string]string{}
	}
	s.moved["/"+from+".git"], s.moved["/"+from] = "/"+to+".git", "/"+to
	s.mu.Unlock()
	return &Repo{Path: to, Dir: dst, URL: s.URL + "/" + to + ".git"}
}

// Take makes from a repository of its own again, empty, and ends its
// redirect: someone took the name a renamed repository left behind.
func (s *Server) Take(t testing.TB, from string) *Repo {
	t.Helper()
	from = strings.TrimSuffix(strings.Trim(from, "/"), ".git")
	s.mu.Lock()
	delete(s.moved, "/"+from+".git")
	delete(s.moved, "/"+from)
	s.mu.Unlock()
	return s.Repo(t, from)
}

// movedTo is where a request for p redirects (Rename): the same request
// under the new name.
func (s *Server) movedTo(p string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	best := ""
	for from := range s.moved {
		if (p == from || strings.HasPrefix(p, from+"/")) && len(from) > len(best) {
			best = from
		}
	}
	if best == "" {
		return "", false
	}
	return s.moved[best] + strings.TrimPrefix(p, best), true
}

// locate splits a URL path into the repository it names, relative to Root,
// and the rest: /acme/tiles/info/refs → acme/tiles.git, /info/refs. A path
// without ".git" names the repository with it, as large hosts allow.
func (s *Server) locate(p string) (repo, rest string, ok bool) {
	p = path.Clean("/" + p)
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for k := 1; k < len(segs); k++ {
		rel := strings.Join(segs[:k], "/")
		for _, cand := range []string{rel, rel + ".git"} {
			if strings.HasSuffix(rel, ".git") && cand != rel {
				continue
			}
			if isBare(filepath.Join(s.Root, filepath.FromSlash(cand))) {
				return cand, "/" + strings.Join(segs[k:], "/"), true
			}
		}
	}
	return "", "", false
}

func isBare(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, "objects"))
	if err != nil || !fi.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "HEAD"))
	return err == nil
}

// serveFile is dumb HTTP: the repository's files as they are, info/refs
// included (Repo keeps it current with update-server-info), never a
// service.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, repo, rest string) {
	if strings.HasPrefix(rest, "/git-") || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "dumb HTTP only", http.StatusForbidden)
		return
	}
	f := filepath.Join(s.Root, filepath.FromSlash(repo), filepath.FromSlash(path.Clean(rest)))
	fi, err := os.Stat(f)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	http.ServeFile(w, r, f)
}

// serveSmart runs `git http-backend` as a CGI program for one request. It
// is a CGI bridge of its own, not net/http/cgi, which no package under
// internal/ may import (internal/confine TestNoCGIHandler).
func (s *Server) serveSmart(w http.ResponseWriter, r *http.Request, body []byte, repo, rest string, opt Options) {
	yes := func(b bool) string { return strconv.FormatBool(b) }
	cfg := [][2]string{
		{"safe.directory", "*"},
		{"http.receivepack", yes(opt.Push)},
		{"uploadpack.allowFilter", yes(!opt.NoFilter)},
		{"uploadpack.allowAnySHA1InWant", yes(!opt.NoByID)},
		{"uploadpack.allowReachableSHA1InWant", yes(!opt.NoByID)},
		{"uploadpack.allowTipSHA1InWant", yes(!opt.NoByID)},
	}
	env := []string{
		"GATEWAY_INTERFACE=CGI/1.1",
		"SERVER_PROTOCOL=HTTP/1.1",
		"SERVER_SOFTWARE=gittest",
		"REQUEST_METHOD=" + r.Method,
		"PATH_INFO=/" + repo + rest,
		"QUERY_STRING=" + r.URL.RawQuery,
		"REMOTE_ADDR=127.0.0.1",
		"CONTENT_TYPE=" + r.Header.Get("Content-Type"),
		"CONTENT_LENGTH=" + strconv.Itoa(len(body)),
		"GIT_PROJECT_ROOT=" + s.Root,
		"GIT_HTTP_EXPORT_ALL=1",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"HOME=" + s.Root,
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_COUNT=" + strconv.Itoa(len(cfg)),
	}
	for i, kv := range cfg {
		env = append(env, "GIT_CONFIG_KEY_"+strconv.Itoa(i)+"="+kv[0], "GIT_CONFIG_VALUE_"+strconv.Itoa(i)+"="+kv[1])
	}
	if ce := r.Header.Get("Content-Encoding"); ce != "" {
		env = append(env, "HTTP_CONTENT_ENCODING="+ce)
	}
	if p := r.Header.Get("Git-Protocol"); p != "" && !opt.NoByID {
		env = append(env, "HTTP_GIT_PROTOCOL="+p) // NoByID: v0, where wants are checked
	}
	if isFetch(r, body, opt) {
		switch {
		case opt.FetchError != "":
			line := "ERR " + opt.FetchError + "\n"
			w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, fmt.Sprintf("%04x%s", len(line)+4, line))
			return
		case opt.StallAfter > 0:
			w = &stalling{ResponseWriter: w, left: opt.StallAfter, gone: r.Context().Done()}
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, s.backend) // exec-ok: test helper: git http-backend on repositories a test made, never daemon code
	// the backend and what it starts (upload-pack, pack-objects) end together
	// when the request does, and an answer nobody reads holds no Wait
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	br := bufio.NewReader(out)
	hdr, err := textproto.NewReader(br).ReadMIMEHeader()
	if err != nil {
		_ = cmd.Wait()
		http.Error(w, "http-backend: "+err.Error()+": "+stderr.String(), http.StatusInternalServerError)
		return
	}
	status := http.StatusOK
	if st := hdr.Get("Status"); st != "" {
		if n, err := strconv.Atoi(strings.Fields(st)[0]); err == nil {
			status = n
		}
		hdr.Del("Status")
	}
	for k, vs := range hdr {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(status)
	if _, err := io.Copy(w, br); err != nil {
		cancel() // the client is gone, or the answer was cut off: nothing more is read
	}
	_ = cmd.Wait()
}

// isFetch: r asks for objects (not for the list of refs): a POST to
// git-upload-pack that, in protocol v2, carries the fetch command.
func isFetch(r *http.Request, body []byte, opt Options) bool {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/git-upload-pack") {
		return false
	}
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		if zr, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			body, _ = io.ReadAll(io.LimitReader(zr, 4<<20))
		}
	}
	v2 := r.Header.Get("Git-Protocol") != "" && !opt.NoByID
	return !v2 || bytes.Contains(body, []byte("command=fetch"))
}

// stalling sends the first left bytes of an answer and then holds it: every
// later write waits until the client is gone.
type stalling struct {
	http.ResponseWriter
	left int64
	gone <-chan struct{}
}

func (s *stalling) Write(p []byte) (int, error) {
	if s.left <= 0 {
		<-s.gone
		return 0, io.ErrClosedPipe
	}
	n := len(p)
	if int64(n) > s.left {
		n = int(s.left)
	}
	n, err := s.ResponseWriter.Write(p[:n])
	s.left -= int64(n)
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
	if err == nil && n < len(p) {
		<-s.gone
		return n, io.ErrClosedPipe
	}
	return n, err
}
