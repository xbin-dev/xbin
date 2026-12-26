package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type changesAnswer struct {
	Repos []repoChange `json:"repos"`
	Count int          `json:"count"`
	Add   int          `json:"add"`
	Del   int          `json:"del"`
}

func changesOf(t *testing.T, fx *projFix, c caller, run int64, q string) (changesAnswer, int, string) {
	t.Helper()
	w := callAs(t, fx.mux, c, "GET", fmt.Sprintf("/runs/%d/task/changes%s", run, q), nil)
	var a changesAnswer
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
	}
	var e struct{ Refusal string }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return a, w.Code, e.Refusal
}

// A task's change is what its branch has over the default one: committed,
// not committed, and files git doesn't know yet; a file's patch by its name.
func TestTaskChanges(t *testing.T) {
	fx := newProjFix(t)
	p, k, run := readyTask(t, fx, nil)
	co := filepath.Join(k.Dir, "web")
	if a, code, _ := changesOf(t, fx, asAlice, run, ""); code != 200 || a.Count != 0 {
		t.Fatalf("before anything: %d %+v", code, a)
	}
	put := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(co, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(co, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("src/a file.txt", "one\ntwo\nthree\n")
	put("pic.png", "\x89PNG\x00\x00")
	gitRun(t, co, "add", ".")
	gitRun(t, co, "commit", "-q", "-m", "two files")
	gitRun(t, co, "mv", "README.md", "docs.md")      // staged, not committed
	put("src/a file.txt", "one\nTWO\nthree\nfour\n") // over what was committed
	put("-new.txt", "never added\n")                 // unknown to git, a name like an option
	waitJobsDone(t, fx, p.ID)
	k, _ = fx.ag.db.taskByN(p.ID, k.N)
	a, code, _ := changesOf(t, fx, asAlice, run, "")
	if code != 200 || len(a.Repos) != 1 {
		t.Fatalf("changes: %d %+v", code, a)
	}
	r := a.Repos[0]
	got := map[string]changedFile{}
	for _, f := range r.Files {
		got[f.Path] = f
	}
	want := map[string]changedFile{
		"src/a file.txt": {Path: "src/a file.txt", Status: "added", Add: 4},
		"pic.png":        {Path: "pic.png", Status: "added", Binary: true},
		"docs.md":        {Path: "docs.md", From: "README.md", Status: "renamed"},
		"-new.txt":       {Path: "-new.txt", Status: "added"},
	}
	for name, f := range want {
		if got[name] != f {
			t.Errorf("%s: %+v, want %+v", name, got[name], f)
		}
	}
	if len(got) != len(want) || a.Count != 4 || a.Add != 4 || a.Del != 0 || r.Repo != "acme/web" || r.Base != "main" || r.Branch != k.Branch {
		t.Errorf("the sums: %+v (%d files)", a, len(got))
	}
	// kept on the task, which didn't change by being looked at
	k2, _ := fx.ag.db.taskByN(p.ID, k.N)
	if v := fx.ag.db.projTaskView(nil, k2); v.Change == nil || *v.Change != (TaskChange{4, 4, 0}) || k2.UpdatedMs != k.UpdatedMs {
		t.Errorf("kept: %+v (updated %d, was %d)", v.Change, k2.UpdatedMs, k.UpdatedMs)
	}
	patch := func(q string) (string, bool, int) {
		t.Helper()
		w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/runs/%d/task/changes/web?%s", run, q), nil)
		var out struct {
			Patch  string
			Binary bool
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Patch, out.Binary, w.Code
	}
	if s, _, _ := patch("path=src%2Fa+file.txt"); !strings.Contains(s, "\n+TWO\n") || strings.Contains(s, "+two") {
		t.Errorf("a file as it is now:\n%s", s)
	}
	if s, _, _ := patch("path=-new.txt"); !strings.Contains(s, "\n+never added\n") {
		t.Errorf("an untracked file:\n%s", s)
	}
	if s, _, _ := patch("path=docs.md&from=README.md"); !strings.Contains(s, "rename from README.md") {
		t.Errorf("a rename:\n%s", s)
	}
	if s, bin, _ := patch("path=pic.png"); s != "" || !bin {
		t.Errorf("a binary file: %v %q", bin, s)
	}
	for _, bad := range []string{"path=", "path=%2Fetc%2Fpasswd", "path=..%2F..%2Fx", "path=a&from=..%2Fx"} {
		if _, _, code := patch(bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if s, _, code := patch("path=:(top)README.md"); code != 200 || s != "" {
		t.Errorf("pathspec magic: %d %q", code, s)
	}
	// not Bob's to see; not a task's: no such thing
	if _, code, _ := changesOf(t, fx, asBob, run, ""); code != 404 {
		t.Errorf("a stranger: %d", code)
	}
}

// A sandbox that sleeps is not woken by a look; it is when asked to by who
// takes part. A cleaned-up task says so.
func TestTaskChangesAsleepAndCleaned(t *testing.T) {
	fx := newProjFix(t)
	p, k, run := readyTask(t, fx, nil)
	if w := callAs(t, fx.mux, asAlice, "POST", "/sandboxes/"+sandboxRef("apps/cs", fx.box.ID)+"/stop", map[string]any{}); w.Code >= 300 {
		t.Fatalf("stop: %d %s", w.Code, w.Body)
	}
	if _, code, why := changesOf(t, fx, asAlice, run, ""); code != 409 || why != "asleep" {
		t.Fatalf("asleep: %d %q", code, why)
	}
	if _, code, _ := changesOf(t, fx, asAlice, run, "?start=1"); code != 200 {
		t.Fatalf("woken: %d", code)
	}
	if err := fx.ag.db.setTask(k.ID, map[string]any{"ws": wsCleaned}); err != nil {
		t.Fatal(err)
	}
	if _, code, why := changesOf(t, fx, asAlice, run, ""); code != 409 || why != "cleaned" {
		t.Fatalf("cleaned: %d %q", code, why)
	}
	_ = p
}

func TestClipPatch(t *testing.T) {
	two := "head\n@@ -1 +1 @@\n-a\n+b\n@@ -9 +9 @@\n-c\n+dddddddddd\n"
	if s, cut := clipPatch(two, len(two)); s != two || cut {
		t.Fatal("what fits is left alone")
	}
	if s, cut := clipPatch(two, len(two)-4); s != "head\n@@ -1 +1 @@\n-a\n+b\n" || !cut {
		t.Fatalf("at a hunk: %q", s)
	}
	if s, _ := clipPatch("@@ -1 +1 @@\n-aaa\n+bbb\n", 18); s != "@@ -1 +1 @@\n-aaa\n" {
		t.Fatalf("one hunk, at a line: %q", s)
	}
}
