package boot

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// covers D127t PD-26 — in a running xbind a saved file reads and judges none
// of the data people's partitions keep, however many there are: that waits for
// a tile that comes or goes, and then happens with that very change. Shown by
// a partition of a tile that was never there, put on disk behind xbind's back:
// a sweep would mark it. And never marked is what a tile's deployment keeps whose
// record this xbind can't use.
func TestASaveSweepsOnlyWhenATileCameOrWent(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	ws := zsWorkspace(t)
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const live = "data/resources-enc/.deployments/apps~held/live/ns.json"
	write("apps/held/scope.json", `{"resources":{"state":{"type":"kv"}}}`)
	write("apps/held/index.html", "<p>held")
	write("data/deployments/"+util.TileKey("apps/held")+".json", strings.Replace(dplRecord("apps/held", 1, "", "live", false, map[string]string{"main": "", "live": dplTreeA}), `"schema":1`, `"schema":99`, 1))
	write(live, `{"schema":1,"scope":"apps/held","deployment":"live","state":"seeded"}`)
	d := zsBoot(t, ws)
	// settled returns once the watch loop has handled every change made before.
	settled := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		for {
			if err := d.st.watcher.Sync(ctx); err != nil {
				t.Fatalf("the watcher's barrier: %v", err)
			}
			if busy, _ := d.st.watcher.Activity(); !busy {
				return
			}
			time.Sleep(time.Millisecond) // a poll of the condition, not a wait for time
		}
	}
	write("apps/came/index.html", "<p>one")
	settled()

	const ns = "data/resources-enc/.partitions/apps~never/main/"
	pkey := util.PartitionKey("alice", "uid-alice")
	write(ns+pkey+"/ns.json", `{"schema":1,"scope":"apps/never","deployment":"main","partition":{"user":"alice","uid":"uid-alice","tile":"apps/never","created":"2026-12-30T00:00:00Z"}}`)
	mark := func(rel string) string {
		t.Helper()
		var m struct {
			Orphaned  string
			Partition struct{ Orphan string }
		}
		b, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(rel)))
		if err == nil {
			err = json.Unmarshal(b, &m)
		}
		if err != nil {
			t.Fatal(err)
		}
		return cmp.Or(m.Partition.Orphan, m.Orphaned)
	}
	write("apps/came/index.html", "<p>two")
	settled()
	if m := mark(ns + pkey + "/ns.json"); m != "" {
		t.Fatalf("a saved page swept the workspace's partitions: marked %q", m)
	}
	if err := os.RemoveAll(filepath.Join(ws, "apps", "came")); err != nil {
		t.Fatal(err)
	}
	settled()
	for end := time.Now().Add(time.Minute); mark(ns+pkey+"/ns.json") != "tile-removed"; time.Sleep(time.Millisecond) { // (on a busy machine a moment after the batch)
		if time.Now().After(end) {
			t.Fatalf("a tile that went swept nothing: %q, want tile-removed", mark(ns+pkey+"/ns.json"))
		}
	}
	if m := mark(live); m != "" {
		t.Errorf("the data of a deployment whose record can't be used is marked since %q, to be deleted", m)
	}
}
