package watch

// track.go — which of a few directories were written: what an agent session
// on several tiles asks after each of its tool calls, to look only at the
// tiles that call touched (internal/term/agentdiff_several.go).

import (
	"context"
	"slices"
	"strings"
)

// Track remembers which of its directories were written.
type Track struct {
	w     *Watcher
	dirs  []string        // workspace-relative
	dirty map[string]bool // under Watcher.mu
}

// Track starts remembering writes in dirs (workspace-relative), until Stop.
func (w *Watcher) Track(dirs []string) *Track {
	t := &Track{w: w, dirs: slices.Clone(dirs), dirty: map[string]bool{}}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.tracks == nil {
		w.tracks = map[*Track]bool{}
	}
	w.tracks[t] = true
	return t
}

// Stop ends t.
func (t *Track) Stop() {
	t.w.mu.Lock()
	delete(t.w.tracks, t)
	t.w.mu.Unlock()
}

// Written answers t's directories that were written since it was last
// asked, every change made before this call counted (Sync); all of them
// when that can't be told.
func (t *Track) Written(ctx context.Context) []string {
	err := t.w.Sync(ctx)
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	var out []string
	for _, d := range t.dirs {
		if err != nil || t.dirty[d] {
			out = append(out, d)
		}
	}
	clear(t.dirty)
	return out
}

// trackLocked notes a change at rel; w.mu is held.
func (w *Watcher) trackLocked(rel string) {
	for t := range w.tracks {
		for _, d := range t.dirs {
			if rel == d || strings.HasPrefix(rel, d+"/") {
				t.dirty[d] = true
			}
		}
	}
}

// trackAll notes a change in every tracked directory: some may have been
// missed.
func (w *Watcher) trackAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for t := range w.tracks {
		for _, d := range t.dirs {
			t.dirty[d] = true
		}
	}
}
