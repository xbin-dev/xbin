package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
)

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

// D398: a call's row says which version of a picture it showed the model,
// and the run's routes serve that version after the file was written over.
func TestShownImageKeepsItsVersion(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	ctx := context.Background()
	f := fakeOf(ag)
	f.on(lastUser("hello"), say("hi")).once()
	f.on(lastUser("look"), callTools(tc("v1", "file_view", `{"path":"chart.png"}`))).once()
	f.on(func(LLMRequest) bool { return true }, say("seen"))
	id := newRun(t, ag, Config{Features: map[string]bool{"vision": true}}, "hello")
	waitStatus(t, db, id, statusIdle)
	was, is := pngOf(160, 90), pngOf(20, 40)
	if _, _, _, err := ag.putFileData(ctx, id, "chart.png", was, "image/png", nil); err != nil {
		t.Fatal(err)
	}
	send(t, ag, id, "look")
	waitFor(t, "the answer after the look", func() bool { return strings.HasSuffix(transcript(db, id), "A:seen | ") })
	if _, _, _, err := ag.putFileData(ctx, id, "chart.png", is, "image/png", nil); err != nil {
		t.Fatal(err)
	}

	row, _, err := db.toolResultRow(id, "v1")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := db.messageByID(row)
	got, _ := messageView(m)["images"].([]shownImage)
	want := shownImage{Path: "chart.png", Version: 1, Mime: "image/png", Bytes: len(was), W: 160, H: 90}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("the row's images: %+v, want %+v", got, want)
	}

	for _, c := range []struct {
		q    string
		code int
		body []byte
	}{{"", 200, is}, {"&v=1", 200, was}, {"&v=2", 200, is}, {"&v=9", 410, nil}, {"&v=0", 400, nil}, {"&v=x", 400, nil}} {
		w := serve(handleRaw, "GET", "/runs/x/raw?path=chart.png"+c.q, id, nil, "")
		if w.Code != c.code || (c.body != nil && !bytes.Equal(w.Body.Bytes(), c.body)) {
			t.Errorf("raw%s: %d, %d bytes; want %d", c.q, w.Code, w.Body.Len(), c.code)
		}
	}
	for q, wh := range map[string][2]int{"&v=1&w=80": {80, 45}, "&w=80": {20, 40}} {
		if i := decodeAs(t, thumbGet(t, id, "?path=chart.png"+q, nil), "image/png"); i.Bounds().Dx() != wh[0] || i.Bounds().Dy() != wh[1] {
			t.Errorf("thumb%s: %v, want %v", q, i.Bounds(), wh)
		}
	}
	if w := thumbGet(t, id, "?path=chart.png&v=9", nil); w.Code != 410 {
		t.Errorf("a version not kept: %d", w.Code)
	}
}

// What the model was not shown is not called shown: vision off, a file that
// is no image, all but the last few of one answer.
func TestShownImagesAreOnlyTheOnesSent(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	ctx := context.Background()
	on, off := bareRun(t, db, true), bareRun(t, db, false)
	line := browserShotsLead
	for _, r := range []*Run{on, off} {
		for i := range maxInlineImages + 2 {
			p := fmt.Sprintf("s%d.png", i)
			if _, _, _, err := ag.putFileData(ctx, r.ID, p, pngOf(8, 8+i), "image/png", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range maxInlineImages + 2 {
		if i > 0 {
			line += ", "
		}
		line += fmt.Sprintf("s%d.png", i)
	}
	call := tcall("b", "browser_check", "")
	if got := ag.shownNow(ctx, off, call, line); got != nil {
		t.Fatalf("vision off: %+v", got)
	}
	got := ag.shownNow(ctx, on, call, line)
	if len(got) != maxInlineImages || got[0].Path != "s2.png" {
		t.Fatalf("the last %d: %+v", maxInlineImages, got)
	}
	if got := ag.shownNow(ctx, on, tcall("m", "mcp:x:y", ""), "text\n"+mcpShownLead+"mcp/x/none.png"); got != nil {
		t.Fatalf("a server's text naming a file: %+v", got)
	}
}

func bareRun(t *testing.T, db *DB, vision bool) *Run {
	t.Helper()
	id, err := db.createRun("r", fmt.Sprintf(`{"features":{"vision":%v}}`, vision), 0)
	if err != nil {
		t.Fatal(err)
	}
	r, err := db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
