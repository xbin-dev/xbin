package gitsrc

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
)

// argvRemote is reachRemote that keeps every network run's argv.
func argvRemote(t *testing.T, names map[string][]string) (*Remote, *[][]string) {
	t.Helper()
	r, _ := reachRemote(t, names)
	var mu sync.Mutex
	argvs := &[][]string{}
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Net != confine.NetNone {
			mu.Lock()
			*argvs = append(*argvs, slices.Clone(c.Argv))
			mu.Unlock()
			return confine.Result{}, &confine.ExitError{Code: 128, Stderr: "fatal: unable to access: Could not resolve host"}
		}
		return confine.Run(ctx, c)
	}
	return r, argvs
}

func pinsOf(argv []string) []string {
	var out []string
	for i, a := range argv {
		if i > 0 && argv[i-1] == "-c" && strings.HasPrefix(a, "http.curloptResolve=") {
			out = append(out, strings.TrimPrefix(a, "http.curloptResolve="))
		}
	}
	return out
}

// covers the review of 2026-12-07, finding 4 (ii) — an https or http run on
// the host's network for a host no admin named is pinned to the addresses
// its rule judged (curl is given them for the run); a named host, an
// address, and a run through the relay are not.
func TestHTTPRunsArePinnedToWhatWasChecked(t *testing.T) {
	t.Parallel()
	r, argvs := argvRemote(t, map[string][]string{
		"public.example":   {"93.184.216.34"},
		"public.example.":  {"93.184.216.34"},
		"dual.example":     {"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"},
		"intranet.example": {"10.1.2.3"},
		"git.corp.example": {"10.9.9.9"},
	})
	r.isolated = func() bool { return false }
	r.AllowHosts = func() []string { return []string{"git.corp.example"} }
	r.PrivateHosts = func() bool { return true }
	for u, want := range map[string][]string{
		"https://public.example/acme/x.git":      {"public.example:443:93.184.216.34"},
		"https://public.example:8443/acme/x.git": {"public.example:8443:93.184.216.34"},
		"https://Public.Example./acme/x.git":     {"public.example.:443:93.184.216.34", "public.example:443:93.184.216.34"},
		"https://dual.example/acme/x.git":        {"dual.example:443:93.184.216.34,[2606:2800:220:1:248:1893:25c8:1946]"},
		"http://intranet.example/acme/x.git":     {"intranet.example:80:10.1.2.3"}, // allowed as a private host, not by name
		"https://git.corp.example/acme/x.git":    nil,                              // named by an admin: trusted whatever it resolves to
		"https://93.184.216.34/acme/x.git":       nil,
		"git@public.example:acme/x.git":          nil, // ssh with the account's own key: left alone
	} {
		*argvs = nil
		_, _ = r.lsRemote(ctx(t), u, true, "HEAD")
		if len(*argvs) == 0 {
			t.Errorf("%s: no run", u)
			continue
		}
		if got := pinsOf((*argvs)[0]); !slices.Equal(got, want) {
			t.Errorf("%s: pinned %q, want %q", u, got, want)
		}
	}
	r.isolated = func() bool { return true }
	*argvs = nil
	_, _ = r.lsRemote(ctx(t), "https://public.example/acme/x.git", true, "HEAD")
	if len(*argvs) == 0 || pinsOf((*argvs)[0]) != nil {
		t.Errorf("a run through the relay was pinned: %v", *argvs)
	}
}

// covers the review of 2026-12-07, finding 4 (ii) — end to end: git dials
// the address xbind's resolver gave the check, and asks no resolver of its
// own (this machine's can't find the name at all), even when xbind's would
// answer otherwise the second time.
func TestPinnedRunDialsTheCheckedAddress(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	var hostHeader atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)
		hostHeader.Store(req.Host)
		http.NotFound(w, req)
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndexByte(srv.URL, ':')+1:]
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.isolated = func() bool { return false }
	r.PrivateHosts = func() bool { return true } // the server is this machine's: allowed as a private host, not by name
	var lookups atomic.Int32
	r.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != "pinned.invalid" {
			return nil, errors.New("no such host")
		}
		if lookups.Add(1) == 1 {
			return addrs("127.0.0.1"), nil
		}
		return addrs("127.0.0.2"), nil // what a rebinding name answers next
	}
	_, err := r.lsRemote(ctx(t), "http://pinned.invalid:"+port+"/acme/x.git", true, "HEAD")
	if hits.Load() == 0 {
		t.Fatalf("git didn't reach the address xbind judged (%v)", err)
	}
	if h, _ := hostHeader.Load().(string); h != "pinned.invalid:"+port {
		t.Errorf("the request named host %q", h)
	}
	if n := lookups.Load(); n != 1 {
		t.Errorf("xbind resolved the name %d times for one run", n)
	}
}

// covers the review of 2026-12-07, finding 4 (i) — an ssh run with a key
// xbind manages connects to the address its rule judged and checks the
// sign-in's host keys under the host's name: the name is resolved once,
// by xbind (this machine's resolver can't find it at all).
func TestSSHSignInRunDialsTheCheckedAddress(t *testing.T) {
	t.Parallel()
	s := startSSHD(t)
	addr, commit := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	s.authorize(t, k.Public)
	named := strings.Replace(addr, "127.0.0.1", "sshpin.invalid", 1)
	if named == addr {
		t.Fatalf("the sshd's address %q names no 127.0.0.1", addr)
	}
	var lookups atomic.Int32
	r.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != "sshpin.invalid" {
			return nil, errors.New("no such host")
		}
		if lookups.Add(1) == 1 {
			return addrs("127.0.0.1"), nil
		}
		return addrs("127.0.0.2"), nil
	}
	known := bytes.ReplaceAll(k.Host.KnownHosts, []byte("[127.0.0.1]:"), []byte("[sshpin.invalid]:"))
	r.SignIns = keyStore("sshpin.invalid:"+s.Port, k, known)
	res, err := r.Resolve(ctx(t), named, "")
	if err != nil || res.Version.Commit != commit {
		t.Fatalf("resolve by a name only xbind's resolver knows: %+v %v", res, err)
	}
	if n := lookups.Load(); n != 1 {
		t.Errorf("xbind resolved the name %d times", n)
	}
}
