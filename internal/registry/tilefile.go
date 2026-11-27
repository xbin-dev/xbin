package registry

import (
	"errors"
	"fmt"
	"io"
	"io/fs"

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
func readTileFile(root, rel, name string) ([]byte, error) {
	f, err := fsutil.OpenIn(root, rel, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errAbsent
	case errors.Is(err, fsutil.ErrEscapes):
		if d, derr := fsutil.OpenIn(root, rel, ""); derr != nil {
			return nil, errAbsent // the directory itself was swapped for a link since the walk: no tile's any more
		} else {
			d.Close()
		}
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
