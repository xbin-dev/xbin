package server

// revalidate.go — validators for what xbind serves unchanged from request
// to request (D299): a tile's files that are not documents, on every /c/
// plane, and xbind's own /xbin/ pages and /docs/. Each answer carries a
// strong ETag of the bytes it sends and asks the browser to revalidate on
// every use, so an unchanged file costs a 304 instead of its bytes, and a
// changed one is seen on the next load — this is a live system. Documents
// under /c/ stay no-store: each holds a frame token minted for its request.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// revalidateMax is the largest tile file answered with a validator. It is
// read whole, its bytes hashed, and those same bytes served — or a 304 — so
// the ETag is true of what is sent by construction: never derived from a
// file's size, time or inode, which an edit can leave as they were (a
// same-size write within the clock's grain, an inode reused). A larger
// file streams from disk as before, no-store.
const revalidateMax = 1 << 20

// contentETag is the strong ETag of b: the first 128 bits of its SHA-256 in
// hex, quoted (as /vendor/'s).
func contentETag(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// serveTileFile writes the answer for f, a tile's file that is not a
// document, opened by its plane's own opener. It is the one place each /c/
// plane writes such a file's 200, after every gate, redirect and header of
// that plane, so it is the only place a 304 can be: a request the plane
// refuses never gets here. f's bytes up to revalidateMax are answered
// private, no-cache with their ETag (an If-None-Match naming it is a 304
// that keeps every header already set — the sandbox CSP, nosniff, the
// asset plane's referrer policy); Vary: Origin, since a sandboxed frame's
// Origin: null is answered with CORS headers the page's own load doesn't
// get. Ranges are served from the bytes read. A larger file, or one that
// grew past the bound since its stat, is today's stream: no-store, no
// validator. Last-Modified is still sent, but never used to answer 304:
// only the ETag is.
//
// keep says whether the browser may keep the file at all. It may only
// where keeping helps and a sign-out can take it back (handleLogout's
// Clear-Site-Data is the workspace origin's): not on a tile's own origin
// (the origins mode: a sign-out on the workspace's origin does not reach
// it) and not on the asset-token plane (the token is in the path, so each
// document load has new addresses: nothing is ever revalidated, the files
// would only pile up). Those stay no-store, streamed, as before D299.
func serveTileFile(w http.ResponseWriter, r *http.Request, name string, fi os.FileInfo, f io.ReadSeeker, keep bool) {
	h := w.Header()
	if keep && fi.Size() <= revalidateMax {
		b, err := io.ReadAll(io.LimitReader(f, revalidateMax+1))
		if err == nil && len(b) <= revalidateMax {
			h.Set("Cache-Control", "private, no-cache")
			h.Set("ETag", contentETag(b))
			varyOn(h, "Origin")
			if t := fi.ModTime(); !t.IsZero() && !t.Equal(time.Unix(0, 0)) {
				h.Set("Last-Modified", t.UTC().Format(http.TimeFormat))
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
			return
		}
	}
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, fi.ModTime(), f) // from the start: ServeContent seeks
}

// serveValidated writes b, a whole answer whose headers (Content-Type,
// Cache-Control, its policy) are set, under b's strong ETag: an
// If-None-Match naming it is a 304 with those headers.
func serveValidated(w http.ResponseWriter, r *http.Request, b []byte) {
	w.Header().Set("ETag", contentETag(b))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// varyOn adds token to h's Vary unless it is there already.
func varyOn(h http.Header, token string) {
	for _, v := range h.Values("Vary") {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}

// clearKept tells the browser to drop what it kept of this origin to
// revalidate — a tile's files, xbind's pages (D299): a sign-out sends it,
// so what a person could read does not stay on a shared machine after
// them. (Browsers act on it over https.)
func clearKept(w http.ResponseWriter) {
	w.Header().Set("Clear-Site-Data", `"cache"`)
}

// clearKeptSignedOut is clearKept for the sign-in page reached with no
// live session: a session that expired, or was ended from elsewhere, never
// passed /logout. Only on the page's own navigation — another site's
// embedded request for /login must not be a way to empty this origin's
// cache.
func (s *Server) clearKeptSignedOut(w http.ResponseWriter, r *http.Request) {
	if _, live := s.Auth.FromRequest(r); !live && r.Header.Get("Sec-Fetch-Dest") == "document" {
		clearKept(w)
	}
}
