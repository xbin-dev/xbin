package broker

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// Review H1/H2 through POST /users: a new account named root (the owner
// token's prefs sentinel) or one whose storage name is an existing
// account's (a pair ground over [a-z0-9] suffixes, 41 s) is refused.
func TestNewAccountIDs(t *testing.T) {
	const victim, ground = "customersupportleadannabelle", "customersupportleadannabx3dnqeag"
	if util.CompKey(victim) != util.CompKey(ground) {
		t.Fatal("premise")
	}
	b, _ := keysFixture(t)
	admin := auth.Principal{Owner: true}
	if w := call(t, b.apiUsersCreate, admin, "POST", "/users", `{"id":"`+victim+`","password":"password-1234"}`, nil); w.Code != 200 {
		t.Fatalf("the victim's account: %d %s", w.Code, w.Body.String())
	}
	for _, id := range []string{"root", ground} {
		if w := call(t, b.apiUsersCreate, admin, "POST", "/users", `{"id":"`+id+`","password":"password-1234"}`, nil); w.Code != 400 {
			t.Errorf("a new account %s: %d %s", id, w.Code, w.Body.String())
		}
	}
}
