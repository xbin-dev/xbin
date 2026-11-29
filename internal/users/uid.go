package users

// uid.go — a person's incarnation, for partitioned tiles (plans/partitions/03
// §E; PD-43). A user id is reusable: an admin can delete alice and create
// another alice. A partition's data is keyed by a hash of the id and the
// record's uid (util.PartitionKey), so the second alice never reaches the
// first's partitions.
//
// The uid is store-owned: never taken from an API body (Upsert keeps the
// record's), never on the wire (Public drops it). It is minted lazily, at a
// person's first partition — or at the birth of their encrypted home, which
// is keyed by it too (D254) — so a workspace that uses neither keeps
// today's users.json byte for byte (plans/partitions/10 §A.1). Deleting the
// user deletes it with the record (its tombstone keeps it: retired.go). An
// xbind older than v0.3.66 that rewrites the store drops the field; the
// partition records carry the uid, and the caller that knows them passes it
// here to be adopted instead of minted anew. Every uid is given through
// EnsureUID, which asks its guard first (SetUIDGuard).

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// UIDOK reports a uid EnsureUID can store: 32 lower hex digits (128 bits).
func UIDOK(uid string) bool {
	if len(uid) != 32 {
		return false
	}
	for i := 0; i < len(uid); i++ {
		if c := uid[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// EnsureUID answers id's uid, giving the record one when it has none:
// adopt when that is a uid (the partition records' of this person, which the
// caller judged theirs — PD-43's re-adoption), a fresh random one
// otherwise. The record is persisted before the uid is answered, so a uid
// is never handed out that a restart would forget.
//
// It is THE way a record gets a uid — the partitions' first use, their
// re-adoption at boot, a person's first terminal (D254) all come here —
// and before it gives one it asks the guard (SetUIDGuard) whether it may:
// the uid is also the instance an encrypted home is keyed by, and a record
// that LOST its uid while a home of it is still on disk must not be given
// another, which would be a second, empty identity beside the real one.
// A refusal is the guard's error, and the record is left without a uid.
func (s *Store) EnsureUID(id, adopt string) (string, error) {
	// one at a time: a second caller for the same record waits and finds
	// the first one's uid — its guard is never asked with a volume the
	// first one's uid has made meanwhile, which it would take for a lost one
	s.uidMu.Lock()
	defer s.uidMu.Unlock()
	s.mu.RLock()
	u := s.byID[normalizeID(id)]
	guard := s.uidGuard
	s.mu.RUnlock()
	if u == nil {
		return "", fmt.Errorf("no such user %q", id)
	}
	if u.UID != "" {
		return u.UID, nil
	}
	if guard == nil && s.keepsEncryptedHomes() {
		// a workspace that keeps encrypted homes, and nothing installed yet
		// that could tell a home of this account's under a lost uid: no uid
		// is given rather than one past it (xbind's own fault — boot installs
		// the guard before anything can give one)
		return "", fmt.Errorf("%s is given no uid: %w", u.ID, ErrNoUIDGuard)
	}
	uid := adopt
	if !UIDOK(uid) {
		if uid != "" {
			slog.Warn("users: not adopting a malformed uid; minting one", "user", u.ID)
		}
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		uid = hex.EncodeToString(b)
	}
	// asked outside the lock: the guard looks at the disk, and at this
	// store's tombstones (WasRetired)
	if guard != nil {
		if err := guard(u.ID, uid); err != nil {
			return "", fmt.Errorf("%s is given no uid: %w", u.ID, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if u = s.byID[normalizeID(id)]; u == nil {
		return "", fmt.Errorf("no such user %q", id)
	}
	if u.UID != "" { // given one meanwhile
		return u.UID, nil
	}
	nu := *u
	nu.UID = uid
	s.byID[nu.ID] = &nu
	if err := s.persistLocked(); err != nil {
		s.byID[nu.ID] = u
		return "", err
	}
	return uid, nil
}

// ErrNoUIDGuard: a uid would be given in a workspace that keeps encrypted
// homes (homes/.enc, or xbind's record of them in data/homestore) before
// the guard that checks it is installed — refused, never given unchecked.
var ErrNoUIDGuard = errors.New("this workspace keeps encrypted homes and the check that no uid is given past an account's own home is not installed (xbind's own fault)")

// keepsEncryptedHomes reports a workspace whose homes/.enc, or xbind's
// record of the encrypted homes, is there (anything at either name): the
// data directory's own workspace — Open's dataDir is <workspace>/data.
func (s *Store) keepsEncryptedHomes() bool {
	if s.dataDir == "" {
		return false
	}
	for _, p := range []string{
		filepath.Join(filepath.Dir(s.dataDir), "homes", ".enc"),
		filepath.Join(s.dataDir, "homestore", "homes.json"),
	} {
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	return false
}

// HasUIDGuard reports whether a guard is installed (SetUIDGuard).
func (s *Store) HasUIDGuard() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.uidGuard != nil
}

// SetUIDGuard installs what EnsureUID asks before it gives a record a uid:
// guard(id, uid) answers why the account id may not be given uid, or nil.
// Boot wires the encrypted homes' (homestore.Store.Detached): a volume of
// the id under another instance that no tombstone explains is the
// account's own home under the uid its record lost, and no new one is
// given while it is there. nil: every uid is given.
func (s *Store) SetUIDGuard(guard func(id, uid string) error) {
	s.mu.Lock()
	s.uidGuard = guard
	s.mu.Unlock()
}
