package registry

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// manifestMax caps a work tree's xbin.json and scope.json: the cap a
// checkpoint's have (checkpointFileMax), so a manifest that scans is one a
// checkpoint of the tile can carry. The largest xbin ships is under 8 KiB.
const manifestMax = checkpointFileMax

// readTileFile reads name, one of the manifests of the directory rel the
// scan walked, as the file at that name (sweep 2026-11-27, M1). A tile's
// directory is written from inside sandboxes and the scan runs on the host
// on every rescan and at boot, so: rel is reached from the workspace root
// without any symbolic link, and name beneath it — an in-tree link
// (xbin.json → conf/xbin.json) is read, as a checkpoint's is, one that
// leaves the directory (to another tile's manifest, /dev/zero, the host) is
// not; the open never blocks (a FIFO), only a regular file is read, and at
// most manifestMax bytes of it. errAbsent when nothing is there, or a
// directory (the scan always read those as no manifest); otherwise the
// error is the reason in words, for the tile's ManifestErr — never the
// file's content or a host path.
//
// The directory is opened once and name is opened beneath what was opened
// (openTileDir): a directory that is no longer one reached without a link —
// its tile's writers swapped it since the walk listed it — is absent, for
// certain. It was told apart from "the manifest is a link out of the tile"
// by opening the directory a second time after the failure, by its path:
// swapped back in between, a plain sub-directory of a tile was registered as
// a tile whose manifest can't be read, and everything xbind then does for
// a tile by its path (its repository's git init, without isolation) ran
// where the next swap led.
func readTileFile(root, rel, name string) ([]byte, error) {
	dir, done, err := openTileDir(root, rel)
	if err != nil {
		return nil, err
	}
	defer done()
	f, err := fsutil.OpenBeneath(dir, name)
	if err != nil {
		// Whatever the opener met, a manifest that can't be read is one that
		// is THERE: asked of the opened directory itself. (Without openat2
		// the opener resolves by path, and a directory swapped under it
		// answers with whatever the race left — "invalid argument".)
		if _, lerr := os.Lstat(filepath.Join(dir, name)); lerr != nil {
			return nil, errAbsent
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errAbsent
	case errors.Is(err, fsutil.ErrEscapes):
		return nil, fmt.Errorf("%s leaves the tile through a symbolic link: not read", name)
	case errors.Is(err, fsutil.ErrNotRegular):
		return nil, fmt.Errorf("%s is not a regular file: not read", name)
	case err != nil:
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err // the host path says nothing the name doesn't
		}
		return nil, fmt.Errorf("%s can't be read: %v", name, err)
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.IsDir() {
		return nil, errAbsent
	}
	b, err := io.ReadAll(io.LimitReader(f, manifestMax+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s can't be read", name)
	case len(b) > manifestMax:
		return nil, fmt.Errorf("%s is larger than %d bytes: not read", name, manifestMax)
	}
	return b, nil
}

// What deps.Reconcile refuses when a tile with "deps" has no real deps/
// directory of its own (sweep 2026-11-27, H4): the tile's manifest error
// says it, computed by the scan (depsProblem) so it is there from the
// moment the scan is published and needs no note after it.
const (
	DepsIsLink = "deps is a symbolic link: xbind makes deps/ links only in a real directory of the tile's own — remove the link, and they are made again"
	DepsNotDir = "deps exists and is not a directory: xbind leaves it alone and makes no deps/ links"
)

// depsProblem is DepsIsLink or DepsNotDir when the directory rel holds a
// deps that is a link or not a directory, looked at without following any
// link (the tile's directory reached from root without one); "" otherwise,
// and when the directory can't be opened so (the scan says why elsewhere).
func depsProblem(root, rel string) string {
	t, err := fsutil.OpenRootIn(root, rel)
	if err != nil {
		return ""
	}
	defer t.Close()
	fi, err := t.Lstat("deps")
	switch {
	case err != nil:
		return ""
	case fi.Mode()&fs.ModeSymlink != 0:
		return DepsIsLink
	case !fi.IsDir():
		return DepsNotDir
	}
	return ""
}

// openTileDir opens the directory rel the scan walked — reached from the
// workspace root without any symbolic link, or errAbsent: no tile is there
// (any more), whatever the reason — and answers the path its entries are opened beneath: the
// opened directory itself where the platform can name one (dirPath), so
// nothing swapped onto rel afterwards changes what is read. done closes it.
func openTileDir(root, rel string) (dir string, done func(), err error) {
	d, err := fsutil.OpenIn(root, rel, "")
	if err != nil {
		// a link, gone, not a directory, not readable: whatever the walk
		// listed there a moment ago, nothing of a tile can be read from it
		// (as before the scan read manifests this way: any failure to read
		// one meant no manifest)
		return "", nil, errAbsent
	}
	if fi, err := d.Stat(); err != nil || !fi.IsDir() {
		d.Close()
		return "", nil, errAbsent
	}
	return dirPath(d, filepath.Join(root, filepath.FromSlash(rel))), func() { d.Close() }, nil
}

// tileHasFile reports whether name is there in the directory rel the scan
// walked, as os.Stat would say — in the directory that is opened without a
// link, never in one a link swapped onto rel leads to.
func tileHasFile(root, rel, name string) bool {
	dir, done, err := openTileDir(root, rel)
	if err != nil {
		return false
	}
	defer done()
	_, err = os.Stat(filepath.Join(dir, name))
	return err == nil
}
