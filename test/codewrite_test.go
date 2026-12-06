//go:build integration

package test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// covers D285 — the tile window's editor on a real tile, through the
// shared daemon: a file read with its rev, written on that rev (on disk as
// sent, read back by GET /code/file with the new rev, a reload published
// as for a terminal's save), the file as committed at HEAD read beside it
// by confined git, a new file created with its directory, and a stale rev
// refused.
func TestCodeEditorWrite(t *testing.T) {
	const tile = "apps/edit-probe"
	tape := sharedDL().tape(t)
	if c, b := req(t, "POST", "/api/xbin/create", `{"path":"`+tile+`"}`); c != 200 {
		t.Fatalf("create: %d %s", c, firstN(b, 300))
	}
	tape.pastSetup(t, tile)

	type file struct {
		Path     string  `json:"path"`
		Content  *string `json:"content"`
		Rev      string  `json:"rev"`
		Writable bool    `json:"writable"`
		At       string  `json:"at"`
		Absent   bool    `json:"absent"`
		Refusal  string  `json:"refusal"`
		Size     int     `json:"size"`
	}
	read := func(rel, extra string) file {
		t.Helper()
		c, b := get(t, "/api/xbin/code/file?component="+url.QueryEscape(tile)+"&file="+url.QueryEscape(rel)+extra)
		var f file
		if c != 200 || json.Unmarshal([]byte(b), &f) != nil {
			t.Fatalf("GET %s%s: %d %s", rel, extra, c, firstN(b, 300))
		}
		return f
	}
	put := func(rel, content, base string) (int, file) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"content": content, "base": base})
		c, b := req(t, "PUT", "/api/xbin/code/file?component="+url.QueryEscape(tile)+"&file="+url.QueryEscape(rel), string(body))
		var f file
		_ = json.Unmarshal([]byte(b), &f)
		return c, f
	}

	before := read("index.html", "")
	if before.Content == nil || before.Rev == "" || !before.Writable {
		t.Fatalf("GET index.html: %+v", before)
	}
	// the ETag and a conditional read
	rq, _ := http.NewRequest("GET", baseURL+"/api/xbin/code/file?component="+url.QueryEscape(tile)+"&file=index.html", nil)
	rq.Header.Set("If-None-Match", `"`+before.Rev+`"`)
	if resp, err := http.DefaultClient.Do(rq); err != nil || resp.StatusCode != http.StatusNotModified || resp.Header.Get("ETag") != `"`+before.Rev+`"` {
		t.Errorf("If-None-Match: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}

	const next = "<!doctype html>\r\n<p>edited in the editor</p>\r\n"
	m := tape.mark()
	c, out := put("index.html", next, before.Rev)
	if c != 200 || out.Rev == "" || out.Size != len(next) {
		t.Fatalf("PUT: %d %+v", c, out)
	}
	if b, err := os.ReadFile(filepath.Join(ws, tile, "index.html")); err != nil || string(b) != next {
		t.Fatalf("on disk: %q %v", b, err)
	}
	if after := read("index.html", ""); after.Content == nil || *after.Content != next || after.Rev != out.Rev {
		t.Errorf("GET after the write: %+v, want the new bytes and rev %s", after, out.Rev)
	}
	// a save like a terminal's: the watcher publishes the tile's reload
	if _, ok := tape.wait(m, isEvent("reload", tile), 30*time.Second); !ok {
		t.Errorf("no reload for %s after the write: %s", tile, tape.describe(m, tile))
	}
	// the file as committed at HEAD: the scaffold's, not the edit
	if h := read("index.html", "&at=head"); h.At != "head" || h.Content == nil || *h.Content != *before.Content {
		t.Errorf("at=head: %+v, want the committed bytes %q", h, *before.Content)
	}

	// a stale rev: refused, nothing written
	if c, out := put("index.html", "stale", before.Rev); c != 409 || out.Refusal != "changed" {
		t.Errorf("a stale rev: %d %+v", c, out)
	}
	// a new file, its directory made
	if c, out := put("lib/util.js", "export const x = 1;\n", ""); c != 200 {
		t.Fatalf("create: %d %+v", c, out)
	}
	if b, err := os.ReadFile(filepath.Join(ws, tile, "lib", "util.js")); err != nil || string(b) != "export const x = 1;\n" {
		t.Errorf("the new file on disk: %q %v", b, err)
	}
	if h := read("lib/util.js", "&at=head"); !h.Absent {
		t.Errorf("a new file at HEAD: %+v, want absent", h)
	}
	if c, b := get(t, "/api/xbin/code/tree?component="+url.QueryEscape(tile)); c != 200 || !strings.Contains(b, `"lib/util.js"`) {
		t.Errorf("the tree after the create: %d %s", c, firstN(b, 300))
	}
}
