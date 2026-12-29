package watch

// activity.go — what a test reads to know that every save made so far has
// had its chance to drive something (internal/boot's end-to-end tests wait
// on it instead of sleeping): Sync, a barrier through the kernel's queue of
// events; Activity, whether a change is held or a batch is still with its
// consumer; and Hold, which keeps batches back until a test lets them go.
// Of xbind's own only a Track asks (track.go), and Sync alone.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// syncPrefix starts the name of the marker file Sync writes into the root:
// a dot file ending in .tmp, which handle ignores like xbind's own durable
// writes (ignoreFile), so a marker never reaches a batch.
const syncPrefix = ".xbin-watch-sync-"

// ErrClosed is Sync's answer once the watcher is closed.
var ErrClosed = errors.New("watch: closed")

// Sync returns once every change made in the workspace before it was
// called has been taken in — put in the pending batch, or ignored. It
// writes a marker file into the root and waits for the watcher to read the
// marker's event: one inotify instance queues its events in the order they
// happened, and the watcher reads and handles them in that order, so each
// event queued before the marker was handled first. What became of those
// changes after that — the debounce, the consumer — Activity says.
func (w *Watcher) Sync(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err // before the marker: a done context never races a quick watcher
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrClosed
	}
	w.syncN++
	name := fmt.Sprintf("%s%d.tmp", syncPrefix, w.syncN)
	seen := make(chan struct{})
	if w.syncs == nil {
		w.syncs = map[string]chan struct{}{}
	}
	w.syncs[name] = seen
	w.mu.Unlock()
	p := filepath.Join(w.root, name)
	defer os.Remove(p)
	err := os.WriteFile(p, nil, 0o600)
	if err == nil {
		select {
		case <-seen:
			return nil
		case <-w.done:
			err = ErrClosed
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	w.mu.Lock()
	delete(w.syncs, name)
	w.mu.Unlock()
	return err
}

// synced reports an event of a Sync marker (rel, root-relative), and lets
// the Sync waiting for it return.
func (w *Watcher) synced(rel string) bool {
	if !strings.HasPrefix(rel, syncPrefix) || !strings.HasSuffix(rel, ".tmp") {
		return false
	}
	w.mu.Lock()
	if seen, ok := w.syncs[rel]; ok {
		delete(w.syncs, rel)
		close(seen)
	}
	w.mu.Unlock()
	return true
}

// Hold keeps the watcher from handing batches over until the returned func
// is called: changes are still taken in (Sync sees them, Activity says
// busy), and a debounce that runs out meanwhile hands its batch over once
// let go. A test makes a batch arrive after something it must follow — a
// save taken in before a turn's end, handed over after the release.
func (w *Watcher) Hold() (letGo func()) {
	w.mu.Lock()
	w.held++
	w.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.held--; w.held == 0 && w.heldFlush && !w.closed {
				w.heldFlush = false
				if w.timer == nil {
					w.timer = time.AfterFunc(0, w.flush)
				}
			}
		})
	}
}

// Activity reports whether the watcher holds changes it has not handed
// over (a batch waiting out its debounce) or handed over a batch its
// consumer has not said it handled (Handled), and a count that moves with
// each change taken in, each batch sent and each batch handled: two reads
// with the same count, not busy, saw nothing happen in between.
func (w *Watcher) Activity() (busy bool, seq uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending) > 0 || w.timer != nil || w.handled < w.sent, w.seq
}

// Handled says the consumer is done with a batch it received from C (what
// Activity counts): it ran everything that batch drives.
func (w *Watcher) Handled() {
	w.mu.Lock()
	w.handled++
	w.seq++
	if w.moved != nil {
		close(w.moved)
		w.moved = nil
	}
	w.mu.Unlock()
}

// HandOver hands every change made before it was called at a path that of
// says yes to (nil: everywhere) over to the consumer now, whatever is left of
// the debounce, and returns once the consumer handled it. For whoever is
// about to do one thing with everything saved so far in a few tiles: a
// debounce that other tiles' saves keep going can hold a save back for long.
// All other changes keep their debounce: half of somebody's save, handed
// over, would be built as it is.
func (w *Watcher) HandOver(ctx context.Context, of func(path string) bool) error {
	if err := w.Sync(ctx); err != nil {
		return err
	}
	var paths []string
	w.mu.Lock()
	for p := range w.pending {
		paths = append(paths, p)
	}
	w.mu.Unlock()
	if of != nil { // asked without the lock: it may take others
		paths = slices.DeleteFunc(paths, func(p string) bool { return !of(p) })
	}
	w.mu.Lock()
	w.sendLocked(paths)
	upto := w.sent
	if w.heldFlush { // Hold: the batch it keeps is one more
		upto++
	}
	for w.handled < upto {
		if w.moved == nil {
			w.moved = make(chan struct{})
		}
		moved := w.moved
		w.mu.Unlock()
		select {
		case <-moved:
		case <-w.done:
			return ErrClosed
		case <-ctx.Done():
			return ctx.Err()
		}
		w.mu.Lock()
	}
	w.mu.Unlock()
	return nil
}
