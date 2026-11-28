package broker

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
)

// Auth tier 2 (plans/auth.md §9): each scope's backends run under a
// dedicated uid allocated from uidBase. Requires xbind to stay root
// (--scope-uids). Effects:
//   - element identity is mechanical (/proc of siblings unreadable)
//   - elements cannot write source — theirs or anyone's (source dirs are
//     owned by the workspace owner; editing is terminal-only)
//   - vault and per-scope data dirs are enforced by file permissions
//
// The uid→scope mapping persists in .xbin/uids.json so uids stay stable
// across restarts (sqlite files etc. keep their owner).

const uidBase = 20000

type uidAllocator struct {
	path string

	mu    sync.Mutex
	next  int
	byKey map[string]int // scope path → uid
}

func newUIDAllocator(root string) (*uidAllocator, error) {
	a := &uidAllocator{
		path:  filepath.Join(root, ".xbin", "uids.json"),
		next:  uidBase,
		byKey: map[string]int{},
	}
	if b, err := os.ReadFile(a.path); err == nil {
		_ = json.Unmarshal(b, &a.byKey)
		for _, uid := range a.byKey {
			if uid >= a.next {
				a.next = uid + 1
			}
		}
	}
	slog.Info("auth tier 2: per-scope uids enabled", "base", uidBase, "allocated", len(a.byKey))
	return a, nil
}

func (a *uidAllocator) uidFor(scope string) int {
	if scope == "" {
		scope = "\x00workspace"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if uid, ok := a.byKey[scope]; ok {
		return uid
	}
	uid := a.next
	a.next++
	a.byKey[scope] = uid
	b, _ := json.MarshalIndent(a.byKey, "", "  ")
	_ = fsutil.WriteFileAtomic(a.path, b, 0o644)
	return uid
}

// chownScopeData hands a scope's resource dir to its uid so backends can
// open their sqlite/blob files directly. Whatever that uid can write there
// it can plant — a link to the vault's key file, a hard link to a file
// outside, a directory swapped for a link mid-walk — and this runs as root:
// a chown that follows one hands that file to the scope (the sweep of
// 2026-11-27, L1; filepath.Walk and os.Chown by path, up to v0.3.85). So the
// tree is walked by descriptor and nothing is followed (chownTree).
func (a *uidAllocator) chownScopeData(dir, scope string) {
	uid := a.uidFor(scope)
	if err := chownTree(dir, uid, uid); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("auth tier 2: a scope's data directory wasn't wholly handed to its uid", "dir", dir, "err", err)
	}
}

// SpawnUser is installed into the runner when tier 2 is enabled.
func (b *Broker) SpawnUser(c *registry.Component) *syscall.Credential {
	if b.uids == nil {
		return nil
	}
	uid := uint32(b.uids.uidFor(c.Scope))
	return &syscall.Credential{Uid: uid, Gid: uid}
}
