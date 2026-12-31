//go:build linux

package sidecar

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/apptunnel/sidecar/fakeiroh"
	"github.com/xbin-dev/xbin/internal/apptunnel/wire"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// TestMain doubles as the sidecar: the supervisor runs this test binary
// as `xbin-iroh serve --fd N` (Options.Binary), which becomes fakeiroh —
// the real control protocol and stream handoff over loopback TCP. And, for
// the confined (integration) runs, as the sandbox's init.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "xbin-iroh" && len(os.Args) > 1 && os.Args[1] == "serve" {
		os.Exit(fakeiroh.Serve(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 2 && os.Args[1] == sandbox.InitArg {
		sandbox.RunInit(os.Args[2])
	}
	os.Exit(m.Run())
}

func testKey(b byte) ed25519.PrivateKey {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = b
	}
	return ed25519.NewKeyFromSeed(seed)
}

func endpointOf(k ed25519.PrivateKey) string {
	return hex.EncodeToString(k.Public().(ed25519.PublicKey))
}

// fakeSupervisor runs this test binary as the sidecar, unconfined.
func fakeSupervisor(t *testing.T, env ...string) *Supervisor {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{RunDir: t.TempDir(), Workspace: t.TempDir(), Binary: self,
		noSandbox: true, minBackoff: 20 * time.Millisecond, extraEnv: env})
	t.Cleanup(s.Stop)
	return s
}

// A device allowed as the sidecar comes up stays allowed: the re-send on
// ready reads the list as it sends. Read at ready and sent late, it landed
// after the newer SetAllow (already acknowledged) and undid it — the
// device was refused (TestConfinedRealSidecar in CI, 2026-11-01). Here the
// re-send is held back until SetAllow is through.
func TestSupervisorReadyResendKeepsANewerAllow(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	allowed, resent := make(chan struct{}), make(chan struct{})
	s := New(Options{RunDir: t.TempDir(), Workspace: t.TempDir(), Binary: self, noSandbox: true,
		minBackoff: 20 * time.Millisecond,
		readyResend: func(send func()) {
			select {
			case <-allowed:
			case <-time.After(15 * time.Second):
			}
			send()
			close(resent)
		}})
	t.Cleanup(s.Stop)
	dev := testKey(2)
	ctx := context.Background()
	if err := s.Start(ctx, Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, s, StateRunning)
	if err := s.SetAllow(ctx, []string{endpointOf(dev)}); err != nil {
		t.Fatal(err)
	}
	close(allowed)
	<-resent
	// the sidecar takes commands in order: the selftest's answer comes after
	// it applied the re-send
	if _, err := s.SelfTest(ctx); err != nil {
		t.Fatal(err)
	}
	c, _, err := fakeiroh.Dial(st.Ticket, wire.ALPNTunnelName, endpointOf(dev))
	if err != nil {
		t.Fatalf("the device allowed as the sidecar came up was refused after the re-send: %v", err)
	}
	c.Close()
	got := nextStream(t, s)
	got.Conn.Close()
}

// Each connection's key exchange is in the status; the log names a device
// without the post-quantum one once a day, however often its app connects.
func TestSupervisorNamesAnOldAppOnceADay(t *testing.T) {
	var log bytes.Buffer
	s := New(Options{Log: slog.New(slog.NewTextHandler(&log, nil))})
	old, old2, now := endpointOf(testKey(1)), endpointOf(testKey(2)), endpointOf(testKey(3))
	n := uint64(0)
	connect := func(endpoint, alpn, kx string) {
		n++
		s.onEvent(&proc{}, wire.Event{T: "conn", Endpoint: endpoint, Conn: n, Open: true, ALPN: alpn, KeyExchange: kx}, "n0")
		if c := s.st.Conns[len(s.st.Conns)-1]; c.Endpoint != endpoint || c.KeyExchange != kx {
			t.Fatalf("the connection in the status: %+v", c)
		}
	}
	named := func(endpoint string) int { return strings.Count(log.String(), endpoint) }
	for range 50 {
		connect(old, wire.ALPNTunnelName, "X25519")
		connect(now, wire.ALPNTunnelName, wire.PostQuantum)
	}
	connect(old2, wire.ALPNPairName, "X25519") // anybody, while a pairing is open
	connect(now, wire.ALPNTunnelName, "")      // a sidecar that doesn't say
	if named(old) != 1 || named(old2) != 0 || named(now) != 0 {
		t.Fatalf("one line about the old app wanted:\n%s", &log)
	}
	s.oldApps[old] = time.Now().Add(-25 * time.Hour)
	connect(old, wire.ALPNTunnelName, "X25519")
	connect(old2, wire.ALPNTunnelName, "X25519")
	if named(old) != 2 || named(old2) != 1 {
		t.Fatalf("the next day, and another device:\n%s", &log)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitState(t *testing.T, s *Supervisor, want State) Status {
	t.Helper()
	var st Status
	waitFor(t, "state "+string(want), func() bool { st = s.Status(); return st.State == want })
	return st
}

func nextStream(t *testing.T, s *Supervisor) Stream {
	t.Helper()
	select {
	case st, ok := <-s.Streams():
		if !ok {
			t.Fatal("Streams closed")
		}
		return st
	case <-time.After(10 * time.Second):
		t.Fatal("no stream")
	}
	return Stream{}
}

func TestSupervisorServesStreams(t *testing.T) {
	s := fakeSupervisor(t)
	server, dev, stranger := testKey(1), testKey(2), testKey(3)
	ctx := context.Background()
	if err := s.Start(ctx, Config{Key: server, Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, s, StateRunning)
	if st.EndpointID != endpointOf(server) || !strings.HasPrefix(st.Ticket, fakeiroh.TicketPrefix) {
		t.Fatalf("status %+v: want the key's EndpointId and a ticket", st)
	}
	if st.Exec != "path" || st.Confined {
		t.Errorf("exec %q confined %v: want path, unconfined (the test seam)", st.Exec, st.Confined)
	}

	// not yet allowed
	if c, _, err := fakeiroh.Dial(st.Ticket, wire.ALPNTunnelName, endpointOf(dev)); err == nil {
		c.Close()
		t.Fatal("a device not on the allowlist got through")
	}
	if err := s.SetAllow(ctx, []string{endpointOf(dev)}); err != nil {
		t.Fatal(err)
	}
	c, serial, err := fakeiroh.Dial(st.Ticket, wire.ALPNTunnelName, endpointOf(dev))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got := nextStream(t, s)
	defer got.Conn.Close()
	if got.Header.ALPN != wire.ALPNTunnel || got.Header.EndpointHex() != endpointOf(dev) || got.Header.Conn != serial {
		t.Fatalf("header %+v (serial %d)", got.Header, serial)
	}
	_ = got.Conn.SetDeadline(time.Now().Add(5 * time.Second))
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(got.Conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("xbind read %q %v", buf, err)
	}
	if _, err := io.WriteString(got.Conn, "pong"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "pong" {
		t.Fatalf("device read %q %v", buf, err)
	}
	waitFor(t, "the conn in Status", func() bool { return len(s.Status().Conns) == 1 })

	// pairing: closed, then open
	if c2, _, err := fakeiroh.Dial(st.Ticket, wire.ALPNPairName, endpointOf(stranger)); err == nil {
		c2.Close()
		t.Fatal("pair/1 got through while pairing is closed")
	}
	// once Sync returns the sidecar admits pair/1: one dial, at once, no
	// polling (a pasted link dials the moment the mint answers)
	s.SetPairing(true)
	if err := s.Sync(ctx); err != nil {
		t.Fatalf("Sync after opening pairing: %v", err)
	}
	c2, _, err := fakeiroh.Dial(st.Ticket, wire.ALPNPairName, endpointOf(stranger))
	if err != nil {
		t.Fatalf("pair/1 refused right after Sync: %v", err)
	}
	p := nextStream(t, s)
	p.Conn.Close()
	c2.Close()
	if p.Header.ALPN != wire.ALPNPair {
		t.Fatalf("the pair stream arrived as alpn %d", p.Header.ALPN)
	}

	// Drop closes the device's connection
	s.Drop(endpointOf(dev))
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(buf); err == nil {
		t.Fatal("the dropped device's connection is still open")
	}

	ev, err := s.SelfTest(ctx)
	if err != nil || ev.T != "selftest" || !ev.Reachable {
		t.Fatalf("selftest %+v %v", ev, err)
	}

	s.Stop()
	if _, ok := <-s.Streams(); ok {
		t.Fatal("Streams not closed after Stop")
	}
	if st := s.Status(); st.State != StateDisabled {
		t.Fatalf("after Stop: %s", st.State)
	}
}

// SetAllow returns only once the sidecar acknowledged the list (a device
// told "enrolled" connects at once), and gives up with ctx.
func TestSupervisorSetAllowWaitsForAck(t *testing.T) {
	s := fakeSupervisor(t, "FAKEIROH_ACK_DELAY=300ms")
	if err := s.Start(context.Background(), Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, StateRunning)
	t0 := time.Now()
	if err := s.SetAllow(context.Background(), []string{endpointOf(testKey(2))}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d < 250*time.Millisecond {
		t.Fatalf("SetAllow returned after %v, before the ack", d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := s.SetAllow(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("SetAllow with a short ctx: %v", err)
	}
}

// Opening pairing is acknowledged too: Sync waits for the sidecar, and a
// phone that dials the moment the mint answers is admitted — on a sidecar
// slow to read its commands as much as on a quick one.
func TestSupervisorSyncWaitsForPairing(t *testing.T) {
	s := fakeSupervisor(t, "FAKEIROH_ACK_DELAY=300ms")
	if err := s.Start(context.Background(), Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, StateRunning)
	if err := s.Sync(context.Background()); err != nil { // the init's state
		t.Fatal(err)
	}
	t0 := time.Now()
	s.SetPairing(true) // returns at once: callers hold their locks
	if d := time.Since(t0); d > 100*time.Millisecond {
		t.Fatalf("SetPairing blocked for %v", d)
	}
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d < 250*time.Millisecond {
		t.Fatalf("Sync returned after %v, before the pairing ack", d)
	}
	c, _, err := fakeiroh.Dial(s.Status().Ticket, wire.ALPNPairName, endpointOf(testKey(3)))
	if err != nil {
		t.Fatalf("pair/1 refused right after Sync: %v", err)
	}
	c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s.SetPairing(false)
	if err := s.Sync(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Sync with a short ctx: %v", err)
	}
}

// A sidecar that keeps dying is restarted with a growing delay, and its
// status says so meanwhile.
func TestSupervisorRestarts(t *testing.T) {
	s := fakeSupervisor(t, "FAKEIROH_EXIT=after-ready")
	if err := s.Start(context.Background(), Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "three restarts", func() bool { return s.Status().Restarts >= 3 })
	st := s.Status()
	if st.State != StateFailed && st.State != StateStarting && st.State != StateRunning {
		t.Fatalf("state %s", st.State)
	}
	waitFor(t, "a failed state with why", func() bool {
		st := s.Status()
		return st.State == StateFailed && strings.Contains(st.Error, "exited")
	})
}

func TestNextBackoff(t *testing.T) {
	d := time.Second
	var seq []time.Duration
	for range 8 {
		seq = append(seq, d)
		d = nextBackoff(d)
	}
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60}
	for i := range want {
		if seq[i] != want[i]*time.Second {
			t.Fatalf("backoff %v, want 1 s doubling to 60 s", seq)
		}
	}
}

// SetOnState hears every state change — starting, running, and disabled
// when ctx ends — so the app tunnel's console updates without asking.
func TestSupervisorOnState(t *testing.T) {
	s := fakeSupervisor(t)
	var mu sync.Mutex
	seen := map[State]bool{}
	s.SetOnState(func(st State) { mu.Lock(); seen[st] = true; mu.Unlock() })
	saw := func(want ...State) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			for _, w := range want {
				if !seen[w] {
					return false
				}
			}
			return true
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := s.Start(ctx, Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "starting and running heard", saw(StateStarting, StateRunning))
	cancel()
	waitFor(t, "disabled heard once ctx ended", saw(StateDisabled))
}

// A second Start restarts the process with the new config.
func TestSupervisorSecondStartRestarts(t *testing.T) { secondStartRestarts(t) }

// The same when the new process comes up where the old one was. A fake
// ticket is its listener's address, and the kernel may hand the port just
// freed to the next listener: both were on :39231 in `make integration`
// on 2026-11-27, and the test, which told the new process by a ticket that
// differs, timed out. Here both are made to listen on one port.
func TestSupervisorSecondStartRestartsOnTheSamePort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	secondStartRestarts(t, "FAKEIROH_LISTEN="+addr)
}

func secondStartRestarts(t *testing.T, env ...string) {
	s := fakeSupervisor(t, env...)
	ctx := context.Background()
	if err := s.Start(ctx, Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, StateRunning)
	if err := s.Start(ctx, Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}, Allow: []string{endpointOf(testKey(2))}}); err != nil {
		t.Fatal(err)
	}
	// running after the one restart is the new process's ready: the count
	// goes up as the state turns to starting, under one lock
	var st Status
	waitFor(t, "a new process", func() bool {
		st = s.Status()
		return st.State == StateRunning && st.Restarts == 1
	})
	c, _, err := fakeiroh.Dial(st.Ticket, wire.ALPNTunnelName, endpointOf(testKey(2)))
	if err != nil {
		t.Fatalf("the new config's device: %v", err)
	}
	c.Close()
}

// ctx ending stops the process; Start can run it again.
func TestSupervisorStartCtx(t *testing.T) {
	s := fakeSupervisor(t)
	ctx, cancel := context.WithCancel(context.Background())
	if err := s.Start(ctx, Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, StateRunning)
	cancel()
	waitState(t, s, StateDisabled)
	if err := s.Start(context.Background(), Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, StateRunning)
}

// With isolation on and no sandbox, the sidecar never runs (D78).
func TestSupervisorIsolatedWithoutSandbox(t *testing.T) {
	self, _ := os.Executable()
	s := New(Options{Binary: self, Isolated: true, noSandbox: true, minBackoff: time.Hour})
	defer s.Stop()
	if err := s.Start(context.Background(), Config{Key: testKey(1), Relay: wire.Relay{Mode: "disabled"}}); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, s, StateFailed)
	if !strings.Contains(st.Error, "isolation is on") || st.EndpointID != "" {
		t.Fatalf("status %+v", st)
	}
}

func TestSupervisorRefusesBadConfig(t *testing.T) {
	s := fakeSupervisor(t)
	for _, cfg := range []Config{
		{Relay: wire.Relay{Mode: "disabled"}},
		{Key: testKey(1), Relay: wire.Relay{Mode: "custom"}},
		{Key: testKey(1), Relay: wire.Relay{Mode: "carrier-pigeon"}},
	} {
		if err := s.Start(context.Background(), cfg); err == nil {
			t.Errorf("Start(%+v) accepted", cfg.Relay)
		}
	}
	if st := s.Status(); st.State != StateDisabled {
		t.Fatalf("state %s after refused starts", st.State)
	}
}

func TestSupervisorUnavailable(t *testing.T) {
	t.Setenv("XBIN_IROH", "")
	if len(embedded) > 0 {
		t.Skip("built with the sidecar embedded")
	}
	s := New(Options{})
	defer s.Stop()
	if st := s.Status(); st.State != StateUnavailable {
		t.Fatalf("state %s", st.State)
	}
	if err := s.Start(context.Background(), Config{Key: testKey(1), Relay: wire.Relay{Mode: "n0"}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Start: %v", err)
	}
}

// A stream whose header is wrong is closed, never handed on.
func TestHandoffChecksTheHeader(t *testing.T) {
	s := New(Options{})
	defer s.Stop()
	a, b := net.Pipe()
	s.wg.Add(1)
	go s.handoff(a)
	go func() { _, _ = b.Write(make([]byte, wire.HeaderLen)) }() // no magic
	_ = b.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := b.Read(make([]byte, 1)); err == nil {
		t.Fatal("a bad header was not closed")
	}
	a, b = net.Pipe()
	s.wg.Add(1)
	go s.handoff(a)
	h := wire.Header{ALPN: wire.ALPNPair, Conn: 9}
	go func() { _, _ = b.Write(h.Encode()) }()
	got := nextStream(t, s)
	if got.Header != h {
		t.Fatalf("header %+v", got.Header)
	}
	got.Conn.Close()
	b.Close()
}
