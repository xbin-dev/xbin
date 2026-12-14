package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// An approved start that xbind made and that didn't open answers 502 with
// refusal "start-failed", and says whether the person can try it again from
// the card (retry) and why it failed when that is a limit on open sessions
// (cause "limit", D321). The workspace agent reads those to tell its model
// the way forward (ws_notify.go): Try again from the card, and — at the
// limit — end its own finished tile agents first. Found against a real
// model (2026-12-14): the HTTP client kept only error, refusal and class of
// xbind's answer, so every approved start that failed read as one that
// can't be tried again, and the limit's way forward never reached the model.
func TestWsApprovedStartFailureKeepsRetryAndCause(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/xbin/term/sessions" || r.Header.Get("X-XBin-Ticket") != "t-1" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"approved by the person, but the tile agent didn't start: you have 1 terminal or agent session open, your own limit in this workspace — it is not the agent's doing: the person can try it again from the card without a new request, and you are told when it starts","refusal":"start-failed","reason":"failed","retry":true,"cause":"limit","request":"t-1"}`))
	}))
	defer srv.Close()
	h := wsHTTP{via: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}}}
	_, _, err := h.AgentStart(context.Background(), "sid", wsAgentStart{Tile: "apps/dice", Prompt: "add a README"}, "t-1", false)
	var de *xbin.DelegateError
	if !errors.As(err, &de) || !errors.Is(err, xbin.ErrStartFailed) {
		t.Fatalf("an approved start that didn't open: %v — want the SDK's start-failed refusal", err)
	}
	if !de.Retry {
		t.Error("retry: true was dropped — the model is told the person can't try it again from the card")
	}
	if de.Cause != "limit" {
		t.Errorf("cause %q — want \"limit\": the limit's way forward (end its own finished tile agents) never reaches the model", de.Cause)
	}
	if de.Reason != "failed" || de.RetryAfter != 30*time.Second {
		t.Errorf("reason %q, Retry-After %s: the rest of xbind's refusal, as the SDK reads it", de.Reason, de.RetryAfter)
	}
	if de.Message == "" || de.Status != http.StatusBadGateway {
		t.Errorf("the words and status: %q %d", de.Message, de.Status)
	}
}
