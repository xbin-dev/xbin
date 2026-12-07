package gitsrc

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// covers the review of 2026-12-07, finding 1 — ReadHost, the one reader of
// the host an address names: what it reads, and what it refuses with a
// sentence rather than guess.
func TestReadHost(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]Host{
		"https://github.com/acme/tiles.git":           {Scheme: "https", Name: "github.com", Path: "/acme/tiles.git"},
		"HTTPS://GitHub.COM:8443/acme/tiles":          {Scheme: "https", Name: "github.com", Port: "8443", Path: "/acme/tiles"},
		"https://user:p%40ss@git.example.com/x/y.git": {Scheme: "https", User: "user", Name: "git.example.com", Path: "/x/y.git"},
		"http://127.0.0.1:8080/x.git":                 {Scheme: "http", Name: "127.0.0.1", Port: "8080", Path: "/x.git"},
		"git://example.org/x.git":                     {Scheme: "git", Name: "example.org", Path: "/x.git"},
		"ssh://git@[::1]:2200/x/repo.git":             {Scheme: "ssh", User: "git", Name: "::1", Port: "2200", Path: "/x/repo.git"},
		"ssh://git@[::ffff:10.0.0.5]/x.git":           {Scheme: "ssh", User: "git", Name: "::ffff:10.0.0.5", Path: "/x.git"},
		"git@github.com:acme/tiles.git":               {Scheme: "ssh", User: "git", Name: "github.com", Path: "acme/tiles.git", SCP: true},
		"git@[fd00::1]:/srv/x.git":                    {Scheme: "ssh", User: "git", Name: "fd00::1", Path: "/srv/x.git", SCP: true},
		"git@Git.Example.COM.:x.git":                  {Scheme: "ssh", User: "git", Name: "git.example.com.", Path: "x.git", SCP: true},
		"https://my_host.example/x.git":               {Scheme: "https", Name: "my_host.example", Path: "/x.git"},
		"https://1e100.net/x.git":                     {Scheme: "https", Name: "1e100.net", Path: "/x.git"},
		"https://0.0.0.0/x.git":                       {Scheme: "https", Name: "0.0.0.0", Path: "/x.git"},
		"https://host:/x.git":                         {Scheme: "https", Name: "host", Path: "/x.git"},
		"https://evil.example#@good.example":          {Scheme: "https", Name: "evil.example"}, // a fragment, as curl reads it too
	} {
		got, err := ReadHost(raw)
		if err != nil || got != want {
			t.Errorf("ReadHost(%q) = %+v %v, want %+v", raw, got, err, want)
		}
	}
	for raw, says := range map[string]string{
		"https://127.0.0.1/a%zz/b.git":      `isn't followed by two hexadecimal digits`,
		"https://10.0.0.5/acme/x%":          `isn't followed by two hexadecimal digits`,
		"https://127.1/x.git":               "127.1 is not a host name or an address: write the address in full",
		"https://2130706433/x.git":          "is not a host name or an address",
		"https://0x7f000001/x.git":          "is not a host name or an address",
		"https://0x7f.1/x.git":              "is not a host name or an address",
		"https://0177.0.0.1/x.git":          "is not a host name or an address",
		"https://0/x.git":                   "is not a host name or an address",
		"https://127.0.0.1./x.git":          "is not a host name or an address",
		"https://foo.0x/x.git":              "is not a host name or an address",
		"git@127.1:x.git":                   "is not a host name or an address",
		"https://%31%32%37.0.0.1/x.git":     "xbind can't read the host",
		"https://a@b@127.0.0.1/x.git":       `more than one "@"`,
		"a@b@127.0.0.1:x/y.git":             `more than one "@"`,
		"ssh://a@b@127.0.0.1/x/y.git":       `more than one "@"`,
		"git://user@example.org/x.git":      "carries no user name",
		"https://bücher.example/x.git":      "ASCII form",
		"https://[fe80::1%25eth0]/x.git":    "",
		"https://[::1/x.git":                "",
		"https://host:99999/x.git":          "port",
		"https://host:0/x.git":              "port",
		"https://-host/x.git":               "is not a host name git can reach",
		"https://a..b/x.git":                "is not a host name git can reach",
		"https:///x.git":                    "names no host",
		"file:///etc/passwd":                "only https, http, ssh and git",
		"ext::sh -c id":                     "",
		"-oProxyCommand=id@host:x":          `starts with "-"`,
		"a/b@host:path":                     "path on this machine",
		"host:path":                         "",
		"https://host/x y":                  "space",
		"https://host/x\n":                  "space or a control character",
		"https://host\\@evil.example/x.git": "",
		"git@host":                          "",
	} {
		h, err := ReadHost(raw)
		if err == nil {
			t.Errorf("ReadHost(%q) = %+v, want refused", raw, h)
			continue
		}
		if !errors.Is(err, ErrAddress) || !strings.Contains(err.Error(), says) {
			t.Errorf("ReadHost(%q): %v, want ErrAddress saying %q", raw, err, says)
		}
	}
}

// naiveHost is a second reader of an address's host, written apart from
// ReadHost, for the invariant: a URL's authority after its last "@", its
// port and brackets off; an scp address's between "@" and ":".
func naiveHost(raw string) string {
	if i := strings.Index(raw, "://"); i > 0 {
		auth := raw[i+3:]
		if j := strings.IndexAny(auth, "/?#"); j >= 0 {
			auth = auth[:j]
		}
		if at := strings.LastIndexByte(auth, '@'); at >= 0 {
			auth = auth[at+1:]
		}
		if strings.HasPrefix(auth, "[") {
			return strings.ToLower(auth[1:strings.IndexByte(auth, ']')])
		}
		h, _, _ := strings.Cut(auth, ":")
		return strings.ToLower(h)
	}
	rest := raw[strings.IndexByte(raw, '@')+1:]
	if strings.HasPrefix(rest, "[") {
		return strings.ToLower(rest[1:strings.IndexByte(rest, ']')])
	}
	h, _, _ := strings.Cut(rest, ":")
	return strings.ToLower(h)
}

// readsBack is the invariant: every address Parse hands out for text is
// read by ReadHost (the rule's reader), by url.Parse where it is a URL, by
// Dialed (the sign-ins' reader) and by Parse itself again — all as the
// same host, the one a reader written apart (naiveHost) finds.
func readsBack(t *testing.T, text string) {
	t.Helper()
	c, err := Parse(text)
	if err != nil {
		return
	}
	for _, sp := range c.Splits {
		h, err := ReadHost(sp.URL)
		if err != nil {
			t.Fatalf("Parse(%q) handed out %q, which ReadHost refuses: %v", text, sp.URL, err)
		}
		if n := naiveHost(sp.URL); h.Name != n {
			t.Fatalf("Parse(%q) handed out %q: ReadHost reads %q, the address names %q", text, sp.URL, h.Name, n)
		}
		if !h.SCP {
			if u, err := url.Parse(sp.URL); err != nil || strings.ToLower(u.Hostname()) != h.Name {
				t.Fatalf("Parse(%q) handed out %q: url.Parse reads %v %v", text, sp.URL, u, err)
			}
		}
		dn := h.Name
		if strings.Contains(dn, ":") {
			dn = "[" + dn + "]"
		}
		if d, ok := Dialed(sp.URL); !ok || d.Host != dn && !strings.HasPrefix(d.Host, dn+":") {
			t.Fatalf("Parse(%q) handed out %q: Dialed reads %+v", text, sp.URL, d)
		}
		again, err := Parse(sp.URL) // (it may refuse it whole: codeberg.org/0 names no owner/repo)
		if err != nil && errors.Is(err, ErrAddress) && strings.Contains(err.Error(), "xbind can't read") {
			t.Fatalf("Parse(%q) handed out %q, whose host Parse can't read: %v", text, sp.URL, err)
		}
		for _, sp2 := range again.Splits {
			if h2, err := ReadHost(sp2.URL); err != nil || h2.Name != h.Name {
				t.Fatalf("Parse(%q) → %q → %q reads %q %v, not %q", text, sp.URL, sp2.URL, h2.Name, err, h.Name)
			}
		}
	}
}

// parseSeeds are texts the invariant and the fuzzer start from: the shared
// vectors' (testdata/canonical.json) and the spellings the review used.
func parseSeeds(t testing.TB) []string {
	out := []string{
		"github.com/acme/tiles", "https://github.com/acme/tiles.git//cal@v1", "git@github.com:acme/tiles.git",
		"ssh://git@[::1]:2200/x/repo.git", "git@[fd00::1]:x/repo.git", "127.0.0.1:38211/acme/tiles.git//cal",
		"https://127.0.0.1/a%zz/b.git", "127.0.0.1/acme/x%", "https://10.0.0.5/acme/x%4", "git://169.254.169.254/a%zz/b",
		"ssh://git@127.0.0.1/%zz", "git@0.0.0.0:a/b.git", "ssh://git@[::]/a/b.git", "git@127.1:a/b.git",
		"git@2130706433:a/b.git", "git@0x7f000001:a/b.git", "git@0:a/b.git", "https://0177.0.0.1/a/b.git",
		"a@b@127.0.0.1:x/y.git", "https://user@github.com/a/b", "https://github.com/a/b?x=1#y", "gitlab.com/g/-/tree/main/x",
		"https://example.com/caf%C3%A9/repo.git", "https://EXAMPLE.com./x/y.git", "example.com:8443/x/y.git//f@v2",
	}
	for _, v := range canonicalVectors(t) {
		out = append(out, v.In, v.Out)
	}
	return out
}

// covers the review of 2026-12-07, finding 1 (b) — the invariant over the
// shared vectors and the review's spellings.
func TestParseReadsBack(t *testing.T) {
	t.Parallel()
	for _, s := range parseSeeds(t) {
		readsBack(t, s)
	}
}

// FuzzParseReadsBack is the invariant under the fuzzer (go test -fuzz
// FuzzParseReadsBack ./internal/gitsrc/): whatever text Parse takes, it
// hands out only addresses every reader reads as the same host.
func FuzzParseReadsBack(f *testing.F) {
	for _, s := range parseSeeds(f) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		readsBack(t, text)
	})
}
