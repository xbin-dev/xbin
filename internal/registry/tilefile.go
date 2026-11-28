package registry

import (
	"io/fs"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// manifestMax caps a work tree's xbin.json and scope.json: the cap a
// checkpoint's have (checkpointFileMax), so a manifest that scans is one a
// checkpoint of the tile can carry. The largest xbin ships is under 8 KiB.
const manifestMax = checkpointFileMax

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
