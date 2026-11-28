package registry

// tilenameskeys.go — the names of the stores xbind keeps for a directory
// rather than a tile (tilenames.go): a terminal session's layer (by the
// session's directory) and a frame's prefs bucket (by the frame's path).
// A registered tile's own are util.CompKey(path), as always. A directory
// inside a tile gets util.DirKey(tile, directory), which can't be ground
// into a tile's name or another directory's; no claim, no table write, no
// refusal beyond "it lies in a registered tile, outside any inert entry".

import (
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"

	"github.com/xbin-dev/xbin/internal/util"
)

// resolveLocked is Resolve's component for a workspace-relative path; call
// with r.mu held.
func (r *Registry) resolveLocked(p string) (*Component, bool) {
	for p = strings.Trim(p, "/"); p != ""; {
		if c, ok := r.components[p]; ok {
			return c, true
		}
		if _, inert := r.nameRefused[p]; inert {
			return nil, false
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			break
		}
		p = p[:i]
	}
	return nil, false
}

// LayerKey is the terminal layer a session whose directory is rel mounts,
// .xbin/term/<key>: the tile's own, util.CompKey(rel), when rel is a
// registered tile; else util.DirKey(tile, rel) — a directory's own, fresh
// the first time (a layer an older xbind kept for the directory under its
// CompKey is never attributed: third review, A1 twice). false: rel lies in
// no registered tile (or in an inert entry, or a sealed component, which
// has no terminal) — it has no layer.
func (r *Registry) LayerKey(rel string) (string, bool) {
	rel = strings.Trim(rel, "/")
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.resolveLocked(rel)
	switch {
	case !ok || c.Sealed:
		return "", false
	case c.Path == rel:
		return util.CompKey(rel), true
	}
	return util.DirKey(c.Path, rel), true
}

// PrefsKey is the name of the prefs bucket a frame of comp keeps (main's,
// data/prefs/<user>/<key>.json): util.CompKey(comp) for a registered tile,
// util.DirKey(tile, comp) for a path inside one. A path in no tile yet — a
// tile just written, which the next scan registers — keeps CompKey(comp)
// while the table gives that name to no other path. false: no bucket may
// be kept (an inert entry, or a name another path holds or contests).
func (r *Registry) PrefsKey(comp string) (string, bool) {
	comp = strings.Trim(comp, "/")
	r.mu.RLock()
	c, ok := r.resolveLocked(comp)
	_, inert := r.inertAtLocked(comp)
	r.mu.RUnlock()
	switch {
	case ok && c.Path == comp:
		return util.CompKey(comp), true
	case ok:
		return util.DirKey(c.Path, comp), true
	case inert:
		return "", false
	}
	if _, elsewhere := r.NameHolder(comp); elsewhere {
		return "", false
	}
	return util.CompKey(comp), true
}

// NestedIn lists, relative to tile, the registered components and the
// inert entries beneath it: what is never part of tile's checkpoints and
// deployments (checkpoint.Source.Nested; review S8). An inert directory is
// no more the tile above's than a registered nested one.
func (r *Registry) NestedIn(tile string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	add := func(p string) {
		if rel, ok := strings.CutPrefix(p, tile+"/"); ok && rel != "" {
			out = append(out, rel)
		}
	}
	for p := range r.components {
		add(p)
	}
	for p := range r.nameRefused {
		add(p)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// complete says the scan read the whole workspace: the root opened, no
// directory kept as an earlier scan read it (or not read at all), and none
// that couldn't be listed for a reason that says nothing (out of
// descriptors, an I/O error) — gone, or one xbind may not enter, is an
// answer (scan.go). The tile names' first boot ends only with such a scan.
func (sc *scan) complete() bool {
	if sc.rootFailed || len(sc.kept) > 0 {
		return false
	}
	for _, err := range sc.nolist {
		if !fsutil.Gone(err) && !fsutil.Denied(err) {
			return false
		}
	}
	return true
}
