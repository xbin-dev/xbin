// agent backend — a durable, debuggable agentic loop persisted in
// in-component sqlite and driven against the llm-gw component, with tools,
// subagents, MCP, compaction and self-scheduling. This is a TEMPLATE:
// instantiate it and build it up. See API.md.
//
// Layout: engine.go/actor.go move runs (no tickers — events and one-shot
// timers only), inbox.go takes their inputs, links.go/subagent_tools.go are
// delegation, stream.go is the tile's live view, llm*.go talk to models,
// tools.go and friends are what the model can do.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// Agent holds what tools need (the store, the REPL, the blob store) and the
// engine that drives runs.
type Agent struct {
	db  *DB
	eng *Engine

	// repl holds the live goja VMs, one per run — a pure cache rebuilt from
	// its replay log on next use (repl.go).
	repl *replRegistry
	// toolSem bounds tool goroutines across ALL runs, not just one batch.
	toolSem chan struct{}
	// blobs holds the bytes of binary session files; blobCache keeps recent
	// ones, since every step re-assembles the context.
	blobs     blobStore
	blobCache *blobCache
	// noGateway is set in tests: no cron, bus or hold calls.
	noGateway bool
	// readsLists: a test's agent (noGateway) that still reads its providers'
	// model lists (listsModels). Set when the agent is made, never after:
	// its engine's goroutines read the agent's fields.
	readsLists bool
	// acl caches who may see which conversation (acl.go).
	acl aclCache
	// needs pushes "Needs you" to people's phones (needs_push.go); nil: off.
	needs *needsPusher
	// wakeKeep: a person's partition's way back, kept while it idles
	// (resume_keep.go).
	wakeKeep wakeKeeper
	// card tells the app when the tile's card may show something else
	// (card.go); nil: never (tests, a workspace agent, tile mode).
	card *cardSignal
}

var agent *Agent

// listsModels: ag's engine reads its providers' model lists (a budget's
// window, a model's effort) — through the gateway; a tile's coding agent
// through its connector (tile_llm.go); a test's agent when made to.
func (ag *Agent) listsModels() bool {
	return ag != nil && (!ag.noGateway || ag.readsLists || tileMode())
}

func main() {
	// legacy, global or one person's partition (mode.go); an unknown kind of
	// partition serves no one rather than everyone from one instance
	if err := detectMode(); err != nil {
		log.Printf("xbin: %s: %v — refusing to serve (/docs/partitions.md)", xbin.Self(), err)
		os.Exit(3)
	}
	// a normal instance, or a person's workspace agent (ws_mode.go)
	if err := detectWsMode(); err != nil {
		log.Printf("xbin: %s: %v — refusing to serve (/docs/workspace-agent.md)", xbin.Self(), err)
		os.Exit(3)
	}
	// an analysis's hidden session: the analyst alone, on stdio (tile_analyst.go, D356)
	if analystMode() {
		os.Exit(analystMain())
	}
	// a tile's coding agent serves no HTTP at all: it speaks ACP on its own
	// stdio and ends with its session (tile_mode.go)
	if tileMode() {
		os.Exit(tileMain())
	}
	// an ended tile session's trace, read-only, on stdio (tile_trace.go)
	if traceModeOn.Load() {
		os.Exit(traceMain())
	}
	// Listen first, initialize second. xbind health-checks by socket-connect
	// within 5s, and a cold start (idle-reaped process, cold page cache) can
	// spend longer than that in openDB's schema and migration work — which
	// failed the start ("timeout dialing backend socket") even though the
	// process came up fine a moment later. Requests arriving before boot
	// finishes wait on the gate instead. Routes register first: they read
	// only the mode (detectMode, above), never the db.
	mux := http.NewServeMux()
	routes(mux)
	adapterRoutes(mux) // chat adapters: the channel role (channels.go)

	ready := make(chan struct{})
	var eng *Engine
	go func() {
		t0 := time.Now()
		eng = boot()
		log.Printf("boot finished in %s", time.Since(t0).Round(time.Millisecond))
		close(ready)
	}()

	// SIGTERM (a save's blue/green swap, a stop, an idle reap): stop driving
	// at once so the successor — already booted and waiting on the engine
	// lock — takes over the moment this process exits. Mid-boot there is no
	// engine yet; Serve returns and the process exits without one.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
	go func() {
		<-sig
		<-ready
		eng.BeginShutdown()
		stopHosting(0)
	}()

	// a person's workspace agent calling in: the routes in agentMay, whatever
	// guards a route (wsagent.go); this process as a workspace agent: the
	// routes in wsMay and no other (ws_mode.go). Around it all, JSON answers
	// go out compressed to a client that asks (gz.go)
	xbin.Serve(gzipped(agentRuled(mux, gateReady(ready, wsGate(mux, mux)))))
	// Serve has returned: what it was answering is over (before the SDK of
	// 2026-12-28 it was cut off), so the successor, which takes the engine's
	// lock when this process ends, finds all of it in the db. The engine gets a
	// bounded moment to unwind and hand over.
	select {
	case <-ready:
		eng.Shutdown(2 * time.Second)
		stopHosting(2 * time.Second)
	default: // stopped mid-boot: nothing is driving yet
	}
}

// gateReady holds each request until boot has finished (handlers read the
// agent global, which boot assigns); a caller that gives up first gets a 503.
func gateReady(ready <-chan struct{}, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-ready:
			h.ServeHTTP(w, r)
		case <-r.Context().Done():
			xbin.WriteError(w, http.StatusServiceUnavailable, "starting up")
		}
	})
}

// boot opens the db and starts the engine and the background work. Fatal on
// failure: a backend without its db is useless, and exiting surfaces it in
// bx status.
func boot() *Engine {
	dbPath := xbin.Resource("db")
	if dbPath == "" {
		log.Fatal("no db resource (grant res:<self>/db writer) — see scope.json")
	}
	db, err := openDB(dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	agent = &Agent{db: db, repl: newReplRegistry(), toolSem: make(chan struct{}, maxToolsGlobal),
		blobs: gatewayBlobs{}, blobCache: newBlobCache(48 << 20), needs: newNeedsPusher(xbin.NotifyUserWith)}
	// notify_user's answer, what is done and seen, what xbind keeps of a person's notifications (D347, D438; notify.go, notify_wire.go)
	agent.needs.sendResult, agent.needs.resolve, agent.needs.probe, agent.needs.log = xbin.NotifyUserResult, xbin.ResolveNotification, probeInbox, db
	// partition_start.go (nothing when unpartitioned); a person's partition
	// reads the config global keeps (conf.go), so it writes no default
	startMode(db)
	if !userMode() && db.getSetting("config") == "" {
		b, _ := json.Marshal(defaultConfig())
		_ = db.putSetting("config", string(b))
	}
	loadClasses(db)
	if !wsMode() && !tileMode() { // the sealed workspace agent is no tile on a screen; tile mode serves no card
		agent.card = newCardSignal(xbin.TileChanged)
	}
	eng := newEngine(db, agent, newGatewayLLM(), dbPath+".engine")
	eng.hub.card = agent.card.event
	eng.hold.open = openSelfHold
	eng.Start()
	go agent.notifyBoot(context.Background()) // what ended, or began to wait, around the stop (notify_ends.go)
	if wsMode() {                             // a workspace agent has none of the below: what it started is caught up with instead (ws_notify.go)
		go wsBoot()
		return eng
	}
	go agent.reRegisterSchedules()
	go agent.sweepFileTrash() // deleted files nobody took back (files_trash.go)
	go agent.reRegisterTriggers()
	go agent.pullMailAtStart() // mail that waited (mailbox.go; nothing unpartitioned)
	go agent.startPartitionMail()
	go startHosting() // a host's engine over team (hosted_engine.go; nothing unless this partition hosts)

	return eng
}
