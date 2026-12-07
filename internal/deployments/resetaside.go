package deployments

// resetaside.go — ResetDeploymentState for a creation that can still be
// refused (the tile names' "a refused creation changes nothing",
// broker/tilenames.go): what the reset drops of a removed tile at the path
// is set aside first, and put back if the creation is refused.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// SetAsideDeploymentState is ResetDeploymentState with an undo: path's
// record and deploy journal are moved into a directory of their own beside
// the records (data/deployments/.aside-<key>-…, which nothing reads as a
// record), and the rest of the reset — the view repository, derived from
// the record and rebuilt with it, prepared code, attempts — happens as
// before: the path is in the zero state from here on. undo puts the record
// and the journal back and the record into the index again (its view
// rebuilt); keep removes what was set aside. Each is called at most once;
// with no record and no journal both do nothing.
func (p *Plane) SetAsideDeploymentState(path string) (undo func() error, keep func(), err error) {
	none := func() error { return nil }
	if p.idx == nil {
		return none, func() {}, nil
	}
	x := p.idx
	key := util.TileKey(path)
	rec, jour := recordPath(x.root, path), filepath.Join(journalDir(x.root, path), journalFile)
	moves := map[string]string{} // where it was → where it is now
	unlock := x.lock(path)
	aside := ""
	for _, f := range []string{rec, jour} {
		if _, err := os.Lstat(f); err != nil {
			continue
		}
		if aside == "" {
			if aside, err = os.MkdirTemp(recordDir(x.root), ".aside-"+key+"-"); err != nil {
				unlock()
				return nil, nil, err
			}
		}
		to := filepath.Join(aside, filepath.Base(filepath.Dir(f))+"-"+filepath.Base(f))
		if err := os.Rename(f, to); err != nil {
			unlock()
			putBack(moves)
			_ = os.Remove(aside)
			return nil, nil, err
		}
		moves[f] = to
	}
	unlock()
	if err := p.resetRecord(path); err != nil { // the record is gone from its place: the index forgets it, the view goes
		putBack(moves)
		p.readmit(path)
		if aside != "" {
			_ = os.Remove(aside)
		}
		return nil, nil, err
	}
	if aside == "" {
		// no record: what an import left beside one goes all the same, once
		// the creation is through
		return none, func() { p.dropImportLeft(path) }, nil
	}
	undo = func() error {
		unlock := x.lock(path)
		err := putBack(moves)
		unlock()
		p.readmit(path)
		_ = os.Remove(aside) // emptied, unless a name was taken meanwhile
		return err
	}
	keep = func() {
		_ = os.RemoveAll(aside) // xbind's own (data/deployments)
		p.dropImportLeft(path)  // the removed tile's import state and stage: gone with its record (imports.go)
	}
	return undo, keep, nil
}

// putBack renames each moved file back to where it was, its directory made
// again (the journal's, pruned once empty); a place taken meanwhile is left
// as it is, and the file stays aside.
func putBack(moves map[string]string) error {
	var errs []error
	for from, to := range moves {
		if _, err := os.Lstat(from); err == nil {
			errs = append(errs, &fs.PathError{Op: "put back", Path: from, Err: fs.ErrExist})
			continue
		}
		if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, os.Rename(to, from))
	}
	return errors.Join(errs...)
}

// readmit files path's record file into the index again, as load does, and
// rebuilds the view repository an active record derives.
func (p *Plane) readmit(path string) {
	x := p.idx
	key := util.TileKey(path)
	unlock := x.lock(path)
	data, err := readRecordFile(recordDir(x.root), key+".json")
	x.mu.Lock()
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		x.held[key] = "can't read it: " + err.Error()
	default:
		x.admit(key, data)
	}
	x.mu.Unlock()
	unlock()
	if f := x.get(path); f.State == RecordActive {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		p.syncView(ctx, path, f.Record)
	}
}
