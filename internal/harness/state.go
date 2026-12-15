package harness

// state.go — state.json, xbind's own record of the store: per harness the
// active release ("" built in), the one before it, the releases kept, the
// last check's answer and the last failed install; when the last check ran;
// the base version it last saw (an upgrade's retirement, gc.go); the
// failed auto-updates the admins' alert names. Never derived from what is
// in the store: a release is recorded with the versions xbind asked for and
// saw its sandboxed check answer. Written whole by atomic rename (0600), so
// a crash leaves the old state or the new one.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// stateVersion is state.json's schema.
const stateVersion = 1

// maxState bounds state.json's read.
const maxState = 4 << 20

// Release is one kept install of a harness's packages.
type Release struct {
	Packages    []PkgVer `json:"packages"`
	InstalledAt int64    `json:"installedAt"`         // unix seconds
	RetiredAt   int64    `json:"retiredAt,omitempty"` // when it stopped being active (0: active, or never was retired)
}

// Latest is a harness's last check: its packages' latest versions, or why
// they couldn't be read.
type Latest struct {
	Packages  []PkgVer `json:"packages,omitempty"`
	CheckedAt int64    `json:"checkedAt"`
	Error     string   `json:"error,omitempty"`
}

// Failure is a harness's last install that didn't become a release: the
// versions it asked for (auto-update doesn't try them again; an admin's
// Update does), why, and whether auto-update started it.
type Failure struct {
	Packages []PkgVer `json:"packages"`
	Reason   string   `json:"reason"`
	At       int64    `json:"at"`
	Auto     bool     `json:"auto,omitempty"`
}

// hstate is one harness's record.
type hstate struct {
	Active   string              `json:"active,omitempty"`   // a release id; "" the image's own
	Previous string              `json:"previous,omitempty"` // the release active before it ("" none)
	Releases map[string]*Release `json:"releases,omitempty"`
	Latest   *Latest             `json:"latest,omitempty"`
	Failed   *Failure            `json:"failed,omitempty"`
}

// alertState is the failed auto-updates the admins' alert names, until an
// admin dismisses it (or each harness's next good install).
type alertState struct {
	Harnesses []string `json:"harnesses"`
	At        int64    `json:"at"`
}

// stateFile is state.json.
type stateFile struct {
	Version   int                `json:"version"`
	Base      string             `json:"base,omitempty"`      // the base version this state last saw
	CheckedAt int64              `json:"checkedAt,omitempty"` // the last check of every harness
	Harnesses map[string]*hstate `json:"harnesses"`
	Alert     *alertState        `json:"alert,omitempty"`
}

func newState() *stateFile {
	return &stateFile{Version: stateVersion, Harnesses: map[string]*hstate{}}
}

// of is id's record, made when there is none.
func (s *stateFile) of(id string) *hstate {
	h := s.Harnesses[id]
	if h == nil {
		h = &hstate{}
		s.Harnesses[id] = h
	}
	if h.Releases == nil {
		h.Releases = map[string]*Release{}
	}
	return h
}

// get is id's record to read: an empty one, not stored, when there is none.
func (s *stateFile) get(id string) *hstate {
	if h := s.Harnesses[id]; h != nil {
		return h
	}
	return &hstate{}
}

// clone is a deep copy (the service changes a copy, writes it, then keeps it).
func (s *stateFile) clone() *stateFile {
	b, _ := json.Marshal(s)
	out := newState()
	_ = json.Unmarshal(b, out)
	if out.Harnesses == nil {
		out.Harnesses = map[string]*hstate{}
	}
	return out
}

// loadState reads path: a new state when there is none; an error when it
// can't be read or doesn't hold what xbind writes — then nothing writes
// over it (the service reports the reason) and every harness runs built in.
func loadState(path string, cat []Harness) (*stateFile, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return newState(), nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxState {
		return nil, fmt.Errorf("%s is not a regular file of at most 4 MiB", filepath.Base(path))
	}
	var st stateFile
	dec := json.NewDecoder(f)
	if err := dec.Decode(&st); err != nil {
		return nil, fmt.Errorf("%s is not the JSON xbind writes: %v", filepath.Base(path), err)
	}
	if st.Version != stateVersion {
		return nil, fmt.Errorf("%s has schema %d; this xbind reads %d", filepath.Base(path), st.Version, stateVersion)
	}
	if st.Harnesses == nil {
		st.Harnesses = map[string]*hstate{}
	}
	if err := st.validate(cat); err != nil {
		return nil, fmt.Errorf("%s: %v", filepath.Base(path), err)
	}
	return &st, nil
}

// validate refuses a state whose ids could make a path xbind didn't make:
// a harness not in the catalog is dropped (one a later xbind added), a
// release id or version off the pattern is an error.
func (s *stateFile) validate(cat []Harness) error {
	for id, h := range s.Harnesses {
		if _, ok := lookup(cat, id); !ok || h == nil {
			delete(s.Harnesses, id)
			continue
		}
		for rid, r := range h.Releases {
			if !validRelease(rid) || r == nil {
				return fmt.Errorf("%s: release %q is not one xbind makes", id, rid)
			}
			for _, p := range r.Packages {
				if !ValidVersion(p.Version) {
					return fmt.Errorf("%s: release %s holds version %q", id, rid, p.Version)
				}
			}
		}
		for _, ref := range []string{h.Active, h.Previous} {
			if ref == "" {
				continue
			}
			if _, ok := h.Releases[ref]; !ok {
				return fmt.Errorf("%s: release %q is named but not kept", id, ref)
			}
		}
		if h.Latest != nil {
			for _, p := range h.Latest.Packages {
				if !ValidVersion(p.Version) {
					return fmt.Errorf("%s: latest version %q", id, p.Version)
				}
			}
		}
	}
	if s.Alert != nil {
		s.Alert.Harnesses = slices.DeleteFunc(s.Alert.Harnesses, func(id string) bool { _, ok := lookup(cat, id); return !ok })
	}
	return nil
}

// save writes s to path (0600, atomic).
func (s *stateFile) save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicIn(path, append(b, '\n'), 0o600)
}

// activate makes rel id's active release (rel "" the image's own) at now:
// the one it replaces becomes the previous — when it is a release; the
// image's own leaves the previous as it was — and is retired from now;
// rel's own retirement ends.
func (h *hstate) activate(rel string, now int64) {
	if h.Active == rel {
		return
	}
	if out := h.Active; out != "" {
		if r := h.Releases[out]; r != nil {
			r.RetiredAt = now
		}
		h.Previous = out
	}
	h.Active = rel
	if rel != "" {
		if r := h.Releases[rel]; r != nil {
			r.RetiredAt = 0
		}
		if h.Previous == rel {
			h.Previous = ""
		}
	}
}

// samePackages reports two lists of the same packages at the same versions.
func samePackages(a, b []PkgVer) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// dropAlert takes id out of the alert; the alert goes with its last one.
func (s *stateFile) dropAlert(id string) {
	if s.Alert == nil {
		return
	}
	s.Alert.Harnesses = slices.DeleteFunc(s.Alert.Harnesses, func(x string) bool { return x == id })
	if len(s.Alert.Harnesses) == 0 {
		s.Alert = nil
	}
}
