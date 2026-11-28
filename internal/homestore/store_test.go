package homestore

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/vault"
)

// fakeHold is a hold that mounts nothing: MountOf hands out an open
// directory (a plain one, standing in for the home).
type fakeHold struct {
	spec   sandbox.HoldSpec
	key    string // what was on the volume's key pipe
	locked bool   // the lock it was given was flocked
	home   string
	done   chan struct{}
	once   sync.Once
	mounts atomic.Int32
	closed atomic.Bool
	stuck  atomic.Bool
	// tile overlays (tiles.go): mounted now (name → its directory), every
	// one added and dropped, and the errors AddOverlay/DropOverlay answer
	mu              sync.Mutex
	overlays        map[string]string
	added           []sandbox.HoldOverlay
	dropped         []string
	addErr, dropErr error
}

func (h *fakeHold) MountOf(name string) (*os.File, error) {
	select {
	case <-h.done:
		return nil, errors.New("the overlay's hold is gone")
	default:
	}
	if name != OwnOverlay {
		h.mu.Lock()
		dir, ok := h.overlays[name]
		h.mu.Unlock()
		if !ok {
			return nil, fmt.Errorf("this hold has no overlay %q", name)
		}
		h.mounts.Add(1)
		return os.Open(dir)
	}
	h.mounts.Add(1)
	return os.Open(h.home)
}

// AddOverlay "mounts" a tile's overlay: a directory beside the home.
func (h *fakeHold) AddOverlay(o sandbox.HoldOverlay) error {
	if err := o.Check(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.addErr != nil {
		return h.addErr
	}
	if _, ok := h.overlays[o.Name]; ok {
		return fmt.Errorf("overlay %s is already mounted", o.Name)
	}
	dir := filepath.Join(filepath.Dir(h.home), "overlay-"+o.Name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if h.overlays == nil {
		h.overlays = map[string]string{}
	}
	h.overlays[o.Name] = dir
	h.added = append(h.added, o)
	return nil
}

// DropOverlay "unmounts" one.
func (h *fakeHold) DropOverlay(name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dropErr != nil {
		return h.dropErr
	}
	if _, ok := h.overlays[name]; !ok {
		return fmt.Errorf("this hold has no overlay %q", name)
	}
	delete(h.overlays, name)
	h.dropped = append(h.dropped, name)
	return nil
}
func (h *fakeHold) Raw() (*os.File, error) { return h.MountOf(OwnOverlay) }
func (h *fakeHold) Done() <-chan struct{}  { return h.done }
func (h *fakeHold) End() error {
	h.closed.Store(true)
	if h.stuck.Load() { // a hold that will not die
		return errors.New("the hold's process 4242 did not end within 30s of being killed: it, or a process it started, may still be running")
	}
	h.once.Do(func() { close(h.done) })
	return nil
}

// die ends the hold as gocryptfs dying would: by itself.
func (h *fakeHold) die() { h.once.Do(func() { close(h.done) }) }

// fakes is a Store's stand-in for the sandbox: the holds it started and
// the volumes it created.
type fakes struct {
	mu      sync.Mutex
	holds   []*fakeHold
	inits   []string // cipher directories created
	startFn func(*fakeHold) error
}

func (f *fakes) all() []*fakeHold {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*fakeHold(nil), f.holds...)
}

// readKey reads what a key pipe holds.
func readKey(t testing.TB, k *os.File) string {
	if k == nil {
		return ""
	}
	b, err := io.ReadAll(k)
	if err != nil {
		t.Errorf("read the key pipe: %v", err)
	}
	return string(b)
}

// flocked reports whether f's lock is held (by f's own open file
// description: another descriptor of the same file cannot take it).
func flocked(f *os.File) bool {
	if f == nil {
		return false
	}
	other, err := os.Open(f.Name())
	if err != nil {
		return false
	}
	defer other.Close()
	return syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
}

// encEntries are the names under homes/.enc, xbind's own marker aside.
func encEntries(s *Store) []string {
	ents, _ := os.ReadDir(s.encRoot())
	var out []string
	for _, e := range ents {
		if e.Name() != encMarker {
			out = append(out, e.Name())
		}
	}
	return out
}

// acct is the test's account of an id: the id, and an instance that is
// the same for the same id (a second account of the id is acct2).
func acct(id string) Account { return Account{ID: id, Instance: instanceOf(id, 1)} }

// acct2 is ANOTHER account with the same id: one made after the first
// was deleted.
func acct2(id string) Account { return Account{ID: id, Instance: instanceOf(id, 2)} }

func instanceOf(id string, n int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("instance/%s/%d", id, n)))
	return hex.EncodeToString(sum[:16])
}

// ids are the accounts' ids.
func ids(as []Account) string {
	var out []string
	for _, a := range as {
		out = append(out, a.ID)
	}
	return fmt.Sprint(out)
}

// stateJSON is a state.json for a.
func stateJSON(a Account, state State) string {
	return fmt.Sprintf(`{"v":%d,"state":%q,"account":%q,"instance":%q,"since":1}`, stateVersion, state, a.ID, a.Instance)
}

// testDerive is a vault that is never sealed: a key per label.
func testDerive(label string) ([]byte, error) {
	sum := sha256.Sum256([]byte("test-dek/" + label))
	return sum[:], nil
}

func wantPassword(label string) string {
	k, _ := testDerive(label)
	return base64.RawStdEncoding.EncodeToString(k) + "\n"
}

// patchedBin is a stand-in for xbin's gocryptfs: it lists the mode.
func patchedBin(t testing.TB) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gocryptfs")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho '  --xbin-fuse-fd  Serve an inherited FUSE fd'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// newTestStore is a Store over a new workspace whose sandbox is faked.
func newTestStore(t testing.TB, mod func(*Options)) (*Store, *fakes) {
	t.Helper()
	o := Options{Root: t.TempDir(), Gocryptfs: patchedBin(t), Derive: testDerive, Isolated: true}
	if mod != nil {
		mod(&o)
	}
	s := New(o)
	f := &fakes{}
	s.start = func(hs sandbox.HoldSpec, ho sandbox.HoldOptions) (hold, error) {
		h := &fakeHold{spec: hs, done: make(chan struct{}), key: readKey(t, hs.Volume.Key), locked: flocked(ho.Lock), home: t.TempDir()}
		f.mu.Lock()
		fn := f.startFn
		f.mu.Unlock()
		if fn != nil {
			if err := fn(h); err != nil {
				return nil, err
			}
		}
		f.mu.Lock()
		f.holds = append(f.holds, h)
		f.mu.Unlock()
		return h, nil
	}
	s.initVolume = func(v sandbox.HoldVolume, _ sandbox.HoldOptions) error {
		if readKey(t, v.Key) == "" {
			return errors.New("no key")
		}
		for _, name := range []string{volumeConf, volumeIV} {
			if err := os.WriteFile(filepath.Join(v.Cipher, name), []byte("{}"), 0o400); err != nil {
				return err
			}
		}
		f.mu.Lock()
		f.inits = append(f.inits, v.Cipher)
		f.mu.Unlock()
		return nil
	}
	// available, as a probe that passed would have said (the probe's own
	// test runs it: Probe)
	s.probe = probeState{ran: true, swept: true}
	t.Cleanup(func() { _ = s.Close() })
	return s, f
}

// tree lists every entry under dir with its type, mode and content digest.
func tree(t testing.TB, dir string) string {
	t.Helper()
	var lines []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			lines = append(lines, p+" ERR "+err.Error())
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		fi, _ := d.Info()
		line := rel + " " + fi.Mode().String()
		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			sum := sha256.Sum256(b)
			line += " " + hex.EncodeToString(sum[:6])
		}
		if d.Type()&fs.ModeSymlink != 0 {
			to, _ := os.Readlink(p)
			line += " -> " + to
		}
		lines = append(lines, line)
		return nil
	})
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func mustMkdir(t testing.TB, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t testing.TB, p, body string) {
	t.Helper()
	mustMkdir(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A home's state: nothing there, and nothing recorded, is plain; anything
// under homes/.enc that cannot be relied on is refused — never a guess.
func TestStateOf(t *testing.T) {
	s, _ := newTestStore(t, nil)
	u := acct("u")
	if st, err := s.StateOf(acct("alice")); err != nil || st != StatePlain {
		t.Fatalf("no directory: %q %v", st, err)
	}
	for _, id := range []string{"owner", "", ".enc", ".probe-1", "a/b", "..", "ali ce", strings.Repeat("a", 65)} {
		if _, err := s.StateOf(Account{ID: id, Instance: u.Instance}); !errors.Is(err, ErrNotAnAccount) {
			t.Errorf("StateOf(%q): %v, want ErrNotAnAccount", id, err)
		}
	}
	// an ACCOUNT without an instance is refused — never "not an account",
	// which the terminals read as "the plaintext home": its record may have
	// lost the instance its encrypted home is keyed by. Never a volume keyed
	// by the id alone either
	for _, inst := range []string{"", "0123", strings.Repeat("g", 32), strings.Repeat("A", 32), strings.Repeat("0", 33)} {
		_, err := s.StateOf(Account{ID: "alice", Instance: inst})
		if !errors.Is(err, ErrStateUnreadable) || errors.Is(err, ErrNotAnAccount) || errors.Is(err, ErrHomeDetached) || !strings.Contains(err.Error(), "no instance") {
			t.Errorf("StateOf(alice, instance %q): %v", inst, err)
		}
	}
	for _, c := range []struct {
		name  string
		setup func(dir string)
		want  State  // "" = refused
		says  string // in the refusal
	}{
		{"encrypted", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(u, StateEncrypted))
			mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		}, StateEncrypted, ""},
		{"migrating", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(u, StateMigrating))
		}, StateMigrating, ""},
		{"no state file", func(dir string) { mustMkdir(t, filepath.Join(dir, volumeDir)) }, "", "without its state.json"},
		{"an empty directory", func(dir string) { mustMkdir(t, dir) }, "", "without its state.json"},
		{"a corrupt state file", func(dir string) { mustWrite(t, filepath.Join(dir, stateName), `{"v":1,"state":"encr`) }, "", "unexpected end"},
		{"an empty state file", func(dir string) { mustWrite(t, filepath.Join(dir, stateName), ``) }, "", "state.json"},
		{"a state it does not know", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(u, "archived"))
		}, "", `state "archived"`},
		{"state plain written down", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(u, StatePlain))
		}, "", `state "plain"`},
		{"a newer format", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), strings.Replace(stateJSON(u, StateEncrypted), `"v":1`, `"v":2`, 1))
		}, "", "format 2"},
		{"no format", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), strings.Replace(stateJSON(u, StateEncrypted), `"v":1,`, ``, 1))
		}, "", "format 0"},
		{"another account's", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(Account{ID: "bob", Instance: u.Instance}, StateEncrypted))
			mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		}, "", `"bob"'s home`},
		{"another instance's: a directory renamed to pass for this account's", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(acct2("u"), StateEncrypted))
			mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		}, "", "a kept home of a deleted account"},
		{"encrypted without a volume", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(u, StateEncrypted))
			mustMkdir(t, filepath.Join(dir, volumeDir))
		}, "", "holds no volume"},
		{"a link where the directory is", func(dir string) {
			real := filepath.Join(filepath.Dir(dir), ".elsewhere")
			mustWrite(t, filepath.Join(real, stateName), stateJSON(u, StateEncrypted))
			mustWrite(t, filepath.Join(real, volumeDir, volumeConf), "{}")
			if err := os.Symlink(real, dir); err != nil {
				t.Fatal(err)
			}
		}, "", "is not a directory"},
		{"a file where the directory is", func(dir string) { mustWrite(t, dir, "x") }, "", "is not a directory"},
		{"an unreadable state file", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), stateJSON(u, StateEncrypted))
			_ = os.Chmod(filepath.Join(dir, stateName), 0)
		}, "", "permission denied"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.says == "permission denied" && os.Getuid() == 0 {
				t.Skip("root reads everything")
			}
			s, f := newTestStore(t, nil)
			dir := s.dir(u)
			mustMkdir(t, filepath.Dir(dir))
			c.setup(dir)
			before := tree(t, filepath.Join(s.o.Root, "homes"))
			st, err := s.StateOf(u)
			if c.want != "" {
				if err != nil || st != c.want {
					t.Fatalf("state %q, err %v; want %q", st, err, c.want)
				}
				return
			}
			if !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("state %q, err %v; want a refusal that says %q", st, err, c.says)
			}
			// … and neither an open nor a creation gets past it, or changes anything
			if l, err := s.Acquire(u); err == nil || !errors.Is(err, ErrStateUnreadable) {
				if l != nil {
					l.Release()
				}
				t.Fatalf("Acquire over an unreadable state: %v", err)
			}
			if err := s.Create(u); !errors.Is(err, ErrHomeExists) {
				t.Fatalf("Create over an unreadable state: %v", err)
			}
			if len(f.all()) != 0 || len(f.inits) != 0 {
				t.Fatalf("a hold was started (%d) or a volume created (%d)", len(f.all()), len(f.inits))
			}
			if now := tree(t, filepath.Join(s.o.Root, "homes")); now != before {
				t.Fatalf("homes/ changed:\n%s\nwas:\n%s", now, before)
			}
			if _, err := os.Lstat(s.recordPath()); err == nil {
				t.Fatal("a home that could not be read was written into xbind's record")
			}
		})
	}
}

// xbind's record, and homes/ itself (the review's M3). "Plain" is answered
// only when neither the volume nor the record exists: a person whose home
// is encrypted is never taken for one who has none because homes/ is on a
// disk that is not mounted.
func TestRecordAndHomes(t *testing.T) {
	alice := acct("alice")
	// world is a workspace whose homes/ is a link to "another disk".
	world := func(t *testing.T) (s *Store, f *fakes, disk string) {
		s, f = newTestStore(t, nil)
		disk = filepath.Join(t.TempDir(), "disk")
		mustMkdir(t, disk)
		if err := os.Symlink(disk, filepath.Join(s.o.Root, "homes")); err != nil {
			t.Fatal(err)
		}
		s.homes = s.homesNow() // (as New would have seen it at boot)
		if err := s.Create(alice); err != nil {
			t.Fatal(err)
		}
		return s, f, disk
	}
	// refused is: alice's home cannot be judged — not plain — and nothing
	// is opened, created or made on the root disk for her.
	refused := func(t *testing.T, s *Store, f *fakes, says string) {
		t.Helper()
		holds, inits := len(f.all()), len(f.inits)
		st, err := s.StateOf(alice)
		if !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), says) {
			t.Fatalf("StateOf: %q, %v; want a refusal that says %q", st, err, says)
		}
		if st == StatePlain {
			t.Fatal("an encrypted home was answered PLAIN: an empty plaintext home would be made for its person")
		}
		if _, err := s.Acquire(alice); !errors.Is(err, ErrStateUnreadable) {
			t.Fatalf("Acquire: %v", err)
		}
		if err := s.Create(alice); !errors.Is(err, ErrHomeExists) {
			t.Fatalf("Create: %v — a new, empty volume in the place of one that is only out of sight", err)
		}
		if len(f.all()) != holds || len(f.inits) != inits {
			t.Fatal("a hold was started or a volume created")
		}
	}

	t.Run("the record is written when a home is born", func(t *testing.T) {
		s, _, _ := world(t)
		rec, err := s.readRecord()
		e, ok := rec.Homes[alice.volume()]
		if err != nil || !ok || e.Account != "alice" || e.Instance != alice.Instance || !e.Born || e.Since == 0 {
			t.Fatalf("the record: %+v %v", rec, err)
		}
		if !strings.HasPrefix(s.recordPath(), filepath.Join(s.o.Root, "data")+string(filepath.Separator)) {
			t.Fatalf("the record is at %s: not in xbind's data directory, outside homes/", s.recordPath())
		}
		if fi, _ := os.Stat(s.recordPath()); fi.Mode().Perm() != 0o600 {
			t.Errorf("the record is mode %o", fi.Mode().Perm())
		}
		if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
			t.Fatalf("%q %v", st, err)
		}
		// someone with neither: plain
		if st, err := s.StateOf(acct("bob")); err != nil || st != StatePlain {
			t.Fatalf("an account with no volume and no record: %q %v", st, err)
		}
	})
	t.Run("the disk is not mounted: the link dangles (after a restart)", func(t *testing.T) {
		s, f, disk := world(t)
		if err := os.Rename(disk, disk+".unmounted"); err != nil {
			t.Fatal(err)
		}
		s2 := New(s.o) // a restart: homes/ resolves to nothing at boot
		s2.start, s2.initVolume, s2.probe = s.start, s.initVolume, probeState{ran: true, swept: true}
		refused(t, s2, f, "homes/ is a link to a directory that is not there")
		if ents, _ := os.ReadDir(s.o.Root); len(ents) != 2 { // data, homes (the link)
			t.Fatalf("something was made in the workspace: %v", ents)
		}
		// … and so is everybody else: a new person is not "without a home yet"
		if _, err := s2.StateOf(acct("bob")); !errors.Is(err, ErrStateUnreadable) {
			t.Fatalf("a new account behind a dangling homes/: %v", err)
		}
	})
	// D(1): the record is LOST as well (a data/ restored from before it,
	// or never backed up) and homes/ is a link that dangles at boot: there
	// is nothing to say who had an encrypted home — and nothing is "not
	// there yet" behind a link that leads nowhere. Everybody is refused.
	t.Run("the record lost AND the link dangling at boot", func(t *testing.T) {
		s, f, disk := world(t)
		if err := os.Rename(disk, disk+".unmounted"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(s.o.Root, "data"), filepath.Join(s.o.Root, "data.lost")); err != nil { // (the test's own move)
			t.Fatal(err)
		}
		s2 := New(s.o)
		s2.start, s2.initVolume, s2.probe = s.start, s.initVolume, probeState{ran: true, swept: true}
		for _, a := range []Account{alice, acct("bob")} {
			st, err := s2.StateOf(a)
			if !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), "is the disk it is on mounted") {
				t.Fatalf("%s with the record lost and homes/ dangling: %q %v — answered without anything to go by", a.ID, st, err)
			}
			if err := s2.Create(a); err == nil {
				t.Fatalf("a home was made for %s behind a dangling homes/", a.ID)
			}
		}
		s2.probe = probeState{swept: true}
		if err := s2.Probe(); err == nil || !strings.Contains(err.Error(), "is the disk it is on mounted") {
			t.Fatalf("the probe behind a dangling homes/: %v", err)
		}
		if len(f.all()) != 0 {
			t.Fatal("a hold was started")
		}
		if ents, _ := os.ReadDir(s.o.Root); len(ents) != 2 { // data.lost, homes (the link)
			t.Fatalf("something was made in the workspace: %v", ents)
		}
	})
	// The residual, said in the plan: the record lost and a homes/ that is
	// there with no .enc cannot be told from a workspace that never had an
	// encrypted home. It answers plain — the record has to be in every
	// backup of data/.
	t.Run("the record lost and homes/ present without .enc: plain (the residual)", func(t *testing.T) {
		s, _, disk := world(t)
		if err := os.Rename(disk, disk+".unmounted"); err != nil {
			t.Fatal(err)
		}
		mustMkdir(t, disk)
		if err := os.Rename(filepath.Join(s.o.Root, "data"), filepath.Join(s.o.Root, "data.lost")); err != nil {
			t.Fatal(err)
		}
		s2 := New(s.o)
		if st, err := s2.StateOf(alice); err != nil || st != StatePlain {
			t.Fatalf("%q %v — this cell is plain by decision: nothing on this workspace says otherwise", st, err)
		}
	})
	t.Run("the disk is not mounted: an empty mount point (after a restart)", func(t *testing.T) {
		s, f, disk := world(t)
		if err := os.Rename(disk, disk+".unmounted"); err != nil {
			t.Fatal(err)
		}
		mustMkdir(t, disk) // the bare mount point
		s2 := New(s.o)
		s2.start, s2.initVolume, s2.probe = s.start, s.initVolume, probeState{ran: true, swept: true}
		refused(t, s2, f, "homes/ is not the disk it was")
		// everybody: a new person's empty plaintext home would sit where the real homes come back
		if _, err := s2.StateOf(acct("bob")); !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), "homes/ is not the disk it was") {
			t.Fatalf("a new account on a bare mount point: %v", err)
		}
		if err := s2.Create(acct("bob")); err == nil {
			t.Fatal("a home was made on a bare mount point")
		}
		// the probe does not make a .enc of its own there (which would hide it)
		s2.probe = probeState{swept: true}
		if err := s2.Probe(); err == nil || !strings.Contains(err.Error(), "homes/ is not the disk it was") {
			t.Fatalf("the probe on a bare mount point: %v", err)
		}
		if ents, _ := os.ReadDir(disk); len(ents) != 0 {
			t.Fatalf("something was made under the bare mount point: %v", ents)
		}
	})
	t.Run("homes/ changes under a running xbind", func(t *testing.T) {
		s, f, disk := world(t)
		if err := os.Rename(disk, disk+".unmounted"); err != nil {
			t.Fatal(err)
		}
		mustMkdir(t, disk)
		refused(t, s, f, "is not the directory it was when xbind started")
		if _, err := s.StateOf(alice); !strings.Contains(err.Error(), "restart xbind") {
			t.Fatalf("the refusal does not say what ends it: %v", err)
		}
		// … for everybody: a new person is not given a home in the wrong place either
		if _, err := s.StateOf(acct("bob")); !errors.Is(err, ErrStateUnreadable) {
			t.Fatalf("a new account while homes/ is another directory: %v", err)
		}
		if err := s.Create(acct("bob")); err == nil {
			t.Fatal("a home was created in a homes/ that is not the one xbind started with")
		}
		// back: as before, without a restart
		if err := os.Remove(disk); err != nil { // (the test's own, empty)
			t.Fatal(err)
		}
		if err := os.Rename(disk+".unmounted", disk); err != nil {
			t.Fatal(err)
		}
		if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
			t.Fatalf("once homes/ is back: %q %v", st, err)
		}
	})
	t.Run("the record is lost, the volume is there", func(t *testing.T) {
		s, _, _ := world(t)
		if err := os.Rename(s.recordPath(), s.recordPath()+".lost"); err != nil { // (the test's own move)
			t.Fatal(err)
		}
		if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
			t.Fatalf("%q %v", st, err)
		}
		if _, ok, err := s.recorded(alice); !ok || err != nil {
			t.Fatalf("the record did not follow the volume: %v %v", ok, err)
		}
	})
	t.Run("the record cannot be read", func(t *testing.T) {
		s, f, disk := world(t)
		good, _ := os.ReadFile(s.recordPath())
		if err := os.WriteFile(s.recordPath(), []byte(`{"v":1,"homes":{"ali`), 0o600); err != nil {
			t.Fatal(err)
		}
		// with her volume there she is served (the volume says what it is) …
		if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
			t.Fatalf("a volume beside an unreadable record: %q %v", st, err)
		}
		// … and the DISK answers for everybody else: homes/.enc is there as
		// xbind made it and holds no volume for bob, so his home is plain —
		// a plaintext home is not refused over a file that concerns other
		// people's. The record's trouble stands as a problem an admin sees.
		if st, err := s.StateOf(acct("bob")); err != nil || st != StatePlain {
			t.Fatalf("an account with no volume, under an unreadable record and a marked homes/.enc: %q %v", st, err)
		}
		if ps := s.Problems(); len(ps) != 1 || !strings.Contains(ps[0], "cannot be read") || !strings.Contains(ps[0], s.recordPath()) {
			t.Fatalf("the standing problem: %q", ps)
		}
		// a homes/.enc that does NOT carry xbind's marker answers nothing
		marker := filepath.Join(s.encRoot(), encMarker)
		if err := os.Rename(marker, marker+".away"); err != nil { // (the test's own move)
			t.Fatal(err)
		}
		if st, err := s.StateOf(acct("bob")); !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), "cannot be read") {
			t.Fatalf("under an unreadable record and an unmarked homes/.enc: %q %v", st, err)
		}
		if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
			t.Fatalf("her volume is still what it says: %q %v", st, err)
		}
		if err := os.Rename(marker+".away", marker); err != nil {
			t.Fatal(err)
		}
		// the record is there (unreadable) and homes/.enc is not: the homes
		// disk is not what it was — everybody is refused
		if err := os.Rename(disk, disk+".unmounted"); err != nil {
			t.Fatal(err)
		}
		mustMkdir(t, disk)
		s2 := New(s.o)
		s2.start, s2.initVolume, s2.probe = s.start, s.initVolume, probeState{ran: true, swept: true}
		refused(t, s2, f, "homes/ is not the disk it was")
		if _, err := s2.StateOf(acct("bob")); !errors.Is(err, ErrStateUnreadable) {
			t.Fatalf("bob with the record unreadable and homes/.enc gone: %v", err)
		}
		// the unreadable record is never rewritten from nothing — not by a
		// refusal, and not by the writer itself if it were ever reached
		if err := s.record(acct("zed"), stateFile{State: StateEncrypted, Since: 1}); err == nil {
			t.Fatal("an entry was written into a record that cannot be read")
		}
		if b, _ := os.ReadFile(s.recordPath()); string(b) != `{"v":1,"homes":{"ali` {
			t.Fatalf("an unreadable record was rewritten: %q (it held %q)", b, good)
		}
	})
}

// An account's INSTANCE. A deleted account's volume is kept, and an
// account made later under the same id is another account: it does not
// find the old volume, derives another key, gets a volume of its own
// beside it — and is refused a directory renamed to pass for its own.
func TestAccountInstances(t *testing.T) {
	first, second := acct("alice"), acct2("alice")
	// (the users store's tombstone: the first alice was deleted)
	deleted := func(o *Options) {
		o.Retired = func(id, instance string) bool { return id == first.ID && instance == first.Instance }
	}
	s, f := newTestStore(t, deleted)
	if first.volume() == second.volume() || keyLabel(first) == keyLabel(second) {
		t.Fatalf("two accounts of one id share a name or a key label: %s %s", first.volume(), keyLabel(first))
	}
	if err := s.Create(first); err != nil {
		t.Fatal(err)
	}
	l1, err := s.Acquire(first)
	if err != nil {
		t.Fatal(err)
	}
	old := tree(t, s.dir(first))

	// the id's first account is deleted; another is made under the same id
	if st, err := s.StateOf(second); err != nil || st != StatePlain {
		t.Fatalf("the new account's home: %q %v — it has none yet", st, err)
	}
	if _, err := s.Acquire(second); !errors.Is(err, ErrNotEncrypted) {
		t.Fatalf("the new account opening a home: %v", err)
	}
	if kept := s.Kept(second); len(kept) != 1 || kept[0] != first.volume() {
		t.Fatalf("the homes kept from earlier accounts of the id: %v", kept)
	}
	if kept := s.Kept(first); len(kept) != 0 {
		t.Fatalf("the first account's kept list: %v", kept)
	}
	// its home is born beside the old one, under a name of its own
	if err := s.Create(second); err != nil {
		t.Fatalf("the new account's home: %v", err)
	}
	l2, err := s.Acquire(second)
	if err != nil {
		t.Fatal(err)
	}
	holds := f.all()
	if len(holds) != 2 {
		t.Fatalf("%d holds", len(holds))
	}
	if holds[0].spec.Volume.Cipher == holds[1].spec.Volume.Cipher || holds[0].key == holds[1].key {
		t.Fatal("the two accounts share a volume or a key")
	}
	if holds[1].key != wantPassword(keyLabel(second)) || holds[0].key != wantPassword(keyLabel(first)) {
		t.Fatalf("keys: %q %q", holds[0].key, holds[1].key)
	}
	if !strings.Contains(holds[1].spec.Volume.Cipher, second.volume()) || strings.Contains(holds[1].spec.Volume.Cipher, first.Instance) {
		t.Fatalf("the new account's hold serves %s", holds[1].spec.Volume.Cipher)
	}
	if now := tree(t, s.dir(first)); now != old {
		t.Fatalf("the deleted account's volume was touched:\n%s\nwas:\n%s", now, old)
	}
	l1.Release()
	l2.Release()

	// a directory renamed to pass for the new account's: refused, not opened
	t.Run("a renamed directory", func(t *testing.T) {
		s, f := newTestStore(t, deleted)
		if err := s.Create(first); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(s.dir(first), s.dir(second)); err != nil { // (somebody's hand)
			t.Fatal(err)
		}
		before := tree(t, s.dir(second))
		for name, try := range map[string]func() error{
			"StateOf": func() error { _, err := s.StateOf(second); return err },
			"Acquire": func() error { _, err := s.Acquire(second); return err },
		} {
			if err := try(); !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), "a kept home of a deleted account") {
				t.Errorf("%s of a home that belongs to another account of the id: %v", name, err)
			}
		}
		if err := s.Create(second); !errors.Is(err, ErrHomeExists) {
			t.Errorf("Create over it: %v", err)
		}
		if len(f.all()) != 0 {
			t.Fatal("a hold was started on another account's volume")
		}
		if now := tree(t, s.dir(second)); now != before {
			t.Fatal("the kept volume was changed")
		}
	})
}

// Create: an account with no home gets a volume whose state says so, by
// one rename; every other case is refused and changes nothing; a creation
// that fails leaves nothing behind and touches nothing else.
func TestCreate(t *testing.T) {
	s, f := newTestStore(t, nil)
	homes := filepath.Join(s.o.Root, "homes")
	alice, carol := acct("alice"), acct("carol")
	// someone else's homes, of every kind: none of it may change
	mustWrite(t, filepath.Join(homes, "bob", ".bashrc"), "bob's")
	mustWrite(t, filepath.Join(homes, "owner", ".claude", "settings.json"), "{}")
	mustWrite(t, filepath.Join(s.dir(carol), stateName), stateJSON(carol, StateEncrypted))
	mustWrite(t, filepath.Join(s.dir(carol), volumeDir, volumeConf), "carol's")
	mustWrite(t, filepath.Join(s.o.Root, "data", "home-copies", "bob", "hc_1", "meta.json"), "{}")
	s.homes = s.homesNow()
	others := func() string {
		return tree(t, filepath.Join(homes, "bob")) + tree(t, filepath.Join(homes, "owner")) + tree(t, s.dir(carol)) + tree(t, filepath.Join(s.o.Root, "data", "home-copies"))
	}
	before := others()

	if err := s.Create(alice); err != nil {
		t.Fatalf("create: %v", err)
	}
	if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
		t.Fatalf("after Create: %q %v", st, err)
	}
	st, err := readState(s.dir(alice), alice)
	if err != nil || !st.Born || st.Account != "alice" || st.Instance != alice.Instance || st.Since == 0 || st.V != stateVersion {
		t.Fatalf("the state written: %+v %v", st, err)
	}
	if filepath.Base(s.dir(alice)) != "alice."+alice.Instance {
		t.Fatalf("the volume's directory is %s: not named by the account's id and instance", s.dir(alice))
	}
	for _, name := range []string{stateName, lockName, filepath.Join(volumeDir, volumeConf)} {
		if fi, err := os.Lstat(filepath.Join(s.dir(alice), name)); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(s.dir(alice), newMarker)); err == nil {
		t.Fatal("a named volume holds the marker of an unfinished creation")
	}
	if fi, _ := os.Stat(s.dir(alice)); fi.Mode().Perm() != 0o700 {
		t.Errorf("the home's directory is mode %o", fi.Mode().Perm())
	}
	if _, err := os.Lstat(s.plainHome(alice)); err == nil {
		t.Fatal("a plaintext home was made for a home born encrypted")
	}
	if ents := encEntries(s); len(ents) != 2 {
		t.Fatalf("homes/.enc holds %v: a work directory was left", ents)
	}
	if there, marked := s.encState(); !there || !marked {
		t.Fatal("the homes/.enc xbind made does not carry its marker")
	}
	if len(f.inits) != 1 || !strings.Contains(f.inits[0], newPrefix+alice.volume()+"-") {
		t.Fatalf("the volume was created at %v: not beside its place", f.inits)
	}

	// refused, and nothing changes
	homesBefore := tree(t, homes)
	for _, c := range []struct {
		a    Account
		want error
		says string
	}{
		{alice, ErrHomeExists, "its state is encrypted"},
		{carol, ErrHomeExists, "its state is encrypted"},
		{acct("bob"), ErrHomeExists, "it is migrated, not replaced"},
		{acct("owner"), ErrNotAnAccount, "the owner key has no account"},
		{acct("../x"), ErrNotAnAccount, "not a plain account id"},
		{Account{ID: "frank"}, ErrStateUnreadable, "no instance"},
	} {
		err := s.Create(c.a)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("Create(%q): %v, want %v saying %q", c.a.ID, err, c.want, c.says)
		}
	}
	// a link where the plaintext home would be is a home too
	if err := os.Symlink("/nonexistent", filepath.Join(homes, "dave")); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(acct("dave")); !errors.Is(err, ErrHomeExists) {
		t.Errorf("Create over a dangling link: %v", err)
	}
	_ = os.Remove(filepath.Join(homes, "dave"))
	if now := tree(t, homes); now != homesBefore {
		t.Fatalf("a refused Create changed homes/:\n%s\nwas:\n%s", now, homesBefore)
	}
	if len(f.inits) != 1 {
		t.Fatalf("a refused Create created a volume: %v", f.inits)
	}

	// a creation that fails: nothing of it is left, nothing else is touched
	erin := acct("erin")
	fail := errors.New("gocryptfs -init: no space left on device")
	inner := s.initVolume
	s.initVolume = func(v sandbox.HoldVolume, o sandbox.HoldOptions) error {
		_ = inner(v, o) // it got as far as writing the volume's files
		return fail
	}
	if err := s.Create(erin); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Fatalf("a failed creation: %v", err)
	}
	if st, err := s.StateOf(erin); err != nil || st != StatePlain {
		t.Fatalf("after a failed creation: %q %v", st, err)
	}
	if now := tree(t, homes); now != homesBefore {
		t.Fatalf("a failed Create left something:\n%s\nwas:\n%s", now, homesBefore)
	}
	if _, ok, _ := s.recorded(erin); ok {
		t.Fatal("a creation that failed was written into xbind's record")
	}
	// … and one whose directory holds something unexpected is left, whole
	s.initVolume = func(v sandbox.HoldVolume, o sandbox.HoldOptions) error {
		_ = inner(v, o)
		mustWrite(t, filepath.Join(v.Cipher, "something-else"), "not ours to judge")
		return fail
	}
	if err := s.Create(erin); err == nil {
		t.Fatal("a failed creation succeeded")
	}
	left, _ := filepath.Glob(filepath.Join(homes, encDir, newPrefix+erin.volume()+"-*", volumeDir, "something-else"))
	if len(left) != 1 {
		t.Fatalf("a directory with an unexpected file in it was removed (found %v)", left)
	}
	s.initVolume = inner

	// sealed: no home is created, and the refusal says why
	sealed, _ := newTestStore(t, func(o *Options) {
		o.Derive = func(string) ([]byte, error) { return nil, vault.ErrSealed }
	})
	if err := sealed.Create(alice); !IsSealed(err) || !errors.Is(err, vault.ErrSealed) {
		t.Fatalf("Create while sealed: %v", err)
	}
	if _, err := os.Lstat(sealed.encRoot()); err == nil {
		if ents, _ := os.ReadDir(sealed.encRoot()); len(ents) != 0 {
			t.Fatalf("Create while sealed left %v", ents)
		}
	}
	if now := others(); now != before {
		t.Fatalf("other people's homes changed:\n%s\nwas:\n%s", now, before)
	}
}

// What an open hands the hold: the key derived under the home's own
// label, on a pipe; the volume's lock, taken; the volume's own paths.
func TestAcquireKeyAndLock(t *testing.T) {
	var derived [][]byte
	var labels []string
	s, f := newTestStore(t, func(o *Options) {
		o.Derive = func(label string) ([]byte, error) {
			k, _ := testDerive(label)
			derived = append(derived, k)
			labels = append(labels, label)
			return k, nil
		}
	})
	alice, bob := acct("alice"), acct("bob")
	for _, a := range []Account{alice, bob} {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	la, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer la.Release()
	lb, err := s.Acquire(bob)
	if err != nil {
		t.Fatal(err)
	}
	defer lb.Release()
	holds := f.all()
	if len(holds) != 2 {
		t.Fatalf("%d holds", len(holds))
	}
	a, b := holds[0], holds[1]
	if a.key != wantPassword("home:alice:"+alice.Instance) || b.key != wantPassword("home:bob:"+bob.Instance) || a.key == b.key {
		t.Fatalf("the keys handed over: %q %q", a.key, b.key)
	}
	for _, l := range labels {
		if !strings.HasPrefix(l, "home:") || strings.Count(l, ":") != 2 {
			t.Errorf("a key was derived under %q: not a home's own label of id and instance", l)
		}
	}
	// the derived subkeys were overwritten (the password's own bytes are
	// the Store's, overwritten by keyPipe)
	for i, k := range derived {
		for _, c := range k {
			if c != 0 {
				t.Fatalf("derived key %d (%s) was not overwritten", i, labels[i])
			}
		}
	}
	if !a.locked {
		t.Error("the hold was started without the volume's lock taken")
	}
	v := a.spec.Volume
	if v.Cipher != filepath.Join(s.o.Root, "homes", ".enc", "alice."+alice.Instance, "vol") || v.Bin != s.o.Gocryptfs || v.Init {
		t.Errorf("the volume: %+v", v)
	}
	if len(a.spec.Overlays) != 1 || a.spec.Overlays[0] != (sandbox.HoldOverlay{Name: "own", Upper: "home", Work: "work", Mode: 0o700}) {
		t.Errorf("the overlays: %+v — the home is an EMPTY lower with the volume as its upper", a.spec.Overlays)
	}
	if a.spec.Lower != "" || a.spec.Upper != "" || a.spec.Fuse != "" {
		t.Errorf("host paths in a home's hold: %+v", a.spec)
	}
	m, err := la.Mount()
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
}

// A home's raw volume is reached through a confined run and no other way:
// the lease gives it to internal/confine alone.
func TestRawVolumeIsConfinesAlone(t *testing.T) {
	s, _ := newTestStore(t, nil)
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	// the token any package can write is not confine's
	if f, err := l.RawVolume(confine.RawToken{}); err == nil {
		f.Close()
		t.Fatal("a caller that is not internal/confine was handed a home's raw volume")
	} else if !strings.Contains(err.Error(), "confined run") {
		t.Fatalf("the refusal: %v", err)
	}
	b, done, err := confine.MountedVolume(l, "/mnt/home-volume", true)
	if err != nil {
		t.Fatalf("through confine: %v", err)
	}
	defer done()
	if b.Mount == nil || b.Dst != "/mnt/home-volume" || !b.RO || b.Src != "" {
		t.Fatalf("the bind: %+v — a mount to attach, with no source path", b)
	}
}

// Every refusal says why, starts nothing, and never leads to the
// plaintext home.
func TestAcquireRefusals(t *testing.T) {
	alice := acct("alice")
	t.Run("not encrypted", func(t *testing.T) {
		s, f := newTestStore(t, nil)
		mustWrite(t, filepath.Join(s.plainHome(alice), ".bashrc"), "x")
		s.homes = s.homesNow()
		if _, err := s.Acquire(alice); !errors.Is(err, ErrNotEncrypted) {
			t.Fatalf("a plaintext home: %v", err)
		}
		bob := acct("bob")
		mustWrite(t, filepath.Join(s.dir(bob), stateName), stateJSON(bob, StateMigrating))
		if _, err := s.Acquire(bob); !errors.Is(err, ErrNotEncrypted) || !strings.Contains(err.Error(), "migrating") {
			t.Fatalf("a migrating home: %v", err)
		}
		if _, err := s.Acquire(acct("owner")); !errors.Is(err, ErrNotAnAccount) {
			t.Fatalf("the owner key: %v", err)
		}
		if len(f.all()) != 0 {
			t.Fatal("a hold was started")
		}
	})
	t.Run("the vault is sealed", func(t *testing.T) {
		sealed := false
		s, f := newTestStore(t, func(o *Options) {
			o.Derive = func(l string) ([]byte, error) {
				if sealed {
					return nil, vault.ErrSealed
				}
				return testDerive(l)
			}
		})
		if err := s.Create(alice); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(s.plainHome(alice), "kept-original"), "must not be opened")
		sealed = true
		_, err := s.Acquire(alice)
		if !IsSealed(err) || !errors.Is(err, vault.ErrSealed) {
			t.Fatalf("sealed: %v", err)
		}
		for _, want := range []string{"the vault is sealed", "an admin has to unseal it", "your home is encrypted with it"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal %q does not say %q", err, want)
			}
		}
		if len(f.all()) != 0 {
			t.Fatal("a hold was started while sealed")
		}
		// the lock was let go: the next open is not "still held"
		sealed = false
		l, err := s.Acquire(alice)
		if err != nil {
			t.Fatalf("after the unseal: %v", err)
		}
		l.Release()
	})
	t.Run("it cannot be mounted here", func(t *testing.T) {
		for _, c := range []struct {
			name string
			mod  func(*Options)
			says string
		}{
			{"no sandboxes", func(o *Options) { o.Isolated = false }, "--isolate"},
			{"no vault", func(o *Options) { o.NoVault = "this workspace keeps its secrets unencrypted (--insecure-vault)" }, "--insecure-vault"},
			{"a gocryptfs without the mode", func(o *Options) {
				o.Gocryptfs = filepath.Join(t.TempDir(), "stock")
				_ = os.WriteFile(o.Gocryptfs, []byte("#!/bin/sh\necho '  -xbin-single-tenant'\n"), 0o755)
			}, "lacks -xbin-fuse-fd"},
			{"no gocryptfs", func(o *Options) { o.Gocryptfs = "" }, "no gocryptfs binary"},
		} {
			t.Run(c.name, func(t *testing.T) {
				s, f := newTestStore(t, nil)
				if err := s.Create(alice); err != nil { // made while it could be
					t.Fatal(err)
				}
				mustWrite(t, filepath.Join(s.plainHome(alice), "kept-original"), "must not be opened")
				o := s.o
				c.mod(&o)
				s2 := New(o)
				s2.start, s2.initVolume = s.start, s.initVolume
				n := len(f.all())
				_, err := s2.Acquire(alice)
				if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "is not opened any other way") {
					t.Fatalf("Acquire: %v", err)
				}
				// the probe's "no" is no answer about HER home: it is encrypted still
				if st, err := s2.StateOf(alice); err != nil || st != StateEncrypted {
					t.Fatalf("StateOf where encryption is unavailable: %q %v — never plain", st, err)
				}
				bob := acct("bob")
				if err := s2.Create(bob); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), c.says) {
					t.Fatalf("Create: %v", err)
				}
				if len(f.all()) != n {
					t.Fatal("a hold was started")
				}
				if _, err := os.Lstat(s2.dir(bob)); err == nil {
					t.Fatal("a volume was made where it cannot be mounted")
				}
			})
		}
	})
	t.Run("the hold does not start", func(t *testing.T) {
		s, f := newTestStore(t, nil)
		if err := s.Create(alice); err != nil {
			t.Fatal(err)
		}
		before := tree(t, s.dir(alice))
		f.startFn = func(*fakeHold) error {
			return errors.New("gocryptfs: it exited before serving the volume: Password incorrect.")
		}
		_, err := s.Acquire(alice)
		if err == nil || !strings.Contains(err.Error(), "could not be mounted") || !strings.Contains(err.Error(), "Password incorrect") {
			t.Fatalf("a wrong key: %v", err)
		}
		if s.Open(alice) != 0 || len(s.Holding()) != 0 {
			t.Fatal("a failed open left a hold registered")
		}
		if now := tree(t, s.dir(alice)); now != before {
			t.Fatalf("a failed open changed the home's directory:\n%s\nwas:\n%s", now, before)
		}
		f.startFn = nil
		l, err := s.Acquire(alice) // the lock was let go
		if err != nil {
			t.Fatalf("the next open: %v", err)
		}
		l.Release()
	})
	t.Run("another xbind serves it", func(t *testing.T) {
		s, f := newTestStore(t, nil)
		if err := s.Create(alice); err != nil {
			t.Fatal(err)
		}
		other, err := os.Open(filepath.Join(s.dir(alice), lockName))
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		old := lockWait
		lockWait = 150 * time.Millisecond
		defer func() { lockWait = old }()
		if _, err := s.Acquire(alice); err == nil || !strings.Contains(err.Error(), "still held") {
			t.Fatalf("a volume another xbind holds: %v", err)
		}
		if len(f.all()) != 0 {
			t.Fatal("a second hold was started on a held volume")
		}
		// the other one goes while this one waits: it is served
		lockWait = 5 * time.Second
		let := make(chan struct{})
		go func() {
			defer close(let)
			time.Sleep(60 * time.Millisecond)
			_ = syscall.Flock(int(other.Fd()), syscall.LOCK_UN)
		}()
		l, err := s.Acquire(alice)
		<-let
		if err != nil {
			t.Fatalf("after the other let go: %v", err)
		}
		l.Release()
	})
}

// Concurrent opens for one person share ONE hold; it lives until the last
// lease is released and is ended exactly once; the next open starts another.
func TestAcquireOneHold(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	// a slow start: the opens pile up behind it
	f.startFn = func(*fakeHold) error { time.Sleep(20 * time.Millisecond); return nil }
	const n = 40
	leases := make([]*Lease, n)
	var wg sync.WaitGroup
	for i := range leases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := s.Acquire(alice)
			if err != nil {
				t.Errorf("acquire %d: %v", i, err)
				return
			}
			leases[i] = l
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	holds := f.all()
	if len(holds) != 1 {
		t.Fatalf("%d holds for %d concurrent opens", len(holds), n)
	}
	if s.Open(alice) != n || ids(s.Holding()) != "[alice]" {
		t.Fatalf("open %d, holding %v", s.Open(alice), s.Holding())
	}
	for i, l := range leases[:n-1] {
		if err := l.Release(); err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			l.Release() // again: nothing
		}
		if holds[0].closed.Load() {
			t.Fatalf("the hold was ended with %d leases still out", n-1-i)
		}
	}
	if s.Open(alice) != 1 {
		t.Fatalf("open %d, want 1", s.Open(alice))
	}
	if err := leases[n-1].Release(); err != nil {
		t.Fatal(err)
	}
	if !holds[0].closed.Load() {
		t.Fatal("the last release did not end the hold")
	}
	if s.Open(alice) != 0 || len(s.Holding()) != 0 {
		t.Fatalf("after the last release: open %d, holding %v", s.Open(alice), s.Holding())
	}
	if _, err := leases[0].Mount(); err == nil {
		t.Fatal("a mount from a released home's hold")
	}
	// the next open starts a new hold
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if len(f.all()) != 2 || f.all()[1].closed.Load() {
		t.Fatalf("holds after a re-open: %d", len(f.all()))
	}
}

// A hold that cannot be ended is SAID so (the review's L1): the last
// release and a seal answer an error — never "the key is out of memory"
// when it may not be.
func TestAHoldThatWillNotEnd(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice, bob := acct("alice"), acct("bob")
	for _, a := range []Account{alice, bob} {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	la, _ := s.Acquire(alice)
	lb, _ := s.Acquire(bob)
	if la == nil || lb == nil {
		t.Fatal("acquire")
	}
	f.all()[0].stuck.Store(true) // alice's
	err := la.Release()
	if err == nil || !strings.Contains(err.Error(), "did not end") || !strings.Contains(err.Error(), "alice") || !strings.Contains(err.Error(), "key may still be in memory") {
		t.Fatalf("the last release of a hold that will not end: %v", err)
	}
	if again := la.Release(); again == nil || again.Error() != err.Error() {
		t.Fatalf("asked again: %v", again)
	}
	if s.Open(alice) != 0 {
		t.Fatal("the hold that would not end is still handed out")
	}
	// it is NOTED: listed, and her home is not opened again — a second
	// gocryptfs would serve the volume the stuck one still has
	if st := s.Stuck(); len(st) != 1 || st[0].Account != alice || !strings.Contains(st[0].Why, "did not end") {
		t.Fatalf("what could not be ended: %+v", st)
	}
	n := len(f.all())
	if _, err := s.Acquire(alice); !errors.Is(err, ErrHoldStuck) || !strings.Contains(err.Error(), "until that process is gone") {
		t.Fatalf("an open of a home whose earlier hold is still there: %v", err)
	}
	if len(f.all()) != n {
		t.Fatal("a second hold was started over a hold that could not be ended")
	}
	// a seal says so too — hers from before, and bob's which it cannot end
	// itself — and still ends what it can
	f.all()[1].stuck.Store(true) // bob's
	accounts, _, err := s.Seal("sealed")
	if err == nil || !strings.Contains(err.Error(), "bob") || !strings.Contains(err.Error(), "alice") || !strings.Contains(err.Error(), "did not end") {
		t.Fatalf("a seal with holds that will not end: %v", err)
	}
	if ids(accounts) != "[bob]" || len(s.Holding()) != 0 {
		t.Fatalf("sealed %v, holding %v", accounts, s.Holding())
	}
	// asked again, it says so again: nothing is forgotten for being asked
	if _, _, err := s.Seal("again"); err == nil || !strings.Contains(err.Error(), "alice") || !strings.Contains(err.Error(), "bob") {
		t.Fatalf("a second seal, with both still there: %v", err)
	}
	if ps := s.Problems(); len(ps) != 2 {
		t.Fatalf("the standing problems: %q", ps)
	}
	// alice's process goes at last: she is opened again; bob's is still there
	f.all()[0].die()
	if _, _, err := s.Seal("a third"); err == nil || strings.Contains(err.Error(), "alice") || !strings.Contains(err.Error(), "bob") {
		t.Fatalf("a seal once one of the two is gone: %v", err)
	}
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("her home once the stuck hold is gone: %v", err)
	}
	l.Release()
	if _, err := s.Acquire(bob); !errors.Is(err, ErrHoldStuck) {
		t.Fatalf("bob, whose hold is still there: %v", err)
	}
	f.all()[1].die()
	if _, _, err := s.Seal("the last"); err != nil {
		t.Fatalf("a seal with nothing left that could hold a key: %v", err)
	}
	if len(s.Stuck()) != 0 || len(s.Problems()) != 0 {
		t.Fatalf("still listed: %+v", s.Stuck())
	}
}

// A hold that ends by itself is reported once, with the account; nothing
// on disk changes; leases still out release nothing; the next open works.
func TestHoldDeath(t *testing.T) {
	var mu sync.Mutex
	var ended []string
	s, f := newTestStore(t, func(o *Options) {
		o.Ended = func(a Account, why string) {
			mu.Lock()
			ended = append(ended, a.ID+": "+why)
			mu.Unlock()
		}
	})
	alice, bob := acct("alice"), acct("bob")
	for _, a := range []Account{alice, bob} {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	a1, _ := s.Acquire(alice)
	a2, _ := s.Acquire(alice)
	b1, _ := s.Acquire(bob)
	if a1 == nil || a2 == nil || b1 == nil {
		t.Fatal("acquire")
	}
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	f.all()[0].die()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(ended)
		mu.Unlock()
		if n > 0 && s.Open(alice) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the death was not reported (ended %v, open %d)", ended, s.Open(alice))
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-a1.Done():
	default:
		t.Fatal("a lease on a dead hold is not Done")
	}
	if s.Open(bob) != 1 || f.all()[1].closed.Load() {
		t.Fatal("another person's hold was ended")
	}
	if now := tree(t, filepath.Join(s.o.Root, "homes")); now != before {
		t.Fatalf("a death changed homes/:\n%s\nwas:\n%s", now, before)
	}
	// the next open: a new hold; the old leases release nothing of it
	a3, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("the next open: %v", err)
	}
	a1.Release()
	a2.Release()
	if s.Open(alice) != 1 || f.all()[2].closed.Load() {
		t.Fatalf("the old leases' release reached the new hold (open %d)", s.Open(alice))
	}
	a3.Release()
	time.Sleep(20 * time.Millisecond) // (a hold this Store ended reports nothing)
	mu.Lock()
	if len(ended) != 1 || !strings.HasPrefix(ended[0], "alice: ") || !strings.Contains(ended[0], "stopped being served") {
		t.Fatalf("reported: %q", ended)
	}
	mu.Unlock()

	// An open that comes BEFORE the death has been dealt with (its report
	// is still under way) never gets the dead hold: it starts a new one.
	reporting, goOn := make(chan struct{}), make(chan struct{})
	s.o.Ended = func(Account, string) {
		close(reporting)
		<-goOn
	}
	f.all()[1].die() // bob's
	<-reporting
	b2, err := s.Acquire(bob)
	if err != nil {
		t.Fatalf("an open while a death is being reported: %v", err)
	}
	select {
	case <-b2.Done():
		t.Fatal("an open was handed a hold that is dead")
	default:
	}
	if m, err := b2.Mount(); err != nil {
		t.Fatalf("a mount from the hold of an open after a death: %v", err)
	} else {
		m.Close()
	}
	close(goOn)
	b1.Release() // the dead hold's lease
	if s.Open(bob) != 1 {
		t.Fatalf("open %d", s.Open(bob))
	}
	b2.Release()
}

// A seal ends each person's sessions, then their hold, and no key
// outlives it (the review's M2): from its first step no home is opened —
// not through a hold the seal has not got to yet, not through one it is
// ending — an open that was starting a hold ends it again, and the seal
// does not say "done" before that.
func TestSeal(t *testing.T) {
	var mu sync.Mutex
	var order, ended []string
	var duringSeal []error
	s, f := newTestStore(t, nil)
	alice, bob, carol := acct("alice"), acct("bob"), acct("carol")
	s.o.Ended = func(a Account, _ string) {
		mu.Lock()
		ended = append(ended, a.ID)
		mu.Unlock()
	}
	// EndSessions is the seal's own hook: the moment after it has begun
	// and before the person's hold is ended. Opens made THERE race the
	// seal as closely as anything can.
	s.o.EndSessions = func(a Account, why string) int {
		for _, h := range f.all() {
			if strings.Contains(h.spec.Volume.Cipher, a.volume()) && h.closed.Load() {
				mu.Lock()
				order = append(order, "HOLD-ENDED-BEFORE-SESSIONS:"+a.ID)
				mu.Unlock()
			}
		}
		// her own home (its hold is still up), and bob's (the seal has not got to him)
		for _, who := range []Account{a, bob} {
			l, err := s.Acquire(who)
			if l != nil {
				l.Release()
			}
			mu.Lock()
			duringSeal = append(duringSeal, err)
			mu.Unlock()
		}
		mu.Lock()
		order = append(order, a.ID+": "+why)
		mu.Unlock()
		return 2
	}
	for _, a := range []Account{alice, bob, carol} {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	la, _ := s.Acquire(alice)
	lb, _ := s.Acquire(bob)
	// carol's open is under way when the seal comes
	starting, goOn := make(chan struct{}), make(chan struct{})
	f.startFn = func(h *fakeHold) error {
		close(starting)
		<-goOn
		return nil
	}
	got := make(chan error, 1)
	go func() {
		l, err := s.Acquire(carol)
		if l != nil {
			l.Release()
		}
		got <- err
	}()
	<-starting
	f.mu.Lock()
	f.startFn = nil
	f.mu.Unlock()

	type sealed struct {
		accounts []Account
		n        int
		err      error
	}
	done := make(chan sealed, 1)
	go func() {
		a, n, err := s.Seal("The vault was sealed.")
		done <- sealed{a, n, err}
	}()
	// the seal does not say "done" while carol's hold is still being started
	select {
	case r := <-done:
		t.Fatalf("Seal returned (%v) while an open was still starting a hold: a key could come to be after it", ids(r.accounts))
	case <-time.After(150 * time.Millisecond):
	}
	close(goOn)
	r := <-done
	if ids(r.accounts) != "[alice bob]" || r.n != 4 || r.err != nil {
		t.Fatalf("sealed %v, ended %d, err %v", r.accounts, r.n, r.err)
	}
	if err := <-got; !IsSealed(err) || !errors.Is(err, vault.ErrSealed) {
		t.Fatalf("the open that was under way: %v", err)
	}
	for _, h := range f.all() {
		if !h.closed.Load() {
			t.Fatalf("a hold outlived the seal: %s", h.spec.Volume.Cipher)
		}
	}
	if len(s.Holding()) != 0 {
		t.Fatalf("holding %v after a seal", s.Holding())
	}
	mu.Lock()
	if len(duringSeal) != 4 {
		t.Fatalf("%d opens were tried during the seal, want 4", len(duringSeal))
	}
	for i, err := range duringSeal {
		if !IsSealed(err) {
			t.Errorf("open %d during the seal: %v — a home was opened, or refused for another reason, while the vault was being sealed", i, err)
		}
	}
	sort.Strings(order) // (every account at once: in no order)
	if fmt.Sprint(order) != "[alice: The vault was sealed. bob: The vault was sealed.]" {
		t.Errorf("sessions were ended as: %q", order)
	}
	mu.Unlock()
	la.Release() // late, and harmless
	lb.Release()
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if len(ended) != 0 {
		t.Errorf("a seal was reported as a death: %v", ended)
	}
	mu.Unlock()
	// unsealed again: homes open as before
	s.o.EndSessions = nil
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("after the seal: %v", err)
	}
	l.Release()
}

// A hold from before a seal is never leased after it, whatever the seal
// got to: the hold carries the epoch it was started in.
func TestAHoldOfAnEarlierEpochIsNotLeased(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	// a seal that has counted, and not yet reached this hold
	s.mu.Lock()
	s.epoch++
	s.mu.Unlock()
	if l2, err := s.Acquire(alice); err == nil {
		l2.Release()
		t.Fatal("a hold started before a seal was leased after it")
	} else if !IsSealed(err) {
		t.Fatalf("the refusal: %v", err)
	}
	if s.Open(alice) != 1 || len(f.all()) != 1 {
		t.Fatalf("open %d, holds %d", s.Open(alice), len(f.all()))
	}
}

// Opens, mounts, releases, deaths and seals, all at once, many times:
// every hold that was started is ended, nothing is left registered, and a
// lease's hold is never one that was ended under it without the lease
// being Done.
func TestOpenCloseRaces(t *testing.T) {
	s, f := newTestStore(t, nil)
	accounts := []Account{acct("alice"), acct("bob"), acct("carol")}
	for _, a := range accounts {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	var deaths atomic.Int32
	s.o.Ended = func(Account, string) { deaths.Add(1) }
	stop := make(chan struct{})
	var wg, bg sync.WaitGroup
	for g := 0; g < 12; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewSource(int64(g)))
			for i := 0; i < 300; i++ {
				a := accounts[r.Intn(len(accounts))]
				l, err := s.Acquire(a)
				if err != nil {
					if !IsSealed(err) {
						t.Errorf("acquire %s: %v", a.ID, err)
					}
					continue
				}
				if m, err := l.Mount(); err == nil {
					m.Close()
				} else {
					select {
					case <-l.Done():
					default:
						t.Errorf("a mount failed on a live lease: %v", err)
					}
				}
				if r.Intn(4) == 0 {
					time.Sleep(time.Duration(r.Intn(200)) * time.Microsecond)
				}
				l.Release()
				if r.Intn(3) == 0 {
					l.Release()
				}
			}
		}()
	}
	bg.Add(2)
	go func() { // seals
		defer bg.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(300 * time.Microsecond):
				if _, _, err := s.Seal("sealed"); err != nil {
					t.Errorf("seal: %v", err)
				}
				// (what a seal promises: nothing is open when it returns —
				// until the next open, which may come at once)
			}
		}
	}()
	go func() { // deaths
		defer bg.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Microsecond):
				if hs := f.all(); len(hs) > 0 {
					hs[len(hs)-1].die()
				}
			}
		}
	}()
	wg.Wait()
	close(stop)
	bg.Wait()
	if _, _, err := s.Seal("the end"); err != nil {
		t.Fatal(err)
	}
	// (a watcher may still be forgetting a hold that died last)
	deadline := time.Now().Add(5 * time.Second)
	for len(s.Holding()) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(s.Holding()) != 0 {
		t.Fatalf("holding %v at the end", s.Holding())
	}
	locks := func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.locks)
	}
	deadline = time.Now().Add(5 * time.Second)
	for locks() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := locks(); n != 0 {
		t.Fatalf("%d volume locks left", n)
	}
	hs := f.all()
	for i, h := range hs {
		select {
		case <-h.done:
		default:
			t.Fatalf("hold %d of %d was never ended", i, len(hs))
		}
	}
	// every volume's lock is free again
	for _, a := range accounts {
		lk, err := os.Open(filepath.Join(s.dir(a), lockName))
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(lk.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Errorf("%s's lock is still held: %v", a.ID, err)
		}
		lk.Close()
	}
	t.Logf("%d holds started and ended, %d deaths reported", len(hs), deaths.Load())
}

// The probe: its answer and its reason; what it made is gone again and
// nothing else under homes/ changed; asked again it does not run again.
func TestProbe(t *testing.T) {
	s, f := newTestStore(t, nil)
	s.probe = probeState{} // not asked yet
	homes := filepath.Join(s.o.Root, "homes")
	carol := acct("carol")
	mustWrite(t, filepath.Join(homes, "bob", ".bashrc"), "bob's")
	mustWrite(t, filepath.Join(s.dir(carol), stateName), stateJSON(carol, StateEncrypted))
	mustWrite(t, filepath.Join(s.dir(carol), volumeDir, volumeConf), "carol's")
	s.homes = s.homesNow()
	if err := s.makeEnc(); err != nil { // (homes/.enc as xbind makes it: marked)
		t.Fatal(err)
	}
	// (the fake's home directory stands in for the mounted overlay)
	before := tree(t, homes)
	if err := s.Probe(); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if now := tree(t, homes); now != before {
		t.Fatalf("the probe changed homes/:\n%s\nwas:\n%s", now, before)
	}
	hs := f.all()
	if len(hs) != 1 || !hs[0].closed.Load() || hs[0].mounts.Load() != 1 {
		t.Fatalf("the probe's hold: %d started", len(hs))
	}
	if !strings.Contains(hs[0].spec.Volume.Cipher, string(filepath.Separator)+encDir+string(filepath.Separator)+probePrefix) {
		t.Errorf("the probe's volume is at %s: not on the filesystem homes live on", hs[0].spec.Volume.Cipher)
	}
	if strings.TrimSpace(hs[0].key) == "" || strings.HasPrefix(hs[0].key, wantPassword("home:")[:4]) && false {
		t.Errorf("the probe's key: %q", hs[0].key)
	}
	if ents, _ := os.ReadDir(hs[0].home); len(ents) != 0 {
		t.Errorf("the probe left %v in the home it wrote to", ents)
	}
	// asked again: the same answer, nothing run
	if err := s.Available(); err != nil || len(f.all()) != 1 {
		t.Fatalf("Available after a probe: %v, %d holds", err, len(f.all()))
	}

	// a vault that is sealed is no reason: the probe does not ask it
	sealed, _ := newTestStore(t, func(o *Options) {
		o.Derive = func(string) ([]byte, error) { return nil, vault.ErrSealed }
	})
	sealed.probe = probeState{}
	if err := sealed.Probe(); err != nil {
		t.Fatalf("the probe while the vault is sealed: %v", err)
	}

	for _, c := range []struct {
		name string
		mod  func(*Options)
		fail func(*Store, *fakes)
		says string
	}{
		{"no sandboxes", func(o *Options) { o.Isolated = false }, nil, "runs without sandboxes"},
		{"no vault", func(o *Options) { o.NoVault = "this workspace keeps its secrets unencrypted (--no-auth)" }, nil, "--no-auth"},
		{"no key derivation", func(o *Options) { o.Derive = nil }, nil, "no vault"},
		{"no gocryptfs", func(o *Options) { o.Gocryptfs = "" }, nil, "no gocryptfs binary"},
		{"a volume cannot be created", nil, func(s *Store, _ *fakes) {
			s.initVolume = func(sandbox.HoldVolume, sandbox.HoldOptions) error {
				return errors.New("userns: operation not permitted")
			}
		}, "a volume cannot be created here: userns: operation not permitted"},
		{"the mount is refused", nil, func(_ *Store, f *fakes) {
			f.startFn = func(*fakeHold) error {
				return errors.New("overlay own: mount the overlay (kernel overlayfs with user xattrs needs Linux 5.11): invalid argument")
			}
		}, "cannot be mounted here: overlay own"},
		{"the mounted home does not work", nil, func(_ *Store, f *fakes) {
			f.startFn = func(h *fakeHold) error { return os.Chmod(h.home, 0o500) }
		}, "does not work here: mkdir"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "the mounted home does not work" && os.Getuid() == 0 {
				t.Skip("root writes everywhere")
			}
			s, f := newTestStore(t, c.mod)
			s.probe = probeState{}
			if c.fail != nil {
				c.fail(s, f)
			}
			err := s.Probe()
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("probe: %v, want it to say %q", err, c.says)
			}
			if again := s.Available(); again == nil || again.Error() != err.Error() {
				t.Fatalf("Available: %v", again)
			}
			for _, h := range f.all() {
				if !h.closed.Load() {
					t.Fatal("the probe's hold was left running")
				}
			}
			if ents := encEntries(s); len(ents) != 0 {
				t.Fatalf("the failed probe left %v under homes/.enc", ents)
			}
		})
	}
}

// A probe that failed is asked again (the review's M1b): not at once, not
// never. One that failed for how xbind was started is not. And whatever
// it says is no answer about a home that IS encrypted. The wait is read
// off the Store's clock, which this test moves by hand: no sleeping, and
// nothing that a slow machine can make fail.
func TestProbeIsAskedAgain(t *testing.T) {
	s, f := newTestStore(t, nil)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	s.clock = func() time.Time { return now }
	alice := acct("alice")
	if err := s.Create(alice); err != nil { // while it could be
		t.Fatal(err)
	}
	s.probe = probeState{swept: true} // a new run of xbind: not asked yet
	ran := func() int {               // how many times the probe has run
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.probe.failures
	}
	fail := errors.New("no space left on device")
	f.startFn = func(*fakeHold) error { return fail } // a bad moment
	err := s.Available()
	if err == nil || !strings.Contains(err.Error(), "no space left") || ran() != 1 {
		t.Fatalf("the first answer: %v (%d runs)", err, ran())
	}
	// her home is encrypted whatever the probe says: refused, never plain
	if st, serr := s.StateOf(alice); serr != nil || st != StateEncrypted {
		t.Fatalf("StateOf after a failed probe: %q %v", st, serr)
	}
	if _, aerr := s.Acquire(alice); !errors.Is(aerr, ErrUnavailable) {
		t.Fatalf("Acquire after a failed probe: %v", aerr)
	}
	// the wait after the n-th failure in a row is 5 s, 10 s, 20 s … to 5 min:
	// one tick before it the old answer stands and nothing runs; at it, the
	// probe runs again
	for n, wait := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute, 5 * time.Minute} {
		if wait != min(probeRetryMin<<n, probeRetryMax) {
			t.Fatalf("the test's own table: failure %d waits %s", n+1, wait)
		}
		now = now.Add(wait - time.Nanosecond)
		if again := s.Available(); again == nil || again.Error() != err.Error() || ran() != n+1 {
			t.Fatalf("one tick before the wait after failure %d: %v, %d runs", n+1, again, ran())
		}
		now = now.Add(time.Nanosecond)
		if again := s.Available(); again == nil || ran() != n+2 {
			t.Fatalf("at the wait after failure %d (%s): %v, %d runs — the probe was not asked again", n+1, wait, again, ran())
		}
	}
	// the bad moment passes: the next look says yes, and a yes is kept
	f.mu.Lock()
	f.startFn = nil
	f.mu.Unlock()
	now = now.Add(probeRetryMax)
	if err := s.Available(); err != nil || ran() != 0 {
		t.Fatalf("once it can be mounted again: %v (%d failures)", err, ran())
	}
	holds := len(f.all())
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("her home once the probe passes: %v", err)
	}
	l.Release()
	now = now.Add(24 * time.Hour)
	if err := s.Available(); err != nil || len(f.all()) != holds+1 { // (+1: her own hold)
		t.Fatalf("a yes is kept: %v, %d holds (was %d)", err, len(f.all()), holds)
	}

	// how xbind was started does not change while it runs: asked once
	fixed, ff := newTestStore(t, func(o *Options) { o.Isolated = false })
	fixed.clock = func() time.Time { return now }
	fixed.probe = probeState{swept: true}
	first := fixed.Available()
	now = now.Add(24 * time.Hour)
	if again := fixed.Available(); first == nil || again == nil || len(ff.all()) != 0 {
		t.Fatalf("no sandboxes: %v, %v", first, again)
	}
	fixed.mu.Lock()
	if !fixed.probe.fixed || fixed.probe.failures != 1 {
		t.Errorf("a reason that cannot change was asked again: %+v", fixed.probe)
	}
	fixed.mu.Unlock()
}

// What an earlier run of xbind left unfinished under homes/.enc is
// cleared at boot (the review's L9) — by its name AND its marker, and
// nothing else is: not a directory with only the name, not one with only
// the marker, not a link, and never a home.
func TestSweep(t *testing.T) {
	s, f := newTestStore(t, nil)
	s.probe = probeState{} // boot: nothing asked, nothing swept
	enc := s.encRoot()
	alice, bob := acct("alice"), acct("bob")
	if err := func() error {
		s.probe = probeState{ran: true, swept: true}
		defer func() { s.probe = probeState{} }()
		return s.Create(alice)
	}(); err != nil {
		t.Fatal(err)
	}
	volume := func(dir string) {
		mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		mustWrite(t, filepath.Join(dir, volumeDir, volumeIV), "iv")
		mustWrite(t, filepath.Join(dir, lockName), "")
	}
	// what a killed xbind leaves
	probe := filepath.Join(enc, probePrefix+"1234567")
	volume(probe)
	mustWrite(t, filepath.Join(probe, probeMarker), "probe")
	mustWrite(t, filepath.Join(probe, volumeDir, "aaaa", "bbbb"), "an encrypted name")
	unfinished := filepath.Join(enc, newPrefix+bob.volume()+"-7654321")
	volume(unfinished)
	mustWrite(t, filepath.Join(unfinished, newMarker), "new")
	mustWrite(t, filepath.Join(unfinished, stateName), stateJSON(bob, StateEncrypted))
	// what only LOOKS like it
	nameOnlyProbe := filepath.Join(enc, probePrefix+"no-marker")
	volume(nameOnlyProbe)
	nameOnlyNew := filepath.Join(enc, newPrefix+"carol-no-marker") // a whole volume that never got its name: not swept
	volume(nameOnlyNew)
	mustWrite(t, filepath.Join(nameOnlyNew, stateName), "{}")
	withExtra := filepath.Join(enc, newPrefix+"dave-1")
	volume(withExtra)
	mustWrite(t, filepath.Join(withExtra, newMarker), "new")
	mustWrite(t, filepath.Join(withExtra, "something-else"), "not a creation's file")
	// a creation's directory — name and marker — whose "vol" is a LINK to a
	// volume that is somebody's: its files are removed through the
	// directory itself (os.Root), which follows no link out of it
	outside := filepath.Join(s.o.Root, "somebodys-volume")
	mustWrite(t, filepath.Join(outside, volumeConf), "a real volume's key file")
	mustWrite(t, filepath.Join(outside, volumeIV), "its iv")
	linked := filepath.Join(enc, newPrefix+"erin-9")
	mustWrite(t, filepath.Join(linked, newMarker), "new")
	if err := os.Symlink(outside, filepath.Join(linked, volumeDir)); err != nil {
		t.Fatal(err)
	}
	// a home, into which somebody has even put both markers
	mustWrite(t, filepath.Join(s.dir(alice), probeMarker), "planted")
	mustWrite(t, filepath.Join(s.dir(alice), newMarker), "planted")
	mustWrite(t, filepath.Join(s.dir(alice), volumeDir, "aaaa"), "alice's file")
	// links with the names, to a home and to a marked directory
	decoy := filepath.Join(s.o.Root, "decoy")
	volume(decoy)
	mustWrite(t, filepath.Join(decoy, probeMarker), "probe")
	mustWrite(t, filepath.Join(decoy, newMarker), "new")
	for name, to := range map[string]string{probePrefix + "link": decoy, newPrefix + "link": decoy, probePrefix + "to-alice": s.dir(alice), newPrefix + "to-alice": s.dir(alice)} {
		if err := os.Symlink(to, filepath.Join(enc, name)); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(s.o.Root, "homes", "erin", ".bashrc"), "a plaintext home")
	s.homes = s.homesNow()
	kept := func() string {
		return tree(t, outside) + tree(t, s.dir(alice)) + tree(t, nameOnlyProbe) + tree(t, nameOnlyNew) + tree(t, decoy) + tree(t, filepath.Join(s.o.Root, "homes", "erin")) + tree(t, filepath.Join(withExtra, "something-else"))
	}
	before := kept()

	if err := s.Probe(); err != nil { // boot
		t.Fatalf("probe: %v", err)
	}
	for _, gone := range []string{probe, unfinished} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("%s was left behind", gone)
		}
	}
	if now := kept(); now != before {
		t.Fatalf("the sweep touched what is not an unfinished run's:\n%s\nwas:\n%s", now, before)
	}
	for _, link := range []string{probePrefix + "link", newPrefix + "link", probePrefix + "to-alice", newPrefix + "to-alice"} {
		if fi, err := os.Lstat(filepath.Join(enc, link)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the link %s: %v", link, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(withExtra, "something-else")); err != nil {
		t.Errorf("a file that is not a creation's was removed: %v", err)
	}
	// alice's home is as usable as it was
	if st, err := s.StateOf(alice); err != nil || st != StateEncrypted {
		t.Fatalf("alice after the sweep: %q %v", st, err)
	}
	// once: a second probe does not sweep (a Create may be under way by then)
	again := filepath.Join(enc, probePrefix+"later")
	volume(again)
	mustWrite(t, filepath.Join(again, probeMarker), "probe")
	if err := s.Probe(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(again); err != nil {
		t.Error("a later probe swept again")
	}
	_ = f
}

// removeProbe removes a probe's own directory and nothing else: not one
// without the marker, not one with another name or place, and never what
// a link inside it points at.
func TestRemoveProbeGuards(t *testing.T) {
	root := t.TempDir()
	enc := filepath.Join(root, "homes", encDir)
	outside := filepath.Join(root, "homes", "alice")
	mustWrite(t, filepath.Join(outside, "precious"), "a person's file")
	mustWrite(t, filepath.Join(enc, "bob", volumeDir, volumeConf), "bob's volume")

	mk := func(name string, marker bool) string {
		dir := filepath.Join(enc, name)
		mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		mustMkdir(t, filepath.Join(dir, volumeDir, "aaa", "bbb"))
		_ = os.Chmod(filepath.Join(dir, volumeDir, "aaa", "bbb"), 0) // the overlay's work directory
		if err := os.Symlink(outside, filepath.Join(dir, volumeDir, "link-out")); err != nil {
			t.Fatal(err)
		}
		if marker {
			mustWrite(t, filepath.Join(dir, probeMarker), "probe")
		}
		return dir
	}
	before := tree(t, outside) + tree(t, filepath.Join(enc, "bob"))
	for _, c := range []struct {
		name string
		enc  string
		dir  string
		says string
	}{
		{"no marker", enc, mk(probePrefix+"nomarker", false), "does not carry the probe's marker"},
		{"a person's directory", enc, filepath.Join(enc, "bob"), "is not a probe's directory"},
		{"a name that is not a probe's", enc, mk("probe-x", true), "is not a probe's directory"},
		{"not under homes/.enc", filepath.Join(root, "homes"), outside, "is not a probe's directory"},
		{"deeper than homes/.enc", enc, filepath.Join(mk(probePrefix+"deep", true), volumeDir), "is not a probe's directory"},
	} {
		was := tree(t, c.dir)
		if err := removeProbe(c.enc, c.dir); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", c.name, err, c.says)
		}
		if now := tree(t, c.dir); now != was {
			t.Errorf("%s: it was changed:\n%s\nwas:\n%s", c.name, now, was)
		}
	}
	dir := mk(probePrefix+"real", true)
	if err := removeProbe(enc, dir); err != nil {
		t.Fatalf("a probe's own directory: %v", err)
	}
	if _, err := os.Lstat(dir); err == nil {
		t.Fatal("the probe's directory is still there")
	}
	if now := tree(t, outside) + tree(t, filepath.Join(enc, "bob")); now != before {
		t.Fatalf("removing a probe changed something else:\n%s\nwas:\n%s", now, before)
	}
}

// removal matches every way this package's code could remove something
// from disk.
var removal = regexp.MustCompile(`\b(os\.Remove(All)?|[A-Za-z_.]*\.Remove(All)?|(unix|syscall)\.(Unlink(at)?|Rmdir|Rename(at2?)?)|os\.Rename|os\.Truncate|confine\.RemoveAll)\(`)

// NOTHING OF A PERSON'S IS EVER REMOVED BY THIS PACKAGE. Every call that
// removes, renames or truncates something on disk says, on its line or
// the two above, why what it touches is the package's own work file:
// "removes-ok: <why>". A new one without it fails here.
func TestNothingOfAPersonsIsRemoved(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var bad, ok []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		var prev [2]string
		sc := bufio.NewScanner(f)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			code, _, _ := strings.Cut(line, "//")
			if removal.MatchString(code) {
				at := name + ":" + strconv.Itoa(n) + ": " + strings.TrimSpace(code)
				if strings.Contains(line+prev[0]+prev[1], "removes-ok:") {
					ok = append(ok, at)
				} else {
					bad = append(bad, at)
				}
			}
			prev[1], prev[0] = prev[0], line
		}
		f.Close()
	}
	if len(bad) > 0 {
		t.Fatalf("internal/homestore removes, renames or truncates something on disk without saying why it is the package's own "+
			"(`// removes-ok: <why>`): xbind never removes a person's home, volume or home copy (D254)\n  %s", strings.Join(bad, "\n  "))
	}
	if len(ok) == 0 {
		t.Fatal("found no removal at all — did the code move, or the pattern stop matching?")
	}
	t.Logf("%d justified removals:\n  %s", len(ok), strings.Join(ok, "\n  "))
}

// A seal returns an ERROR when an open that raced it could not end the
// hold it had started (the re-review's A1). That open ends its hold itself
// — the seal never saw it — and its failure used to be dropped: the seal
// said "done" with a gocryptfs, and a key, still alive. Now the failure is
// noted in the Store and the seal reads it after its wait; the account's
// home is not opened again until the process is seen to be gone.
func TestSealIsToldOfAHoldAnOpenCouldNotEnd(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice, carol := acct("alice"), acct("carol")
	for _, a := range []Account{alice, carol} {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	la, _ := s.Acquire(alice)
	if la == nil {
		t.Fatal("acquire")
	}
	// carol's open is starting her hold when the seal comes — and the hold
	// it starts is one that will not die
	starting, goOn := make(chan struct{}), make(chan struct{})
	f.startFn = func(h *fakeHold) error {
		h.stuck.Store(true)
		close(starting)
		<-goOn
		return nil
	}
	opened := make(chan error, 1)
	go func() {
		l, err := s.Acquire(carol)
		if l != nil {
			l.Release()
		}
		opened <- err
	}()
	<-starting
	f.mu.Lock()
	f.startFn = nil
	f.mu.Unlock()
	type sealed struct {
		accounts []Account
		err      error
	}
	done := make(chan sealed, 1)
	go func() {
		a, _, err := s.Seal("sealed")
		done <- sealed{a, err}
	}()
	// (the seal has begun once alice's hold is ended; then it waits for carol's open)
	deadline := time.Now().Add(10 * time.Second)
	for !f.all()[0].closed.Load() {
		if time.Now().After(deadline) {
			t.Fatal("the seal never ended alice's hold")
		}
		time.Sleep(time.Millisecond)
	}
	close(goOn)
	if err := <-opened; !IsSealed(err) {
		t.Fatalf("the open that raced the seal: %v", err)
	}
	r := <-done
	if r.err == nil {
		t.Fatal("Seal returned nil while a hold started by an open that raced it could not be ended: a key may still be in memory, and the seal said it is not")
	}
	if !strings.Contains(r.err.Error(), "carol") || !strings.Contains(r.err.Error(), "did not end") || strings.Contains(r.err.Error(), "alice") {
		t.Fatalf("the seal's error: %v", r.err)
	}
	if ids(r.accounts) != "[alice]" {
		t.Fatalf("sealed %v", r.accounts)
	}
	if st := s.Stuck(); len(st) != 1 || st[0].Account != carol {
		t.Fatalf("what could not be ended: %+v", st)
	}
	// carol's home is not opened — and nothing new is started for it — while it is there
	n := len(f.all())
	if _, err := s.Acquire(carol); !errors.Is(err, ErrHoldStuck) {
		t.Fatalf("an open with the stuck hold still there: %v", err)
	}
	if len(f.all()) != n {
		t.Fatal("a hold was started over one that could not be ended")
	}
	// alice's is opened as ever
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("another person's home: %v", err)
	}
	l.Release()
	// the process goes at last
	f.all()[1].die()
	if _, _, err := s.Seal("again"); err != nil {
		t.Fatalf("a seal once it is gone: %v", err)
	}
	l, err = s.Acquire(carol)
	if err != nil {
		t.Fatalf("her home once it is gone: %v", err)
	}
	l.Release()
}

// A home's CREATION is in the seal's accounting too (the re-review's A2):
// it derives the key and runs gocryptfs -init with it. A seal waits for a
// creation that is under way, refuses one that comes after it began, and
// is told of a creation whose gocryptfs could not be ended.
func TestSealAndACreation(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice, bob, carol := acct("alice"), acct("bob"), acct("carol")
	initing, goOn := make(chan struct{}), make(chan struct{})
	var initDone atomic.Bool // the creation's gocryptfs -init has returned
	inner := s.initVolume
	s.initVolume = func(v sandbox.HoldVolume, o sandbox.HoldOptions) error {
		close(initing)
		<-goOn
		err := inner(v, o)
		initDone.Store(true)
		return err
	}
	created := make(chan error, 1)
	go func() { created <- s.Create(alice) }()
	<-initing
	// the seal reaches its wait for what is under way (a hook, not a
	// time: the seal says when it is there), and is past it only once the
	// creation is done
	atWait := make(chan struct{})
	s.sealWaits = func() { close(atWait) }
	done := make(chan error, 1)
	waitedEarly := make(chan bool, 1)
	go func() {
		_, _, err := s.Seal("sealed")
		waitedEarly <- !initDone.Load()
		done <- err
	}()
	select {
	case <-atWait:
	case err := <-done:
		t.Fatalf("Seal returned (%v) without waiting for a home's creation that was running gocryptfs -init with its key", err)
	}
	s.sealWaits = nil
	// a creation that comes while the seal is under way is refused, and derives nothing
	derived := 0
	s.o.Derive = func(l string) ([]byte, error) { derived++; return testDerive(l) }
	s.initVolume = inner
	if err := s.Create(bob); !IsSealed(err) || derived != 0 {
		t.Fatalf("a creation during a seal: %v (%d keys derived)", err, derived)
	}
	if _, err := os.Lstat(s.dir(bob)); err == nil {
		t.Fatal("a home was created during a seal")
	}
	close(goOn)
	if err := <-created; err != nil {
		t.Fatalf("the creation that was under way: %v", err)
	}
	if <-waitedEarly {
		t.Fatal("Seal returned while a home's creation was still running gocryptfs -init with its key")
	}
	if err := <-done; err != nil {
		t.Fatalf("the seal: %v", err)
	}
	// after the seal: as ever
	if err := s.Create(bob); err != nil {
		t.Fatalf("a creation after the seal: %v", err)
	}

	// a creation whose gocryptfs -init could not be ended: the seal says so
	gone := make(chan struct{})
	s.initVolume = func(sandbox.HoldVolume, sandbox.HoldOptions) error {
		return &sandbox.HoldStillRunning{Err: errors.New("the hold's process 4243 did not end within 30s of being killed"), Done: gone}
	}
	if err := s.Create(carol); err == nil || !strings.Contains(err.Error(), "did not end") {
		t.Fatalf("a creation whose run could not be ended: %v", err)
	}
	s.initVolume = inner
	if _, _, err := s.Seal("again"); err == nil || !strings.Contains(err.Error(), "carol") || !strings.Contains(err.Error(), "key may still be in memory") {
		t.Fatalf("a seal with a creation's gocryptfs still there: %v", err)
	}
	if err := s.Create(carol); !errors.Is(err, ErrHoldStuck) {
		t.Fatalf("another creation for that account meanwhile: %v", err)
	}
	close(gone)
	if _, _, err := s.Seal("a third"); err != nil {
		t.Fatalf("a seal once it is gone: %v", err)
	}
	if err := s.Create(carol); err != nil {
		t.Fatalf("her creation once it is gone: %v", err)
	}
	_ = f
}

// Two seals at once: the one that finishes first does not open the door
// for the other, which is still ending sessions (the re-review's A3 —
// "sealing" was a flag the first to finish cleared). No home is opened or
// created until BOTH are done. (xbind's Close is a seal too, and closes the
// door for good: TestCloseRefusesForGood.)
func TestSealsThatOverlap(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice, bob := acct("alice"), acct("bob")
	for _, a := range []Account{alice, bob} {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
	}
	la, _ := s.Acquire(alice)
	if la == nil {
		t.Fatal("acquire")
	}
	var during []error
	var second atomic.Bool
	s.o.EndSessions = func(a Account, _ string) int {
		if !second.CompareAndSwap(false, true) {
			return 0 // (the second seal's own call)
		}
		// the first seal is here, ending alice's sessions. A second one
		// runs from start to finish meanwhile …
		if _, _, err := s.Seal("again"); err != nil {
			t.Errorf("the second seal: %v", err)
		}
		// … and now an open and a creation come: the first seal is still under way
		l, err := s.Acquire(bob)
		if l != nil {
			l.Release()
		}
		during = append(during, err, s.Create(acct("carol")))
		return 1
	}
	if _, _, err := s.Seal("sealed"); err != nil {
		t.Fatal(err)
	}
	if len(during) != 2 {
		t.Fatalf("%d attempts were made during the seal", len(during))
	}
	for i, err := range during {
		if !IsSealed(err) {
			t.Errorf("attempt %d while the first seal was still under way (a second had finished): %v — a home was opened or made during a seal", i, err)
		}
	}
	for _, h := range f.all() {
		if !h.closed.Load() {
			t.Fatalf("a hold outlived the seals: %s", h.spec.Volume.Cipher)
		}
	}
	if _, err := os.Lstat(s.dir(acct("carol"))); err == nil {
		t.Fatal("a home was created during a seal")
	}
	// both done: as ever
	s.o.EndSessions = nil
	l, err := s.Acquire(bob)
	if err != nil {
		t.Fatalf("after both seals: %v", err)
	}
	l.Release()
}

// An account whose record has LOST its instance (the re-review's C): the
// users store gives it a new one — after a restore of an older users.json,
// or a rewrite by an older xbind — and the disk still holds its home under
// the old. That volume is no deleted account's (no tombstone explains
// it), so it is this account's own: the account is NOT given a fresh,
// empty home beside it. Its sessions are refused with the reason, nothing
// is made, and the volume is listed for an admin. A volume a tombstone
// DOES explain is a kept home and stands in nobody's way.
func TestHomeOfAnAccountThatLostItsInstance(t *testing.T) {
	was, now := acct("alice"), acct2("alice")
	var retired map[string]bool // "<id>.<instance>" of deleted accounts
	s, f := newTestStore(t, func(o *Options) {
		o.Retired = func(id, instance string) bool { return retired[id+"."+instance] }
	})
	if err := s.Create(was); err != nil {
		t.Fatal(err)
	}
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	inits := len(f.inits)

	st, err := s.StateOf(now)
	if !errors.Is(err, ErrHomeDetached) || !errors.Is(err, ErrStateUnreadable) || st == StatePlain {
		t.Fatalf("an account with a new instance beside its own home: %q %v — it would be given an empty home", st, err)
	}
	for _, want := range []string{"belongs to an earlier record of the account", was.volume(), "an admin re-attaches it", "restored from an older copy", "downgrade"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not say %q", err, want)
		}
	}
	if _, err := s.Acquire(now); !errors.Is(err, ErrHomeDetached) {
		t.Fatalf("Acquire: %v", err)
	}
	if err := s.Create(now); !errors.Is(err, ErrHomeExists) || !strings.Contains(err.Error(), "earlier record") {
		t.Fatalf("Create: %v — an empty volume beside the real home", err)
	}
	if len(f.all()) != 0 || len(f.inits) != inits {
		t.Fatal("a hold was started or a volume created")
	}
	if after := tree(t, filepath.Join(s.o.Root, "homes")); after != before {
		t.Fatalf("homes/ changed:\n%s\nwas:\n%s", after, before)
	}
	// listed for an admin, and asked BEFORE an instance is given ("" = none yet)
	for _, own := range []string{"", now.Instance} {
		if det := s.Detached("alice", own); len(det) != 1 || det[0] != was.volume() {
			t.Fatalf("Detached(alice, %q): %v", own, det)
		}
	}
	if det := s.Detached("alice", was.Instance); len(det) != 0 {
		t.Fatalf("the account's own volume is listed as detached: %v", det)
	}
	if det := s.Detached("bob", ""); len(det) != 0 {
		t.Fatalf("another id: %v", det)
	}
	vols := s.Volumes()
	if len(vols) != 1 || vols[0].Name != was.volume() || vols[0].ID != "alice" || vols[0].Instance != was.Instance || vols[0].State != StateEncrypted || vols[0].Retired || !vols[0].Born {
		t.Fatalf("the volumes an admin is shown: %+v", vols)
	}
	// the account whose instance the volume has is served as ever
	l, err := s.Acquire(was)
	if err != nil {
		t.Fatalf("the account with the volume's own instance: %v", err)
	}
	l.Release()

	// A tombstone explains it — the id's earlier, DELETED holder: a kept
	// home, which does not stand in the new account's way
	retired = map[string]bool{was.volume(): true}
	if st, err := s.StateOf(now); err != nil || st != StatePlain {
		t.Fatalf("beside a deleted account's kept home: %q %v", st, err)
	}
	if det := s.Detached("alice", now.Instance); len(det) != 0 {
		t.Fatalf("a kept home is listed as detached: %v", det)
	}
	if v := s.Volumes(); len(v) != 1 || !v[0].Retired {
		t.Fatalf("the kept home, as listed: %+v", v)
	}
	if err := s.Create(now); err != nil {
		t.Fatalf("the new account's own home beside the kept one: %v", err)
	}
	// … and one explained volume does not excuse another that is not
	// (the id now has two volumes: the deleted account's, explained, and
	// the current account's own, which no tombstone names. Were THAT
	// account's record to lose its instance next, it is the second that
	// blocks, and only the second.)
	third := Account{ID: "alice", Instance: instanceOf("alice", 3)}
	if _, err := s.StateOf(third); !errors.Is(err, ErrHomeDetached) || !strings.Contains(err.Error(), now.volume()) || strings.Contains(err.Error(), was.volume()) {
		t.Fatalf("with one kept home and one unexplained volume: %v", err)
	}
	if err := s.Create(third); !errors.Is(err, ErrHomeExists) {
		t.Fatalf("a third volume beside an unexplained one: %v", err)
	}
	// With no tombstones to ask at all, nothing is explained: every volume
	// of the id under another instance blocks (the strict default)
	strict, _ := newTestStore(t, nil)
	if err := strict.Create(was); err != nil {
		t.Fatal(err)
	}
	if _, err := strict.StateOf(now); !errors.Is(err, ErrHomeDetached) {
		t.Fatalf("with no tombstones wired: %v", err)
	}
}

// An ACCOUNT that has no instance at all — its uid lost with an older
// users.json, and nothing given since — is refused, never answered as the
// plaintext home (the confirm-review's finding: it was ErrNotAnAccount,
// which the terminals read as "plaintext, as today"). Where its volume is
// on disk under the instance it lost, the refusal says so (ErrHomeDetached);
// where only xbind's record still has it (homes/ on a disk that is not
// mounted, with .enc there but the volume not), too. The root token's
// "owner" stays ErrNotAnAccount.
func TestAnAccountWithoutAnInstanceIsRefused(t *testing.T) {
	s, f := newTestStore(t, nil)
	was := acct("alice")
	if err := s.Create(was); err != nil {
		t.Fatal(err)
	}
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	inits := len(f.inits)
	lost := Account{ID: "alice"}
	for name, err := range map[string]error{
		"StateOf": func() error { _, err := s.StateOf(lost); return err }(),
		"Acquire": func() error { _, err := s.Acquire(lost); return err }(),
		"Create":  s.Create(lost),
	} {
		if !errors.Is(err, ErrStateUnreadable) || !errors.Is(err, ErrHomeDetached) || errors.Is(err, ErrNotAnAccount) {
			t.Errorf("%s of an account that lost its instance: %v — want a refusal naming the detached home, never \"not an account\"", name, err)
			continue
		}
		for _, want := range []string{"no instance", was.volume(), "re-attaches"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q does not say %q", name, err, want)
			}
		}
	}
	// an account of another id, also without an instance: refused, plainly
	if _, err := s.StateOf(Account{ID: "bob"}); !errors.Is(err, ErrStateUnreadable) || errors.Is(err, ErrHomeDetached) || errors.Is(err, ErrNotAnAccount) {
		t.Errorf("an account with no instance and nothing on disk: %v", err)
	}
	// the record alone still names the lost home: the volume is not there
	// (an operator's homes/ on a disk that came back without it), the
	// record is
	vol := s.dir(was)
	moved := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Rename(vol, moved); err != nil {
		t.Fatal(err)
	}
	if det := s.Detached("alice", ""); len(det) != 1 || det[0] != was.volume() {
		t.Fatalf("Detached with the volume gone and the record there: %v", det)
	}
	if _, err := s.StateOf(lost); !errors.Is(err, ErrHomeDetached) {
		t.Errorf("an account without an instance, its home known to the record only: %v", err)
	}
	if err := os.Rename(moved, vol); err != nil {
		t.Fatal(err)
	}
	if len(f.all()) != 0 || len(f.inits) != inits {
		t.Fatal("a hold was started or a volume created")
	}
	if after := tree(t, filepath.Join(s.o.Root, "homes")); after != before {
		t.Fatalf("homes/ changed:\n%s\nwas:\n%s", after, before)
	}
}

// The LAST Release of a home is ending its hold — the hold is out of the
// Store's list, its process not yet reaped — when a Seal comes (the
// confirm-review's finding: the seal found no hold to end, nothing waiting
// and nothing noted, and said "sealed" while the key could still be in
// memory). The seal waits for that end; and when the hold will not end, the
// seal's answer says so.
func TestSealWaitsForALastReleaseStillEnding(t *testing.T) {
	for _, stuck := range []bool{false, true} {
		t.Run(map[bool]string{false: "it ends", true: "it will not end"}[stuck], func(t *testing.T) {
			s, f := newTestStore(t, nil)
			alice := acct("alice")
			if err := s.Create(alice); err != nil {
				t.Fatal(err)
			}
			// the hold's End blocks until the test lets it answer (the hold
			// the store is given is the gated one from its start: its
			// watcher reads it, unlocked, from then on)
			entered, answer := make(chan struct{}), make(chan bool, 1)
			f.startFn = func(h *fakeHold) error {
				h.stuck.Store(stuck)
				return nil
			}
			start := s.start
			s.start = func(hs sandbox.HoldSpec, ho sandbox.HoldOptions) (hold, error) {
				h, err := start(hs, ho)
				if err != nil {
					return nil, err
				}
				return &gatedEnd{fakeHold: h.(*fakeHold), entered: entered, answer: answer}, nil
			}
			l, err := s.Acquire(alice)
			if err != nil {
				t.Fatal(err)
			}

			released := make(chan error, 1)
			go func() { released <- l.Release() }()
			<-entered // the last release is inside End: the hold may still have the key

			waiting := make(chan string, 4)
			s.sealLocks = func(vol string) { waiting <- vol }
			sealed := make(chan error, 1)
			go func() {
				_, _, err := s.Seal("sealed")
				sealed <- err
			}()
			select {
			case vol := <-waiting:
				if vol != alice.volume() {
					t.Fatalf("the seal waits for %s", vol)
				}
			case err := <-sealed:
				t.Fatalf("Seal returned (%v) while the last release was still ending the hold — a key may still be in memory", err)
			}
			// (the seal is waiting for the volume's lock, which the release
			// holds until its End has answered)
			select {
			case err := <-sealed:
				t.Fatalf("Seal returned (%v) while the last release was still ending the hold", err)
			default:
			}
			answer <- true
			rerr := <-released
			err = <-sealed
			if !stuck {
				if rerr != nil || err != nil {
					t.Fatalf("release %v, seal %v", rerr, err)
				}
				return
			}
			if rerr == nil {
				t.Fatal("the release of a hold that would not end said nil")
			}
			if err == nil || !strings.Contains(err.Error(), "alice") || !strings.Contains(err.Error(), "key may still be in memory") {
				t.Fatalf("Seal with the last release's hold not ended: %v — it must say so", err)
			}
		})
	}
}

// gatedEnd is a hold whose End waits for the test's answer.
type gatedEnd struct {
	*fakeHold
	entered chan struct{}
	answer  chan bool
	once    sync.Once
}

func (g *gatedEnd) End() error {
	g.once.Do(func() {
		close(g.entered)
		<-g.answer
	})
	return g.fakeHold.End()
}

// "migrating" is a state this xbind never writes. It is what a LATER
// release's migration leaves, and what a downgrade to this one meets: the
// plaintext home is the one in use, the volume beside it is partial. It
// resolves to the plaintext home; the partial volume is never opened and
// never touched (the re-review's D5).
func TestMigratingResolvesToThePlaintextHome(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice := acct("alice")
	mustWrite(t, filepath.Join(s.plainHome(alice), ".bashrc"), "her plaintext home, in use")
	mustWrite(t, filepath.Join(s.dir(alice), stateName), stateJSON(alice, StateMigrating))
	mustWrite(t, filepath.Join(s.dir(alice), volumeDir, volumeConf), "a later release's partial volume")
	mustWrite(t, filepath.Join(s.dir(alice), volumeDir, "aaaa"), "half a copy")
	if err := s.makeEnc(); err != nil {
		t.Fatal(err)
	}
	s.homes = s.homesNow()
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	if st, err := s.StateOf(alice); err != nil || st != StateMigrating {
		t.Fatalf("StateOf: %q %v", st, err)
	}
	if _, err := s.Acquire(alice); !errors.Is(err, ErrNotEncrypted) || !strings.Contains(err.Error(), "migrating") {
		t.Fatalf("Acquire: %v — the caller's plaintext path applies", err)
	}
	if err := s.Create(alice); !errors.Is(err, ErrHomeExists) {
		t.Fatalf("Create over a home that is migrating: %v", err)
	}
	if len(f.all()) != 0 || len(f.inits) != 0 {
		t.Fatal("the partial volume was opened, or another created")
	}
	if _, ok, _ := s.recorded(alice); ok {
		t.Fatal("a home that is not encrypted yet was written into the record as one")
	}
	if after := tree(t, filepath.Join(s.o.Root, "homes")); after != before {
		t.Fatalf("homes/ changed:\n%s\nwas:\n%s", after, before)
	}
}

// The root token's "owner" has no account and so no volume: every question
// about it answers ErrNotAnAccount — which is NOT a refusal of its
// sessions. Its home, homes/owner, is plain and is left exactly as it is;
// the terminal integration reads this error as "the plaintext home, as
// always" (and reads ErrStateUnreadable as "refuse").
func TestTheOwnerKeysHomeIsPlainAndUntouched(t *testing.T) {
	s, f := newTestStore(t, nil)
	mustWrite(t, filepath.Join(s.o.Root, "homes", "owner", ".claude", "settings.json"), "{}")
	mustWrite(t, filepath.Join(s.o.Root, "homes", "owner", ".ssh", "id_ed25519"), "the token's own")
	s.homes = s.homesNow()
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	owner := Account{ID: "owner", Instance: instanceOf("owner", 1)}
	for name, err := range map[string]error{
		"StateOf":                     func() error { _, err := s.StateOf(owner); return err }(),
		"Acquire":                     func() error { _, err := s.Acquire(owner); return err }(),
		"Create":                      s.Create(owner),
		"StateOf without an instance": func() error { _, err := s.StateOf(Account{ID: "owner"}); return err }(),
	} {
		if !errors.Is(err, ErrNotAnAccount) || errors.Is(err, ErrStateUnreadable) || errors.Is(err, ErrHomeDetached) || IsSealed(err) {
			t.Errorf("%s of the owner key: %v — want ErrNotAnAccount and nothing that means \"refuse\"", name, err)
		}
	}
	if s.Detached("owner", "") != nil || len(s.Kept(owner)) != 0 {
		t.Error("the owner key has homes listed")
	}
	if len(f.all()) != 0 || len(f.inits) != 0 {
		t.Fatal("a hold was started or a volume created for the owner key")
	}
	if after := tree(t, filepath.Join(s.o.Root, "homes")); after != before {
		t.Fatalf("homes/owner changed:\n%s\nwas:\n%s", after, before)
	}
	if _, err := os.Lstat(s.encRoot()); err == nil {
		t.Fatal("homes/.enc was made for the owner key")
	}
}

// The probe is never run where somebody waits (the review's note (c)): an
// open, a creation and a policy look answer the probe's last answer at
// once — under a volume's lock too — and a "no" whose wait is over is
// looked at again in the background, one look at a time; its answer is the
// next caller's.
func TestNobodyWaitsForAProbe(t *testing.T) {
	s, f := newTestStore(t, nil)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	s.clock = func() time.Time { return now }
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	// a probe that failed, its wait over, and the next look slow
	stuck, release := make(chan struct{}), make(chan struct{})
	var looks atomic.Int32
	s.mu.Lock()
	s.probe = probeState{ran: true, swept: true, why: errors.New("no space left on device"), failures: 1, last: now}
	s.mu.Unlock()
	now = now.Add(probeRetryMax)
	f.startFn = func(*fakeHold) error {
		if looks.Add(1) == 1 {
			close(stuck)
		}
		<-release
		return nil
	}
	done := make(chan struct{})
	s.reprobed = func() { close(done) }
	p := &Policy{Store: s, UID: func(string) (string, bool) { return alice.Instance, true }}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release) // (a run that failed: let a probe it started end)
		}
	})
	start := time.Now()
	acquired := make(chan error, 1)
	go func() { _, err := s.Acquire(alice); acquired <- err }()
	select {
	case err := <-acquired:
		if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "no space left") {
			t.Fatalf("an open: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("an open waited for a probe (under its volume's lock)")
	}
	<-stuck // the background look is under way, holding nothing a caller waits on
	if err := s.Create(acct("bob")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a creation: %v", err)
	}
	if _, err := p.Look("alice"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a look: %v", err)
	}
	if h := p.NewHome(); h.Encrypted || h.Why != WhyUnavailable {
		t.Fatalf("a new home's answer: %+v", h)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the callers waited %s for a probe", took)
	}
	if n := looks.Load(); n != 1 {
		t.Fatalf("%d looks at once — one at a time", n)
	}
	select {
	case <-release:
	default:
		close(release)
	}
	<-done
	f.mu.Lock()
	f.startFn = nil
	f.mu.Unlock()
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatalf("an open after the background look said yes: %v", err)
	}
	l.Release()
}

// xbind's Close refuses every open and creation from its first step on,
// for good (the review's note (d): a request that reached the store after
// it was closed started a hold the shutdown left) — and says xbind is
// stopping, not that the vault is sealed.
func TestCloseRefusesForGood(t *testing.T) {
	s, f := newTestStore(t, nil)
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-l.Done():
	default:
		t.Fatal("a hold outlived Close")
	}
	n := len(f.all())
	if _, err := s.Acquire(alice); !errors.Is(err, ErrStopping) || IsSealed(err) {
		t.Fatalf("an open after Close: %v", err)
	}
	if err := s.Create(acct("bob")); !errors.Is(err, ErrStopping) {
		t.Fatalf("a creation after Close: %v", err)
	}
	if len(f.all()) != n || len(s.Holding()) != 0 {
		t.Fatal("a hold was started after Close")
	}
	l.Release()
}

// A seal ends every account's sessions and hold at once (the review's F6:
// one after the other, each waiting for its sessions and then for its
// hold, a seal of a few people outlasted every client). Each EndSessions
// here returns only once all of them have been called: one at a time,
// the seal would wait for the first forever (the guard's 30 s fail it).
func TestSealEndsEveryAccountAtOnce(t *testing.T) {
	s, f := newTestStore(t, nil)
	people := []Account{acct("alice"), acct("bob"), acct("carol")}
	var leases []*Lease
	for _, a := range people {
		if err := s.Create(a); err != nil {
			t.Fatal(err)
		}
		l, err := s.Acquire(a)
		if err != nil {
			t.Fatal(err)
		}
		leases = append(leases, l)
	}
	var called sync.WaitGroup
	called.Add(len(people))
	all := make(chan struct{})
	go func() { called.Wait(); close(all) }()
	var late atomic.Bool
	s.o.EndSessions = func(a Account, _ string) int {
		called.Done()
		select {
		case <-all:
		case <-time.After(30 * time.Second):
			late.Store(true)
		}
		return 1
	}
	accounts, ended, err := s.Seal("sealed")
	if err != nil || len(accounts) != 3 || ended != 3 {
		t.Fatalf("the seal: %v %d %v", accounts, ended, err)
	}
	if late.Load() {
		t.Fatal("the seal ended one account's sessions at a time")
	}
	for _, h := range f.all() {
		if !h.closed.Load() {
			t.Fatal("a hold outlived the seal")
		}
	}
	for _, l := range leases {
		l.Release()
	}
}
