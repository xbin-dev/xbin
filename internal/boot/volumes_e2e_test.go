package boot

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/util"
)

// A change that an old and a new version can't live through side by side (how
// a tile's files are mounted): every backend of the tiles it concerns has
// ended before any starts again, and those that ran start again without a
// request, with an error from before forgotten. One that didn't run stays as it
// was, and so does a tile it doesn't concern. One that is to stay up and waited to
// be tried again is tried now: the stop ended that, and no request comes for it.
func TestPauseBackends(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs backends")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)
	const a, b, idle, other, stays = "apps/pb-a", "apps/pb-b", "apps/pb-idle", "apps/pb-other", "apps/pb-stays"
	for _, tile := range []string{a, b, idle, other} {
		x.pyTile(t, tile, "v0")
	}
	run := x.st.Run
	run.Stop(idle)
	// b's newest version couldn't start, for a reason that is gone by the time
	// of the change; the one before it serves
	fails := filepath.Join(t.TempDir(), "fails")
	if err := os.WriteFile(fails, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	x.write(t, b, "backend/server.py", "import os, sys\nif os.path.exists("+strconv.Quote(fails)+"): sys.exit('not now')\n"+pyServer)
	x.waitFor(t, b+"'s new version to fail", func() bool {
		s := run.DeploymentStatus(b, util.MainDeployment)
		return s.State == "healthy" && s.Error != ""
	})
	x.settle(t)
	if err := os.Remove(fails); err != nil {
		t.Fatal(err)
	}
	var has atomic.Bool
	hold := run.HoldVolumes
	run.HoldVolumes = func(v *registry.Component, dep, part, who string, wait time.Duration) (*runner.VolumeHold, error) {
		if v.Path == stays && !has.Load() {
			return nil, errors.New("its files can't be mounted")
		}
		return hold(v, dep, part, who, wait)
	}
	x.write(t, stays, "backend/server.py", pyServer)
	x.write(t, stays, "marker.txt", "v0")
	x.write(t, stays, "xbin.json", `{"runtime":"python","alwaysOn":true}`)
	x.waitFor(t, stays+" to wait for its files", func() bool { return run.DeploymentStatus(stays, util.MainDeployment).Error != "" })

	gen := func(tile string) int { return run.DeploymentStatus(tile, util.MainDeployment).Gen }
	state := func(tile string) string { return run.DeploymentStatus(tile, util.MainDeployment).State }
	before := map[string]int{a: gen(a), b: gen(b), other: gen(other)}

	resume := x.st.pauseBackends([]string{a, b, idle, stays, "apps/gone"})
	has.Store(true)
	for tile, want := range map[string]string{a: "idle", b: "failed", idle: "idle", stays: "idle"} {
		if s := state(tile); s != want {
			t.Errorf("%s is %s once all were stopped, want %s", tile, s, want)
		}
	}
	resume()
	for _, tile := range []string{a, b, stays} {
		x.waitFor(t, tile+" to run again", func() bool { return state(tile) == "healthy" })
		if gen(tile) == before[tile] {
			t.Errorf("%s runs on as generation %d", tile, gen(tile))
		}
	}
	x.settle(t)
	if state(idle) != "idle" || state(other) != "healthy" || gen(other) != before[other] {
		t.Errorf("a tile that didn't run is %s; one it doesn't concern is %s, generation %d, was %d", state(idle), state(other), gen(other), before[other])
	}
}
