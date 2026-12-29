// drawn_pptx_http.go — GET /runs/{id}/drawn for a .pptx alone, so that the
// drawing (docs_pptx_view.go) can be tested through its route. It is thrown
// away once drawn_http.go, which answers for every kind, is merged.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	drawnPptxTime = 25 * time.Second
	drawnPptxRev  = 1 // counts what the same file is answered with
)

var drawnPptxSem = make(chan struct{}, 2)

func handleDrawnPptx(w http.ResponseWriter, r *http.Request) {
	f := askedFile(w, r)
	if f == nil {
		return
	}
	if docKind(f.Path, f.Mime, nil) != "pptx" || !f.Binary {
		xbin.WriteError(w, http.StatusUnsupportedMediaType, errDeckNot.Error())
		return
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%s|%d", drawnPptxRev, f.Blob, f.Version))
	etag := `"dr-` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	fail := func(code int, err error) {
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
		xbin.WriteError(w, code, err.Error())
	}
	ctx, cancel := context.WithTimeout(r.Context(), drawnPptxTime)
	defer cancel()
	select {
	case drawnPptxSem <- struct{}{}:
		defer func() { <-drawnPptxSem }()
	case <-ctx.Done():
		fail(http.StatusServiceUnavailable, fmt.Errorf("still busy with others: try again"))
		return
	}
	data, err := agent.readBlob(ctx, f.Blob)
	if err != nil {
		fail(http.StatusBadGateway, err)
		return
	}
	page, count, err := pptxDrawn(ctx, data, f.Path)
	switch {
	case ctx.Err() != nil:
		fail(http.StatusServiceUnavailable, fmt.Errorf("it took too long to read"))
	case err != nil:
		fail(http.StatusUnprocessableEntity, err)
	default:
		xbin.WriteJSON(w, 200, map[string]any{"version": f.Version, "kind": "pptx", "count": count, "html": page})
	}
}
