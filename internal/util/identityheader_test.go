package util

import (
	"net/http"
	"slices"
	"testing"
)

func TestStripIdentity(t *testing.T) {
	h := http.Header{}
	for _, own := range []string{"X-XBin-User", "x-xbin-from", "X_XBin_User", "X-XBin_User_Level", "X_XBIN-ROLE", "X.XBin.From", "X-XBin-"} {
		if !IdentityHeader(own) {
			t.Errorf("%s isn't taken for xbind's own", own)
		}
		h.Set(own, "forged")
	}
	h["X_xbin_partition"] = []string{"user:somebody"} // (a key that is not in Go's form)
	for _, theirs := range []string{"X-Request-Id", "X-XBinary", "X_Forwarded_For", "XXBin-User", "Accept", "X"} {
		if IdentityHeader(theirs) {
			t.Errorf("%s is taken for xbind's own", theirs)
		}
		h.Set(theirs, "kept")
	}
	StripIdentity(h)
	var left []string
	for k := range h {
		left = append(left, k)
	}
	slices.Sort(left)
	if want := []string{"Accept", "X", "X-Request-Id", "X-Xbinary", "X_forwarded_for", "Xxbin-User"}; !slices.Equal(left, want) {
		t.Errorf("left: %q, want %q", left, want)
	}
}
