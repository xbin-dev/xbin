package boot

// harness.go — the coding agents' managed versions (D339, internal/harness):
// the store under XBIN_HARNESS_DIR (deploy/install.sh: $PREFIX/harnesses,
// beside the base image), else <workspace>/.xbin/harness. Built before the
// tile-sandbox runtime and the terminals' first session, so every launch
// gets its bind; its routes, event and alert are wired with the server.
// Without isolation it reports itself unavailable and changes nothing.

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/server"
)

// stepHarnesses builds the store and starts it: what a stop left is
// cleaned, a release the new base caught up with retires, and the daily
// check runs while the workspace's auto-update is on.
func (st *State) stepHarnesses() error {
	dir := st.Cfg.HarnessDir
	if dir == "" {
		dir = filepath.Join(st.WS, ".xbin", "harness")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	bx := ""
	if st.bxDir != "" {
		bx = filepath.Join(st.bxDir, "bx") // the release check's probe, as the agent host
	}
	ix, ixErr := harness.IndexFromEnv()
	brk := st.Broker
	st.harness = harness.New(harness.Config{
		Dir: dir, Rootfs: st.rootfs, Bx: bx, Isolated: st.Cfg.Isolate,
		Index: ix, IndexErr: ixErr, Xbind: st.Cfg.Version, // xbin Agent's version (D342)
		AutoUpdate: st.settings.HarnessAutoUpdate,
		// "shown workspace-wide" is the workspace's bound on harnesses (GET/PUT /agents/policy)
		Shown: func(id string) bool {
			if brk == nil || brk.Users == nil {
				return true
			}
			ids, listed := brk.Users.WorkspaceAgents().Harnesses.List()
			return !listed || slices.Contains(ids, id)
		},
	})
	if st.Run != nil && st.Run.Cgroup != nil && st.Run.Cgroup.Enabled() {
		st.harness.SetCgroup(st.Run.Cgroup) // each install in a capped leaf of xbind's delegated cgroup
	}
	if st.harness.Available() && st.Term != nil {
		st.Term.Harness = st.harness.Mount
	}
	if st.Term != nil {
		st.Term.XbinProgram = st.xbinProgram() // xbin Agent's program (D342, xbinagent.go)
		st.Term.XbinWorkflows = st.agentPrefs().WorkflowsAllowed
		st.Term.XbinWorkflowTokens = func(user string) (warn, most int) {
			t := st.agentPrefs().WorkflowTokensOf(user)
			return t.Warn, t.Max
		}
	}
	st.harness.Start()
	return nil
}

// setupHarness wires the store into the server: its routes' service, the
// `harnesses` event, the admins' alert (after the D166 alert, which sets
// the first source), the shell's dismissal, and a kick of its loop when the
// workspace's settings change (auto-update switched on checks at once).
func (st *State) setupHarness(srv *server.Server) {
	svc, brk := st.harness, st.Broker
	srv.Harnesses = svc
	srv.AdminShell = brk.AdminShell
	svc.SetChanged(srv.HarnessesChanged)
	chain := func(prev func() []broker.Alert) func() []broker.Alert {
		return func() []broker.Alert {
			var out []broker.Alert
			if prev != nil {
				out = prev()
			}
			for _, a := range svc.Alerts() {
				out = append(out, broker.Alert{Level: a.Level, Kind: a.Kind, Message: a.Message, Dismiss: a.Dismiss})
			}
			return out
		}
	}
	brk.AdminAlerts, brk.AdminShellAlerts = chain(brk.AdminAlerts), chain(brk.AdminShellAlerts)
	if !svc.Available() || st.Hub == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.stopHarnessKick = cancel
	go func() {
		wait := time.Second
		for ctx.Err() == nil {
			ch, unsub := st.Hub.Subscribe(func(e events.Event) bool { return e.Type == "workspace-settings" })
			stop := context.AfterFunc(ctx, unsub)
			got := 0
			for range ch {
				svc.Kick()
				got++
			}
			stop()
			unsub()
			// the hub dropped this subscriber (it fell behind) or closed it:
			// subscribe again, after a pause that grows while subscribing
			// gets nothing (a channel closed at once can't make it spin)
			if got > 0 {
				wait = time.Second
			} else if wait < time.Minute {
				wait *= 2
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
		}
	}()
}

// stopHarness ends the store's loop and installs, at shutdown.
func (st *State) stopHarness() {
	if st.stopHarnessKick != nil {
		st.stopHarnessKick()
	}
	st.harness.Close()
}
