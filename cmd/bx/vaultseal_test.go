package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// `bx vault seal` waits as long as a seal may take, and a client that gives
// up first never reads as "not sealed": the barrier is sealed by the seal's
// first step (the review's F6 — bx gave up at 30 s while a seal of a few
// people's homes took longer, and said only that it timed out).
func TestVaultSealTimeoutSaysItIsSealed(t *testing.T) {
	if sealTimeout < 3*time.Minute {
		t.Fatalf("bx vault seal waits %s — less than a seal of many homes may take", sealTimeout)
	}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	prev, prevAPI := sealTimeout, apiTimeout
	sealTimeout = 200 * time.Millisecond
	defer func() { sealTimeout, apiTimeout = prev, prevAPI }()
	err := cmdVault([]string{"seal"})
	if err == nil || !strings.Contains(err.Error(), "the vault IS sealed") || !strings.Contains(err.Error(), "bx homes status") {
		t.Fatalf("a seal the client stopped waiting for: %v", err)
	}
}
