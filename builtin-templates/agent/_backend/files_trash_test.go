package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A person's half of a file's history: its versions listed and read, and a
// delete taken back whole — the file, its earlier versions, the message that
// carried it, its object.
func TestFileVersionsForPeople(t *testing.T) {
	db := newTestDB(t)
	old := agent
	agent = newTestAgent(t, db)
	defer func() { agent = old }()
	id, _ := db.createRun("t", "", 0)
	for i := 1; i <= 3; i++ {
		body, _ := json.Marshal(map[string]any{"path": "plan.md", "content": fmt.Sprintf("v%d", i), "version": i - 1})
		if w := serve(handleFilePut, "PUT", "/runs/x/file", id, body, "application/json"); w.Code != 200 {
			t.Fatalf("put v%d = %d %s", i, w.Code, w.Body)
		}
	}
	w := serve(handleFileVersions, "GET", "/runs/x/file/versions?path=plan.md", id, nil, "")
	var got struct {
		Path     string           `json:"path"`
		Version  int              `json:"version"`
		Versions []fileVersionRow `json:"versions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("versions = %d %s", w.Code, w.Body)
	}
	if got.Version != 3 || len(got.Versions) != 3 || got.Versions[0].Version != 3 || got.Versions[2].Version != 1 || got.Versions[0].Updated == 0 {
		t.Fatalf("versions: %+v", got)
	}
	read := func(q string) (int, string) {
		w := serve(handleFileGet, "GET", "/runs/x/file?path=plan.md"+q, id, nil, "")
		var f ReplFile
		_ = json.Unmarshal(w.Body.Bytes(), &f)
		return w.Code, f.Content
	}
	for q, want := range map[string]string{"": "v3", "&v=3": "v3", "&v=1": "v1"} {
		if code, c := read(q); code != 200 || c != want {
			t.Fatalf("read %q = %d %q, want %q", q, code, c, want)
		}
	}
	for q, want := range map[string]int{"&v=9": 410, "&v=0": 400, "&v=x": 400} {
		if code, _ := read(q); code != want {
			t.Fatalf("read %q = %d, want %d", q, code, want)
		}
	}
	if w := serve(handleFileVersions, "GET", "/runs/x/file/versions?path=no.md", id, nil, ""); w.Code != 404 {
		t.Fatalf("versions of nothing = %d", w.Code)
	}
}

func TestDeletedFileTakenBack(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	old := agent
	agent = ag
	defer func() { agent = old }()
	blobs := ag.blobs.(*memBlobs)
	id, _ := db.createRun("t", "", 0)
	other, _ := db.createRun("u", "", 0)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	f := upload(t, ag, id, "shot.png", "image/png", png)
	msg, err := db.q.Exec(`INSERT INTO messages (run_id, seq, role, content, created) VALUES (?, 1, 'user', 'look', 1)`, id)
	if err != nil {
		t.Fatal(err)
	}
	mid, _ := msg.LastInsertId()
	if _, err := db.q.Exec(`INSERT INTO message_files (msg_id, run_id, path) VALUES (?, ?, 'shot.png')`, mid, id); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"one", "two"} {
		if _, err := db.replPutFile(id, "a.txt", c, 0); err != nil {
			t.Fatal(err)
		}
	}
	del := func(path string) (undo string) {
		t.Helper()
		w := serve(handleFileDelete, "DELETE", "/runs/x/file?undo=1&path="+url.QueryEscape(path), id, nil, "")
		var out struct{ Undo string }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || out.Undo == "" {
			t.Fatalf("delete %s = %d %s", path, w.Code, w.Body)
		}
		return out.Undo
	}
	back := func(run int64, undo string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"undo": undo})
		return serve(handleFileRestore, "POST", "/runs/x/file/restore", run, body, "application/json")
	}
	shot, text := del("shot.png"), del("a.txt")
	if fs, _ := db.replFiles(id); len(fs) != 0 {
		t.Fatalf("still listed: %d", len(fs))
	}
	if len(db.messageFiles(id)) != 0 || blobs.objs[f.Blob] == nil {
		t.Fatal("a deleted file is off its message, its object kept to take back")
	}
	if w := back(other, shot); w.Code != 410 {
		t.Fatalf("from another conversation = %d %s", w.Code, w.Body)
	}
	for _, u := range []string{shot, text} {
		if w := back(id, u); w.Code != 200 {
			t.Fatalf("restore = %d %s", w.Code, w.Body)
		}
	}
	got, err := db.replFile(id, "shot.png")
	if err != nil || !got.Binary || got.Blob != f.Blob || got.Mime != "image/png" || got.SHA256 != f.SHA256 || got.Version != 1 {
		t.Fatalf("the picture as it was: %+v %v", got, err)
	}
	if mf := db.messageFiles(id); len(mf) != 1 {
		t.Fatalf("back on its message: %v", mf)
	}
	if a, err := db.replFile(id, "a.txt"); err != nil || a.Content != "two" || a.Version != 2 {
		t.Fatalf("the text as it was: %+v %v", a, err)
	}
	if v, err := db.fileVersion(id, "a.txt", 1); err != nil || v.Content != "one" {
		t.Fatalf("its earlier version: %+v %v", v, err)
	}
	if w := back(id, text); w.Code != 410 {
		t.Fatalf("a second time = %d", w.Code)
	}

	// another file at its path: said, neither lost
	text = del("a.txt")
	if _, err := db.replPutFile(id, "a.txt", "new", 0); err != nil {
		t.Fatal(err)
	}
	if w := back(id, text); w.Code != 409 || !strings.Contains(w.Body.String(), "another file") {
		t.Fatalf("over another = %d %s", w.Code, w.Body)
	}
	if a, _ := db.replFile(id, "a.txt"); a == nil || a.Content != "new" {
		t.Fatalf("the new one stands: %+v", a)
	}

	// not taken back in time: the object goes with it
	shot = del("shot.png")
	if _, err := db.q.Exec(`UPDATE repl_file_trash SET deleted=?`, time.Now().Add(-trashKeep-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if w := back(id, shot); w.Code != 410 {
		t.Fatalf("too late = %d", w.Code)
	}
	ag.sweepFileTrash()
	if blobs.objs[f.Blob] != nil {
		t.Fatal("the swept file's object stays")
	}
	var n int
	_ = db.q.QueryRow(`SELECT count(*) FROM repl_file_trash`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows left in the trash", n)
	}

	// the conversation deleted meanwhile: what it had put aside too
	g := upload(t, ag, id, "b.png", "image/png", png)
	del("b.png")
	if err := ag.deleteRunTree(id); err != nil {
		t.Fatal(err)
	}
	if blobs.objs[g.Blob] != nil {
		t.Fatal("a deleted conversation's trash keeps its object")
	}
}
