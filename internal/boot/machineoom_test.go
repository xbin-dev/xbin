package boot

import (
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/runner"
)

// Memory that ran out for everybody names the tile that was ended for it, for
// an hour, and asks nobody to raise that tile's limit.
func TestMachineOOMAlert(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	st := zsBoot(t, zsWorkspace(t)).st
	at := time.Date(2026, 12, 29, 14, 2, 0, 0, time.UTC)
	said := func(now time.Time) (out []string) {
		for _, a := range st.machineOOM.alerts(now) {
			if a.Level != "warn" || a.Kind != "memory" || a.Action != nil {
				t.Errorf("%+v", a)
			}
			out = append(out, a.Tile+": "+a.Message)
		}
		return out
	}
	st.Run.OnOOM(runner.OOMEvent{Tile: "apps/zsnode", Deployment: "main", Kills: 1, LimitMiB: 2048, Machine: true})
	if as := st.machineOOM.alerts(time.Now()); len(as) != 1 || as[0].Tile != "apps/zsnode" {
		t.Fatalf("told of a kill by the machine: %+v", as)
	}
	for _, a := range st.Broker.TileAlerts("apps/zsnode") {
		if a.Kind == "oom" {
			t.Errorf("somebody is asked to raise its limit: %+v", a)
		}
	}
	st.machineOOM = machineOOM{}
	st.machineOOM.note("apps/b", "apps/b", at)
	st.machineOOM.note("a person's partition of apps/a", "", at)
	st.machineOOM.note("apps/b", "apps/b", at.Add(30*time.Minute))
	const lead = "xbin's machine ran out of memory, and the kernel ended the backend of "
	want := []string{": " + lead + "a person's partition of apps/a at 14:02 UTC. It starts again when it is used.",
		"apps/b: " + lead + "apps/b, 2× since 14:02 UTC. It starts again when it is used."}
	if got := said(at.Add(40 * time.Minute)); !slices.Equal(got, want) {
		t.Errorf("said %q, want %q", got, want)
	}
	if got := said(at.Add(80 * time.Minute)); len(got) != 1 {
		t.Errorf("an hour after the first: %q", got)
	}
	if got := said(at.Add(3 * time.Hour)); len(got) != 0 {
		t.Errorf("much later: %q", got)
	}
}
