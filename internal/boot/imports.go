package boot

// imports.go — imported tiles' other two halves (D288, D289): the source,
// internal/gitsrc (resolving what a person typed, fetching one commit into
// a stage), and the update service, internal/imports (checking each
// import, installing what its policy says, telling its managers). The
// plane's half is wireImports (deploywire.go).
//
// The service is built with the broker (stepBroker), so the routes and the
// plane's per-tile hook have it from the start, and its loop starts last
// (stepImports): its first pass may install a version, which needs the
// runner, the server and the push plane. It stops first at shutdown
// (serve.go), before anything an install or a check uses stops: its remote
// calls are cancelled, and a deploy the plane already queued goes on — the
// plane's journal settles it, and the next start reads how it ended from
// the record.

import (
	"context"
	"log/slog"
	"time"

	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
)

// wireImportService builds the source and the update service and installs
// them: the broker's routes (resolve, import, the acts, the listing), the
// plane's ImportGone (a tile created at an imported tile's path, stop
// following), and GET /alerts' and the push plane's notices to managers.
//
// The workspace id that spreads every import's check over the day
// (imports.Offset) is left to the service: xbind has no other stable,
// workspace-unique id — the push relay's exists only while push is on, an
// external URL changes with a domain — so it keeps a random seed of its
// own beside the state files, made the first time an import needs one.
func (st *State) wireImportService(dp *deployments.Plane, brk *broker.Broker) error {
	remote := gitsrc.New(st.WS)
	// A fetch brings no more than a tile may be, twice over (gitsrc
	// budget.go). The git that receives it runs under a memory and a process
	// cap where cgroups are on: the cgroup step, which comes after this one
	// and before anything is served, hands the source its manager (D293).
	remote.MaxBytes = 2 * checkpoint.DefaultCaps().Bytes
	// Imports are fetched from public hosts, over encrypted transports,
	// unless the workspace's admin says otherwise (imports.privateHosts,
	// imports.allowHosts), asked at every run. The broker's older routes
	// ask the same rule (its ImportSource's Reach, D295).
	if set := st.settings; set != nil {
		remote.PrivateHosts = func() bool { return set.ImportDefaults().AllowsPrivateHosts() }
		remote.AllowHosts = func() []string { return set.ImportDefaults().AllowedHosts() }
	}
	// Temporary stages are a look's own, removed when it ends: at a start,
	// before any route is served, every one is a crash's leftover — swept
	// here, all of them (one listing of .xbin/imports, xbind's own
	// directory), not only those an hour old (D293).
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := remote.SweepTemp(ctx, 0); err != nil {
		slog.Warn("imports: a temporary stage couldn't be removed", "err", err)
	}
	cancel()
	svc, err := imports.New(imports.Config{Root: st.WS, Plane: dp, Remote: imports.GitRemote(remote),
		Notifier: brk.ImportNotifier(), Settings: st.settings})
	if err != nil {
		return err
	}
	brk.ImportSource = remote
	brk.SetImportService(svc)
	brk.SetImportFacts(broker.ImportFactsOf(dp, svc)) // the workspace agent's import lines (D291)
	dp.ImportGone = svc.Reset
	st.importSvc, st.importSrc = svc, remote
	return nil
}

// stepImports starts the update service's loop: its first pass runs what
// fell due while xbind was down, over the import records (nothing walks the
// workspace). (Temporary stages a crash left were swept when the source was
// made, before anything was served: wireImportService.)
func (st *State) stepImports() error {
	if st.importSvc == nil {
		return nil
	}
	st.importSvc.Start()
	return nil
}

// stopImports ends the update service at shutdown: its loop, its checks and
// fetches, and its waits for deploys (which go on).
func (st *State) stopImports() {
	if st.importSvc != nil {
		st.importSvc.Close()
	}
}
