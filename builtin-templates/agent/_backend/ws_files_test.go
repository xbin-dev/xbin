package main

// Session files (D379): the three tools and their refusals, what
// plan_propose keeps unasked, plan_propose {from} and tile_call
// {body_from}, when a file goes, and what may land in between. The clock is
// the files' own (wsSessFileClock), driven here; nothing sleeps.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// driveFileClock sets the files' clock to a fixed time for the test; → a
// func that moves it on by d.
func driveFileClock(t *testing.T) func(d time.Duration) {
	t.Helper()
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC).UnixMilli()
	wsSessFileClock.Store(now)
	t.Cleanup(func() { wsSessFileClock.Store(0) })
	return func(d time.Duration) { now += d.Milliseconds(); wsSessFileClock.Store(now) }
}

func notesLine(name string) map[string]any {
	return map[string]any{"kind": "tile.create", "args": map[string]any{"template": "starter", "name": name}, "why": "a place for " + name}
}

func startLine(tile, goal string) map[string]any {
	return map[string]any{"kind": "agent.start", "args": map[string]any{"tile": tile, "goal": goal, "done_when": "the page lists notes"}, "why": "its tile agent builds it"}
}

func planArgs(title string, dry bool, lines ...map[string]any) map[string]any {
	changes := make([]any, len(lines))
	for i, l := range lines {
		changes[i] = l
	}
	return map[string]any{"title": title, "dry_run": dry, "changes": changes}
}

// fileRows are run's session files as kept: "<name>:<request>" each, by name.
func fileRows(t *testing.T, fx *wsFix, run int64) string {
	t.Helper()
	rows, err := fx.ag.db.q.Query(`SELECT name, request_id FROM ws_files WHERE run_id=? ORDER BY name`, run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		var req int64
		_ = rows.Scan(&name, &req)
		out = append(out, fmt.Sprintf("%s:%d", name, req))
	}
	return strings.Join(out, " ")
}

// fileText is run's file name as kept.
func fileText(t *testing.T, fx *wsFix, run int64, name string) string {
	t.Helper()
	var text string
	if err := fx.ag.db.q.QueryRow(`SELECT text FROM ws_files WHERE run_id=? AND name=?`, run, name).Scan(&text); err != nil {
		t.Fatalf("file %s: %v", name, err)
	}
	return text
}

// --- the tools ---------------------------------------------------------------------

// file_write makes and replaces, file_edit replaces an exact piece (and
// says of a .json file whether it is still JSON, and where it breaks),
// file_read reads one or lists them all — and each refuses in words what it
// can't do, changing nothing.
func TestWsSessFileTools(t *testing.T) {
	tick := driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	write := func(name, text string) string {
		t.Helper()
		return fx.tool(t, s, "file_write", map[string]any{"name": name, "text": text})
	}
	edit := func(name, old, nw string, all bool) string {
		t.Helper()
		return fx.tool(t, s, "file_edit", map[string]any{"name": name, "old": old, "new": nw, "all": all})
	}

	// names, and the size of one file
	for name, want := range map[string]string{
		"Plan.json":             `name "Plan.json": lowercase letters, digits, '.', '_' and '-', starting with a letter or digit, at most 64 (plan.json, brief-crm.md)`,
		"../plan.json":          `name "../plan.json": lowercase letters`,
		".hidden":               `name ".hidden": lowercase letters`,
		"a b.md":                `name "a b.md": lowercase letters`,
		"":                      "name: the file's name (plan.json, brief-crm.md)",
		strings.Repeat("a", 65): "at most 64",
	} {
		if got := write(name, "x"); !strings.Contains(got, "error: "+want) && !strings.Contains(got, want) {
			t.Errorf("a file called %q: %s", name, got)
		}
	}
	if got := write(strings.Repeat("a", 64), "x"); !strings.HasPrefix(got, "Wrote "+strings.Repeat("a", 64)+", a new session file (1 B).") {
		t.Fatalf("a name of 64: %s", got)
	}
	if got := fx.tool(t, s, "file_write", map[string]any{"name": "x.md"}); got != "error: text: the whole file, as a string" {
		t.Fatalf("no text: %s", got)
	}
	if got := write("big.md", strings.Repeat("x", wsSessFileBytes+1)); !strings.Contains(got, "a session file holds at most 256 KiB: nothing was written") {
		t.Fatalf("a file over 256 KiB: %s", got)
	}
	if got := write("big.md", strings.Repeat("x", wsSessFileBytes)); !strings.HasPrefix(got, "Wrote big.md") {
		t.Fatalf("a file of 256 KiB: %s", got)
	}

	// write, replace
	if got := write("brief.md", "one\ntwo\none\n"); got != "Wrote brief.md, a new session file (12 B)." {
		t.Fatalf("a new file: %s", got)
	}
	if got := write("brief.md", "one\ntwo\none\nthree\n"); got != "Replaced brief.md (18 B; it was 12 B)." {
		t.Fatalf("a file replaced: %s", got)
	}
	if got := write("body.json", `{"a": 1,}`); got != `Wrote body.json, a new session file (9 B). It is not valid JSON: line 1, column 9: invalid character '}' looking for beginning of object key string (the line: {"a": 1,}) — mend it with file_edit.` {
		t.Fatalf("a JSON file that isn't: %s", got)
	}

	// edit: the JSON it is, it was
	mustContain(t, "mended", edit("body.json", "1,}", "1}", false), "Changed body.json: 1 replacement (now 8 B). It is valid JSON now.")
	mustContain(t, "still JSON", edit("body.json", `"a"`, `"b"`, false), "Changed body.json: 1 replacement (now 8 B). It is still valid JSON.")
	mustContain(t, "broken", edit("body.json", "}", "", false), "It is no longer valid JSON: line 1, column 7: unexpected end of JSON input (the line: {\"b\": 1) — mend it with file_edit.")
	mustContain(t, "not yet", edit("body.json", "1", "1,", false), `It is not valid JSON yet: line 1, column 8: unexpected end of JSON input (the line: {"b": 1,).`)
	if strings.Contains(edit("brief.md", "three", "four", false), "JSON") {
		t.Error("a file that isn't .json is said to be JSON or not")
	}
	// edit: what it refuses, changing nothing
	before := fileText(t, fx, s.Run, "brief.md")
	for want, args := range map[string][]any{
		"error: old not found in brief.md": {"brief.md", "nothing like it", "x", false},
		"error: old appears 2 times in brief.md — add surrounding lines to make it unique, or set all: true":     {"brief.md", "one", "uno", false},
		"error: old: the exact text to replace (to write the whole file again, file_write)":                      {"brief.md", "", "x", false},
		"error: old and new are the same: nothing to change":                                                     {"brief.md", "two", "two", false},
		"error: there is no session file nope.md in this conversation (it has " + strings.Repeat("a", 64) + ", ": {"nope.md", "a", "b", false},
	} {
		if got := edit(args[0].(string), args[1].(string), args[2].(string), args[3].(bool)); !strings.HasPrefix(got, want) {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	if fileText(t, fx, s.Run, "brief.md") != before {
		t.Fatal("a refused edit changed the file")
	}
	mustContain(t, "every one", edit("brief.md", "one", "uno", true), "Changed brief.md: 2 replacements")
	if got := fileText(t, fx, s.Run, "brief.md"); got != "uno\ntwo\nuno\nfour\n" {
		t.Fatalf("after all: %q", got)
	}

	// read one, read them all
	tick(2 * time.Hour)
	mustContain(t, "a file read", fx.tool(t, s, "file_read", map[string]any{"name": "brief.md"}),
		"brief.md — 17 B, not held: it goes after 24 h unused. Its text:\nuno\ntwo\nuno\nfour\n")
	list := fx.tool(t, s, "file_read", nil)
	mustContain(t, "the list", list, "4 session file(s) of this conversation:\n", "- body.json — 8 B, last used 2 h ago, not held: it goes after 24 h unused\n",
		"- brief.md — 17 B, used just now, not held", "- big.md — 256.0 KB", "Together 256.0 KB of 1024 KiB, 4 of 16 files.")
	if got := fx.tool(t, s, "file_read", map[string]any{"name": "gone.md"}); !strings.Contains(got, "there is no session file gone.md in this conversation (it has "+strings.Repeat("a", 64)+", big.md, body.json, brief.md)") {
		t.Fatalf("a file that isn't there: %s", got)
	}
	// a long file, read in parts
	long := strings.Repeat("0123456789", 4000)
	write("long.md", long)
	first := fx.tool(t, s, "file_read", map[string]any{"name": "long.md"})
	rest := fx.tool(t, s, "file_read", map[string]any{"name": "long.md", "offset": wsSessFilePage})
	if !strings.HasSuffix(first, fmt.Sprintf("(more: offset %d)", wsSessFilePage)) || !strings.HasSuffix(rest, long[wsSessFilePage:]) {
		t.Fatalf("a long file in parts: %q … %q", first[len(first)-40:], rest[len(rest)-40:])
	}
	// the edit that would pass the conversation's bytes: refused, nothing deleted
	write("big2.md", strings.Repeat("y", wsSessFileBytes))
	write("big3.md", strings.Repeat("z", wsSessFileBytes))
	write("mid.md", strings.Repeat("m", 30000))
	n := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=?`, s.Run)
	if got := edit("long.md", "0123456789", strings.Repeat("w", 60), true); !strings.Contains(got, "this conversation's session files would pass 1024 KiB together: nothing was changed") {
		t.Fatalf("an edit past the conversation's bytes: %s", got)
	}
	if fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=?`, s.Run) != n || fileText(t, fx, s.Run, "long.md") != long {
		t.Fatal("a refused edit changed or deleted files")
	}
}

// The caps make room: a new file past 16 files, or past 1 MiB together,
// replaces the files not held that were unused longest — said by name —
// and when only held files would make room, nothing is written, in words.
func TestWsSessFileCaps(t *testing.T) {
	tick := driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	for i := 1; i <= wsSessFilesMax; i++ {
		tick(time.Minute)
		fx.tool(t, s, "file_write", map[string]any{"name": fmt.Sprintf("f-%02d.md", i), "text": "x"})
	}
	tick(time.Minute)
	fx.tool(t, s, "file_read", map[string]any{"name": "f-01.md"}) // a use: f-02 is now the one unused longest
	tick(time.Minute)
	mustContain(t, "the 17th file", fx.tool(t, s, "file_write", map[string]any{"name": "f-17.md", "text": "x"}),
		"Wrote f-17.md, a new session file (1 B). To make room, f-02.md went (not held, unused longest).")
	tick(time.Minute)
	mustContain(t, "a plan kept past the cap", fx.tool(t, s, "plan_propose", planArgs("Tile One", true, notesLine("One"))),
		`Kept as plan-1.json: plan_propose {from: "plan-1.json"} proposes exactly this; file_edit changes a part (f-03.md, unused longest, made room.)`)
	if n := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=?`, s.Run); n != wsSessFilesMax {
		t.Fatalf("files kept: %d", n)
	}
	// replacing a file is no new file: nothing goes
	if got := fx.tool(t, s, "file_write", map[string]any{"name": "f-17.md", "text": "y"}); strings.Contains(got, "make room") {
		t.Fatalf("a replacement made room: %s", got)
	}

	// every file held for a request that waits: nothing more is written or kept
	for i, name := range strings.Fields(strings.ReplaceAll(fileRows(t, fx, s.Run), ":0", "")) {
		r := &wsReq{Run: s.Run, Kind: wsReqChangeSet, Ref: fmt.Sprintf("cs-held-%d", i), Title: "held", State: "proposed"}
		if err := fx.ag.db.wsAddReq(r); err != nil {
			t.Fatal(err)
		}
		_, _ = fx.ag.db.q.Exec(`UPDATE ws_files SET request_id=? WHERE run_id=? AND name=?`, r.ID, s.Run, name)
	}
	if got := fx.tool(t, s, "file_write", map[string]any{"name": "more.md", "text": "x"}); !strings.Contains(got, "this conversation's session files are full (at most 16 files and 1024 KiB together), and those that would make room are held for requests that wait for your person: nothing was written") {
		t.Fatalf("a file when every file is held: %s", got)
	}
	got := fx.tool(t, s, "plan_propose", planArgs("Tile Two", true, notesLine("Two")))
	mustContain(t, "a plan when every file is held", got, "As xbin would describe it", "Not kept as a session file: this conversation's files are full, and those that would make room are held for requests that wait for your person.")
	// held files don't idle out: they are kept as long as their request waits
	tick(30 * time.Hour)
	fx.ag.db.wsSweepSessFiles()
	if n := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=?`, s.Run); n != wsSessFilesMax {
		t.Fatalf("held files idled out: %d left", n)
	}

	// the conversation's bytes: four files of 256 KiB fill it; a fifth replaces the one unused longest
	o := fx.session(t, map[string]any{"name": "Bytes"})
	for i := 1; i <= 4; i++ {
		tick(time.Minute)
		fx.tool(t, o, "file_write", map[string]any{"name": fmt.Sprintf("b%d.json", i), "text": "\"" + strings.Repeat("b", wsSessFileBytes-2) + "\""})
	}
	tick(time.Minute)
	mustContain(t, "past 1 MiB", fx.tool(t, o, "file_write", map[string]any{"name": "small.md", "text": "x"}), "To make room, b1.json went (not held, unused longest).")
}

// --- kept, used, refused -------------------------------------------------------------

// Every plan_propose call whose arguments parse as a plan is kept as a
// session file, the model doing nothing more: a dry run, a call this
// backend refuses, a plan xbin says it can't apply a line of, and a
// proposal (held for its request). Each answer says so in one closing
// sentence. The file is the plan as the model wrote it, in a stable layout.
func TestWsSessFileKept(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	dry := fx.tool(t, s, "plan_propose", planArgs("A place for notes", true, notesLine("Notes"), startLine("Notes", "a notes page")))
	mustContain(t, "the dry run", dry, "As xbin would describe it", "Nothing was proposed.",
		`Kept as plan-1.json: plan_propose {from: "plan-1.json"} proposes exactly this; file_edit changes a part.`)
	want := `{
  "title": "A place for notes",
  "changes": [
    {
      "kind": "tile.create",
      "args": {
        "name": "Notes",
        "template": "starter"
      },
      "why": "a place for Notes"
    },
    {
      "kind": "agent.start",
      "args": {
        "done_when": "the page lists notes",
        "goal": "a notes page",
        "tile": "Notes"
      },
      "why": "its tile agent builds it"
    }
  ]
}
`
	if got := fileText(t, fx, s.Run, "plan-1.json"); got != want {
		t.Fatalf("the plan as kept:\n%s", got)
	}

	noWhy := notesLine("Diary")
	delete(noWhy, "why")
	refused := fx.tool(t, s, "plan_propose", planArgs("A diary & more <soon>", false, notesLine("Notes"), noWhy))
	mustContain(t, "the refusal", refused, `error: line 2 has no "why"`,
		`Kept as plan-2.json: mend it with file_edit, then plan_propose {from: "plan-2.json"}.`)
	mustContain(t, "what is kept: names unresolved, the missing why empty, no HTML escapes", fileText(t, fx, s.Run, "plan-2.json"),
		`"title": "A diary & more <soon>"`, "\"name\": \"Diary\",\n        \"template\": \"starter\"\n      },\n      \"why\": \"\"\n")

	dead := fx.tool(t, s, "plan_propose", planArgs("Orders again", false, notesLine("Orders"))) // a tile is there already
	mustContain(t, "the plan xbin can't apply", dead, "can't be applied", "nothing was proposed.", `Kept as plan-3.json: mend it with file_edit`)
	if strings.Contains(dead, "propose the plan again") {
		t.Errorf("the plan xbin can't apply says two ways to mend it: %s", dead)
	}

	proposed := fx.tool(t, s, "plan_propose", planArgs("A place for notes", false, notesLine("Notes"), startLine("Notes", "a notes page")))
	mustContain(t, "the proposal", proposed, "Proposed as one plan; nothing is applied.",
		`It is request 1; plan-4.json is kept while it waits: to change it, file_edit, then plan_propose {from: "plan-4.json", replaces: 1}.`)
	if strings.Contains(proposed, "propose the plan as it should be with replaces") {
		t.Errorf("the proposal says two ways to change it: %s", proposed)
	}
	if got := fileRows(t, fx, s.Run); got != "plan-1.json:0 plan-2.json:0 plan-3.json:0 plan-4.json:1" {
		t.Fatalf("the files: %s", got)
	}
	if fx.x.count("ProposePlan") != 1 {
		t.Fatalf("proposed: %v", fx.x.calls)
	}

	// arguments that don't parse as a plan are not kept, and answered as before
	for want, args := range map[string]map[string]any{
		"changes: one to twenty":                                                          {"title": "t", "changes": []any{}},
		"the arguments don't fit the tool's parameters":                                   {"title": "t", "changes": "a list"},
		"plan_propose takes from (a session file's name, plan.json) or title and changes": {},
	} {
		if got := fx.tool(t, s, "plan_propose", args); !strings.Contains(got, want) || strings.Contains(got, "plan-5") {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	// a name the model gave a file of its own is never taken by one kept unasked
	fx.tool(t, s, "file_write", map[string]any{"name": "plan-5.json", "text": "mine"})
	mustContain(t, "the next plan kept", fx.tool(t, s, "plan_propose", planArgs("Tile Six", true, notesLine("Six"))), "Kept as plan-6.json")
	if fileText(t, fx, s.Run, "plan-5.json") != "mine" {
		t.Fatal("a plan kept unasked took the name of the model's own file")
	}
}

// file_edit changes a kept plan; plan_propose {from} dry-runs it and
// proposes exactly the file as changed — its names resolved as an inline
// plan's. A file that holds no plan, or more than one, is refused in words;
// a file held for a plan that waits is not proposed twice.
func TestWsSessFileProposedFrom(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "plan_propose", planArgs("A place for notes", true, notesLine("Notes"), startLine("Notes", "a notes page")))
	mustContain(t, "a change", fx.tool(t, s, "file_edit", map[string]any{"name": "plan-1.json", "old": `"goal": "a notes page"`, "new": `"goal": "a page of notes, newest first"`}),
		"Changed plan-1.json: 1 replacement", "It is still valid JSON.")
	mustContain(t, "a line added", fx.tool(t, s, "file_edit", map[string]any{"name": "plan-1.json", "old": "    {\n      \"kind\": \"agent.start\"",
		"new": "    {\n      \"kind\": \"tile.create\",\n      \"args\": {\"template\": \"starter\", \"name\": \"Archive\"},\n      \"why\": \"old notes go there\"\n    },\n    {\n      \"kind\": \"agent.start\""}),
		"It is still valid JSON.")
	n0 := fx.x.count("DescribePlan")
	again := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json", "dry_run": true})
	mustContain(t, "the dry run from the file", again, "As xbin would describe it", "2. [tile.create] Create the tile apps/archive", `plan_propose {from: "plan-1.json"} proposes exactly this.`)
	if fx.x.count("DescribePlan") != n0+1 || fx.x.count("ProposePlan") != 0 {
		t.Fatalf("a dry run is described, never proposed: %v", fx.x.calls)
	}

	// what a from refuses
	fx.tool(t, s, "file_write", map[string]any{"name": "broken.json", "text": "{\n  \"title\": \"x\",\n  \"changes\": [\n}"})
	fx.tool(t, s, "file_write", map[string]any{"name": "extra.json", "text": `{"title": "x", "dry_run": true, "changes": []}`})
	fx.tool(t, s, "file_write", map[string]any{"name": "list.json", "text": `[1, 2]`})
	fx.tool(t, s, "file_write", map[string]any{"name": "odd.json", "text": `{"title": "x", "changes": "all of them"}`})
	for want, args := range map[string]map[string]any{
		"error: with from, leave title and changes out: plan-1.json holds them — change it with file_edit first":                              {"from": "plan-1.json", "title": "x"},
		"error: there is no session file plan-9.json in this conversation (it has broken.json, extra.json, list.json, odd.json, plan-1.json)": {"from": "plan-9.json"},
		"error: broken.json isn't a plan: line 4, column 1: invalid character '}' looking for beginning of value (the line: })":               {"from": "broken.json"},
		"error: extra.json holds \"dry_run\": a plan file holds only title and changes — dry_run and replaces go in plan_propose's call":      {"from": "extra.json"},
		"error: list.json isn't a plan: it isn't an object":                                                                                   {"from": "list.json"},
		"error: odd.json isn't a plan: title is text and changes a list":                                                                      {"from": "odd.json"},
		`error: name "P1": lowercase letters`: {"from": "P1"},
	} {
		if got := fx.tool(t, s, "plan_propose", args); !strings.HasPrefix(got, want) {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	if fx.x.count("DescribePlan") != n0+1 {
		t.Fatalf("a refused from was described: %v", fx.x.calls)
	}

	got := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json"})
	mustContain(t, "the proposal from the file", got, "Proposed as one plan", `It is request 1; plan-1.json is kept while it waits: to change it, file_edit, then plan_propose {from: "plan-1.json", replaces: 1}.`)
	cs := planOf(t, fx)
	if len(cs.Items) != 3 || cs.Items[1].Line != "Create the tile apps/archive from the template starter — yours" || cs.Title != "A place for notes" {
		t.Fatalf("the plan proposed from the file: %+v", cs)
	}
	brief := str(fx.x.planArgs[cs.ID+"/3"]["brief"])
	if !strings.Contains(brief, "a page of notes, newest first") || str(fx.x.planArgs[cs.ID+"/3"]["tile"]) != "apps/notes" {
		t.Fatalf("the start line as proposed (its name resolved, the change in its brief): %v", fx.x.planArgs[cs.ID+"/3"])
	}
	if r := fx.ag.db.wsReqs(`WHERE run_id=?`, s.Run); len(r) != 1 || r[0].State != "proposed" || !strings.Contains(fileRows(t, fx, s.Run), fmt.Sprintf("plan-1.json:%d", r[0].ID)) {
		t.Fatalf("the request and its file: %+v %s", r, fileRows(t, fx, s.Run))
	}

	// a held file is not filed twice; a dry run of it, an edit, a read still are what they were
	twice := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json"})
	mustContain(t, "the same plan again", twice, "plan-1.json is held for request 1, which waits for your person: proposing it again would file the same plan twice", `plan_propose {from: "plan-1.json", replaces: 1}`)
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json", "replaces": "7"}); !strings.Contains(got, "would file the same plan twice") {
		t.Fatalf("replaces naming another request: %s", got)
	}
	if fx.x.count("ProposePlan") != 1 {
		t.Fatalf("the same plan was filed twice: %v", fx.x.calls)
	}
	mustContain(t, "a dry run of the held file", fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json", "dry_run": true}),
		"As xbin would describe it", `plan-1.json is request 1's: plan_propose {from: "plan-1.json", replaces: 1} files this in its place.`)
	mustContain(t, "the held file, read", fx.tool(t, s, "file_read", map[string]any{"name": "plan-1.json"}),
		"plan-1.json — ", "held for request 1 (a plan of 3 change(s): A place for notes), which waits for your person. Its text:\n{\n")
	mustContain(t, "the held file, edited", fx.tool(t, s, "file_edit", map[string]any{"name": "plan-1.json", "old": `"name": "Archive"`, "new": `"name": "Old notes"`}),
		`It is held for request 1, which waits for your person: what they review doesn't change until you file it again — plan_propose {from: "plan-1.json", replaces: 1}.`)
	if cs := planOf(t, fx); cs.Items[1].Line != "Create the tile apps/archive from the template starter — yours" {
		t.Fatal("an edit changed what waits for the person")
	}
}

// A halted agent proposes nothing, but still writes, edits and dry-runs.
// An xbind from before plans had a dry run still keeps and uses files.
func TestWsSessFileHaltedAndOlderXbind(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	_ = fx.ag.db.putSetting("halt", "1")
	got := fx.tool(t, s, "plan_propose", planArgs("A place for notes", false, notesLine("Notes")))
	mustContain(t, "a halted agent's proposal", got, "error: this agent is halted: nothing is proposed until it is resumed.", `Kept as plan-1.json: plan_propose {from: "plan-1.json"} proposes it as it is.`)
	if strings.Contains(got, "mend") {
		t.Errorf("a halt is not the plan's to mend: %s", got)
	}
	// nor a replaces that names no plan of this conversation's
	wrong := planArgs("Elsewhere", false, notesLine("Elsewhere"))
	wrong["replaces"] = 42
	mustContain(t, "a replaces of nothing", fx.tool(t, s, "plan_propose", wrong), "replaces: there is no request 42 in this conversation", `Kept as plan-2.json: plan_propose {from: "plan-2.json"} proposes it as it is.`)
	mustContain(t, "a halted agent's write", fx.tool(t, s, "file_write", map[string]any{"name": "body.json", "text": `{"ids":[5]}`}), "Wrote body.json")
	mustContain(t, "a halted agent's edit", fx.tool(t, s, "file_edit", map[string]any{"name": "plan-1.json", "old": `"Notes"`, "new": `"Diary"`}), "Changed plan-1.json")
	mustContain(t, "a halted agent's dry run", fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json", "dry_run": true}), "As xbin would describe it", "Create the tile apps/diary")
	mustContain(t, "a halted agent's call's dry run", fx.tool(t, s, "tile_call", map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body_from": "body.json", "dry_run": true}), "would run as your person")
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json"}); !strings.Contains(got, "this agent is halted") || strings.Contains(got, "request") {
		t.Fatalf("a halted agent's proposal from a file: %s", got)
	}
	if got := fx.tool(t, s, "tile_call", map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body_from": "body.json", "why": "pay"}); !strings.Contains(got, "this agent is halted") {
		t.Fatalf("a halted agent's call from a file: %s", got)
	}
	if fx.x.count("ProposePlan") != 0 || fx.x.count("Ask ") != 0 || fileRows(t, fx, s.Run) != "body.json:0 plan-1.json:0 plan-2.json:0" {
		t.Fatalf("a halted agent proposed or asked: %v / %s", fx.x.calls, fileRows(t, fx, s.Run))
	}
	_ = fx.ag.db.putSetting("halt", "")

	fx.x.mu.Lock()
	fx.x.noDryRun = true
	fx.x.mu.Unlock()
	mustContain(t, "a dry run on an older xbind", fx.tool(t, s, "plan_propose", planArgs("Two", true, notesLine("Two"))),
		"This would propose 1 change(s)", `Kept as plan-3.json: plan_propose {from: "plan-3.json"}`)
	fx.tool(t, s, "file_edit", map[string]any{"name": "plan-3.json", "old": `"title": "Two"`, "new": `"title": "Two, renamed"`})
	mustContain(t, "a proposal on an older xbind", fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-3.json"}), "Proposed as one plan", "plan-3.json is kept while it waits")
	if cs := planOf(t, fx); cs.Title != "Two, renamed" {
		t.Fatalf("proposed on an older xbind: %+v", cs)
	}
}

// --- tile_call {body_from} -----------------------------------------------------------

// A call's body from a file: the request carries the file's text exactly,
// the file is held for it — not filed twice, changed by an edit and a
// replacement — and goes once the request is decided. An inline body is
// not kept. What body_from refuses, it says.
func TestWsSessFileTileCall(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	call := func(more map[string]any) string {
		t.Helper()
		args := map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "why": "Mark invoices paid"}
		for k, v := range more {
			args[k] = v
		}
		return fx.tool(t, s, "tile_call", args)
	}
	body := "{\n  \"ids\": [5, 6]\n}\n"
	fx.tool(t, s, "file_write", map[string]any{"name": "paid.json", "text": body})
	mustContain(t, "a dry run from the file", call(map[string]any{"body_from": "paid.json", "dry_run": true}), "would run as your person", "Nothing ran.")
	got := call(map[string]any{"body_from": "paid.json"})
	mustContain(t, "the call filed from the file", got, "Pending — request 1 (",
		`Its body is paid.json, kept while request 1 waits: to change the call, file_edit, then the same tile_call with body_from "paid.json" and replaces: 1.`)
	if req := fx.x.pending(t); string(req.call.Body) != body || req.call.ContentType != "application/json" {
		t.Fatalf("the request's body: %q", req.call.Body)
	}
	if fileRows(t, fx, s.Run) != "paid.json:1" {
		t.Fatalf("the file: %s", fileRows(t, fx, s.Run))
	}
	mustContain(t, "the same call again", call(map[string]any{"body_from": "paid.json"}),
		`error: paid.json is held for request 1, which waits for your person: a call from it again would ask twice. To change that call, the same tile_call with body_from "paid.json" and replaces: 1`)
	mustContain(t, "the held file, edited", fx.tool(t, s, "file_edit", map[string]any{"name": "paid.json", "old": "6]", "new": "6, 7]"}),
		"It is still valid JSON.", `the tile_call again with body_from "paid.json" and replaces: 1.`)
	got = call(map[string]any{"body_from": "paid.json", "replaces": 1})
	mustContain(t, "the replacement from the file", got, "Pending — request 2 (", "It replaces request 1, which is withdrawn")
	if req := fx.x.pending(t); !strings.Contains(string(req.call.Body), "[5, 6, 7]") || fileRows(t, fx, s.Run) != "paid.json:2" {
		t.Fatalf("after the replacement: %q, %s", req.call.Body, fileRows(t, fx, s.Run))
	}
	// approved, made: the file goes
	fx.x.decide(fx.x.pending(t).ID, "approved")
	fx.notify(t)
	if r, _ := fx.ag.db.wsReq(2); r.State != "used" || fileRows(t, fx, s.Run) != "" {
		t.Fatalf("after the call was made: %s, files %q", r.State, fileRows(t, fx, s.Run))
	}
	// denied: it goes too
	fx.tool(t, s, "file_write", map[string]any{"name": "paid.json", "text": `{"ids":[9]}`})
	call(map[string]any{"body_from": "paid.json"})
	fx.x.decide(fx.x.pending(t).ID, "denied")
	fx.notify(t)
	if fileRows(t, fx, s.Run) != "" {
		t.Fatalf("after a denial: %q", fileRows(t, fx, s.Run))
	}

	// what body_from refuses
	fx.tool(t, s, "file_write", map[string]any{"name": "note.md", "text": "hello"})
	fx.tool(t, s, "file_write", map[string]any{"name": "empty.json", "text": " "})
	fx.tool(t, s, "file_write", map[string]any{"name": "paid.json", "text": `{}`})
	for want, more := range map[string]map[string]any{
		"error: with body_from, leave body out: note.md's text is the body": {"body_from": "note.md", "body": `{}`},
		"error: body_from: note.md is not JSON (line 1, column 1: invalid character 'h' looking for beginning of value (the line: hello)), and a body is sent exactly as the file has it — mend it with file_edit": {"body_from": "note.md"},
		"error: body_from: empty.json is not JSON (it is empty)":                                                 {"body_from": "empty.json"},
		"error: there is no session file nope.json in this conversation (it has empty.json, note.md, paid.json)": {"body_from": "nope.json"},
		"error: body: a read takes none — put what it needs in the path's query":                                 {"body_from": "paid.json", "method": "GET"},
	} {
		if got := call(more); !strings.HasPrefix(got, want) {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	// an inline body is not kept
	before := fileRows(t, fx, s.Run)
	inline := call(map[string]any{"body": `{"ids":[1]}`})
	mustContain(t, "an inline body", inline, "Pending — request 4 (")
	if fileRows(t, fx, s.Run) != before || strings.Contains(inline, "kept while") {
		t.Fatalf("an inline body was kept: %s / %s", fileRows(t, fx, s.Run), inline)
	}
}

// --- when a file goes --------------------------------------------------------------------

// A file a plan was proposed from is held for its request, kept while it
// waits, and goes the moment that request ends: decided, withdrawn,
// expired, or replaced by a plan from another file — not when it is
// replaced from the file itself.
func TestWsSessFileEndsWithItsRequest(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	propose := func(name string) *wsReq {
		t.Helper()
		fx.tool(t, s, "plan_propose", planArgs("Tile "+name, false, notesLine(name)))
		return fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0]
	}
	gone := func(what, name string) {
		t.Helper()
		if fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=? AND name=?`, s.Run, name) != 0 {
			t.Fatalf("%s: %s is still kept (%s)", what, name, fileRows(t, fx, s.Run))
		}
	}
	r1 := propose("One")
	fx.x.mu.Lock()
	fx.x.sets[r1.Ref].State = "rejected"
	fx.x.mu.Unlock()
	fx.notify(t)
	gone("rejected", "plan-1.json")
	r2 := propose("Two")
	fx.x.applyPlan(r2.Ref, []int{1}, 0)
	fx.notify(t)
	gone("applied", "plan-2.json")
	r3 := propose("Three")
	if got := fx.tool(t, s, "request_withdraw", map[string]any{"request": r3.ID}); !strings.HasPrefix(got, "Withdrawn") {
		t.Fatalf("withdrawn: %s", got)
	}
	gone("withdrawn", "plan-3.json")
	r4 := propose("Four")
	fx.x.mu.Lock()
	delete(fx.x.sets, r4.Ref)
	fx.x.mu.Unlock()
	fx.notify(t)
	gone("expired", "plan-4.json")
	if fileRows(t, fx, s.Run) != "" {
		t.Fatalf("files left: %s", fileRows(t, fx, s.Run))
	}

	// replaced from its own file: kept, held for the new request
	r5 := propose("Five")
	fx.tool(t, s, "file_edit", map[string]any{"name": "plan-5.json", "old": `"name": "Five"`, "new": `"name": "Fifth"`})
	got := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-5.json", "replaces": r5.ID})
	mustContain(t, "the replacement from the same file", got, "Proposed as one plan", fmt.Sprintf("It replaces request %d, which is withdrawn", r5.ID), "plan-5.json is kept while it waits")
	nw := fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0]
	if old, _ := fx.ag.db.wsReq(r5.ID); old.State != "withdrawn" || nw.Replaces != r5.ID || fileRows(t, fx, s.Run) != fmt.Sprintf("plan-5.json:%d", nw.ID) {
		t.Fatalf("after the replacement: old %s, new replaces %d, files %s", old.State, nw.Replaces, fileRows(t, fx, s.Run))
	}
	if cs := planOf(t, fx); cs.Items[0].Line != "Create the tile apps/fifth from the template starter — yours" {
		t.Fatalf("the replacement as proposed: %+v", cs.Items)
	}
	// replaced from another file (an inline plan is kept as one): that one is held, this one goes
	got = fx.tool(t, s, "plan_propose", map[string]any{"title": "Six", "replaces": nw.ID, "changes": []any{notesLine("Six")}})
	mustContain(t, "the replacement from another file", got, "plan-6.json is kept while it waits")
	six := fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0]
	if fileRows(t, fx, s.Run) != fmt.Sprintf("plan-6.json:%d", six.ID) {
		t.Fatalf("after a replacement from another file: %s", fileRows(t, fx, s.Run))
	}
	// and a file written by the model, held, goes the same way
	fx.tool(t, s, "file_write", map[string]any{"name": "mine.json", "text": `{"title": "Seven", "changes": [{"kind": "tile.create", "args": {"template": "starter", "name": "Seven"}, "why": "w"}]}`})
	fx.tool(t, s, "plan_propose", map[string]any{"from": "mine.json", "replaces": six.ID})
	if !strings.HasPrefix(fileRows(t, fx, s.Run), "mine.json:") || strings.Contains(fileRows(t, fx, s.Run), "plan-6") {
		t.Fatalf("after a replacement from the model's own file: %s", fileRows(t, fx, s.Run))
	}
}

// A file not held goes 24 h after it was last used — to the millisecond —
// swept on a file's read or write, and on the reconcile pass.
func TestWsSessFileIdle(t *testing.T) {
	tick := driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	dry := func(name string) string {
		t.Helper()
		tick(time.Minute)
		return fx.tool(t, s, "plan_propose", planArgs("Tile "+name, true, notesLine(name)))
	}
	dry("One")
	dry("Two")
	tick(23 * time.Hour)
	fx.tool(t, s, "file_read", map[string]any{"name": "plan-1.json"}) // a use: kept 24 h from now
	tick(time.Hour)
	if fileRows(t, fx, s.Run) != "plan-1.json:0 plan-2.json:0" || !strings.Contains(fx.tool(t, s, "file_read", nil), "plan-2.json") {
		t.Fatalf("at 24 h unused, to the millisecond: %s", fileRows(t, fx, s.Run))
	}
	tick(time.Millisecond)
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-2.json", "dry_run": true}); !strings.Contains(got, "there is no session file plan-2.json in this conversation (it has plan-1.json)") || !strings.Contains(got, "after 24 h unused") {
		t.Fatalf("a file unused for 24 h: %s", got)
	}
	if fileRows(t, fx, s.Run) != "plan-1.json:0" {
		t.Fatalf("after 24 h: %s", fileRows(t, fx, s.Run))
	}
	// the reconcile pass sweeps too, without a file being touched
	tick(25 * time.Hour)
	fx.notify(t)
	if fileRows(t, fx, s.Run) != "" {
		t.Fatalf("after the pass: %s", fileRows(t, fx, s.Run))
	}
}

// A file is its conversation's alone: another session of the same person
// can't read, edit or use it (its own plan-1.json is another file), and a
// deleted conversation's files go with it. A store from before session
// files (no table, no column) gets both, idempotently.
func TestWsSessFileConversationScope(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	other := fx.session(t, map[string]any{"name": "Other"})
	fx.tool(t, s, "plan_propose", planArgs("Main's plan", true, notesLine("Notes")))
	fx.tool(t, s, "file_write", map[string]any{"name": "body.json", "text": `{"main": "secret"}`})
	none := "there is no session file %s in this conversation (it has none: file_write makes one)"
	for tool, args := range map[string]map[string]any{
		"file_read":    {"name": "plan-1.json"},
		"file_edit":    {"name": "plan-1.json", "old": "Main", "new": "Mine"},
		"plan_propose": {"from": "plan-1.json", "dry_run": true},
		"tile_call":    {"tile": "apps/invoices", "method": "POST", "path": "/x", "body_from": "body.json", "dry_run": true},
	} {
		name := orStr(str(args["name"]), orStr(str(args["from"]), str(args["body_from"])))
		if got := fx.tool(t, other, tool, args); !strings.Contains(got, fmt.Sprintf(none, name)) || strings.Contains(got, "Main") || strings.Contains(got, "secret") {
			t.Fatalf("another session's %s reached a file of Main's: %s", tool, got)
		}
	}
	if got := fx.tool(t, other, "file_read", nil); !strings.HasPrefix(got, "This conversation has no session files") {
		t.Fatalf("another session's list: %s", got)
	}
	mustContain(t, "the other session's own first plan", fx.tool(t, other, "plan_propose", planArgs("Other's plan", true, notesLine("Other"))), "Kept as plan-1.json")
	if got := fx.tool(t, s, "file_read", map[string]any{"name": "plan-1.json"}); !strings.Contains(got, `"Main's plan"`) {
		t.Fatalf("Main's plan-1.json after the other session kept its own: %s", got)
	}
	// a row of another owner's under this run (not a thing that happens: the scope is the run AND its owner)
	_, _ = fx.ag.db.q.Exec(`INSERT INTO ws_files (run_id, owner, name, text, bytes, created_ms, used_ms) VALUES (?, 'mallory', 'm.md', 'x', 1, ?, ?)`, s.Run, wsSessFileNow(), wsSessFileNow())
	for _, args := range []map[string]any{{"name": "m.md"}, nil} {
		if got := fx.tool(t, s, "file_read", args); strings.Contains(got, "m.md —") || strings.Contains(got, "- m.md") {
			t.Fatalf("a row of another owner's was read: %s", got)
		}
	}
	if got := fx.tool(t, s, "file_write", map[string]any{"name": "m.md", "text": "y"}); fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE owner='mallory' AND text='x'`) != 1 {
		t.Fatalf("a write over a row of another owner's: %s", got)
	}
	_, _ = fx.ag.db.q.Exec(`DELETE FROM ws_files WHERE owner='mallory'`)

	fx.json(t, fx.call(t, wsAlice, "DELETE", fmt.Sprintf("/ws/sessions/%d", other.Run), nil), 200, nil)
	if n := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=?`, other.Run); n != 0 {
		t.Fatalf("a deleted conversation's files: %d", n)
	}
	if fileRows(t, fx, s.Run) != "body.json:0 plan-1.json:0" {
		t.Fatalf("Main's files after another session went: %s", fileRows(t, fx, s.Run))
	}

	// a store from before session files: the table and the column are made, and making them again changes nothing
	if _, err := fx.ag.db.q.Exec(`DROP TABLE ws_files`); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.ag.db.q.Exec(`ALTER TABLE ws_sessions DROP COLUMN kept_plans`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := fx.ag.db.addWsSchema(); err != nil {
			t.Fatal(err)
		}
	}
	mustContain(t, "a plan on a store from before session files", fx.tool(t, s, "plan_propose", planArgs("After", true, notesLine("After"))), "Kept as plan-1.json")
}

// --- what lands between ------------------------------------------------------------

// toolCtx runs a workspace tool in s as fx.tool does, with ctx (a seam).
func (fx *wsFix) toolCtx(t *testing.T, ctx context.Context, s *wsSession, name string, args map[string]any) string {
	t.Helper()
	run, err := fx.ag.db.getRun(s.Run)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := fx.ag.db.runConfig(s.Run)
	out, err := fx.ag.runTool(ctx, run, cfg, name, args)
	if err != nil {
		return "error: " + err.Error()
	}
	return out
}

// seamAt is a context whose call runs fn at its seam `at` (once).
func seamAt(at string, fn func()) context.Context {
	done := false
	return context.WithValue(context.Background(), wsSessFileSeamKey{}, func(where string) {
		if where == at && !done {
			done = true
			fn()
		}
	})
}

// A file whose plan is replaced from itself: xbind withdraws that request in
// the same step, and its word of it may reach this backend before the file
// is held for the new request. The settle of the old request is forced into
// that moment: the file is still kept — whole, as proposed, held for the new
// request — and usable. (With the bind an UPDATE, the settle deleted the
// row first and the answer named a file that was gone.) And a request
// decided before its file could be held takes the file with it, as its
// settle would have.
func TestWsSessFileBindRacesTheSettle(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	fx.tool(t, s, "file_edit", map[string]any{"name": "plan-1.json", "old": `"name": "One"`, "new": `"name": "Fifth"`})
	if fileRows(t, fx, s.Run) != "plan-1.json:1" {
		t.Fatalf("before: %s", fileRows(t, fx, s.Run))
	}
	settled := ""
	ctx := seamAt("bind", func() { // xbind has withdrawn request 1 in the replacement's own step: its settle lands now
		old, _ := fx.ag.db.wsReq(1)
		fx.ag.wsCheckReq(context.Background(), s, old)
		cur, _ := fx.ag.db.wsReq(1)
		settled = cur.State + " " + fileRows(t, fx, s.Run)
	})
	got := fx.toolCtx(t, ctx, s, "plan_propose", map[string]any{"from": "plan-1.json", "replaces": 1})
	if settled != "withdrawn " {
		t.Fatalf("the seam didn't land between the proposal and the bind: request 1 and the files there: %q", settled)
	}
	mustContain(t, "the replacement", got, "Proposed as one plan", "It is request 2; plan-1.json is kept while it waits")
	if fileRows(t, fx, s.Run) != "plan-1.json:2" || !strings.Contains(fileText(t, fx, s.Run, "plan-1.json"), `"name": "Fifth"`) {
		t.Fatalf("the file after its old request's settle landed before the bind: %q", fileRows(t, fx, s.Run))
	}
	mustContain(t, "the file used after", fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json", "dry_run": true}), "Create the tile apps/fifth", "plan-1.json is request 2's:")

	// decided that fast: the new request is gone before the bind, and its file with it
	ctx = seamAt("bind", func() {
		fx.x.mu.Lock()
		var id string
		for k, cs := range fx.x.sets {
			if cs.State == "proposed" && k != fx.ag.db.wsReqs(`WHERE id=2`)[0].Ref {
				id = k
			}
		}
		fx.x.sets[id].State = "rejected"
		fx.x.mu.Unlock()
		nw, _ := fx.ag.db.wsReq(3)
		fx.ag.wsCheckReq(context.Background(), s, nw)
	})
	got = fx.toolCtx(t, ctx, s, "plan_propose", map[string]any{"from": "plan-1.json", "replaces": 2})
	if strings.Contains(got, "kept while") || fileRows(t, fx, s.Run) != "" {
		t.Fatalf("a file held for a request decided before the bind: %q / %q", got, fileRows(t, fx, s.Run))
	}
}

// The same order forced for a call: a body file whose call is replaced from
// itself keeps its file, held for the new request.
func TestWsSessFileCallBindRacesTheSettle(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "file_write", map[string]any{"name": "paid.json", "text": `{"ids":[5]}`})
	args := map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body_from": "paid.json", "why": "Mark invoice 5 paid"}
	fx.tool(t, s, "tile_call", args)
	fx.tool(t, s, "file_edit", map[string]any{"name": "paid.json", "old": "5", "new": "6"})
	settled := ""
	ctx := seamAt("bind", func() { // xbind took request 1 back in the replacement's own step: its settle lands now
		old, _ := fx.ag.db.wsReq(1)
		fx.ag.wsCheckReq(context.Background(), s, old)
		cur, _ := fx.ag.db.wsReq(1)
		settled = cur.State + " " + fileRows(t, fx, s.Run)
	})
	args["replaces"] = 1
	got := fx.toolCtx(t, ctx, s, "tile_call", args)
	if settled != "withdrawn " {
		t.Fatalf("the seam didn't land between the filing and the bind: %q", settled)
	}
	mustContain(t, "the replacement", got, "Pending — request 2 (", "Its body is paid.json, kept while request 2 waits")
	if fileRows(t, fx, s.Run) != "paid.json:2" || fileText(t, fx, s.Run, "paid.json") != `{"ids":[6]}` {
		t.Fatalf("the file after the old request's settle landed before the bind: %q", fileRows(t, fx, s.Run))
	}
}

// The mirror: the settle of a file's request lands after the call read the
// file and before it is checked and proposed (the person decided it
// meanwhile). Nothing is filed, the model is told what became of the
// request, and the file it was using is kept, not held — said in one
// sentence — so plan_propose {from} files it as a new plan.
func TestWsSessFileReadRacesTheSettle(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	fx.tool(t, s, "file_edit", map[string]any{"name": "plan-1.json", "old": `"name": "One"`, "new": `"name": "Fifth"`})
	decide := func(id int64, state string) func() {
		return func() {
			r, _ := fx.ag.db.wsReq(id)
			fx.x.mu.Lock()
			fx.x.sets[r.Ref].State = state
			fx.x.mu.Unlock()
			fx.ag.wsCheckReq(context.Background(), s, r)
		}
	}
	got := fx.toolCtx(t, seamAt("read", decide(1, "rejected")), s, "plan_propose", map[string]any{"from": "plan-1.json", "replaces": 1})
	mustContain(t, "a replacement of what was decided meanwhile", got, "no longer waits for your person", "Nothing was filed",
		`plan-1.json is kept, no longer that request's: plan_propose {from: "plan-1.json"} files it as a new plan, if it is still wanted.`)
	if fileRows(t, fx, s.Run) != "plan-1.json:0" || fx.x.count("ProposePlan") != 1 {
		t.Fatalf("after: files %q, %v", fileRows(t, fx, s.Run), fx.x.calls)
	}
	mustContain(t, "the file filed as a new plan", fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json"}), "Proposed as one plan", "It is request 2; plan-1.json is kept while it waits")
	if cs := planOf(t, fx); cs.Items[0].Line != "Create the tile apps/fifth from the template starter — yours" {
		t.Fatalf("the new plan: %+v", cs.Items)
	}
	// a dry run of it, its request applied meanwhile: described, and the file kept, not held
	got = fx.toolCtx(t, seamAt("read", decide(2, "applied")), s, "plan_propose", map[string]any{"from": "plan-1.json", "dry_run": true})
	mustContain(t, "a dry run whose request was decided meanwhile", got, "As xbin would describe it", "plan-1.json is kept, no longer that request's")
	if fileRows(t, fx, s.Run) != "plan-1.json:0" {
		t.Fatalf("after the dry run: %q", fileRows(t, fx, s.Run))
	}
}

// Keeping a file never makes a proposal fail: a store that refuses the
// row, and plan_propose goes on without one — proposed, no sentence of a
// file, the conversation's counter untouched.
func TestWsSessFileKeepFailsQuietly(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	wsKeepWarned.Store(false)
	t.Cleanup(func() { wsKeepWarned.Store(false) })
	if _, err := fx.ag.db.q.Exec(`CREATE TRIGGER refuse_files BEFORE INSERT ON ws_files BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	dry := fx.tool(t, s, "plan_propose", planArgs("Tile One", true, notesLine("One")))
	if !strings.Contains(dry, "As xbin would describe it") || strings.Contains(dry, ".json") {
		t.Fatalf("a dry run when no file can be kept: %s", dry)
	}
	got := fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	mustContain(t, "a proposal when no file can be kept", got, "Proposed as one plan", "It is request 1: to change it, propose the plan as it should be with replaces: 1.")
	if strings.Contains(got, ".json") || fx.x.count("ProposePlan") != 1 || !wsKeepWarned.Load() {
		t.Fatalf("proposed %d, warned %v: %s", fx.x.count("ProposePlan"), wsKeepWarned.Load(), got)
	}
	if n := fx.ag.db.wsOne(`SELECT kept_plans FROM ws_sessions WHERE run_id=?`, s.Run); n != 0 || fileRows(t, fx, s.Run) != "" {
		t.Fatalf("the counter %d, the files %q", n, fileRows(t, fx, s.Run))
	}
}

// "Still waits" has one definition (wsWaitStates): wsWaits, the settle's
// rule and the sweep keep a held file on exactly the same states.
func TestWsSessFileWaitsIsOneDefinition(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	states := []string{"pending", "approved", "proposed", wsReqRetry, "applying", "running", wsReqWaiting, "applied", "partial", "rejected", "withdrawn", "expired", "denied", "used", "failed"}
	for i, st := range states {
		r := &wsReq{Run: s.Run, Kind: wsReqChangeSet, Ref: "cs-state-" + st, Title: st, State: st}
		if err := fx.ag.db.wsAddReq(r); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.ag.db.q.Exec(`INSERT INTO ws_files (run_id, owner, name, text, bytes, request_id, created_ms, used_ms) VALUES (?, ?, ?, '{}', 2, ?, ?, ?)`, s.Run, s.Owner, fmt.Sprintf("f%d.json", i), r.ID, wsSessFileNow(), wsSessFileNow()); err != nil {
			t.Fatal(err)
		}
		if wsWaits(r) != wsWaitsState(st) {
			t.Errorf("%s: wsWaits %v, wsWaitsState %v", st, wsWaits(r), wsWaitsState(st))
		}
	}
	fx.ag.db.wsSweepSessFiles()
	for i, st := range states {
		kept := fx.ag.db.wsOne(`SELECT COUNT(*) FROM ws_files WHERE run_id=? AND name=?`, s.Run, fmt.Sprintf("f%d.json", i)) == 1
		if kept != wsWaitsState(st) {
			t.Errorf("%s: the sweep kept its file: %v, the definition says it waits: %v", st, kept, wsWaitsState(st))
		}
	}
	if !wsWaitsState("proposed") || wsWaitsState(wsReqWaiting) || wsWaitsState("applying") || wsWaitsState("running") {
		t.Error("a plan's row waits while proposed, a call's while pending or approved, and only then")
	}
}

// --- what the model is told it has, and whose tools these are -------------------------

// The per-call block lists the conversation's files in one line — name,
// size, the request it is held for or how long unused — and nothing when
// there are none; at most six named, so the line stays short whatever the
// names. The standing prompt doesn't change with it.
func TestWsSessFilePromptLine(t *testing.T) {
	tick := driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	block := func() string { t.Helper(); return fx.ag.wsPromptFor(wsRunOf(t, fx.ag, s.Run), Config{}) }
	sys := wsSystem()
	if strings.Contains(block(), "session files") {
		t.Fatalf("a conversation with no files is told of some:\n%s", block())
	}
	fx.tool(t, s, "file_write", map[string]any{"name": "brief.md", "text": "one\ntwo\n"})
	tick(2 * time.Hour)
	fx.tool(t, s, "plan_propose", planArgs("Tile One", false, notesLine("One")))
	line := "Your session files (file_read reads one): brief.md 8 B, unused 2 h; plan-1.json 196 B, held for request 1.\n"
	if b := block(); !strings.Contains(b, line) {
		t.Fatalf("the block's line:\n%s", b)
	}
	t.Logf("the line for two files: %d bytes", len(line))
	// a file past its day isn't listed, though no sweep ran yet
	tick(23 * time.Hour)
	if b := block(); strings.Contains(b, "brief.md") || !strings.Contains(b, "plan-1.json") {
		t.Fatalf("a file past its day listed:\n%s", b)
	}
	// sixteen files of the longest names: six named, the rest counted
	for i := 0; i < wsSessFilesMax; i++ {
		fx.tool(t, s, "file_write", map[string]any{"name": fmt.Sprintf("%02d", i) + strings.Repeat("x", 62), "text": strings.Repeat("y", 200<<10)[:i*1000+1]})
	}
	b := block()
	at := strings.Index(b, "Your session files")
	full := b[at : at+strings.Index(b[at:], "\n")+1]
	if !strings.HasSuffix(full, "; and 10 more.\n") || len(full) > 600 {
		t.Fatalf("the line at its longest (%d bytes): %s", len(full), full)
	}
	t.Logf("the line at its longest: %d bytes", len(full))
	if wsSystem() != sys || strings.Contains(sys, "plan-1.json") {
		t.Fatal("the standing prompt changed with the files")
	}
}

// The file tools are the workspace profile's under the template's own
// names: a workspace conversation is offered them once, with their own
// parameters; any other conversation's file_write is the template's; and
// no profile whose class has the files toolset, or a write, takes a core
// tool's name.
func TestWsSessFileToolsAreTheProfiles(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	run, _ := fx.ag.db.getRun(s.Run)
	cfg, _ := fx.ag.db.runConfig(s.Run)
	seen := map[string]int{}
	for _, sp := range runToolSpecs(cfg, run, nil) {
		seen[sp.Function.Name]++
		if sp.Function.Name == "file_write" {
			if j := mustJSON(sp.Function.Parameters); !strings.Contains(j, `"text"`) || strings.Contains(j, `"path"`) || strings.Contains(j, `"content"`) {
				t.Fatalf("the workspace's file_write: %s", j)
			}
		}
	}
	for _, n := range []string{"file_write", "file_edit", "file_read"} {
		if seen[n] != 1 || coordShadowOf(fx.ag.db, run, n) == nil {
			t.Errorf("%s offered %d times, the profile's: %v", n, seen[n], coordShadowOf(fx.ag.db, run, n) != nil)
		}
	}
	for _, n := range []string{"file_list", "render_html", "file_view"} {
		if seen[n] != 0 {
			t.Errorf("the template's %s is offered to a workspace agent", n)
		}
	}
	other := &Run{ID: run.ID + 1000, Depth: 0}
	if coordShadowOf(fx.ag.db, other, "file_write") != nil || coordShadowOf(fx.ag.db, &Run{ID: run.ID, Depth: 1, Origin: run.Origin}, "file_write") != nil {
		t.Fatal("a conversation that is no workspace coordinator would run the workspace's file_write")
	}
	if !coordShadows["file_write"] || coordToolNames["file_write"] || coordEngineTools["file_write"] || coordWrites["file_write"] {
		t.Fatal("file_write is a coordinator's tool for every conversation")
	}
	p := scratchProfile(t, "shadow", "file_write", "file_list")
	p.Class = classWeb
	if err := p.register(scratchTool("file_write", false)); err == nil || !strings.Contains(err.Error(), "the files toolset, which its class has") {
		t.Fatalf("a profile whose class has the files toolset took file_write: %v", err)
	}
	p.Class = classWorkspace
	if err := p.register(scratchTool("file_list", true)); err == nil || !strings.Contains(err.Error(), "a core tool's name") {
		t.Fatalf("a write took a core tool's name: %v", err)
	}
	if len(coordToolOwners["file_write"]) != 1 || coordToolOwners["file_write"][0] != coordWorkspace {
		t.Fatal("a refused registration changed who owns file_write")
	}
}
