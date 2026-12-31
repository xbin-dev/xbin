// Package resenc keeps the files and databases of tiles encrypted on disk.
// Each filesystem, sqlite and blob resource is a volume of its own, with a
// gocryptfs of its own while it is in use:
//
//   - the ciphertext lies under data/resources-enc/<scopeKey>/<name>/: what a
//     stolen disk, a backup of it or a snapshot shows, names included;
//   - the decrypted view is mounted at .xbin/resenc/<scopeKey>/<name>/ and
//     bound from there into sandboxes, where it is an ordinary folder;
//   - the password is a 32-byte subkey that the vault derives (HKDF, label
//     "fs:<res>"). It exists in memory while the vault is unsealed, and never
//     on disk (plans/vault-data.md).
//
// (kv values pass through the broker, which encrypts them itself.)
//
// # When a volume is mounted
//
// While somebody has it, and for a while after. The kernel can't be asked
// whether a view is in use: a sandbox has a bind of its own, in its own
// namespace; xbind's unmount succeeds all the same, the gocryptfs goes on
// serving that sandbox, and the next mount has to end it in the middle of its
// writes, because two gocryptfs on one ciphertext destroy it. So whoever uses
// a view says so here, first:
//
//   - [Manager.Use]: everybody who reads or writes a view, or gives it to a
//     sandbox. The volume is counted as his, then mounted, and stays so until
//     he lets go ([Held.Release]), which he does when the last process that
//     can reach the view is gone.
//   - [Manager.Exclude]: an act that needs the volume for itself (a reset, a
//     restore, a delete, a move or copy of the ciphertext). Nobody new gets
//     it, who has it is waited for and named if he stays, and then no view
//     and no gocryptfs is left until the act is done. Only then may the
//     ciphertext be touched.
//   - [Manager.CloseIdle] unmounts what nobody has had for a while.
//   - [Manager.UnmountAll] is a seal and [Manager.Close] the end of xbind:
//     both take every view from whoever has it.
//   - [Manager.RecoverStale] is for the boot: what a killed xbind left.
//
// The order that makes it safe: who uses a volume counts himself first and
// looks for an act afterwards, an act marks itself first and looks for users
// afterwards, so one of them always sees the other. The idle pass judges
// "nobody has it" and shuts the way in one step.
package resenc

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Manager keeps one workspace's volumes. Safe for concurrent use.
//
// It has two kinds of locks. A volume's work is held across a mount or an
// unmount of that volume, and nobody has two; mu guards every count and flag,
// is held for moments, and comes after work.
type Manager struct {
	root      string                             // the workspace
	derive    func(label string) ([]byte, error) // the vault barrier's DeriveKey
	kernel    Kernel
	available bool // there is a gocryptfs
	now       func() time.Time
	step      func(at string)
	// OnEvent, if set, is told what a volume's gocryptfs says of its files
	// (events.go). Set before the first volume is used.
	OnEvent func(Event)

	mu       sync.Mutex
	turn     *sync.Cond         // on mu: something changed that somebody may wait for (await)
	volumes  map[string]*volume // by key; a record stays once it is made
	acts     map[string]string  // folder → the act that has everything in it for itself (Exclude)
	epoch    uint64             // how many seals there were: a view of an earlier one is over
	closed   bool               // xbind is stopping: nothing mounts any more
	mounting [2]int             // mounts under way, by kind
	places   [2]int             // how many there may be
	idle     [2]time.Duration   // how long a view stays that nobody has, by kind; < 0: until a seal
	up       int                // views mounted
	lost     int                // Lost
	over     chan struct{}      // closed by Close: ends WatchIdle

	swept chan struct{} // closed once what an earlier xbind left has ended (RecoverStale)
}

// New builds a Manager. bin is the gocryptfs to run (Resolve), "" where there
// is none; derive is the barrier's DeriveKey, which refuses while the vault
// is sealed.
func New(root, bin string, derive func(string) ([]byte, error)) *Manager {
	g := &gocryptfs{root: root, bin: bin, keeps: os.Getenv(undoEnv) == "on"}
	m := NewOn(root, g, derive)
	m.available = bin != ""
	g.heard = func(e Event) {
		if m.OnEvent != nil {
			m.OnEvent(e)
		}
	}
	return m
}

// NewOn is New over another Kernel: a test's (resenctest).
func NewOn(root string, k Kernel, derive func(string) ([]byte, error)) *Manager {
	m := &Manager{root: root, derive: derive, kernel: k, available: true, now: time.Now, step: func(string) {},
		volumes: map[string]*volume{}, acts: map[string]string{}, places: mountPlaces(), idle: idleSetting(os.Getenv(idleEnv)),
		over: make(chan struct{}), swept: make(chan struct{})}
	m.turn = sync.NewCond(&m.mu)
	close(m.swept)
	return m
}

// OnStep has f called between the steps of every call below, by whoever takes
// them and with mu free: a test forces an order of events with it. f is set
// before the Manager is used.
func (m *Manager) OnStep(f func(at string)) { m.step = f }

// SetClock has the Manager read the time from now, for tests.
func (m *Manager) SetClock(now func() time.Time) { m.now = now }

// Available reports whether encryption can run (a gocryptfs was found).
func (m *Manager) Available() bool { return m.available }

// plainSegment: s names one directory entry — no separator, not . or ..,
// no NUL.
func plainSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00")
}

// deploymentsLevel is the directory level, inside data/resources-enc and
// .xbin/resenc, that holds the volumes of every tile deployment but main;
// partitionsLevel the one that holds user partitions' volumes
// (plans/partitions/03 §B.1).
const (
	deploymentsLevel = ".deployments"
	partitionsLevel  = ".partitions"
)

// dirKeyOK: scopeKey is one of the three shapes a resource's directory key
// takes. main's is one plain segment, a scope key, which never starts with
// "." (no scope directory does), so it can't reach the other levels. Every
// other deployment's is exactly ".deployments/<scope>/<deployment>/fs", and
// a user partition's ".partitions/<scope>/<deployment>/<partition>/fs", each
// middle part a plain segment that doesn't start with "." either: the
// broker's encoded scope, a deployment name, a partition key.
func dirKeyOK(scopeKey string) bool {
	if plainSegment(scopeKey) {
		return scopeKey[0] != '.'
	}
	parts := strings.Split(scopeKey, "/")
	switch {
	case len(parts) == 4 && parts[0] == deploymentsLevel,
		len(parts) == 5 && parts[0] == partitionsLevel:
	default:
		return false
	}
	for _, p := range parts[1 : len(parts)-1] {
		if !plainSegment(p) || p[0] == '.' {
			return false
		}
	}
	return parts[len(parts)-1] == "fs"
}

// PartitionVolume reports whether scopeKey is a user partition's directory
// key.
func PartitionVolume(scopeKey string) bool {
	return strings.HasPrefix(scopeKey, partitionsLevel+"/") && dirKeyOK(scopeKey)
}

// CipherDir is the on-disk ciphertext directory for a resource.
func (m *Manager) CipherDir(scopeKey, name string) string {
	return filepath.Join(m.root, "data", "resources-enc", scopeKey, name)
}

// MountDir is the (runtime) decrypted mountpoint bound into sandboxes.
func (m *Manager) MountDir(scopeKey, name string) string { return MountPath(m.root, scopeKey, name) }

// MountPath is the decrypted mountpoint of a resource of the workspace at
// root, as a Manager on it mounts it: the canonical path the runner
// re-derives for a shared resource of a partitioned scope.
func MountPath(root, scopeKey, name string) string {
	return filepath.Join(root, ".xbin", "resenc", scopeKey, name)
}

// LeftPath is where files lie, unencrypted, that somebody wrote to a view's
// folder while the view was down (bareFolder): those of the volume, or of every
// volume, at folder, a folder as Exclude has them. Whoever removes volumes
// removes these with them.
func LeftPath(root, folder string) string {
	return filepath.Join(root, ".xbin", "resenc-left", filepath.FromSlash(folder))
}

// confFile is a volume's own file of settings: its key, encrypted with the
// password, and how the password is stretched.
const confFile = "gocryptfs.conf"

// Made says whether a volume was ever made: true where it lies on the disk;
// false, with no error, where nothing was ever stored. Anything else is an
// error and no answer: its folder can't be read, or it holds files but no
// gocryptfs.conf. A backup that took that for "no" would leave the volume out
// and call itself complete, a download would say that there are no files.
func (m *Manager) Made(scopeKey, name string) (bool, error) {
	dir := m.CipherDir(scopeKey, name)
	conf := filepath.Join(dir, confFile)
	_, err := os.Lstat(conf)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	m.step("made: no settings yet")
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	for _, e := range ents {
		if n := e.Name(); n != confFile+".tmp" && n != "gocryptfs.diriv" { // these two alone: its making was cut short
			if _, err := os.Lstat(conf); err == nil {
				return true, nil // somebody made it between the two looks
			}
			return false, fmt.Errorf("%s holds files but no %s", dir, confFile)
		}
	}
	return false, nil
}

// Mounted reports whether a volume's view is mounted right now. It is a
// question for tests and for a page of figures: who wants to use the view
// asks for it (Use).
func (m *Manager) Mounted(scopeKey, name string) bool {
	return m.kernel.Mounted(m.MountDir(scopeKey, name))
}

// Failures is why volumes couldn't be mounted the last time that was tried, by
// their keys, <scopeKey>/<name>. One is out of it once a mount of it has worked,
// or an act had it for itself. It tries nothing.
func (m *Manager) Failures() map[string]error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]error{}
	for key, vol := range m.volumes {
		if vol.failed != nil && key != vol.dir { // (not a view that is one caller's alone: view.go)
			out[key] = vol.failed
		}
	}
	return out
}

// Mount is one view that is mounted: its volume, and its mode.
type Mount struct {
	ScopeKey, Name string
	SingleTenant   bool
}

// Mounts lists the views that are mounted, sorted.
func (m *Manager) Mounts() []Mount {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Mount, 0, m.up)
	for _, vol := range m.volumes {
		if vol.view != nil && vol.key != vol.dir { // (not a view that is one caller's alone: view.go)
			out = append(out, vol.mount())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ScopeKey != out[j].ScopeKey {
			return out[i].ScopeKey < out[j].ScopeKey
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Holders lists who has which volume now, by its key <scopeKey>/<name>: for
// tests, which want nobody left at their end.
func (m *Manager) Holders() map[string][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]string{}
	for key, vol := range m.volumes {
		if who := names(vol.holds); len(who) > 0 {
			out[key] = who
		}
	}
	return out
}

// Lost is how often a gocryptfs went on serving a view that nobody had: how
// often somebody uses a view and doesn't say so. Each time is an error in the
// log ("still in use by somebody xbind doesn't count"), because the volume's
// next mount has to end that gocryptfs under him. It is 0 at the end of every
// test.
func (m *Manager) Lost() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lost
}

// password derives the gocryptfs password for a resource: base64 of a 32-byte
// HKDF subkey. The raw key is zeroed before returning.
func (m *Manager) password(resID string) (string, error) {
	k, err := m.derive("fs:" + resID)
	if err != nil {
		return "", err
	}
	pw := base64.RawStdEncoding.EncodeToString(k)
	for i := range k {
		k[i] = 0
	}
	return pw, nil
}

// kindOf is how dear a mount of the volume whose ciphertext is at cipher is:
// what its gocryptfs.conf says about the stretching of its password. One
// that isn't there yet will be a cheap one.
func kindOf(cipher string) int {
	var conf struct{ ScryptObject struct{ N int } }
	b, err := os.ReadFile(filepath.Join(cipher, confFile))
	if err == nil && json.Unmarshal(b, &conf) == nil && conf.ScryptObject.N > 1<<volumeScryptN {
		return dear
	}
	return cheap
}

// absPath is p made absolute (p itself when that fails).
func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}
