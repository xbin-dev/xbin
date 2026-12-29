package term

// severalhist.go — the past sessions on several tiles (several.go), kept
// apart from those of each tile: data/agent-history/<user>/.several/<id>.json,
// with its log and what it sent its model beside it as every session's. An
// entry is listed for its first tile, and, where the caller asks for them,
// for each of the others; it is read by its person alone, as the live
// session is. Deleting one of its tiles leaves it: it is about the others
// too.
//
// A session one of whose tiles keeps each person's data apart may hold that
// data, so its entry is kept with the person's partitions —
// …/.partitions/<pkey>/.several/ — and goes when the partition of any of its
// tiles is wiped.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
)

// severalHistoryDirName is their directory's name in a person's history. No
// tile's own is ever called this: a key holds no dot at its start.
const severalHistoryDirName = ".several"

// severalHistoryDir is where a person's past sessions on several tiles are:
// with their partition's, when pkey names one.
func (m *Manager) severalHistoryDir(homeKey, pkey string) string {
	if pkey != "" {
		return filepath.Join(m.Root, "data", "agent-history", partHistoryDir, pkey, severalHistoryDirName)
	}
	return filepath.Join(m.historyRoot(homeKey), severalHistoryDirName)
}

// severalHistoryDirs are both of them, for whoever may read them.
func (m *Manager) severalHistoryDirs(h HistoryScope) []string {
	if h.notSeveral {
		return nil
	}
	dirs := []string{m.severalHistoryDir(h.Home, "")}
	if part := m.partitionHistoryRoot(h); part != "" {
		dirs = append(dirs, filepath.Join(part, severalHistoryDirName))
	}
	return dirs
}

// pastTiles is the tile a past session ran on ("" gone), and those beside
// it, of one on several, that are still there.
func (m *Manager) pastTiles(meta HistoryMeta) (tile string, others []otherTile) {
	tile, _ = m.sessionTile(meta.Cwd)
	there, _ := m.tilesThere(meta.Tiles)
	set := tileSet{first: tile, others: slices.DeleteFunc(there, func(t string) bool { return t == tile })}
	return tile, set.fresh()
}

// HistoryMay asks may of the tile a past session ran on — of each that is
// still there, for one on several.
func (m *Manager) HistoryMay(meta HistoryMeta, may func(rel string) bool) bool {
	if len(meta.Tiles) == 0 {
		return may(m.historyTile(meta))
	}
	there, _ := m.tilesThere(meta.Tiles)
	return !slices.ContainsFunc(there, func(t string) bool { return !may(t) })
}

// mayResume is the refusal of p's resume of a past session on several tiles
// they may not read: one of its tiles that is still there isn't theirs to
// open a session on now (HistoryMay's question). It is asked of the tiles
// the session had, whichever the start names: its conversation is about all
// of them. ceil: see mayOpenOn.
func (m *Manager) mayResume(p auth.Principal, meta HistoryMeta, ceil *Session) error {
	there, _ := m.tilesThere(meta.Tiles)
	for _, t := range there {
		if !m.mayOpenOn(p, t, ceil) {
			return &TileRefusal{Tile: t, Err: errors.New(noTerminalLevel)}
		}
	}
	return nil
}

// wipeSeveral removes the entries of partition pkey whose session had tile
// among its tiles, with their logs and what they sent their models; dry
// only counts.
func (m *Manager) wipeSeveral(pkey, tile string, dry bool) (int, error) {
	dir := m.severalHistoryDir("", pkey)
	ents, err := os.ReadDir(dir) // walk-ok: data/agent-history is xbind's own, and holds historyKeepSeveral entries here at most
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	n, names := 0, map[string]bool{}
	for _, e := range ents {
		names[e.Name()] = true
		path := filepath.Join(dir, e.Name())
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if meta, ok := readHistoryMeta(path); ok && !slices.Contains(meta.Tiles, tile) {
			continue // (one that can't be read goes: what it holds can't be told)
		}
		if n++; dry {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return n, fmt.Errorf("a person's agent history: %w", err)
		}
		delete(names, e.Name())
		m.traceDrop(path)
	}
	if !dry {
		m.sweepKept(dir, names) // their logs, and any an xbind that stopped at once left without an entry
	}
	return n, nil
}

// noteSet remembers the tiles of s, which just started, as the last its
// person started from its first.
func (m *Manager) noteSet(s *Session) {
	if !s.several() || s.parentID() != "" {
		return
	}
	set := s.set()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastSets == nil {
		m.lastSets = map[[2]string][]string{}
	}
	m.lastSets[[2]string{s.homeKey, set.first}] = set.named()
}

// LastTiles is the tiles of the last session on several p started from tile:
// remembered since xbind started, before that the newest of p's past
// sessions there. nil when there was none.
func (m *Manager) LastTiles(p auth.Principal, tile string) []string {
	key := [2]string{HomeKey(p), tile}
	h := HistoryOf(p)
	if h.notSeveral {
		return nil
	}
	m.mu.Lock()
	last, known := m.lastSets[key]
	m.mu.Unlock()
	if known {
		return last
	}
	ended := ""
	for _, dir := range m.severalHistoryDirs(h) {
		ents, _ := os.ReadDir(dir) // (historyKeepSeveral of them at most)
		for _, e := range ents {
			if !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			if meta, ok := readHistoryMeta(filepath.Join(dir, e.Name())); ok && len(meta.Tiles) > 0 && meta.Tiles[0] == tile && meta.Ended > ended {
				last, ended = meta.Tiles, meta.Ended
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastSets == nil {
		m.lastSets = map[[2]string][]string{}
	}
	if now, started := m.lastSets[key]; started {
		return now
	}
	m.lastSets[key] = last
	return last
}
