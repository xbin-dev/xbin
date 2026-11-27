package users

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func usersJSON(t *testing.T, dir string) (raw string, doc map[string]json.RawMessage) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "users.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return string(b), doc
}

// A deleted account's id is remembered: in users.json, by the write that
// deletes the account, across restarts — and only then: a store that
// deleted nobody is what it was, and one from before tombstones loads as
// it is, with none.
func TestRetiredIDsAreRecorded(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alice", "bob"} {
		if _, err := s.Upsert(User{ID: id, Role: RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	// nobody deleted: no key (the file is what it was before tombstones)
	if raw, doc := usersJSON(t, dir); doc["retiredIds"] != nil || strings.Contains(raw, "retired") {
		t.Fatalf("a store that deleted nobody holds tombstones:\n%s", raw)
	}
	if _, ok := s.RetiredID("alice"); ok || len(s.RetiredIDs()) != 0 {
		t.Fatal("a tombstone for an account that is there")
	}
	// an id that never was: deleting it leaves no tombstone
	if _, err := s.Delete("nobody"); err != nil {
		t.Fatal(err)
	}
	if _, doc := usersJSON(t, dir); doc["retiredIds"] != nil {
		t.Fatal("a tombstone for an id that never had an account")
	}

	uid, err := s.EnsureUID("alice", "")
	if err != nil {
		t.Fatal(err)
	}
	old := timeNow
	timeNow = func() int64 { return 1_800_000_000 }
	defer func() { timeNow = old }()
	if _, err := s.Delete(" Alice "); err != nil { // (ids are folded as everywhere)
		t.Fatal(err)
	}
	// the tombstone is in the file the deletion wrote: one write, both or neither
	raw, doc := usersJSON(t, dir)
	var onDisk map[string]RetiredID
	if err := json.Unmarshal(doc["retiredIds"], &onDisk); err != nil || len(onDisk) != 1 {
		t.Fatalf("the tombstones on disk: %v\n%s", err, raw)
	}
	if got := onDisk["alice"]; got.At != 1_800_000_000 || len(got.UIDs) != 1 || got.UIDs[0] != uid {
		t.Fatalf("alice's tombstone: %+v (her uid was %s)", got, uid)
	}
	if strings.Contains(string(doc["users"]), `"alice"`) {
		t.Fatalf("the deleted account is still in the file:\n%s", raw)
	}
	// across a restart
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := s2.RetiredID("alice"); !ok || r.At != 1_800_000_000 || len(r.UIDs) != 1 || r.UIDs[0] != uid || !s2.WasRetired("alice", uid) || !s2.WasRetired(" Alice ", uid) {
		t.Fatalf("after a restart: %+v %v", r, ok)
	}
	if _, ok := s2.RetiredID("bob"); ok {
		t.Fatal("bob was never deleted")
	}
	// … and across every later write of the store
	if _, err := s2.Upsert(User{ID: "carol", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if err := s2.SetTokenLoginDisabled(false); err != nil {
		t.Fatal(err)
	}
	s3, _ := Open(dir)
	if got := s3.RetiredIDs(); len(got) != 1 || len(got["alice"].UIDs) != 1 || got["alice"].UIDs[0] != uid {
		t.Fatalf("after later writes: %v", got)
	}
	// the list is a copy
	s3.RetiredIDs()["mallory"] = RetiredID{At: 1}
	if _, ok := s3.RetiredID("mallory"); ok {
		t.Fatal("the listing handed out the store's own map")
	}

	// a store written before tombstones: loads, none, and nothing is refused
	legacy := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacy, "users.json"),
		[]byte(`{"users":[{"id":"dave","name":"dave","role":"user","tiles":{},"passHash":"x","created":1}],"tokenLoginDisabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ls, err := Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	ls.RefuseRetiredIDs(true)
	if len(ls.RetiredIDs()) != 0 {
		t.Fatal("tombstones out of nowhere")
	}
	if _, err := ls.Upsert(User{ID: "erin", Role: RoleUser}, "password1"); err != nil {
		t.Fatalf("a new account on a store from before tombstones: %v", err)
	}
	if _, ok := ls.Get("dave"); !ok {
		t.Fatal("the existing account")
	}
}

// Today nothing refuses: an id that was deleted is given again by every
// way of making an account, exactly as before (the refusal is switched
// off until it is decided — retired.go).
func TestRetiredIDsAreNotRefusedByDefault(t *testing.T) {
	s, _ := Open(t.TempDir())
	for _, make := range []func() error{
		func() error { _, err := s.Upsert(User{ID: "alice", Role: RoleUser}, "password1"); return err },
		func() error { _, err := s.UpsertInvited(User{ID: "alice", Role: RoleUser}); return err },
	} {
		if _, err := s.Upsert(User{ID: "alice", Role: RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Delete("alice"); err != nil {
			t.Fatal(err)
		}
		if err := make(); err != nil {
			t.Fatalf("a deleted id made again, with the refusal off: %v", err)
		}
		if _, err := s.Delete("alice"); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := s.RetiredID("alice"); !ok {
		t.Fatal("the tombstone is recorded all the same")
	}
}

// Switched on: no account is CREATED under a deleted account's id — by a
// password, or by an invite or SSO pre-provisioning — and the refusal
// says why. An account that exists is never judged by it.
func TestRetiredIDsRefused(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	s.RefuseRetiredIDs(true)
	for _, id := range []string{"alice", "bob"} {
		if _, err := s.Upsert(User{ID: id, Role: RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	old := timeNow
	timeNow = func() int64 { return 1_800_000_000 } // 2027-01-15
	defer func() { timeNow = old }()
	if _, err := s.Delete("alice"); err != nil {
		t.Fatal(err)
	}
	before, _ := usersJSON(t, dir)
	for name, make := range map[string]func(id string) error{
		"Upsert (a password)": func(id string) error { _, err := s.Upsert(User{ID: id, Role: RoleUser}, "password1"); return err },
		"UpsertInvited (an invite, SSO pre-provisioning)": func(id string) error {
			_, err := s.UpsertInvited(User{ID: id, Role: RoleUser, Email: "a@corp.com"})
			return err
		},
	} {
		for _, id := range []string{"alice", " ALICE "} {
			err := make(id)
			if !errors.Is(err, ErrIDRetired) {
				t.Fatalf("%s of %q: %v, want ErrIDRetired", name, id, err)
			}
			for _, want := range []string{`"alice"`, "this id belonged to a deleted account", "2027-01-15", "choose another id"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s: the refusal %q does not say %q", name, err, want)
				}
			}
		}
	}
	if _, ok := s.Get("alice"); ok {
		t.Fatal("an account was made under the deleted id")
	}
	if now, _ := usersJSON(t, dir); now != before {
		t.Fatalf("a refused creation wrote the store:\n%s\nwas:\n%s", now, before)
	}
	// other ids, and accounts that are there: as ever
	if _, err := s.Upsert(User{ID: "alice2", Role: RoleUser}, "password1"); err != nil {
		t.Fatalf("another id: %v", err)
	}
	if _, err := s.Upsert(User{ID: "bob", Name: "Bob B", Role: RoleUser}, ""); err != nil {
		t.Fatalf("an update of an account that exists: %v", err)
	}
	// an account that is there AND has a tombstone (a restored users.json,
	// or one made while the refusal was off): it is an account, not judged
	s.RefuseRetiredIDs(false)
	if _, err := s.Upsert(User{ID: "alice", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	s.RefuseRetiredIDs(true)
	if _, err := s.Upsert(User{ID: "alice", Name: "Alice the second", Role: RoleAdmin}, ""); err != nil {
		t.Fatalf("an update of an existing account whose id has a tombstone: %v", err)
	}
	if _, err := s.EnsureUID("alice", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Verify("alice", "password1"); !ok {
		t.Fatal("an existing account whose id has a tombstone cannot sign in")
	}
	// the switch is the running xbind's, not the workspace's: not persisted
	if raw, _ := usersJSON(t, dir); strings.Contains(raw, "refuse") {
		t.Fatalf("the switch was written into the store:\n%s", raw)
	}
}

// SSO provisioning is LEFT AS IT WAS, with the refusal on or off: a person
// whose account was deleted and who signs in again is provisioned under
// the id their email gives, as a new account with no uid. Whether that
// should be refused or given another id is an open decision (plans/homes/
// encrypted-homes.md §9) — this test holds the path still until then.
func TestRetiredIDsAndSSOProvisioning(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := ssoStore(t)
		s.RefuseRetiredIDs(on)
		if err := s.SetSSO(&SSOConfig{Kind: "oidc", Issuer: "https://idp.corp.com", ClientID: "cid",
			AllowedDomains: []string{"corp.com"}}); err != nil {
			t.Fatal(err)
		}
		u, err := s.ProvisionSSO("jane@corp.com", "Jane")
		if err != nil || u.ID != "jane" {
			t.Fatalf("provision: %+v %v", u, err)
		}
		uid, _ := s.EnsureUID("jane", "")
		if _, err := s.Delete("jane"); err != nil {
			t.Fatal(err)
		}
		again, err := s.ProvisionSSO("jane@corp.com", "Jane")
		if err != nil || again.ID != "jane" {
			t.Fatalf("refusal %v: the same person signing in again: %+v %v — this path is not to change before it is decided", on, again, err)
		}
		if got, _ := s.Get("jane"); got.UID != "" {
			t.Fatalf("the new account inherited the deleted one's uid %q", got.UID)
		}
		if r, ok := s.RetiredID("jane"); !ok || len(r.UIDs) != 1 || r.UIDs[0] != uid {
			t.Fatalf("the first account's tombstone: %+v %v", r, ok)
		}
	}
}

// A tombstone keeps EVERY uid an id has had: an id can be deleted more
// than once, and each deleted account's kept home (homes/.enc/<id>.<uid>)
// has to stay explained — the first one's as well as the last's.
func TestRetiredIDsKeepEveryUID(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	var uids []string
	for i := 0; i < 3; i++ {
		if _, err := s.UpsertInvited(User{ID: "alice", Role: RoleUser}); err != nil {
			t.Fatal(err)
		}
		if i != 1 { // (the second alice never gets a uid: she adds none)
			uid, err := s.EnsureUID("alice", "")
			if err != nil {
				t.Fatal(err)
			}
			uids = append(uids, uid)
		}
		if s.WasRetired("alice", "") {
			t.Fatal("an account without a uid is \"retired\" by the empty one")
		}
		if _, err := s.Delete("alice"); err != nil {
			t.Fatal(err)
		}
	}
	for _, st := range []*Store{s, func() *Store { again, _ := Open(dir); return again }()} {
		r, _ := st.RetiredID("alice")
		if len(r.UIDs) != 2 || r.UIDs[0] != uids[0] || r.UIDs[1] != uids[1] {
			t.Fatalf("the tombstone's uids: %v, want every one in order %v", r.UIDs, uids)
		}
		for _, uid := range uids {
			if !st.WasRetired("alice", uid) {
				t.Fatalf("the deleted account %s of alice is not explained any more", uid)
			}
		}
		if st.WasRetired("alice", strings.Repeat("0", 32)) || st.WasRetired("bob", uids[0]) {
			t.Fatal("a uid no deleted account of the id had is \"retired\"")
		}
	}
	// the listing is a copy all the way down
	got := s.RetiredIDs()["alice"]
	got.UIDs[0] = "changed"
	if !s.WasRetired("alice", uids[0]) {
		t.Fatal("the listing handed out the store's own list of uids")
	}
}
