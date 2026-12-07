package deployments

// importrecord.go — the `import` field of a deployment record (D288): its
// codec, which keeps the keys this xbind doesn't know as the record's own
// does; the invariants a record with one must hold; the value checks a
// change to it must pass; and the small answers read from it.
//
// Two levels of strictness, on purpose. A load (validate) checks only what
// the lock rests on — main is the primary and is pinned, the import names a
// source and the version it runs — so a record a later xbind wrote with a
// follow kind or a policy this one doesn't know still governs its tile: it
// keeps serving the code it ran, locked. A change made here (checkImport)
// must be one this xbind understands in full.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

func (r *ImportRecord) fields() []field {
	return []field{
		{"spec", &r.Spec, false},
		{"url", &r.URL, false},
		{"folder", &r.Folder, false},
		{"follow", &r.Follow, false},
		{"policy", &r.Policy, false},
		{"current", &r.Current, false},
		{"hold", &r.Hold, r.Hold == nil},
		{"seeded", &r.Seeded, r.Seeded == nil},
		{"movedFrom", &r.MovedFrom, r.MovedFrom == nil},
	}
}

// UnmarshalJSON decodes the known keys exactly and keeps the rest.
func (r *ImportRecord) UnmarshalJSON(data []byte) error {
	var z ImportRecord
	extra, err := decodeObject(data, z.fields())
	if err != nil {
		return err
	}
	z.extra = extra
	*r = z
	return nil
}

// MarshalJSON encodes the known fields in order, then the unknown ones. A
// value receiver: an ImportedTile carries the record by value.
func (r ImportRecord) MarshalJSON() ([]byte, error) { return encodeObject(r.fields(), r.extra) }

// clone is a deep copy of r, unknown fields included; nil for nil.
func (r *ImportRecord) clone() *ImportRecord {
	if r == nil {
		return nil
	}
	c := *r
	if r.Hold != nil {
		h := *r.Hold
		c.Hold = &h
	}
	if r.Seeded != nil {
		s := *r.Seeded
		c.Seeded = &s
	}
	c.MovedFrom = slices.Clone(r.MovedFrom)
	c.extra = cloneMap(r.extra)
	return &c
}

// VersionName is how a version is shown: its tag when it has one, else the
// commit's first seven digits.
func VersionName(v gitsrc.Version) string {
	if v.Tag != "" {
		return v.Tag
	}
	if len(v.Commit) > 7 {
		return v.Commit[:7]
	}
	return v.Commit
}

// filled reports whether the import's work tree was ever filled.
func (r *ImportRecord) filled() bool { return r != nil && r.Seeded != nil }

// validateImport checks what a record with an import must hold for the lock
// to mean what it says (D288): main is the primary, main is pinned — so live
// reload never drives it — and the import names its source and the version
// main runs. Nothing for a record without one.
func (r *Record) validateImport() error {
	im := r.Import
	if im == nil {
		return nil
	}
	main := r.Deployments[util.MainDeployment]
	switch {
	case r.Primary != util.MainDeployment:
		return fmt.Errorf("the tile is imported and its primary is %s, not main", r.Primary)
	case main == nil || main.Checkpoint == nil:
		return errors.New("the tile is imported and main follows the work tree")
	case im.Spec == "" || !oneLine(im.Spec, 2048):
		return errors.New("the import names no source")
	case !fullTreeID(im.Current.Commit):
		return fmt.Errorf("the import's current commit %q isn't a full commit id", im.Current.Commit)
	}
	return nil
}

// checkImport checks an import as this xbind writes one: every value one it
// understands. A change through SetImport, and a new import, pass it.
func (r *ImportRecord) checkImport() error {
	switch {
	case r.Spec == "" || !oneLine(r.Spec, 2048):
		return errors.New("the source's spec must be one line")
	case r.URL == "" || !oneLine(r.URL, 2048):
		return errors.New("the source's address must be one line")
	case r.Folder != "" && !folderOK(r.Folder):
		return fmt.Errorf("%q isn't a folder in a repository", r.Folder)
	case !fullTreeID(r.Current.Commit):
		return fmt.Errorf("%q isn't a full commit id", r.Current.Commit)
	case r.Hold != nil && !fullTreeID(r.Hold.Commit):
		return fmt.Errorf("the hold's commit %q isn't a full commit id", r.Hold.Commit)
	case r.Seeded != nil && r.Seeded.Commit != "" && !fullTreeID(r.Seeded.Commit): // "": the tile's own files, adopted (import_attach.go)
		return fmt.Errorf("the seeding's commit %q isn't a full commit id", r.Seeded.Commit)
	case len(r.MovedFrom) > maxMovedFrom:
		return fmt.Errorf("an import remembers at most %d addresses it moved from", maxMovedFrom)
	case slices.ContainsFunc(r.MovedFrom, func(m string) bool { return m == "" || !oneLine(m, 2048) }):
		return errors.New("an address the import moved from must be one line")
	}
	switch f := r.Follow; {
	case f.Kind == gitsrc.FollowBranch && f.Name == "":
		return errors.New("following a branch needs its name")
	case f.Kind == gitsrc.FollowPin && f.Name == "":
		return errors.New("a pinned import needs the tag or commit it is pinned to")
	case f.Kind == gitsrc.FollowTags && (strings.Contains(f.Name, "*") || strings.HasPrefix(f.Name, "-")):
		return fmt.Errorf("%q can't begin a version tag's name", f.Name) // (Name: the tags' prefix, "" the repository's own)
	case f.Kind != gitsrc.FollowBranch && f.Kind != gitsrc.FollowPin && f.Kind != gitsrc.FollowTags:
		return fmt.Errorf("an import follows a branch, version tags or a pin, not %q", f.Kind)
	case !oneLine(f.Name, 1024):
		return errors.New("what the import follows must be one line")
	}
	if m := r.Policy.Mode; m != "" && m != ImportAuto && m != ImportNotify {
		return fmt.Errorf("the update mode is %q or %q (or empty, the workspace's), not %q", ImportAuto, ImportNotify, m)
	}
	if w := r.Policy.Wait; w != "" {
		if d, err := time.ParseDuration(w); err != nil || d < 0 {
			return fmt.Errorf("the wait %q isn't a duration (\"0s\", \"24h\")", w)
		}
	}
	for what, at := range map[string]string{"installed": r.Current.At, "committed": r.Current.Committed} {
		if at != "" {
			if _, err := time.Parse(time.RFC3339, at); err != nil {
				return fmt.Errorf("the import's %s time %q isn't an RFC 3339 time", what, at)
			}
		}
	}
	return nil
}

// oneLine reports a value that is one line of at most max bytes, with no
// control character.
func oneLine(s string, max int) bool {
	if len(s) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// folderOK reports a clean, relative, slash-separated folder that stays in
// its repository and names nothing of git's own.
func folderOK(f string) bool {
	if !oneLine(f, 1024) || strings.HasPrefix(f, "/") || strings.Contains(f, "\\") {
		return false
	}
	for _, part := range strings.Split(f, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}
