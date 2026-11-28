package users

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// Review H1/H2: a NEW account may not be named root (the owner token's
// prefs sentinel) nor take an existing account's storage name — the pair
// below shares one (a throwaway 16-thread search over [a-z0-9] suffixes of
// the first 24 characters, 41 s). An existing account named root keeps
// working; sets may still be named root.
func TestNewIDRefusal(t *testing.T) {
	const victim, ground = "customersupportleadannabelle", "customersupportleadannabx3dnqeag"
	if util.CompKey(victim) != util.CompKey(ground) {
		t.Fatal("premise: the pair no longer collides")
	}
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if why := s.NewIDRefusal("root"); !strings.Contains(why, "reserved") {
		t.Fatalf("root: %q", why)
	}
	if _, err := s.Upsert(User{ID: victim, Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if why := s.NewIDRefusal(ground); !strings.Contains(why, "storage name") {
		t.Fatalf("a colliding id: %q", why)
	}
	if why := s.NewIDRefusal(victim); why != "" {
		t.Fatalf("an account's own id: %q", why)
	}
	if why := s.NewIDRefusal("alice"); why != "" {
		t.Fatalf("an ordinary id: %q", why)
	}
	// existing root keeps working; a set named root is fine
	if _, err := s.Upsert(User{ID: "root", Role: RoleAdmin}, "password1"); err != nil {
		t.Fatalf("the store's own upsert of an existing-style root: %v", err)
	}
	if err := s.UpsertNetSet("root", NetSet{}); err != nil {
		t.Fatalf("a net set named root: %v", err)
	}
}

// SSO derives root from root@<an allowed domain>: the new account is root-2.
func TestProvisionSSORootIsRoot2(t *testing.T) {
	s := ssoStore(t)
	if err := s.SetSSO(&SSOConfig{Kind: "oidc", Issuer: "https://idp.corp.com", ClientID: "cid",
		AllowedDomains: []string{"corp.com"}}); err != nil {
		t.Fatal(err)
	}
	u, err := s.ProvisionSSO("root@corp.com", "")
	if err != nil || u.ID != "root-2" {
		t.Fatalf("root@corp.com became %q (%v)", u.ID, err)
	}
}
