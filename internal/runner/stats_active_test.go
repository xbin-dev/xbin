package runner

import (
	"encoding/json"
	"testing"

	"github.com/xbin-dev/xbin/internal/sbx"
)

// The running sandboxes by class (D323): each sample is the registry's own
// count, the history keeps the tiles' retention, and the count "now" is read
// at the request — never the filesystem, never /proc (the runner here has no
// workspace, no registry of tiles and no cgroups at all).
func TestActiveSandboxesSeries(t *testing.T) {
	reg := sbx.New()
	r := &Runner{Sandboxes: reg}
	r.stats.once.Do(func() {}) // no sampler goroutine: the test samples by hand
	end1 := reg.Add(sbx.Entry{ID: "b1", Kind: sbx.Backend, Tile: "apps/a"})
	reg.Add(sbx.Entry{ID: "t1", Kind: sbx.Terminal, Tile: "apps/a"})
	reg.Add(sbx.Entry{ID: "a1", Kind: sbx.Agent, Tile: "apps/a"})
	endBox := reg.Add(sbx.Entry{ID: "s1", Kind: sbx.Tile, Tile: "apps/a", Name: "box"})
	r.activeSample()
	a := r.ActiveSandboxes(false)
	if len(a.Series) != 1 || a.Series[0].Counts != (sbx.Counts{Apps: 1, Terminals: 2, Sub: 1}) || a.Series[0].T == 0 {
		t.Fatalf("first sample: %+v", a.Series)
	}
	if a.IntervalSec != statsInterval.Seconds() {
		t.Fatalf("interval %v", a.IntervalSec)
	}
	end1()
	endBox()
	// "now" is counted at the request, ahead of the next sample
	if cur := r.ActiveSandboxes(false).Cur; cur.Counts != (sbx.Counts{Terminals: 2}) || cur.T == 0 {
		t.Fatalf("cur after two ended: %+v", cur)
	}
	for i := 0; i < statsHistory+10; i++ {
		r.activeSample()
	}
	a = r.ActiveSandboxes(false)
	if len(a.Series) != statsHistory {
		t.Fatalf("history kept %d points, want %d (the tiles' retention)", len(a.Series), statsHistory)
	}
	if last := a.Series[len(a.Series)-1]; last.Counts != (sbx.Counts{Terminals: 2}) {
		t.Fatalf("last point %+v", last)
	}
	// the series is a copy: a caller can't change the sampler's
	a.Series[0].Apps = 99
	if r.ActiveSandboxes(false).Series[0].Apps == 99 {
		t.Fatal("ActiveSandboxes handed out the sampler's own slice")
	}
	// the wire shape GET /runtime and GET /sandboxes carry
	b, _ := json.Marshal(r.ActiveSandboxes(false))
	var w struct {
		IntervalSec float64          `json:"intervalSec"`
		Cur         map[string]int64 `json:"cur"`
		Series      []map[string]int64
	}
	if err := json.Unmarshal(b, &w); err != nil || w.Cur["terminals"] != 2 || w.Cur["apps"] != 0 || w.Cur["t"] == 0 ||
		len(w.Series) != statsHistory || w.Series[0]["sub"] != 0 {
		t.Fatalf("wire shape: %s (%v)", b, err)
	}
	// the stats snapshot carries the same
	if snap := r.StatsSnapshot(); snap["active"].(Active).Cur.Terminals != 2 {
		t.Fatalf("StatsSnapshot's active: %+v", snap["active"])
	}
}

// A runner with no sandbox registry (nil) counts nothing and never fails.
func TestActiveSandboxesNilRegistry(t *testing.T) {
	r := &Runner{}
	r.stats.once.Do(func() {})
	r.activeSample()
	if a := r.ActiveSandboxes(false); a.Cur.Total() != 0 || len(a.Series) != 1 || a.Series[0].Total() != 0 {
		t.Fatalf("%+v", a)
	}
}
