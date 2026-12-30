package resenc

// old.go: the calls of before a volume was had by who uses it. They do what
// they did, and nobody new calls them: whoever mounts without a hold can have
// the view taken from under him, and nobody would name him. Each goes with
// its last caller.
//
//	Hold, Ensure, Touch, Expire → Use, Held.Release, Held.Drop
//	Unmount                     → Exclude
//	UnmountIdle                 → CloseIdle, WatchIdle
//	Encrypted                   → Made
//	AtMountLimit                → LastFailure

import (
	"errors"
	"log/slog"
	"sync"
	"time"
)

// oldCaller is who the calls below are, where a name is asked for.
const oldCaller = "a program of xbind's"

// Hold takes a reference on a resource's view for one of its users until
// release: it isn't unmounted for idleness while held. It mounts nothing; the
// holder then Ensures it. release is idempotent.
func (m *Manager) Hold(scopeKey, name string) (release func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := &Held{m: m, vol: m.volumeOf(scopeKey, name), who: oldCaller}
	h.vol.holds[h] = true
	return sync.OnceFunc(func() {
		h.Release()
		m.mu.Lock()
		defer m.mu.Unlock()
		h.vol.used = m.now()
	})
}

// Ensure mounts a resource's view, making the volume where there is none,
// and answers its folder. It holds nothing. Each call tries, however lately
// one failed, and one for the other mode takes the view from who has it.
func (m *Manager) Ensure(resID, scopeKey, name string, singleTenant bool) (string, error) {
	m.mu.Lock()
	if vol := m.volumes[scopeKey+"/"+name]; vol != nil {
		vol.failed = nil
	}
	m.mu.Unlock()
	h, err := m.Use(Volume{Label: resID, ScopeKey: scopeKey, Name: name, SingleTenant: singleTenant}, oldCaller, 0, nil)
	if err != nil {
		return "", err
	}
	h.Release()
	return h.Dir, nil
}

// Touch restarts a mounted view's idle clock. false, and a no-op, for a view
// that isn't up, or that is being taken down right now: the use Ensures it
// instead, which waits for that and mounts it again.
func (m *Manager) Touch(scopeKey, name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	vol := m.volumes[scopeKey+"/"+name]
	if vol == nil || vol.view == nil || vol.closing || vol.view.epoch != m.epoch || !vol.view.server.Alive() {
		return false
	}
	vol.used, vol.view.shared = m.now(), true
	return true
}

// Expire ends a mounted view's idle clock at once, unless something holds it:
// a view mounted for one pass only is then due at the next UnmountIdle.
func (m *Manager) Expire(scopeKey, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if vol := m.volumes[scopeKey+"/"+name]; vol != nil && len(vol.holds) == 0 {
		vol.used = time.Time{}
	}
}

// UnmountIdle unmounts every user partition's view that nobody holds and
// nobody used since before now-idle, and for which keep (nil: none) doesn't
// answer true: the broker's word that its partition's instance runs, which
// restarts its idle clock at now. Other views stay mounted until a seal. It
// answers what it unmounted.
func (m *Manager) UnmountIdle(now time.Time, idle time.Duration, keep func(scopeKey, name string) bool) []Mount {
	for _, mt := range m.Mounts() {
		if PartitionVolume(mt.ScopeKey) && keep != nil && keep(mt.ScopeKey, mt.Name) {
			m.mu.Lock()
			m.volumeOf(mt.ScopeKey, mt.Name).used = now
			m.mu.Unlock()
		}
	}
	return m.closeWhere(forever, func(vol *volume) bool { return PartitionVolume(vol.scopeKey) && now.Sub(vol.used) >= idle })
}

// Unmount unmounts one resource's view whoever uses it (the ciphertext
// stays), and waits for its gocryptfs. One that something in xbind's own
// namespace has open stays, and is an error.
func (m *Manager) Unmount(scopeKey, name string) error {
	m.mu.Lock()
	vol := m.volumeOf(scopeKey, name)
	m.mu.Unlock()
	if err := vol.take(workWait); err != nil {
		return err
	}
	defer vol.let()
	if err := m.unmount(vol, busyGrace, false); err != nil {
		return err
	}
	for _, l := range m.settle(vol, exitGrace) {
		l.said = true // it was taken from who has it: he counts, only nobody asked
		slog.Warn("resource encryption: a gocryptfs still runs after its view was unmounted; the view's next mount ends it first", "volume", vol.key)
	}
	return nil
}

// Encrypted reports whether a resource's volume was ever made; also false
// where that can't be said.
func (m *Manager) Encrypted(scopeKey, name string) bool {
	made, err := m.Made(scopeKey, name)
	return err == nil && made
}

// AtMountLimit reports whether the last try to mount a volume was refused at
// the server's limit: what a tile that waits for it can say.
func (m *Manager) AtMountLimit(scopeKey, name string) bool {
	return errors.Is(m.LastFailure(scopeKey, name), ErrMountLimit)
}
