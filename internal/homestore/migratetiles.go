package homestore

// migratetiles.go — a migration takes the person's homes on tiles with
// their home (D255 × D256; plans/homes/encrypted-homes.md §3.17).
//
// A person whose home is plaintext has their tile homes under
// data/home-copies/<id>/<tile id>/home (D255). Moving the home into the
// volume moves each of them too — data/home-copies/…/home into
// vol/tiles/<tile id>/home, where a session of an encrypted home finds it
// (tiles.go) — each a source tree of its own through the same steps as the
// home (preflight, the space rule over all of them, the probes, the copy,
// the copy's digest, the source's digest last, the last look) and ALL
// made the volume's in the flip's one write, or none: the state then
// names each with its own verified digest (Migration.Tiles). One tree's
// refusal refuses the whole account, naming the tree. The originals stay
// where they are, untouched, and are listed to their person as kept
// (term: "<id>.kept"). A copy D245 kept from v0.3.82–85 (upper/ beside
// home/) is not a tile home and is not moved.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// TileSource is one of a person's plaintext tile homes a migration takes
// (MigrateOptions.Tiles): D255's id and the tile it is for (a sentence's).
type TileSource struct {
	ID   string `json:"id"`
	Tile string `json:"tile,omitempty"`
}

// TreeOutcome is what a run did with one source tree.
type TreeOutcome struct {
	// ID: "" for the home, a tile home's id otherwise; Tile, its tile.
	ID   string `json:"id,omitempty"`
	Tile string `json:"tile,omitempty"`
	// Source is the plaintext directory, relative to the workspace.
	Source string `json:"source"`
	// Digest: the verified digest (encrypted).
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

// outcome is the tree's line of a run's outcome.
func (t *mtree) outcome() TreeOutcome {
	return TreeOutcome{ID: t.id, Tile: t.tile, Source: t.rel, Copied: t.copied.Copied, Skipped: t.copied.Skipped, Written: t.copied.Written}
}

// freshHomesRoot is data/home-copies (D255's): xbind's own, masked in
// every sandbox.
func (s *Store) freshHomesRoot() string { return filepath.Join(s.o.Root, "data", "home-copies") }

// tileTrees are a's tile homes that o names, as source trees: each a plain
// directory data/home-copies/<id>/<tile id>/home now (one that is not
// there is not a tile home any more, and is left out); a link or a file
// there refuses the run, naming it.
func (s *Store) tileTrees(a Account, o MigrateOptions) ([]*mtree, string) {
	var out []*mtree
	seen := map[string]bool{}
	for _, t := range o.Tiles {
		if !TileID(t.ID) || seen[t.ID] {
			return nil, fmt.Sprintf("a tile home named %q is not one", t.ID)
		}
		seen[t.ID] = true
		tr := &mtree{id: t.ID, tile: t.Tile, root: s.freshHomesRoot()}
		tr.src = filepath.Join(tr.root, a.ID, t.ID, volHome)
		tr.rel = filepath.ToSlash(filepath.Join("data", "home-copies", a.ID, t.ID, volHome))
		fi, err := os.Lstat(tr.src)
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return nil, tr.says(err.Error())
		case !fi.IsDir():
			return nil, tr.says("it is not a directory of its own (a link, or a file): it is not moved")
		}
		tr.fi = fi
		out = append(out, tr)
	}
	return out, ""
}

// treesResumable says why a run cannot resume a's unfinished copy with
// these tile trees ("" — it can): a tile home this copy holds a copy of
// that is gone since (forgotten), or is another directory now (made
// again), is not the tree the copy is of.
func (s *Store) treesResumable(st stateFile, trees []*mtree) string {
	if st.Migration == nil {
		return ""
	}
	now := map[string]*mtree{}
	for _, t := range trees {
		now[t.id] = t
	}
	for _, rec := range st.Migration.Tiles {
		t := now[rec.ID]
		if t == nil {
			return fmt.Sprintf("its home on tile %s (%s), which this unfinished copy holds a copy of, is not there any more", rec.ID, rec.Source)
		}
		if rec.From == nil {
			return t.says("this unfinished copy does not say which directory it is of")
		}
		id, err := dirIDOf(t.src)
		if err != nil {
			return t.says(err.Error())
		}
		if !rec.From.same(id) {
			return t.says("it is not the directory this unfinished copy was made from (it was replaced, or made again, since)")
		}
	}
	return ""
}

// noteTrees records in a's state (migrating) the tile trees it has no
// record of yet, each with the identity of its directory now: a run again
// resumes only into copies of the same directories (treesResumable).
func (s *Store) noteTrees(a Account, trees []*mtree) error {
	unlock := s.lock(a.volume())
	defer unlock()
	st, err := readState(s.dir(a), a)
	if err != nil {
		return err
	}
	if st.State != StateMigrating || st.Migration == nil {
		return fmt.Errorf("its state is %s", st.State)
	}
	have := map[string]bool{}
	for _, rec := range st.Migration.Tiles {
		have[rec.ID] = true
	}
	changed := false
	for _, t := range trees {
		if t.id == "" || have[t.id] {
			continue
		}
		from, err := dirIDOf(t.src)
		if err != nil {
			return errors.New(t.says(err.Error()))
		}
		st.Migration.Tiles = append(st.Migration.Tiles, TileMigration{ID: t.id, Source: t.rel, From: &from})
		changed = true
	}
	if !changed {
		return nil
	}
	return writeState(s.dir(a), st)
}

// recordMigratedTiles writes the tiles a flip made the volume's into
// xbind's record: moved in, seeded (each is a copy of a seeded home). A
// failure is logged by updateRecord's caller; TileHomes reads the state's
// list as well.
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
		for _, t := range tiles {
			e.Tiles[t.ID] = tileEntry{Since: now, Seeded: true, Bytes: -1, Migrated: true}
		}
		rec.Homes[a.volume()] = e
		return true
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
