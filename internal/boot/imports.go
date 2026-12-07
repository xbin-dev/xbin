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
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/runner"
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
	signIns := st.wireImportSignIns(remote, brk, dp)
	svc, err := imports.New(imports.Config{Root: st.WS, Plane: dp, Remote: imports.GitRemote(remote),
		Notifier: brk.ImportNotifier(), Settings: st.settings,
		// a tile's daily check asks whether its ssh sign-in's host takes
		// post-quantum keys now (at most once a day per host; D296)
		PostQuantum: func(ctx context.Context, tile, url string) {
			signIns.RecheckPostQuantum(ctx, gitsrc.Scope{Tile: tile}, url, remote.AcceptsPQ)
		}})
	if err != nil {
		return err
	}
	brk.ImportSource = remote
	brk.SetImportService(svc)
	brk.SetImportFacts(broker.ImportFactsOf(dp, svc)) // the workspace agent's import lines (D291)
	// An import that is gone — it stopped following, or a tile is made at
	// its path — takes the tile's sign-ins with it (D296).
	dp.ImportGone = func(tile string) {
		svc.Reset(tile)
		signIns.TileGone(tile, "the tile's import ended")
	}
	st.importSvc, st.importSrc = svc, remote
	return nil
}

// wireImportSignIns opens the workspace's sign-ins for private repositories
// (D296, internal/gitauth): data/imports/signins.json and its secrets,
// sealed under the vault barrier — in the clear only in the plaintext vault
// mode (--insecure-vault, --no-auth), as every vault file then. Every run
// that talks to a repository asks it (gitsrc.Remote.SignIns). An ssh
// sign-in's key is written, for the one run that uses it, into a directory
// of xbind's private scratch beside the sandboxes' launch directory — in
// the runtime directory, memory-backed — and whatever a crash left there is
// removed here, before anything is served: one removal of that directory.
func (st *State) wireImportSignIns(remote *gitsrc.Remote, brk *broker.Broker, dp *deployments.Plane) *gitauth.Store {
	o := gitauth.Options{Dir: filepath.Join(st.WS, "data", "imports"), Plaintext: func() bool { return brk.AllowInsecureVault },
		// a tile's sign-in lives while its tile has an import: a deleted
		// tile's goes at the next rescan (stepWatch, SweepTiles), and
		// whenever the store reads its file — one lookup of the plane's
		// in-memory record per tile sign-in, never a walk
		// (or one POST /imports/attach gave a sign-in whose backend's deploy
		// hasn't committed the import yet)
		Imported: func(tile string) bool { _, ok := dp.ImportOf(tile); return ok || brk.ImportAttaching(tile) }}
	if b := brk.Barrier(); b != nil {
		o.Vault = b
	}
	signIns := gitauth.New(o)
	remote.SignIns = signIns
	var dirs []string
	for _, d := range runner.LaunchDirs(st.WS) {
		dirs = append(dirs, filepath.Join(filepath.Dir(d), "gitkeys"))
	}
	if err := remote.SetKeyDir(dirs...); err != nil {
		slog.Warn("imports: no private directory for an ssh sign-in's key while git uses it — imports with an ssh sign-in fail until there is one (a runtime directory: RuntimeDirectory=xbin in the unit, or XDG_RUNTIME_DIR)", "err", err)
	}
	brk.ImportSignIns, brk.ImportKeys = signIns, remote
	st.importSignIns = signIns
	return signIns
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
