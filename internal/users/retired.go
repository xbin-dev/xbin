package users

// retired.go — the ids of deleted accounts (D254; plans/homes/
// encrypted-homes.md §4.2 and §9, open decision 5).
//
// A user id is a login name, and nothing keeps one from being given
// again: an admin deletes alice and makes another alice. What is keyed by
// the id alone would pass from the first person to the second, which is
// why partitions and encrypted homes are keyed by the id AND the record's
// uid (uid.go). This file is the other half: the store remembers every id
// it deleted, in users.json itself — so the memory is written by the very
// write that deletes the account, is masked and backed up as the accounts
// are, and survives restarts and restores — and can refuse to give such
// an id to a new account.
//
// What is live today, and what is not. RECORDING is live: every Delete of
// an account that existed writes its tombstone. REFUSING is built and
// switched off (RefuseRetiredIDs): nothing in xbind switches it on, so
// every way of making an account works as it did. It waits for a decision
// because refusing breaks flows that exist — an admin (or a provisioning
// script) who removes a person and later adds them again under their id;
// xbind's own end-to-end tests on a workspace that outlives a run
// (test/xbindtest AddUser deletes an earlier run's account and makes it
// again); and SSO, where a person whose account was deleted signs in
// again and is provisioned under the id their email gives. ProvisionSSO
// does not ask the tombstones at all, switched on or not: whether that
// person is refused, given the id as a new account, or given another id
// is the owner's to say.
//
// Compatibility. A workspace from before this has no tombstones: the ids
// it deleted are not known and can be given again. A store that never
// deletes an account is byte for byte what it was (the key is written
// only when there is a tombstone). An older xbind that rewrites
// users.json drops the key, as it drops every key it does not know — the
// tombstones are gone then, the uid's protection is not.

import (
	"errors"
	"fmt"
	"time"
)

// ErrIDRetired: the id belonged to an account that was deleted, and the
// store is refusing to give such ids again (RefuseRetiredIDs).
var ErrIDRetired = errors.New("this id belonged to a deleted account")

// RetiredID is the tombstone of a deleted account's id.
type RetiredID struct {
	// At is when the account was deleted (unix seconds) — the last one,
	// when an id was deleted more than once.
	At int64 `json:"at"`
	// UID is the deleted account's uid when it had one (uid.go): what its
	// partitions and its kept, encrypted home are named by. Not a secret.
	UID string `json:"uid,omitempty"`
}

// retireLocked writes u's tombstone. The caller persists.
func (s *Store) retireLocked(u *User) {
	if s.retired == nil {
		s.retired = map[string]RetiredID{}
	}
	s.retired[u.ID] = RetiredID{At: timeNow(), UID: u.UID}
}

// RetiredID answers id's tombstone: whether an account with this id was
// deleted (by an xbind that keeps tombstones), and when.
func (s *Store) RetiredID(id string) (RetiredID, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.retired[normalizeID(id)]
	return r, ok
}

// RetiredIDs lists every tombstone, by id.
func (s *Store) RetiredIDs() map[string]RetiredID {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]RetiredID, len(s.retired))
	for id, r := range s.retired {
		out[id] = r
	}
	return out
}

// RefuseRetiredIDs switches the refusal on or off: with it on, no account
// is CREATED under an id that has a tombstone — Upsert of a new id and
// UpsertInvited answer ErrIDRetired with the reason. Existing accounts are
// never judged by it (an account that is there is there, tombstone or
// not), and ProvisionSSO does not ask it (see the file comment). It is a
// decision of the xbind that runs, not workspace state: not persisted.
// Nothing calls it yet.
func (s *Store) RefuseRetiredIDs(on bool) {
	s.mu.Lock()
	s.refuseRetired = on
	s.mu.Unlock()
}

// retiredLocked is the refusal of a new account under id, or nil.
func (s *Store) retiredLocked(id string) error {
	if !s.refuseRetired {
		return nil
	}
	r, ok := s.retired[id]
	if !ok {
		return nil
	}
	return fmt.Errorf("user id %q is not available: %w (on %s). An account id is not given to a second account — choose another id",
		id, ErrIDRetired, time.Unix(r.At, 0).UTC().Format("2006-01-02"))
}
