package tilesbx

// park.go — a removed tile's sandboxes put aside for a new tile at its path
// (the broker's creation routes; internal/registry tilenamesaside.go). A
// member is refused such a path while they remain (Leftovers); an admin's
// create used to inherit them silently — their definitions, keyed by the
// path, came back with the new tile, and with them the state the removed
// tile's code left in them. Now they are stopped, their definitions written
// beside the rest of what the create moved aside and dropped from
// data/sandboxes.json, and each tile's state directory renamed there.
// Nothing is deleted: an admin puts them back by hand (the definitions'
// file is the same shape as data/sandboxes.json).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// ParkedDefsFile is the definitions ParkTile set aside, in dir.
const ParkedDefsFile = "sandboxes.json"

// ParkTile puts aside the sandboxes of the tile at path and of every tile
// under it, but those keep says are the creator's own, into dir (an empty
// directory of xbind's own): stopped, their
// definitions written to dir/sandboxes.json and forgotten, their state
// (.xbin/sbx/<CK>) renamed to dir/.xbin/sbx/<CK>. moved lists what moved,
// workspace-relative, as it was (data/sandboxes.json#<tile> for a tile's
// definitions). A rename that fails leaves the definitions in place.
func (m *Manager) ParkTile(path, dir string, keep func(tile string) bool) (moved []string, err error) {
	m.mu.Lock()
	var tiles []string
	for _, t := range m.defs.tiles() {
		if (t == path || strings.HasPrefix(t, path+"/")) && (keep == nil || !keep(t)) {
			tiles = append(tiles, t)
		}
	}
	m.mu.Unlock()
	for _, t := range tiles {
		m.StopTile(t, "a new tile is created at "+path+": a removed tile's sandboxes are put aside")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	parked := defsFile{Version: defsVersion, Tiles: map[string]*tileDefs{}}
	for _, t := range tiles {
		k := Key{Tile: t}
		td := &tileDefs{Sandboxes: map[string]*Def{}}
		for _, d := range m.defs.list(k) {
			if b := m.live[k][d.Name]; b != nil && b.state != StateStopped && b.state != StateError {
				return moved, fmt.Errorf("tile sandbox %s of %s is still %s", d.Name, t, b.state)
			}
			td.Sandboxes[d.Name] = d
		}
		if len(td.Sandboxes) > 0 {
			parked.Tiles[t] = td
		}
	}
	if len(parked.Tiles) > 0 {
		b, err := json.MarshalIndent(parked, "", "  ")
		if err != nil {
			return moved, err
		}
		if err := fsutil.WriteFileAtomicIn(filepath.Join(dir, ParkedDefsFile), append(b, '\n'), 0o600); err != nil {
			return moved, err
		}
	}
	for _, t := range tiles {
		k := Key{Tile: t}
		rel := ".xbin/sbx/" + k.CK()
		from := filepath.Join(m.root, filepath.FromSlash(rel))
		if _, err := os.Lstat(from); err == nil {
			to := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				return moved, err
			}
			if err := os.Rename(from, to); err != nil { // both in xbind's own .xbin/ (the state root's contents move unread)
				return moved, fmt.Errorf("moving %s aside: %w", rel, err)
			}
			moved = append(moved, rel)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return moved, err
		}
		for _, d := range m.defs.list(k) {
			if err := m.defs.del(k, d.Name); err != nil {
				return moved, err
			}
			if b := m.live[k][d.Name]; b != nil {
				b.execs.forgetAll()
			}
			delete(m.live[k], d.Name)
			m.portLog.drop(d.UID)
		}
		if parked.Tiles[t] != nil {
			moved = append(moved, "data/sandboxes.json#"+t)
		}
	}
	return moved, nil
}

// UnparkTile undoes ParkTile into dir — the creation route was refused
// after it: each tile's state goes back to .xbin/sbx/<CK> (where nothing
// was made meanwhile) and its definitions back into data/sandboxes.json,
// stopped. A definition whose name is defined again meanwhile, or state
// whose place is taken, stays in dir, and is said.
func (m *Manager) UnparkTile(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, ParkedDefsFile)) // written by ParkTile, in xbind's own .xbin/aside
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var parked defsFile
	if err := json.Unmarshal(b, &parked); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var stuck []string
	for t, td := range parked.Tiles {
		k := Key{Tile: t}
		rel := ".xbin/sbx/" + k.CK()
		from := filepath.Join(dir, filepath.FromSlash(rel))
		to := filepath.Join(m.root, filepath.FromSlash(rel))
		if _, err := os.Lstat(from); err == nil {
			if _, err := os.Lstat(to); err == nil {
				stuck = append(stuck, rel)
				continue
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				return err
			}
			if err := os.Rename(from, to); err != nil { // both in xbind's own .xbin/
				return err
			}
		}
		for name, d := range td.Sandboxes {
			if _, taken := m.defs.get(k, name); taken {
				stuck = append(stuck, t+"#"+name)
				continue
			}
			if err := m.defs.put(k, d); err != nil {
				return err
			}
		}
	}
	if len(stuck) > 0 {
		return fmt.Errorf("these stay in %s: %s", dir, strings.Join(stuck, ", "))
	}
	return os.Remove(filepath.Join(dir, ParkedDefsFile))
}
