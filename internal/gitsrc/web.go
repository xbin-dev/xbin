package gitsrc

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"syscall"
	"time"
)

// web.go — the requests xbind makes to a repository's host itself (D297),
// not through git: the page `go get` reads to learn where a repository ends
// (discover.go), and the one request a moved repository is followed with
// (moved.go). xbind dials what a far end names in both, so every
// connection is judged where it is made: the host's name and the
// addresses it resolves to before anything is dialed (mayDial), then the
// address the socket actually connects to, again, as the dialer's Control
// sees it — a name that answers differently a moment later reaches
// nothing. No proxy of the environment's, no cookies, no credentials, no
// redirect followed by the client: each hop is its caller's to judge.

// The bounds of one of xbind's own requests (and the redirects it follows).
const (
	webTimeout = 10 * time.Second
	webMaxBody = 1 << 20 // bytes of a page read: a go-import tag is in its head
	maxHops    = 5       // redirects followed, a page's or a moved repository's
)

// mayDial: may xbind's own request connect to host, whose addresses are
// addrs (every one; a single address when the socket is judged)? The same
// answer a run's host gets (net.go hostAllowed, D295): a host a workspace
// admin allowed, or one all of whose addresses are public. One difference:
// a name with no address is not "public" here — there is nothing to dial,
// and a request of xbind's own has no relay behind it to judge the name
// later — so it passes only when the admin allowed it by name.
func (r *Remote) mayDial(host string, addrs []netip.Addr) bool {
	if len(addrs) == 0 {
		return r.allowed(host, addrs)
	}
	return r.hostAllowed(host, addrs)
}

// errNotDialed is a connection mayDial refused: what a page or a hop named
// is never dialed.
var errNotDialed = errors.New("gitsrc: not a host xbind's own requests may reach")

// webSeams are the test seams of xbind's own requests, kept beside the
// Remote they are for (seamWeb, tests alone): Remote is git.go's, and
// another track adds to it meanwhile.
type webSeams struct {
	dial    func(ctx context.Context, network, addr string) (net.Conn, error) // connects to a judged ip:port; nil = a net.Dialer
	tls     *tls.Config                                                       // nil = the system's roots
	timeout time.Duration                                                     // 0 = webTimeout
	lookup  time.Duration                                                     // 0 = lookupTimeout
}

var webSeamsOf sync.Map // *Remote → *webSeams

func (r *Remote) webSeams() *webSeams {
	if v, ok := webSeamsOf.Load(r); ok {
		return v.(*webSeams)
	}
	return nil
}

func (r *Remote) webTimeout() time.Duration {
	if s := r.webSeams(); s != nil && s.timeout > 0 {
		return s.timeout
	}
	return webTimeout
}

// webClient is the client of one of xbind's own requests: every
// connection judged (webDial), no proxy, no cookie jar, no redirect
// followed (http.ErrUseLastResponse: the caller judges each hop).
func (r *Remote) webClient() *http.Client {
	tr := &http.Transport{
		Proxy:                  nil, // never the environment's: a proxy dials on its own, past every check here
		DialContext:            r.webDial,
		DisableKeepAlives:      true,
		TLSHandshakeTimeout:    webTimeout,
		ResponseHeaderTimeout:  webTimeout,
		MaxResponseHeaderBytes: 64 << 10,
	}
	if s := r.webSeams(); s != nil && s.tls != nil {
		tr.TLSClientConfig = s.tls
	}
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// webDial is the transport's DialContext: the name resolved once, every
// address judged with the name (mayDial), one of them connected to by its
// address — nothing resolves the name again — and the socket's own peer
// judged once more by the dialer's Control.
func (r *Remote) webDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	addrs := r.addrsOf(ctx, host)
	if len(addrs) == 0 {
		return nil, errors.New("gitsrc: " + shownHost(host) + " has no address") // (a hop's host is a far end's: judged before it is said)
	}
	if !r.mayDial(host, addrs) {
		return nil, errNotDialed
	}
	dial := (&net.Dialer{Timeout: webTimeout, Control: r.dialControl(host)}).DialContext
	if s := r.webSeams(); s != nil && s.dial != nil {
		dial = s.dial
	}
	var last error
	for _, a := range addrs {
		c, err := dial(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

// dialControl refuses a socket about to connect to an address mayDial
// doesn't allow for host — whatever chose that address.
func (r *Remote) dialControl(host string) func(network, address string, _ syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !r.mayDial(host, []netip.Addr{ap.Addr()}) {
			return errNotDialed
		}
		return nil
	}
}

// isRedirect: an answer that names another address in Location.
func isRedirect(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}
