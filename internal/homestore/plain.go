package homestore

// plain.go — sessions on a PLAINTEXT home, as the switch to an encrypted
// one needs to know them (D262).
//
// A session whose home is the plaintext directory homes/<id> holds a
// plain use of it (UsePlain) from before anything of it is made or seeded
// until its sandbox is gone. Replace — a new encrypted home in its place —
// takes the same per-id lock and refuses while a use is out: one person
// never has two homes in use, and a session that starts meanwhile joins
// the plaintext one. A use asked for once the volume is the home is
// refused — never the previous home — but while the operator has switched
// encryption off and it is the very directory the volume replaced
// (Policy.reverted).

import (
	"errors"
	"path/filepath"
	"sync"
)

// ErrNowEncrypted: the home a session was about to get as its plaintext
// directory was moved into its encrypted volume meanwhile. The session is
// refused; started again it gets the volume.
var ErrNowEncrypted = errors.New("where your home is kept changed while this session was starting — you have a new encrypted home now; start the session again")

// usePlain takes a plain use of id's home for a session. uid answers the
// account's instance as the users store has it NOW — asked under the lock,
// so that a Replace that came first (and gave the account its instance
// before it) is seen. It refuses when the account's state is encrypted —
// but reverted (the operator's switch is off, and homes/<id> is the
// previous home the volume replaced) — or cannot be judged.
func (s *Store) usePlain(id string, uid func() string, pinned func() error, reverted func(Account, stateFile) bool) (release func(), err error) {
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
		a := Account{ID: id, Instance: inst}
		st, err := s.stateOf(a)
		if err != nil {
			return nil, err
		}
		if st.State == StateEncrypted && (reverted == nil || !reverted(a, st)) {
			return nil, ErrNowEncrypted
		}
	}
	if kept := s.keptBy(id, uid()); kept != "" {
		return nil, s.keptRefusal(id, kept)
	}
	s.mu.Lock()
	if s.plain == nil {
		s.plain = map[string]int{}
	}
	s.plain[id]++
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
	return p.Store.usePlain(id, func() string { u, _ := p.UID(id); return u }, func() error { return p.pinned(id, pin) }, p.reverted)
}

// keptBy names the volume of ANOTHER instance of id that replaced
// homes/<id> as its previous home ("": none): that directory is a deleted
// (or detached) account's old home and nobody's now. It is matched by the
// directory's IDENTITY as Replace recorded it (device, inode, birth time),
// so that one an admin moved away is in nobody's way any more, and a
// homes/<id> made since is not taken for it.
func (s *Store) keptBy(id, own string) string {
	vol, _ := s.keptByPrev(id, own)
	return vol
}

// keptByPrev is keptBy, and that volume's record of the directory.
func (s *Store) keptByPrev(id, own string) (string, *Previous) {
	if !accountRe.MatchString(id) {
		return "", nil
	}
	cur, err := dirIDOf(s.plainHome(Account{ID: id}))
	if err != nil {
		return "", nil // (no directory at homes/<id>: nothing is kept there)
	}
	want := filepath.ToSlash(filepath.Join("homes", id))
	for _, inst := range s.volumesOf(id) {
		if inst == own {
			continue
		}
		st, err := readState(filepath.Join(s.encRoot(), id+"."+inst), Account{ID: id, Instance: inst})
		if err != nil || st.Previous == nil || st.Previous.Path != want {
			continue
		}
		if st.Previous.ID.same(cur) {
			return id + "." + inst, st.Previous
		}
	}
	return "", nil
}

// KeptOriginal names the volume that replaced homes/<id> as its previous
// home, whichever instance of id it is ("": homes/<id> is no previous
// home). An account's deletion leaves such a directory where it is (the
// owner's rule).
func (s *Store) KeptOriginal(id string) string { return s.keptBy(id, "") }

// isPrevious reports whether homes/<id> is, now, the very directory st's
// volume replaced (by its identity).
func (s *Store) isPrevious(a Account, st stateFile) bool {
	if st.Previous == nil || st.Previous.ID == nil {
		return false
	}
	cur, err := dirIDOf(s.plainHome(a))
	return err == nil && st.Previous.ID.same(cur)
}

// keptRefusal is why homes/<id> is given to nobody.
func (s *Store) keptRefusal(id, vol string) error {
	return &keptError{id: id, vol: vol, enc: s.encRoot()}
}

// ErrKeptOriginal: homes/<id> is the previous, unencrypted home of an
// EARLIER account of the id, which an encrypted home replaced. It is
// nobody's home now — the account that has the id is not given it, nor a
// plaintext home in its place (that path is the earlier one's): it gets a
// new encrypted home beside it where one can be born, and is refused
// otherwise, until an admin decides what the directory is.
var ErrKeptOriginal = errors.New("this id's unencrypted home is the previous home of an earlier account with the id")

type keptError struct{ id, vol, enc string }

func (e *keptError) Error() string {
	return ErrKeptOriginal.Error() + ": homes/" + e.id + " was replaced by " + filepath.Join(e.enc, e.vol) +
		", which belongs to an earlier account with the id " + e.id + " — it is not given to this account, and xbind does not remove it; an admin decides about it"
}
func (e *keptError) Unwrap() []error { return []error{ErrKeptOriginal, ErrStateUnreadable} }
