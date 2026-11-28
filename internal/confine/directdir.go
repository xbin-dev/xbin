package confine

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// directDir is where a direct run of c works (isolation off: there is no
// sandbox and the tool runs as xbind), and what to close once the command
// has started.
//
// A Dir named with the root it lies in (Root: a tile's directory, from the
// workspace root) is opened from that root without following a link, and
// the tool works in what was opened — so a direct run, like a sandboxed
// one, is in the directory at that path or fails naming the link, and
// never where a link put on the path leads. Nothing else of a direct run is
// confined: this is not a sandbox, only the same directory. Without Root,
// Dir is a path of xbind's own and is used as it is named.
func (c Cmd) directDir() (dir string, release func(), err error) {
	none := func() {}
	if c.Root == "" || c.Dir == "" {
		return c.Dir, none, nil
	}
	rel, err := filepath.Rel(c.Root, c.Dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil, fmt.Errorf("confine: %s is not in its root %s", c.Dir, c.Root)
	}
	if rel == "." {
		return c.Dir, none, nil // the root itself, as it is named
	}
	f, err := fsutil.OpenNoSymlinks(c.Root, rel)
	if err != nil {
		return "", nil, fmt.Errorf("confine: the working directory %s is not reached from %s without a link: %w", c.Dir, c.Root, err)
	}
	if fi, err := f.Stat(); err != nil || !fi.IsDir() {
		f.Close()
		return "", nil, fmt.Errorf("confine: the working directory %s is not a directory", c.Dir)
	}
	return openedDir(f, c.Dir), func() { f.Close() }, nil
}
