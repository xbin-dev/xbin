package deployments

// tiledelete.go — the plane's part of deleting a tile (D351): the broker
// moves the tile's deployment state into the holding area by rename (its
// record, its journal and registration directory, its checkpoint stores and
// their views, its trees under .xbin/deploy, an import's state and stage),
// and the plane forgets the tile in memory first, without touching a file,
// so nothing it holds writes there again; a rollback or a restore puts the
// files back and the plane reads the record again.

import "github.com/xbin-dev/xbin/internal/util"

// Paths are the workspace-relative paths of tile's deployment state, as
// the plane names them (whether or not they exist): the record, its
// journal and registration directory, the checkpoint store, its view and
// the view's transient siblings, the trees and builds of pinned
// checkpoints, and an import's state file and stage.
func Paths(tile string) []string {
	return []string{
		"data/deployments/" + util.TileKey(tile) + ".json",
		"data/deployments/" + util.TileKey(tile),
		"data/checkpoints/" + util.TileKey(tile) + ".git",
		"data/checkpoints/" + util.TileKey(tile) + ".view.git",
		"data/checkpoints/" + util.TileKey(tile) + ".view.tmp",
		"data/checkpoints/" + util.TileKey(tile) + ".view.old",
		".xbin/deploy/" + util.TileKey(tile),
		"data/imports/" + util.TileKey(tile) + ".json",
		".xbin/imports/" + util.TileKey(tile) + ".git",
	}
}

// ForgetForDelete forgets tile in memory — its record in the index, its
// prepared code, its attempts, the import checker's state of it — and
// touches no file: the caller moves them. It answers whether the index held
// a record (or a refusal to read one) for the tile.
func (p *Plane) ForgetForDelete(tile string) bool {
	if p.idx == nil {
		return false
	}
	x := p.idx
	key := util.TileKey(tile)
	unlock := x.lock(tile)
	x.mu.Lock()
	_, had := x.tiles[tile]
	_, held := x.held[key]
	delete(x.tiles, tile)
	delete(x.held, key)
	delete(x.stray, key)
	x.mu.Unlock()
	unlock()
	p.prep.drop(tile)
	p.forget(tile)
	p.importGone(tile)
	return had || held
}

// ReadmitAfterDelete reads tile's record again once its files are back (a
// rollback, a restore): as the boot reads it, its view rebuilt.
func (p *Plane) ReadmitAfterDelete(tile string) {
	if p.idx == nil {
		return
	}
	p.readmit(tile)
}
