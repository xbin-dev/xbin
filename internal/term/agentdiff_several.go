package term

// agentdiff_several.go — the snapshots of a session on several tiles
// (several.go): each tile is its own repository, so each has a snapshotter's
// private git directory of its own, and one of them, the lead, holds the
// queue and does everybody's jobs in order. What a call or a turn changed
// is one files.changed, each change naming its tile; the patch names each
// file under its tile's path, so two tiles' main.go stay apart.
//
// After a tool call only the tiles that were written are looked at
// (Manager.Written): a snapshot is a confined git run, and most calls touch
// one tile or none. At a turn's start and end every tile is.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
)

const (
	snapsAtOnce       = 8               // the confined git runs of one session's snapshots at a time
	severalMaxChanges = 5 * maxChanges  // the changes one files.changed lists, of all its tiles
	writtenWait       = 2 * time.Second // how long it is waited for to know which tiles were written; then each is looked at
)

// WatchTiles watches tiles for writes until stop: ask answers which of them
// were written since it was last asked, up to the moment it is called (boot
// wires the workspace's watcher).
type WatchTiles func(tiles []string) (ask func(ctx context.Context) []string, stop func())

// severalSnaps is what a lead snapshotter has beside a single tile's.
type severalSnaps struct {
	tile    string     // whose it is; "" in a session on one tile
	beside  []*snapper // the other tiles', without a worker of their own (the lead's do uses them)
	written *writtenTiles
}

// writtenTiles is which of a session's tiles were written since they were
// last looked at.
type writtenTiles struct {
	mu    sync.Mutex
	ask   func(ctx context.Context) []string
	stop  func()
	asked time.Time       // when it was last asked
	dirty map[string]bool // written, and not looked at since
}

// newSnaps is newSnapper for each of s's tiles that is a git repository,
// behind one; nil when none is. dir is the session's directory.
func (m *Manager) newSnaps(s *Session, dir string, emit func(agent.Event)) *snapper {
	if !s.several() {
		return newSnapper(m.Root, dir, emit)
	}
	var all []*snapper
	for i, t := range s.set().all() {
		work := dir
		if i > 0 {
			work = filepath.Join(m.Root, filepath.FromSlash(t))
		}
		if sn := idleSnapper(m.Root, work, emit); sn != nil {
			sn.tile = t
			all = append(all, sn)
		}
	}
	if len(all) == 0 {
		return nil
	}
	lead := all[0]
	lead.beside = all[1:]
	if m.Written != nil {
		w := &writtenTiles{dirty: map[string]bool{}}
		w.ask, w.stop = m.Written(s.set().all())
		lead.written = w
	}
	go lead.run()
	lead.enqueue(diffJob{what: "base"})
	return lead
}

// each is every tile's snapshotter, the lead first.
func (s *snapper) each() []*snapper { return append([]*snapper{s}, s.beside...) }

// removeDirs removes the private git directories, and stops watching.
func (s *snapper) removeDirs() {
	for _, sn := range s.each() {
		_ = os.RemoveAll(sn.gitDir)
	}
	if s.written != nil {
		s.written.stop()
	}
}

// since reports which tiles were written after they were last looked at, as
// of at or later; all true when that can't be told.
func (w *writtenTiles) since(at time.Time) (dirty map[string]bool, all bool) {
	if w == nil {
		return nil, true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.asked.After(at) {
		ctx, cancel := context.WithTimeout(context.Background(), writtenWait)
		defer cancel()
		now := time.Now()
		tiles := w.ask(ctx)
		if ctx.Err() != nil {
			return nil, true
		}
		w.asked = now
		for _, t := range tiles {
			w.dirty[t] = true
		}
	}
	dirty = w.dirty
	w.dirty = map[string]bool{}
	return dirty, false
}

// tilePart is one tile's part of a call's or a turn's change.
type tilePart struct {
	sn       *snapper
	from, to string
}

// doEach is do for a session on several tiles.
func (s *snapper) doEach(j diffJob) {
	all := s.each()
	look := all
	if dirty, every := s.written.since(j.at); j.what == "tool" && !every {
		look = slices.DeleteFunc(slices.Clone(all), func(sn *snapper) bool { return !dirty[sn.tile] })
	}
	trees := make([]string, len(look))
	inParallel(len(look), func(i int) {
		if sn := look[i]; !sn.isOff() {
			trees[i] = sn.snapshotOrOff()
		}
	})
	var parts []tilePart
	for i, sn := range look {
		tree := trees[i]
		if tree == "" {
			continue // off: this tile's changes are shown no more, the others' are
		}
		from := sn.prev
		sn.prev = tree
		switch j.what {
		case "base":
			sn.base = tree
		case "tool":
			if from != "" && from != tree {
				for _, id := range append([]string{j.id}, j.also...) {
					sn.remember("tool:"+id, from, tree)
				}
				parts = append(parts, tilePart{sn, from, tree})
			}
		case "turn":
			if sn.base != "" && sn.base != tree {
				sn.remember("turn:"+strconv.FormatInt(j.turn, 10), sn.base, tree)
				parts = append(parts, tilePart{sn, sn.base, tree})
			}
			sn.base = tree
		}
	}
	switch {
	case len(parts) == 0:
	case j.what == "tool" && j.emit:
		s.reportEach(map[string]any{"toolCallId": j.id}, parts, toolPatchCap)
	case j.what == "turn":
		s.reportEach(map[string]any{"turn": j.turn}, parts, turnPatchCap)
	}
	s.settle(j.key())
}

func (s *snapper) isOff() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.off
}

// snapshotOrOff is snapshot; "" once it failed, and from then on this
// tile's diffs are off.
func (s *snapper) snapshotOrOff() string {
	tree, err := s.snapshot()
	if err != nil {
		slog.Warn("agent diffs off for a tile of this session: snapshot failed", "tile", s.work, "err", err)
		s.mu.Lock()
		s.off = true
		s.mu.Unlock()
		return ""
	}
	return tree
}

// reportEach is report for the parts of several tiles: one event.
func (s *snapper) reportEach(d map[string]any, parts []tilePart, capBytes int) {
	type found struct {
		changes []FileChange
		patch   []byte
		cut     bool
		err     error
	}
	got := make([]found, len(parts))
	inParallel(len(parts), func(i int) {
		p, g := parts[i], &got[i]
		changes, counted, err := p.sn.changes(p.from, p.to)
		if err != nil {
			g.err = err
			return
		}
		for k := range changes {
			changes[k].Tile = p.sn.tile
		}
		ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
		defer cancel()
		args := append([]string{"diff-tree", "-r", "-M", "-p", "--no-color", "--no-ext-diff", "--no-textconv"}, p.sn.under()...)
		patch, perr := p.sn.gitShown(ctx, capBytes+1, append(args, p.from, p.to)...)
		g.changes, g.patch, g.cut = changes, patch, perr != nil || !counted
	})
	changes, patch, truncated := []FileChange{}, []byte{}, false
	for i, g := range got {
		if g.err != nil { // said once: a list that couldn't be made is never "no changes"
			d["error"] = parts[i].sn.tile + ": the changed files could not be listed: " + g.err.Error()
			truncated = true
			continue
		}
		changes = append(changes, g.changes...)
		truncated = truncated || g.cut
		if room := capBytes - len(patch); len(g.patch) > room {
			g.patch, truncated = g.patch[:max(room, 0)], true
			g.patch = g.patch[:bytes.LastIndexByte(g.patch, '\n')+1]
		}
		patch = append(patch, g.patch...)
	}
	if len(changes) == 0 && d["error"] == nil {
		return
	}
	d["changes"] = changes[:min(len(changes), severalMaxChanges)]
	d["patch"] = map[string]any{"format": "git_patch", "text": string(patch), "truncated": truncated}
	s.emitUnlessClosed(d)
}

// under has git name each file of s's patch under its tile's path.
func (s *snapper) under() []string {
	return []string{"--src-prefix=a/" + s.tile + "/", "--dst-prefix=b/" + s.tile + "/"}
}

// fullDiffOn is fullDiff of tile, one of set's, as that tile's own patch —
// or, with no tile named, of every tile the call or turn changed, each
// file under its tile's path.
func (s *snapper) fullDiffOn(ctx context.Context, set tileSet, tile, key, file string) ([]byte, bool, error) {
	switch {
	case s == nil || tile != "" && !set.has(tile):
		return nil, false, ErrNoDiff
	case !set.several():
		return s.fullDiff(ctx, key, file)
	case tile == "" && file != "":
		return nil, false, errors.New("this session is on several tiles: say with tile= whose file path= is")
	}
	var out []byte
	truncated, some := false, false
	for _, sn := range s.each() {
		if tile != "" && sn.tile != tile {
			continue
		}
		var under []string
		if tile == "" {
			under = sn.under()
		}
		sn.mu.Lock()
		_, has := sn.ranges[key]
		sn.mu.Unlock()
		if !has || s.isClosed() {
			continue
		}
		b, cut, err := sn.fullDiff(ctx, key, file, under...)
		if err != nil {
			return nil, false, err
		}
		some, truncated = true, truncated || cut
		if room := fullPatchCap - len(out); len(b) > room {
			b, truncated = b[:max(room, 0)], true
			b = b[:bytes.LastIndexByte(b, '\n')+1]
		}
		out = append(out, b...)
	}
	if !some {
		return nil, false, ErrNoDiff
	}
	return out, truncated, nil
}

func (s *snapper) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// inParallel runs f(0) … f(n-1), snapsAtOnce at a time, and waits for them.
func inParallel(n int, f func(i int)) {
	slots := make(chan struct{}, snapsAtOnce)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}
