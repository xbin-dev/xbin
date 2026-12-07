package gitsrc

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// net.go — which hosts a source may name, and the network its git runs on
// (D293). xbind dials a source for whoever may own a tile, and again every
// day unattended; its git runs where the daemon runs. So by default an
// import reaches public hosts only:
//
//   - An https, http or git source whose host is this server or inside its
//     network — loopback, a private or link-local range (a cloud's metadata
//     address is one), carrier-grade NAT, the unspecified address — is
//     refused before anything is dialed. Where tools run sandboxed
//     (--isolate) its git then runs on confine.NetInternet: an empty network
//     namespace whose only way out is xbind's relay, which resolves names
//     itself and connects to public addresses alone — whatever the name
//     resolves to by then, and whatever the far end redirects to. Without
//     isolation there is no sandbox to put between git and the network: the
//     host is resolved first and refused when any address it has isn't
//     public, and that is all — weaker, since a name can resolve differently
//     a moment later (redirects are off for every run either way,
//     hardening.go).
//   - An ssh source runs on the host's network with the daemon's own key and
//     known_hosts, which are the admin's own provisioning: the hosts it
//     reaches are those the admin gave it a key for. It is refused only
//     when its host is this server itself (loopback): the daemon's key must
//     not be a way into the machine it runs on.
//   - A workspace admin allows private hosts (the workspace setting
//     imports.privateHosts): then every source runs on the host's network,
//     as before D293, and nothing is refused for where it is.
//
// POST /git/import and GET /git/remote-info (the broker's own git) are not
// this package's and keep the reach they had.

// reach decides the network of a run that talks to rawURL, or refuses the
// address.
func (r *Remote) reach(ctx context.Context, rawURL string) (confine.Net, error) {
	if r.PrivateHosts != nil && r.PrivateHosts() {
		return confine.NetHost, nil
	}
	host, ssh := hostOfURL(rawURL)
	if host == "" {
		return confine.NetHost, nil // not an address Parse made: the run says so
	}
	addrs := r.addrsOf(ctx, host)
	for _, a := range addrs {
		switch {
		case ssh && a.Unmap().IsLoopback():
			return 0, privateHost(host, a, true)
		case !ssh && !publicAddr(a):
			return 0, privateHost(host, a, false)
		}
	}
	isolated := confine.Isolated()
	if r.isolated != nil {
		isolated = r.isolated()
	}
	if ssh || !isolated {
		return confine.NetHost, nil
	}
	return confine.NetInternet, nil
}

// addrsOf is the addresses host has: itself when it is one, else what the
// resolver says now (none when it says nothing: git then says the host
// can't be found).
func (r *Remote) addrsOf(ctx context.Context, host string) []netip.Addr {
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return []netip.Addr{a}
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	}
	lookup := r.lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, lsRemoteTimeout)
	defer cancel()
	addrs, _ := lookup(ctx, host)
	return addrs
}

// publicAddr is the relay's "internet" test (sandbox.isPublic), and no
// carrier-grade NAT or "this network" address either: an address on the
// public internet.
func publicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

var notPublic = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT (and overlay networks that borrow it)
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"
}

// hostOfURL is the host of an address as Parse makes them — a URL
// (https://host/…, ssh://user@host:port/…) or the scp form (user@host:path)
// — and whether it is an ssh one.
func hostOfURL(raw string) (host string, ssh bool) {
	if i := strings.Index(raw, "://"); i > 0 {
		u, err := url.Parse(raw)
		if err != nil {
			return "", false
		}
		return u.Hostname(), strings.EqualFold(u.Scheme, "ssh")
	}
	// scp form: [user@]host:path
	rest := raw
	if at := strings.IndexByte(rest, '@'); at >= 0 {
		rest = rest[at+1:]
	}
	if strings.HasPrefix(rest, "[") { // [v6]:path
		if end := strings.IndexByte(rest, ']'); end > 0 {
			return rest[1:end], true
		}
		return "", true
	}
	if c := strings.IndexByte(rest, ':'); c > 0 {
		return rest[:c], true
	}
	return "", true
}

// privateHost refuses a source for where its host is.
func privateHost(host string, a netip.Addr, ssh bool) error {
	where := "inside this server's own network"
	if a.Unmap().IsLoopback() {
		where = "this server itself"
	}
	at := ""
	if a.String() != strings.Trim(host, "[]") {
		at = " (" + a.Unmap().String() + ")"
	}
	what := "Imports are fetched from public hosts"
	if ssh {
		what = "An import over ssh is never fetched from the server xbind runs on"
	}
	return &Error{Kind: ErrUnreachable, err: ErrPrivateHost,
		Msg: host + at + " is " + where + ". " + what + ": a workspace admin can allow private hosts for imports (the workspace setting imports.privateHosts)."}
}
