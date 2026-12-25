package util

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// tileapi.go — which path of a tile's OWN API a reference names: the rule a
// card's `call` follows in the app and in the browser (native/spec/tree.md
// §14; XbinCore TileResources.swift, web/xb/tile-resource.js apiPath), here
// for what xbind itself calls for a person (a button on a tile's
// notification, D423). The same inputs give the same answers as those two
// (tileapi_test.go holds their vectors).

// pathSafe are the bytes a path segment keeps raw; a query keeps / and ? too.
func pathSafe(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("-._~!$&'()*+,;=:@", b) >= 0
}

func ctlByte(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0
}

// canonicalPart is a component as a server sees it: escapes kept, anything
// that may not appear raw percent-encoded.
func canonicalPart(s string, query bool) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if pathSafe(c) || c == '%' || query && (c == '/' || c == '?') {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

func decodePart(s string) (string, bool) {
	d, err := url.PathUnescape(s)
	return d, err == nil && utf8.ValidString(d)
}

// TileAPIPath is the server path of ref in tile's own API, canonical and
// percent-encoded with its query: "archive?id=3", "/archive" and
// "/api/<tile>/archive" are all under /api/<tile>/. ok is false for anything
// else: another tile's API, one nested under tile (known: the workspace's
// tile paths), a deployment's qualifier (/api/<tile>+<name>/…), xbind's own
// API (/api/xbin/…, for a tile at such a path too), a dot segment or a
// separator however encoded, a scheme or a host. A `frame` parameter is
// dropped (a tile never names a credential), as is a fragment.
func TileAPIPath(ref, tile string, known []string) (path string, ok bool) {
	tileSegs := strings.Split(tile, "/")
	for _, s := range tileSegs {
		if s == "" || s == "." || s == ".." {
			return "", false
		}
	}
	if tileSegs[0] == "xbin" {
		return "", false
	}
	s := strings.TrimFunc(ref, func(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) })
	if s == "" || ctlByte(s) || strings.Contains(s, `\`) || strings.HasPrefix(s, "//") {
		return "", false
	}
	if i := strings.IndexAny(s, ":/?#"); i >= 0 && s[i] == ':' {
		return "", false // a scheme
	}
	rest, _, _ := strings.Cut(s, "#")
	rest, query, hasQuery := strings.Cut(rest, "?")

	raw := []string{"api"}
	for _, t := range tileSegs {
		raw = append(raw, url.PathEscape(t))
	}
	if after, abs := strings.CutPrefix(rest, "/"); abs {
		segs := strings.Split(after, "/")
		if head, good := decodePart(segs[0]); good && head == "api" {
			raw = segs // an absolute path: checked below to be the tile's own
		} else {
			raw = append(raw, segs...) // "/x" is under the tile's API
		}
	} else {
		for strings.HasPrefix(rest, "./") {
			rest = rest[2:]
		}
		if rest == "." {
			rest = ""
		}
		raw = append(raw, strings.Split(rest, "/")...)
	}

	// every segment decodes to a plain name; only the last may be empty
	dec := make([]string, len(raw))
	for i, seg := range raw {
		d, good := decodePart(seg)
		if !good || d == "." || d == ".." || strings.ContainsAny(d, `/\`) || ctlByte(d) || d == "" && i != len(raw)-1 {
			return "", false
		}
		dec[i] = d
	}
	if len(dec) < 1+len(tileSegs) || dec[0] != "api" {
		return "", false
	}
	for i, t := range tileSegs {
		if dec[1+i] != t {
			return "", false
		}
	}
	// …and no tile under it claims the rest
	after := strings.Join(dec[1+len(tileSegs):], "/") + "/"
	for _, k := range known {
		if sub, under := strings.CutPrefix(k, tile+"/"); under && sub != "" && strings.HasPrefix(after, sub+"/") {
			return "", false
		}
	}

	for i, seg := range raw {
		raw[i] = canonicalPart(seg, false)
	}
	path = "/" + strings.Join(raw, "/")
	if hasQuery {
		var keep []string
		for p := range strings.SplitSeq(query, "&") {
			key, _, _ := strings.Cut(p, "=")
			if d, good := decodePart(strings.ReplaceAll(key, "+", " ")); good {
				key = d
			}
			if p != "" && key != "frame" {
				keep = append(keep, canonicalPart(p, true))
			}
		}
		if len(keep) > 0 {
			path += "?" + strings.Join(keep, "&")
		}
	}
	return path, true
}
