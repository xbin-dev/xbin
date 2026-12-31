package boot

// volumes.go: what the broker asks of the runner when who has a volume has to
// let go of it, though he may go on (broker/volumemode.go).

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/util"
)

// resumeLimit is how long a backend that starts again may build and start.
const resumeLimit = 10 * time.Minute

// pauseBackends is the broker's PauseBackends: every backend of tiles stops,
// all of them before it returns, and resume starts again those that ran, each
// deployment's and each person's. One that starts by itself meanwhile, for a
// request, is that one.
func (st *State) pauseBackends(tiles []string) (resume func()) {
	type one struct{ tile, dep, part string }
	run, ran := st.Run, map[one]bool{}
	for _, tile := range tiles {
		_, deps := st.Deployments.DeploymentsOf(tile)
		for _, dep := range deps {
			if s := run.DeploymentStatus(tile, dep).State; s != "idle" && s != "failed" {
				ran[one{tile, dep, ""}] = true // running, or on its way
			}
		}
		for _, e := range run.Sandboxes.List(sbx.Filter{Kind: sbx.Backend, Tile: tile}) {
			if e.Tile == tile && e.Partition != "" {
				dep := e.Deployment
				if dep == "" {
					dep = util.MainDeployment
				}
				ran[one{tile, dep, e.Partition}] = true
			}
		}
	}
	var stopped sync.WaitGroup
	for _, tile := range tiles {
		stopped.Go(func() { run.Stop(tile) })
	}
	stopped.Wait()
	return func() {
		defer run.WakeAlwaysOn() // and one that is to stay up and waited to be tried again: the stop ended that
		for o := range ran {
			if c, ok := st.Reg.Component(o.tile); ok && o.part == "" {
				run.ChangedDeployment(c, o.dep) // an error from before doesn't stand in its way
			}
		}
		for o := range ran {
			c, ok := st.Reg.Component(o.tile)
			if !ok {
				continue
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), resumeLimit)
				defer cancel()
				var err error
				if o.part != "" {
					_, err = run.EnsurePartition(ctx, c, o.dep, o.part, runner.StartBackground)
				} else {
					_, err = run.EnsureDeployment(ctx, c, o.dep) // deployment: the one that ran
				}
				if err != nil {
					slog.Warn("a backend that was stopped to have its files mounted anew did not start again", "component", o.tile, "deployment", o.dep, "partition", o.part, "err", err)
				}
			}()
		}
	}
}
