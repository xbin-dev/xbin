package harness

// bases.go — what each image runs (D339, amended 2026-12-15): a sandbox
// runs, per harness, the newer of its OWN image's built-in version and the
// active release. Tile sandboxes stay on the base they were built on, and
// terminals do while base auto-update is off, so after an xbin upgrade the
// images in use differ: a release goes on a launch's PATH unless that
// launch's base carries every package of it at least as new (its manifest,
// read once per base and cached: the install's own image, never a file a
// sandbox wrote). A base without a manifest — every image before it —
// covers nothing. The kept older images are the `<rootfs>-<version>`
// siblings internal/layers keeps for what still pins them (layers.Kept).

// builtinAt is the base at path's own versions, by package ("" = the
// current base). Read once per path: a base's directory never changes
// while xbind runs (an upgrade moves it aside under another name, and
// restarts xbind).
func (s *Service) builtinAt(base string) map[string]string {
	if base == "" {
		base = s.rootfs
	}
	s.mmu.Lock()
	defer s.mmu.Unlock()
	if m, ok := s.manifests[base]; ok {
		return m
	}
	if s.manifests == nil {
		s.manifests = map[string]map[string]string{}
	}
	m := readBuiltin(base)
	s.manifests[base] = m
	return m
}

// covers reports the base at path carrying every package of pkgs at least
// as new (an unknown version covers nothing).
func (s *Service) covers(base string, pkgs []PkgVer) bool {
	b := s.builtinAt(base)
	for _, p := range pkgs {
		v, ok := b[p.Name]
		if !ok || compareVersions(v, p.Version) < 0 {
			return false
		}
	}
	return len(pkgs) > 0
}

// builtinOf is h's packages at the base at path's versions ("" unknown).
func (s *Service) builtinOf(h Harness, base string) []PkgVer {
	b := s.builtinAt(base)
	out := make([]PkgVer, len(h.Packages))
	for i, p := range h.Packages {
		out[i] = PkgVer{Name: p.Name, Version: b[p.Name]}
	}
	return out
}

// release is hs's active release, nil when it runs built in.
func activeRelease(hs *hstate) *Release {
	if hs == nil || hs.Active == "" {
		return nil
	}
	return hs.Releases[hs.Active]
}

// runOn is what a session of h on the base at path runs: the active
// release unless that base carries it, else the base's own versions.
func (s *Service) runOn(h Harness, hs *hstate, base string) []PkgVer {
	if r := activeRelease(hs); r != nil && !s.covers(base, r.Packages) {
		return r.Packages
	}
	return s.builtinOf(h, base)
}

// olderBases is the kept older images' paths (layers.Kept).
func (s *Service) olderBases() []string {
	var out []string
	for _, k := range s.kept(s.rootfs) {
		out = append(out, k.Path)
	}
	return out
}

// newerThan reports latest holding a package newer than run's (or one
// whose running version is unknown).
func newerThan(latest, run []PkgVer) bool {
	for i, l := range latest {
		if i >= len(run) || run[i].Name != l.Name || run[i].Version == "" || compareVersions(l.Version, run[i].Version) > 0 {
			return true
		}
	}
	return false
}

// carries reports a holding every package at least as new as b (a version
// b doesn't know asks nothing).
func carries(a, b []PkgVer) bool {
	for i := range b {
		if b[i].Version == "" {
			continue
		}
		if i >= len(a) || a[i].Version == "" || compareVersions(a[i].Version, b[i].Version) < 0 {
			return false
		}
	}
	return true
}

// Update scopes (the view's updateScope).
const (
	ScopeNone  = ""
	ScopeAll   = "all"         // latest is newer than what the current image's sessions run
	ScopeOlder = "olderImages" // the current image runs the latest; kept older images get it neither built in nor from the release
)

// updateScope is what installing latest would bring up to date (older:
// olderBases()).
func (s *Service) updateScope(h Harness, hs *hstate, latest []PkgVer, older []string) string {
	if len(latest) != len(h.Packages) {
		return ScopeNone // no latest known
	}
	if newerThan(latest, s.runOn(h, hs, s.rootfs)) {
		return ScopeAll
	}
	for _, b := range older {
		if newerThan(latest, s.runOn(h, hs, b)) {
			return ScopeOlder
		}
	}
	return ScopeNone
}

// olderBehind is how many kept older images don't carry what the current
// image's sessions run.
func (s *Service) olderBehind(h Harness, hs *hstate, older []string) int {
	cur := s.runOn(h, hs, s.rootfs)
	n := 0
	for _, b := range older {
		if !carries(s.runOn(h, hs, b), cur) {
			n++
		}
	}
	return n
}

// retirable reports an active release no image in use needs: the current
// base and every kept older one carry it.
func (s *Service) retirable(r *Release, older []string) bool {
	if r == nil || !s.covers(s.rootfs, r.Packages) {
		return false
	}
	for _, b := range older {
		if !s.covers(b, r.Packages) {
			return false
		}
	}
	return true
}
