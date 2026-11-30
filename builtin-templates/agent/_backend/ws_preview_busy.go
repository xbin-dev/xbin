// ws_preview_busy.go — the preview tool when xbind's previews are busy.
//
// An xbind with the preview line (docs/protocol/preview.md, "A busy
// workspace: the line") answers a render past its running limits once it
// is drawn: the call simply takes longer. Its 429 then means the line was
// full, or the render waited its whole bound in it — asking again at once
// would only wait again, so the model is told to go on and look later.
//
// An older xbind refuses at once while one render is running for the
// person, with Retry-After 5 ("previews are busy: one is being rendered —
// try again in a moment"). There the tool waits as it is told and asks
// again, as long as the tool's own time leaves room for a render.
package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	// wsPreviewOldBusy is how an xbind before the line said busy (its
	// ErrBusy, v0.3.86): the line's own answers never say it.
	wsPreviewOldBusy = "one is being rendered"
	// wsPreviewRender is what one more try needs of the tool's time: a
	// render's default 45 s, and room for the answer.
	wsPreviewRender = 50 * time.Second
	// wsPreviewAsking bounds the asking again where the call has no deadline.
	wsPreviewAsking = time.Minute
)

// wsPreviewBusy is err as xbind's busy answer — the preview's own 429, not
// the agent's rate limit (which carries a refusal code) — and whether it is
// an older xbind's, which refused instead of waiting.
func wsPreviewBusy(err error) (de *xbin.DelegateError, old bool) {
	if !errors.As(err, &de) || de.Refusal != "" || de.Status != http.StatusTooManyRequests {
		return nil, false
	}
	return de, strings.Contains(de.Message, wsPreviewOldBusy)
}

// wsPreviewTry is one look through xbind, asked again where an older xbind
// says busy, honouring its Retry-After, while ctx's time leaves room for a
// render after the wait.
func (ag *Agent) wsPreviewTry(ctx context.Context, s *wsSession, ask wsPreviewAsk) (wsPreview, error) {
	stopAt := time.Now().Add(wsPreviewAsking)
	if dl, ok := ctx.Deadline(); ok {
		stopAt = dl.Add(-wsPreviewRender)
	}
	for {
		var p wsPreview
		err := ag.wsWith(ctx, s, func(sid string) (err error) { p, err = wsX.Preview(ctx, sid, ask); return })
		de, old := wsPreviewBusy(err)
		if !old {
			return p, err
		}
		wait := de.RetryAfter
		if wait <= 0 {
			wait = 5 * time.Second // what that xbind always said
		}
		wait = min(wait, 15*time.Second)
		if time.Now().Add(wait).After(stopAt) || !sleepCtx(ctx, wait) {
			return p, err
		}
	}
}

// wsPreviewBusyText is the tool's answer when there was no look: what to do
// instead, and xbind's own words.
func wsPreviewBusyText(tile string, de *xbin.DelegateError) string {
	return "Previews are busy on this xbin right now, so there is no look at " + tile + "'s page yet. Don't wait for it: " +
		"go on with what you can read — tile_status, tile_logs, or a read through tile_call — and preview " + tile +
		" again later, once the rest of your work is done. Mention it only if seeing the page mattered for what your person asked (xbin: " +
		clip(wsPlain(de.Message), 300) + ")."
}
