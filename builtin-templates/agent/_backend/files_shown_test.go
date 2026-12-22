package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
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
	want := shownImage{Path: "chart.png", Version: 1, Mime: "image/png", Bytes: len(was), W: 160, H: 90, SHA: shortSHA(shaHex(was))}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("the row's images: %+v, want %+v", got, want)
	}

	for _, c := range []struct {
		q    string
		code int
		body []byte
	}{{"", 200, is}, {"&v=1", 200, was}, {"&v=2", 200, is}, {"&v=1&sha=" + want.SHA, 200, was}, {"&v=2&sha=" + want.SHA, 410, nil}, {"&v=9", 410, nil}, {"&v=0", 400, nil}, {"&v=x", 400, nil}} {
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

// One step that views six: the request carries the newest four
// (maxInlineImages), and only those rows say shown. What the request holds
// is read from the request itself.
func TestShownImagesAreTheOnesTheRequestCarries(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	ctx := context.Background()
	f := fakeOf(ag)
	f.on(lastUser("hello"), say("hi")).once()
	var calls []toolCall
	for i := range 6 {
		calls = append(calls, tc(fmt.Sprintf("v%d", i), "file_view", fmt.Sprintf(`{"path":"s%d.png"}`, i)))
	}
	f.on(lastUser("look"), callTools(calls...)).once()
	carried := map[int]bool{}
	f.on(func(LLMRequest) bool { return true }, func(r LLMRequest) (LLMReply, error) {
		b, _ := json.Marshal(r.Msgs)
		for i := range 6 {
			if strings.Contains(string(b), base64.StdEncoding.EncodeToString(pngOf(8, 8+i))) {
				carried[i] = true
			}
		}
		return say("seen")(r)
	}).once()
	f.on(lastUser("again"), callTools(tc("w", "file_view", `{"path":"s0.png"}`))).once()
	f.on(func(LLMRequest) bool { return true }, say("seen again"))
	id := newRun(t, ag, Config{Features: map[string]bool{"vision": true}}, "hello")
	waitStatus(t, db, id, statusIdle)
	for i := range 6 {
		if _, _, _, err := ag.putFileData(ctx, id, fmt.Sprintf("s%d.png", i), pngOf(8, 8+i), "image/png", nil); err != nil {
			t.Fatal(err)
		}
	}
	send(t, ag, id, "look")
	waitFor(t, "the answer", func() bool { return strings.HasSuffix(transcript(db, id), "A:seen | ") })
	if len(carried) != maxInlineImages {
		t.Fatalf("the request carried %v", carried)
	}
	rowImages := func(call string) []shownImage {
		row, _, err := db.toolResultRow(id, call)
		if err != nil {
			t.Fatal(err)
		}
		m, _ := db.messageByID(row)
		got, _ := messageView(m)["images"].([]shownImage)
		return got
	}
	for i := range 6 {
		got := rowImages(fmt.Sprintf("v%d", i))
		if len(got) != 1 || got[0].Unseen == carried[i] {
			t.Errorf("s%d.png: carried %v, its row says %+v", i, carried[i], got)
		}
	}
	// looked at again on its own, it is shown; the row that was refused keeps what it said, the others stay shown
	send(t, ag, id, "again")
	waitFor(t, "the second answer", func() bool { return strings.HasSuffix(transcript(db, id), "A:seen again | ") })
	if got := rowImages("w"); len(got) != 1 || got[0].Unseen {
		t.Errorf("looked at alone: %+v", got)
	}
	if a, b := rowImages("v0"), rowImages("v2"); !a[0].Unseen || b[0].Unseen {
		t.Errorf("the earlier step's rows moved: %+v %+v", a, b)
	}
}
