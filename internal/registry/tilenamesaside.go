package registry

// tilenamesaside.go — a new tile at a path starts with none of the runtime
// state named after its storage name (review F7). A removed tile's
// terminal layer, env layers, build, Go caches and log stay on disk under
// its name; whoever next made a tile at that path mounted that layer in
// every terminal and ran that build. So when a name is new to its path — a
// directory the scan registers for the first time, or a creation by
// someone other than the path's previous owner — that state is moved
// aside, never deleted, into .xbin/aside/<UTC time>-<key>/ (xbind's own: no
// sandbox sees .xbin/), for an admin to look at or remove. A tile's
// re-creation by its own owner, or a directory that comes back at a path
// it already owns, keeps everything. Vault and resource data are not
// runtime state: the creation routes list them (broker pathLeftovers).

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/storeowner"
	"github.com/xbin-dev/xbin/internal/util"
)

// asideDir is where moved-aside runtime state goes, under the workspace.
const asideDir = ".xbin/aside"

// MoveAsideRuntime moves the runtime state named after path's storage name
// into .xbin/aside/<stamp>-<key>/ and lists what moved (workspace-relative,
// as it was). A terminal layer that records path itself as its owner (a
// directory's own layer, before the directory became a tile) stays.
func (r *Registry) MoveAsideRuntime(path string) ([]string, error) {
	key := util.CompKey(path)
	var moved []string
	var dest string
	var firstErr error
	for _, rel := range []string{".xbin/term/" + key, ".xbin/env/" + key, ".xbin/build/" + key, ".xbin/cache/tile/" + key, ".xbin/log/" + key + ".log"} {
		from := filepath.Join(r.Root, filepath.FromSlash(rel))
		if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if rel == ".xbin/term/"+key {
			if owner, present, _ := storeowner.Read(filepath.Join(from, "owner")); present && owner == path {
				continue
			}
		}
		if dest == "" {
			dest = filepath.Join(r.Root, filepath.FromSlash(asideDir), time.Now().UTC().Format("20060102T150405Z")+"-"+key)
			if err := os.MkdirAll(dest, 0o700); err != nil {
				return moved, err
			}
		}
		to := filepath.Join(dest, filepath.Base(filepath.Dir(from))+"-"+filepath.Base(from))
		if err := os.Rename(from, to); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		moved = append(moved, rel)
	}
	if len(moved) > 0 {
		slog.Warn("tile names: a new tile's runtime state under its storage name was another's — moved aside", "tile", path, "moved", moved, "to", dest)
	}
	return moved, firstErr
}
