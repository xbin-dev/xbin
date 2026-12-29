package term

// nestedtiles.go — tiles that lie in another tile's directory, in the view
// of the workspace a member's session gets (binds.go scopedBindsView).
//
// The bind of a tile's directory brings all that lies in it. Most of what
// is registered in there is the outer tile's own: a page's directory with
// an index.html, a build's output. It stays part of it, as its people's
// terminals have always had it. One that its person may read is bound
// again over the outer one, read-only like every other tile they read, or
// writable as one of the session's.
//
// But a nested tile may have been set apart: given an owner of its own, or
// kept from this person by name (TileApart). Then it isn't theirs for lying
// where it does, no more than anywhere else in the workspace, and the view
// shows its directory empty.
//
// The set is the registry's as the session starts. A tile made in there
// while the session runs is what the outer bind makes of it until the next
// start.

import (
	"path"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// nestedApart are the tiles p may not read that would come with the
// directory of one the session is shown (readable), though they were set
// apart. A directory that is a link now, or gone, holds nothing to cover.
func (m *Manager) nestedApart(p auth.Principal, readable []string) (apart []string) {
	if m.TileApart == nil || m.HiddenTiles == nil {
		return nil
	}
	covered := map[string]bool{}
	shown := make(map[string]bool, len(readable))
	for _, r := range readable {
		shown[r] = true
	}
	for _, h := range m.HiddenTiles(p) {
		up := path.Dir(h)
		for up != "." && up != "/" && !shown[up] && !covered[up] { // (inside one that is covered: covered with it)
			up = path.Dir(up)
		}
		if shown[up] && m.TileApart(p, h) && dirWithoutLink(m.Root, h) {
			apart, covered[h] = append(apart, h), true
		}
	}
	return apart
}

// apartBinds shows each of apart empty, over the tile it lies in: with the
// view's own directory at its path (stageView makes it), which holds only
// the mount points of what the session is shown deeper in. Read-only, so
// nothing is saved where it would be lost; not a mask, whose directory
// can't be listed: `go build ./...` and `grep -r` stop at one of those.
func apartBinds(root, viewDir string, apart []string) []sandbox.Bind {
	var binds []sandbox.Bind
	for _, t := range apart {
		at := filepath.FromSlash(t)
		binds = append(binds, sandbox.Beneath(filepath.Join(root, ".xbin", "term"), filepath.Join(viewDir, at), filepath.Join(root, at), true))
	}
	return binds
}
