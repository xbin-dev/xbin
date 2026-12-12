package users

import "errors"

// ErrNotFirst: CreateFirst found an account.
var ErrNotFirst = errors.New("the workspace already has accounts")

// CreateFirst makes u as the workspace's first account, or fails with
// ErrNotFirst when any account exists — an invited one counts. That is
// decided under the store's own lock, in the same step as the creation,
// so an account somebody made a moment before is never replaced: Upsert
// creates or replaces, and a caller that counted first and upserted after
// could overwrite it (a temporary demo's account: server/firstrun_demo.go,
// D304).
func (s *Store) CreateFirst(u User, password string) (*User, error) {
	return s.upsert(u, password, true)
}
