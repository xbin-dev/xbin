// drawn_http.go — GET /runs/{id}/drawn: an Office document among the session
// files, drawn as one static HTML page to look at (D442). Same access as
// /raw: a viewer of the run.
//
//	{"version":3,"kind":"docx","html":"<!doctype html>…"}
//	{"version":1,"kind":"pptx","count":12,"html":"…"}      (count: its slides)
//
// The page is for an <iframe sandbox srcdoc> under default-src 'none';
// style-src 'unsafe-inline'; img-src data:; font-src data: — it has no
// script and no link that goes anywhere, its pictures are in it, and nothing
// in it is asked of the network.
//
// It is drawn (docs_docx_view.go, docs_pptx_view.go) by a process that has
// the one document and can reach nothing (docproc.go), within drawnTime. It
// isn't kept here: its ETag comes from the file's blob, which never changes,
// so a client that has it already is answered 304 before anything is read.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	drawnTime = 25 * time.Second
	drawnRev  = 1 // counts what the same file is drawn as: a page kept from before is then asked for again

	drawnMaxHTML     = 4 << 20 // of one page, without its pictures
	drawnMaxPictures = 6 << 20 // of the pictures in one page, as they are written there
)

var (
	errDrawnNot    = errors.New("not a document that can be shown here")
	errDrawnLocked = errors.New("protected by a password")
	errDrawnBig    = errors.New("too large to show")
)

type drawnPage struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	drawnSaid
	HTML string `json:"html"`
}

func handleDrawn(w http.ResponseWriter, r *http.Request) {
	f := askedFile(w, r) // ?path=, and ?v= an earlier version (files_shown.go)
	if f == nil {
		return
	}
	kind := docKind(f.Path, f.Mime, nil)
	if !f.Binary || kind != "docx" && kind != "pptx" {
		xbin.WriteError(w, http.StatusUnsupportedMediaType, errDrawnNot.Error())
		return
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%s|%s|%d|%s", drawnRev, kind, f.Blob, f.Version, f.Path))
	etag := `"dr-` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), drawnTime)
	defer cancel()
	out := drawnPage{Version: f.Version, Kind: kind}
	page, err := docOnce(ctx, agent.asDoc(f), "drawn", nil, &out.drawnSaid)
	if err != nil {
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
		docRefuse(w, err)
		return
	}
	out.HTML = string(page)
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false) // (a page of markup is twice its weight with \u003c for each <)
	_ = e.Encode(out)
}
