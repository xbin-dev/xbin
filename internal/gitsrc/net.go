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
	p, err := r.place(ctx, rawURL, true)
	return p.net, err
}

// Reach is reach for the broker's older routes (POST /git/import, GET
// /git/remote-info; D295 point 4): the host rule alone — they keep the
// schemes they took, http:// and git:// included.
func (r *Remote) Reach(ctx context.Context, rawURL string) (confine.Net, error) {
	p, err := r.place(ctx, rawURL, false)
	return p.net, err
}

// dialPlan is what the rule decided for a run: its network, the host as
// ReadHost read it, the addresses xbind's resolver found for it then (each
// judged), and whether a workspace admin named the host itself
// (imports.allowHosts: a name or *. entry over it, or an address entry
// holding an address typed as the host) — a host so named is trusted
// whatever it resolves to; any other run on the host's network dials the
// addresses judged here and no others (pins.go).
type dialPlan struct {
	net    confine.Net
	host   Host
	addrs  []netip.Addr
	byName bool
}

// place is the rule (reach, Reach). Fail closed: an address whose host
// ReadHost can't read is refused, and so is a run on the host's network
// to a host xbind's resolver finds no address for — unless an admin named
// it (a name only this server's own name service knows: an mDNS or a
// container's name). Under isolation an https run to such a host goes
// through the relay, which resolves and judges it itself.
func (r *Remote) place(ctx context.Context, rawURL string, encrypted bool) (dialPlan, error) {
	h, err := ReadHost(rawURL)
	if err != nil {
		return dialPlan{}, err
	}
	host := h.Name
	addrs := r.addrsOf(ctx, host)
	p := dialPlan{host: h, addrs: addrs, byName: r.AllowHosts != nil && listed(r.AllowHosts(), host)}
	if r.allowed(host, addrs) { // (named, or privateHosts and an address that isn't public: never no address)
		p.net = confine.NetHost
		return p, nil
	}
	if h.SSH() {
		if len(addrs) == 0 {
			return p, cantFind(host)
		}
		for _, a := range addrs {
			if thisServer(a) {
				return p, privateHost(host, a, true)
			}
		}
		p.net = confine.NetHost
		return p, nil
	}
	if !r.hostAllowed(host, addrs) {
		return p, privateHost(host, r.refusedAddr(addrs), false)
	}
	if encrypted && (h.Scheme == "http" || h.Scheme == "git") {
		return p, insecure(rawURL, host)
	}
	if r.isIsolated() {
		p.net = confine.NetInternet
		return p, nil
	}
	if len(addrs) == 0 {
		return p, cantFind(host)
	}
	p.net = confine.NetHost
	return p, nil
}

// thisServer is what "this server" means to every rule here: an address
// that reaches the machine xbind runs on whatever network it is on — a
// loopback address (127.0.0.0/8, ::1), or an unspecified one (0.0.0.0,
// ::), which Linux connects to this host — IPv4-mapped forms included.
// (Its LAN and public addresses reach it too: those are private, or are
// the admin's to know; the ssh rule is about the daemon's own key.)
func thisServer(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsUnspecified()
}

// cantFind refuses a run on the host's network to a host xbind's resolver
// has no address for: whatever git's resolver finds instead was never
// judged.
func cantFind(host string) error {
	name := hostName(host)
	return &Error{Kind: ErrUnreachable, err: ErrNoAddress,
		Msg: "xbind can't find " + name + ": check the address. If it is a name only this server's own name service knows (a .local or a container's name), a workspace admin can allow imports from " + name + " by name (the workspace setting imports.allowHosts)."}
}

// hostAllowed is the host rule (D295 rule 2) every connection of an import
// asks — a run's here, and each one xbind makes itself (a redirect's hop):
// may a connection over https, http or git reach host, as typed, at addrs
// — what it resolves to now, or the one address a dialer is about to
// connect to? Yes when a workspace admin allowed the host (allowed), or
// when every address is public (D293). No address at all is no answer
// here: place refuses a run on the host's network to such a host unless
// an admin named it, the relay judges one under isolation, and mayDial
// asks allowed alone. Whether the transport may be http or git is
// place's (rule 3), and so is ssh's own rule.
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
	return listed(r.AllowHosts(), host)
}

// listed: entries (imports.allowHosts, in wssettings.ParseAllowHost's
// form) name host. A name entry matches the name as typed (any case, a
// trailing dot) and nothing else — not a name under it, not another name
// that resolves to the same address; "*.x" matches the names under x, not
// x. An address or a range matches an address TYPED as the host inside it
// (an IPv4-mapped one as the IPv4 address), never a name by what it
// resolves to: git would resolve that name again, and may find another
// address then (the review of 2026-12-07). A name is allowed by a name or
// a *. entry alone.
func listed(entries []string, host string) bool {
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
	return isIP && inside(nets, ip)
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

// refusedAddr is the address a refusal names: one that isn't public — this
// server's own first.
func (r *Remote) refusedAddr(addrs []netip.Addr) netip.Addr {
	var out netip.Addr
	for _, a := range addrs {
		switch {
		case publicAddr(a):
		case thisServer(a):
			return a
		case !out.IsValid():
			out = a
		}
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

// privateHost refuses a source for where its host is.
func privateHost(host string, a netip.Addr, ssh bool) error {
	where := "inside this server's own network"
	if thisServer(a) {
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
