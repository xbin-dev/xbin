package broker

// tiledelete_index.go — which paths are a deleted tile's (D352): for the
// page xbind answers at a deleted tile's path (server deletedpage.go). One
// listing of data/deleted/, kept until a record changes (every change is
// published: publishDeleted drops it) — never a listing per request.

import (
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/tiledelete"
)

type deletedIndex struct {
	mu    sync.Mutex
	valid bool
	paths map[string]time.Time // tile → when it was deleted (the newest record of the path)
}

var deletedIndexes sync.Map // *Broker → *deletedIndex

func (b *Broker) deletedIdx() *deletedIndex {
	v, _ := deletedIndexes.LoadOrStore(b, &deletedIndex{})
	return v.(*deletedIndex)
}

func (b *Broker) dropDeletedIndex() {
	ix := b.deletedIdx()
	ix.mu.Lock()
	ix.valid = false
	ix.mu.Unlock()
}

// DeletedTileAt answers whether path is a deleted tile's — its own path or
// under it — whose record still stands (deleted, being restored or wiped)
// with no tile registered there now, and when it was deleted.
func (b *Broker) DeletedTileAt(path string) (string, time.Time, bool) {
	ix := b.deletedIdx()
	ix.mu.Lock()
	if !ix.valid {
		ix.paths = map[string]time.Time{}
		recs, _ := b.tdel().area.List()
		for _, r := range recs {
			if r.State == tiledelete.Deleting || r.Committed.IsZero() {
				continue
			}
			if at, seen := ix.paths[r.Tile]; !seen || r.Committed.After(at) {
				ix.paths[r.Tile] = r.Committed
			}
		}
		ix.valid = true
	}
	var tile string
	var at time.Time
	for t, when := range ix.paths {
		if (path == t || strings.HasPrefix(path, t+"/")) && len(t) > len(tile) {
			tile, at = t, when
		}
	}
	ix.mu.Unlock()
	if tile == "" {
		return "", time.Time{}, false
	}
	if _, there := b.Reg.Component(tile); there {
		return "", time.Time{}, false
	}
	return tile, at, true
}
