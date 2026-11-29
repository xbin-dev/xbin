//go:build linux

package tilesbx

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// A stop that runs past endWait reports the sandbox's processes once — not
// per look at the run, and not for a stop that ends in time — and answers
// at once (the report runs off the stop's goroutine).
func TestStopPastEndWaitReportsOnce(t *testing.T) {
	var calls atomic.Int32
	was := reportStuck
	reportStuck = func(m *Manager, r *run) { calls.Add(1) }
	defer func() { reportStuck = was }()
	fe := newFakeEnv(t)
	fe.m.endWait = 200 * time.Millisecond
	fe.create(ns("sb-1"))
	fe.want(fe.do(mgr, "POST", "/sandboxes/sb-1/start", nil), http.StatusOK, "")
	p := fe.l.last()
	p.ignoreKills.Store(1 << 20)
	fe.want(fe.do(mgr, "POST", "/sandboxes/sb-1/stop", nil), http.StatusServiceUnavailable, RefUnavailable)
	if n := calls.Load(); n != 1 {
		t.Fatalf("a stop past endWait reported %d times, want 1", n)
	}
	p.ignoreKills.Store(0)
	_ = p.Kill()
	fe.create(ns("sb-2"))
	fe.want(fe.do(mgr, "POST", "/sandboxes/sb-2/start", nil), http.StatusOK, "")
	fe.want(fe.do(mgr, "POST", "/sandboxes/sb-2/stop", nil), http.StatusOK, "")
	if n := calls.Load(); n != 1 {
		t.Errorf("a stop that ended in time reported too: %d", n)
	}
}
