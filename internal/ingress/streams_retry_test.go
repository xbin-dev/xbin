package ingress

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// What failed the sandbox terminal's harness pass once (2026-12-23):
// a published port whose tile port changed is closed and opened again. A
// program xbind is starting at that moment holds a copy of every descriptor
// between its fork and its exec, the closed listener's too, so the port is
// still taken for an instant: the relay must come up once it is let go,
// without another change to wake it.
func TestStreamPortTakenForAMomentComesUp(t *testing.T) {
	back, front := net.Pipe()
	defer back.Close()
	s := &Streams{Dial: func(_ context.Context, _, _ string, port int) (net.Conn, error) {
		if port != 2 {
			t.Errorf("dialed tile port %d, want 2", port)
		}
		return front, nil
	}}
	defer s.Close()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()
	spec := StreamSpec{Component: "apps/x", Slot: "ssh", Proto: "tcp", Listen: addr, Port: 1}
	s.Reconcile([]StreamSpec{spec})
	if st := s.Status(); len(st) != 1 || st[0].Error != "" {
		t.Fatalf("first open: %+v", st)
	}
	copyOf, err := s.listenerFile(spec) // what the forked child holds
	if err != nil {
		t.Fatal(err)
	}
	spec.Port = 2
	s.Reconcile([]StreamSpec{spec})
	if st := s.Status(); st[0].Error == "" {
		t.Fatal("the port was free at once: the copy did not hold it")
	}
	copyOf.Close() // its exec
	// The port is anybody's until the relay has it again: on a busy host
	// another program was given it, and its silence was taken for the
	// relay's (2026-12-26). Here one is, for a moment.
	if other, err := net.Listen("tcp", addr); err == nil {
		go func() {
			for c, err := other.Accept(); err == nil; c, err = other.Accept() {
				_ = c.Close()
			}
		}()
		time.AfterFunc(100*time.Millisecond, func() { _ = other.Close() })
	}
	said := ""
	go func() { _, _ = back.Write([]byte("hi")); _ = back.Close() }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if c, err := net.Dial("tcp", addr); err == nil {
			b, _ := io.ReadAll(c)
			_ = c.Close()
			if string(b) == "hi" {
				break
			}
			said = string(b)
		}
		if time.Now().After(deadline) {
			t.Fatalf("still closed (what answered there said %q): %+v", said, s.Status())
		}
	}
	if st := s.Status(); st[0].Error != "" {
		t.Errorf("status keeps the error: %+v", st)
	}
}
