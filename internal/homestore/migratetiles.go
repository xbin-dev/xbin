package homestore

// migratetiles.go — a migration takes the person's homes on tiles with
// their home (D255 × D256 × D258; plans/homes/encrypted-homes.md §3.17).
//
// A person whose home is plaintext has their tile homes under
// data/home-copies/<id>/<tile id>/home (D255). Moving the home into the
// volume moves each of them too — into vol/tiles/<tile id>/home, where a
// session of an encrypted home finds it (tiles.go) — each a source tree
// of its own through the same steps as the home (preflight, probes, copy,
// the copy's digest, the source's digest last, the last look), all made
// the volume's in the flip's one write, or none.
//
// Two rules decide which trees go, side by side:
//
//   - THE HOME NEVER WAITS ON A TILE TREE'S CONTENT. A tile home is
//     written by an untrusted tile's code: a tree refused for what it
//     holds — its own preflight, probe or copy (an overlay's attribute, a
//     device, an unmapped owner, an attribute or a time the volume will
//     not keep, its limits) — or that the space left after the home and
//     the trees before it cannot hold, is LEFT OUT: the home and the other
//     trees move; the flip records it as left out, with why; its original
//     stays where it is, kept (never mounted again; its person's next
//     session there gets a new fresh home in the volume and is told why).
//   - A TILE HOME THE RUN DOES NOT COVER STOPS THE FLIP. The engine lists
//     the tile homes itself (an error refuses the run), and the flip lists
//     them again under its locks: one that is on disk and is no tree of
//     the run — made while the home was copied — refuses the switch-over
//     ("a run again takes it"), so that none is left behind unseen.
//
// On a resume, a recorded tree whose source is gone (forgotten) or is
// another directory now (made again) has its unfinished copy removed from
// the volume — xbind's own copy of what the person chose to forget — and
// is dropped, or recorded anew and copied in full. The originals stay
// where they are, untouched, listed to their person as kept (term:
// "<id>.kept"). A copy D245 kept from v0.3.82–85 (upper/ beside home/) is
// not a tile home and is not moved.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The results of one tree (TreeOutcome.Result).
const (
	TreeMoved   = "moved"    // its copy is the volume's (the flip was made)
	TreeLeft    = "left-out" // refused for its content, or the space: kept where it is
	TreePending = "pending"  // the run ended before the flip: nothing is decided
)

// TreeOutcome is what a run did with one source tree.
type TreeOutcome struct {
	// ID: "" for the home, a tile home's id otherwise; Tile, its tile.
	ID   string `json:"id,omitempty"`
	Tile string `json:"tile,omitempty"`
	// Source is the plaintext directory, relative to the workspace.
	Source string `json:"source"`
	// Result: moved | left-out | pending; Why and Path say why a tree is
	// left out (Path: the entry, relative to the tree).
	Result string `json:"result"`
	Why    string `json:"why,omitempty"`
	Path   string `json:"path,omitempty"`
	// Digest: the verified digest (moved).
	Digest  string `json:"digest,omitempty"`
	Copied  int64  `json:"copied,omitempty"`
	Skipped int64  `json:"skipped,omitempty"`
	Written int64  `json:"written,omitempty"`
}

// mtree is one source tree of a migration.
type mtree struct {
	id, tile string
	src      string // the host directory
	root     string // the directory of xbind's own it lies in (walked from without a link)
	rel      string // src relative to the workspace
	fi       os.FileInfo
	chk      hometree.Check
	copied   hometree.CopyResult
	dstSum   hometree.Sum
	sum      hometree.Sum // the source's digest, taken last
	// left: why the tree is left out of this run (its content, the space);
	// leftPath: the entry it is about
	left, leftPath string
}

// bind is the tree in a confined run, read-only at srcMount.
func (t *mtree) bind() sandbox.Bind { return confine.AtIn(t.root, t.src, srcMount, true) }

// within is where in the volume the tree's copy is made: its directories
// above the copy's own (none for the home).
func (t *mtree) within() []string {
	if t.id == "" {
		return nil
	}
	return []string{volTiles, t.id}
}

// name is the copy's directory, in within.
func (t *mtree) name() string { return volHome }

// dst is the copy, as a confined run with the raw volume at volMount has it.
func (t *mtree) dst() string {
	if t.id == "" {
		return volMount + "/" + volHome
	}
	return volMount + "/" + volTiles + "/" + t.id + "/" + volHome
}

// says puts the tree's name before why, for a tile home's.
func (t *mtree) says(why string) string {
	if t.id == "" {
		return why
	}
	return fmt.Sprintf("its home on tile %s (%s): %s", t.tileWords(), t.rel, why)
}

func (t *mtree) tileWords() string {
	if t.tile != "" {
		return t.tile
	}
	return t.id
}

// goneWords is why a run stops for a tile tree that vanished under it.
const goneWords = "it was forgotten (its directory removed) while the home was copied: a run again goes on without it"

// gone reports a TILE tree whose directory is not there any more (its
// person forgot it meanwhile).
func (t *mtree) gone() bool {
	if t.id == "" {
		return false
	}
	_, err := os.Lstat(t.src)
	return errors.Is(err, os.ErrNotExist)
}

// leave leaves a TILE tree out of the run, with why.
func (t *mtree) leave(why, path string) { t.left, t.leftPath = why, path }

// outcome is the tree's line of a run's outcome, as the run ended (moved:
// the flip was made).
func (t *mtree) outcome(moved bool) TreeOutcome {
	to := TreeOutcome{ID: t.id, Tile: t.tile, Source: t.rel, Copied: t.copied.Copied, Skipped: t.copied.Skipped, Written: t.copied.Written}
	switch {
	case t.left != "":
		to.Result, to.Why, to.Path = TreeLeft, t.left, t.leftPath
	case moved:
		to.Result, to.Digest = TreeMoved, t.sum.Digest
	default:
		to.Result = TreePending
	}
	return to
}

// taken are the trees not left out.
func taken(trees []*mtree) []*mtree {
	var out []*mtree
	for _, t := range trees {
		if t.left == "" {
			out = append(out, t)
		}
	}
	return out
}

// freshHomesRoot is data/home-copies (D255's): xbind's own, masked in
// every sandbox.
func (s *Store) freshHomesRoot() string { return filepath.Join(s.o.Root, "data", "home-copies") }

// listTiles is a's tile homes on disk now, by id: each layer of
// data/home-copies/<id>/ whose home/ is there. A home/ that is not a
// directory of its own (a link, a file) is a tree left out. An error —
// the directory cannot be read — is the run's refusal: a tile home not
// listed would be left behind unseen.
func (s *Store) listTiles(a Account, o MigrateOptions) ([]*mtree, error) {
	dir := filepath.Join(s.freshHomesRoot(), a.ID)
	ents, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var out []*mtree
	for _, e := range ents {
		if !TileID(e.Name()) {
			continue
		}
		t := &mtree{id: e.Name(), root: s.freshHomesRoot()}
		t.src = filepath.Join(dir, e.Name(), volHome)
		t.rel = filepath.ToSlash(filepath.Join("data", "home-copies", a.ID, e.Name(), volHome))
		if o.TileLabel != nil {
			t.tile = o.TileLabel(e.Name())
		}
		fi, err := os.Lstat(t.src)
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue // (a layer with no home: an answer only)
		case err != nil:
			return nil, fmt.Errorf("%s: %w", t.rel, err)
		case !fi.IsDir():
			t.leave("it is not a directory of its own (a link, or a file)", "")
		}
		t.fi = fi
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out, nil
}

// notCovered says which tile home on disk now is no tree of the run (""
// none): the flip's look, under its locks.
func (s *Store) notCovered(a Account, o MigrateOptions, trees []*mtree) string {
	now, err := s.listTiles(a, o)
	if err != nil {
		return "its homes on tiles could not be listed again before the switch-over: " + err.Error()
	}
	have := map[string]bool{}
	for _, t := range trees {
		have[t.id] = true
	}
	for _, t := range now {
		if !have[t.id] {
			return fmt.Sprintf("a home on tile %s (%s) was made while the home was copied: a run again takes it", t.tileWords(), t.rel)
		}
	}
	return ""
}

// sameSources says why a taken tile tree is not the directory its copy was
// begun from ("" — each is): the flip's look.
func (s *Store) sameSources(st stateFile, trees []*mtree) string {
	rec := map[string]TileMigration{}
	if st.Migration != nil {
		for _, r := range st.Migration.Tiles {
			rec[r.ID] = r
		}
	}
	for _, t := range trees {
		if t.id == "" {
			continue
		}
		r, ok := rec[t.id]
		if !ok || r.From == nil {
			return t.says("its copy is not recorded")
		}
		id, err := dirIDOf(t.src)
		if err != nil {
			return t.says(err.Error())
		}
		if !r.From.same(id) {
			return t.says("it is not the directory its copy was made from (it was replaced, or made again, meanwhile)")
		}
	}
	return ""
}

// reconcileTiles makes a resumed copy's record of its tile trees match the
// trees now, inside the migrating volume (l: the migration's lease): a
// recorded tree whose source is gone (forgotten), or is another directory
// (made again), or is left out now, has its unfinished copy removed from
// the volume — after a look that no session's overlay was ever over it —
// and its record dropped (a tree made again is recorded anew below, and
// copied in full). Then each taken tree it has no record of is recorded,
// with its directory's identity now. Answers why it cannot ("" done).
func (s *Store) reconcileTiles(ctx context.Context, a Account, o MigrateOptions, l *Lease, trees []*mtree) string {
	st, err := s.stateOf(a)
	if err != nil {
		return err.Error()
	}
	if st.State != StateMigrating || st.Migration == nil {
		return "its state is " + string(st.State)
	}
	now := map[string]*mtree{}
	for _, t := range trees {
		if t.id != "" {
			now[t.id] = t
		}
	}
	var drop []string
	for _, r := range st.Migration.Tiles {
		t := now[r.ID]
		switch {
		case t == nil, t.left != "", r.From == nil:
		default:
			id, err := dirIDOf(t.src)
			if err != nil {
				return t.says(err.Error())
			}
			if r.From.same(id) {
				continue
			}
		}
		drop = append(drop, r.ID)
	}
	// left-out trees of this run may have a copy from an earlier one too
	for _, t := range trees {
		if t.id != "" && t.left != "" {
			drop = append(drop, t.id)
		}
	}
	for _, id := range drop {
		if why := s.removeTileCopy(ctx, o, l, id); why != "" {
			return why
		}
	}
	unlock := s.lock(a.volume())
	defer unlock()
	if st, err = readState(s.dir(a), a); err != nil {
		return err.Error()
	}
	gone := map[string]bool{}
	for _, id := range drop {
		gone[id] = true
	}
	kept := st.Migration.Tiles[:0]
	have := map[string]bool{}
	for _, r := range st.Migration.Tiles {
		if !gone[r.ID] {
			kept = append(kept, r)
			have[r.ID] = true
		}
	}
	st.Migration.Tiles = kept
	for _, t := range trees {
		if t.id == "" || t.left != "" || have[t.id] {
			continue
		}
		from, err := dirIDOf(t.src)
		if err != nil {
			return t.says(err.Error())
		}
		st.Migration.Tiles = append(st.Migration.Tiles, TileMigration{ID: t.id, Source: t.rel, From: &from})
	}
	if err := writeState(s.dir(a), st); err != nil {
		return "its record of the homes on tiles could not be written: " + err.Error()
	}
	return ""
}

// removeTileCopy removes the unfinished copy of the tile tree id from the
// migrating volume (l), if there is one — never one a session's overlay
// was ever over (the copier's own look first): it is xbind's own copy of
// what is no tree of this move any more. Answers why it cannot ("" done).
func (s *Store) removeTileCopy(ctx context.Context, o MigrateOptions, l *Lease, id string) string {
	if !TileID(id) {
		return fmt.Sprintf("a tile home named %q is not one", id)
	}
	vb, done, err := confine.MountedVolume(l, volMount, true)
	if err != nil {
		return "its volume could not be looked at: " + err.Error()
	}
	spec, _ := json.Marshal(hometree.CopySpec{Src: volMount, Dst: volMount, Within: []string{volTiles, id}, Name: volHome, Traces: true})
	out, code, err := s.run(ctx, o, []sandbox.Bind{vb}, spec, "__homecopy")
	done()
	switch {
	case err != nil:
		return "its volume could not be looked at: " + err.Error()
	case code != hometree.ExitOK:
		return fmt.Sprintf("the unfinished copy of the tile home %s: %v — it is not removed", id, failure(out, code))
	}
	vb, done, err = confine.MountedVolume(l, volMount, false)
	if err != nil {
		return "its volume could not be mounted: " + err.Error()
	}
	defer done()
	dir := volMount + "/" + volTiles + "/" + id
	// removes-ok: the migration's own unfinished copy of a tile home that is no tree of this move any more (forgotten, made again, or left out), inside the migrating volume no session has mounted (looked at above), by a confined run that sees the volume alone and follows no link (find -xdev -delete)
	script := `set -e; d="$1"; if [ -e "$d" ] || [ -L "$d" ]; then find "$d" -xdev -mindepth 1 -delete; rmdir "$d"; fi`
	if _, err := s.runConfined(ctx, confine.Cmd{Argv: []string{"sh", "-c", script, "sh", dir}, Binds: []sandbox.Bind{vb}, Env: []string{"LC_ALL=C"}, FSCaps: true, Timeout: tileTimeout, MaxOutput: 1 << 16}); err != nil {
		return fmt.Sprintf("the unfinished copy of the tile home %s could not be removed: %v", id, err)
	}
	return ""
}

// recordMigratedTiles writes the tiles a flip made the volume's into
// xbind's record: moved in, seeded (each is a copy of a seeded home).
func (s *Store) recordMigratedTiles(a Account, tiles []TileMigration) error {
	return s.updateRecord(func(rec *recordFile) bool {
		e, ok := rec.Homes[a.volume()]
		if !ok || len(tiles) == 0 {
			return false
		}
		if e.Tiles == nil {
			e.Tiles = map[string]tileEntry{}
		}
		now := s.clock().UnixMilli()
		changed := false
		for _, t := range tiles {
			if t.Left != "" {
				continue
			}
			e.Tiles[t.ID] = tileEntry{Since: now, Seeded: true, Bytes: -1, Migrated: true}
			changed = true
		}
		rec.Homes[a.volume()] = e
		return changed
	})
}

// probeVolume learns whether the volume keeps what the home holds: each
// extended attribute — set with the LARGEST value the home has for it —
// and the home's earliest and latest modification times, each set on an
// entry of the same kind in a THROWAWAY volume (its own random password,
// under homes/.enc/.probe-…, removed again as the availability probe's
// is) and read back, by bx __homecopy's probe mode. A refusal is (path,
// why); nothing of the person's volume is made before this is passed.
// (Measured on this programme's rig: a volume keeps every mtime of a
// 64-bit count of nanoseconds — 1677-09-21 to 2262-04-11 — and wraps one
// past it; POSIX ACLs are refused; a file capability is taken and not
// read back.)
func (s *Store) probeVolume(ctx context.Context, o MigrateOptions, t *mtree) (path, why string, err error) {
	chk := t.chk
	var times []hometree.TimeAt
	for _, t := range []*hometree.TimeAt{chk.MtimeMin, chk.MtimeMax} {
		if t != nil {
			times = append(times, *t)
		}
	}
	if len(chk.Xattrs) == 0 && len(times) == 0 {
		return "", "", nil
	}
	h, done, err := s.throwawayVolume()
	if err != nil {
		return "", "", err
	}
	defer done()
	vb, closeClone, err := confine.MountedVolume(rawOf{h}, volMount, false)
	if err != nil {
		return "", "", err
	}
	defer closeClone()
	spec, _ := json.Marshal(hometree.CopySpec{Src: srcMount, Dst: volMount, Name: probeEntry, Probe: chk.Xattrs, Times: times})
	out, code, err := s.run(ctx, o, []sandbox.Bind{t.bind(), vb}, spec, "__homecopy")
	if err != nil {
		return "", "", err
	}
	switch code {
	case hometree.ExitOK:
		return "", "", nil
	case hometree.ExitRefused:
		var f hometree.Failure
		if json.Unmarshal(out, &f) == nil && f.Refused != "" {
			return f.Path, f.Refused, nil
		}
	}
	return "", "", failure(out, code)
}

// rawOf hands a throwaway volume's raw clone to confine (the only taker).
type rawOf struct{ h hold }

func (r rawOf) RawVolume(tok confine.RawToken) (*os.File, error) {
	if !tok.Valid() {
		return nil, errors.New("a volume's raw clone is attached in a confined run and nowhere else")
	}
	return r.h.Raw()
}
