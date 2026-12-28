package users

// account.go — the account an id names. An id can be given again after its
// account was deleted, so what xbind keeps for a person is kept with the
// account's stamp (User.Created) and asked for by both. Who asks takes these
// two: a person can be deleted at any moment, also between two steps of the
// same thing, and Get answers nil then.

// Since is when account id was created; ok=false when there is none. A nil
// store has no accounts.
func (s *Store) Since(id string) (created int64, ok bool) {
	if s == nil {
		return 0, false
	}
	u, ok := s.Get(id)
	if !ok {
		return 0, false
	}
	return u.Created, true
}

// ActiveSince is Since for an account that may act: a disabled one is none.
func (s *Store) ActiveSince(id string) (created int64, ok bool) {
	if s == nil {
		return 0, false
	}
	u, ok := s.Get(id)
	if !ok || u.Disabled {
		return 0, false
	}
	return u.Created, true
}
