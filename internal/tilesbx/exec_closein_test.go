package tilesbx

import (
	"errors"
	"net"
	"testing"
)

// closeWriter is an exec's stdin whose CloseWrite answers err.
type closeWriter struct {
	net.Conn
	err error
}

func (c closeWriter) CloseWrite() error { return c.err }

// Closing the stdin of an exec whose stream already went with it (the exec
// ended a moment before, its state not yet saying so) is the close asked
// for, not a refusal: POST …/stdin?eof=1 answered 409 "use of closed network
// connection" under load (TestExecOutputEndedIsAllOfIt, make check). Any
// other error still is one.
func TestCloseInOfAStreamAlreadyGone(t *testing.T) {
	gone := &net.OpError{Op: "close", Net: "unix", Err: net.ErrClosed}
	if err := (&execRec{in: closeWriter{err: gone}}).closeIn(); err != nil {
		t.Fatalf("a stream already closed: %v", err)
	}
	other := errors.New("broken pipe")
	e := &execRec{in: closeWriter{err: other}}
	if err := e.closeIn(); !errors.Is(err, other) {
		t.Fatalf("another error: %v", err)
	}
	if err := e.closeIn(); err != nil { // (closed once: a second close is nothing)
		t.Fatalf("a second close: %v", err)
	}
}
