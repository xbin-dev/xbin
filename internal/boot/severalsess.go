package boot

// severalsess.go — what sessions on several tiles (D441, internal/term
// several.go) ask of the rest of xbind.

import (
	"context"

	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/watch"
)

// writtenTiles answers which of a session's tiles were written, from the
// workspace's watcher (term.Manager.Written).
func writtenTiles(w *watch.Watcher) term.WatchTiles {
	return func(tiles []string) (func(context.Context) []string, func()) {
		t := w.Track(tiles)
		return t.Written, t.Stop
	}
}
