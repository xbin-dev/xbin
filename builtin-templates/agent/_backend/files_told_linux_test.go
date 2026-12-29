package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// What people and the agent are told of a file that isn't shown: whether it
// is the file's fault, and which.

// lostBlobs is a file store that isn't there, or (hangs) one that takes the
// question and says nothing until whoever asks has had enough: net/http
// answers with why their context ended then.
type lostBlobs struct {
	*memBlobs
	hangs bool
}

func (l lostBlobs) Get(ctx context.Context, path string) ([]byte, error) {
	err := errors.New("dial unix /run/xbin/gateway.sock: connect: no such file or directory")
	if l.hangs {
		<-ctx.Done()
		err = context.Cause(ctx)
	}
	return nil, fmt.Errorf("Get %q: %w", "http://xbin/api/xbin/blob/res/files/"+path, err)
}

func (l lostBlobs) Head(ctx context.Context, path string, _ int) ([]byte, error) {
	return l.Get(ctx, path)
}

func whyRefused(w *httptest.ResponseRecorder) string {
	var e struct{ Error string }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Error
}

func TestStoreIsLost(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	closeBooks(t)
	upload(t, ag, id, "b.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData/>`}))
	upload(t, ag, id, "w.docx", mimeDocx, docxOf(wdParaXML("", "words")))
	upload(t, ag, id, "r.pdf", mimePDF, tinyPDF("One"))
	upload(t, ag, id, "s.tif", "image/tiff", []byte("II*\x00"))
	upload(t, ag, id, "p.png", "image/png", tinyPNG(t, 4, 4))
	upload(t, ag, id, "old.log", "text/plain", []byte("Gr\xF6\xDFe\n"))
	ag.blobCache = newBlobCache(0)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	routes := func(all ...string) {
		t.Helper()
		for _, route := range all {
			w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/%s", id, route), nil)
			if w.Code != 502 || whyRefused(w) != "the file can't be loaded now" || w.Header().Get("ETag") != "" {
				t.Errorf("%s: %d %s %v", route, w.Code, w.Body.String(), w.Header())
			}
		}
	}
	tools := func(all ...string) {
		t.Helper()
		for _, c := range all {
			tool, path, _ := strings.Cut(c, " ")
			_, err := ag.runTool(context.Background(), run, Config{}, tool, map[string]any{"path": path, "page": 1})
			if err == nil || err.Error() != path+": the file can't be loaded now" {
				t.Errorf("%s: %v", c, err)
			}
		}
	}

	ag.blobs = lostBlobs{memBlobs: newMemBlobs()}
	routes("sheet?path=b.xlsx", "drawn?path=w.docx", "thumb?path=s.tif&fmt=auto", "thumb?path=p.png", "raw?path=p.png", "file?path=old.log", "dl/w.docx")
	tools("doc_read b.xlsx", "file_read w.docx", "file_read old.log")
	if n := strings.Count(logged.String(), "gateway.sock: connect: no such file"); n < 10 {
		t.Errorf("the log has %d of them:\n%s", n, logged.String())
	}
	if !testing.Short() {
		routes("pages?path=r.pdf", "page?path=r.pdf")
		tools("doc_read r.pdf", "doc_view r.pdf")
	}

	// one that hangs isn't the document's fault either, though its time to be read ends meanwhile
	ag.blobs = lostBlobs{newMemBlobs(), true}
	turns(t, docTurn{wait: 10 * time.Second, read: 50 * time.Millisecond}, docTurn{wait: 10 * time.Second, read: 50 * time.Millisecond, tool: true}, readFair)
	routes("sheet?path=b.xlsx", "drawn?path=w.docx", "thumb?path=s.tif")
	tools("doc_read b.xlsx", "file_read w.docx")
	// …nor where it was ended for somebody who waits
	ctx, end := context.WithCancelCause(context.Background())
	time.AfterFunc(20*time.Millisecond, func() { end(errDocSlow) })
	if _, err := ag.readBlob(ctx, "x"); err != errNotLoaded {
		t.Errorf("ended: %v", err)
	}
	// who has left is told nothing
	ctx, leave := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, leave)
	if _, err := ag.readBlob(ctx, "x"); err != context.Canceled {
		t.Errorf("left: %v", err)
	}
	if docRoom.taken != 0 {
		t.Errorf("%d bytes are taken", docRoom.taken)
	}
}
