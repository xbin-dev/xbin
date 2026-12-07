package wssettings

// allowhosts.go — imports.allowHosts (D295): the hosts an imported tile may
// be fetched from whatever their addresses are — this server, its own
// network — and over http or git:// too. An entry is a host name
// (git.corp.example: that name alone), a wildcard (*.corp.example: the
// names under it, not the name itself), an IP address or a CIDR range; at
// most MaxAllowHosts. What an entry matches is internal/gitsrc's (net.go,
// hostAllowed); its syntax and its one written form are here, so the file,
// the wire and the matcher read the same entries.

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/xbin-dev/xbin/internal/webfetch"
)

// MaxAllowHosts is how many entries imports.allowHosts holds at most.
const MaxAllowHosts = 64

// allowHostsLike is how a sentence shows what an entry may be.
const allowHostsLike = "a host (git.corp.example), *.corp.example for the names under it, an address (10.0.0.5) or a range (10.0.0.0/8)"

// ParseAllowHost reads one entry of imports.allowHosts and answers it in
// its one form: a name lower case, in ASCII, without a trailing dot; an
// address as netip writes it, an IPv4-mapped one as the IPv4 address; a
// range masked to its bits. A port, a path, a user or a scheme is refused
// with a sentence naming the host alone: an entry is a host, allowed on
// every port.
func ParseAllowHost(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("an entry is empty: name %s", allowHostsLike)
	}
	if host, ok := hostOfAddress(s); ok {
		return "", fmt.Errorf("%q is an address, not a host: name the host alone (%s)", clip(s), host)
	}
	if a, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		if a.Zone() != "" {
			return "", fmt.Errorf("%q names a network interface: name the address alone (%s)", clip(s), a.WithZone("").Unmap())
		}
		return a.Unmap().String(), nil
	}
	if i := strings.IndexByte(s, '/'); i >= 0 && strings.Trim(s[:i], "[]") != "" && looksNumeric(strings.Trim(s[:i], "[]")) {
		return parseRange(s, strings.Trim(s[:i], "[]")+s[i:])
	}
	if h, _, err := splitPort(s); err == nil {
		return "", fmt.Errorf("%q names a port: name the host alone (%s); it is allowed on every port", clip(s), strings.ToLower(h))
	}
	if strings.ContainsAny(s, "/@") {
		return "", fmt.Errorf("%q isn't a host name: name %s", clip(s), allowHostsLike)
	}
	p, err := webfetch.ParsePattern(s)
	if err != nil {
		return "", fmt.Errorf("%q isn't a host name: name %s", clip(s), allowHostsLike)
	}
	return string(p), nil
}

// parseRange reads a CIDR range (s as typed, cidr without brackets).
func parseRange(s, cidr string) (string, error) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return "", fmt.Errorf("%q isn't a range: write it as 10.0.0.0/8 or fd00::/8", clip(s))
	}
	if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
		p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
	}
	p = p.Masked()
	if p.Bits() == 0 {
		return "", fmt.Errorf("%q is every address: name the hosts or the ranges imports may reach", clip(s))
	}
	return p.String(), nil
}

// looksNumeric: the part before a range's "/" is an address (digits, dots,
// colons, hex digits), not a name with a path.
func looksNumeric(s string) bool {
	_, err := netip.ParseAddr(s)
	if err == nil {
		return true
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c == '.' || c == ':' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// hostOfAddress: s is an address with a scheme, a path or a user in it
// (https://git.corp.example/acme, git@git.corp.example,
// git.corp.example/acme) — and the host it names.
func hostOfAddress(s string) (string, bool) {
	rest := s
	scheme := false
	if i := strings.Index(rest, "://"); i >= 0 {
		rest, scheme = rest[i+3:], true
	}
	user := false
	if i := strings.IndexByte(rest, '@'); i >= 0 {
		rest, user = rest[i+1:], true
	}
	host, _, hasPath := strings.Cut(rest, "/")
	if h, _, err := splitPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return "", false
	}
	switch {
	case scheme, user:
		return strings.ToLower(host), true
	case hasPath && !looksNumeric(host):
		return strings.ToLower(host), true
	}
	return "", false
}

// splitPort splits host:port, [v6]:port; err when s has no port.
func splitPort(s string) (host, port string, err error) {
	if strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s, ']')
		if end < 0 || !strings.HasPrefix(s[end+1:], ":") {
			return "", "", errors.New("no port")
		}
		return s[1:end], s[end+2:], nil
	}
	if strings.Count(s, ":") != 1 {
		return "", "", errors.New("no port") // none, or an IPv6 address
	}
	h, p, _ := strings.Cut(s, ":")
	return h, p, nil
}

// CheckAllowHosts reads a whole list: each entry in its one form, once, in
// the order given; at most MaxAllowHosts. The error is a sentence naming
// the setting and the entry.
func CheckAllowHosts(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, s := range list {
		e, err := ParseAllowHost(s)
		if err != nil {
			return nil, fmt.Errorf("imports.allowHosts: %w", err)
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	if len(out) > MaxAllowHosts {
		return nil, fmt.Errorf("imports.allowHosts holds at most %d hosts, not %d: allow a range (10.0.0.0/8) or *.corp.example instead of many",
			MaxAllowHosts, len(out))
	}
	return out, nil
}

// AllowedHosts is the list as xbind applies it: nil for none.
func (i ImportDefaults) AllowedHosts() []string {
	if i.AllowHosts == nil || len(*i.AllowHosts) == 0 {
		return nil
	}
	return append([]string(nil), *i.AllowHosts...)
}

// String is the defaults as the audit log writes a change of them.
func (i ImportDefaults) String() string {
	return fmt.Sprintf("{mode:%s wait:%s every:%s privateHosts:%t allowHosts:%v}", i.Mode, i.Wait, i.Every, i.AllowsPrivateHosts(), i.AllowedHosts())
}
