package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/net/html/charset"
)

// A text that isn't UTF-8 is read as what it says, by people and by the
// agent, and nobody can save it as something else.
func TestTextsInOtherEncodings(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	in := func(page, s string) []byte {
		e, _ := charset.Lookup(page)
		out, err := e.NewEncoder().Bytes([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const polish, german = "Wyciąg z rachunku\nKwota: 1 234,56 zł\nŻółć\n", "Größe überschritten: 12,50 €\n"
	const page = `<!doctype html><meta http-equiv="Content-Type" content="text/html; charset=iso-8859-2"><p>Zażółć gęślą jaźń</p>`
	const xml = `<?xml version="1.0" encoding="iso-8859-2"?><a>świąteczna źrebica</a>`
	long := strings.Repeat("a long line in UTF-8, żółć\n", 4000)
	for _, c := range []struct {
		name, mime string
		data       []byte
		want       string
	}{
		{"wyciag.txt", "text/plain", in("windows-1250", polish), polish},
		{"umlaute.log", "text/x-log", in("windows-1252", german), german},
		{"brief.txt", "text/plain", append([]byte{0xFF, 0xFE}, utf16le(german)...), german},
		{"ascii.txt", "text/plain", utf16le("two bytes each,\nwithout a mark\n"), "two bytes each,\nwithout a mark\n"},
		{"page.html", "text/html", in("iso-8859-2", page), page},
		{"feed.xml", "application/xml", in("iso-8859-2", xml), xml},
		{"long.txt", "text/plain", []byte(long), long},
		{"plain.txt", "text/plain", []byte(polish), polish},
	} {
		f := upload(t, ag, id, c.name, c.mime, c.data)
		var got ReplFile
		w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/file?path=%s", id, c.name), nil)
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Content != c.want {
			t.Errorf("%s: %d %q, want %q", c.name, w.Code, clip(got.Content, 200), clip(c.want, 200))
		}
		out, err := ag.runTool(context.Background(), run, Config{}, "file_read", map[string]any{"path": c.name, "limit": 1})
		if first, _, _ := strings.Cut(c.want, "\n"); err != nil || !strings.HasPrefix(out, first) {
			t.Errorf("file_read %s: %q %v, want %q", c.name, clip(out, 200), err, first)
		}
		// what is typed in one that is UTF-8 is saved; the others stay the bytes they are
		w = callAs(t, mux, asAlice, "PUT", fmt.Sprintf("/runs/%d/file", id), map[string]any{"path": c.name, "content": "ż\n", "version": 1})
		_, edit := ag.runTool(context.Background(), run, Config{}, "file_edit", map[string]any{"path": c.name, "old_string": "ż", "new_string": "ź"})
		if editable := c.name == "plain.txt"; f.Binary == editable || (w.Code == 200) != editable || (edit == nil) != editable {
			t.Errorf("%s: kept as bytes %v, saved %d, edited %v", c.name, f.Binary, w.Code, edit)
		}
		if now, err := ag.db.replFile(id, c.name); err != nil {
			t.Fatal(err)
		} else if b, err := ag.fileBytes(context.Background(), now); f.Binary && (err != nil || !bytes.Equal(b, c.data)) {
			t.Errorf("%s was changed: %v", c.name, err)
		}
	}
	// a table is read so by the agent too, and what only calls itself a text isn't read as one
	upload(t, ag, id, "kwoty.csv", "text/csv", in("windows-1250", "Imię;Kwota\nŁukasz;12,50 zł\n"))
	for _, tool := range []string{"doc_read", "file_read"} {
		if out, err := ag.runTool(context.Background(), run, Config{}, tool, map[string]any{"path": "kwoty.csv"}); err != nil || !strings.Contains(out, "| Łukasz | 12,50 zł |") {
			t.Errorf("%s: %s %v", tool, out, err)
		}
	}
	// a few zeros make no other thing of a text: a log has them where the power went
	upload(t, ag, id, "crash.log", "text/x-log", []byte(strings.Repeat("\x00", 50_000)+"started again\nżółć\x00\n"))
	var shown ReplFile
	_ = json.Unmarshal(callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/file?path=crash.log", id), nil).Body.Bytes(), &shown)
	if out, err := ag.runTool(context.Background(), run, Config{}, "file_read", map[string]any{"path": "crash.log"}); err != nil || out != "started again\nżółć\n" || shown.Content != out {
		t.Errorf("file_read crash.log: %q %v; shown: %q", clip(out, 200), err, clip(shown.Content, 200))
	}
	// one by an older document's name is a text too
	for _, c := range [][3]string{{"django.pot", "text/x-gettext-translation-template", ""}, {"graph.dot", "text/vnd.graphviz", ""}, {"deck.pot", "application/octet-stream", "pptx"}, {"a.dot", "application/msword", "docx"}} {
		if k := docKind(c[0], c[1], nil); k != c[2] {
			t.Errorf("%s (%s) is a document of the kind %q", c[0], c[1], k)
		}
	}
	upload(t, ag, id, "zeros.txt", "text/plain", make([]byte, 100))
	upload(t, ag, id, "junk.txt", "text/plain", []byte("\x1F\x8B\x08\x00\x00\x00\x00\x00\x00\xFF\xCB\x48\xCD\xC9\xC9\x07\x00"))
	for _, name := range []string{"junk.txt", "zeros.txt"} {
		if out, err := ag.runTool(context.Background(), run, Config{}, "file_read", map[string]any{"path": name}); err != nil || !strings.Contains(out, "cannot be read as text") {
			t.Errorf("file_read %s: %q %v", name, out, err)
		}
	}
}
