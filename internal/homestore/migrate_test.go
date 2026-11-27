package homestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

// a migrating volume on disk, as createMigrating leaves it (the fakes'
// volume), for the unit tests of what follows it
func migratingVolume(t *testing.T, s *Store, a Account) {
	t.Helper()
	if err := s.createMigrating(a); err != nil {
		t.Fatal(err)
	}
	if st, err := s.StateOf(a); err != nil || st != StateMigrating {
		t.Fatalf("after createMigrating: %s %v", st, err)
	}
}

// The flip is refused — and writes nothing — while a session holds the
// plaintext home, after one was taken since the verify began, while a
// hold of the volume runs, and while the caller counts a session; it is
// made otherwise, once, with the digest and the kept original.
func TestFlipRefusals(t *testing.T) {
	s, _ := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(a), ".bashrc"), "hers")
	migratingVolume(t, s, a)
	uid := func() string { return a.Instance }
	stateBytes := func() string {
		b, _ := os.ReadFile(filepath.Join(s.dir(a), stateName))
		return string(b)
	}
	before := stateBytes()
	o := MigrateOptions{}
	try := func(gen uint64) error {
		_, err := s.flip(a, o, gen, strings.Repeat("ab", 32), &Kept{Path: "homes/alice"})
		return err
	}
	gen0, _ := s.plainQuiet("alice")
	rel, err := s.usePlain("alice", uid, nil)
	if err != nil {
		t.Fatal(err)
	}
	// a use that is still out — held since before the generation was read,
	// so only the count of uses can refuse it
	genHeld, _ := s.plainQuiet("alice")
	if err := try(genHeld); !errors.Is(err, errFlipRefused) || !strings.Contains(err.Error(), "opened on the home before it could be switched over") {
		t.Fatalf("with a session on the plaintext home: %v", err)
	}
	rel()
	rel() // (a second release counts nothing)
	if n := s.PlainUses("alice"); n != 0 {
		t.Fatalf("uses after release: %d", n)
	}
	if err := try(gen0); !errors.Is(err, errFlipRefused) || !strings.Contains(err.Error(), "after its digest") {
		t.Fatalf("with a session taken and released since the verify began: %v", err)
	}
	gen1, _ := s.plainQuiet("alice")
	l, err := s.openMigration(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := try(gen1); !errors.Is(err, errFlipRefused) || !strings.Contains(err.Error(), "hold") {
		t.Fatalf("with the volume's hold up: %v", err)
	}
	if _, err := s.Acquire(a); !errors.Is(err, ErrNotEncrypted) {
		t.Fatalf("a session's open of a migration's hold: %v", err)
	}
	_ = l.Release()
	o.Busy = func() int { return 1 }
	if err := try(gen1); !errors.Is(err, errFlipRefused) {
		t.Fatalf("with the caller's session: %v", err)
	}
	o.Busy = nil
	if stateBytes() != before {
		t.Fatal("a refused flip wrote the state")
	}
	st, err := s.flip(a, o, gen1, strings.Repeat("ab", 32), &Kept{Path: "homes/alice", Bytes: 4})
	if err != nil || st.State != StateEncrypted || st.Migration.Digest == "" || st.Migration.Kept.Since == 0 {
		t.Fatalf("the flip: %+v %v", st, err)
	}
	if got, err := s.StateOf(a); err != nil || got != StateEncrypted {
		t.Fatalf("after the flip: %s %v", got, err)
	}
	if _, ok, _ := s.recorded(a); !ok {
		t.Fatal("not in xbind's record")
	}
	// from here no plain use is given, whatever the caller read before
	if _, err := s.usePlain("alice", uid, nil); !errors.Is(err, ErrNowEncrypted) {
		t.Fatalf("a plain use after the flip: %v", err)
	}
	// and a second flip finds nothing to flip
	if err := try(gen1); !errors.Is(err, errFlipRefused) {
		t.Fatalf("a second flip: %v", err)
	}
}

// A plain use reads the account's instance under the per-id lock: an
// account that had none when the caller looked, and was given one and
// migrated meanwhile — the flip came first and held the lock — is refused,
// as encrypted now; never given its kept original. (Held deterministically:
// the test holds the id's lock while the use waits for it, and writes the
// flip's state in that time.)
func TestUsePlainReadsTheInstanceUnderTheLock(t *testing.T) {
	s, _ := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(a), ".bashrc"), "hers")
	migratingVolume(t, s, a)
	var mu sync.Mutex
	uid := "" // the users store's, before the flip gave the account its instance
	p := &Policy{Store: s, UID: func(id string) (string, bool) { mu.Lock(); defer mu.Unlock(); return uid, id == "alice" }}
	unlock := s.lock(idLock("alice"))
	got := make(chan error, 1)
	go func() {
		rel, err := p.UsePlain("alice", Pin{})
		if rel != nil {
			rel()
		}
		got <- err
	}()
	for waiting := false; !waiting; {
		s.mu.Lock()
		l := s.locks[idLock("alice")]
		waiting = l != nil && l.users == 2
		s.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	// the flip, as it happens under the lock: the state, and the uid
	st, err := readState(s.dir(a), a)
	if err != nil {
		t.Fatal(err)
	}
	st.State = StateEncrypted
	st.Migration.Digest, st.Migration.Verified = strings.Repeat("cd", 32), 1
	st.Migration.Kept = &Kept{Path: "homes/alice", Since: 1}
	if err := writeState(s.dir(a), st); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	uid = a.Instance
	mu.Unlock()
	unlock()
	if err := <-got; !errors.Is(err, ErrNowEncrypted) {
		t.Fatalf("a use taken with a stale read of the instance: %v", err)
	}
	// the root token's home and ids that are no account count nothing
	for _, id := range []string{"owner", "nobody"} {
		rel, err := (&Policy{Store: s, UID: func(string) (string, bool) { return "", id == "owner" }}).UsePlain(id, Pin{})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		rel()
	}
	if n := s.PlainUses("owner") + s.PlainUses("nobody"); n != 0 {
		t.Fatalf("uses counted for no account: %d", n)
	}
}

// What a state.json of a migration must say: its source is the account's
// own plaintext home, and "encrypted" by a migration has its digest.
func TestMigratedStateIsChecked(t *testing.T) {
	s, _ := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.dir(a), volumeDir, volumeConf), "{}")
	for name, body := range map[string]string{
		"another source": `{"v":1,"state":"migrating","account":"alice","instance":"` + a.Instance + `","since":1,"migration":{"source":"homes/bob","started":1}}`,
		"no digest":      `{"v":1,"state":"encrypted","account":"alice","instance":"` + a.Instance + `","since":1,"migration":{"source":"homes/alice","started":1}}`,
	} {
		mustWrite(t, filepath.Join(s.dir(a), stateName), body)
		if _, err := s.StateOf(a); !errors.Is(err, ErrStateUnreadable) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	mustWrite(t, filepath.Join(s.dir(a), stateName), `{"v":1,"state":"encrypted","account":"alice","instance":"`+a.Instance+`","since":1,"migration":{"source":"homes/alice","started":1,"digest":"`+strings.Repeat("0", 64)+`","verified":2,"kept":{"path":"homes/alice","bytes":1,"allocated":4096,"entries":2,"since":2}}}`)
	if st, err := s.StateOf(a); err != nil || st != StateEncrypted {
		t.Fatalf("a migrated home: %s %v", st, err)
	}
}

// A migrated home's kept original is nobody's after its account is gone:
// a later account of the id is refused it (Look, Open, a plain use, a
// migration) — never given it, never a new home in its place.
func TestKeptOriginalIsNobodys(t *testing.T) {
	old, now := acct("alice"), acct2("alice")
	s, _ := newTestStore(t, func(o *Options) {
		o.Retired = func(id, inst string) bool { return id == "alice" && inst == old.Instance }
	})
	mustWrite(t, filepath.Join(s.plainHome(old), ".bashrc"), "the first alice's")
	migratingVolume(t, s, old)
	g, _ := s.plainQuiet("alice")
	if _, err := s.flip(old, MigrateOptions{}, g, strings.Repeat("ef", 32), &Kept{Path: "homes/alice"}); err != nil {
		t.Fatal(err)
	}
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	p := &Policy{Store: s, UID: func(id string) (string, bool) { return now.Instance, id == "alice" }}
	confine.Configure("x") // (Migrate looks for confined runs before anything)
	defer confine.Configure("")
	for name, err := range map[string]error{
		"Look":     func() error { _, err := p.Look("alice"); return err }(),
		"Open":     func() error { _, err := p.Open("alice"); return err }(),
		"UsePlain": func() error { _, err := p.UsePlain("alice", Pin{}); return err }(),
		"Migrate": func() error {
			_, err := p.Migrate(context.Background(), "alice", MigrateOptions{Tool: "/bx"})
			return err
		}(),
	} {
		if !errors.Is(err, ErrKeptOriginal) || !errors.Is(err, ErrStateUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.KeptOriginal("alice") != old.volume() || s.KeptOriginal("bob") != "" {
		t.Fatalf("KeptOriginal: %q", s.KeptOriginal("alice"))
	}
	if after := tree(t, filepath.Join(s.o.Root, "homes")); after != before {
		t.Fatalf("homes/ changed:\n%s\nwas:\n%s", after, before)
	}
}

// What cannot run is refused before anything is made: no sandboxes, no
// confined runs, no bx, no vault, the owner key, an id that is no account.
func TestMigrateRefusedBeforeAnything(t *testing.T) {
	s, f := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(a), ".bashrc"), "hers")
	if _, err := s.Migrate(context.Background(), a, MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "confined runs") {
		t.Fatalf("without confined runs: %v", err)
	}
	confine.Configure("x")
	defer confine.Configure("")
	if _, err := s.Migrate(context.Background(), a, MigrateOptions{}); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "bx") {
		t.Fatalf("without bx: %v", err)
	}
	off, _ := newTestStore(t, func(o *Options) { o.Isolated = false })
	if _, err := off.Migrate(context.Background(), a, MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("without sandboxes: %v", err)
	}
	nov, _ := newTestStore(t, func(o *Options) { o.NoVault = "no vault here"; o.Derive = nil })
	p := &Policy{Store: nov, UID: func(id string) (string, bool) { return a.Instance, true }}
	if _, err := p.Migrate(context.Background(), "alice", MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("without a vault: %v", err)
	}
	p = &Policy{Store: s, UID: func(id string) (string, bool) { return a.Instance, id == "alice" }}
	if _, err := p.Migrate(context.Background(), "owner", MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrNotAnAccount) {
		t.Fatalf("the owner key: %v", err)
	}
	if _, err := p.Migrate(context.Background(), "carol", MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrNotAnAccount) {
		t.Fatalf("no such account: %v", err)
	}
	if len(f.all()) != 0 || len(f.inits) != 0 || len(encEntries(s)) != 0 {
		t.Fatal("a refused run made something")
	}
}
