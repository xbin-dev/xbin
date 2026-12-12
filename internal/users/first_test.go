package users

import (
	"errors"
	"sync"
	"testing"
)

// CreateFirst makes the first account and nothing after it: an account
// that exists — whatever its id — is left as it is.
func TestCreateFirst(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.CreateFirst(User{ID: "admin", Role: RoleAdmin}, "first-password")
	if err != nil || u.ID != "admin" || u.Created == 0 {
		t.Fatalf("the first account: %+v, %v", u, err)
	}
	if _, err := s.CreateFirst(User{ID: "admin", Role: RoleAdmin}, "another-password"); !errors.Is(err, ErrNotFirst) {
		t.Fatalf("a second, same id: %v", err)
	}
	if _, err := s.CreateFirst(User{ID: "bob", Role: RoleAdmin}, "another-password"); !errors.Is(err, ErrNotFirst) {
		t.Fatalf("a second, another id: %v", err)
	}
	if _, ok := s.Verify("admin", "first-password"); !ok {
		t.Fatal("the first account's password was replaced")
	}
	if s.Count() != 1 {
		t.Fatalf("%d accounts", s.Count())
	}

	// an invited account is an account
	s2, _ := Open(t.TempDir())
	if _, err := s2.UpsertInvited(User{ID: "carol", Role: RoleUser}); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.CreateFirst(User{ID: "admin", Role: RoleAdmin}, "first-password"); !errors.Is(err, ErrNotFirst) {
		t.Fatalf("after an invited account: %v", err)
	}
}

// Of many at once exactly one is first, and what a person upserts at the
// same moment is never written over.
func TestCreateFirstRace(t *testing.T) {
	for i := 0; i < 20; i++ {
		s, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		for j := 0; j < 8; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				if j == 0 { // a person's own "admin", with their password
					_, _ = s.Upsert(User{ID: "admin", Name: "a person", Role: RoleAdmin}, "a-persons-password")
					return
				}
				if _, err := s.CreateFirst(User{ID: "admin", Name: "demo", Role: RoleAdmin}, "the-demos-password"); err == nil {
					mu.Lock()
					won++
					mu.Unlock()
				}
			}(j)
		}
		wg.Wait()
		u, _ := s.Get("admin")
		_, person := s.Verify("admin", "a-persons-password")
		switch {
		case won > 1:
			t.Fatalf("%d calls were first", won)
		case won == 0 && (u.Name != "a person" || !person):
			t.Fatalf("nobody was first, and the person's account is not theirs: %+v", u)
		case won == 1 && u.Name == "demo" && person:
			t.Fatal("the demo's account opens with the person's password")
		}
		// won == 1 and the person's Upsert came after: an ordinary update of
		// an existing account, as Upsert is — the name and password are theirs
	}
}
