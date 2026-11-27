package homestore

// plain.go — sessions on a PLAINTEXT home, as the migration's flip needs
// to know them (D256).
//
// A session whose home is the plaintext directory homes/<id> holds a
// plain use of it (UsePlain) from before anything of it is made or seeded
// until its sandbox is gone. The flip — the moment the volume becomes the
// home — takes the same per-id lock, and refuses while a use is out or
// while one was taken since its verify began (the generation). So no
// session can start on homes/<id> once the flip has begun, none is on it
// when the state says "encrypted", and none wrote it between the verify
// and the flip. A use taken after the flip finds the state encrypted and is
// refused — never the kept original.

import (
	"errors"
	"path/filepath"
	"sync"
)

// ErrNowEncrypted: the home a session was about to get as its plaintext
// directory was moved into its encrypted volume meanwhile. The session is
// refused; started again it gets the volume.
var ErrNowEncrypted = errors.New("where your home is kept changed while this session was starting — it was moved into its encrypted volume; start the session again")

// usePlain takes a plain use of id's home for a session. uid answers the
// account's instance as the users store has it NOW — asked under the lock,
// so that a flip that came first (and gave the account its instance
// before it) is seen. It refuses when the account's state is encrypted, or
// cannot be judged.
func (s *Store) usePlain(id string, uid func() string, pinned func() error) (release func(), err error) {
	unlock := s.lock(idLock(id))
	defer unlock()
	if pinned != nil {
		// (the account the session was authenticated as, asked under the
		// lock a re-creation's birth takes too)
		if err := pinned(); err != nil {
			return nil, err
		}
	}
	if inst := uid(); instanceRe.MatchString(inst) {
		st, err := s.StateOf(Account{ID: id, Instance: inst})
		if err != nil {
			return nil, err
		}
		if st == StateEncrypted {
			return nil, ErrNowEncrypted
		}
	}
	if kept := s.keptBy(id, uid()); kept != "" {
		return nil, s.keptRefusal(id, kept)
	}
	s.mu.Lock()
	if s.plain == nil {
		s.plain, s.plainGen = map[string]int{}, map[string]uint64{}
	}
	s.plain[id]++
	s.plainGen[id]++
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			if s.plain[id]--; s.plain[id] <= 0 {
				delete(s.plain, id)
			}
			s.mu.Unlock()
		})
	}, nil
}

// PlainUses is how many sessions hold id's plaintext home now.
func (s *Store) PlainUses(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plain[id]
}

// plainQuiet reports whether no session holds id's plaintext home now,
// and the generation of its uses: a flip compares it with the one it read
// before its verify — another one means a session started meanwhile.
func (s *Store) plainQuiet(id string) (gen uint64, quiet bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plainGen[id], s.plain[id] == 0
}

// UsePlain is a session's plain use of id's home (the package's plain.go):
// taken before anything of homes/<id> is made, seeded or bound — before a
// plaintext birth (BirthPlain) too — and released once the session's
// sandbox is gone. pin is the account the session was authenticated as
// (as for LookAs): a use for an account that was replaced meanwhile is
// refused (ErrAccountReplaced). For a principal that is no account (the
// root token's homes/owner) there is nothing to count: a release that
// does nothing.
func (p *Policy) UsePlain(id string, pin Pin) (release func(), err error) {
	if p.UID == nil {
		return func() {}, nil
	}
	if _, exists := p.UID(id); !exists || id == "owner" || !accountRe.MatchString(id) {
		return func() {}, nil
	}
	return p.Store.usePlain(id, func() string { u, _ := p.UID(id); return u }, func() error { return p.pinned(id, pin) })
}

// keptBy names the volume of ANOTHER instance of id whose migration left
// homes/<id> as its kept original ("": none): that directory is a deleted
// (or detached) account's old home and nobody's now. It is matched by the
// directory's IDENTITY as the flip recorded it (device, inode, birth time —
// the review's F4), so that a kept original an admin moved away is in
// nobody's way any more, and a homes/<id> made since is not taken for it.
// (A volume whose state recorded no identity — none of a released xbind —
// is matched by the path, and so refuses.)
func (s *Store) keptBy(id, own string) string {
	if !accountRe.MatchString(id) {
		return ""
	}
	cur, err := dirIDOf(s.plainHome(Account{ID: id}))
	if err != nil {
		return "" // (no directory at homes/<id>: nothing is kept there)
	}
	want := filepath.ToSlash(filepath.Join("homes", id))
	for _, inst := range s.volumesOf(id) {
		if inst == own {
			continue
		}
		st, err := readState(filepath.Join(s.encRoot(), id+"."+inst), Account{ID: id, Instance: inst})
		if err != nil || st.State != StateEncrypted || st.Migration == nil || st.Migration.Kept == nil || st.Migration.Kept.Path != want {
			continue
		}
		if k := st.Migration.Kept; k.ID == nil || k.ID.same(cur) {
			return id + "." + inst
		}
	}
	return ""
}

// KeptOriginal names the volume whose migration left homes/<id> as its
// kept original, whichever instance of id it is ("": homes/<id> is no
// kept original). An account's deletion leaves such a directory where it
// is (the owner's rule).
func (s *Store) KeptOriginal(id string) string { return s.keptBy(id, "") }

// keptRefusal is why homes/<id> is given to nobody.
func (s *Store) keptRefusal(id, vol string) error {
	return &keptError{id: id, vol: vol, enc: s.encRoot()}
}

// ErrKeptOriginal: homes/<id> is the kept, unencrypted original of a home
// that was moved into the volume of an EARLIER account of the id. It is
// nobody's home now — the account that has the id is not given it, and
// not a new home in its place either (that path is the original's) —
// until an admin decides what it is.
var ErrKeptOriginal = errors.New("this id's unencrypted home is the kept original of an earlier account's encrypted home")

type keptError struct{ id, vol, enc string }

func (e *keptError) Error() string {
	return ErrKeptOriginal.Error() + ": homes/" + e.id + " was moved into " + filepath.Join(e.enc, e.vol) +
		", which belongs to an earlier account with the id " + e.id + " — it is not given to this account, and xbind does not remove it; an admin decides about it"
}
func (e *keptError) Unwrap() []error { return []error{ErrKeptOriginal, ErrStateUnreadable} }
