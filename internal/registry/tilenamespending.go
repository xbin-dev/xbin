package registry

// tilenamespending.go — directories a scan could not read (scan.go), as
// the tile names see them (tilenames.go).
//
// The first boot — no table on disk — knows every directory it finds: what
// is there was there before this version kept names. It is ONE scan, the
// first whose workspace root opened, and the table is written by it; never
// a state that lasts (a directory a member can make unreadable would keep
// the "~" and unexplained-state rules off for as long as they like: fifth
// review F3). A directory that scan, or any later one, could not open or
// list for a reason that says nothing (fsutil.SaysNothing: out of
// descriptors, an I/O error, a FUSE server gone) is PENDING, recorded in
// the table with why and since when:
//
//   - while it is pending, nothing beneath it is registered that was not
//     before: the scan keeps what the scan before read there, and a walked
//     directory beneath it with no claim is held (an inert entry, Pending);
//   - a mark made at the first boot, or beneath such a mark, is UNREAD:
//     what is beneath it may predate the table. At the first scan that
//     reads it, the components found at or beneath it that hold no claim
//     are admitted as the first boot would have — they claim their names
//     unless another path holds one or it is contested (then both rules
//     apply as usual). A tile whose directory failed at the first boot is
//     not a newcomer with "unexplained" state afterwards (fifth review F2);
//   - a later mark (a directory read before, failing now) only says so:
//     what is new beneath it when it is read again is under the normal
//     rules, as everywhere else at once — "~", unexplained state, sticky
//     claims.
//
// A path xbind can't name (ENAMETOOLONG), one it may not enter, and one that
// is not there are answers, never pending: nothing a tile's writer controls
// keeps a mark standing (a file in a directory that opened marks nothing).

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// pendingMark is one pending directory.
type pendingMark struct {
	why    string
	since  int64 // unix seconds
	unread bool  // never read since the table began
}

// Pending is one pending directory, as the admins' alert and GET
// /tile-names show it.
type Pending struct {
	Path   string    `json:"path"` // workspace-relative; "." the workspace root
	Why    string    `json:"why"`
	Since  time.Time `json:"since"`
	Unread bool      `json:"unread,omitempty"` // never read since this version began keeping names: what is beneath it is admitted as the first boot would when it is read
}

// markAt is the nearest pending mark at or above p in marks: a lookup per
// step of p, and the workspace root's.
func markAt[M any](marks map[string]M, p string) (string, M, bool) {
	var zero M
	if len(marks) == 0 {
		return "", zero, false
	}
	for q := p; q != ""; {
		if m, ok := marks[q]; ok {
			return q, m, true
		}
		i := strings.LastIndexByte(q, '/')
		if i < 0 {
			break
		}
		q = q[:i]
	}
	if m, ok := marks["."]; ok {
		return ".", m, true
	}
	return "", zero, false
}

// settlePending records this scan's pending directories (dirs: directory →
// why) and returns the unread marks this scan read — the regions whose
// unclaimed components are admitted as known. fresh: this is the first
// boot's scan. Call with n.mu held, after load.
func (n *tileNames) settlePending(dirs map[string]string, fresh bool) (readNow []string) {
	now := nowFunc().Unix()
	old := n.pending
	n.pending = make(map[string]pendingMark, len(dirs))
	for _, d := range slices.Sorted(maps.Keys(dirs)) {
		m, had := old[d]
		if !had {
			_, above, under := markAt(old, d)
			m = pendingMark{since: now, unread: fresh || under && above.unread}
		}
		if !had || m.why != dirs[d] {
			n.gen++
		}
		m.why = dirs[d]
		n.pending[d] = m
	}
	for _, d := range slices.Sorted(maps.Keys(old)) {
		if _, still := n.pending[d]; still {
			continue
		}
		if _, _, covered := markAt(n.pending, d); covered {
			n.pending[d] = old[d] // a directory above it is pending: it was not read
			continue
		}
		n.gen++
		if old[d].unread {
			readNow = append(readNow, d)
		}
	}
	return readNow
}

// unreadMayHold is the unread mark beneath which a path could derive
// storage name key ("" and false: none). A path P at or beneath mark D has
// the 24-byte base tf(P)[:24], tf the "/"→"~" spelling, and tf(P) is tf(D)
// or begins with tf(D)+"~": a full base and tf(D) are then prefixes one of
// the other, a shorter base is tf(P) itself. Call with n.mu held.
func (n *tileNames) unreadMayHold(key string) (string, bool) {
	if len(n.pending) == 0 || len(key) < 9 {
		return "", false
	}
	base := key[:len(key)-9] // "-" and 8 hex digits
	for _, d := range slices.Sorted(maps.Keys(n.pending)) {
		if !n.pending[d].unread {
			continue
		}
		if d == "." {
			return d, true
		}
		t := strings.ReplaceAll(d, "/", "~")
		if len(base) < 24 && (base == t || strings.HasPrefix(base, t+"~")) ||
			len(base) >= 24 && (strings.HasPrefix(base, t) || strings.HasPrefix(t, base)) {
			return d, true
		}
	}
	return "", false
}

// mayHoldUnread: p, a walked newcomer outside every unread mark, takes a
// name an unread mark may hold. Call with n.mu held.
func (n *tileNames) mayHoldUnread(key, p string) bool {
	if _, _, beneath := markAt(n.pending, p); beneath {
		return false // beneath a mark: held there
	}
	_, ok := n.unreadMayHold(key)
	return ok
}

// PendingDirs lists the pending directories, by path.
func (r *Registry) PendingDirs() []Pending {
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]Pending, 0, len(n.pending))
	for _, d := range slices.Sorted(maps.Keys(n.pending)) {
		m := n.pending[d]
		out = append(out, Pending{Path: d, Why: m.why, Since: time.Unix(m.since, 0).UTC(), Unread: m.unread})
	}
	return out
}
