package homestore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
)

// manifestNow is what the flip's faked last look answers.
var manifestNow = "manifest-of-the-home"

// homeTrees is a flip's trees for a's home alone, with its digest sum.
func homeTrees(s *Store, a Account, sum hometree.Sum) []*mtree {
	return []*mtree{{src: s.plainHome(a), root: s.homesRoot(), rel: "homes/" + a.ID, sum: sum}}
}

// digestSum is a digest's answer with the manifest the last look finds.
func digestSum(d string) hometree.Sum {
	return hometree.Sum{Format: hometree.Format, Digest: strings.Repeat(d, 32), Manifest: manifestNow}
}

// a migrating volume on disk, as createMigrating leaves it (the fakes'
// volume), for the unit tests of what follows it
func migratingVolume(t *testing.T, s *Store, a Account) {
	t.Helper()
	// the flip's last look is a confined run of bx: here, its answer — the
	// manifest the digest had (manifestNow, unless a test moves it)
	s.runTool = func(_ context.Context, c confine.Cmd) (confine.Result, error) {
		b, _ := json.Marshal(hometree.Sum{Format: hometree.Format, Manifest: manifestNow})
		return confine.Result{Stdout: b}, nil
	}
	if err := s.createMigrating(a, s.plainHome(a)); err != nil {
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
		_, err := s.flip(context.Background(), a, o, gen, homeTrees(s, a, digestSum("ab")), &Kept{Path: "homes/alice"})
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
	st, err := s.flip(context.Background(), a, o, gen1, homeTrees(s, a, digestSum("ab")), &Kept{Path: "homes/alice", Bytes: 4})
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
	if _, err := s.flip(context.Background(), old, MigrateOptions{}, g, homeTrees(s, old, digestSum("ef")), &Kept{Path: "homes/alice"}); err != nil {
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

// A deleted account's kept original is matched by its IDENTITY (the
// review's F4): once an admin moves it away, the later account of the id
// is in nobody's way — Look, UsePlain and a birth agree — and a homes/<id>
// made since is not taken for the original. Put back, it is refused again.
func TestKeptOriginalMovedAway(t *testing.T) {
	old, now := acct("alice"), acct2("alice")
	s, _ := newTestStore(t, func(o *Options) {
		o.Retired = func(id, inst string) bool { return id == "alice" && inst == old.Instance }
	})
	mustWrite(t, filepath.Join(s.plainHome(old), ".bashrc"), "the first alice's")
	migratingVolume(t, s, old)
	g, _ := s.plainQuiet("alice")
	st, err := s.flip(context.Background(), old, MigrateOptions{}, g, homeTrees(s, old, digestSum("ef")), &Kept{Path: "homes/alice"})
	if err != nil {
		t.Fatal(err)
	}
	if k := st.Migration.Kept; k.ID == nil || k.ID.Ino == 0 {
		t.Fatalf("the flip recorded no identity of the kept original: %+v", k)
	}
	p := &Policy{Store: s, UID: func(id string) (string, bool) { return now.Instance, id == "alice" }}
	look := func() error { _, err := p.Look("alice"); return err }
	use := func() error {
		rel, err := p.UsePlain("alice", Pin{})
		if rel != nil {
			rel()
		}
		return err
	}
	if !errors.Is(look(), ErrKeptOriginal) || !errors.Is(use(), ErrKeptOriginal) {
		t.Fatalf("with the kept original in place: look %v, use %v", look(), use())
	}
	// the admin moves it away
	aside := filepath.Join(s.o.Root, "kept-alice")
	if err := os.Rename(s.plainHome(old), aside); err != nil {
		t.Fatal(err)
	}
	if err := look(); err != nil {
		t.Fatalf("with the kept original moved away, a look: %v", err)
	}
	if err := use(); err != nil {
		t.Fatalf("with the kept original moved away, a plain use: %v", err)
	}
	if s.KeptOriginal("alice") != "" {
		t.Fatal("KeptOriginal names a directory that is not there")
	}
	// a homes/alice made since is the new account's, not the original
	if err := s.BirthPlain("alice", WhyNoVault, ""); err != nil {
		t.Fatal(err)
	}
	if err := look(); err != nil {
		t.Fatalf("a home made since is taken for the kept original: %v", err)
	}
	if err := use(); err != nil {
		t.Fatalf("a plain use of a home made since: %v", err)
	}
	// and the original put back in its place: refused again
	// removes-ok: the test's own directory, made by the BirthPlain above
	if err := os.Remove(s.plainHome(old)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, s.plainHome(old)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(look(), ErrKeptOriginal) || !errors.Is(use(), ErrKeptOriginal) {
		t.Fatalf("the kept original put back: look %v, use %v", look(), use())
	}
}

// A state.json that says "migrating" of a home xbind's record lists as
// encrypted is a rolled-back state (the review's F5): refused — never the
// stale kept original as the home, never a copy resumed over the volume,
// never a drop of it.
func TestRolledBackMigratingStateIsRefused(t *testing.T) {
	s, _ := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(a), ".bashrc"), "hers")
	migratingVolume(t, s, a)
	before, _ := os.ReadFile(filepath.Join(s.dir(a), stateName))
	g, _ := s.plainQuiet("alice")
	if _, err := s.flip(context.Background(), a, MigrateOptions{}, g, homeTrees(s, a, digestSum("ab")), &Kept{Path: "homes/alice"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.recorded(a); !ok {
		t.Fatal("not recorded")
	}
	// the state alone rolled back
	if err := os.WriteFile(filepath.Join(s.dir(a), stateName), before, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StateOf(a); !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("StateOf of a rolled-back state: %v", err)
	}
	p := &Policy{Store: s, UID: func(id string) (string, bool) { return a.Instance, id == "alice" }}
	if _, err := p.Look("alice"); !errors.Is(err, ErrStateUnreadable) {
		t.Fatalf("a look: %v — never the kept original", err)
	}
	if rel, err := p.UsePlain("alice", Pin{}); err == nil {
		rel()
		t.Fatal("a plain use of a rolled-back home")
	}
	confine.Configure("x")
	defer confine.Configure("")
	if _, err := s.Migrate(context.Background(), a, MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrStateUnreadable) {
		t.Fatalf("a migration of a rolled-back home: %v", err)
	}
	if _, err := s.DropMigration(context.Background(), a, MigrateOptions{Tool: "/bx"}); !errors.Is(err, ErrStateUnreadable) {
		t.Fatalf("a drop of a rolled-back home: %v", err)
	}
	if _, err := os.Lstat(s.dir(a)); err != nil {
		t.Fatal("the volume was touched")
	}
}

// A drop removes only an unfinished copy: not a home that is encrypted,
// not a volume a hold has open, not one that carries a session's traces
// (the look inside says so), not one whose account has a migration under
// way; and what it removes is the volume alone — the plaintext home stays.
func TestDropMigration(t *testing.T) {
	s, _ := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(a), ".bashrc"), "hers")
	confine.Configure("x")
	defer confine.Configure("")
	o := MigrateOptions{Tool: "/bx"}
	if _, err := s.DropMigration(context.Background(), a, o); !errors.Is(err, ErrNotMigrating) {
		t.Fatalf("a plain home's drop: %v", err)
	}
	migratingVolume(t, s, a)
	traces := false
	removed := ""
	s.runTool = func(_ context.Context, c confine.Cmd) (confine.Result, error) {
		switch {
		case c.Argv[1] == "__homecopy" && traces:
			b, _ := json.Marshal(hometree.Failure{Refused: "the volume has been mounted as a person's home", Path: "."})
			return confine.Result{Stdout: b}, &confine.ExitError{Code: hometree.ExitRefused}
		case c.Argv[1] == "__homecopy":
			return confine.Result{Stdout: []byte(`{}`)}, nil
		}
		return confine.Result{}, nil
	}
	s.removeAll = func(_ context.Context, dir string) error { removed = dir; return os.RemoveAll(dir) }
	traces = true
	if _, err := s.DropMigration(context.Background(), a, o); !errors.Is(err, ErrNotMigrating) || !strings.Contains(err.Error(), "mounted as a person's home") {
		t.Fatalf("a volume with a session's traces: %v", err)
	}
	if _, err := os.Lstat(s.dir(a)); err != nil || removed != "" {
		t.Fatal("a volume with traces was removed")
	}
	traces = false
	s.mu.Lock()
	s.migrations["bob"] = true
	s.mu.Unlock()
	if _, err := s.DropMigration(context.Background(), a, o); !errors.Is(err, ErrMigrationRunning) {
		t.Fatalf("a drop while a migration runs: %v", err)
	}
	s.mu.Lock()
	delete(s.migrations, "bob")
	s.mu.Unlock()
	l, err := s.openMigration(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DropMigration(context.Background(), a, o); !errors.Is(err, ErrNotMigrating) || !strings.Contains(err.Error(), "open") {
		t.Fatalf("a drop of a volume that is open: %v", err)
	}
	_ = l.Release()
	if _, err := s.DropMigration(context.Background(), a, o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(s.dir(a)); err == nil || !strings.Contains(removed, ".drop-") {
		t.Fatalf("the unfinished copy is still there (removed %q)", removed)
	}
	if b, err := os.ReadFile(filepath.Join(s.plainHome(a), ".bashrc")); err != nil || string(b) != "hers" {
		t.Fatal("the plaintext home was touched")
	}
	if st, err := s.StateOf(a); err != nil || st != StatePlain {
		t.Fatalf("after the drop: %s %v", st, err)
	}
}

// A migration's confined runs are started in their own cgroup leaf where
// xbind has one (Options.ToolLeaf: a memory ceiling over tools that walk a
// tree the person controls — the review's F7), and a run that met its
// ceiling is an unfinished run with the reason, never a success.
func TestMigrationRunsInALeaf(t *testing.T) {
	leafDir := t.TempDir()
	var oom bool
	var asked []string
	s, _ := newTestStore(t, func(o *Options) {
		o.ToolLeaf = func(name string) (*os.File, func() bool, error) {
			asked = append(asked, name)
			f, err := os.Open(leafDir)
			return f, func() bool { return oom }, err
		}
	})
	var got *os.File
	s.runTool = func(_ context.Context, c confine.Cmd) (confine.Result, error) {
		got = c.Cgroup
		return confine.Result{Stdout: []byte(`{}`)}, nil
	}
	if _, code, err := s.run(context.Background(), MigrateOptions{Tool: "/bx"}, nil, nil, "__treesum", "/x"); err != nil || code != 0 {
		t.Fatalf("a run: %d %v", code, err)
	}
	if got == nil || len(asked) != 1 {
		t.Fatalf("the run was not started in its leaf (%v)", asked)
	}
	oom = true
	if _, _, err := s.run(context.Background(), MigrateOptions{Tool: "/bx"}, nil, nil, "__treesum", "/x"); err == nil || !strings.Contains(err.Error(), "memory ceiling") {
		t.Fatalf("a run that met its ceiling: %v", err)
	}
}

// A plain use is pinned like a look (UsePlain(id, pin)): for an account
// that was replaced since the session was authenticated, it is refused,
// asked under the id's lock (ErrAccountReplaced).
func TestUsePlainIsPinned(t *testing.T) {
	s, _ := newTestStore(t, nil)
	a := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(a), ".bashrc"), "hers")
	created := int64(1700000000)
	p := &Policy{Store: s, UID: func(id string) (string, bool) { return a.Instance, id == "alice" },
		Record: func(id string) (Pin, bool) { return Pin{UID: a.Instance, Created: created}, id == "alice" }}
	pin := Pin{UID: a.Instance, Created: 1700000000}
	rel, err := p.UsePlain("alice", pin)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	created = 1800000000 // deleted and made again under the id
	if rel, err := p.UsePlain("alice", pin); !errors.Is(err, ErrAccountReplaced) {
		if rel != nil {
			rel()
		}
		t.Fatalf("a plain use for a replaced account: %v", err)
	}
	if n := s.PlainUses("alice"); n != 0 {
		t.Fatalf("uses: %d", n)
	}
}
