package harness

// view.go — what GET /agent/harnesses answers (docs/protocol/harnesses.md)
// and the admins' alert.

import (
	"fmt"
	"sort"
	"time"
)

// View is GET /agent/harnesses.
type View struct {
	Available  bool          `json:"available"`
	Reason     string        `json:"reason"`     // why not ("" when available)
	AutoUpdate bool          `json:"autoUpdate"` // the workspace setting harnessAutoUpdate
	CheckedAt  string        `json:"checkedAt"`  // the last check of every harness (RFC 3339; "" never)
	Busy       string        `json:"busy"`       // the harness being installed ("" none)
	Harnesses  []HarnessView `json:"harnesses"`
}

// HarnessView is one harness.
type HarnessView struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Shown    bool          `json:"shown"` // the workspace's bound allows it (GET/PUT /agents/policy)
	Builtin  PackagesView  `json:"builtin"`
	Active   ActiveView    `json:"active"`
	Latest   LatestView    `json:"latest"`
	Update   bool          `json:"update"`   // latest holds a newer version than what runs
	State    string        `json:"state"`    // idle | checking | installing | verifying | failed
	Error    string        `json:"error"`    // the failed install's reason (state failed)
	Releases []ReleaseView `json:"releases"` // kept releases, newest first
}

// PackagesView is a list of packages at versions ("" unknown: a base
// without a manifest).
type PackagesView struct {
	Packages []PkgVer `json:"packages"`
}

// ActiveView is what a new session runs.
type ActiveView struct {
	Source      string   `json:"source"`      // builtin | managed
	Release     string   `json:"release"`     // the release's id ("" built in)
	InstalledAt string   `json:"installedAt"` // RFC 3339 ("" built in)
	Packages    []PkgVer `json:"packages"`
}

// LatestView is the last check's answer.
type LatestView struct {
	Packages  []PkgVer `json:"packages"`
	CheckedAt string   `json:"checkedAt"`
	Error     string   `json:"error"`
}

// ReleaseView is one kept release.
type ReleaseView struct {
	ID          string   `json:"id"`
	Packages    []PkgVer `json:"packages"`
	InstalledAt string   `json:"installedAt"`
	RetiredAt   string   `json:"retiredAt"`          // "" while active (or never retired)
	Active      bool     `json:"active,omitempty"`   // what runs now
	Previous    bool     `json:"previous,omitempty"` // the one "Use previous" means
}

// stamp is unix seconds as RFC 3339, "" for none.
func stamp(sec int64) string {
	if sec == 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

// View is the store as it stands.
func (s *Service) View() View {
	if s == nil {
		return View{Reason: "this xbind keeps no coding-agent versions", Harnesses: []HarnessView{}}
	}
	v := View{Available: s.Available(), AutoUpdate: s.autoOn(), Reason: s.unavailable, Harnesses: []HarnessView{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	if st == nil {
		st = newState()
	}
	if v.Available {
		v.CheckedAt, v.Busy = stamp(st.CheckedAt), s.busy
	}
	for _, h := range s.cat {
		hs := st.get(h.ID)
		hv := HarnessView{ID: h.ID, Name: h.ID, Shown: s.shown == nil || s.shown(h.ID), State: "idle",
			Builtin: PackagesView{Packages: s.builtinOf(h)}, Releases: []ReleaseView{},
			Latest: LatestView{Packages: []PkgVer{}}}
		if p, ok := s.provider(h.ID); ok && p.Name != "" {
			hv.Name = p.Name
		}
		hv.Active = ActiveView{Source: "builtin", Packages: s.builtinOf(h)}
		if !v.Available {
			v.Harnesses = append(v.Harnesses, hv)
			continue
		}
		if r := hs.Releases[hs.Active]; hs.Active != "" && r != nil {
			hv.Active = ActiveView{Source: "managed", Release: hs.Active, InstalledAt: stamp(r.InstalledAt), Packages: r.Packages}
		}
		if l := hs.Latest; l != nil {
			hv.Latest = LatestView{Packages: nonNil(l.Packages), CheckedAt: stamp(l.CheckedAt), Error: l.Error}
			hv.Update = len(l.Packages) == len(h.Packages) && s.newer(h, hs, l.Packages)
		}
		switch {
		case s.busy == h.ID:
			hv.State = s.phase
		case s.checking:
			hv.State = "checking"
		case hs.Failed != nil && (hs.Latest == nil || len(hs.Latest.Packages) == 0 || samePackages(hs.Failed.Packages, hs.Latest.Packages)):
			hv.State, hv.Error = "failed", hs.Failed.Reason
		}
		ids := make([]string, 0, len(hs.Releases))
		for id := range hs.Releases {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return releaseSec(ids[i]) > releaseSec(ids[j]) }) // newest first
		for _, id := range ids {
			r := hs.Releases[id]
			hv.Releases = append(hv.Releases, ReleaseView{ID: id, Packages: r.Packages, InstalledAt: stamp(r.InstalledAt),
				RetiredAt: stamp(r.RetiredAt), Active: id == hs.Active, Previous: id == hs.Previous})
		}
		v.Harnesses = append(v.Harnesses, hv)
	}
	return v
}

func nonNil(p []PkgVer) []PkgVer {
	if p == nil {
		return []PkgVer{}
	}
	return p
}

// releaseSec orders release ids by their seconds.
func releaseSec(id string) int64 {
	var n int64
	for _, c := range id[1:] {
		n = n*10 + int64(c-'0')
	}
	return n
}

// builtinOf is h's packages at the base's versions ("" unknown).
func (s *Service) builtinOf(h Harness) []PkgVer {
	out := make([]PkgVer, len(h.Packages))
	for i, p := range h.Packages {
		out[i] = PkgVer{Name: p.Name, Version: s.builtin[p.Name]}
	}
	return out
}

// AlertKind is the admins' alert of a failed auto-update.
const AlertKind = "harness-update"

// DismissRoute is the /api/xbin route a POST to which dismisses the alert.
const DismissRoute = "/agent/harnesses/alert/dismiss"

// Alert is one notice for the workspace's admins.
type Alert struct {
	Level, Kind, Message, Dismiss string
}

// Alerts is the failed auto-updates no admin has dismissed: one alert
// naming them all.
func (s *Service) Alerts() []Alert {
	if !s.Available() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil || s.st.Alert == nil || len(s.st.Alert.Harnesses) == 0 {
		return nil
	}
	ids := s.st.Alert.Harnesses
	msg := fmt.Sprintf("The automatic update of %s failed, so new sessions keep the version they had.", s.names(ids))
	for _, id := range ids {
		if f := s.st.get(id).Failed; f != nil {
			msg += " " + s.names([]string{id}) + ": " + f.Reason + "."
		}
	}
	msg += " Settings, Workspace, Coding agents shows each one (GET /api/xbin/agent/harnesses); Update there tries again, and auto-update doesn't try these versions again by itself."
	return []Alert{{Level: "warn", Kind: AlertKind, Message: msg, Dismiss: DismissRoute}}
}
