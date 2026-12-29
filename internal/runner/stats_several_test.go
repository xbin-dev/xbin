package runner

import (
	"os/exec"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// A session on several tiles is sampled once and listed once, beside the
// tiles and never as one; its use is in no tile's history, where a session
// on one tile is.
func TestSeveralTilesStats(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	reg := sbx.New()
	r := &Runner{Sandboxes: reg, Reg: &registry.Registry{}}
	r.stats.once.Do(func() {}) // no sampler goroutine: the test samples by hand
	six := []string{"apps/a", "apps/b", "apps/c"}
	at := time.Now().Add(-time.Minute)
	reg.Add(sbx.Entry{ID: "m", Kind: sbx.Agent, Tile: "apps/a", Tiles: six, User: "bob", Label: "claude", PID: cmd.Process.Pid, Started: at})
	if got := r.SeveralStats(); len(got) != 0 {
		t.Fatalf("listed before a sample: %+v", got)
	}
	reg.Add(sbx.Entry{ID: "one", Kind: sbx.Agent, Tile: "apps/a", User: "bob", PID: cmd.Process.Pid})
	r.statsSample()
	r.statsSample()
	got := r.SeveralStats()
	if len(got) != 1 {
		t.Fatalf("%d sessions on several tiles, want one: %+v", len(got), got)
	}
	s := got[0]
	if s.ID != "m" || s.User != "bob" || s.Label != "claude" || s.Kind != sbx.Agent || !equalStrings(s.Tiles, six) || !s.Started.Equal(at) || s.MemMax != 0 {
		t.Errorf("the session: %+v", s)
	}
	if len(s.Series) != 2 || s.Cur != s.Series[1] || s.Cur.Mem == 0 || s.Cur.Pids != 1 {
		t.Errorf("its samples: cur %+v of %+v", s.Cur, s.Series)
	}
	s.Series[0].Mem = -1
	if r.SeveralStats()[0].Series[0].Mem == -1 {
		t.Error("SeveralStats handed out the sampler's own slice")
	}
	if tiles := r.StatsSnapshot()["tiles"].([]TileStats); len(tiles) != 0 {
		t.Errorf("it is among the tiles: %+v", tiles)
	}
	var read []string
	for _, rd := range r.histSnapshot().Readings {
		read = append(read, rd.Tile+" "+rd.Source)
	}
	if !equalStrings(read, []string{"apps/a one"}) {
		t.Errorf("the tiles' history reads %q, want the session on one tile alone", read)
	}
}
