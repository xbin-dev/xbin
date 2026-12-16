package xbin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// TileChanged tells the people who show this tile that its data changed
// (POST /api/xbin/tile-changed, D349): the xbin app refreshes the tile's
// cards and open views on it instead of polling, and fetches only what
// really changed when the answers carry ETags (JSONETag). keys say what
// changed in the tile's own words ("orders", "order/42"; at most 32, each
// up to 128 characters) — none means anything may have. Call it from the
// backend after a write that changes what the tile shows; xbind sends at
// most one event a second for the tile and merges the rest, so calling it
// on every write is fine. In a person's partition it reaches that person
// alone.
//
//	if err := store.Save(o); err == nil {
//		_ = xbin.TileChanged(r.Context(), "orders")
//	}
func TileChanged(ctx context.Context, keys ...string) error {
	if keys == nil {
		keys = []string{}
	}
	b, err := json.Marshal(map[string][]string{"keys": keys})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://xbin/api/xbin/tile-changed", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := Client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("tile-changed: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

// JSONETag answers a GET with v as JSON under a strong ETag of its bytes
// (D349): a request whose If-None-Match names that ETag gets 304 Not
// Modified and no body, so a client that keeps the answer (the xbin app's
// cards, a browser) pays a round trip but no bytes when nothing changed.
// Cache-Control is "private, no-cache": the client revalidates every time,
// so a change is always seen. xbind passes both headers through. Any other
// method gets the JSON with its ETag, never a 304. It reports whether it
// wrote a body.
//
//	func orders(w http.ResponseWriter, r *http.Request) {
//		xbin.JSONETag(w, r, store.Orders())
//	}
func JSONETag(w http.ResponseWriter, r *http.Request, v any) (bool, error) {
	b, err := json.Marshal(v)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, err.Error())
		return true, err
	}
	b = append(b, '\n')
	sum := sha256.Sum256(b)
	tag := `"` + hex.EncodeToString(sum[:16]) + `"`
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "private, no-cache")
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && etagListed(r.Header.Values("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return false, nil
	}
	h.Set("Content-Type", "application/json")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return false, nil
	}
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return true, err
}

// etagListed reports whether an If-None-Match header lists tag ("*", or
// tag compared weakly, as RFC 9110 has If-None-Match compare).
func etagListed(values []string, tag string) bool {
	for _, v := range values {
		for _, t := range strings.Split(v, ",") {
			t = strings.TrimSpace(t)
			if t == "*" || strings.TrimPrefix(t, "W/") == tag {
				return true
			}
		}
	}
	return false
}
