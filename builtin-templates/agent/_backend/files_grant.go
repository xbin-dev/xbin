// files_grant.go — the session files a subagent was given (D358): the rows
// of file_grants, and how they change where a path lives.
//
// A run's session files are its own rows of repl_files. subagent_spawn's
// `files` (files_give.go) adds to that, for the new subagent only:
//
//   - ro / rw: a file or folder of the parent's, SHARED: under that path the
//     subagent reads (rw: and writes) the parent's own rows — the same key
//     names the same file on both sides, so a link opens on either run, and
//     a binary file's object is referenced, never duplicated. What isn't
//     named stays invisible; everything else the subagent writes is its own.
//   - copy: a snapshot of the parent's file or folder, written into the
//     subagent's own rows at its start (files_give.go); the row here only
//     records what was given, for the person and the model.
//
// Each shared row names its OWNER — the run whose own rows hold the files —
// resolved when the subagent was spawned (a nested subagent's points past
// its parent at the run that really has them), so a path resolves with one
// query and never walks the tree. Owners are always the spawner or an owner
// the spawner was itself given: ancestors in the same conversation, never
// another conversation or another person's.
//
// One writer at a time: while a subagent that was given a path read-write
// is live, it alone writes there — its parent, siblings and everything
// else are refused, with who holds it (writeHome). A finished, cancelled or
// failed subagent holds nothing; every write is one transaction, so a
// subagent stopped mid-way leaves whole versions only.
package main

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// Grant modes.
const (
	grantRO   = "ro"
	grantRW   = "rw"
	grantCopy = "copy"
)

func (d *DB) addFileGrantSchema() error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS file_grants (
  run_id INTEGER NOT NULL,          -- the subagent given them
  path TEXT NOT NULL,               -- a session key: that file, and everything under path/
  mode TEXT NOT NULL,               -- ro | rw | copy
  owner INTEGER NOT NULL,           -- ro/rw: the run whose own rows hold them; copy: where they were copied from
  dir INTEGER NOT NULL DEFAULT 0,   -- given as a folder (shown with its /)
  files INTEGER NOT NULL DEFAULT 0, -- copy: how many files were copied
  PRIMARY KEY (run_id, path)
)`,
		`CREATE INDEX IF NOT EXISTS idx_file_grants_owner ON file_grants(owner, mode)`,
	} {
		if _, err := d.q.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// fileGrant is one row of file_grants.
type fileGrant struct {
	Path  string `json:"path"`
	Mode  string `json:"mode"`
	Owner int64  `json:"-"`
	Dir   bool   `json:"dir,omitempty"`
	Files int    `json:"files,omitempty"`
}

// covers: p is the granted file, or under the granted folder.
func (g fileGrant) covers(p string) bool { return keyCovers(g.Path, p) }

func keyCovers(prefix, p string) bool {
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

// shown is the path as the model and the person see it: a folder with its /.
func (g fileGrant) shown() string {
	if g.Dir {
		return g.Path + "/"
	}
	return g.Path
}

func (g fileGrant) shared() bool { return g.Mode == grantRO || g.Mode == grantRW }

// fileGrants lists what run was given, by path.
func (d *DB) fileGrants(runID int64) []fileGrant {
	rows, err := d.q.Query(`SELECT path, mode, owner, dir, files FROM file_grants WHERE run_id=? ORDER BY path`, runID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []fileGrant
	for rows.Next() {
		var g fileGrant
		if rows.Scan(&g.Path, &g.Mode, &g.Owner, &g.Dir, &g.Files) == nil {
			out = append(out, g)
		}
	}
	return out
}

// mountsOf: the shared ones (ro/rw), longest path first, so the first that
// covers a path is the one that maps it.
func mountsOf(gs []fileGrant) []fileGrant {
	var out []fileGrant
	for _, g := range gs {
		if g.shared() {
			out = append(out, g)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Path) > len(out[j].Path) })
	return out
}

// mountFor is the shared grant that maps p (nil: p is the run's own).
func mountFor(ms []fileGrant, p string) *fileGrant {
	for i := range ms {
		if ms[i].covers(p) {
			return &ms[i]
		}
	}
	return nil
}

// fileHome is where p lives for runID: the run whose own rows hold it, and
// the shared grant that maps it there (nil: runID's own file). Runs that
// were given nothing — nearly all — pay one indexed query with no rows.
func (d *DB) fileHome(runID int64, p string) (int64, *fileGrant) {
	runID = d.filesRun(runID) // a fork works on its source's files (fork_read.go)
	if g := mountFor(mountsOf(d.fileGrants(runID)), p); g != nil {
		return g.Owner, g
	}
	return runID, nil
}

// writeHome is fileHome for a write (or a delete): refused under a
// read-only grant, and while another run holds the path read-write.
func (d *DB) writeHome(runID int64, p string) (int64, error) {
	asked := runID
	runID = d.filesRun(runID)
	gs := d.fileGrants(runID)
	owner, g := runID, mountFor(mountsOf(gs), p)
	if g != nil {
		if g.Mode != grantRW {
			return 0, fmt.Errorf("%s is read-only for you (your parent shared %s read-only)%s", p, g.shown(), writableWords(gs))
		}
		owner = g.Owner
	}
	if h, hp := d.holder(owner, p, runID, false, nil); h != 0 {
		return 0, d.heldErr(p, h, hp, asked)
	}
	return owner, nil
}

// writableWords says where a run that was given files may write.
func writableWords(gs []fileGrant) string {
	var rw, ro []string
	for _, g := range gs {
		switch g.Mode {
		case grantRW:
			rw = append(rw, g.shown())
		case grantRO:
			ro = append(ro, g.shown())
		}
	}
	out := " — you can write "
	if len(rw) > 0 {
		out += "under " + strings.Join(rw, ", ") + " (your parent sees it at once), or "
	}
	return out + "to a path of your own outside " + strings.Join(ro, ", ") + " (your parent doesn't see those)"
}

// liveRun: the engine owes it work or it is parked mid-turn — not a run
// that answered, finished, failed or was stopped, and not one that hasn't
// started yet (after:[…] — awaiting its dependencies).
const liveRun = `r.status NOT IN ('idle', 'done', 'error', 'canceled')
	AND NOT (r.status = 'awaiting' AND r.pending LIKE '{"kind":"deps"%')`

// holder finds a live run other than writer (and writer's ancestors, which
// lent it the path) that was given owner's path p read-write: covering p,
// or — overlap, for a new grant — under it. skip: runs to leave out (a new
// subagent's after:[…], which finish before it starts). 0 when none.
func (d *DB) holder(owner int64, p string, writer int64, overlap bool, skip map[int64]bool) (int64, string) {
	rows, err := d.q.Query(`SELECT g.run_id, g.path, g.dir FROM file_grants g JOIN runs r ON r.id = g.run_id
		WHERE g.owner=? AND g.mode='rw' AND g.run_id<>? AND `+liveRun, owner, writer)
	if err != nil {
		return 0, ""
	}
	type hold struct {
		id  int64
		g   fileGrant
		dir bool
	}
	var hs []hold
	for rows.Next() {
		var h hold
		if rows.Scan(&h.id, &h.g.Path, &h.g.Dir) == nil {
			hs = append(hs, h)
		}
	}
	rows.Close()
	if len(hs) == 0 {
		return 0, ""
	}
	up := d.ancestors(writer)
	for _, h := range hs {
		if up[h.id] || skip[h.id] {
			continue
		}
		if h.g.covers(p) || (overlap && keyCovers(p, h.g.Path)) {
			return h.id, h.g.shown()
		}
	}
	return 0, ""
}

// ancestors are a run's parent, its parent's, … up to the root.
func (d *DB) ancestors(id int64) map[int64]bool {
	out := map[int64]bool{}
	for i := 0; i < 64 && id != 0; i++ {
		var parent int64
		if d.q.QueryRow(`SELECT parent_id FROM runs WHERE id=?`, id).Scan(&parent) != nil {
			break
		}
		if parent != 0 {
			out[parent] = true
		}
		id = parent
	}
	return out
}

// heldErr words a write refused because run h holds the path.
func (d *DB) heldErr(p string, h int64, held string, writer int64) error {
	var parent int64
	_ = d.q.QueryRow(`SELECT parent_id FROM runs WHERE id=?`, h).Scan(&parent)
	if parent == writer {
		return fmt.Errorf("%s is being written by your subagent #%d — you gave it %s read-write and it is still working; "+
			"wait for it (subagent_wait) or cancel it, then write", p, h, held)
	}
	return fmt.Errorf("%s is being written by subagent #%d, which was given %s read-write and is still working — "+
		"two runs never write the same files at once; write elsewhere, or say in your answer what you couldn't write", p, h, held)
}

// missWords adds, to a run that was given files, what it can see.
func missWords(gs []fileGrant) string {
	if len(gs) == 0 {
		return ""
	}
	var have []string
	for _, g := range gs {
		have = append(have, g.shown()+" "+grantWord(g))
	}
	return " — you see your own files and what your parent gave you (" + strings.Join(have, ", ") +
		"); nothing else of theirs is visible to you, so say what you need in your answer"
}

func grantWord(g fileGrant) string {
	switch g.Mode {
	case grantRW:
		return "read-write"
	case grantCopy:
		return "copied"
	}
	return "read-only"
}

// --- the merged listing --------------------------------------------------------------

// replFilesView lists what runID sees: its own files, except where a shared
// grant maps the path, and each shared grant's files from its owner
// (Access "ro" | "rw").
func (d *DB) replFilesView(runID int64) ([]*ReplFile, error) {
	runID = d.filesRun(runID)
	own, err := d.replFilesAt(runID)
	if err != nil {
		return nil, err
	}
	ms := mountsOf(d.fileGrants(runID))
	if len(ms) == 0 {
		return own, nil
	}
	out := own[:0:0]
	for _, f := range own {
		if mountFor(ms, f.Path) == nil {
			out = append(out, f)
		}
	}
	byOwner := map[int64][]*ReplFile{}
	for _, g := range ms {
		fs, ok := byOwner[g.Owner]
		if !ok {
			if fs, err = d.replFilesAt(g.Owner); err != nil && err != sql.ErrNoRows {
				return nil, err
			}
			byOwner[g.Owner] = fs
		}
		for _, f := range fs {
			if m := mountFor(ms, f.Path); m != nil && m.Path == g.Path {
				c := *f
				c.Access = g.Mode
				out = append(out, &c)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// accessWord is a shared file's mark in the model's listings.
func accessWord(a string) string {
	if a == grantRW {
		return "parent's, read-write"
	}
	return "parent's, read-only"
}
