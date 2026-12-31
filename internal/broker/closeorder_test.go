package broker

import (
	"errors"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// Close's order, observed through the real calls: a delivery to a
// delegation holder that is in flight when Close begins — one that reaches
// its tile through the proxy, which mounts the tile's volumes — finishes while the views are still there; it never meets
// resources that were taken down first (the other way round it mounted
// them again after, and that gocryptfs outlived xbind). And after Close a
// mount is refused.
func TestCloseOrder(t *testing.T) {
	db := resenc.Volume{Label: "res:apps/x/db", ScopeKey: "apps~x", Name: "db"}
	b := &Broker{resenc: resenc.New(t.TempDir(), "/nonexistent/gocryptfs", func(string) ([]byte, error) { return make([]byte, 32), nil })}
	n := b.holderNotes()
	started, got := make(chan struct{}), make(chan error, 1)
	n.wg.Add(1)
	go func() { // a delivery in flight
		defer n.wg.Done()
		close(started)
		<-n.ctx.Done() // (Close stops the notifier, then waits for it)
		time.Sleep(50 * time.Millisecond)
		_, err := b.resenc.Use(db, "apps/x", 0, nil)
		got <- err
	}()
	<-started
	b.Close()
	if err := <-got; errors.Is(err, resenc.ErrClosed) {
		t.Fatal("a delivery in flight met the resources already closed: Close took them down before it waited for the deliveries")
	}
	if _, err := b.resenc.Use(db, "apps/x", 0, nil); !errors.Is(err, resenc.ErrClosed) {
		t.Fatalf("a mount after Close: %v", err)
	}
}
