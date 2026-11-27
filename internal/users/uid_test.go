package users

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers PD-43 — a person's uid: none until their first partition (a new
// account's users.json is today's), then minted, persisted and stable;
// kept by an API update that doesn't carry it (or carries another), never
// on the wire; adopted instead of re-minted when an older xbind's rewrite
// dropped it; and gone with the record, so a recreated id starts over.
func TestUID(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if _, err := s.Upsert(User{ID: "alice", Role: RoleUser, UID: "0123456789abcdef0123456789abcdef"}, "password1"); err != nil {
		t.Fatal(err)
	}
	raw := func() string {
		b, err := os.ReadFile(filepath.Join(dir, "users.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if u, _ := s.Get("alice"); u.UID != "" || strings.Contains(raw(), `"uid"`) {
		t.Fatalf("a new account has a uid before any partition: %q\n%s", u.UID, raw())
	}
	uid, err := s.EnsureUID("alice", "")
	if err != nil || !UIDOK(uid) {
		t.Fatalf("EnsureUID = %q, %v", uid, err)
	}
	if again, _ := s.EnsureUID("Alice", "ffffffffffffffffffffffffffffffff"); again != uid {
		t.Errorf("a second EnsureUID changed the uid: %q → %q", uid, again)
	}
	s2, _ := Open(dir)
	if u, _ := s2.Get("alice"); u.UID != uid {
		t.Errorf("the uid didn't persist: %q, want %q", u.UID, uid)
	}
	if _, err := s2.Upsert(User{ID: "alice", Name: "Alice", Role: RoleUser, UID: "ffffffffffffffffffffffffffffffff"}, ""); err != nil {
		t.Fatal(err)
	}
	if u, _ := s2.Get("alice"); u.UID != uid {
		t.Errorf("an API update replaced the uid: %q, want %q", u.UID, uid)
	}
	for _, u := range s2.List() {
		if u.UID != "" {
			t.Errorf("GET /users lists %s's uid", u.ID)
		}
	}
	if b, _ := json.Marshal(func() User { u, _ := s2.Get("alice"); return u.Public() }()); strings.Contains(string(b), "uid") {
		t.Errorf("Public() carries the uid: %s", b)
	}

	// An older xbind rewrote the store and dropped the field: the caller
	// passes the uid its partition records carry, and it is adopted.
	var doc map[string]any
	_ = json.Unmarshal([]byte(raw()), &doc)
	for _, u := range doc["users"].([]any) {
		delete(u.(map[string]any), "uid")
	}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, "users.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s3, _ := Open(dir)
	if got, _ := s3.EnsureUID("alice", uid); got != uid {
		t.Errorf("the dropped uid wasn't adopted: %q, want %q", got, uid)
	}
	if got, _ := s3.EnsureUID("nobody", ""); got != "" {
		t.Errorf("EnsureUID minted for a missing user: %q", got)
	}

	// Deleted and recreated: a new incarnation, a new uid.
	if _, err := s3.Delete("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s3.Upsert(User{ID: "alice", Role: RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if u, _ := s3.Get("alice"); u.UID != "" {
		t.Errorf("a recreated alice inherited uid %q", u.UID)
	}
	if got, _ := s3.EnsureUID("alice", "not-a-uid"); got == uid || !UIDOK(got) {
		t.Errorf("the recreated alice's uid = %q (the old one was %q)", got, uid)
	}

	// An invited account starts without one too, whatever the caller's
	// record (a decoded User) carried.
	if _, err := s3.UpsertInvited(User{ID: "bob", Role: RoleUser, UID: uid, Devices: []Device{{ID: "d1"}}}); err != nil {
		t.Fatal(err)
	}
	if u, _ := s3.Get("bob"); u.UID != "" || len(u.Devices) != 0 {
		t.Errorf("an invited bob got the caller's uid %q or devices %v", u.UID, u.Devices)
	}
}

// Every uid is given through EnsureUID, and EnsureUID asks its guard first
// (D254: the uid is also the instance an encrypted home is keyed by — a
// record that lost its uid while its home is on disk is given no new one).
// A refusal leaves the record without a uid, persisted as it was; the
// guard is told the uid that would be given — the adopted one, or the one
// just minted — and is not asked for a record that has a uid already.
func TestEnsureUIDAsksItsGuard(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	for _, id := range []string{"alice", "bob"} {
		if _, err := s.Upsert(User{ID: id, Role: RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := os.ReadFile(filepath.Join(dir, "users.json"))
	type ask struct{ id, uid string }
	var asked []ask
	refuse := errors.New("a home of this account is under another uid")
	s.SetUIDGuard(func(id, uid string) error {
		asked = append(asked, ask{id, uid})
		if id == "alice" {
			return refuse
		}
		return nil
	})
	const adopt = "0123456789abcdef0123456789abcdef"
	if uid, err := s.EnsureUID("alice", adopt); !errors.Is(err, refuse) || uid != "" {
		t.Fatalf("a refused uid: %q %v", uid, err)
	}
	if len(asked) != 1 || asked[0] != (ask{"alice", adopt}) {
		t.Fatalf("the guard was asked %v — want the adopted uid", asked)
	}
	if u, _ := s.Get("alice"); u.UID != "" {
		t.Fatalf("a refused record got the uid %q", u.UID)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "users.json")); string(after) != string(before) {
		t.Fatalf("a refusal rewrote users.json:\n%s", after)
	}
	uid, err := s.EnsureUID("bob", "")
	if err != nil || !UIDOK(uid) || len(asked) != 2 || asked[1] != (ask{"bob", uid}) {
		t.Fatalf("a minted uid: %q %v, the guard asked %v", uid, err, asked)
	}
	if again, err := s.EnsureUID("bob", ""); err != nil || again != uid || len(asked) != 2 {
		t.Fatalf("a record with a uid: %q %v — the guard asked again: %v", again, err, asked)
	}
	s.SetUIDGuard(nil)
	if uid, err := s.EnsureUID("alice", ""); err != nil || !UIDOK(uid) {
		t.Fatalf("with no guard: %q %v", uid, err)
	}
}

// With no guard installed, a workspace that keeps encrypted homes gives no
// uid at all (the review's F3: a uid given before boot installed the guard
// was given unchecked); one that keeps none gives it as ever.
func TestEnsureUIDWithoutAGuard(t *testing.T) {
	ws := t.TempDir()
	s, _ := Open(filepath.Join(ws, "data"))
	for _, id := range []string{"alice", "bob", "carol"} {
		if _, err := s.Upsert(User{ID: id, Role: RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	if uid, err := s.EnsureUID("alice", ""); err != nil || !UIDOK(uid) {
		t.Fatalf("no encrypted homes, no guard: %q %v", uid, err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "homes", ".enc"), 0o700); err != nil {
		t.Fatal(err)
	}
	if uid, err := s.EnsureUID("bob", ""); !errors.Is(err, ErrNoUIDGuard) || uid != "" {
		t.Fatalf("homes/.enc there, no guard: %q %v", uid, err)
	}
	if err := os.Remove(filepath.Join(ws, "homes", ".enc")); err != nil {
		t.Fatal(err)
	}
	mustRecord := filepath.Join(ws, "data", "homestore", "homes.json")
	if err := os.MkdirAll(filepath.Dir(mustRecord), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mustRecord, []byte(`{"v":1,"homes":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureUID("bob", ""); !errors.Is(err, ErrNoUIDGuard) {
		t.Fatalf("xbind's record of encrypted homes there, no guard: %v", err)
	}
	if u, _ := s.Get("bob"); u.UID != "" {
		t.Fatalf("bob was given %q", u.UID)
	}
	s.SetUIDGuard(func(string, string) error { return nil })
	if !s.HasUIDGuard() {
		t.Fatal("HasUIDGuard")
	}
	if uid, err := s.EnsureUID("bob", ""); err != nil || !UIDOK(uid) {
		t.Fatalf("with a guard: %q %v", uid, err)
	}
}
