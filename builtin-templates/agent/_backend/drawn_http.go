// drawn_http.go — GET /runs/{id}/drawn: an Office document among the session
// files, drawn as one static HTML page to look at (D442). Same access as
// /raw: a viewer of the run.
//
//	{"version":3,"kind":"docx","html":"<!doctype html>…"}
//
// The page is for an <iframe sandbox srcdoc> under default-src 'none';
// style-src 'unsafe-inline'; img-src data:; font-src data: — it has no
// script and no link that goes anywhere, its pictures are in it, and nothing
// in it is asked of the network. What each kind of document becomes is its
// own file's part (drawnKinds): another kind is another line there.
//
// Two documents are drawn at a time, each within drawnTime. A page isn't
// kept here: its ETag comes from the file's blob, which never changes, so a
// client that has it already is answered 304 before anything is read.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path"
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

// drawnKinds draws each kind of document (docKind, docs.go) from its bytes;
// name is the file's, for the page's title. Its error is what a person reads.
var drawnKinds = map[string]func(ctx context.Context, data []byte, name string) (html string, err error){
	"docx": drawDocx, // docs_docx_view.go
}

var (
	drawnSem = make(chan struct{}, 2)

	errDrawnNot    = errors.New("not a document that can be shown here")
	errDrawnLocked = errors.New("protected by a password")
	errDrawnBig    = errors.New("too large to show")
	errDrawnBroken = errors.New("damaged: it can't be read")
)

// drawnKind is the kind GET /drawn draws a session file as ("" none).
func drawnKind(f *ReplFile) string {
	if !f.Binary {
		return ""
	}
	k := docKind(f.Path, f.Mime, nil)
	if k == "" && strings.EqualFold(path.Ext(f.Path), ".dotm") { // a template with macros
		k = "docx"
	}
	if drawnKinds[k] == nil {
		return ""
	}
	return k
}

type drawnPage struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	HTML    string `json:"html"`
}

func handleDrawn(w http.ResponseWriter, r *http.Request) {
	f := askedFile(w, r) // ?path=, and ?v= an earlier version (files_shown.go)
	if f == nil {
		return
	}
	kind := drawnKind(f)
	if kind == "" {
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
	out, code, err := drawFile(ctx, f, kind)
	if err != nil {
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
		xbin.WriteError(w, code, err.Error())
		return
	}
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false) // (a page of markup is twice its weight with \u003c for each <)
	_ = e.Encode(drawnPage{Version: f.Version, Kind: kind, HTML: out})
}

// drawFile draws a session file once it is its turn.
func drawFile(ctx context.Context, f *ReplFile, kind string) (string, int, error) {
	late := errors.New("it took too long to draw")
	select {
	case drawnSem <- struct{}{}:
		defer func() { <-drawnSem }()
	case <-ctx.Done():
		return "", http.StatusServiceUnavailable, late
	}
	data, err := agent.readBlob(ctx, f.Blob)
	if err != nil {
		return "", http.StatusBadGateway, err
	}
	out, err := drawSafely(ctx, kind, data, path.Base(f.Path))
	switch {
	case err == nil:
		return out, 0, nil
	case ctx.Err() != nil:
		return "", http.StatusServiceUnavailable, late
	case errors.Is(err, errDocTooBig):
		err = errDrawnBig
	}
	return "", http.StatusUnprocessableEntity, err
}

// drawSafely: a stranger's file that makes a reader panic is a broken file.
func drawSafely(ctx context.Context, kind string, data []byte, name string) (out string, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("drawing a %s: %v", kind, p)
			out, err = "", errDrawnBroken
		}
	}()
	return drawnKinds[kind](ctx, data, name)
}
