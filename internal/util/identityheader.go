package util

import (
	"net/http"
	"strings"
)

// StripIdentity takes every X-XBin-* header out of h, which came from
// outside: what a backend reads there is xbind's word about who calls.
//
// However it is spelled. A program behind CGI's names (Python's WSGI, PHP,
// Rack) sees X-XBin-User and X_XBin_User as one variable, HTTP_X_XBIN_USER,
// and some servers make an underscore of every other mark, too. So a mark is
// a dash here, whichever it is.
func StripIdentity(h http.Header) {
	for k := range h {
		if IdentityHeader(k) {
			delete(h, k)
		}
	}
}

// IdentityHeader: name is one of xbind's own (StripIdentity).
func IdentityHeader(name string) bool {
	const own = "x-xbin-"
	if len(name) < len(own) {
		return false
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, name[:len(own)]) == own
}
