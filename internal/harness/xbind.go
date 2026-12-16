package harness

// xbind.go — xbin Agent's row (D342): a coding agent whose program is
// xbind's own (sdk/acp Provider.HostProgram) has a version too — xbind's —
// but nothing of this store: no package to look up, no release to install
// or go back to, no built-in to fall back on. Its row in GET
// /agent/harnesses says so (PartOf "xbin", Active.Source "xbind": its one
// package is xbind at the running version), and its Shown switch is the
// workspace's bound, as every row's is. Update and Use refuse it.

import (
	"errors"

	"github.com/xbin-dev/xbin/internal/agent"
)

// ErrPartOfXbin: an update or a switch of a coding agent whose version is
// xbind's own.
var ErrPartOfXbin = errors.New("its version is xbind's own: it updates with xbin")

// SourceXbind is ActiveView.Source for a coding agent that is part of xbin.
const SourceXbind = "xbind"

// PartOfXbin is HarnessView.PartOf for one.
const PartOfXbin = "xbin"

// own lists the coding agents of the catalog whose program is xbind's own,
// in display order.
func own() []agent.Provider {
	var out []agent.Provider
	for _, p := range agent.Providers() {
		if p.HostProgram {
			out = append(out, p)
		}
	}
	return out
}

// isOwn reports one by id.
func isOwn(id string) bool {
	for _, p := range own() {
		if p.ID == id {
			return true
		}
	}
	return false
}

// ownViews are their rows: xbind at its version, shown as the workspace's
// bound says.
func (s *Service) ownViews() []HarnessView {
	var out []HarnessView
	for _, p := range own() {
		pk := []PkgVer{{Name: "xbind", Version: s.xbind}}
		out = append(out, HarnessView{ID: p.ID, Name: p.Name, PartOf: PartOfXbin, Shown: s.shown == nil || s.shown(p.ID), State: "idle",
			Builtin: PackagesView{Packages: pk}, Active: ActiveView{Source: SourceXbind, Packages: pk},
			Latest: LatestView{Packages: []PkgVer{}}, Releases: []ReleaseView{}})
	}
	return out
}
