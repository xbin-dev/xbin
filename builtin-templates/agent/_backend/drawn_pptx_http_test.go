package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// GET /drawn of a deck, through the real route table: who gets it, what it
// answers, what it refuses, and which version of the file it is of.
func TestDocsPptxDrawnRoute(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	slide := func(text string) string {
		return pvSlideXML("", pvPh(`type="title"`, `<a:p><a:r><a:t>`+text+`</a:t></a:r></a:p>`))
	}
	put := func(path, mime string, data []byte) {
		t.Helper()
		if _, _, _, err := ag.putFileData(context.Background(), id, path, data, mime, nil); err != nil {
			t.Fatal(err)
		}
	}
	put("out/deck.pptx", mimePptx, pvDeckOf(t, []string{slide("As it was")}, nil))
	put("out/deck.pptx", mimePptx, pvDeckOf(t, []string{slide("As it is"), slide("Two")}, nil))
	put("junk.pptx", mimePptx, []byte("PK\x03\x04 no deck"))
	put("shot.png", "image/png", tinyPNG(t, 4, 4))
	put("show.ppsx", "application/vnd.openxmlformats-officedocument.presentationml.slideshow", pvDeckOf(t, []string{slide("A show")}, nil))
	url := func(q string) string { return fmt.Sprintf("/runs/%d/drawn?path=%s", id, q) }

	type answer struct {
		Version, Count int
		Kind, HTML     string
		Error          string
	}
	get := func(c caller, q string, code int) (answer, *httptest.ResponseRecorder) {
		t.Helper()
		w := callAs(t, mux, c, "GET", url(q), nil)
		var a answer
		if err := json.Unmarshal(w.Body.Bytes(), &a); w.Code != code || err != nil {
			t.Fatalf("%s: %d, want %d: %.300s", q, w.Code, code, w.Body.String())
		}
		return a, w
	}
	a, w := get(asAlice, "out/deck.pptx", 200)
	if a.Version != 2 || a.Kind != "pptx" || a.Count != 2 || !strings.HasPrefix(a.HTML, "<!doctype html>") || !strings.Contains(a.HTML, "As it is") {
		t.Fatalf("the deck: %+v", a)
	}
	etag := w.Header().Get("ETag")
	if etag == "" || w.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("its headers: %v", w.Header())
	}
	r := httptest.NewRequest("GET", url("out/deck.pptx"), nil)
	r.Header.Set("X-XBin-From", asAlice.from)
	r.Header.Set("X-XBin-Role", "admin")
	r.Header.Set("X-XBin-User", asAlice.user)
	r.Header.Set("X-XBin-User-Level", asAlice.level)
	r.Header.Set("If-None-Match", etag)
	again := httptest.NewRecorder()
	if mux.ServeHTTP(again, r); again.Code != 304 || again.Body.Len() != 0 {
		t.Fatalf("asked again: %d, %d bytes", again.Code, again.Body.Len())
	}
	if a, w := get(asAlice, "out/deck.pptx&v=1", 200); a.Version != 1 || a.Count != 1 || !strings.Contains(a.HTML, "As it was") || w.Header().Get("ETag") == etag {
		t.Fatalf("the version before: %+v", a)
	}
	get(asAlice, "out/deck.pptx&v=9", 410)
	get(asAlice, "out/deck.pptx&v=x", 400)
	get(asAlice, "nope.pptx", 404)
	get(asBob, "out/deck.pptx", 404) // a stranger: as if the conversation weren't there
	get(asAlice, "shot.png", 415)
	if a, _ := get(asAlice, "show.ppsx", 200); !strings.Contains(a.HTML, "A show") {
		t.Fatalf("a show: %+v", a)
	}
	if a, w := get(asAlice, "junk.pptx", 422); a.Error != "not a PowerPoint deck" || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("a broken deck: %+v %v", a, w.Header())
	}
}
