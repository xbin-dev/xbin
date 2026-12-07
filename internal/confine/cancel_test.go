package confine

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// covers D78 D289 — a direct run that is cancelled ends at once with what
// it started: a tool whose child holds its pipes (git's remote helper,
// waiting on a host that doesn't answer) doesn't keep Run waiting.
func TestDirectRunCancelEndsItsChildren(t *testing.T) {
	if Isolated() {
		t.Skip("isolation is on: runs are sandboxed")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		// the child sleeps on, holding stdout, after its parent is gone
		_, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", "sleep 60 & wait"}, Dir: t.TempDir(), Timeout: time.Minute})
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(directWaitDelay + 5*time.Second):
		t.Fatal("Run waited on the cancelled tool's child")
	}
}
