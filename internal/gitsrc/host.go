package gitsrc

// host.go — the one reader of the host an address names (D295; the review
// of 2026-12-07). Every rule that judges where an address goes — the host
// rule of a run (net.go), the older routes' (POST /git/import, GET
// /git/remote-info), the sign-in a run gets (Dialed), what xbind's own
// requests dial — reads the host with ReadHost, and nothing else does. It
// reads strictly: an address it can't read whole and unambiguously — one
// url.Parse refuses (a stray "%"), more than one "@" before the host, an
// encoded or non-ASCII host, a host that ends in a number but isn't an
// IPv4 address written in full — is refused, never dialed, because what
// git, curl, ssh and libc then make of it is not what was judged:
//
//   - libc's resolver reads 127.1, 2130706433, 0x7f000001, 0177.0.0.1 and
//     0 as 127.0.0.1 or 0.0.0.0, and Go's (xbind is built without cgo)
//     finds no address for them at all. The URL standard says the same:
//     a host whose last label is a number is an IPv4 address, and it is
//     only one when written in full.
//   - ssh takes the user from before the LAST "@" of user@host (so
//     a@b@127.0.0.1 is the host 127.0.0.1); curl and url.Parse disagree on
//     such an authority. One "@" or none.
//   - A "%" in a host is decoded by some readers and not by others.
//
// ReadHost answers for the two forms Parse hands out — a URL
// (scheme://[user@]host[:port]/path) and ssh's scp form (user@host:path) —
// and for what the older routes accept besides (a credential in an
// http(s) URL), so one function decides for all of them.

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Host is the place an address dials, as every rule reads it.
type Host struct {
	Scheme string // https, http, git or ssh (lower case)
	User   string // the name before "@" ("" for none): ssh's user, or an older route's credential's
	Name   string // lower case; an IPv6 address without its brackets; a trailing dot kept
	Port   string // as written; "" for the scheme's own
	Path   string // a URL's path (decoded), or what follows an scp address's ":"
	SCP    bool   // ssh's short form, user@host:path
}

// SSH reports whether the address is an ssh one.
func (h Host) SSH() bool { return h.Scheme == "ssh" }

// IP is the host's address when the host is one written as such.
func (h Host) IP() (netip.Addr, bool) {
	a, err := netip.ParseAddr(h.Name)
	return a, err == nil
}

// ReadHost reads the host of raw, an address as Parse makes them or as the
// older routes take them, or refuses it with a sentence (ErrAddress).
func ReadHost(raw string) (Host, error) {
	cant := func(why string) (Host, error) {
		return Host{}, addrErr("xbind can't read the host of " + strconv.Quote(clipAddr(raw)) + ": " + why)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= ' ' || raw[i] == 0x7f {
			return cant("it holds a space or a control character.")
		}
	}
	if strings.HasPrefix(raw, "-") {
		return cant("it starts with \"-\".")
	}
	var h Host
	var host string // as written: [v6], or a name
	if i := strings.Index(raw, "://"); i > 0 {
		h.Scheme = strings.ToLower(raw[:i])
		switch h.Scheme {
		case "https", "http", "git", "ssh":
		default:
			return cant("only https, http, ssh and git addresses are dialed.")
		}
		rest := raw[i+3:]
		authority := rest
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			authority = rest[:j]
		}
		if strings.Count(authority, "@") > 1 {
			return cant("it has more than one \"@\" before its host: write a user name once, and \"@\" in a password as %40.")
		}
		u, err := url.Parse(raw)
		if err != nil {
			return cant(urlWhy(err))
		}
		if u.Opaque != "" || u.Host == "" {
			return cant("it names no host after \"//\".")
		}
		host = authority
		if at := strings.LastIndexByte(host, '@'); at >= 0 {
			host = host[at+1:]
		}
		if u.User != nil {
			h.User = u.User.Username()
			if h.Scheme == "git" {
				return cant("a git:// address carries no user name.")
			}
		}
		if hp, port, ok := cutPort(host); ok {
			host, h.Port = hp, port
		} else {
			return cant("its port isn't a port number.")
		}
		h.Path = u.Path
	} else {
		// ssh's short form: user@host:path. git reads it so only while no
		// "/" comes before the ":" (with one, it is a path on this machine)
		at := strings.IndexByte(raw, '@')
		if at <= 0 {
			return cant("write it as https://host/owner/repo.git or git@host:owner/repo.git.")
		}
		rest := raw[at+1:]
		var p string
		if strings.HasPrefix(rest, "[") {
			end := strings.Index(rest, "]:")
			if end < 0 {
				return cant("write it as git@host:owner/repo.git.")
			}
			host, p = rest[:end+1], rest[end+2:]
		} else {
			c := strings.IndexByte(rest, ':')
			if c < 0 {
				return cant("write it as git@host:owner/repo.git.")
			}
			host, p = rest[:c], rest[c+1:]
		}
		if strings.Contains(host, "@") {
			return cant("it has more than one \"@\" before its path: ssh would take the host after the last one.")
		}
		if strings.ContainsRune(raw[:at], '/') || strings.ContainsRune(host, '/') {
			return cant("git reads an address with \"/\" before its \":\" as a path on this machine.")
		}
		h.Scheme, h.User, h.Path, h.SCP = "ssh", raw[:at], p, true
	}
	name, err := readHostName(host)
	if err != nil {
		return Host{}, err
	}
	h.Name = name
	return h, nil
}

// readHostName checks a host as written in an address — [v6] or a name or an
// IPv4 address — and answers it lower case, without brackets.
func readHostName(host string) (string, error) {
	if host == "" {
		return "", addrErr("The address names no host.")
	}
	if strings.HasPrefix(host, "[") {
		if !strings.HasSuffix(host, "]") {
			return "", addrErr(strconv.Quote(host) + " is not a host name or an address.")
		}
		a, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !a.Is6() || a.Zone() != "" {
			return "", addrErr(strconv.Quote(host) + " is not an IPv6 address xbind dials (no zone, as [2001:db8::1]).")
		}
		return strings.ToLower(host[1 : len(host)-1]), nil
	}
	return checkHostName(host)
}

// checkHostName checks a host name or an IPv4 address: ASCII letters,
// digits, "-", "_" and ".", no empty label but a trailing one, no label
// starting with "-", at most 253 characters; and a host that ends in a
// number (its last label all digits, or 0x and hex digits) is an IPv4
// address written in full — what netip reads and prints back the same —
// or nothing (net.go's "this server" spellings, the URL standard's rule).
func checkHostName(host string) (string, error) {
	h := strings.ToLower(host)
	bad := addrErr(strconv.Quote(clipAddr(host)) + " is not a host name git can reach.")
	trimmed := strings.TrimSuffix(h, ".")
	if trimmed == "" || len(trimmed) > 253 {
		return "", bad
	}
	labels := strings.Split(trimmed, ".")
	for _, l := range labels {
		if l == "" || l[0] == '-' {
			return "", bad
		}
		for i := 0; i < len(l); i++ {
			c := l[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				if c >= 0x80 {
					return "", addrErr(strconv.Quote(clipAddr(host)) + " is not a host name git can reach: write a name with letters other than a–z in its ASCII form (xn--…).")
				}
				return "", bad
			}
		}
	}
	if numericLabel(labels[len(labels)-1]) {
		if a, err := netip.ParseAddr(h); err != nil || !a.Is4() || a.String() != h {
			return "", addrErr(clipAddr(host) + " is not a host name or an address: write the address in full (as 127.0.0.1), or the host's name.")
		}
	}
	return h, nil
}

// numericLabel: a label the URL standard reads as a number — all decimal
// digits, or "0x" and hexadecimal digits (none counts).
func numericLabel(l string) bool {
	if rest, ok := strings.CutPrefix(l, "0x"); ok {
		for i := 0; i < len(rest); i++ {
			if c := rest[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
		return true
	}
	return digits(l)
}

// cutPort splits host[:port] (or [v6][:port]) as written in an authority.
// ok false: a port that isn't one.
func cutPort(hp string) (host, port string, ok bool) {
	if strings.HasPrefix(hp, "[") {
		end := strings.IndexByte(hp, ']')
		if end < 0 {
			return hp, "", true // checked as a host: not one
		}
		var rest string
		host, rest = hp[:end+1], hp[end+1:]
		if rest == "" {
			return host, "", true
		}
		if !strings.HasPrefix(rest, ":") {
			return "", "", false
		}
		port = rest[1:]
	} else if h, p, has := strings.Cut(hp, ":"); has {
		host, port = h, p
	} else {
		return hp, "", true
	}
	if port == "" {
		return host, "", true // "host:" is the scheme's own port, as url.Parse reads it
	}
	if n, err := strconv.Atoi(port); err != nil || !digits(port) || n < 1 || n > 65535 {
		return "", "", false
	}
	return host, port, true
}

// urlWhy is url.Parse's refusal in words.
func urlWhy(err error) string {
	var ue *url.Error
	msg := err.Error()
	if e, ok := err.(*url.Error); ok {
		ue = e
		msg = ue.Err.Error()
	}
	switch {
	case strings.Contains(msg, "invalid URL escape"):
		return "it holds a \"%\" that isn't followed by two hexadecimal digits (write a % as %25)."
	case strings.Contains(msg, "invalid port"):
		return "its port isn't a port number."
	}
	return "it isn't an address (" + msg + ")."
}

// clipAddr keeps an address quoted in a sentence short.
func clipAddr(s string) string {
	if len(s) <= 200 {
		return s
	}
	return s[:200] + "…"
}
