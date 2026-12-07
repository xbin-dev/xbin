package gitsrc

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

// web is a test's view of xbind's own requests (web.go): names resolved
// by a table, every judged connection routed to this machine at the port
// asked, and what was dialed recorded.
type web struct {
	mu     sync.Mutex
	dialed []string // ip:port, as judged
}

// seamWeb gives r a resolver of names (host → addresses), routes every
// connection xbind's own requests make to 127.0.0.1 (the port kept),
// trusts the test servers' certificates, and bounds a request by timeout
// (0: the package's).
func seamWeb(t *testing.T, r *Remote, names map[string][]string, timeout time.Duration) *web {
	t.Helper()
	w := &web{}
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
	s := &webSeams{
		tls:     &tls.Config{InsecureSkipVerify: true}, // httptest's certificate, for 127.0.0.1 alone
		timeout: timeout,
		dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			w.mu.Lock()
			w.dialed = append(w.dialed, addr)
			w.mu.Unlock()
			ip, port, _ := net.SplitHostPort(addr)
			if a := netip.MustParseAddr(ip); a.IsLoopback() {
				return (&net.Dialer{}).DialContext(ctx, network, addr) // 127.0.0.2: a second host of this machine
			}
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
		},
	}
	webSeamsOf.Store(r, s)
	t.Cleanup(func() { webSeamsOf.Delete(r) })
	return w
}

func (w *web) dials() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.dialed...)
}

// tlsAt is an https server for t on ip (127.0.0.1, 127.0.0.2: two hosts of
// this machine).
func tlsAt(t *testing.T, ip string, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	l, err := net.Listen("tcp", ip+":0")
	if err != nil {
		t.Skipf("can't listen on %s: %v", ip, err)
	}
	srv.Listener = l
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // handshakes a client refused are no news here
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// proxyTo hands a request to a test git server (http) as it was asked.
func proxyTo(t *testing.T, backend string) http.Handler {
	t.Helper()
	u, err := url.Parse(backend)
	if err != nil {
		t.Fatal(err)
	}
	return httputil.NewSingleHostReverseProxy(u)
}

// portOf is a test server's port.
func portOf(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	u, _ := url.Parse(srv.URL)
	return u.Port()
}

// noGit is a run seam that fails every run that talks to a remote the way
// an unknown host does, and records the addresses asked (the probes).
func noGit(r *Remote) *[]string {
	var mu sync.Mutex
	asked := &[]string{}
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Net != confine.NetNone {
			mu.Lock()
			for i, a := range c.Argv {
				if a == "--" && i+1 < len(c.Argv) {
					*asked = append(*asked, c.Argv[i+1])
				}
			}
			mu.Unlock()
			return confine.Result{}, &confine.ExitError{Code: 128, Stderr: "fatal: unable to access: Could not resolve host"}
		}
		return confine.Run(ctx, c)
	}
	return asked
}

// The dialer's Control judges the address a socket connects to, whatever
// chose it: a private one is refused unless private hosts are allowed.
func TestWebDialJudgesTheSocket(t *testing.T) {
	t.Parallel()
	r := New(t.TempDir())
	ctl := r.dialControl("public.example")
	if err := ctl("tcp4", "10.1.2.3:443", nil); !errors.Is(err, errNotDialed) {
		t.Errorf("10.1.2.3: %v", err)
	}
	if err := ctl("tcp6", "[::1]:443", nil); !errors.Is(err, errNotDialed) {
		t.Errorf("::1: %v", err)
	}
	if err := ctl("tcp4", "93.184.216.34:443", nil); err != nil {
		t.Errorf("a public address: %v", err)
	}
	r.PrivateHosts = func() bool { return true }
	if err := ctl("tcp4", "10.1.2.3:443", nil); err != nil {
		t.Errorf("private hosts allowed: %v", err)
	}
	// a name with a private address among its others is never dialed
	r.PrivateHosts = nil
	r.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("192.168.1.9")}, nil
	}
	if _, err := r.webDial(ctx(t), "tcp", "mixed.example:443"); !errors.Is(err, errNotDialed) {
		t.Errorf("mixed: %v", err)
	}
}
