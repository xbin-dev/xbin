package gitsrc

import (
	"net/netip"
	"testing"
)

// The review of 2026-12-07, finding 5: one "is this address public" for
// xbind's own requests and every run's host, at least as strict as the
// sandbox relay's isPublicStrict and webfetch.PublicAddr — the forms that
// carry or route to an IPv4 address of this server's network (NAT64, 6to4,
// Teredo, IPv4-compatible), the old site-local range, and the reserved,
// benchmarking, IETF and documentation ranges are not public. Each named.
func TestPublicAddrIsTheStrictOne(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		addr, what string
		public     bool
	}{
		{"93.184.216.34", "a public IPv4 address", true},
		{"2606:2800:220:1:248:1893:25c8:1946", "a public IPv6 address", true},
		{"::ffff:93.184.216.34", "a public IPv4 address, IPv4-mapped", true},
		{"64:ff9b::a9fe:a9fe", "NAT64 of 169.254.169.254 (a cloud's metadata)", false},
		{"64:ff9b::a00:5", "NAT64 of 10.0.0.5", false},
		{"64:ff9b::5db8:d822", "NAT64 of a public address (judged as the range: refused)", false},
		{"64:ff9b:1::a00:5", "local-use NAT64 (64:ff9b:1::/48)", false},
		{"2002:a00:5::1", "6to4 of 10.0.0.5", false},
		{"2002:7f00:1::1", "6to4 of 127.0.0.1", false},
		{"2001::1", "Teredo (2001::/32)", false},
		{"::a00:5", "IPv4-compatible 10.0.0.5 (::/96)", false},
		{"::7f00:1", "IPv4-compatible 127.0.0.1", false},
		{"fec0::1", "site-local (fec0::/10)", false},
		{"240.0.0.1", "reserved (240.0.0.0/4)", false},
		{"255.255.255.255", "broadcast", false},
		{"198.18.0.1", "benchmarking (198.18.0.0/15)", false},
		{"198.19.255.1", "benchmarking, its second half", false},
		{"192.0.0.8", "IETF protocol assignments (192.0.0.0/24)", false},
		{"192.0.2.1", "documentation (TEST-NET-1)", false},
		{"198.51.100.7", "documentation (TEST-NET-2)", false},
		{"203.0.113.9", "documentation (TEST-NET-3)", false},
		{"2001:db8::1", "documentation (2001:db8::/32)", false},
		{"3fff::1", "documentation (3fff::/20)", false},
		{"100.64.0.1", "carrier-grade NAT", false},
		{"100.100.100.200", "carrier-grade NAT (a cloud's metadata)", false},
		{"0.1.2.3", "this network", false},
		{"127.0.0.1", "loopback", false},
		{"::1", "loopback, IPv6", false},
		{"10.1.2.3", "private", false},
		{"fd00:ec2::254", "unique local (a cloud's metadata)", false},
		{"169.254.169.254", "link-local", false},
		{"fe80::1", "link-local, IPv6", false},
		{"::", "unspecified", false},
		{"0.0.0.0", "unspecified, IPv4", false},
		{"224.0.0.1", "multicast", false},
	} {
		if got := publicAddr(netip.MustParseAddr(c.addr)); got != c.public {
			t.Errorf("%s (%s): public %v, want %v", c.addr, c.what, got, c.public)
		}
	}
	// the host rule asks it: a name whose one address is NAT64's is refused
	r := New(t.TempDir())
	if r.hostAllowed("nat64.example", []netip.Addr{netip.MustParseAddr("64:ff9b::a00:5")}) {
		t.Error("a host at 64:ff9b::a00:5 is allowed")
	}
}
