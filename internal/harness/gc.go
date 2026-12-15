package harness

// gc.go — what goes (D339 step 7), and the launchers' holds. Kept: each
// harness's active release and the one before it. Any other goes once it
// has been retired for 72 hours and no live sandbox this xbind started
// holds it (a launch takes a hold on every release it puts on PATH). At
// boot: every staging directory (an install a stop cut short) and every
// release directory state.json doesn't name (one a stop cut off between
// its rename and the state's write). Nothing is walked but the store's own
// directories — names read, never followed — and everything is removed
// through internal/confine.

import (
	"context"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// retireKeep is how long a retired release stays before GC may take it.
const retireKeep = 72 * time.Hour

// holds counts the live sandboxes holding each release ("<id>/<release>").
type holds struct {
	mu sync.Mutex
	n  map[string]int
}

func (h *holds) take(keys []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.n == nil {
		h.n = map[string]int{}
	}
	for _, k := range keys {
		h.n[k]++
	}
}

func (h *holds) drop(keys []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range keys {
		if h.n[k]--; h.n[k] <= 0 {
			delete(h.n, k)
		}
	}
}

func (h *holds) held(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n[key] > 0
}

// Mount is what one sandbox launch adds for the store: the bind of the
// store's store/ directory, read-only at MountPoint — always, even empty,
// so a long-lived sandbox sees a release installed after it started — and
// the PATH entries of the active releases its base doesn't carry (bases.go),
// before sandbox.RootfsPATH. Its releases are held until Release. The zero
// Mount (no store: isolation off, or no service) adds nothing.
type Mount struct {
	Bind   sandbox.Bind
	Prefix string // "" none: the PATH is sandbox.RootfsPATH, as without a store
	hold   *Hold
}

// Has reports a Mount that binds the store.
func (m Mount) Has() bool { return m.Bind.Dst != "" }

// PATH is the launch's PATH: the prefix, then the base's.
func (m Mount) PATH() string { return withPrefix(m.Prefix) }

// Readable is what a read guard must let the sandbox read: the bind's
// mount point (none for the zero Mount).
func (m Mount) Readable() []string {
	if !m.Has() {
		return nil
	}
	return []string{m.Bind.Dst}
}

// Release gives back the launch's holds (once its sandbox is gone).
func (m Mount) Release() { m.hold.Release() }

func withPrefix(prefix string) string {
	if prefix == "" {
		return sandbox.RootfsPATH
	}
	return prefix + ":" + sandbox.RootfsPATH
}

// Hold is a long-lived sandbox's claim on the releases it was shown, for
// the base it runs on (a tile sandbox: each command it runs takes the PATH
// of its start, Prefix): the ones on every PATH it handed out stay until
// Release.
type Hold struct {
	s    *Service
	base string
	mu   sync.Mutex
	keys []string
	done bool
}

// NewHold is a hold for a sandbox on the base at path ("" the current
// one) with nothing in it yet; nil on a nil or unavailable service.
func (s *Service) NewHold(base string) *Hold {
	if s == nil || !s.Available() {
		return nil
	}
	return &Hold{s: s, base: base}
}

// Bind is the store's bind; false on a nil hold.
func (h *Hold) Bind() (sandbox.Bind, bool) {
	if h == nil {
		return sandbox.Bind{}, false
	}
	b, ok := h.s.bind()
	return b, ok
}

// Prefix is the PATH entries of the releases active now that the hold's
// base doesn't carry, which the hold keeps from here on ("" none, or a nil
// hold).
func (h *Hold) Prefix() string {
	if h == nil {
		return ""
	}
	prefix, keys := h.s.activeFor(h.base)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.done {
		return prefix // (a command started as its sandbox went: nothing is held for it)
	}
	var fresh []string
	for _, k := range keys {
		if !contains(h.keys, k) {
			fresh = append(fresh, k)
		}
	}
	h.s.holds.take(fresh)
	h.keys = append(h.keys, fresh...)
	return prefix
}

// PATH is Prefix before the base's PATH.
func (h *Hold) PATH() string { return withPrefix(h.Prefix()) }

// Release gives every release the hold kept back. Safe to call again, and
// on a nil hold.
func (h *Hold) Release() {
	if h == nil {
		return
	}
	h.mu.Lock()
	keys := h.keys
	h.keys, h.done = nil, true
	h.mu.Unlock()
	h.s.holds.drop(keys)
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Mount is the store bind and PATH of a launch on the base at path (""
// the current one: what a guided sign-in runs on), held until its Release;
// the zero Mount on a nil or unavailable service.
func (s *Service) Mount(base string) Mount {
	h := s.NewHold(base)
	b, ok := h.Bind()
	if !ok {
		return Mount{}
	}
	return Mount{Bind: b, Prefix: h.Prefix(), hold: h}
}

// bind is the store's bind, the directory made first (it is xbind's own).
func (s *Service) bind() (sandbox.Bind, bool) {
	if err := os.MkdirAll(s.storeDir(), 0o755); err != nil {
		slog.Warn("harness store: can't make its directory; sandboxes start without it", "dir", s.storeDir(), "err", err)
		return sandbox.Bind{}, false
	}
	// bind-ok: the store's store/ directory — every component of its path is the operator's harness directory or one xbind made in it; a sandbox only ever wrote inside a release, before xbind renamed the release in
	return sandbox.Bind{Src: s.storeDir(), Dst: MountPoint, RO: true}, true
}

// activeFor is the PATH entries of the active releases the base at path
// doesn't carry (bases.go), in catalog order, and their hold keys.
func (s *Service) activeFor(base string) (string, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil {
		return "", nil
	}
	var dirs, keys []string
	for _, h := range s.cat {
		hs := s.st.Harnesses[h.ID]
		r := activeRelease(hs)
		if r == nil || s.covers(base, r.Packages) {
			continue
		}
		dirs = append(dirs, inSandbox(h.ID, hs.Active)+"/bin")
		keys = append(keys, h.ID+"/"+hs.Active)
	}
	return strings.Join(dirs, ":"), keys
}

// bootClean removes every staging directory and every release directory
// the state doesn't name.
func (s *Service) bootClean(ctx context.Context) {
	if ents, err := os.ReadDir(s.stagingRoot()); err == nil {
		for _, e := range ents {
			id, rel, ok := strings.Cut(e.Name(), "-")
			if !ok || !validRelease(rel) {
				continue // not a name xbind makes: an operator's, left alone
			}
			if _, known := lookup(s.cat, id); !known {
				continue
			}
			s.remove(ctx, s.stagingDir(id, rel), "an install a stop cut short") // bind-ok: a staging directory, xbind's own entry under the operator's harness directory
		}
	}
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if st == nil {
		return
	}
	for _, h := range s.cat {
		ents, err := os.ReadDir(s.harnessDir(h.ID))
		if err != nil {
			continue
		}
		for _, e := range ents {
			rel := e.Name()
			if !validRelease(rel) {
				continue
			}
			if hs := st.Harnesses[h.ID]; hs != nil && hs.Releases[rel] != nil {
				continue
			}
			s.remove(ctx, s.releaseDir(h.ID, rel), "a release no state names (a stop between its install and its record)") // bind-ok: a release directory, renamed in by xbind
		}
	}
}

// remove removes one of the store's directories (confined: what a sandbox
// wrote is never walked by xbind). dir is the caller's word: a staging or
// release directory, xbind's own entry (each call says so).
func (s *Service) remove(ctx context.Context, dir, why string) {
	slog.Info("harness store: removing", "dir", dir, "why", why)
	if err := confine.RemoveAll(ctx, dir); err != nil { // bind-ok: the caller's word, checked at each call by TestNoPlainBind
		slog.Warn("harness store: can't remove", "dir", dir, "err", err)
	}
}

// collect removes the releases GC may take now: neither active nor the one
// before it, retired for 72 hours, held by no live sandbox. Their records
// go from the state first (a crash then leaves an unnamed directory, which
// the next boot removes). A release no image needs any more retires first
// (retire).
func (s *Service) collect(ctx context.Context) {
	s.retire()
	now := s.now().Unix()
	type gone struct{ id, rel string }
	var take []gone
	err := s.change(func(st *stateFile) bool {
		changed := false
		for _, h := range s.cat {
			hs := st.Harnesses[h.ID]
			if hs == nil {
				continue
			}
			for rel, r := range hs.Releases {
				if rel == hs.Active || rel == hs.Previous || r.RetiredAt == 0 ||
					now-r.RetiredAt < int64(retireKeep/time.Second) || s.holds.held(h.ID+"/"+rel) {
					continue
				}
				delete(hs.Releases, rel)
				take = append(take, gone{h.ID, rel})
				changed = true
			}
		}
		return changed
	})
	if err != nil {
		slog.Warn("harness store: GC couldn't record what it takes; nothing removed", "err", err)
		return
	}
	sort.Slice(take, func(i, j int) bool { return take[i].id+take[i].rel < take[j].id+take[j].rel })
	for _, g := range take {
		s.remove(ctx, s.releaseDir(g.id, g.rel), "retired for 72 h and held by no sandbox") // bind-ok: a release directory, renamed in by xbind
	}
}
