package term

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
)

// holdEnvWait bounds how long HoldEnv waits for killed sessions to let go.
var holdEnvWait = 5 * time.Second

// acquireEnv reserves the persistent layer for key if free (only one live
// session may mount a given component's layer at a time — concurrent overlay
// mounts of the same upperdir would corrupt it). Returns false if already held.
func (m *Manager) acquireEnv(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.envHeld[key] {
		return false
	}
	m.envHeld[key] = true
	return true
}

func (m *Manager) releaseEnv(key string) {
	m.mu.Lock()
	delete(m.envHeld, key)
	m.mu.Unlock()
}

// HoldEnv takes a component's persistent terminal layer (.xbin/term/<key>/)
// out of use so xbind can replace or remove it — a restore swaps a rebuilt
// layer in (broker.HoldTermEnv, WP-9), offload-full and ResetEnv remove it
// (WP-9b): every live session holding it is killed and,
// once they have torn down (their overlay unmounted), the layer is held until
// release, so a session opened meanwhile gets an ephemeral upper instead.
//
// So are the sessions on several tiles that have rel among their others
// (several.go): they hold no layer of its, and would write on in the
// source that is emptied or put back next.
func (m *Manager) HoldEnv(rel string) (release func(), err error) {
	release, err = m.holdLayer(termKey(rel), rel, TileReplaced)
	if err != nil {
		return nil, err
	}
	err = m.stopWhere(func(sp sessionPart) bool { return sp.beside && sp.tile == rel }, func(s *Session) bool { return s.other(rel) != nil }, rel, m.telling(rel, TileReplaced))
	if err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// HoldLayer is HoldEnv for layer key itself (.xbin/term/<key>): a creation
// route holds every layer it moves aside — a tile's, its directories', a
// nested tile's (broker claimTileNames).
func (m *Manager) HoldLayer(key string) (release func(), err error) {
	return m.holdLayer(key, ".xbin/term/"+key)
}

// holdLayer is HoldEnv for layer key (a tile's, or a person's on a
// partitioned tile); rel names it in the refusal, and in what its session
// says when it is ended for why (tileend.go).
func (m *Manager) holdLayer(key, rel string, why ...TileEnd) (release func(), err error) {
	killed := map[*Session]bool{}
	deadline := time.Now().Add(holdEnvWait)
	for {
		if m.acquireEnv(key) {
			var once sync.Once
			return func() { once.Do(func() { m.releaseEnv(key) }) }, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("a terminal session on %s still holds its layer", rel)
		}
		var victims []*Session
		m.mu.Lock()
		for _, s := range m.sessions {
			if s.envKey == key && !killed[s] {
				killed[s] = true
				victims = append(victims, s)
			}
		}
		m.mu.Unlock()
		for _, s := range victims {
			m.telling(rel, why...)(s)
			s.kill()
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ResetEnv wipes the persistent terminal layer of rel (a tile, or a
// directory inside one: dirLayer) back to the base rootfs: the sessions
// holding it are killed and the layer held (HoldEnv) — their overlays
// unmounted, none mounting it anew while it goes — then it is removed
// (removeLayer) and released. A session that won't let go fails the reset
// with the layer untouched. A path in no tile has none: nothing to reset.
func (m *Manager) ResetEnv(rel string) error {
	key := m.dirLayer(rel)
	if key == "" {
		return nil
	}
	return m.resetLayer(key, rel)
}

// resetLayer is ResetEnv for layer key.
func (m *Manager) resetLayer(key, rel string) error {
	release, err := m.holdLayer(key, rel)
	if err != nil {
		return err
	}
	defer release()
	return m.removeLayer(m.layerDir(key)) // bind-ok: layerDir(key) is a terminal layer's directory under .xbin/term or .xbin/term-part, an entry xbind made; its session writes inside upper/, never the layer's entry
}

// callerLayer is the layer p's sessions on rel mount: on a partitioned
// tile a person's own (PD-22), else rel's (dirLayer). A person without a
// partition id yet, or a path in no tile, has no layer there: "".
func (m *Manager) callerLayer(p auth.Principal, rel string) string {
	if m.TilePartitioned == nil || p.UserID == "" {
		return m.dirLayer(rel)
	}
	tile, on := m.TilePartitioned(rel)
	if !on {
		return m.dirLayer(rel)
	}
	if m.PersonPartitionKey == nil {
		return ""
	}
	if key := m.PersonPartitionKey(p.UserID); key != "" {
		return partLayerKey(tile, key)
	}
	return ""
}

// ResetEnvFor is ResetEnv for the layer p's sessions on rel mount: p's own
// on a partitioned tile (the tile's stays), else the tile's.
func (m *Manager) ResetEnvFor(p auth.Principal, rel string) error {
	key := m.callerLayer(p, rel)
	if key == "" {
		return nil // no layer of p's there yet: nothing to reset
	}
	return m.resetLayer(key, rel)
}

// EnvStatusFor is EnvStatus for the layer p's sessions on rel mount.
func (m *Manager) EnvStatusFor(p auth.Principal, rel string) (exists, outdated bool) {
	key := m.callerLayer(p, rel)
	if key == "" {
		return false, false
	}
	return m.envStatusOf(key)
}

// removeLayer removes a terminal layer — a tree the sandbox wrote, whose
// upper holds files other sub-uids own in range mode, which xbind can't
// unlink — in a confined run with the file capabilities (confine.RemoveAll;
// WP-9b, plans/tile-sandbox-runtime.md §8.3).
func (m *Manager) removeLayer(dir string) error {
	if m.rmTree != nil {
		return m.rmTree(dir)
	}
	return confine.RemoveAll(context.Background(), dir) // bind-ok: a layer's own directory under .xbin/term or .xbin/term-part, made by xbind; its session writes inside upper/, never the layer's entry
}
