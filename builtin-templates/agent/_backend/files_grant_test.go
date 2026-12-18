package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// childTool matches a subagent's turn whose last message is a tool result
// containing s.
func childTool(s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return isSubagent(r) && lastIs("tool", s)(r) }
}

// parentTool matches the root's turn whose last message is a tool result
// containing s.
func parentTool(s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return !isSubagent(r) && lastIs("tool", s)(r) }
}

// The owner's complaint (2026-12-17): in an Internal conversation that works
// in its session files, a subagent starts with a session filesystem of its
// own — the parent's files aren't there, and subagent_spawn has no way to
// hand them over. Here the parent gives docs/ read-only and the subagent
// reads docs/a.md.
func TestSubagentReadsTheFilesItWasGiven(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("go"), callTools(tc("w", "file_write", `{"path":"docs/a.md","content":"ALPHA CONTENT"}`))).once()
	f.on(parentTool("wrote docs/a.md"), callTools(tc("s", "subagent_spawn",
		`{"task":"summarise docs/a.md","files":[{"path":"docs/","mode":"ro"}]}`))).once()
	f.on(taskIs("summarise docs/a.md"), callTools(tc("r", "file_read", `{"path":"docs/a.md"}`))).once()
	f.on(childTool(""), say("summary: alpha"))
	f.on(parentTool("summary"), say("parent done"))
	id := newRun(t, ag, Config{Subagents: true, Class: classInternal}, "go")
	waitFor(t, "the parent's answer", func() bool { return strings.Contains(transcript(db, id), "parent done") })
	kid := childByTask(db, id, "summarise docs/a.md")
	if kid == nil {
		t.Fatal("no subagent was started")
	}
	if got := fullText(db, kid.ID); !strings.Contains(got, "ALPHA CONTENT") {
		t.Fatalf("the subagent could not read the file it was given:\n%s", got)
	}
}

// --- the rules, tool by tool (no model) ------------------------------------------------

// kidOf makes a subagent run of parent (running) given gs.
func kidOf(t *testing.T, db *DB, parent int64, gs ...fileGrant) int64 {
	t.Helper()
	id, err := db.createRunStatus("kid", "", parent, statusRunning)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&filePlan{grants: gs}).apply(db, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// toolOn runs one tool on run id with the default config.
func toolOn(t *testing.T, ag *Agent, id int64, name string, args map[string]any) (string, error) {
	t.Helper()
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	return ag.runTool(context.Background(), run, Config{}, name, args)
}

func mustOn(t *testing.T, ag *Agent, id int64, name string, args map[string]any) string {
	t.Helper()
	out, err := toolOn(t, ag, id, name, args)
	if err != nil {
		t.Fatalf("%s on #%d: %v", name, id, err)
	}
	return out
}

func refused(t *testing.T, what string, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: not refused", what)
	}
	for _, w := range wants {
		if !strings.Contains(err.Error(), w) {
			t.Fatalf("%s: the refusal %q doesn't say %q", what, err, w)
		}
	}
}

// Shared read-only and read-write: the same key is the same row on both
// sides; what isn't named isn't there; a write under a read-only path is
// refused with where it may write; a write of its own stays its own.
func TestSharedPathsReadWriteAndRefuse(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	p, _ := db.createRun("parent", "", 0)
	for k, v := range map[string]string{"docs/a.md": "A", "docs/b.md": "B", "secret.md": "S", "out/old.md": "O"} {
		if _, err := db.replPutFile(p, k, v, 0); err != nil {
			t.Fatal(err)
		}
	}
	kid := kidOf(t, db, p, fileGrant{Path: "docs", Mode: grantRO, Owner: p, Dir: true}, fileGrant{Path: "out", Mode: grantRW, Owner: p, Dir: true})

	if out := mustOn(t, ag, kid, "file_read", map[string]any{"path": "docs/a.md"}); out != "A" {
		t.Fatalf("read of a shared file: %q", out)
	}
	list := mustOn(t, ag, kid, "file_list", nil)
	mustContain(t, "file_list", list, "docs/a.md", "docs/b.md", "out/old.md")
	if strings.Contains(list, "secret.md") {
		t.Fatalf("a path it wasn't given is listed:\n%s", list)
	}
	_, err := toolOn(t, ag, kid, "file_read", map[string]any{"path": "secret.md"})
	refused(t, "reading what wasn't given", err, "no such file", "docs/ read-only", "out/ read-write", "nothing else of theirs is visible")

	_, err = toolOn(t, ag, kid, "file_write", map[string]any{"path": "docs/a.md", "content": "changed"})
	refused(t, "a write under a read-only path", err, "docs/a.md is read-only", "under out/", "outside docs/")
	_, err = toolOn(t, ag, kid, "file_edit", map[string]any{"path": "docs/a.md", "old_string": "A", "new_string": "Z"})
	refused(t, "an edit under a read-only path", err, "read-only")
	if f, _ := db.replFile(p, "docs/a.md"); f.Content != "A" {
		t.Fatalf("the parent's read-only file changed: %q", f.Content)
	}

	mustOn(t, ag, kid, "file_write", map[string]any{"path": "out/report.md", "content": "REPORT"})
	f, err := db.replFile(p, "out/report.md")
	if err != nil || f.Content != "REPORT" {
		t.Fatalf("the parent doesn't see the subagent's write at once: %v %v", f, err)
	}
	if w := f.Source.words(); !strings.Contains(w, fmt.Sprintf("subagent #%d", kid)) {
		t.Fatalf("the version doesn't say which subagent wrote it: %q", w)
	}
	mustOn(t, ag, kid, "file_edit", map[string]any{"path": "out/report.md", "old_string": "REPORT", "new_string": "REPORT v2"})
	if f, _ := db.replFile(p, "out/report.md"); f.Content != "REPORT v2" || f.Version != 2 {
		t.Fatalf("an edit of a shared file: %+v", f)
	}

	mustOn(t, ag, kid, "file_write", map[string]any{"path": "scratch.md", "content": "mine"})
	if _, err := db.replFile(p, "scratch.md"); err == nil {
		t.Fatal("a write outside what it was given landed in the parent's files")
	}
	if f, err := db.replFileAt(kid, "scratch.md"); err != nil || f.Content != "mine" {
		t.Fatalf("its own file: %v %v", f, err)
	}
	if _, err := db.replFileAt(kid, "out/report.md"); err == nil {
		t.Fatal("a shared write left a row of the subagent's own")
	}
	// the footer marks what is the parent's
	mustContain(t, "the file index", db.replFileIndex(kid), "docs/a.md (1 B, parent's, read-only)", "out/report.md (9 B, parent's, read-write)", "scratch.md (4 B)")
}

// A copy is a snapshot: later changes on either side stay there.
func TestCopiedFilesAreASnapshot(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	p, _ := db.createRun("parent", "", 0)
	_, _ = db.replPutFile(p, "notes.md", "v1", 0)
	png := tinyPNG(t, 3, 3)
	pic, _, _, err := ag.putFileData(context.Background(), p, "pics/a.png", png, "image/png", nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ag.planFiles(context.Background(), p, []giveEntry{{path: "notes.md", mode: grantCopy}, {path: "pics", mode: grantCopy}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	kid, _ := db.createRunStatus("kid", "", p, statusRunning)
	if err := plan.apply(db, kid); err != nil {
		t.Fatal(err)
	}
	if got := plan.words(true); !strings.Contains(got, "copied into your own files (2)") {
		t.Fatalf("the subagent's note: %q", got)
	}
	mustOn(t, ag, kid, "file_write", map[string]any{"path": "notes.md", "content": "kid's"})
	_, _ = db.replPutFile(p, "notes.md", "parent's v2", 0)
	if f, _ := db.replFile(p, "notes.md"); f.Content != "parent's v2" {
		t.Fatalf("parent's: %q", f.Content)
	}
	if f, _ := db.replFile(kid, "notes.md"); f.Content != "kid's" {
		t.Fatalf("kid's: %q", f.Content)
	}
	kp, err := db.replFile(kid, pic.Path)
	if err != nil || !kp.Binary || kp.Blob == pic.Blob || kp.SHA256 != pic.SHA256 {
		t.Fatalf("a binary copy has an object of its own with the same bytes: %+v (parent's %s)", kp, pic.Blob)
	}
	if b, err := ag.readBlob(context.Background(), kp.Blob); err != nil || !bytes.Equal(b, png) {
		t.Fatalf("the copy's bytes: %v", err)
	}
	// deleting the parent's original leaves the copy whole
	mustOn(t, ag, p, "js_eval", map[string]any{"code": fmt.Sprintf("files.delete(%q)", pic.Path)})
	if _, err := ag.blobs.Get(context.Background(), kp.Blob); err != nil {
		t.Fatalf("the copy's object went with the original: %v", err)
	}
}

// A binary file shared read-only is the parent's object: referenced, never
// duplicated; file_view and the REPL read it through the grant.
func TestSharedBinaryIsReferenced(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	p, _ := db.createRun("parent", "", 0)
	png := tinyPNG(t, 3, 3)
	pic, _, _, err := ag.putFileData(context.Background(), p, "pics/a.png", png, "image/png", nil)
	if err != nil {
		t.Fatal(err)
	}
	kid := kidOf(t, db, p, fileGrant{Path: "pics", Mode: grantRO, Owner: p, Dir: true})
	f, err := db.replFile(kid, pic.Path)
	if err != nil || f.Blob != pic.Blob || f.Access != grantRO {
		t.Fatalf("the shared file: %+v %v", f, err)
	}
	mb := ag.blobs.(*memBlobs)
	mb.mu.Lock()
	n := len(mb.objs)
	mb.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d objects after a share, want 1", n)
	}
	out := mustOn(t, ag, kid, "js_eval", map[string]any{"code": fmt.Sprintf("files.readBytes(%q).length", pic.Path)})
	mustContain(t, "the REPL's read", out, fmt.Sprint(len(png)))
	out, err = toolOn(t, ag, kid, "js_eval", map[string]any{"code": "files.write('pics/b.txt', 'x')"})
	if err == nil {
		mustContain(t, "the REPL's write under a read-only path", out, "read-only")
	}
	if _, err := db.replFile(p, "pics/b.txt"); err == nil {
		t.Fatal("the REPL wrote under a read-only path")
	}
}

// Path arguments are session keys, normalized; anything else is refused
// with words that teach.
func TestGivePathsAreSessionKeys(t *testing.T) {
	ok := []struct {
		in   any
		want []giveEntry
	}{
		{[]any{map[string]any{"path": "docs/", "mode": "ro"}}, []giveEntry{{path: "docs", mode: grantRO, dir: true}}},
		{[]any{map[string]any{"path": "./out/", "mode": "RW"}}, []giveEntry{{path: "out", mode: grantRW, dir: true}}},
		{[]any{map[string]any{"path": "session:a.md", "mode": "copy"}}, []giveEntry{{path: "a.md", mode: grantCopy}}},
		{[]any{"docs/a.md"}, []giveEntry{{path: "docs/a.md", mode: grantRO}}},
		{map[string]any{"out/": "rw", "docs/": "ro"}, []giveEntry{{path: "docs", mode: grantRO, dir: true}, {path: "out", mode: grantRW, dir: true}}},
		{[]any{map[string]any{"path": "docs"}}, []giveEntry{{path: "docs", mode: grantRO}}},
	}
	for _, c := range ok {
		got, err := parseGive(c.in, false)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Fatalf("parseGive(%v) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	bad := []struct {
		in   any
		sbx  bool
		want string
	}{
		{[]any{map[string]any{"path": "../x", "mode": "ro"}}, false, "no '..'"},
		{[]any{map[string]any{"path": "docs/../secret.md", "mode": "ro"}}, false, "no '..'"},
		{[]any{map[string]any{"path": "/etc/passwd", "mode": "ro"}}, false, "no leading /"},
		{[]any{map[string]any{"path": "/work/a.md", "mode": "ro"}}, true, "a sandbox path"},
		{[]any{map[string]any{"path": "~/a.md", "mode": "ro"}}, false, "no leading /"},
		{[]any{map[string]any{"path": "/", "mode": "ro"}}, false, "no leading /"},
		{[]any{map[string]any{"path": ".", "mode": "ro"}}, false, "not all of your session files"},
		{[]any{map[string]any{"path": "a b.md", "mode": "ro"}}, false, "bad path"},
		{[]any{map[string]any{"path": "docs/", "mode": "share"}}, false, `mode is "ro"`},
		{[]any{map[string]any{"path": "docs/", "mode": "ro"}, map[string]any{"path": "docs", "mode": "rw"}}, false, "named twice"},
		{[]any{map[string]any{"path": "docs/", "mode": "ro"}, map[string]any{"path": "docs/a.md", "mode": "copy"}}, false, "a copy and another entry"},
		{"x", false, ""}, // a bare string is one read-only entry: fine
		{42, false, "files is a list"},
	}
	for _, c := range bad {
		_, err := parseGive(c.in, c.sbx)
		if c.want == "" {
			if err != nil {
				t.Fatalf("parseGive(%v): %v", c.in, err)
			}
			continue
		}
		refused(t, fmt.Sprint(c.in), err, c.want)
	}
}

// Nesting only narrows: a path a subagent was given read-only can't become
// read-write further down; what it passes on resolves to the run that
// really has the files.
func TestNestedGrantsOnlyNarrow(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	ctx := context.Background()
	p, _ := db.createRun("parent", "", 0)
	_, _ = db.replPutFile(p, "docs/a.md", "A", 0)
	_, _ = db.replPutFile(p, "docs/sub/b.md", "B", 0)
	kid := kidOf(t, db, p, fileGrant{Path: "docs", Mode: grantRO, Owner: p, Dir: true}, fileGrant{Path: "out", Mode: grantRW, Owner: p, Dir: true})
	_, _ = db.replPutFile(kid, "own.md", "kid's own", 0)

	_, err := ag.planFiles(ctx, kid, []giveEntry{{path: "docs", mode: grantRW}}, nil)
	refused(t, "passing read-only on as read-write", err, "read-only for you", `not "rw"`)
	_, err = ag.planFiles(ctx, kid, []giveEntry{{path: "docs/sub", mode: grantRW}}, nil)
	refused(t, "passing a folder under a read-only one as read-write", err, "read-only for you")
	_, err = ag.planFiles(ctx, kid, []giveEntry{{path: "secret.md", mode: grantRO}}, nil)
	refused(t, "passing what it doesn't see", err, "you have no file or folder secret.md")

	plan, err := ag.planFiles(ctx, kid, []giveEntry{{path: "docs/sub", mode: grantRO}, {path: "out/part", mode: grantRW}, {path: "own.md", mode: grantRO}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	gk, _ := db.createRunStatus("grandkid", "", kid, statusRunning)
	if err := plan.apply(db, gk); err != nil {
		t.Fatal(err)
	}
	owners := map[string]int64{}
	for _, g := range db.fileGrants(gk) {
		owners[g.Path] = g.Owner
	}
	if owners["docs/sub"] != p || owners["out/part"] != p || owners["own.md"] != kid {
		t.Fatalf("owners: %v (parent #%d, kid #%d)", owners, p, kid)
	}
	if out := mustOn(t, ag, gk, "file_read", map[string]any{"path": "docs/sub/b.md"}); out != "B" {
		t.Fatalf("the grandchild's read: %q", out)
	}
	if _, err := toolOn(t, ag, gk, "file_read", map[string]any{"path": "docs/a.md"}); err == nil {
		t.Fatal("the grandchild sees more than it was given")
	}
	_, err = toolOn(t, ag, gk, "file_write", map[string]any{"path": "own.md", "content": "x"})
	refused(t, "writing a read-only file of its parent's own", err, "read-only")
	mustOn(t, ag, gk, "file_write", map[string]any{"path": "out/part/r.md", "content": "deep"})
	if f, err := db.replFile(p, "out/part/r.md"); err != nil || f.Content != "deep" {
		t.Fatalf("the root doesn't see the grandchild's write: %v %v", f, err)
	}

	// a folder holding the giver's own grants passes them on narrowed
	plan, err = ag.planFiles(ctx, kid, []giveEntry{{path: "docs", mode: grantRO}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range plan.grants {
		if g.Mode != grantRO || g.Owner != p {
			t.Fatalf("passed on: %+v", plan.grants)
		}
	}
}

// One writer at a time: a path given read-write is the subagent's while it
// is live — the parent's write and an overlapping grant are refused, saying
// who holds it — and free again once it ends (or is cancelled).
func TestOneWriterAtATime(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	ctx := context.Background()
	p, _ := db.createRunStatus("parent", "", 0, statusAwait)
	_, _ = db.replPutFile(p, "out/seed.md", "seed", 0)
	kid := kidOf(t, db, p, fileGrant{Path: "out", Mode: grantRW, Owner: p, Dir: true})

	_, err := toolOn(t, ag, p, "file_write", map[string]any{"path": "out/r.md", "content": "parent's"})
	refused(t, "the parent writing under a lent path", err, fmt.Sprintf("your subagent #%d", kid), "out/ read-write", "subagent_wait")
	_, err = db.replPutFile(p, "out/r.md", "a person's edit", 0)
	refused(t, "an edit through the files route", err, "being written")
	mustOn(t, ag, p, "file_write", map[string]any{"path": "elsewhere.md", "content": "fine"})

	for _, e := range []giveEntry{{path: "out", mode: grantRW}, {path: "out/x", mode: grantRW}} {
		_, err = ag.planFiles(ctx, p, []giveEntry{e}, nil)
		refused(t, "an overlapping read-write grant", err, fmt.Sprintf("subagent #%d", kid), "still working", "after:[")
	}
	if _, err := ag.planFiles(ctx, p, []giveEntry{{path: "out", mode: grantRO}}, nil); err != nil {
		t.Fatalf("reading what another writes: %v", err)
	}
	if _, err := ag.planFiles(ctx, p, []giveEntry{{path: "elsewhere.md", mode: grantRW}}, nil); err != nil {
		t.Fatalf("a disjoint read-write grant: %v", err)
	}
	kr, _ := db.getRun(kid)
	if _, err := ag.planFiles(ctx, p, []giveEntry{{path: "out", mode: grantRW}}, []*Run{kr}); err != nil {
		t.Fatalf("a grant that starts after the holder: %v", err)
	}
	// a sibling given the same path (it waited on deps) is refused while #kid writes
	sib := kidOf(t, db, p, fileGrant{Path: "out", Mode: grantRW, Owner: p, Dir: true})
	_, err = toolOn(t, ag, sib, "file_write", map[string]any{"path": "out/r.md", "content": "sibling's"})
	refused(t, "a sibling's write", err, fmt.Sprintf("subagent #%d", kid), "two runs never write the same files")
	_, _ = db.q.Exec(`UPDATE runs SET status=? WHERE id=?`, statusDone, sib)

	mustOn(t, ag, kid, "file_write", map[string]any{"path": "out/r.md", "content": "kid's"})
	_, _ = db.q.Exec(`UPDATE runs SET status=? WHERE id=?`, statusCanceled, kid)
	mustOn(t, ag, p, "file_write", map[string]any{"path": "out/r.md", "content": "parent's after"})
	if f, _ := db.replFile(p, "out/r.md"); f.Content != "parent's after" || f.Version != 2 {
		t.Fatalf("after the holder ended: %+v", f)
	}
	if v, err := db.fileVersion(kid, "out/r.md", 1); err != nil || v.Content != "kid's" {
		t.Fatalf("the cancelled subagent's version is kept: %+v %v", v, err)
	}
}

// Copies over the limits are refused whole, pointing at read-only sharing.
func TestCopyLimits(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	p, _ := db.createRun("parent", "", 0)
	for i := 0; i < maxCopyFiles+1; i++ {
		_, _ = db.replPutFile(p, fmt.Sprintf("many/f%02d.md", i), "x", 0)
	}
	_, err := ag.planFiles(context.Background(), p, []giveEntry{{path: "many", mode: grantCopy}}, nil)
	refused(t, "a copy of too many files", err, "over what one spawn copies", `"mode": "ro"`)
	if _, err := ag.planFiles(context.Background(), p, []giveEntry{{path: "many", mode: grantRO}}, nil); err != nil {
		t.Fatalf("sharing them instead: %v", err)
	}
	big := bytes.Repeat([]byte{0xff}, 40<<20)
	for _, k := range []string{"big/a.bin", "big/b.bin"} {
		if _, _, _, err := ag.putFileData(context.Background(), p, k, big, "application/octet-stream", nil); err != nil {
			t.Fatal(err)
		}
	}
	mb := ag.blobs.(*memBlobs)
	mb.mu.Lock()
	before := len(mb.objs)
	mb.mu.Unlock()
	_, err = ag.planFiles(context.Background(), p, []giveEntry{{path: "big", mode: grantCopy}}, nil)
	refused(t, "a copy of too many bytes", err, "64 MiB of attachments")
	mb.mu.Lock()
	after := len(mb.objs)
	mb.mu.Unlock()
	if after != before {
		t.Fatalf("a refused copy left %d object(s) behind", after-before)
	}
}

// A subagent's link to a shared file opens for the person: the file routes
// on the subagent's run resolve the grant (its render, its downloads) and
// keep the conversation's access rules.
func TestSharedFileRoutesOnTheSubagent(t *testing.T) {
	ag, mux := accessFixture(t)
	db := ag.db
	p := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	_, _ = db.replPutFile(p, "docs/a.md", "A", 0)
	kid := kidOf(t, db, p, fileGrant{Path: "docs", Mode: grantRO, Owner: p, Dir: true}, fileGrant{Path: "out", Mode: grantRW, Owner: p, Dir: true})
	mustOn(t, ag, kid, "file_write", map[string]any{"path": "out/report.html", "content": `<p>see <a href="../docs/a.md">a</a></p>`})
	out := mustOn(t, ag, kid, "render_html", map[string]any{"path": "out/report.html"})
	mustContain(t, "render_html in the subagent", out, "rendered out/report.html")
	d := renderStep(t, db, kid)
	if !reflect.DeepEqual(linksOf(d), map[string]string{"../docs/a.md": "docs/a.md"}) {
		t.Fatalf("the report's links: %v", d)
	}
	for _, u := range []string{
		fmt.Sprintf("/runs/%d/file?path=out/report.html", kid),
		fmt.Sprintf("/runs/%d/dl/docs/a.md", kid),
		fmt.Sprintf("/runs/%d/dl/out/report.html", p),
	} {
		if w := callAs(t, mux, asAlice, "GET", u, nil); w.Code != 200 {
			t.Fatalf("GET %s: %d %s", u, w.Code, w.Body)
		}
		if w := callAs(t, mux, asBob, "GET", u, nil); w.Code == 200 {
			t.Fatalf("GET %s as someone else: %d", u, w.Code)
		}
	}
	w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/files", kid), nil)
	var fs []ReplFile
	_ = json.Unmarshal(w.Body.Bytes(), &fs)
	acc := map[string]string{}
	for _, f := range fs {
		acc[f.Path] = f.Access
	}
	if acc["docs/a.md"] != grantRO || acc["out/report.html"] != grantRW {
		t.Fatalf("the subagent's file list: %v", acc)
	}
}

// The spawn end to end: the parent gives docs/ read-only and out/
// read-write; the subagent is told so, writes its report into out/, and the
// parent reads it there; the link says what it was given.
func TestSpawnGivesAndTheParentReadsTheReport(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("go"), callTools(tc("w", "file_write", `{"path":"docs/a.md","content":"ALPHA"}`))).once()
	f.on(parentTool("wrote docs/a.md"), callTools(tc("s", "subagent_spawn",
		`{"task":"write the report","files":[{"path":"docs/","mode":"ro"},{"path":"out/","mode":"rw"}]}`))).once()
	f.on(taskIs("write the report"), callTools(tc("r", "file_write", `{"path":"out/report.md","content":"REPORT OF ALPHA"}`))).once()
	f.on(childTool("wrote out/report.md"), say("the report is in out/report.md"))
	f.on(parentTool("the report is in"), callTools(tc("r2", "file_read", `{"path":"out/report.md"}`))).once()
	f.on(parentTool("REPORT OF ALPHA"), say("parent done"))
	id := newRun(t, ag, Config{Subagents: true, Class: classInternal}, "go")
	waitFor(t, "the parent's answer", func() bool { return strings.Contains(transcript(db, id), "parent done") })
	kid := childByTask(db, id, "write the report")
	task := fullText(db, kid.ID)
	mustContain(t, "the subagent's task", task, "read-only, your parent's: docs/", "read-write, your parent's", "out/")
	l := db.latestLink(kid.ID)
	v := ag.eng.linkView(l)
	gs, _ := v["files"].([]fileGrant)
	if len(gs) != 2 || gs[0].shown() != "docs/" || gs[1].Mode != grantRW {
		t.Fatalf("the link's files: %+v", v["files"])
	}
	assertTranscriptValid(t, db, id)
}

// A cancelled subagent holds nothing: the parent writes its out/ again, and
// the whole versions it wrote are there.
func TestCancelledSubagentReleasesItsPath(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("go"), callTools(tc("s", "subagent_spawn", `{"task":"draft","wait":false,"files":[{"path":"out/","mode":"rw"}]}`))).once()
	f.on(taskIs("draft"), callTools(tc("w", "file_write", `{"path":"out/d.md","content":"DRAFT"}`))).once()
	f.on(childTool("wrote out/d.md"), say("never")).block("kid")
	var kid int64
	// the parent's write comes after the child's: its own next step came
	// first on a loaded machine, and the child never wrote
	f.on(parentTool("started subagent"), func(r LLMRequest) (LLMReply, error) {
		kid = children(db, r.Run)[0].ID
		return callTools(tc("w1", "file_write", `{"path":"out/d.md","content":"PARENT"}`))(r)
	}).block("drafted").once()
	f.on(parentTool("being written by your subagent"), func(r LLMRequest) (LLMReply, error) {
		return callTools(tc("c", "subagent_cancel", fmt.Sprintf(`{"ids":[%d]}`, kid)))(r)
	}).once()
	f.on(func(r LLMRequest) bool {
		return parentTool("stopped")(r) || (!isSubagent(r) && lastUser("(cancelled)")(r))
	},
		callTools(tc("w2", "file_write", `{"path":"out/d.md","content":"PARENT"}`))).once()
	// (the cancelled child's notice may come before or after that write: either way the turn ends)
	f.on(func(r LLMRequest) bool { return !isSubagent(r) }, say("parent done"))
	id := newRun(t, ag, Config{Subagents: true, Class: classInternal}, "go")
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(fullText(db, id))
		}
	})
	waitFor(t, "the child's write", func() bool { fl, err := db.replFile(id, "out/d.md"); return err == nil && fl.Content == "DRAFT" })
	f.release("drafted")
	waitFor(t, "the parent's write after the cancel", func() bool {
		fl, err := db.replFile(id, "out/d.md")
		return err == nil && fl.Content == "PARENT" && statusOf(db, id) == statusIdle
	})
	f.release("kid")
	got := fullText(db, id)
	mustContain(t, "the parent's transcript", got, "being written by your subagent", "stopped #", "wrote out/d.md")
	if fl, _ := db.replFile(id, "out/d.md"); fl.Content != "PARENT" || fl.Version != 2 {
		t.Fatalf("out/d.md: %+v", fl)
	}
	assertTranscriptValid(t, db, id)
}

// subagent_cancel answers "stopped" once the subagent has stopped — its
// turn over, the path it was given free — so the parent's next write goes
// through. This child is slow to stop: its model call ignores the cancel
// until the test lets it go, as a starved actor's pass comes late. Before,
// the cancel answered at once and the parent's write right after
// "stopped" was refused: "still working".
func TestCancelledSubagentStoppedBeforeTheAnswer(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	slow := make(chan struct{})
	f.on(lastUser("go"), callTools(tc("s", "subagent_spawn", `{"task":"draft","wait":false,"files":[{"path":"out/","mode":"rw"}]}`))).once()
	f.on(taskIs("draft"), func(r LLMRequest) (LLMReply, error) { <-slow; return LLMReply{}, context.Canceled }).once()
	f.on(parentTool("started subagent"), func(r LLMRequest) (LLMReply, error) {
		return callTools(tc("c", "subagent_cancel", fmt.Sprintf(`{"ids":[%d]}`, children(db, r.Run)[0].ID)))(r)
	}).once()
	// (the cancelled child's notice may come before the parent's next step)
	f.on(func(r LLMRequest) bool {
		return parentTool("stopped")(r) || parentTool("still stopping")(r) || (!isSubagent(r) && lastUser("(cancelled)")(r))
	}, callTools(tc("w", "file_write", `{"path":"out/d.md","content":"PARENT"}`))).once()
	f.on(func(r LLMRequest) bool { return !isSubagent(r) }, say("parent done"))
	id := newRun(t, ag, Config{Subagents: true, Class: classInternal}, "go")
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(fullText(db, id))
		}
	})
	// the child goes on once the parent waits for its stop, or (as before
	// the fix) once the parent's write has been tried
	waitFor(t, "the parent waiting for the stop, or writing", func() bool {
		var row int64
		_ = db.q.QueryRow(`SELECT coalesce(max(i.id), 0) FROM inbox i JOIN runs r ON r.id = i.run_id WHERE r.parent_id=? AND i.kind=?`, id, inboxCancel).Scan(&row)
		ag.eng.mu.Lock()
		waits := len(ag.eng.delivery[row])
		ag.eng.mu.Unlock()
		return (row != 0 && waits > 0) || strings.Contains(fullText(db, id), "out/d.md")
	})
	close(slow)
	waitFor(t, "the parent's turn to end", func() bool { return strings.Contains(transcript(db, id), "parent done") })
	got := fullText(db, id)
	if strings.Contains(got, "being written by your subagent") || !strings.Contains(got, "wrote out/d.md") {
		t.Fatalf("the parent's write after the cancel was refused:\n%s", got)
	}
	if !strings.Contains(got, "stopped #") || strings.Contains(got, "still stopping") {
		t.Fatalf("the cancel's answer:\n%s", got)
	}
	if k := children(db, id)[0]; statusOf(db, k.ID) != statusCanceled {
		t.Fatalf("the child: %s", statusOf(db, k.ID))
	}
	assertTranscriptValid(t, db, id)
}

// A coding agent spawned as a subagent works on the sandbox's files and has
// no session-file tools: files is refused there, with the way to hand it
// files. The spawn still offers files (for a subagent of our own engine).
func TestCodingAgentIsNotGivenSessionFiles(t *testing.T) {
	ag, mux, box := harnessFixture(t, false)
	f := fakeOf(ag)
	f.on(turnOnly(lastIs("user", "harness files")), callTools(tc("c1", "subagent_spawn",
		`{"task":"perm","harness":"fake","files":[{"path":"docs/","mode":"ro"}]}`))).once()
	f.on(turnOnly(lastIs("tool", "")), say("ok"))
	parent := codingParent(t, mux, box, "harness files")
	waitFor(t, "the refusal", func() bool {
		return strings.Contains(fullText(ag.db, parent.ID), "a coding agent works on the sandbox's files") && statusOf(ag.db, parent.ID) == statusIdle
	})
	if n := len(children(ag.db, parent.ID)); n != 0 {
		t.Fatalf("%d children started", n)
	}
	mustContain(t, "the refusal", fullText(ag.db, parent.ID), "sandbox_upload")
	if props := spawnSpec(turnsOf(f, parent.ID)[0].Tools); props["files"] == nil {
		t.Fatalf("a coding parent's spawn doesn't offer files: %v", props)
	}
}
