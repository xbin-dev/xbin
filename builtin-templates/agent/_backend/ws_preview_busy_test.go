package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// busyXbin is the fake xbind whose previews answer busy first: each call
// takes the next of busy, then the fake's own page.
type busyXbin struct {
	*fakeXbin
	mu    sync.Mutex
	busy  []error
	calls int
}

func (b *busyXbin) Preview(ctx context.Context, sid string, p wsPreviewAsk) (wsPreview, error) {
	b.mu.Lock()
	b.calls++
	var err error
	if len(b.busy) > 0 {
		err, b.busy = b.busy[0], b.busy[1:]
	}
	b.mu.Unlock()
	if err != nil {
		return wsPreview{}, err
	}
	return b.fakeXbin.Preview(ctx, sid, p)
}

// The preview tool and xbind's busy answers. A line-keeping xbind answers
// when the page is drawn, so its 429 — a full line, or a look that waited
// its whole bound — is not asked again: the model is told to go on and look
// later, in xbind's words. An older xbind refused while one render ran:
// there the tool waits as told and asks again, while its time leaves room
// for a render. The agent's own rate limit is neither.
func TestWsPreviewBusy(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	fx.x.pages["apps/orders"] = `heading "Orders"`
	run, _ := fx.ag.db.getRun(s.Run)
	cfg, _ := fx.ag.db.runConfig(s.Run)
	bx := &busyXbin{fakeXbin: fx.x}
	wsX = bx // newWsFix's cleanup puts its predecessor back
	look := func(ctx context.Context, busy ...error) (string, int) {
		t.Helper()
		bx.mu.Lock()
		bx.busy, bx.calls = busy, 0
		bx.mu.Unlock()
		out, err := fx.ag.runTool(ctx, run, cfg, "preview", map[string]any{"tile": "apps/orders"})
		if err != nil {
			out = "error: " + err.Error()
		}
		bx.mu.Lock()
		defer bx.mu.Unlock()
		return out, bx.calls
	}
	full := &xbin.DelegateError{Status: 429, Message: "previews are busy: the line of previews waiting to be rendered is full — try again in a minute", RetryAfter: 10 * time.Second}
	waited := &xbin.DelegateError{Status: 429, Message: "previews are busy: this one waited 60 s in line and still had 3 ahead of it — try again in a minute", RetryAfter: 30 * time.Second}
	old := &xbin.DelegateError{Status: 429, Message: "previews are busy: one is being rendered — try again in a moment", RetryAfter: 10 * time.Millisecond}

	for _, de := range []*xbin.DelegateError{full, waited} {
		got, calls := look(context.Background(), de)
		if calls != 1 || !strings.HasPrefix(got, "Previews are busy on this xbin right now, so there is no look at apps/orders's page yet.") ||
			!strings.Contains(got, "tile_status, tile_logs") || !strings.Contains(got, "preview apps/orders again later") || !strings.Contains(got, "(xbin: "+de.Message+")") {
			t.Errorf("a line-keeping xbind's 429 (%d calls): %s", calls, got)
		}
	}
	if wsNoPreviews.Load() {
		t.Error("busy taken for previews that aren't there")
	}
	// an older xbind: asked again after its Retry-After, and the page comes
	if got, calls := look(context.Background(), old, old); calls != 3 || !strings.HasPrefix(got, fakePreviewNotice) || !strings.Contains(got, `heading "Orders"`) {
		t.Errorf("an older xbind, busy twice (%d calls): %s", calls, got)
	}
	// …unless the tool's time has no room for another render after the wait
	short, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if got, calls := look(short, old); calls != 1 || !strings.Contains(got, "Previews are busy on this xbin right now") || !strings.Contains(got, "one is being rendered") {
		t.Errorf("an older xbind with no time left (%d calls): %s", calls, got)
	}
	// the agent's rate limit is the gate's, not the line's: unchanged
	rate := &xbin.DelegateError{Status: 429, Refusal: "rate-limited", Message: "your agent is acting too fast (30 acts a minute at most): it may try again in 3 s", RetryAfter: 3 * time.Second}
	if got, calls := look(context.Background(), rate); calls != 1 || !strings.HasPrefix(got, "error: ") || strings.Contains(got, "Previews are busy") {
		t.Errorf("the rate limit (%d calls): %s", calls, got)
	}
}
