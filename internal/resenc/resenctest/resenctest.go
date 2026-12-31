// Package resenctest stands in for gocryptfs and FUSE, for the tests of
// whoever uses resenc: a view is a plain folder that is there while its volume
// is mounted, and a sandbox's bind of it is a [Bind].
//
//	m, k := resenctest.New(t, root, derive)
//
// Everything else is the real Manager. The volume's files lie beside its
// gocryptfs.conf while it isn't mounted, so removing or copying the ciphertext
// means the same as it does for a real one, and a view that is gone leaves
// nothing at its path. What must never happen to a volume fails the test when
// it does (Kernel.Wrong): a second gocryptfs on one ciphertext, a view
// unmounted or its gocryptfs ended under somebody who uses it, a ciphertext
// taken away from under its view, plain files where a view was.
package resenctest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// Kernel is a resenc.Kernel made of a map. The fields are set before it is
// used.
type Kernel struct {
	// Fail is asked before a mount (nil: all work). Its error is what
	// gocryptfs says.
	Fail func(v resenc.View) error
	// Search is called before the machine's processes are looked at for the
	// gocryptfs of an earlier xbind (nil: nothing).
	Search func()
	// Lingers is how long a gocryptfs takes to end once nobody has its view.
	Lingers time.Duration

	mu     sync.Mutex
	turn   *sync.Cond         // on mu: a gocryptfs ended
	runs   map[string]*Server // the gocryptfs that run, by their ciphertext's folder
	views  map[string]*Server // what is mounted, by its folder; its gocryptfs can be dead
	log    []string
	wrong  []string
	sealed bool // Sealing: views may be ended under who has them
}

// Server is one gocryptfs, a resenc.Server.
type Server struct {
	k       *Kernel
	view    resenc.View
	mounted bool // in xbind's namespace
	binds   int
	open    int
	ended   bool
}

// NewKernel makes one for t, which fails if anything went wrong by its end.
func NewKernel(t testing.TB) *Kernel {
	k := &Kernel{runs: map[string]*Server{}, views: map[string]*Server{}}
	k.turn = sync.NewCond(&k.mu)
	t.Cleanup(func() {
		for _, w := range k.Wrong() {
			t.Errorf("volumes: %s", w)
		}
	})
	return k
}

// New is a Manager of the workspace at root over a Kernel of its own. The test
// fails if by its end somebody has used a view without being counted
// (Manager.Lost).
func New(t testing.TB, root string, derive func(string) ([]byte, error)) (*resenc.Manager, *Kernel) {
	k := NewKernel(t)
	m := resenc.NewOn(root, k, derive)
	t.Cleanup(func() {
		if n := m.Lost(); n > 0 {
			t.Errorf("volumes: %d times somebody used a view and wasn't counted as its user", n)
		}
	})
	return m, k
}

// conf is a volume's gocryptfs.conf, as far as anybody here reads it.
type conf struct {
	Creator      string
	ScryptObject struct{ N int }
	Password     string `json:",omitempty"` // its digest; "" opens with any
}

// Files is where a volume's files are kept while it isn't mounted, in its
// ciphertext's folder.
const Files = "files"

// Mount implements resenc.Kernel.
func (k *Kernel) Mount(v resenc.View) (resenc.Server, error) {
	if k.Fail != nil {
		if err := k.Fail(v); err != nil {
			return nil, err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.runs[v.Cipher] != nil {
		return nil, k.bad("a second gocryptfs on one ciphertext: %s", v.Cipher)
	}
	if err := k.volume(v); err != nil {
		return nil, err
	}
	if k.views[v.Dir] != nil {
		return nil, k.bad("a view mounted over another: %s", v.Dir)
	}
	if ents, err := os.ReadDir(v.Dir); err == nil && len(ents) > 0 {
		return nil, k.bad("plain files where the view of %s goes: %s and %d more", v.Cipher, ents[0].Name(), len(ents)-1)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(v.Dir), 0o700), remove(v.Dir), os.Rename(filepath.Join(v.Cipher, Files), v.Dir)); err != nil {
		return nil, err
	}
	s := &Server{k: k, view: v, mounted: true}
	k.runs[v.Cipher], k.views[v.Dir] = s, s
	mode := ""
	if v.SingleTenant {
		mode = "-single-tenant "
	}
	if v.ReadOnly {
		mode += "-ro "
	}
	k.log = append(k.log, "mount "+mode+v.Cipher)
	return s, nil
}

// volume makes v's volume where there is none and looks whether v's password
// is the one it was made with (mu held).
func (k *Kernel) volume(v resenc.View) error {
	digest := sha256.Sum256([]byte(v.Password))
	c, p := conf{Creator: "resenctest", Password: hex.EncodeToString(digest[:])}, filepath.Join(v.Cipher, "gocryptfs.conf")
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) && !v.ReadOnly {
		if ents, err := os.ReadDir(v.Cipher); len(ents) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the volume at %s has lost its key, or can't be read: %d files, %v", v.Cipher, len(ents), err) // (no new key beside what another one encrypted)
		}
		c.ScryptObject.N = 1 << 10
		b, _ = json.Marshal(c)
		id := make([]byte, 16)
		_, _ = rand.Read(id)
		k.log = append(k.log, "init "+v.Cipher)
		// (in gocryptfs's order: there are no files before there are settings)
		return errors.Join(os.MkdirAll(v.Cipher, 0o700), os.WriteFile(p, b, 0o600), os.WriteFile(filepath.Join(v.Cipher, "gocryptfs.diriv"), id, 0o600),
			os.MkdirAll(filepath.Join(v.Cipher, Files), 0o700))
	}
	if err != nil {
		return err
	}
	made := conf{}
	if json.Unmarshal(b, &made) == nil && made.Password != "" && made.Password != c.Password {
		return fmt.Errorf("exit status 12: Password incorrect.")
	}
	return os.MkdirAll(filepath.Join(v.Cipher, Files), 0o700)
}

// Unmount implements resenc.Kernel.
func (k *Kernel) Unmount(dir string, lazy bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.views[dir]
	if s == nil {
		return nil
	}
	if s.open > 0 && !lazy {
		return fmt.Errorf("fusermount3 -u %s: Device or resource busy", dir)
	}
	if s.binds > 0 && !s.ended && !k.sealed {
		_ = k.bad("the view of %s was unmounted under %d sandboxes that have it", s.view.Cipher, s.binds)
	}
	s.mounted = false
	delete(k.views, dir)
	k.log = append(k.log, "unmount "+dir)
	if _, err := os.Lstat(s.view.Cipher); err != nil {
		_ = k.bad("the ciphertext %s was taken away from under its view", s.view.Cipher)
		_ = os.RemoveAll(dir)
	} else if err := os.Rename(dir, filepath.Join(s.view.Cipher, Files)); err != nil {
		_ = k.bad("the files of %s can't be put back: %v", s.view.Cipher, err)
	}
	k.unused(s)
	return nil
}

// unused ends s if nobody has its view any more (mu held).
func (k *Kernel) unused(s *Server) {
	if s.mounted || s.binds > 0 || s.open > 0 || s.ended {
		return
	}
	if k.Lingers > 0 {
		time.AfterFunc(k.Lingers, func() {
			k.mu.Lock()
			defer k.mu.Unlock()
			k.end(s)
		})
		return
	}
	k.end(s)
}

// end is the end of s (mu held). Its mount stays, if it is still there.
func (k *Kernel) end(s *Server) {
	if s.ended = true; k.runs[s.view.Cipher] == s {
		delete(k.runs, s.view.Cipher)
	}
	k.turn.Broadcast()
}

// Mounted implements resenc.Kernel.
func (k *Kernel) Mounted(dir string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.views[abs(dir)] != nil
}

// MountedUnder implements resenc.Kernel.
func (k *Kernel) MountedUnder(dir string) (out []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for at := range k.views {
		if at == dir || strings.HasPrefix(at, dir+string(filepath.Separator)) {
			out = append(out, at)
		}
	}
	sort.Strings(out)
	return out
}

// Open implements resenc.Kernel.
func (k *Kernel) Open(dir string) (*os.Root, error) {
	if !k.Mounted(dir) {
		return nil, fmt.Errorf("%s: no view is mounted there", dir)
	}
	return os.OpenRoot(dir)
}

// Serving implements resenc.Kernel.
func (k *Kernel) Serving(folders ...string) map[string][]resenc.Server {
	if k.Search != nil {
		k.Search()
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	out := map[string][]resenc.Server{}
	for cipher, s := range k.runs {
		for _, f := range folders {
			if strings.HasPrefix(cipher, f+string(filepath.Separator)) {
				out[cipher] = append(out[cipher], s)
			}
		}
	}
	return out
}

// Alive implements resenc.Server.
func (s *Server) Alive() bool { return !s.Wait(0) }

// Wait implements resenc.Server.
func (s *Server) Wait(d time.Duration) bool {
	s.k.mu.Lock()
	defer s.k.mu.Unlock()
	late := d <= 0
	if !late && !s.ended {
		t := time.AfterFunc(d, func() { s.k.mu.Lock(); late = true; s.k.mu.Unlock(); s.k.turn.Broadcast() })
		defer t.Stop()
	}
	for !s.ended && !late {
		s.k.turn.Wait()
	}
	return s.ended
}

// End implements resenc.Server.
func (s *Server) End() error {
	s.k.mu.Lock()
	defer s.k.mu.Unlock()
	if !s.ended && !s.k.sealed && s.binds+s.open > 0 {
		_ = s.k.bad("the gocryptfs of %s was ended under %d who use it", s.view.Cipher, s.binds+s.open)
	}
	s.k.log = append(s.k.log, "end "+s.view.Cipher)
	s.k.end(s)
	return nil
}

// Users implements resenc.Server.
func (s *Server) Users() []string {
	s.k.mu.Lock()
	defer s.k.mu.Unlock()
	if s.binds+s.open == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%d binds, %d open files of the test", s.binds, s.open)}
}

// Device implements resenc.Server: the view is a folder, and on the device of
// all others.
func (s *Server) Device() uint64 {
	fi, err := os.Stat(s.view.Dir)
	if err != nil {
		return 0
	}
	return uint64(fi.Sys().(*syscall.Stat_t).Dev)
}

// Forget implements resenc.Server.
func (s *Server) Forget() {}

// Bind is a sandbox's own bind of a view: it keeps its gocryptfs running after
// xbind has unmounted the view.
type Bind struct{ s *Server }

// Bind binds the view at dir, as a sandbox that starts does. The bare folder
// is what it would get if none were mounted there, and is an error.
func (k *Kernel) Bind(dir string) (*Bind, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.views[abs(dir)]
	if s == nil {
		return nil, fmt.Errorf("%s: a sandbox bound the bare folder", dir)
	}
	s.binds++
	return &Bind{s}, nil
}

// Write is an error if the view is dead: what a sandbox gets for a write once
// its gocryptfs was ended.
func (b *Bind) Write() error {
	b.s.k.mu.Lock()
	defer b.s.k.mu.Unlock()
	if b.s.ended {
		return errors.New("transport endpoint is not connected")
	}
	return nil
}

// SingleTenant says in which mode the view is that it bound.
func (b *Bind) SingleTenant() bool { return b.s.view.SingleTenant }

// Close is the end of the sandbox.
func (b *Bind) Close() {
	b.s.k.mu.Lock()
	defer b.s.k.mu.Unlock()
	b.s.binds--
	b.s.k.unused(b.s)
}

// OpenFile is somebody in xbind's own namespace who has a file of the view at
// dir open, until closed: an unmount is refused meanwhile.
func (k *Kernel) OpenFile(dir string) (closed func(), err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.views[abs(dir)]
	if s == nil {
		return nil, fmt.Errorf("%s: a file opened in the bare folder", dir)
	}
	s.open++
	return sync.OnceFunc(func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		s.open--
		k.unused(s)
	}), nil
}

// Die ends the gocryptfs of the view at dir as a crash would: its mount stays,
// and answers nobody. false: there was none.
func (k *Kernel) Die(dir string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.views[abs(dir)]
	if s == nil || s.ended {
		return false
	}
	k.end(s)
	return true
}

// Serves reports whether a gocryptfs runs on the ciphertext in folder cipher:
// then nobody may remove, move or copy it.
func (k *Kernel) Serves(cipher string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.runs[abs(cipher)] != nil
}

// Sealing tells the Kernel that a seal, or xbind's stop, is under way (or
// over): views are ended under who has them, and that isn't wrong.
func (k *Kernel) Sealing(on bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sealed = on
}

// Log lists what was done, in order: "init <ciphertext>", "mount [-single-tenant
// ][-ro ]<ciphertext>", "unmount <view>", "end <ciphertext>".
func (k *Kernel) Log() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.log...)
}

// Mounts counts the mounts in Log.
func (k *Kernel) Mounts() (n int) {
	for _, l := range k.Log() {
		if strings.HasPrefix(l, "mount ") {
			n++
		}
	}
	return n
}

// Wrong lists what must never have happened. A test that wants to see it
// happen calls it, which empties it.
func (k *Kernel) Wrong() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := k.wrong
	k.wrong = nil
	return out
}

// bad notes what must never happen and answers it as an error (mu held).
func (k *Kernel) bad(format string, a ...any) error {
	err := fmt.Errorf(format, a...)
	if len(k.wrong) < 50 {
		k.wrong = append(k.wrong, err.Error())
	}
	return err
}

func abs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func remove(dir string) error {
	if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
