package termwire

import (
	"bytes"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// LastIO is when bytes last went through the terminal — its output and a
// client's input, to the second (D321) — a time and never the bytes: a
// client attaching or leaving doesn't move it, and the input it records is
// nowhere in the hub.
func TestHubLastIOMovesOnOutputAndInputOnly(t *testing.T) {
	r := newRig(t, 1<<10, 0)
	var at atomic.Int64
	at.Store(1_000_000)
	r.h.now = func() time.Time { return time.Unix(at.Load(), 400_000_000) } // (set before anything runs on the hub)
	io := func() int64 { return r.h.LastIO().Unix() }

	r.h.Output([]byte("hello"))
	if io() != 1_000_000 {
		t.Fatalf("output: LastIO = %d, want 1000000 (to the second)", io())
	}
	at.Store(1_000_005)
	c := r.dial(t)
	wantHello(t, c)
	if got := nextBinary(t, c); got != "hello" {
		t.Fatalf("tail = %q", got)
	}
	if io() != 1_000_000 {
		t.Fatalf("an attach moved LastIO to %d: only bytes do", io())
	}
	at.Store(1_000_010)
	if err := c.WriteMessage(websocket.BinaryMessage, []byte("secret-command\n")); err != nil {
		t.Fatal(err)
	}
	<-r.in
	waitFor(t, "the input's time", func() bool { return io() == 1_000_010 })
	if bytes.Contains(r.h.Tail(0), []byte("secret-command")) {
		t.Fatal("the input is kept in the hub: only its time may be")
	}
	at.Store(1_000_020)
	c.Close()
	waitFor(t, "the client gone", func() bool { return r.h.Clients() == 0 })
	if io() != 1_000_010 {
		t.Fatalf("a detach moved LastIO to %d", io())
	}
	r.h.Touch() // an agent session's event
	if io() != 1_000_020 {
		t.Fatalf("Touch: LastIO = %d, want 1000020", io())
	}
}
