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
}

func (h *fakeHold) MountOf(name string) (*os.File, error) {
	select {
	case <-h.done:
		return nil, errors.New("the overlay's hold is gone")
	default:
	}
	if name != OwnOverlay {
		return nil, fmt.Errorf("this hold has no overlay %q", name)
	}
	h.mounts.Add(1)
	return os.Open(h.home)
}
func (h *fakeHold) Raw() (*os.File, error) { return h.MountOf(OwnOverlay) }
func (h *fakeHold) Done() <-chan struct{}  { return h.done }
func (h *fakeHold) Close() {
	h.closed.Store(true)
	h.once.Do(func() { close(h.done) })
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
	s.probed = true
	t.Cleanup(s.Close)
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

// A home's state: absent is plain; anything under homes/.enc/<id> that
// cannot be relied on is refused — never a guess.
func TestStateOf(t *testing.T) {
	s, _ := newTestStore(t, nil)
	state := func(st stateFile) string {
		st.V = stateVersion
		return fmt.Sprintf(`{"v":%d,"state":%q,"account":%q,"since":1}`, st.V, st.State, st.Account)
	}
	if st, err := s.StateOf("alice"); err != nil || st != StatePlain {
		t.Fatalf("no directory: %q %v", st, err)
	}
	for _, id := range []string{"owner", "", ".enc", ".probe-1", "a/b", "..", "ali ce", strings.Repeat("a", 65)} {
		if _, err := s.StateOf(id); !errors.Is(err, ErrNotAnAccount) {
			t.Errorf("StateOf(%q): %v, want ErrNotAnAccount", id, err)
		}
	}
	for _, c := range []struct {
		name  string
		setup func(dir string)
		want  State  // "" = refused
		says  string // in the refusal
	}{
		{"encrypted", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: StateEncrypted, Account: "u"}))
			mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		}, StateEncrypted, ""},
		{"migrating", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: StateMigrating, Account: "u"}))
		}, StateMigrating, ""},
		{"no state file", func(dir string) { mustMkdir(t, filepath.Join(dir, volumeDir)) }, "", "without its state.json"},
		{"an empty directory", func(dir string) { mustMkdir(t, dir) }, "", "without its state.json"},
		{"a corrupt state file", func(dir string) { mustWrite(t, filepath.Join(dir, stateName), `{"v":1,"state":"encr`) }, "", "unexpected end"},
		{"an empty state file", func(dir string) { mustWrite(t, filepath.Join(dir, stateName), ``) }, "", "state.json"},
		{"a state it does not know", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: "archived", Account: "u"}))
		}, "", `state "archived"`},
		{"state plain written down", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: StatePlain, Account: "u"}))
		}, "", `state "plain"`},
		{"a newer format", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), `{"v":2,"state":"encrypted","account":"u"}`)
		}, "", "format 2"},
		{"no format", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), `{"state":"encrypted","account":"u"}`)
		}, "", "format 0"},
		{"another account's", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: StateEncrypted, Account: "bob"}))
			mustWrite(t, filepath.Join(dir, volumeDir, volumeConf), "{}")
		}, "", `"bob"'s home`},
		{"encrypted without a volume", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: StateEncrypted, Account: "u"}))
			mustMkdir(t, filepath.Join(dir, volumeDir))
		}, "", "holds no volume"},
		{"a link where the directory is", func(dir string) {
			real := filepath.Join(filepath.Dir(dir), ".elsewhere")
			mustWrite(t, filepath.Join(real, stateName), state(stateFile{State: StateEncrypted, Account: "u"}))
			mustWrite(t, filepath.Join(real, volumeDir, volumeConf), "{}")
			if err := os.Symlink(real, dir); err != nil {
				t.Fatal(err)
			}
		}, "", "is not a directory"},
		{"a file where the directory is", func(dir string) { mustWrite(t, dir, "x") }, "", "is not a directory"},
		{"an unreadable state file", func(dir string) {
			mustWrite(t, filepath.Join(dir, stateName), state(stateFile{State: StateEncrypted, Account: "u"}))
			_ = os.Chmod(filepath.Join(dir, stateName), 0)
		}, "", "permission denied"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.says == "permission denied" && os.Getuid() == 0 {
				t.Skip("root reads everything")
			}
			s, f := newTestStore(t, nil)
			dir := s.dir("u")
			mustMkdir(t, filepath.Dir(dir))
			c.setup(dir)
			before := tree(t, filepath.Join(s.o.Root, "homes"))
			st, err := s.StateOf("u")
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
			if l, err := s.Acquire("u"); err == nil || !errors.Is(err, ErrStateUnreadable) {
				if l != nil {
					l.Release()
				}
				t.Fatalf("Acquire over an unreadable state: %v", err)
			}
			if err := s.Create("u"); !errors.Is(err, ErrHomeExists) {
				t.Fatalf("Create over an unreadable state: %v", err)
			}
			if len(f.all()) != 0 || len(f.inits) != 0 {
				t.Fatalf("a hold was started (%d) or a volume created (%d)", len(f.all()), len(f.inits))
			}
			if now := tree(t, filepath.Join(s.o.Root, "homes")); now != before {
				t.Fatalf("homes/ changed:\n%s\nwas:\n%s", now, before)
			}
		})
	}
}

// Create: an account with no home gets a volume whose state says so, by
// one rename; every other case is refused and changes nothing; a creation
// that fails leaves nothing behind and touches nothing else.
func TestCreate(t *testing.T) {
	s, f := newTestStore(t, nil)
	homes := filepath.Join(s.o.Root, "homes")
	// someone else's homes, of every kind: none of it may change
	mustWrite(t, filepath.Join(homes, "bob", ".bashrc"), "bob's")
	mustWrite(t, filepath.Join(homes, "owner", ".claude", "settings.json"), "{}")
	mustWrite(t, filepath.Join(homes, encDir, "carol", stateName), `{"v":1,"state":"encrypted","account":"carol","since":1}`)
	mustWrite(t, filepath.Join(homes, encDir, "carol", volumeDir, volumeConf), "carol's")
	mustWrite(t, filepath.Join(s.o.Root, "data", "home-copies", "bob", "hc_1", "meta.json"), "{}")
	others := func() string {
		return tree(t, filepath.Join(homes, "bob")) + tree(t, filepath.Join(homes, "owner")) + tree(t, filepath.Join(homes, encDir, "carol")) + tree(t, filepath.Join(s.o.Root, "data"))
	}
	before := others()

	if err := s.Create("alice"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if st, err := s.StateOf("alice"); err != nil || st != StateEncrypted {
		t.Fatalf("after Create: %q %v", st, err)
	}
	st, err := readState(s.dir("alice"), "alice")
	if err != nil || !st.Born || st.Account != "alice" || st.Since == 0 || st.V != stateVersion {
		t.Fatalf("the state written: %+v %v", st, err)
	}
	for _, name := range []string{stateName, lockName, filepath.Join(volumeDir, volumeConf)} {
		if fi, err := os.Lstat(filepath.Join(s.dir("alice"), name)); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if fi, _ := os.Stat(s.dir("alice")); fi.Mode().Perm() != 0o700 {
		t.Errorf("the home's directory is mode %o", fi.Mode().Perm())
	}
	if _, err := os.Lstat(s.plainHome("alice")); err == nil {
		t.Fatal("a plaintext home was made for a home born encrypted")
	}
	if ents, _ := os.ReadDir(filepath.Join(homes, encDir)); len(ents) != 2 {
		t.Fatalf("homes/.enc holds %v: a work directory was left", ents)
	}
	if len(f.inits) != 1 || !strings.Contains(f.inits[0], newPrefix+"alice-") {
		t.Fatalf("the volume was created at %v: not beside its place", f.inits)
	}

	// refused, and nothing changes
	homesBefore := tree(t, homes)
	for _, c := range []struct {
		id   string
		prep func()
		want error
		says string
	}{
		{"alice", nil, ErrHomeExists, "its state is encrypted"},
		{"carol", nil, ErrHomeExists, "its state is encrypted"},
		{"bob", nil, ErrHomeExists, "it is migrated, not replaced"},
		{"owner", nil, ErrNotAnAccount, "the owner key has no account"},
		{"../x", nil, ErrNotAnAccount, "not a plain account id"},
	} {
		err := s.Create(c.id)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("Create(%q): %v, want %v saying %q", c.id, err, c.want, c.says)
		}
	}
	// a link where the plaintext home would be is a home too
	if err := os.Symlink("/nonexistent", filepath.Join(homes, "dave")); err != nil {
		t.Fatal(err)
	}
	if err := s.Create("dave"); !errors.Is(err, ErrHomeExists) {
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
	fail := errors.New("gocryptfs -init: no space left on device")
	inner := s.initVolume
	s.initVolume = func(v sandbox.HoldVolume, o sandbox.HoldOptions) error {
		_ = inner(v, o) // it got as far as writing the volume's files
		return fail
	}
	if err := s.Create("erin"); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Fatalf("a failed creation: %v", err)
	}
	if st, err := s.StateOf("erin"); err != nil || st != StatePlain {
		t.Fatalf("after a failed creation: %q %v", st, err)
	}
	if now := tree(t, homes); now != homesBefore {
		t.Fatalf("a failed Create left something:\n%s\nwas:\n%s", now, homesBefore)
	}
	// … and one whose directory holds something unexpected is left, whole
	s.initVolume = func(v sandbox.HoldVolume, o sandbox.HoldOptions) error {
		_ = inner(v, o)
		mustWrite(t, filepath.Join(v.Cipher, "something-else"), "not ours to judge")
		return fail
	}
	if err := s.Create("erin"); err == nil {
		t.Fatal("a failed creation succeeded")
	}
	left, _ := filepath.Glob(filepath.Join(homes, encDir, newPrefix+"erin-*", volumeDir, "something-else"))
	if len(left) != 1 {
		t.Fatalf("a directory with an unexpected file in it was removed (found %v)", left)
	}
	s.initVolume = inner

	// sealed: no home is created, and the refusal says why
	sealed, _ := newTestStore(t, func(o *Options) {
		o.Derive = func(string) ([]byte, error) { return nil, vault.ErrSealed }
	})
	if err := sealed.Create("alice"); !IsSealed(err) || !errors.Is(err, vault.ErrSealed) {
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
	for _, id := range []string{"alice", "bob"} {
		if err := s.Create(id); err != nil {
			t.Fatal(err)
		}
	}
	la, err := s.Acquire("alice")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer la.Release()
	lb, err := s.Acquire("bob")
	if err != nil {
		t.Fatal(err)
	}
	defer lb.Release()
	holds := f.all()
	if len(holds) != 2 {
		t.Fatalf("%d holds", len(holds))
	}
	a, b := holds[0], holds[1]
	if a.key != wantPassword("home:alice") || b.key != wantPassword("home:bob") || a.key == b.key {
		t.Fatalf("the keys handed over: %q %q", a.key, b.key)
	}
	for _, l := range labels {
		if !strings.HasPrefix(l, "home:") {
			t.Errorf("a key was derived under %q", l)
		}
	}
	// the derived subkeys were zeroed (the password's own bytes are the
	// Store's, zeroed by keyPipe)
	for i, k := range derived {
		for _, c := range k {
			if c != 0 {
				t.Fatalf("derived key %d (%s) was not zeroed", i, labels[i])
			}
		}
	}
	if !a.locked {
		t.Error("the hold was started without the volume's lock taken")
	}
	v := a.spec.Volume
	if v.Cipher != filepath.Join(s.o.Root, "homes", ".enc", "alice", "vol") || v.Bin != s.o.Gocryptfs || v.Init {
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

// Every refusal says why, starts nothing, and never leads to the
// plaintext home.
func TestAcquireRefusals(t *testing.T) {
	t.Run("not encrypted", func(t *testing.T) {
		s, f := newTestStore(t, nil)
		mustWrite(t, filepath.Join(s.plainHome("alice"), ".bashrc"), "x")
		if _, err := s.Acquire("alice"); !errors.Is(err, ErrNotEncrypted) {
			t.Fatalf("a plaintext home: %v", err)
		}
		mustWrite(t, filepath.Join(s.dir("bob"), stateName), `{"v":1,"state":"migrating","account":"bob","since":1}`)
		if _, err := s.Acquire("bob"); !errors.Is(err, ErrNotEncrypted) || !strings.Contains(err.Error(), "migrating") {
			t.Fatalf("a migrating home: %v", err)
		}
		if _, err := s.Acquire("owner"); !errors.Is(err, ErrNotAnAccount) {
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
		if err := s.Create("alice"); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(s.plainHome("alice"), "kept-original"), "must not be opened")
		sealed = true
		_, err := s.Acquire("alice")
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
		// the lock was let go: the next open is not "already being served"
		sealed = false
		l, err := s.Acquire("alice")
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
				if err := s.Create("alice"); err != nil { // made while it could be
					t.Fatal(err)
				}
				mustWrite(t, filepath.Join(s.plainHome("alice"), "kept-original"), "must not be opened")
				o := s.o
				c.mod(&o)
				s2 := New(o)
				s2.start, s2.initVolume = s.start, s.initVolume
				n := len(f.all())
				_, err := s2.Acquire("alice")
				if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "is not opened any other way") {
					t.Fatalf("Acquire: %v", err)
				}
				if err := s2.Create("bob"); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), c.says) {
					t.Fatalf("Create: %v", err)
				}
				if len(f.all()) != n {
					t.Fatal("a hold was started")
				}
				if _, err := os.Lstat(s2.dir("bob")); err == nil {
					t.Fatal("a volume was made where it cannot be mounted")
				}
			})
		}
	})
	t.Run("the hold does not start", func(t *testing.T) {
		s, f := newTestStore(t, nil)
		if err := s.Create("alice"); err != nil {
			t.Fatal(err)
		}
		before := tree(t, s.dir("alice"))
		f.startFn = func(*fakeHold) error {
			return errors.New("gocryptfs: it exited before serving the volume: Password incorrect.")
		}
		_, err := s.Acquire("alice")
		if err == nil || !strings.Contains(err.Error(), "could not be mounted") || !strings.Contains(err.Error(), "Password incorrect") {
			t.Fatalf("a wrong key: %v", err)
		}
		if s.Open("alice") != 0 || len(s.Holding()) != 0 {
			t.Fatal("a failed open left a hold registered")
		}
		if now := tree(t, s.dir("alice")); now != before {
			t.Fatalf("a failed open changed the home's directory:\n%s\nwas:\n%s", now, before)
		}
		f.startFn = nil
		l, err := s.Acquire("alice") // the lock was let go
		if err != nil {
			t.Fatalf("the next open: %v", err)
		}
		l.Release()
	})
	t.Run("another xbind serves it", func(t *testing.T) {
		s, f := newTestStore(t, nil)
		if err := s.Create("alice"); err != nil {
			t.Fatal(err)
		}
		other, err := os.Open(filepath.Join(s.dir("alice"), lockName))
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
		if _, err := s.Acquire("alice"); err == nil || !strings.Contains(err.Error(), "already being served") {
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
		l, err := s.Acquire("alice")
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
	if err := s.Create("alice"); err != nil {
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
			l, err := s.Acquire("alice")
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
	if s.Open("alice") != n || fmt.Sprint(s.Holding()) != "[alice]" {
		t.Fatalf("open %d, holding %v", s.Open("alice"), s.Holding())
	}
	for i, l := range leases[:n-1] {
		l.Release()
		if i%2 == 0 {
			l.Release() // again: nothing
		}
		if holds[0].closed.Load() {
			t.Fatalf("the hold was ended with %d leases still out", n-1-i)
		}
	}
	if s.Open("alice") != 1 {
		t.Fatalf("open %d, want 1", s.Open("alice"))
	}
	leases[n-1].Release()
	if !holds[0].closed.Load() {
		t.Fatal("the last release did not end the hold")
	}
	if s.Open("alice") != 0 || len(s.Holding()) != 0 {
		t.Fatalf("after the last release: open %d, holding %v", s.Open("alice"), s.Holding())
	}
	if _, err := leases[0].Mount(); err == nil {
		t.Fatal("a mount from a released home's hold")
	}
	// the next open starts a new hold
	l, err := s.Acquire("alice")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if len(f.all()) != 2 || f.all()[1].closed.Load() {
		t.Fatalf("holds after a re-open: %d", len(f.all()))
	}
}

// A hold that ends by itself is reported once, with the account; nothing
// on disk changes; leases still out release nothing; the next open works.
func TestHoldDeath(t *testing.T) {
	var mu sync.Mutex
	var ended []string
	s, f := newTestStore(t, func(o *Options) {
		o.Ended = func(account, why string) {
			mu.Lock()
			ended = append(ended, account+": "+why)
			mu.Unlock()
		}
	})
	for _, id := range []string{"alice", "bob"} {
		if err := s.Create(id); err != nil {
			t.Fatal(err)
		}
	}
	a1, _ := s.Acquire("alice")
	a2, _ := s.Acquire("alice")
	b1, _ := s.Acquire("bob")
	if a1 == nil || a2 == nil || b1 == nil {
		t.Fatal("acquire")
	}
	before := tree(t, filepath.Join(s.o.Root, "homes"))
	alice := f.all()[0]
	alice.die()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(ended)
		mu.Unlock()
		if n > 0 && s.Open("alice") == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the death was not reported (ended %v, open %d)", ended, s.Open("alice"))
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-a1.Done():
	default:
		t.Fatal("a lease on a dead hold is not Done")
	}
	if s.Open("bob") != 1 || f.all()[1].closed.Load() {
		t.Fatal("another person's hold was ended")
	}
	if now := tree(t, filepath.Join(s.o.Root, "homes")); now != before {
		t.Fatalf("a death changed homes/:\n%s\nwas:\n%s", now, before)
	}
	// the next open: a new hold; the old leases release nothing of it
	a3, err := s.Acquire("alice")
	if err != nil {
		t.Fatalf("the next open: %v", err)
	}
	a1.Release()
	a2.Release()
	if s.Open("alice") != 1 || f.all()[2].closed.Load() {
		t.Fatalf("the old leases' release reached the new hold (open %d)", s.Open("alice"))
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
	s.o.Ended = func(string, string) {
		close(reporting)
		<-goOn
	}
	bob := f.all()[1]
	bob.die()
	<-reporting
	b2, err := s.Acquire("bob")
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
	if s.Open("bob") != 1 {
		t.Fatalf("open %d", s.Open("bob"))
	}
	b2.Release()
}

// A seal ends each person's sessions, then their hold, and no key
// outlives it: an open that was starting a hold closes it again.
func TestSeal(t *testing.T) {
	var mu sync.Mutex
	var order, ended []string
	s, f := newTestStore(t, nil)
	s.o.Ended = func(account, _ string) {
		mu.Lock()
		ended = append(ended, account)
		mu.Unlock()
	}
	s.o.EndSessions = func(account, why string) int {
		mu.Lock()
		defer mu.Unlock()
		for _, h := range f.all() {
			if strings.Contains(h.spec.Volume.Cipher, "/"+account+"/") && h.closed.Load() {
				order = append(order, "HOLD-CLOSED-BEFORE-SESSIONS:"+account)
			}
		}
		order = append(order, account+": "+why)
		return 2
	}
	for _, id := range []string{"alice", "bob", "carol"} {
		if err := s.Create(id); err != nil {
			t.Fatal(err)
		}
	}
	la, _ := s.Acquire("alice")
	lb, _ := s.Acquire("bob")
	// carol's open is under way when the seal comes
	starting, goOn := make(chan struct{}), make(chan struct{})
	f.startFn = func(h *fakeHold) error {
		close(starting)
		<-goOn
		return nil
	}
	got := make(chan error, 1)
	go func() {
		l, err := s.Acquire("carol")
		if l != nil {
			l.Release()
		}
		got <- err
	}()
	<-starting
	f.mu.Lock()
	f.startFn = nil
	f.mu.Unlock()
	accounts, n := s.Seal("The vault was sealed.")
	if fmt.Sprint(accounts) != "[alice bob]" || n != 4 {
		t.Fatalf("sealed %v, ended %d", accounts, n)
	}
	for _, h := range f.all() {
		if !h.closed.Load() {
			t.Fatalf("a hold outlived the seal: %s", h.spec.Volume.Cipher)
		}
	}
	close(goOn)
	if err := <-got; !errors.Is(err, errSealedMeanwhile) {
		t.Fatalf("the open that was under way: %v", err)
	}
	for _, h := range f.all() {
		if !h.closed.Load() {
			t.Fatalf("the hold started across the seal was kept: %s", h.spec.Volume.Cipher)
		}
	}
	if len(s.Holding()) != 0 {
		t.Fatalf("holding %v after a seal", s.Holding())
	}
	la.Release() // late, and harmless
	lb.Release()
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if fmt.Sprint(order) != "[alice: The vault was sealed. bob: The vault was sealed.]" {
		t.Errorf("sessions were ended as: %q", order)
	}
	if len(ended) != 0 {
		t.Errorf("a seal was reported as a death: %v", ended)
	}
	mu.Unlock()
	// unsealed again: homes open as before
	l, err := s.Acquire("alice")
	if err != nil {
		t.Fatalf("after the seal: %v", err)
	}
	l.Release()
}

// Opens, mounts, releases, deaths and seals, all at once, many times:
// every hold that was started is ended, nothing is left registered, and a
// lease's hold is never one that was closed under it without the lease
// being Done.
func TestOpenCloseRaces(t *testing.T) {
	s, f := newTestStore(t, nil)
	ids := []string{"alice", "bob", "carol"}
	for _, id := range ids {
		if err := s.Create(id); err != nil {
			t.Fatal(err)
		}
	}
	var deaths atomic.Int32
	s.o.Ended = func(string, string) { deaths.Add(1) }
	stop := make(chan struct{})
	var wg, bg sync.WaitGroup
	for g := 0; g < 12; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewSource(int64(g)))
			for i := 0; i < 300; i++ {
				id := ids[r.Intn(len(ids))]
				l, err := s.Acquire(id)
				if err != nil {
					if !errors.Is(err, errSealedMeanwhile) {
						t.Errorf("acquire %s: %v", id, err)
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
				s.Seal("sealed")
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
	s.Seal("the end")
	// (a watcher may still be forgetting a hold that died last)
	deadline := time.Now().Add(5 * time.Second)
	for len(s.Holding()) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(s.Holding()) != 0 {
		t.Fatalf("holding %v at the end", s.Holding())
	}
	s.mu.Lock()
	locks := len(s.locks)
	s.mu.Unlock()
	deadline = time.Now().Add(5 * time.Second)
	for locks != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		s.mu.Lock()
		locks = len(s.locks)
		s.mu.Unlock()
	}
	if locks != 0 {
		t.Fatalf("%d account locks left", locks)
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
	for _, id := range ids {
		lk, err := os.Open(filepath.Join(s.dir(id), lockName))
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(lk.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Errorf("%s's lock is still held: %v", id, err)
		}
		lk.Close()
	}
	t.Logf("%d holds started and ended, %d deaths reported", len(hs), deaths.Load())
}

// The probe: its answer and its reason; what it made is gone again and
// nothing else under homes/ changed; asked again it does not run again.
func TestProbe(t *testing.T) {
	s, f := newTestStore(t, nil)
	homes := filepath.Join(s.o.Root, "homes")
	mustWrite(t, filepath.Join(homes, "bob", ".bashrc"), "bob's")
	mustWrite(t, filepath.Join(homes, encDir, "carol", stateName), `{"v":1,"state":"encrypted","account":"carol","since":1}`)
	mustWrite(t, filepath.Join(homes, encDir, "carol", volumeDir, volumeConf), "carol's")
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
	if strings.TrimSpace(hs[0].key) == "" || hs[0].key == wantPassword("home:"+filepath.Base(filepath.Dir(hs[0].spec.Volume.Cipher))) {
		t.Errorf("the probe's key: %q — it has a random one of its own, nothing of the vault's", hs[0].key)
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
			if ents, _ := os.ReadDir(s.encRoot()); len(ents) != 0 {
				t.Fatalf("the failed probe left %v under homes/.enc", ents)
			}
		})
	}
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
