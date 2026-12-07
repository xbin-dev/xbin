package gitsrc

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
)

func addrs(ss ...string) []netip.Addr {
	var out []netip.Addr
	for _, s := range ss {
		out = append(out, netip.MustParseAddr(s))
	}
	return out
}

// covers D295 — which hosts an admin allowed (imports.allowHosts), and the
// one rule every connection of an import asks (hostAllowed). A name entry
// matches the name as typed — any case, a trailing dot, never a name that
// merely resolves to the same address, nor a name under it; a wildcard the
// names under it; an address or a range an address typed inside it (an
// IPv4-mapped one as its IPv4 address) — never a name by what it resolves
// to (the review of 2026-12-07: git resolves it again). imports.privateHosts
// allows every host that has an address that isn't public. hostAllowed is
// that, or every address public (D293's rule).
func TestHostAllowed(t *testing.T) {
	r := New(t.TempDir())
	r.AllowHosts = func() []string {
		return []string{"git.corp.example", "*.lan.example", "10.0.0.5", "192.168.0.0/16", "fd00::/8", "localhost"}
	}
	for _, c := range []struct {
		host           string
		addrs          []netip.Addr
		allowed, dials bool
	}{
		{"git.corp.example", addrs("10.9.9.9"), true, true},
		{"GIT.Corp.Example.", addrs("10.9.9.9"), true, true},
		{"git.corp.example", addrs("127.0.0.1"), true, true}, // an allowed name is trusted whatever it resolves to
		{"sub.git.corp.example", addrs("10.9.9.9"), false, false},
		{"other.example", addrs("10.9.9.9"), false, false}, // the address git.corp.example has, by another name
		{"a.lan.example", addrs("10.1.1.1"), true, true},
		{"a.b.LAN.example", addrs("127.0.0.1"), true, true},
		{"lan.example", addrs("10.1.1.1"), false, false}, // a wildcard is the names under it alone
		{"10.0.0.5", addrs("10.0.0.5"), true, true},
		{"::ffff:10.0.0.5", addrs("::ffff:10.0.0.5"), true, true},
		{"10.0.0.6", addrs("10.0.0.6"), false, false},
		{"192.168.7.7", addrs("192.168.7.7"), true, true},
		{"[fd00::9]", addrs("fd00::9"), true, true},
		{"fd00::9", addrs("fd00::9"), true, true},
		{"fe80::1", addrs("fe80::1"), false, false},
		{"nas.example", addrs("192.168.1.2"), false, false}, // a name inside a range: not by what it resolves to
		{"nas.example", addrs("192.168.1.2", "10.0.0.5"), false, false},
		{"nas.example", addrs("192.168.1.2", "10.0.0.9"), false, false},
		{"nas.example", addrs("192.168.1.2", "93.184.216.34"), false, false}, // a public one too: neither rule
		{"nas.example", nil, false, true},                                    // nothing resolved: no answer here (place refuses it on the host's network)
		{"public.example", addrs("93.184.216.34"), false, true},
		{"public.example", addrs("93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"), false, true},
		{"localhost", addrs("127.0.0.1"), true, true},
		{"10.0.0.5.nip.example", addrs("10.0.0.5"), false, false}, // an address entry holds typed addresses alone
		{"evil.example", addrs("10.0.0.5", "127.0.0.1"), false, false},
	} {
		if got := r.allowed(c.host, c.addrs); got != c.allowed {
			t.Errorf("allowed(%s, %v) = %v, want %v", c.host, c.addrs, got, c.allowed)
		}
		if got := r.hostAllowed(c.host, c.addrs); got != c.dials {
			t.Errorf("hostAllowed(%s, %v) = %v, want %v", c.host, c.addrs, got, c.dials)
		}
	}

	// every private host
	r.AllowHosts = nil
	r.PrivateHosts = func() bool { return true }
	for _, c := range []struct {
		host           string
		addrs          []netip.Addr
		allowed, dials bool
	}{
		{"intranet.example", addrs("10.1.2.3"), true, true},
		{"127.0.0.1", addrs("127.0.0.1"), true, true},
		{"mixed.example", addrs("93.184.216.34", "192.168.1.9"), true, true},
		{"public.example", addrs("93.184.216.34"), false, true},
		{"nothing.example", nil, false, true},
	} {
		if got := r.allowed(c.host, c.addrs); got != c.allowed {
			t.Errorf("privateHosts: allowed(%s, %v) = %v, want %v", c.host, c.addrs, got, c.allowed)
		}
		if got := r.hostAllowed(c.host, c.addrs); got != c.dials {
			t.Errorf("privateHosts: hostAllowed(%s, %v) = %v, want %v", c.host, c.addrs, got, c.dials)
		}
	}
	// neither
	r.PrivateHosts = nil
	if r.allowed("localhost", addrs("127.0.0.1")) || r.hostAllowed("localhost", addrs("127.0.0.1")) || !r.hostAllowed("public.example", addrs("8.8.8.8")) {
		t.Error("with nothing allowed")
	}
}

// reachRemote is a Remote whose names resolve as names says and whose
// network runs are recorded (their network) and fail, never dialed.
func reachRemote(t *testing.T, names map[string][]string) (*Remote, *[]confine.Net) {
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		out := addrs(names[host]...)
		if out == nil {
			return nil, errors.New("no such host")
		}
		return out, nil
	}
	nets := &[]confine.Net{}
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Net != confine.NetNone {
			*nets = append(*nets, c.Net)
			return confine.Result{}, &confine.ExitError{Code: 128, Stderr: "fatal: unable to access: Could not resolve host"}
		}
		return confine.Run(ctx, c)
	}
	return r, nets
}

// covers D295 — what a source is dialed on, or why it is refused, before
// anything is dialed: an allowed host runs on the host's network whatever
// its addresses and whatever its transport; a host that isn't allowed
// keeps D293's rule (public addresses only, the internet-only network
// under isolation; ssh refused only for this server itself); and http://
// and git:// are taken only for an allowed host or, while privateHosts is
// on, a private one (rule 3) — refused with their own marker and a
// sentence that names the https address to use.
func TestReachAllowList(t *testing.T) {
	t.Parallel()
	r, nets := reachRemote(t, map[string][]string{
		"git.corp.example": {"10.1.2.3"},
		"other.example":    {"10.200.0.1"},
		"rebind.example":   {"10.1.2.3", "127.0.0.1"},
		"half.example":     {"10.1.2.3", "93.184.216.34"},
		"public.example":   {"93.184.216.34"},
		"self.example":     {"127.0.0.1"},
		"intranet.example": {"192.168.4.4"},
	})
	r.isolated = func() bool { return true }
	allow := []string{"git.corp.example", "10.0.0.0/8"}
	r.AllowHosts = func() []string { return allow }
	type want struct {
		net    confine.Net // 0: refused
		marker string
		says   string
	}
	check := func(r *Remote, source string, w want) {
		t.Helper()
		*nets = nil
		_, err := r.Resolve(ctx(t), source, "")
		var h *HostRefusal
		refused := errors.As(err, &h)
		switch {
		case w.marker == "" && refused:
			t.Errorf("%s: refused: %v", source, err)
		case w.marker == "" && (len(*nets) == 0 || (*nets)[0] != w.net):
			t.Errorf("%s: ran on %v, want %v (%v)", source, *nets, w.net, err)
		case w.marker != "" && (!refused || h.Marker != w.marker || len(*nets) != 0 || !errors.Is(err, ErrUnreachable)):
			t.Errorf("%s: %v (marker %v), dialed %d times; want refused as %s", source, err, h, len(*nets), w.marker)
		case w.says != "" && !strings.Contains(err.Error(), w.says):
			t.Errorf("%s: %q doesn't say %q", source, err, w.says)
		}
	}
	for source, w := range map[string]want{
		"https://git.corp.example/acme/x.git":      {net: confine.NetHost},
		"https://GIT.Corp.Example/acme/x.git":      {net: confine.NetHost},
		"https://git.corp.example:8443/acme/x.git": {net: confine.NetHost},
		"http://git.corp.example/acme/x.git":       {net: confine.NetHost},
		"git://git.corp.example/acme/x.git":        {net: confine.NetHost},
		"https://other.example/acme/x.git":         {marker: MarkerPrivateHost}, // a name inside 10/8 by what it resolves to: not allowed (the review of 2026-12-07)
		"git://10.1.2.3/acme/x.git":                {net: confine.NetHost},
		"https://[::ffff:10.1.2.3]/acme/x.git":     {net: confine.NetHost},
		"https://public.example/acme/x.git":        {net: confine.NetInternet},
		"git@public.example:acme/x.git":            {net: confine.NetHost},
		"ssh://git@10.1.2.3/srv/x.git":             {net: confine.NetHost},
		"ssh://git@intranet.example/srv/x.git":     {net: confine.NetHost}, // an ssh host is the admin's key's (D293)
		"https://rebind.example/acme/x.git":        {marker: MarkerPrivateHost, says: "rebind.example (127.0.0.1) is this server itself."},
		"https://half.example/acme/x.git":          {marker: MarkerPrivateHost, says: "half.example (10.1.2.3) is inside this server's own network."}, // not all inside 10/8, and not all public
		"https://intranet.example/acme/x.git": {marker: MarkerPrivateHost,
			says: "intranet.example (192.168.4.4) is inside this server's own network. Imports are fetched from public hosts: a workspace admin can allow imports from intranet.example (the workspace setting imports.allowHosts)."},
		"ssh://git@127.0.0.1/srv/x.git": {marker: MarkerPrivateHost, says: "a workspace admin can allow imports from 127.0.0.1"},
		"git@self.example:srv/x.git":    {marker: MarkerPrivateHost},
		"http://public.example/acme/x.git": {marker: MarkerInsecure,
			says: "http://public.example/acme/x.git isn't encrypted: anyone on the way to public.example could swap the code xbind then runs. Use https://public.example/acme/x.git, or a workspace admin can allow public.example as it is (the workspace setting imports.allowHosts)."},
		"git://public.example/acme/x.git":      {marker: MarkerInsecure, says: "Use https://public.example/acme/x.git,"},
		"git://public.example:9418/acme/x.git": {marker: MarkerInsecure, says: "Use https://public.example/acme/x.git,"},
		"http://public.example:8080/acme/x":    {marker: MarkerInsecure, says: "Use https://public.example:8080/acme/x"},
		"http://unknown.example/acme/x.git":    {marker: MarkerInsecure}, // a name that doesn't resolve isn't private
		"http://intranet.example/acme/x.git":   {marker: MarkerPrivateHost},
	} {
		check(r, source, w)
	}
	// the host a refusal names is the one an admin adds: as typed, lower case, without its port
	for source, host := range map[string]string{
		"https://Intranet.Example:8443/acme/x.git": "intranet.example",
		"http://public.example./acme/x.git":        "public.example",
		"https://[fd00::1]/acme/x.git":             "fd00::1",
		"git@self.example:srv/x.git":               "self.example",
	} {
		_, err := r.Resolve(ctx(t), source, "")
		var h *HostRefusal
		if !errors.As(err, &h) || h.Host != host {
			t.Errorf("%s: the refusal names %v, want %q (%v)", source, h, host, err)
		}
	}

	// privateHosts: every private host, http and git:// to them too (the UI
	// harness's git server is http://127.0.0.1); a public host still over
	// https only, and through the relay under isolation
	allow = nil
	r.PrivateHosts = func() bool { return true }
	for source, w := range map[string]want{
		"http://127.0.0.1:1/acme/x.git":       {net: confine.NetHost},
		"http://localhost:1/acme/x.git":       {net: confine.NetHost},
		"https://intranet.example/acme/x.git": {net: confine.NetHost},
		"git://intranet.example/acme/x.git":   {net: confine.NetHost},
		"git@self.example:srv/x.git":          {net: confine.NetHost},
		"https://public.example/acme/x.git":   {net: confine.NetInternet},
		"http://public.example/acme/x.git":    {marker: MarkerInsecure},
	} {
		check(r, source, w)
	}
	// without isolation there is no relay: the host's network, after the check
	r.isolated = func() bool { return false }
	check(r, "https://public.example/acme/x.git", want{net: confine.NetHost})
	check(r, "http://public.example/acme/x.git", want{marker: MarkerInsecure})
	r.PrivateHosts = nil
	check(r, "http://127.0.0.1:1/acme/x.git", want{marker: MarkerPrivateHost})
}

// covers D295 point 4 — the older routes' rule (Reach): the host rule
// alone, so http:// and git:// stay what they were; a private host is
// refused unless allowed; under isolation a host that isn't allowed is
// dialed through the relay.
func TestReachOlderRoutes(t *testing.T) {
	r, _ := reachRemote(t, map[string][]string{
		"git.corp.example": {"10.1.2.3"},
		"public.example":   {"93.184.216.34"},
		"intranet.example": {"192.168.4.4"},
	})
	r.isolated = func() bool { return true }
	r.AllowHosts = func() []string { return []string{"git.corp.example"} }
	for source, want := range map[string]confine.Net{
		"https://public.example/acme/x.git":   confine.NetInternet,
		"http://public.example/acme/x.git":    confine.NetInternet,
		"git://public.example/acme/x.git":     confine.NetInternet,
		"git@public.example:acme/x.git":       confine.NetHost,
		"http://git.corp.example/acme/x.git":  confine.NetHost,
		"ssh://git@intranet.example/x.git":    confine.NetHost,
		"https://intranet.example/acme/x.git": 0,
		"git://127.0.0.1/acme/x.git":          0,
		"git@127.0.0.1:acme/x.git":            0,
	} {
		got, err := r.Reach(ctx(t), source)
		if want == 0 {
			if !errors.Is(err, ErrPrivateHost) || !strings.Contains(err.Error(), "imports.allowHosts") {
				t.Errorf("%s: %v %v, want refused", source, got, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", source, got, err, want)
		}
	}
}
