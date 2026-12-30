package boot

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/apptunnel"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/events"
	ingressPkg "github.com/xbin-dev/xbin/internal/ingress"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/watch"
)

// serve opens the gateway socket, the optional ingress listener and the
// console listener, prints the login line, and serves until ctx is done.
func (st *State) serve(ctx context.Context) error {
	cfg, run, brk, px := st.Cfg, st.Run, st.Broker, st.Proxy
	// the running sandboxes by class, a point a minute from now until
	// shutdown (D323): the admin console's day-long chart
	run.StartActiveHistory()
	defer run.StopActiveHistory()
	st.enablePreviews()
	handler := st.Server.Handler()
	if clash := st.Server.SealedAPIClash(); clash != "" {
		return fmt.Errorf("%s", clash) // every route is registered by now (server/sealed.go)
	}
	st.Server.SetPreviewHandler(handler) // a render's requests enter where a browser's do
	if brk != nil {
		// deleted tiles' wipes: one timer over the records (D352); the first
		// pass gives a wipe already due 24 hours from this start
		brk.StartTileWipes(broker.EnvWipeOptions())
		brk.StartNamespaceSweeps() // …and the data namespaces' clock (broker/nssweep.go)
	}

	// Gateway socket: element backends call other elements / xbin APIs here
	// with their instance tokens (plans/auth.md §3). Same handler, same auth.
	gwSock := filepath.Join(run.RunDir, "gateway.sock")
	_ = os.Remove(gwSock)
	gwLn, err := net.Listen("unix", gwSock)
	if err != nil {
		return fmt.Errorf("gateway socket: %w", err)
	}
	gwSrv := &http.Server{
		Handler: handler,
		// a delegate credential is honoured here alone (auth/delegate.go)
		ConnContext: func(ctx context.Context, _ net.Conn) context.Context { return auth.WithGateway(ctx) },
		// Reap idle keep-alive conns from backends' pooled clients (the
		// SDK's IdleConnTimeout is 90s — under this) without touching
		// long-lived streams (WS is hijacked; SSE is never idle).
		IdleTimeout:       120 * time.Second,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		if err := gwSrv.Serve(gwLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("gateway serve", "err", err)
		}
	}()

	// The LLM-only listener (D226): the connector's model routes for LLM
	// keys, for tile sandboxes created with net.llm (llmsessions.go).
	llmSrv, err := st.serveLLMOnly()
	if err != nil {
		return fmt.Errorf("llm listener: %w", err)
	}

	// The app tunnel (D204): its connections come from the iroh sidecar,
	// each a paired device's after its Noise handshake, and are served by
	// the SAME handler — never a second Handler() call (it would reset the
	// login throttle) — with every request marked as its device's.
	var tunSrv *http.Server
	if st.AppTunnel != nil {
		tunSrv = &http.Server{Handler: handler, ConnContext: apptunnel.ConnContext,
			IdleTimeout: 120 * time.Second, ReadHeaderTimeout: 30 * time.Second}
		go func() {
			if err := tunSrv.Serve(st.AppTunnel.Listener()); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				slog.Error("app tunnel serve", "err", err)
			}
		}()
	}

	// Boot reconcile: stand up stream listeners + forward doors for existing
	// bindings before traffic arrives.
	st.reconcileIngress()
	go st.lapseHeldCredentials(ctx) // held credentials take effect after 24 h (partitionops.go)

	// The builtin HTTP terminator (plans/ingress.md ING-3): a SECOND listener
	// — public, unauthenticated traffic never shares the console socket. It
	// serves only published tile routes (Host-routed, path-allowlisted); TLS
	// is bring-your-own-cert or none (a Tailscale/LB/reverse-proxy front, or
	// the Traefik tile for public ACME).
	var iSrv *http.Server
	if cfg.IngressListen != "" {
		ingressHandler := &ingressPkg.HTTPHandler{
			Source: broker.IngressSourceRuntime, Lookup: brk.IngressLookup,
			Forward: func(w http.ResponseWriter, r *http.Request, rt ingressPkg.Route) {
				px.ForwardIngress(w, r, rt, false)
			},
		}
		iln, err := net.Listen("tcp", cfg.IngressListen)
		if err != nil {
			return fmt.Errorf("ingress listener: %w", err)
		}
		if (cfg.IngressCert == "") != (cfg.IngressKey == "") {
			return fmt.Errorf("ingress TLS needs BOTH --ingress-cert and --ingress-key")
		}
		if cfg.IngressCert != "" {
			tc, err := ingressTLSConfig(cfg.IngressCert, cfg.IngressKey)
			if err != nil {
				return fmt.Errorf("ingress TLS: %w", err)
			}
			iln = tls.NewListener(iln, tc)
		}
		// Hairpin flows into the builtin terminator dial its local address.
		brk.IngressHTTPAddr = localDialAddr(cfg.IngressListen)
		iSrv = &http.Server{
			Handler:           ingressHandler,
			IdleTimeout:       120 * time.Second,
			ReadHeaderTimeout: 30 * time.Second,
		}
		go func() {
			if err := iSrv.Serve(iln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("ingress serve", "err", err)
			}
		}()
		slog.Info("ingress listener up", "addr", cfg.IngressListen, "tls", cfg.IngressCert != "")
	}

	ln := cfg.Listener
	if ln == nil {
		if ln, err = net.Listen("tcp", cfg.Listen); err != nil {
			return err
		}
	}

	// The printed URL should be the one a human can actually open: prefer
	// the configured public address over the raw listen socket.
	printURL := st.baseURL
	if st.externalURL != "" {
		printURL = st.externalURL
	}
	out := cfg.Stdout
	if out == nil {
		out = io.Writer(os.Stdout)
	}
	if cfg.NoAuth {
		slog.Warn("auth disabled")
		fmt.Fprintf(out, "\n  xbin (no auth): %s\n\n", printURL)
	} else {
		fmt.Fprintf(out, "\n  xbin login URL:\n  %s/login?token=%s\n\n", printURL, st.Auth.OwnerTokenValue())
	}

	httpSrv := &http.Server{
		Handler:           handler,
		IdleTimeout:       120 * time.Second, // reap idle browser/CLI keep-alives
		ReadHeaderTimeout: 30 * time.Second,
	}
	if cfg.IconsAhead {
		go st.Server.WarmTileIcons()
	}
	if cfg.Ready != nil {
		cfg.Ready(ln.Addr().String())
	}
	go func() {
		<-ctx.Done()
		slog.Info("shutting down")
		_ = httpSrv.Close()
	}()
	err = httpSrv.Serve(ln)
	if st.Term != nil {
		// first: open agent conversations become history, not losses (term/history.go) — before anything that
		// can take long (the watch loop finishing its batch), so a stop the service manager cuts short with a
		// SIGKILL has kept them; with no entry, a session that was cut off is one nothing can resume (D271)
		st.Term.FlushAgents()
	}
	if st.AgentTrace != nil {
		st.AgentTrace.Shutdown(5 * time.Second) // the last calls kept, the sessions' ends noted (D354)
	}
	st.stopImports()   // imported tiles' checks and fetches end, before anything an install uses stops (imports.go)
	st.stopAgentJobs() // the scheduler: no run starts once the sessions were flushed (agentjobs.go)
	st.stopHarness()   // the coding agents' installs end too: what one left is cleaned at the next boot (harness.go)
	if brk != nil {
		brk.StopNamespaceSweeps() // before the watch, whose last batch may be sweeping: it goes no further then
	}
	st.stopWatch() // then: a save's batch would otherwise rebuild what StopAll stops, or write after it
	// the holds' follow of the workspace setting ends with the watch (turnhold.go)
	st.turnHold.Close()
	if brk != nil {
		brk.StopTileWipes() // a wipe's step under way is cut at its next check; the next start goes on (D352)
	}

	run.GoVersions.Stop()   // the D166 check's lists end with xbind; a first pass resumes on the next boot
	run.StopActiveHistory() // before the backends stop: no point counts the shutdown
	run.StopAll()
	st.closeTileHistory() // after the backends' stop marks: what changed is written (D384)
	if st.TileSbx != nil {
		st.TileSbx.StopAll("xbind shut down") // synced, 15 s in all; its exit would end them unsynced
	}
	_ = gwSrv.Close()
	if iSrv != nil {
		_ = iSrv.Close()
	}
	if tunSrv != nil {
		_ = tunSrv.Close()
		st.AppTunnel.Close() // the sidecar stops, before the broker
	}
	if llmSrv != nil {
		_ = llmSrv.Close()
	}
	if st.LLM != nil {
		st.LLM.Close() // the usage counters not yet saved; every LLM key ends
	}
	if st.signinFlows != nil {
		st.signinFlows.Close() // guided sign-ins under way: their sandboxes end
	}
	if st.Term != nil {
		// the terminals, every one, hung up while xbind runs and their
		// homes are served: what a shell writes on its hangup (its history)
		// is kept — on an encrypted home, whose hold ignores the service
		// manager's stop signal for this (sandbox.runHold), and on any
		// other, before the unit's KillMode=mixed kills what is left at
		// xbind's exit (D274)
		st.Term.HangUpTerminals()
	}
	if st.homes != nil {
		// then every open encrypted home's hold ends — its key with it —
		// before xbind does (they would die with it; this says so when one
		// will not). After every listener is closed (the review's note (d): a
		// late request reopened a hold), and Close refuses any open from its
		// first step on, for good.
		if err := st.homes.Close(); err != nil {
			slog.Error("shutdown: an encrypted home's hold could not be ended", "err", err)
		}
	}
	brk.Close() // the KV database's file lock, the cron scheduler, the disk monitor, the resources' decrypted views
	// Open tiles keep their login binding across the restart (auth/framegens.go).
	st.Auth.FlushGens()
	if st.Push != nil {
		st.Push.Close()
	}
	if err := st.Inbox.Close(); err != nil {
		slog.Warn("shutdown: the notification inbox", "err", err)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// stopWatch ends what workspace changes drive, at shutdown: the watcher
// closes — a debounced batch still pending is dropped — and the watch loop
// finishes the batch it holds (rescan, provisioning, go.work…) and returns;
// then the drift counts that batch may have started for paused tiles end
// (deployments.StopWorkTrees). After it nothing of theirs writes into the
// workspace: a boot test's TempDir cleanup once found the workspace filling
// again as it emptied it.
func (st *State) stopWatch() {
	if st.watcher == nil {
		return
	}
	_ = st.watcher.Close()
	if st.watchDone != nil {
		<-st.watchDone
	}
	if st.Deployments != nil {
		st.Deployments.StopWorkTrees()
	}
}

// watchLoop reacts to each batch of workspace changes: the tile-level work
// (rescan, provisioning, pending grants, ingress, deps, go.work), then a
// reload and a rebuild per changed tile's live reload target (liveroute.go).
// dp is the deployments plane, which answers which deployment a save drives
// (LiveReload, Primary); a tile without a record drives main, as today (D119d),
// and a tile whose live reload is paused drives nothing (WorkTreeMoved).
// refreshViews re-renders open restricted terminals' go.work after the root
// one (term.RefreshViews). hold remembers, instead of driving, the batches of
// tiles a coding agent works on (D344, turnhold.go); nil: none.
func watchLoop(w *watch.Watcher, reg *registry.Registry, hub *events.Hub, run *runner.Runner, brk *broker.Broker, dp *deployments.Plane, hold *turnhold.Tracker, reconcileIngress, refreshViews func()) {
	for ev := range w.C {
		if err := reg.Rescan(); err != nil {
			slog.Warn("rescan", "err", err)
		}
		brk.Provision()
		brk.RefreshPending() // new `uses` requests → notify approvers (D33)
		reconcileIngress()   // manifest exposes / bindings may have changed on disk
		brk.RefreshLimitAsks()
		for _, p := range deps.Reconcile(reg) {
			slog.Debug("deps", "problem", p)
		}
		if err := deps.GoWork(reg, deps.SDKPath()); err != nil {
			slog.Warn("go.work", "err", err)
		}
		refreshViews()
		reload, restart := changedComponents(reg, ev.Paths)
		saved := tileSaved(reg, reload, ev) // each tile's own last change, never another tile's
		reg.NoteSavedAt(saved)              // the admin console's "last change" (D323)
		routeBatch(reload, restart, dp, hub, func(c *registry.Component, dep string) { run.ChangedSaved(c, dep, saved[c.Path]) }, heldBatch(hold, reg, ev.Paths, saved))
		notePaused(hold, dp, reload) // (turnhold_several.go)
		run.WakeAlwaysOn()           // a new tile, or the flag added
		brk.SweepMoved()             // the data of what came or went: last, so that no reload waits for it (never inside Provision: the plane's answers must exist)
		w.Handled()                  // what the watcher's Activity counts (the end-to-end tests' settle)
	}
}

// tileSaved is when each changed component's own files last changed in
// batch ev (watch.Event.LastOf its paths): what a save of it is judged by —
// whether a build or the hold's release already read it (runner.ChangedSaved,
// turnhold covered) and its "last change". Never the batch's Last: one
// debounce gathers every tile's saves, and another tile's save a moment
// after a release would make this tile's save, read by that release, look
// later — reloaded and rebuilt a second time.
func tileSaved(reg *registry.Registry, reload map[string]*registry.Component, ev watch.Event) map[string]time.Time {
	paths := make(map[string][]string, len(reload))
	for _, p := range ev.Paths {
		if c, _, ok := reg.Resolve(p); ok && reload[c.Path] != nil {
			paths[c.Path] = append(paths[c.Path], p)
		}
	}
	out := make(map[string]time.Time, len(paths))
	for tile, ps := range paths {
		out[tile] = ev.LastOf(ps...)
	}
	return out
}

// changedComponents maps one batch of changed workspace paths to the
// components they belong to. Every one reloads (web frames and native
// runtimes alike); restart marks the ones whose backend must be rebuilt —
// all but those whose only change is their native UI entry, which no
// backend reads (registry.Component.NativeOnlyChange). A save changes the
// work tree, so it is judged by the work tree's manifest (its view), even
// while the registry's component describes a pinned primary; without a
// pinned primary the view is the component itself.
func changedComponents(reg *registry.Registry, paths []string) (reload map[string]*registry.Component, restart map[string]bool) {
	reload, restart = map[string]*registry.Component{}, map[string]bool{}
	for _, p := range paths {
		c, rest, ok := reg.Resolve(p)
		if !ok || c.Sealed {
			// a sealed component has no work tree: a file saved in a
			// workspace directory that happens to sit at its path (xbin/…,
			// never scanned) reloads and rebuilds nothing
			continue
		}
		reload[c.Path] = c
		if wt, err := reg.View(c, registry.ViewCode{}); err != nil || !wt.NativeOnlyChange(rest) {
			restart[c.Path] = true
		}
	}
	return reload, restart
}

// reapZombies handles PID-1 duty: adopt and reap orphaned grandchildren.
// Our own exec.Cmd Waits race benignly (they get ECHILD and treat it as exit).
func reapZombies() {
	c := make(chan os.Signal, 16)
	signal.Notify(c, syscall.SIGCHLD)
	for range c {
		for {
			var ws syscall.WaitStatus
			pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
			if pid <= 0 || err != nil {
				break
			}
		}
	}
}

// ingressTLSConfig serves the BYO cert pair, re-loading it when the cert
// file changes on disk (a cert renewed in place picks up on the next
// handshake — no restart).
func ingressTLSConfig(certFile, keyFile string) (*tls.Config, error) {
	var mu sync.Mutex
	var cached *tls.Certificate
	var mtime time.Time
	load := func() (*tls.Certificate, error) {
		fi, err := os.Stat(certFile)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if cached != nil && fi.ModTime().Equal(mtime) {
			return cached, nil
		}
		c, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			if cached != nil {
				slog.Warn("ingress TLS reload failed; keeping previous cert", "err", err)
				return cached, nil
			}
			return nil, err
		}
		cached, mtime = &c, fi.ModTime()
		return cached, nil
	}
	if _, err := load(); err != nil { // validate at startup
		return nil, err
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return load() },
	}, nil
}

// localDialAddr maps a listen address to the address local (hairpin) flows
// dial: wildcard hosts become loopback.
func localDialAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return ""
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}
