package gitsrc

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/idna"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/webfetch"
)

// net.go — which hosts a source may name, and the network its git runs on
// (D293, D295). xbind dials a source for whoever may own a tile, and again
// every day unattended; its git runs where the daemon runs. So by default an
// import reaches public hosts only, over encrypted transports:
//
//   - A host a workspace admin allowed (allowed: imports.allowHosts names it,
//     by its name, a wildcard over it, or addresses that hold every address
//     it has; or imports.privateHosts is on and it has an address that isn't
//     public) runs on the host's network, whatever its addresses, over any
//     transport an import takes. That is the admin's decision and the point
//     of the list: an allowed NAME is trusted whatever it resolves to.
//   - Any other https, http or git source whose host is this server or
//     inside its network — loopback, a private or link-local range (a
//     cloud's metadata address is one), carrier-grade NAT, the unspecified
//     address — is refused before anything is dialed. Where tools run
//     sandboxed (--isolate) its git then runs on confine.NetInternet: an
//     empty network namespace whose only way out is xbind's relay, which
//     resolves names itself and connects to public addresses alone —
//     whatever the name resolves to by then, and whatever the far end
//     redirects to. Without isolation there is no sandbox to put between
//     git and the network: the host is resolved first and refused when any
//     address it has isn't public, and that is all — weaker, since a name
//     can resolve differently a moment later (redirects are off for every
//     run either way, hardening.go). The same holds for a name allowed by
//     the addresses it resolves to: it is checked here, before the run,
//     and git dials what it resolves then.
//   - http:// and git:// carry the code in the clear: anyone on the way
//     could swap what xbind then runs. Like Go, whose GOINSECURE this list
//     is, an import takes them only for an allowed host (rule 3) — the
//     refusal names the https address to try.
//   - An ssh source that isn't allowed runs on the host's network with the
//     daemon's own key and known_hosts, which are the admin's own
//     provisioning: the hosts it reaches are those the admin gave it a key
//     for. It is refused only when its host is this server itself
//     (loopback): the daemon's key must not be a way into the machine it
//     runs on.
//
// POST /git/import and GET /git/remote-info (the broker's own git) ask
// Reach: the host rule, not rule 3 — they keep the schemes they took.

// The words a route answers a refusal of a source's host with (marker).
const (
	MarkerPrivateHost = "private-host" // this server, or inside its network, and not allowed
	MarkerInsecure    = "insecure"     // http:// or git:// to a host that isn't allowed
)

// ErrInsecure comes with ErrUnreachable for an http:// or git:// source
// whose host isn't allowed (D295 rule 3).
var ErrInsecure = errors.New("the repository's address isn't encrypted")

// HostRefusal is a source refused for its host before anything was
// dialed: Marker is the word a route answers with (MarkerPrivateHost,
// MarkerInsecure), Host the host as typed — lower case, without its port
// or a trailing dot — which is what a workspace admin adds to
// imports.allowHosts to allow it. It unwraps to ErrPrivateHost or
// ErrInsecure.
type HostRefusal struct {
	Marker string
	Host   string
	is     error
}

func (h *HostRefusal) Error() string { return h.is.Error() }
func (h *HostRefusal) Unwrap() error { return h.is }

// hostRefused: err refuses the source for its host; no other address on
// that host fares better.
func hostRefused(err error) bool {
	var h *HostRefusal
	return errors.As(err, &h)
}

// reach decides the network of a run that talks to rawURL, or refuses the
// address: the host rule, and encrypted transports only (rule 3).
func (r *Remote) reach(ctx context.Context, rawURL string) (confine.Net, error) {
	return r.netFor(ctx, rawURL, true)
}

// Reach is reach for the broker's older routes (POST /git/import, GET
// /git/remote-info; D295 point 4): the host rule alone — they keep the
// schemes they took, http:// and git:// included.
func (r *Remote) Reach(ctx context.Context, rawURL string) (confine.Net, error) {
	return r.netFor(ctx, rawURL, false)
}

func (r *Remote) netFor(ctx context.Context, rawURL string, encrypted bool) (confine.Net, error) {
	host, ssh := hostOfURL(rawURL)
	if host == "" {
		return confine.NetHost, nil // not an address Parse made: the run says so
	}
	addrs := r.addrsOf(ctx, host)
	if r.allowed(host, addrs) {
		return confine.NetHost, nil
	}
	if ssh {
		for _, a := range addrs {
			if a.Unmap().IsLoopback() {
				return 0, privateHost(host, a, true)
			}
		}
		return confine.NetHost, nil
	}
	if !r.hostAllowed(host, addrs) {
		return 0, privateHost(host, r.refusedAddr(addrs), false)
	}
	if encrypted && insecureScheme(rawURL) {
		return 0, insecure(rawURL, host)
	}
	isolated := confine.Isolated()
	if r.isolated != nil {
		isolated = r.isolated()
	}
	if isolated {
		return confine.NetInternet, nil
	}
	return confine.NetHost, nil
}

// hostAllowed is the host rule (D295 rule 2) every connection of an import
// asks — a run's here, and each one xbind makes itself (a redirect's hop):
// may a connection over https, http or git reach host, as typed, at addrs
// — what it resolves to now, or the one address a dialer is about to
// connect to? Yes when a workspace admin allowed the host (allowed), or
// when every address is public (D293). No addresses counts as public:
// what is dialed then finds nothing, or is judged by the relay. Whether
// the transport may be http or git is reach's (rule 3), and ssh's own
// rule is netFor's.
func (r *Remote) hostAllowed(host string, addrs []netip.Addr) bool {
	return r.allowed(host, addrs) || everyPublic(addrs)
}

// allowed: a workspace admin allowed host — imports.privateHosts is on and
// it has an address that isn't public, or imports.allowHosts lists it
// (listed).
func (r *Remote) allowed(host string, addrs []netip.Addr) bool {
	if r.PrivateHosts != nil && r.PrivateHosts() && !everyPublic(addrs) {
		return true
	}
	if r.AllowHosts == nil {
		return false
	}
	return listed(r.AllowHosts(), host, addrs)
}

// listed: entries (imports.allowHosts, in wssettings.ParseAllowHost's
// form) allow host at addrs. A name entry matches the name as typed (any
// case, a trailing dot) and nothing else — not a name under it, not
// another name that resolves to the same address; "*.x" matches the names
// under x, not x. An address or a range matches an address typed inside
// it (an IPv4-mapped one as the IPv4 address), and a name all of whose
// addresses (at least one) are inside such entries.
func listed(entries []string, host string, addrs []netip.Addr) bool {
	name := hostName(host)
	ip, err := netip.ParseAddr(name)
	isIP := err == nil
	var nets []netip.Prefix
	for _, e := range entries {
		if p, ok := entryPrefix(e); ok {
			nets = append(nets, p)
			continue
		}
		if !isIP && nameMatch(hostName(e), name) {
			return true
		}
	}
	if isIP {
		return inside(nets, ip)
	}
	if len(addrs) == 0 || len(nets) == 0 {
		return false
	}
	for _, a := range addrs {
		if !inside(nets, a) {
			return false
		}
	}
	return true
}

// hostName is a host as entries are matched against it: lower case, ASCII,
// no brackets, no trailing dot.
func hostName(h string) string {
	h = strings.TrimSuffix(strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]")), ".")
	for _, c := range h {
		if c > 0x7f {
			if a, err := idna.Lookup.ToASCII(h); err == nil {
				return strings.ToLower(a)
			}
			break
		}
	}
	return h
}

func nameMatch(entry, name string) bool {
	if under, ok := strings.CutPrefix(entry, "*."); ok {
		return strings.HasSuffix(name, "."+under)
	}
	return entry == name
}

// entryPrefix is an address or range entry as a prefix.
func entryPrefix(e string) (netip.Prefix, bool) {
	if p, err := netip.ParsePrefix(e); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(strings.Trim(e, "[]")); err == nil {
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

func inside(nets []netip.Prefix, a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range nets {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// everyPublic: every address is public (none counts as all).
func everyPublic(addrs []netip.Addr) bool {
	for _, a := range addrs {
		if !publicAddr(a) {
			return false
		}
	}
	return true
}

// refusedAddr is the address a refusal names: one that isn't public and
// that no address entry holds — this server's own first.
func (r *Remote) refusedAddr(addrs []netip.Addr) netip.Addr {
	var nets []netip.Prefix
	if r.AllowHosts != nil {
		for _, e := range r.AllowHosts() {
			if p, ok := entryPrefix(e); ok {
				nets = append(nets, p)
			}
		}
	}
	var out, first netip.Addr
	for _, a := range addrs {
		if !publicAddr(a) && !first.IsValid() {
			first = a
		}
		switch {
		case publicAddr(a) || inside(nets, a):
		case a.Unmap().IsLoopback():
			return a
		case !out.IsValid():
			out = a
		}
	}
	if !out.IsValid() { // every private one is listed, and a public one isn't: the first private one
		return first
	}
	return out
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

// publicAddr is one "is this address public" for xbind's own requests and
// every run's host (the review of 2026-12-07): webfetch.PublicAddr, the
// strictest xbind has — loopback, private, link-local, multicast,
// unspecified, carrier-grade NAT, "this network", benchmarking, reserved,
// documentation, and the IPv6 forms that carry or route to an IPv4 address
// (NAT64, 6to4, Teredo, IPv4-compatible, IPv4-translated) and the old
// site-local range are not. At least as strict as the sandbox relay's
// isPublicStrict: what xbind dials itself is never judged more loosely
// than what a sandbox may.
func publicAddr(a netip.Addr) bool { return webfetch.PublicAddr(a.WithZone("")) }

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
	if a.IsValid() && a.Unmap().String() != hostName(host) && a.String() != hostName(host) {
		at = " (" + a.Unmap().String() + ")"
	}
	what := "Imports are fetched from public hosts"
	if ssh {
		what = "An import over ssh isn't fetched from the server xbind runs on"
	}
	name := hostName(host)
	return &Error{Kind: ErrUnreachable, err: &HostRefusal{Marker: MarkerPrivateHost, Host: name, is: ErrPrivateHost},
		Msg: host + at + " is " + where + ". " + what + ": a workspace admin can allow imports from " + name + " (the workspace setting imports.allowHosts)."}
}

// insecureScheme: rawURL is an http:// or git:// address.
func insecureScheme(rawURL string) bool {
	scheme, _, ok := strings.Cut(rawURL, "://")
	scheme = strings.ToLower(scheme)
	return ok && (scheme == "http" || scheme == "git")
}

// insecure refuses an http:// or git:// source whose host isn't allowed,
// naming the https address to try.
func insecure(rawURL, host string) error {
	name := hostName(host)
	return &Error{Kind: ErrUnreachable, err: &HostRefusal{Marker: MarkerInsecure, Host: name, is: ErrInsecure},
		Msg: rawURL + " isn't encrypted: anyone on the way to " + name + " could swap the code xbind then runs. Use " + httpsOf(rawURL) +
			", or a workspace admin can allow " + name + " as it is (the workspace setting imports.allowHosts)."}
}

// httpsOf is the https address of an http:// or git:// one: the port of
// git's own protocol, and http's 80, dropped.
func httpsOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "the https address of the repository"
	}
	if strings.EqualFold(u.Scheme, "git") || u.Port() == "80" {
		u.Host = u.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	}
	u.Scheme = "https"
	return u.String()
}
