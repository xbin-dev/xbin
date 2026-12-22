package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/sdk/acp"
)

func picEvent(id string, pics ...[]byte) acp.Event {
	var items []string
	for _, p := range pics {
		items = append(items, `{"type":"content","content":{"type":"image","mimeType":"image/png","data":"`+base64.StdEncoding.EncodeToString(p)+`"}}`)
	}
	return feedEv(acp.EvToolUpdate, `{"id":"`+id+`","status":"completed","content":[`+strings.Join(items, ",")+`]}`)
}

func readEvent(id, path string) acp.Event {
	return feedEv(acp.EvToolCall, `{"id":"`+id+`","title":"Read it","kind":"read","status":"in_progress","rawInput":{"file_path":"`+path+`"}}`)
}

// D398: a picture a coding agent looked at is a session file of its run,
// and its call's row names the version — no base64 in a row.
func TestHarnessKeepsPictures(t *testing.T) {
	ag, mux, run, s := chatFeed(t, "pictures")
	chatPrompt(t, ag, run.ID, "look")
	was, is := pngOf(160, 90), pngOf(20, 40)
	s.apply(readEvent("a", "/work/shots/board.png"))
	s.apply(picEvent("a", was))
	s.apply(readEvent("b", "/work/shots/board.png")) // written again meanwhile
	s.apply(picEvent("b", is))
	s.apply(readEvent("svg", "/work/trap.png"))
	s.apply(picEvent("svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`)))
	s.apply(readEvent("two", "/work/pair.jpg")) // PNG bytes whatever the name says
	s.apply(picEvent("two", was, is))
	rows := toolRows(t, mux, s)
	images := func(id string) []string {
		var out []string
		l, _ := rows["h1:"+id]["images"].([]any)
		for _, x := range l {
			m := x.(map[string]any)
			out = append(out, fmt.Sprintf("%v v%v %vx%v %v", m["path"], m["version"], m["w"], m["h"], m["mime"]))
		}
		return out
	}
	for id, want := range map[string]string{
		"a": "[seen/board.png v1 160x90 image/png]", "b": "[seen/board.png v2 20x40 image/png]", "svg": "[]",
		"two": "[seen/pair.png v1 160x90 image/png seen/pair-2.png v1 20x40 image/png]",
	} {
		if got := fmt.Sprint(images(id)); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	for id, r := range rows {
		if strings.Contains(fmt.Sprint(r), base64.StdEncoding.EncodeToString(was)[:40]) {
			t.Errorf("%s: base64 in its row", id)
		}
	}
	// the row's later writes keep them (a streamed output stores the row again)
	s.apply(feedEv(acp.EvToolUpdate, `{"id":"a","title":"Read it, said again"}`))
	if rows = toolRows(t, mux, s); len(images("a")) != 1 {
		t.Errorf("a later update lost them: %v", rows["h1:a"])
	}
	if w := serve(handleRaw, "GET", "/runs/x/raw?path=seen/board.png&v=1", run.ID, nil, ""); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), was) {
		t.Errorf("the version it saw: %d", w.Code)
	}
}

// A run looked at all day keeps its newest pictures, and room for the
// person's files; one written again under a name that went is not taken for
// the one a row names.
func TestHarnessPicturesLeaveRoom(t *testing.T) {
	ag, mux, run, s := chatFeed(t, "many pictures")
	chatPrompt(t, ag, run.ID, "look")
	for i := range hSeenFiles + 3 {
		id := fmt.Sprintf("p%d", i)
		s.apply(readEvent(id, fmt.Sprintf("/work/p%d.png", i)))
		s.apply(picEvent(id, pngOf(8, 8+i)))
	}
	files, _ := ag.db.replFiles(run.ID)
	if len(files) != hSeenFiles {
		t.Fatalf("%d kept, want %d", len(files), hSeenFiles)
	}
	s.apply(readEvent("again", "/work/p0.png"))
	s.apply(picEvent("again", pngOf(50, 50)))
	im := toolRows(t, mux, s)["h1:p0"]["images"].([]any)[0].(map[string]any)
	q := fmt.Sprintf("/runs/x/raw?path=%v&v=%v&sha=%v", im["path"], im["version"], im["sha"])
	if w := serve(handleRaw, "GET", q, run.ID, nil, ""); w.Code != 410 {
		t.Errorf("%s: %d — another picture in its place", q, w.Code)
	}
}

// A file a person put under seen/ is theirs: a picture of the same name is
// kept beside it, and making room never takes it.
func TestHarnessPicturesSparePersonsFiles(t *testing.T) {
	ag, _, run, s := chatFeed(t, "my own picture")
	chatPrompt(t, ag, run.ID, "look")
	mine := pngOf(31, 17)
	if _, _, _, err := ag.putFileData(t.Context(), run.ID, "seen/p0.png", mine, "image/png", &fileSource{Kind: "upload"}); err != nil {
		t.Fatal(err)
	}
	for i := range hSeenFiles + 3 {
		id := fmt.Sprintf("p%d", i)
		s.apply(readEvent(id, fmt.Sprintf("/work/p%d.png", i)))
		s.apply(picEvent(id, pngOf(8, 8+i)))
	}
	f, err := ag.db.replFile(run.ID, "seen/p0.png")
	if err != nil {
		t.Fatalf("the person's file is gone: %v", err)
	}
	if data, _ := ag.readBlob(t.Context(), f.Blob); f.Version != 1 || !bytes.Equal(data, mine) {
		t.Errorf("the person's file was written over (v%d)", f.Version)
	}
	if files, _ := ag.db.replFiles(run.ID); len(files) != hSeenFiles+1 {
		t.Errorf("%d files, want %d pictures and the person's own", len(files), hSeenFiles)
	}
}
