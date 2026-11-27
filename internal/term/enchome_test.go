package term

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/termwire"
)

// fakeHomes is a HomeVolumes: each person's answer as the test sets it,
// and the leases it handed out.
type fakeHomes struct {
	mu      sync.Mutex
	look    map[string]homestore.Home
	err     map[string]error
	opened  []string
	leases  []*fakeLease
	created bool // the next Open makes the home
	looks   atomic.Int32
	// plaintext homes: the uses out, and a refusal of one
	plainUses map[string]int
	plainErr  map[string]error
}

func (f *fakeHomes) Look(id string) (homestore.Home, error) {
	f.looks.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err[id]; err != nil {
		return homestore.Home{}, err
	}
	h, ok := f.look[id]
	if !ok {
		return homestore.Home{Why: homestore.WhyNoAccount, Says: "no account"}, nil
	}
	return h, nil
}

func (f *fakeHomes) Open(id string) (homestore.Home, error) {
	h, err := f.Look(id)
	if err != nil || !h.Encrypted {
		return h, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, id)
	l := &fakeLease{dir: filepath.Join(os.TempDir(), "unused"), done: make(chan struct{})}
	f.leases = append(f.leases, l)
	h.Lease, h.Account, h.Created, h.New = l, homestore.Account{ID: id, Instance: strings.Repeat("a", 32)}, f.created, false
	f.created = false
	return h, nil
}

// UsePlain counts the plaintext homes' uses (plainUses).
func (f *fakeHomes) UsePlain(id string) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.plainErr[id]; err != nil {
		return nil, err
	}
	if f.plainUses == nil {
		f.plainUses = map[string]int{}
	}
	f.plainUses[id]++
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			f.plainUses[id]--
			f.mu.Unlock()
		})
	}, nil
}

func (f *fakeHomes) uses(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.plainUses[id]
}

func (f *fakeHomes) live() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, l := range f.leases {
		if !l.released.Load() {
			n++
		}
	}
	return n
}

// fakeLease is a lease on a home that is a directory of the test's.
type fakeLease struct {
	dir      string
	done     chan struct{}
	once     sync.Once
	released atomic.Bool
	mounts   atomic.Int32
}

func (l *fakeLease) Mount() (*os.File, error) {
	select {
	case <-l.done:
		return nil, errors.New("the home's hold is gone")
	default:
	}
	l.mounts.Add(1)
	return os.Open(os.TempDir())
}
func (l *fakeLease) Done() <-chan struct{} { return l.done }
func (l *fakeLease) Release() error {
	l.released.Store(true)
	return nil
}
func (l *fakeLease) die() { l.once.Do(func() { close(l.done) }) }

// Where a session's home is kept is decided before anything is made for
// it: a plaintext home is made and seeded as it always was; an encrypted
// one — or one to be born so — is never made on the host; a refusal fails
// the session and makes nothing; the root token's home is never asked
// about and is the plaintext one it always had.
func TestEncHomePrepare(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/ws", func(x *homeTile) {})
	for _, id := range []string{"alice", "bob", "carol", "dave"} {
		tiles.admins[id] = true // workspace admins: the workspace's tile is their own home's
	}
	seeded := map[string]bool{}
	m.SeedHome = func(dir string) error { seeded[filepath.Base(dir)] = true; return nil }
	f := &fakeHomes{look: map[string]homestore.Home{
		"alice": {Encrypted: true, New: true},
		"bob":   {Why: homestore.WhyExisting, Says: "it was made before homes were created encrypted here"},
		"dave":  {Why: homestore.WhyNoVault, Says: "this workspace has no vault passphrase", New: true},
	}, err: map[string]error{"carol": errors.New("the vault is sealed — an admin has to unseal it")}}
	m.Homes = f
	person := func(id string) auth.Principal { p := adminPerson(id); return p }
	open := func(p auth.Principal, tile string) (*openOpts, error) {
		o := openOpts{cwd: tile, tile: tile, homeKey: HomeKey(p), userID: p.UserID, home: m.homePlanFor(p, tile, false)}
		_, _, _, _, _, err := m.prepare(&o)
		return &o, err
	}
	o, err := open(person("alice"), "apps/alice")
	if err != nil || !o.home.enc.encrypted || !o.home.enc.isNew {
		t.Fatalf("alice (to be born encrypted): %+v %v", o.home.enc, err)
	}
	if _, err := os.Lstat(HomeDir(m.Root, "alice")); err == nil || seeded["alice"] {
		t.Fatal("a plaintext homes/alice was made (or seeded) for a home that is to be encrypted")
	}
	if w, why := o.home.enc.words(); w != HomeEncrypted || why != "" {
		t.Fatalf("alice's words: %q %q", w, why)
	}
	for id, want := range map[string]string{"bob": "made before", "dave": "no vault passphrase"} {
		o, err := open(person(id), "apps/ws")
		if err != nil || o.home.enc.encrypted {
			t.Fatalf("%s (plaintext): %+v %v", id, o.home.enc, err)
		}
		if !pathIsDir(HomeDir(m.Root, id)) || !seeded[id] {
			t.Fatalf("%s's plaintext home was not made and seeded as before", id)
		}
		if w, why := o.home.enc.words(); w != HomeNotEncryptedYet || !strings.Contains(why, want) {
			t.Fatalf("%s's words: %q %q", id, w, why)
		}
	}
	if _, err := open(person("carol"), "apps/ws"); err == nil || !strings.Contains(err.Error(), "the vault is sealed") || !strings.Contains(err.Error(), "not started") {
		t.Fatalf("carol (refused): %v", err)
	}
	if _, err := os.Lstat(HomeDir(m.Root, "carol")); err == nil {
		t.Fatal("a refused session made a home")
	}
	// the root token: never asked, the plaintext home as ever
	before := f.looks.Load()
	tok := auth.Principal{Owner: true, Via: "bearer"}
	o, err = open(tok, "apps/ws")
	if err != nil || o.home.enc.encrypted || f.looks.Load() != before || !pathIsDir(HomeDir(m.Root, "owner")) {
		t.Fatalf("the root token: %+v %v (asked %d times)", o.home.enc, err, f.looks.Load()-before)
	}
	if w, why := o.home.enc.words(); w != HomeNotEncrypted || !strings.Contains(why, "owner key has no account") {
		t.Fatalf("the root token's words: %q %q", w, why)
	}
	// without sandboxes an encrypted home is never a host shell's HOME
	m.Isolate = false
	if _, err := open(person("alice"), "apps/alice"); err == nil || !strings.Contains(err.Error(), "--isolate") {
		t.Fatalf("an encrypted home without sandboxes: %v", err)
	}
	if _, err := os.Lstat(HomeDir(m.Root, "alice")); err == nil {
		t.Fatal("a plaintext homes/alice was made without sandboxes")
	}
	m.Isolate = true
	// a COPY of an encrypted home (a tile she has not trusted): refused
	// before anything is made, saying so — and the launcher is told first
	alice := person("alice")
	alice.User.Role = "user"
	p := m.homePlanFor(alice, "apps/bob", false)
	if p.mode != HomeCopy {
		t.Fatalf("alice on bob's tile: %+v", p)
	}
	if _, err := open(alice, "apps/bob"); !errors.Is(err, ErrCopyOfEncryptedHome) {
		t.Fatalf("a copy of an encrypted home: %v", err)
	}
	if v := m.HomeRule(alice, "apps/bob"); v == nil || !strings.Contains(v.Why, "your home is encrypted") || v.Encryption != HomeEncrypted {
		t.Fatalf("the rule shown before such a session: %+v", v)
	}
	// … while bob, whose home is plaintext, gets the copy's plan as before
	bobU := person("bob")
	bobU.User.Role = "user"
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	if v := m.HomeRule(bobU, "apps/alice"); v == nil || v.Mode != HomeCopy || strings.Contains(v.Why, "encrypted") || v.Encryption != HomeNotEncryptedYet {
		t.Fatalf("a plaintext home's copy, shown: %+v", v)
	}
	// a sealed vault is said before the click
	if v := m.HomeRule(person("carol"), "apps/ws"); v == nil || !strings.Contains(v.Why, "the vault is sealed") {
		t.Fatalf("carol's rule: %+v", v)
	}
}

// An encrypted home is bound as a clone through a lease — at the session's
// own $HOME path, no host path behind it — and the lease is released when
// the sandbox is gone; one that is not encrypted after all, mid-start, is
// refused, never bound by path.
func TestEncHomeBind(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Encrypted: true}}}
	m.Homes = f
	p := adminPerson("alice")
	o := openOpts{cwd: "apps/alice", tile: "apps/alice", homeKey: "alice", userID: "alice", home: m.homePlanFor(p, "apps/alice", false), launch: &sbxLaunch{}}
	if _, _, homeDir, _, _, err := m.prepare(&o); err != nil || homeDir != HomeDir(m.Root, "alice") {
		t.Fatalf("prepare: %q %v", homeDir, err)
	}
	homeDir := HomeDir(m.Root, "alice")
	b, dir, started, release, err := m.homeBind(homeDir, o)
	if err != nil || b == nil || b.Mount == nil || b.Src != "" || b.Dst != homeDir || dir != "" {
		t.Fatalf("the bind of an encrypted home: %+v %q %v", b, dir, err)
	}
	if o.launch.enc == nil || f.live() != 1 {
		t.Fatalf("the lease: %+v, %d live", o.launch.enc, f.live())
	}
	started()
	release()
	release() // (every path may call it)
	if f.live() != 0 {
		t.Fatalf("%d leases left after the sandbox went", f.live())
	}
	// judged encrypted as it was prepared, plaintext now: refused
	f.mu.Lock()
	f.look["alice"] = homestore.Home{Why: homestore.WhyOff}
	f.mu.Unlock()
	if b, _, _, _, err := m.homeBind(homeDir, o); err == nil || b != nil || !strings.Contains(err.Error(), "changed while this session was starting") {
		t.Fatalf("a home that stopped being encrypted mid-start: %+v %v", b, err)
	}
	if _, err := os.Lstat(homeDir); err == nil {
		t.Fatal("the plaintext home was made for it")
	}
	// a session the store was not asked about is not given a home
	o2 := o
	o2.home.enc = homeEnc{}
	if b, _, _, _, err := m.homeBind(homeDir, o2); err == nil || b != nil {
		t.Fatalf("an undecided session: %+v %v", b, err)
	}
}

// A new encrypted home's dotfiles are written INSIDE the volume by a
// confined run with a clone of the home attached — the skeleton's names,
// its bytes, mode 0644, any that is missing — never by xbind itself; a
// home that was not born now is not seeded.
func TestEncHomeSeeding(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Encrypted: true}}}
	m.Homes = f
	m.SeedFiles = func() map[string][]byte {
		return map[string][]byte{".bashrc": []byte("bash rc\n"), ".zshrc": []byte("zsh rc\n")}
	}
	var runs []confine.Cmd
	var staged map[string]string
	m.seedRun = func(c confine.Cmd) error {
		runs = append(runs, c)
		staged = map[string]string{}
		for _, b := range c.Binds {
			if b.Mount != nil {
				continue
			}
			src := strings.TrimPrefix(b.Src, "\x00confine.At\x00")
			ents, _ := os.ReadDir(src)
			for _, e := range ents {
				body, _ := os.ReadFile(filepath.Join(src, e.Name()))
				fi, _ := os.Stat(filepath.Join(src, e.Name()))
				staged[e.Name()] = string(body) + " " + fi.Mode().Perm().String()
			}
		}
		return nil
	}
	p := adminPerson("alice")
	bind := func() {
		o := openOpts{cwd: "apps/alice", tile: "apps/alice", homeKey: "alice", userID: "alice", home: m.homePlanFor(p, "apps/alice", false), launch: &sbxLaunch{}}
		o.home.enc = homeEnc{decided: true, encrypted: true}
		_, _, _, release, err := m.homeBind(HomeDir(m.Root, "alice"), o)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	f.created = true
	bind()
	if len(runs) != 1 {
		t.Fatalf("%d confined runs for a home born now", len(runs))
	}
	c := runs[0]
	if c.Argv[0] != "sh" || !strings.Contains(c.Argv[2], "cd /home/new") || !strings.Contains(c.Argv[2], "'.bashrc' '.zshrc'") || !strings.Contains(c.Argv[2], `[ -e "$f" ] || [ -L "$f" ] ||`) || !strings.Contains(c.Argv[2], "umask 022") {
		t.Fatalf("the seeding run: %q", c.Argv)
	}
	var mounted, ro bool
	for _, b := range c.Binds {
		mounted = mounted || (b.Mount != nil && b.Dst == "/home/new" && !b.RO)
		ro = ro || (b.Mount == nil && b.Dst == "/skeleton" && b.RO)
	}
	if !mounted || !ro {
		t.Fatalf("the run's binds: %+v", c.Binds)
	}
	if staged[".bashrc"] != "bash rc\n -rw-r--r--" || staged[".zshrc"] != "zsh rc\n -rw-r--r--" {
		t.Fatalf("what the run was given: %q", staged)
	}
	bind() // not born now: not seeded
	if len(runs) != 1 {
		t.Fatalf("a home that was not born now was seeded again (%d runs)", len(runs))
	}
}

// ending reads s's homeEnding as claimEnd writes it: under its lock.
func ending(s *Session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.homeEnding
}

// A session whose encrypted home's hold goes before it does is ended, with
// the reason in its last lines; a session that ends first is left alone;
// a seal's ending names each and waits for them to be gone.
func TestEncHomeWatchAndSeal(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	mk := func(id string, l *fakeLease) *Session {
		s := &Session{ID: id, kind: KindShell, cmd: &exec.Cmd{}, hub: termwire.NewHub(1 << 16), homeKey: "alice"}
		s.home.enc = &encLease{lease: l, account: homestore.Account{ID: "alice"}, stop: make(chan struct{})}
		m.mu.Lock()
		m.sessions[id] = s
		m.mu.Unlock()
		return s
	}
	l := &fakeLease{done: make(chan struct{})}
	s := mk("s1", l)
	done := make(chan struct{})
	go func() { m.watchEncHome(s, s.home.enc); close(done) }()
	l.die()
	<-done
	if !ending(s) || !strings.Contains(string(s.hub.Tail(1<<16)), "Your home stopped being served") {
		t.Fatalf("the session on a home that went: ending %v, said %q", ending(s), s.hub.Tail(1<<16))
	}
	// ended first: nothing said
	l2 := &fakeLease{done: make(chan struct{})}
	s2 := mk("s2", l2)
	close(s2.home.enc.stop)
	m.watchEncHome(s2, s2.home.enc)
	if ending(s2) {
		t.Fatal("a session that ended first was ended for its home")
	}
	// the seal: every session on her encrypted home, waited for
	m.mu.Lock()
	delete(m.sessions, "s1")
	delete(m.sessions, "s2")
	m.mu.Unlock()
	l3 := &fakeLease{done: make(chan struct{})}
	a, b := mk("a", l3), mk("b", l3)
	other := &Session{ID: "c", kind: KindShell, cmd: &exec.Cmd{}, hub: termwire.NewHub(1 << 16), homeKey: "bob"}
	m.mu.Lock()
	m.sessions["c"] = other
	m.mu.Unlock()
	go func() {
		for !ending(a) || !ending(b) {
			time.Sleep(time.Millisecond)
		}
		m.remove("a")
		m.remove("b")
	}()
	if n := m.EndEncryptedHomes("alice", "The vault was sealed."); n != 2 {
		t.Fatalf("the seal ended %d", n)
	}
	m.mu.Lock()
	left := len(m.sessions)
	m.mu.Unlock()
	if left != 1 || ending(other) || !strings.Contains(string(a.hub.Tail(1<<16)), "The vault was sealed.") {
		t.Fatalf("after the seal: %d sessions, bob's ended %v", left, ending(other))
	}
	// a death: only the sessions on the hold that went
	l4, l5 := &fakeLease{done: make(chan struct{})}, &fakeLease{done: make(chan struct{})}
	dead, live := mk("d", l4), mk("e", l5)
	l4.die()
	if n := m.EndDeadEncryptedHomes("alice", "it died"); n != 1 || !ending(dead) || ending(live) {
		t.Fatalf("a death ended %d (dead %v, live %v)", n, ending(dead), ending(live))
	}
}

// A session on a PLAINTEXT home holds a use of it (HomeVolumes.UsePlain)
// from before its home is made or seeded until its start is undone —
// released with its token, which the session's end and every failed start
// revoke — and none on an encrypted home or the root token's. A use that is
// refused (the home became encrypted since the look: a migration's flip)
// refuses the session before anything of homes/<id> is made or seeded:
// never the kept original (D256).
func TestEncHomePlainUse(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/ws", func(x *homeTile) {})
	for _, id := range []string{"bob", "erin"} {
		tiles.admins[id] = true
	}
	seeded := map[string]bool{}
	m.SeedHome = func(dir string) error { seeded[filepath.Base(dir)] = true; return nil }
	f := &fakeHomes{look: map[string]homestore.Home{
		"bob":  {Why: homestore.WhyExisting, Says: "made before"},
		"erin": {Why: homestore.WhyMigrating, Says: "being moved"},
	}, plainErr: map[string]error{"erin": homestore.ErrNowEncrypted}}
	m.Homes = f
	open := func(p auth.Principal) (func(), error) {
		o := openOpts{cwd: "apps/ws", tile: "apps/ws", homeKey: HomeKey(p), userID: p.UserID, home: m.homePlanFor(p, "apps/ws", false)}
		_, _, _, _, revoke, err := m.prepare(&o)
		return revoke, err
	}
	revoke, err := open(adminPerson("bob"))
	if err != nil {
		t.Fatal(err)
	}
	if f.uses("bob") != 1 {
		t.Fatalf("bob's plaintext session holds %d uses", f.uses("bob"))
	}
	revoke()
	revoke()
	if f.uses("bob") != 0 {
		t.Fatalf("after its end: %d uses", f.uses("bob"))
	}
	if _, err := open(adminPerson("erin")); err == nil || !strings.Contains(err.Error(), "start the session again") {
		t.Fatalf("a session whose home became encrypted since its look: %v", err)
	}
	if _, err := os.Lstat(HomeDir(m.Root, "erin")); err == nil || seeded["erin"] {
		t.Fatal("homes/erin was made or seeded for a refused session")
	}
	// the root token's home has no account: nothing counted
	tok := auth.Principal{Owner: true, Via: "bearer"}
	revoke, err = open(tok)
	if err != nil {
		t.Fatal(err)
	}
	revoke()
	if len(f.plainUses) != 1 { // (bob's, at zero)
		t.Fatalf("uses taken: %v", f.plainUses)
	}
	if n := m.LiveSessionsOf("bob"); n != 0 {
		t.Fatalf("LiveSessionsOf: %d", n)
	}
}
