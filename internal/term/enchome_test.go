package term

import (
	"context"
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
	mu       sync.Mutex
	look     map[string]homestore.Home
	err      map[string]error
	opened   []string
	leases   []*fakeLease
	created  bool // the next Open makes the home
	looks    atomic.Int32
	pins     []homestore.Pin // what each look and open was pinned to
	seeded   map[string]bool // MarkSeeded's
	births   []string        // BirthPlain's
	birthErr error           // what BirthPlain answers
	// plaintext homes: the uses out, and a refusal of one
	plainUses map[string]int
	plainErr  map[string]error
	// tile homes kept in the volume (hometile.go), by person: what the
	// record has, the forgets asked for and what they answer, the measures
	tiles      map[string]map[string]homestore.TileHome
	forgot     []string
	forgetErr  error
	measures   int
	measureErr error
	// homes that replaced a plaintext one (TellReplaced), and who was told
	replaced, told map[string]bool
}

func (f *fakeHomes) TileHomes(id string) (homestore.Account, []homestore.TileHome, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err[id]; err != nil {
		return homestore.Account{}, nil, false, err
	}
	if h, ok := f.look[id]; !ok || !h.Encrypted {
		return homestore.Account{}, nil, false, nil
	}
	var out []homestore.TileHome
	for _, t := range f.tiles[id] {
		out = append(out, t)
	}
	return homestore.Account{ID: id, Instance: strings.Repeat("a", 32)}, out, true, nil
}

func (f *fakeHomes) MeasureDue(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.measures++
	return f.measureErr
}

func (f *fakeHomes) ForgetTile(_ context.Context, id string, _ homestore.Pin, tile string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgot = append(f.forgot, id+"/"+tile)
	if f.forgetErr != nil {
		return f.forgetErr
	}
	delete(f.tiles[id], tile)
	return nil
}

func (f *fakeHomes) TileSeeded(a homestore.Account, tile string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tiles[a.ID][tile].Seeded
}

func (f *fakeHomes) MarkTileSeeded(a homestore.Account, tile string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tiles[a.ID][tile]
	t.Seeded = true
	f.noteTileLocked(a.ID, tile, t)
	return nil
}

// noteTileLocked records a tile home of id's (f.mu held).
func (f *fakeHomes) noteTileLocked(id, tile string, t homestore.TileHome) {
	if f.tiles == nil {
		f.tiles = map[string]map[string]homestore.TileHome{}
	}
	if f.tiles[id] == nil {
		f.tiles[id] = map[string]homestore.TileHome{}
	}
	t.ID = tile
	f.tiles[id][tile] = t
}

func (f *fakeHomes) BirthPlain(id, why, says string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.births = append(f.births, id+"/"+why)
	return f.birthErr
}

func (f *fakeHomes) MarkSeeded(a homestore.Account) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seeded == nil {
		f.seeded = map[string]bool{}
	}
	f.seeded[a.ID] = true
	return nil
}

func (f *fakeHomes) LookAs(id string, pin homestore.Pin) (homestore.Home, error) {
	f.looks.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pins = append(f.pins, pin)
	if err := f.err[id]; err != nil {
		return homestore.Home{}, err
	}
	h, ok := f.look[id]
	if !ok {
		return homestore.Home{Why: homestore.WhyNoAccount, Says: "no account"}, nil
	}
	return h, nil
}

func (f *fakeHomes) OpenAs(id string, pin homestore.Pin) (homestore.Home, error) {
	h, err := f.LookAs(id, pin)
	if err != nil || !h.Encrypted {
		return h, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, id)
	l := &fakeLease{dir: filepath.Join(os.TempDir(), "unused"), done: make(chan struct{}), homes: f, id: id}
	f.leases = append(f.leases, l)
	h.Lease, h.Account, h.Created, h.New = l, homestore.Account{ID: id, Instance: strings.Repeat("a", 32)}, f.created, false
	h.Seeded = f.seeded[id]
	f.created = false
	return h, nil
}

// UsePlain counts the plaintext homes' uses (plainUses).
func (f *fakeHomes) TellReplaced(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.replaced[id] || f.told[id] {
		return false
	}
	if f.told == nil {
		f.told = map[string]bool{}
	}
	f.told[id] = true
	return true
}

func (f *fakeHomes) UsePlain(id string, _ homestore.Pin) (func(), error) {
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
	// a tile's home mounted through it (MountTile): which, how often
	homes      *fakeHomes
	id         string
	tile       atomic.Value
	tileMounts atomic.Int32
}

// MountTile "mounts" a tile home: the record gets it, as the first mount
// in a real hold writes it.
func (l *fakeLease) MountTile(tile string) (*os.File, error) {
	select {
	case <-l.done:
		return nil, errors.New("the home's hold is gone")
	default:
	}
	if !homestore.TileID(tile) {
		return nil, errors.New("not a tile home's id")
	}
	if prev, _ := l.tile.Load().(string); prev != "" && prev != tile {
		return nil, errors.New("this lease is another tile's home's")
	}
	l.tile.Store(tile)
	l.tileMounts.Add(1)
	if l.homes != nil {
		l.homes.mu.Lock()
		if _, ok := l.homes.tiles[l.id][tile]; !ok {
			l.homes.noteTileLocked(l.id, tile, homestore.TileHome{Bytes: -1, Since: time.Now().UnixMilli()})
		}
		l.homes.mu.Unlock()
	}
	return os.Open(os.TempDir())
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
		"bob":   {Why: homestore.WhyInUse, Says: "it was made before homes were created encrypted here"},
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
	// a tile's FRESH home for a person whose home is encrypted (a tile she
	// has not trusted): kept in her volume (hometile.go) — the session is
	// prepared, nothing of hers is made on the host, and its home is a
	// clone of the tile's overlay through a lease; the layer's record (the
	// tile, the answer) is all data/home-copies gets
	alice := person("alice")
	alice.User.Role = "user"
	p := m.homePlanFor(alice, "apps/bob", false)
	if p.mode != HomeFresh {
		t.Fatalf("alice on bob's tile: %+v", p)
	}
	o, err = open(alice, "apps/bob")
	if err != nil || !o.home.enc.encrypted {
		t.Fatalf("a fresh home of an encrypted home, prepared: %+v %v", o.home.enc, err)
	}
	o.launch = &sbxLaunch{}
	b, dir, release, err := m.homeBind(HomeDir(m.Root, "alice"), *o)
	if err != nil || b == nil || b.Mount == nil || b.Src != "" || b.Dst != HomeDir(m.Root, "alice") || dir == "" || o.launch.enc == nil {
		t.Fatalf("the bind of an encrypted person's tile home: %+v %q %v", b, dir, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "home")); err == nil {
		t.Fatal("a plaintext fresh home was made on the host for an encrypted home")
	}
	if _, err := os.Lstat(filepath.Join(dir, "meta.json")); err != nil {
		t.Fatalf("the layer's record (the tile, the answer) was not made: %v", err)
	}
	if got := f.tiles["alice"][filepath.Base(dir)]; got.ID == "" || !got.Seeded {
		t.Fatalf("the volume's record of the tile home: %+v", got)
	}
	if m.copies.live(dir) != 1 || f.live() != 1 {
		t.Fatalf("the session's count %d, leases %d", m.copies.live(dir), f.live())
	}
	release()
	release()
	if m.copies.live(dir) != 0 || f.live() != 0 {
		t.Fatalf("after the release: count %d, leases %d", m.copies.live(dir), f.live())
	}
	if v := m.HomeRule(alice, "apps/bob"); v == nil || v.Mode != HomeFresh || v.Encryption != HomeEncrypted {
		t.Fatalf("the rule shown before such a session: %+v", v)
	}
	// … while bob, whose home is plaintext, gets the fresh home's plan as before
	bobU := person("bob")
	bobU.User.Role = "user"
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	if v := m.HomeRule(bobU, "apps/alice"); v == nil || v.Mode != HomeFresh || strings.Contains(v.Why, "encrypted") || v.Encryption != HomeNotEncryptedYet {
		t.Fatalf("a plaintext home's fresh home, shown: %+v", v)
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
	b, dir, release, err := m.homeBind(homeDir, o)
	if err != nil || b == nil || b.Mount == nil || b.Src != "" || b.Dst != homeDir || dir != "" {
		t.Fatalf("the bind of an encrypted home: %+v %q %v", b, dir, err)
	}
	if o.launch.enc == nil || f.live() != 1 {
		t.Fatalf("the lease: %+v, %d live", o.launch.enc, f.live())
	}
	release()
	release() // (every path may call it)
	if f.live() != 0 {
		t.Fatalf("%d leases left after the sandbox went", f.live())
	}
	// judged encrypted as it was prepared, plaintext now: refused
	f.mu.Lock()
	f.look["alice"] = homestore.Home{Why: homestore.WhyOff}
	f.mu.Unlock()
	if b, _, _, err := m.homeBind(homeDir, o); err == nil || b != nil || !strings.Contains(err.Error(), "changed while this session was starting") {
		t.Fatalf("a home that stopped being encrypted mid-start: %+v %v", b, err)
	}
	if _, err := os.Lstat(homeDir); err == nil {
		t.Fatal("the plaintext home was made for it")
	}
	// a session the store was not asked about is not given a home
	o2 := o
	o2.home.enc = homeEnc{}
	if b, _, _, err := m.homeBind(homeDir, o2); err == nil || b != nil {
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
		_, _, release, err := m.homeBind(HomeDir(m.Root, "alice"), o)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	failSeed := true
	inner := m.seedRun
	m.seedRun = func(c confine.Cmd) error {
		_ = inner(c)
		if failSeed {
			return errors.New("the confined run failed")
		}
		return nil
	}
	// born now, the seed fails (a session that died after the birth, a
	// run that could not start): not marked — the next open seeds again
	f.created = true
	bind()
	if len(runs) != 1 || f.seeded["alice"] {
		t.Fatalf("a failed seed: %d runs, marked %v", len(runs), f.seeded["alice"])
	}
	failSeed = false
	bind()
	if len(runs) != 2 || !f.seeded["alice"] {
		t.Fatalf("the open after a failed seed: %d runs, marked %v — the home stays without its dotfiles", len(runs), f.seeded["alice"])
	}
	c := runs[1]
	if c.Argv[0] != "sh" || c.Argv[2] != seedScript("/home/new", "/skeleton", []string{".bashrc", ".zshrc"}) {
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
	bind() // marked: nothing runs
	if len(runs) != 2 {
		t.Fatalf("a home marked seeded was seeded again (%d runs)", len(runs))
	}
}

// The seeding script itself, run by a shell over a directory: only names
// that are not there are made — with the skeleton's bytes, mode 0644 — and
// a name that is there, a file someone is writing or a link, is neither
// truncated, replaced nor followed (the review's F9: `cat > "$f"` would
// have truncated a concurrent first session's file).
func TestEncHomeSeedScript(t *testing.T) {
	home, skel, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	for name, body := range map[string]string{".bashrc": "skel bash\n", ".zshrc": "skel zsh\n", ".bash_profile": "skel profile\n"} {
		if err := os.WriteFile(filepath.Join(skel, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// .zshrc: the person's own, being written; .bash_profile: a link out
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("MINE, half writ"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(elsewhere, "target")
	if err := os.WriteFile(target, []byte("not the home's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".bash_profile")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", seedScript(home, skel, []string{".bash_profile", ".bashrc", ".zshrc"})) // exec-ok: a test's own shell over its temp dirs
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the script: %v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".bashrc")); string(b) != "skel bash\n" {
		t.Fatalf(".bashrc: %q", b)
	}
	if fi, _ := os.Stat(filepath.Join(home, ".bashrc")); fi.Mode().Perm() != 0o644 {
		t.Fatalf(".bashrc's mode: %v", fi.Mode())
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".zshrc")); string(b) != "MINE, half writ" {
		t.Fatalf("the person's .zshrc was touched: %q", b)
	}
	if b, _ := os.ReadFile(target); string(b) != "not the home's" {
		t.Fatalf("the link was followed: %q", b)
	}
	ents, _ := os.ReadDir(home)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".xbin-seed.") {
			t.Fatalf("the run's own file was left: %s", e.Name())
		}
	}

	// a concurrent first session writes the name between the script's
	// look and its write: a cat that, run by the script, first makes the
	// name as that session would — the person's bytes stay
	shim := t.TempDir()
	if err := os.WriteFile(filepath.Join(shim, "cat"), []byte("#!/bin/sh\n[ -n \"$SEED_RACE\" ] && [ ! -e \"$SEED_RACE\" ] && printf THEIRS > \"$SEED_RACE\"\nexec /bin/cat \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skel, ".profile"), []byte("skel profile\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	race := exec.Command("/bin/sh", "-c", seedScript(home, skel, []string{".profile"})) // exec-ok: a test's own shell over its temp dirs
	race.Env = append(os.Environ(), "PATH="+shim+":"+os.Getenv("PATH"), "SEED_RACE="+filepath.Join(home, ".profile"))
	if out, err := race.CombinedOutput(); err != nil {
		t.Fatalf("the script, raced: %v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".profile")); string(b) != "THEIRS" {
		t.Fatalf("a name made between the script's look and its write was overwritten: %q", b)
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
		"bob":  {Why: homestore.WhyInUse, Says: "made before"},
		"erin": {Why: homestore.WhyInUse, Says: "being moved"},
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
}

// A new account's PLAINTEXT home is born through the store, under the
// account's lock — and refused, with nothing made, when the store says a
// volume appeared since the look (the review's F4); an existing one is
// not born again. And every look and open is pinned to the account the
// request was authenticated as (the review's F5): its record's uid and
// creation, from the request's own snapshot.
func TestEncHomePlainBirthAndPin(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/ws", func(x *homeTile) {})
	for _, id := range []string{"dave", "erin", "fred"} {
		tiles.admins[id] = true
	}
	f := &fakeHomes{look: map[string]homestore.Home{
		"dave": {Why: homestore.WhyNoVault, Says: "no vault passphrase", New: true},
		"erin": {Why: homestore.WhyInUse, Says: "made before"},
		"fred": {Why: homestore.WhyOff, Says: "switched off", New: true},
	}}
	m.Homes = f
	open := func(id string) error {
		p := adminPerson(id)
		p.User.UID, p.User.Created = strings.Repeat("c", 32), 1700000000
		o := m.openOptsFor(p, "apps/ws", "apps/ws", "", "", false)
		_, _, _, _, _, err := m.prepare(&o)
		return err
	}
	if err := open("dave"); err != nil {
		t.Fatal(err)
	}
	if err := open("erin"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.births, ",") != "dave/no-vault" {
		t.Fatalf("plaintext births: %v — only the new account's, with its reason", f.births)
	}
	for _, pin := range f.pins {
		if pin != (homestore.Pin{UID: strings.Repeat("c", 32), Created: 1700000000}) {
			t.Fatalf("a look not pinned to the request's account: %+v", pin)
		}
	}
	f.birthErr = errors.New("this account already has a home: homes/.enc holds fred.x for this account now")
	if err := open("fred"); err == nil || !strings.Contains(err.Error(), "fred.x") {
		t.Fatalf("a birth the store refused: %v", err)
	}
	if _, err := os.Lstat(HomeDir(m.Root, "fred")); err == nil {
		t.Fatal("a plaintext home was made after the store refused its birth")
	}
	if n := f.uses("fred"); n != 0 {
		// (a use left out would refuse every later move of fred's home: D256)
		t.Fatalf("a refused birth kept its plain use: %d", n)
	}
	// the root token has no record: no pin, and no birth through the store
	tok := auth.Principal{Owner: true, Via: "bearer"}
	if pinOf(tok) != (homestore.Pin{}) {
		t.Fatal("the root token has a pin")
	}
}

// A home encrypted with --dev's built-in key says so wherever it is called
// encrypted (the review's note (a)): the key is in xbin's source.
func TestEncHomeDevKeyIsSaid(t *testing.T) {
	if w, why := (homeEnc{decided: true, encrypted: true, devKey: true}).words(); w != HomeEncrypted || why != DevKeyWords || !strings.Contains(why, "protects nothing") {
		t.Fatalf("the dev key's words: %q %q", w, why)
	}
	if _, why := (homeEnc{decided: true, encrypted: true}).words(); why != "" {
		t.Fatalf("a real key's: %q", why)
	}
}

// covers D315 — the seeding script makes the directories a new home is
// born with first (0755), and what is at one of their names — a file, a
// link out — is neither touched nor followed.
func TestEncHomeSeedScriptDirs(t *testing.T) {
	home, skel, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".config"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(home, ".cache")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", seedScript(home, skel, nil)) // exec-ok: a test's own shell over its temp dirs
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the script: %v %s", err, out)
	}
	for _, d := range []string{".local", ".local/share", ".local/state"} {
		fi, err := os.Lstat(filepath.Join(home, d))
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o755 {
			t.Fatalf("%s: %v %v", d, fi, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".config")); string(b) != "a file" {
		t.Fatalf(".config: %q", b)
	}
	if fi, _ := os.Lstat(filepath.Join(home, ".cache")); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link at .cache was replaced")
	}
	if ents, _ := os.ReadDir(elsewhere); len(ents) != 0 {
		t.Fatalf("the link was followed: %v", ents)
	}
}
