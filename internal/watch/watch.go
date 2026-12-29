// Package watch provides a recursive, debounced workspace watcher on top of
// fsnotify (which is non-recursive). It coalesces editor atomic-save dances
// (write-tmp → rename) and emits per-component change batches.
//
// Consumers: the events hub (live reload), the runner (rebuilds), the
// registry (rescan), and the deps materializer.
package watch

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/xbin-dev/xbin/internal/util"
)

// Event is a debounced change notification for one workspace-relative path
// (a file's parent chain decides which components it belongs to; that mapping
// is the consumer's job via registry.Resolve).
type Event struct {
	// Paths are the workspace-relative file paths that changed in this batch.
	Paths []string
	// Last is when the batch's last change was seen, of any path: every save
	// in it was made before then.
	Last time.Time
	// At is when each path's last change in the batch was seen: every save
	// of that file was made before then. A batch gathers the saves of every
	// tile within one debounce, so a tile's own time is the latest of its
	// paths' (LastOf) — what a judge of "was this tile's save read already"
	// asks (the runner's ChangedSaved, the hold's covered), never Last,
	// which another tile's later save moves.
	At map[string]time.Time
}

// LastOf is the latest change of paths in the batch (At); a path without
// one (a batch made without At) answers Last. Zero for no paths.
func (e Event) LastOf(paths ...string) time.Time {
	var t time.Time
	for _, p := range paths {
		at, ok := e.At[p]
		if !ok {
			at = e.Last
		}
		if at.After(t) {
			t = at
		}
	}
	return t
}

type Watcher struct {
	root     string
	fs       *fsnotify.Watcher
	debounce time.Duration

	mu      sync.Mutex
	pending map[string]time.Time // path → its latest change seen (Event.At)
	timer   *time.Timer
	closed  bool // Close ran: no batch is sent any more, C is closed

	// what Activity and Sync read (activity.go)
	sent, handled uint64                   // batches sent on C, and those the consumer said it handled
	seq           uint64                   // every change taken in, batch sent and batch handled
	syncs         map[string]chan struct{} // Sync's markers not seen yet, by root-relative name
	syncN         uint64
	tracks        map[*Track]bool // who asks which directories were written (track.go)
	held          int             // Hold: batches are kept until it is let go
	heldFlush     bool            // a debounce ran out while held: flush once let go
	moved         chan struct{}   // closed at the next batch handled (HandOver)

	// C carries the batches; Close closes it, so a consumer ranging over it
	// ends — after the batch it holds, never with one more a debounce timer
	// still had pending.
	C    chan Event
	done chan struct{}
}

// ignoreFile reports editor droppings and other files that must never
// trigger reloads or rebuilds.
func ignoreFile(name string) bool {
	base := filepath.Base(name)
	switch {
	case strings.HasSuffix(base, ".swp"), strings.HasSuffix(base, ".swx"),
		strings.HasSuffix(base, "~"), strings.HasPrefix(base, ".#"),
		base == "4913", // vim's permission probe
		base == ".git", // a repository made or removed: its content isn't the tile's (ignoreDir), nor is its being there
		strings.HasPrefix(base, ".goutputstream"),
		// xbind's own durable writes (internal/fsutil): ".<name>.<random>.tmp"
		// appears and is renamed away — the rename target is the change.
		strings.HasPrefix(base, ".") && strings.HasSuffix(base, ".tmp"):
		return true
	}
	return false
}

func ignoreDir(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) > 0 && util.ReservedTop[parts[0]] && parts[0] != "xbin" {
		// data/, home/, .xbin/, vendor/ never drive reloads. (Top-level
		// "xbin" is reserved as an id but isn't a real directory.)
		return true
	}
	for _, p := range parts {
		if util.IgnoredDirs[p] || (strings.HasPrefix(p, ".") && p != ".") {
			return true
		}
	}
	return false
}

func New(root string, debounce time.Duration) (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		root: root, fs: fw, debounce: debounce,
		pending: map[string]time.Time{},
		C:       make(chan Event, 16),
		done:    make(chan struct{}),
	}
	if err := w.addRecursive(root); err != nil {
		fw.Close()
		return nil, err
	}
	go w.loop()
	return w, nil
}

func (w *Watcher) addRecursive(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(w.root, p)
		if rel != "." && ignoreDir(rel) {
			return filepath.SkipDir
		}
		if err := w.fs.Add(p); err != nil {
			slog.Warn("watch add failed", "dir", p, "err", err)
		}
		return nil
	})
}

func (w *Watcher) loop() {
	for {
		select {
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			w.handle(ev)
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			slog.Warn("watch error", "err", err)
			w.trackAll() // (an overflow: which writes it lost can't be told)
		case <-w.done:
			return
		}
	}
}

func (w *Watcher) handle(ev fsnotify.Event) {
	rel, err := filepath.Rel(w.root, ev.Name)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	if w.synced(rel) { // Sync's marker (activity.go): every event before it was handled
		return
	}
	if ignoreDir(filepath.Dir(rel)) || ignoreFile(rel) {
		return
	}

	// New directories must be watched immediately (mkdir -p a/b/c arrives as
	// one event for "a" on some kernels).
	if ev.Op.Has(fsnotify.Create) {
		if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
			_ = w.addRecursive(ev.Name)
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	now := time.Now()
	w.pending[rel] = now
	w.trackLocked(rel)
	w.seq++
	if w.timer == nil {
		w.timer = time.AfterFunc(w.debounce, w.flush)
	} else {
		w.timer.Reset(w.debounce)
	}
}

// flush sends the pending batch once its debounce ran out.
func (w *Watcher) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer = nil
	paths := make([]string, 0, len(w.pending))
	for p := range w.pending {
		paths = append(paths, p)
	}
	w.sendLocked(paths)
}

// sendLocked sends those of paths that are pending as one batch — under mu,
// so it never sends on the C Close closed (the send never blocks: a slow
// consumer loses the batch). What stays pending keeps its debounce.
func (w *Watcher) sendLocked(paths []string) {
	if w.closed || len(paths) == 0 {
		return
	}
	if w.held > 0 { // Hold (activity.go): handed over, all of it, once let go
		w.heldFlush = true
		return
	}
	ev := Event{At: map[string]time.Time{}}
	for _, p := range paths {
		at, ok := w.pending[p]
		if !ok {
			continue // handed over meanwhile
		}
		delete(w.pending, p)
		ev.Paths, ev.At[p] = append(ev.Paths, p), at
		if at.After(ev.Last) {
			ev.Last = at
		}
	}
	if len(w.pending) == 0 && w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if len(ev.Paths) == 0 {
		return
	}
	w.seq++
	select {
	case w.C <- ev:
		w.sent++
	default:
		slog.Warn("watch: consumer slow, dropping batch", "n", len(ev.Paths))
	}
}

// Close stops the watcher: a pending debounce is dropped and C closed, so
// a consumer ranging over C ends once it has handled what it holds — a
// change that lands after Close drives nothing (xbind's shutdown: nothing
// is rescanned, provisioned or written into the workspace after it).
// Idempotent.
func (w *Watcher) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	close(w.C)
	w.mu.Unlock()
	close(w.done)
	return w.fs.Close()
}
