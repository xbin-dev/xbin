package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// errNeverListened is a backend that was still running at the health
// deadline but had never opened its socket: it hadn't called Serve. The
// text keeps today's "timeout dialing backend socket" first, as logs and
// people grep for it.
var errNeverListened = errors.New("timeout dialing backend socket: the backend is running but never started listening")

// errNeverAccepted is a backend whose socket exists but never accepted a
// connection by the health deadline.
var errNeverAccepted = errors.New("timeout dialing backend socket: the backend listens but never accepted a connection")

// xbindCallGrace is the most time a starting generation's calls to xbind's
// own API add to its health deadline (docs/sdk.md → Startup); a var for the
// tests.
var xbindCallGrace = 60 * time.Second

// errForeignSocket is a backend whose socket's name, at the health
// deadline, held something xbind never connects to: a link, a non-socket,
// or a socket another process listens on (backendsock.go). The text keeps
// "timeout dialing backend socket" first, as the others do.
var errForeignSocket = errors.New("timeout dialing backend socket: its name holds no socket of this generation's")

// waitHealthy dials the backend's socket (s: never through a link, never a
// non-socket, never another process's listener) until it answers, the process exits
// (exited closes: a VM that dies at boot fails at once, not after the whole
// health timeout) or the timeout passes. Time the generation spends waiting
// on xbind's answer to a call of its own (waiting reports one in flight;
// nil: never) doesn't count, up to xbindCallGrace more: a backend that
// registers its cron jobs or reads its config before Serve isn't failed
// because xbind was slow to answer it.
func waitHealthy(s backendSock, exited <-chan struct{}, timeout time.Duration, waiting func() bool) error {
	then := time.Now()
	deadline := then.Add(timeout)
	limit := deadline.Add(xbindCallGrace)
	was := false // a call was in flight at the last look: the time since is xbind's
	var last error
	// a backend listens a few ms after its process starts: looked at often
	// at first (a flat 50 ms was half of a warm start), then every 50 ms
	pause := 2 * time.Millisecond
	for ; ; pause = min(pause*3/2, 50*time.Millisecond) {
		now := time.Now()
		busy := waiting != nil && waiting()
		if busy || was {
			if deadline = deadline.Add(now.Sub(then)); deadline.After(limit) {
				deadline = limit
			}
		}
		then, was = now, busy
		if !now.Before(deadline) {
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		conn, err := s.dial(ctx)
		cancel()
		if err == nil {
			conn.Close()
			return nil
		}
		last = err
		select {
		case <-exited:
			return errExited
		case <-time.After(pause):
		}
	}
	switch {
	case errors.Is(last, fsutil.ErrEscapes), errors.Is(last, fsutil.ErrNotSocket), errors.Is(last, errNotThisGeneration):
		return fmt.Errorf("%w: %v", errForeignSocket, last)
	case errors.Is(last, os.ErrNotExist):
		return errNeverListened
	case last == nil: // no dial was made: what is there now
		if _, err := os.Lstat(filepath.Join(s.root, s.rel)); errors.Is(err, os.ErrNotExist) {
			return errNeverListened
		}
	}
	return errNeverAccepted
}

// waitingOnXbind reports whether inst has a call to xbind's own API in
// flight; nil without auth (no instance tokens).
func (r *Runner) waitingOnXbind(inst *instance) func() bool {
	if r.Auth == nil {
		return nil
	}
	return func() bool { return len(r.Auth.InstanceCalls(inst.token)) > 0 }
}

// unhealthy is the error of generation inst of view v that didn't become
// healthy: for one that runs but never listened, what it was doing — the
// calls to xbind it is still waiting on, whether it printed anything — and
// where the startup rules are, also written into its log so `bx logs` says
// it after the start marker. Called before the generation is stopped, while
// its calls are still in flight. Never the log's content: the error reaches
// every build-error subscriber, and output can carry secrets.
func (r *Runner) unhealthy(v *registry.Component, inst *instance, err error) error {
	if isNotHad(err) { // volumes.go: it is healthy
		stoppedLine(inst, err)
		return err
	}
	var big *tooBigError
	if errors.As(err, &big) {
		stoppedLine(inst, err)
		r.tellTooBig(v, inst, big)
	}
	if !errors.Is(err, errNeverListened) {
		return fmt.Errorf("backend did not become healthy: %w", err)
	}
	what := "it may be blocked in startup"
	var calls []string
	if r.Auth != nil {
		for _, c := range r.Auth.InstanceCalls(inst.token) {
			calls = append(calls, fmt.Sprintf("%s (for %s)", c.Route, time.Since(c.Since).Round(100*time.Millisecond)))
		}
	}
	switch {
	case len(calls) > 0:
		what = "it is waiting on xbind: " + strings.Join(calls, ", ")
	case inst.out.path != "" && logSize(inst.out.path) <= inst.out.at:
		what += ", and has printed nothing since it started"
	case inst.out.path != "":
		logs := "bx logs " + v.Path
		if dep := r.viewDeployment(v); dep != util.MainDeployment {
			logs += " --deployment " + dep
		}
		what += " (its last output is in its log: " + logs + ")"
	}
	err = fmt.Errorf("%w within %s (it has not called Serve): %s; if it calls xbind or another service before Serve, see /docs/sdk.md#startup",
		err, time.Since(inst.started).Round(100*time.Millisecond), what)
	stoppedLine(inst, err)
	return fmt.Errorf("backend did not become healthy: %w", err)
}

// stoppedLine writes into inst's log why xbind stops it.
func stoppedLine(inst *instance, err error) {
	if inst.out.path == "" {
		return
	}
	if f, ferr := os.OpenFile(inst.out.path, os.O_APPEND|os.O_WRONLY, 0o644); ferr == nil {
		fmt.Fprintf(f, "--- gen %d stopped: %v ---\n", inst.gen, err)
		f.Close()
	}
}

// logRef is a generation's log: its path, and its size once xbind wrote the
// start marker (and the network verdict), before the process started.
type logRef struct {
	path string
	at   int64
}

// logSize is the size of the log at path; -1 when it can't be read.
func logSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return fi.Size()
}
