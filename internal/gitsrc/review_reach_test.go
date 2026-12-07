package gitsrc

// The review of 2026-12-07 (V1) on the host rule: its probes, kept as
// regression tests. Each names the finding it closes.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

// strictRemote is a Remote with nothing allowed, whose names resolve as
// names says, and that runs git for real (r.run unset).
func strictRemote(t *testing.T, isolated bool, names map[string][]string) *Remote {
	t.Helper()
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.isolated = func() bool { return isolated }
	r.PrivateHosts = func() bool { return false }
	r.AllowHosts = func() []string { return nil }
	r.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if a := names[host]; a != nil {
			return addrs(a...), nil
		}
		return nil, errors.New("no such host")
	}
	return r
}

// listener is a raw TCP listener on loopback that notes the first line of
// whatever connects to it.
func listener(t *testing.T) (addr string, got chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 64)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			buf := make([]byte, 512)
			n, _ := c.Read(buf)
			first, _, _ := strings.Cut(string(buf[:n]), "\r\n")
			got <- fmt.Sprintf("%q", first)
			_, _ = c.Write([]byte("HTTP/1.0 401 Unauthorized\r\nContent-Length: 0\r\n\r\n"))
			c.Close()
		}
	}()
	return ln.Addr().String(), got
}

func drained(got chan string) []string {
	var out []string
	for {
		select {
		case s := <-got:
			out = append(out, s)
		default:
			return out
		}
	}
}

// covers the review of 2026-12-07, finding 1 (HIGH) — an address whose
// host xbind can't read (url.Parse refuses it: a stray "%") was dialed on
// the host's network, past the whole rule, isolated or not. Now: refused,
// with a sentence, by the import's rule and the older routes' alike.
func TestReachRefusesAnAddressItCantRead(t *testing.T) {
	t.Parallel()
	for _, iso := range []bool{false, true} {
		r := strictRemote(t, iso, nil)
		for _, u := range []string{
			"https://127.0.0.1/a%zz/b.git",
			"http://127.0.0.1:8080/a%zz/b.git",
			"git://169.254.169.254/a%zz/b.git",
			"ssh://git@127.0.0.1/a%zz/b.git",
			"https://10.0.0.5/acme/x%",
			"https://10.0.0.5/acme/x%4",
			"http://169.254.169.254/latest%",
		} {
			for name, reach := range map[string]func(context.Context, string) (confine.Net, error){"reach": r.reach, "Reach": r.Reach} {
				n, err := reach(ctx(t), u)
				if err == nil {
					t.Errorf("isolated=%v %s(%q) = %v, want refused", iso, name, u, n)
					continue
				}
				if !errors.Is(err, ErrAddress) || !strings.Contains(err.Error(), "xbind can't read") {
					t.Errorf("isolated=%v %s(%q): %v, want the address refused with a sentence", iso, name, u, err)
				}
			}
		}
	}
}

// covers the review of 2026-12-07, finding 1 — Parse refuses a "%" that
// isn't followed by two hexadecimal digits; a valid escape is still an
// address's own business.
func TestParseRefusesAStrayPercent(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"127.0.0.1/acme/x%",
		"https://10.0.0.5/acme/x%4",
		"https://github.com/acme/a%zz",
		"http://127.0.0.1:8080/admin%zz/x.git",
		"git@github.com:acme/a%zz.git",
		"ssh://git@127.0.0.1/%zz",
		"github.com/acme/tiles/cal%g0",
		"github.com/acme/tiles@v1%",
	} {
		_, err := Parse(in)
		if err == nil || !errors.Is(err, ErrAddress) || !strings.Contains(err.Error(), `"%"`) {
			t.Errorf("Parse(%q) = %v, want refused for its %%", in, err)
		}
	}
	if _, err := Parse("https://example.com/acme/caf%C3%A9.git"); err != nil {
		t.Errorf("a valid escape: %v", err)
	}
}

// covers the review of 2026-12-07, finding 1 — end to end, without
// isolation: through Resolve (the import routes' entry) and a raw
// ls-remote, an address with an invalid escape reaches nothing on this
// server's loopback.
func TestNothingIsDialedThroughAnAddressItCantRead(t *testing.T) {
	t.Parallel()
	at, got := listener(t)
	r := strictRemote(t, false, nil)
	for _, text := range []string{"http://" + at + "/admin/api%zz/x.git", at + "/latest/meta-data%"} {
		if _, err := r.Resolve(ctx(t), text, ""); err == nil {
			t.Errorf("Resolve(%q) went through", text)
		}
	}
	if _, err := r.lsRemote(ctx(t), "http://"+at+"/internal-service%zz/x.git", true, "HEAD"); err == nil {
		t.Error("ls-remote of an address xbind can't read went through")
	}
	time.Sleep(300 * time.Millisecond)
	if lines := drained(got); len(lines) > 0 {
		t.Errorf("the loopback listener was reached: %v", lines)
	}
}

// covers the review of 2026-12-07, finding 2 (a, b, d) — what ssh must
// never reach is this server, whose addresses are the loopback ones and
// the unspecified ones (which Linux connects to this host); a host that
// ends in a number is an IPv4 address written in full or nothing (the URL
// standard's rule: 127.1, 2130706433, 0x7f000001, 0177.0.0.1 are what
// libc reads as 127.0.0.1 and Go's resolver doesn't); an scp-like address
// with more than one "@" before its path is refused (ssh takes the host
// after the last).
func TestSSHNeverReachesThisServer(t *testing.T) {
	t.Parallel()
	r := strictRemote(t, true, map[string][]string{"self.example": {"127.0.0.1"}})
	for _, u := range []string{
		"git@127.0.0.1:a/b.git",
		"git@localhost:a/b.git",
		"git@self.example:a/b.git",
		"git@0.0.0.0:a/b.git",
		"ssh://git@[::]/a/b.git",
		"ssh://git@[::ffff:127.0.0.1]/a/b.git",
		"ssh://git@[::ffff:0.0.0.0]/a/b.git",
	} {
		_, err := r.reach(ctx(t), u)
		var h *HostRefusal
		if !errors.As(err, &h) || h.Marker != MarkerPrivateHost || !strings.Contains(err.Error(), "is this server itself") {
			t.Errorf("reach(%q) = %v, want refused as this server itself", u, err)
		}
	}
	for _, u := range []string{
		"git@127.1:a/b.git", "git@2130706433:a/b.git", "git@0x7f000001:a/b.git", "git@0:a/b.git",
		"ssh://git@127.1/a/b.git", "https://127.1/a/b.git", "https://0177.0.0.1/a/b.git", "https://0x7f.1/a/b.git",
		"https://2130706433/a/b.git", "http://0:80/a/b.git", "https://127.0.0.1./a/b.git", "https://example.123/a/b.git",
		"https://a.0x10/a/b.git",
	} {
		if _, err := Parse(u); err == nil || !errors.Is(err, ErrAddress) || !strings.Contains(err.Error(), "is not a host name or an address: write the address in full") {
			t.Errorf("Parse(%q) = %v, want the numeric host refused", u, err)
		}
		for name, reach := range map[string]func(context.Context, string) (confine.Net, error){"reach": r.reach, "Reach": r.Reach} {
			if n, err := reach(ctx(t), u); err == nil || !errors.Is(err, ErrAddress) {
				t.Errorf("%s(%q) = %v %v, want refused", name, u, n, err)
			}
		}
	}
	for _, u := range []string{"a@b@127.0.0.1:x/y.git", "git@evil@example.com:x/y.git", "ssh://a@b@127.0.0.1/x/y.git"} {
		if _, err := Parse(u); err == nil {
			t.Errorf("Parse(%q) took it", u)
		}
		for name, reach := range map[string]func(context.Context, string) (confine.Net, error){"reach": r.reach, "Reach": r.Reach} {
			if n, err := reach(ctx(t), u); err == nil || !errors.Is(err, ErrAddress) {
				t.Errorf("%s(%q) = %v %v, want refused", name, u, n, err)
			}
		}
	}
	// a host that ends in a number is fine written in full, and a name
	// that merely holds digits is a name
	for _, u := range []string{"https://93.184.216.34/a/b.git", "https://1e100.net/a/b.git", "https://123.example/a/b.git", "git@10.0.0.5:a/b.git"} {
		if _, err := Parse(u); err != nil {
			t.Errorf("Parse(%q): %v", u, err)
		}
	}
}

// covers the review of 2026-12-07, finding 2 — end to end, without
// isolation, as releases are built: numeric spellings and the unspecified
// address reach nothing on this server's loopback, over ssh (which always
// runs on the host's network) or https.
func TestNumericSpellingsReachNothing(t *testing.T) {
	t.Parallel()
	at, got := listener(t)
	_, port, _ := net.SplitHostPort(at)
	r := strictRemote(t, false, nil)
	for _, u := range []string{
		"ssh://git@127.1:" + port + "/a/b.git",
		"ssh://git@0.0.0.0:" + port + "/a/b.git",
		"ssh://git@[::]:" + port + "/a/b.git",
		"ssh://git@2130706433:" + port + "/a/b.git",
		"https://127.1:" + port + "/a/b.git",
		"https://0:" + port + "/a/b.git",
		"https://0x7f.1:" + port + "/a/b.git",
		"https://0177.0.0.1:" + port + "/a/b.git",
	} {
		if _, err := r.lsRemote(ctx(t), u, true, "HEAD"); err == nil {
			t.Errorf("%s: ls-remote went through", u)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if lines := drained(got); len(lines) > 0 {
		t.Errorf("the loopback listener was reached: %v", lines)
	}
}

// covers the review of 2026-12-07, finding 2 (c) — a run on the host's
// network whose host xbind's resolver finds no address for is refused
// ("xbind can't find <host>"), never taken as public, unless an admin
// named it in imports.allowHosts; under isolation an https run goes
// through the relay as before, which resolves and judges.
func TestNoAddressIsNeverPublic(t *testing.T) {
	t.Parallel()
	r, nets := reachRemote(t, map[string][]string{"public.example": {"93.184.216.34"}})
	r.isolated = func() bool { return false }
	allow := []string{}
	r.AllowHosts = func() []string { return allow }
	for _, u := range []string{"https://printer.local/a/b.git", "git@printer.local:a/b.git", "ssh://git@nowhere.example/a/b.git"} {
		*nets = nil
		_, err := r.Resolve(ctx(t), u, "")
		if err == nil || !strings.Contains(err.Error(), "xbind can't find ") || len(*nets) != 0 {
			t.Errorf("%s: %v (ran %d times), want refused: xbind can't find it", u, err, len(*nets))
		}
	}
	// ssh with isolation too: ssh always runs on the host's network
	r.isolated = func() bool { return true }
	if _, err := r.reach(ctx(t), "git@nowhere.example:a/b.git"); err == nil || !strings.Contains(err.Error(), "xbind can't find nowhere.example") {
		t.Errorf("isolated ssh to a name with no address: %v", err)
	}
	// https under isolation: the relay resolves and judges
	if n, err := r.reach(ctx(t), "https://nowhere.example/a/b.git"); err != nil || n != confine.NetInternet {
		t.Errorf("isolated https to a name with no address: %v %v, want the relay", n, err)
	}
	// named by an admin: the host's network, whatever xbind's resolver says
	allow = []string{"printer.local", "*.corp.example"}
	r.isolated = func() bool { return false }
	for _, u := range []string{"https://printer.local/a/b.git", "git@printer.local:a/b.git", "ssh://git@git.corp.example/a/b.git"} {
		if n, err := r.reach(ctx(t), u); err != nil || n != confine.NetHost {
			t.Errorf("%s allowed by name: %v %v", u, n, err)
		}
	}
	// an address entry names no name: a range is never a way to allow a
	// name that resolves to nothing
	allow = []string{"10.0.0.0/8"}
	if _, err := r.reach(ctx(t), "https://printer.local/a/b.git"); err == nil {
		t.Error("a name with no address, allowed by a range")
	}
}

// covers the review of 2026-12-07, finding 4 — an address or range entry
// of imports.allowHosts matches an address TYPED inside it, never a name
// by what it resolves to (which git would resolve again, and may find
// elsewhere): a name is allowed by a name or *. entry alone.
func TestAnAddressEntryAllowsTypedAddressesOnly(t *testing.T) {
	t.Parallel()
	r, nets := reachRemote(t, map[string][]string{"nas.example": {"10.1.2.3"}, "rebind.example": {"10.1.2.3"}})
	r.isolated = func() bool { return true }
	r.AllowHosts = func() []string { return []string{"10.0.0.0/8"} }
	for u, want := range map[string]confine.Net{
		"https://10.1.2.3/acme/x.git":          confine.NetHost,
		"git://10.9.9.9/acme/x.git":            confine.NetHost,
		"https://[::ffff:10.1.2.3]/acme/x.git": confine.NetHost,
		"https://nas.example/acme/x.git":       0,
		"http://rebind.example/acme/x.git":     0,
	} {
		*nets = nil
		n, err := r.reach(ctx(t), u)
		var h *HostRefusal
		switch {
		case want == 0 && (!errors.As(err, &h) || h.Marker != MarkerPrivateHost):
			t.Errorf("%s: %v %v, want refused as a private host", u, n, err)
		case want != 0 && (err != nil || n != want):
			t.Errorf("%s: %v %v, want %v", u, n, err, want)
		}
	}
}
