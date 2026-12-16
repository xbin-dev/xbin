package inbox

// pointer.go — whether a person has found their inbox's page (D347): a
// shell from before the top bar's chip shows the alert that names
// /xbin/inbox (kind inbox-page, internal/server inboxpage.go) until its
// person opens that page or dismisses the alert; then never again. Kept in
// the person's own counters, read and written for them alone.

import (
	"encoding/json"

	bolt "go.etcd.io/bbolt"
)

// PointerDone reports whether user has found the inbox's page: opened it,
// or dismissed the alert that names it. An unreadable store answers true
// (nothing to point at).
func (s *Store) PointerDone(user string) bool {
	if s == nil || user == "" {
		return true
	}
	done := false
	err := s.viewDB(func(tx *bolt.Tx) error {
		if tx == nil {
			return nil
		}
		b := tx.Bucket(personKey(user))
		if b == nil {
			return nil
		}
		var m personMeta
		if v := b.Get(kMeta); v != nil {
			if err := json.Unmarshal(v, &m); err != nil {
				return err
			}
		}
		done = m.Pointer != 0
		return nil
	})
	return err != nil || done
}

// EndPointer records that user found the inbox's page (now): the alert
// that names it is not raised for them again. No event: nothing the
// person's clients show changes.
func (s *Store) EndPointer(user string) error {
	if s == nil {
		return ErrOff
	}
	if user == "" {
		return nil
	}
	created, ok := s.account(user)
	if !ok {
		return nil // no such person: nothing to keep
	}
	_, err := s.update(user, created, func(p *person) error {
		if p.m.Pointer == 0 {
			p.m.Pointer, p.dirty = p.now, true
		}
		return nil
	})
	return err
}
