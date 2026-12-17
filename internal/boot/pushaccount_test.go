package boot

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/users"
)

// A user the push plane is asked about who is gone (deleted since a tile's
// delete recorded them as its manager: the wipe tells them) reads as none —
// it never dereferences the missing record (xbind crashed so, 2026-12-17).
func TestPushAccountOfAMissingUser(t *testing.T) {
	if got := pushAccount(nil, false); got != (push.Account{}) {
		t.Fatalf("a missing user: %+v, want none", got)
	}
	if got := pushAccount(nil, true); got != (push.Account{}) {
		t.Fatalf("no record: %+v, want none", got)
	}
	got := pushAccount(&users.User{Disabled: true, Created: 1797500000}, true)
	if !got.Exists || !got.Disabled || got.Created != 1797500000 {
		t.Fatalf("a user: %+v", got)
	}
}
