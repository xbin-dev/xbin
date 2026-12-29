package main

// tile_kids_files_test.go — several runs of one session on one tree of
// files (D409): whose edit a card shows, a write over a file another run
// changed, an image a sub-agent reads, the commands it leaves.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

func diffOf(c map[string]any) (old, now string) {
	for _, x := range c["content"].([]any) {
		if d := x.(map[string]any); d["type"] == "diff" {
			old, _ = d["oldText"].(string)
			now, _ = d["newText"].(string)
		}
	}
	return old, now
}

// TestTileKidsDiffsAreTheirOwn: a sub-agent edits a file right before and
// right after the conversation's edit of it is made, while that one's card
// is being told: each card shows its own change and not the other's.
func TestTileKidsDiffsAreTheirOwn(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	path := filepath.Join(cwd, "a.txt")
	writeFile(t, path, "one\ntwo\nthree\n")
	edit := func(id, from, to string, gate chan struct{}) tileReply {
		return tileReply{Gate: gate, Calls: []tileFakeCall{fcall(id, "edit", map[string]any{"path": "a.txt", "old_string": from, "new_string": to, "summary": "Edit"})}}
	}
	before, after := make(chan struct{}), make(chan struct{}) // the sub-agent's two edits may go
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.results() == 0:
			return edit("e1", "one", "ONE", before)
		case r.kid() && r.results() == 1:
			return edit("e2", "three", "THREE", after)
		case r.kid():
			return tileReply{Text: "Edited."}
		case r.results() == 0:
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", true)}}
		case r.results() == 1:
			return edit("e", "two", "TWO", nil)
		}
		return tileReply{Text: "Edited too."}
	}
	content := func(want string) func() bool {
		return func() bool { b, _ := os.ReadFile(path); return string(b) == want }
	}
	tileOpened = func(ss *tileSession) {
		tap := ss.eng.hub.tap
		ss.eng.hub.tap = func(ev *Event) { // on the conversation's own goroutine: what it does next waits
			v, _ := ev.Data.(map[string]any)
			mine := ev.Type == evMessage && ev.Run == ss.root
			if mine && v["role"] == "tool" && v["toolCallId"] == "e" && strings.HasPrefix(fmt.Sprint(v["content"]), "edited") {
				close(after)
				waitFor(t, "the edit after it", content("ONE\nTWO\nTHREE\n"))
			}
			tap(ev)
			if mine && v["role"] == "assistant" && strings.Contains(fmt.Sprint(v["toolCalls"]), "TWO") {
				close(before)
				waitFor(t, "the edit before it", content("ONE\ntwo\nthree\n"))
			}
		}
	}
	t.Cleanup(func() { tileOpened = nil })
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h.prompt("go")
	for id, want := range map[string][2]string{
		"2-e1": {"one\ntwo\nthree\n", "ONE\ntwo\nthree\n"},
		"e":    {"ONE\ntwo\nthree\n", "ONE\nTWO\nthree\n"},
		"2-e2": {"ONE\nTWO\nthree\n", "ONE\nTWO\nTHREE\n"},
	} {
		if old, now := diffOf(h.tool(from, end, id).merged); old != want[0] || now != want[1] {
			t.Errorf("card %s: %q to %q, want %q", id, old, now, want)
		}
	}
}

// TestTileKidsWriteOver: the conversation read a file, a sub-agent changed
// it, and the conversation writes it whole: refused, with whose change it
// would undo; read again, the same write is made. So is one over a file that
// a sub-agent's command changed, though nobody knows whose that was. One's
// own changes, and new files, are never in the way.
func TestTileKidsWriteOver(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "old\n")
	writeFile(t, filepath.Join(cwd, "b.txt"), "old\n")
	f := newTileFakeModel(t, nil)
	call := func(name string, args map[string]any) tileReply {
		args["summary"] = "Do it"
		return tileReply{Calls: []tileFakeCall{fcall("", name, args)}}
	}
	kid := []tileReply{
		call("write", map[string]any{"path": "a.txt", "content": "the sub-agent's\n"}),
		call("bash", map[string]any{"command": "echo generated > b.txt"}),
		{Text: "Changed both."},
	}
	own := []tileReply{
		call("read", map[string]any{"path": "a.txt"}),
		call("read", map[string]any{"path": "b.txt"}),
		{Calls: []tileFakeCall{spawn("k", "helper", "help", false)}},
		call("write", map[string]any{"path": "a.txt", "content": "mine\n"}),
		call("read", map[string]any{"path": "a.txt"}),
		call("write", map[string]any{"path": "a.txt", "content": "mine\n"}),
		call("write", map[string]any{"path": "a.txt", "content": "mine again\n"}),
		call("write", map[string]any{"path": "b.txt", "content": "mine\n"}),
		call("read", map[string]any{"path": "b.txt"}),
		call("write", map[string]any{"path": "b.txt", "content": "mine\n"}),
		call("write", map[string]any{"path": "c.txt", "content": "new\n"}),
		{Text: "End."},
	}
	f.script = func(r *tileReq) tileReply {
		if r.kid() {
			return kid[r.results()]
		}
		return own[r.results()]
	}
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("go")
	res := toolResults(f)
	if !strings.HasPrefix(res[3], "error: not written: your sub-agent #2 (helper) changed "+filepath.Join(cwd, "a.txt")) {
		t.Fatalf("the first write: %q", res[3])
	}
	if !strings.HasPrefix(res[7], "error: not written: somebody else, or a command, changed "+filepath.Join(cwd, "b.txt")) {
		t.Fatalf("the write over what a command changed: %q", res[7])
	}
	for _, i := range []int{5, 6, 9, 10} {
		if !strings.HasPrefix(res[i], "wrote ") {
			t.Errorf("write %d: %q", i, res[i])
		}
	}
	for name, want := range map[string]string{"a.txt": "mine again\n", "b.txt": "mine\n", "c.txt": "new\n"} {
		if b, _ := os.ReadFile(filepath.Join(cwd, name)); string(b) != want {
			t.Errorf("%s is %q", name, b)
		}
	}
}

// toolResults are the answers to the conversation's tool calls so far.
func toolResults(f *tileFakeModel) (res []string) {
	turns := f.calls("turn")
	for _, m := range turns[len(turns)-1].Msgs {
		if m["role"] == "tool" {
			res = append(res, stripReminder(msgText(m)))
		}
	}
	return res
}

// TestTileWriteOverSomebodyElse: somebody outside the session changes a file
// that the agent has read, and the agent writes it whole: refused until it is
// read again, also after an edit of another part of it, and in the session's
// next process. A file it never read, and one it has read as it is, are
// written.
func TestTileWriteOverSomebodyElse(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	at := func(name string) string { return filepath.Join(cwd, name) }
	for _, n := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		writeFile(t, at(n), "one\ntwo\n")
	}
	type step struct {
		first func() // what somebody does before it
		reply tileReply
	}
	call := func(name string, args map[string]any) tileReply {
		args["summary"] = "Do it"
		return tileReply{Calls: []tileFakeCall{fcall("", name, args)}}
	}
	read := func(name string) tileReply { return call("read", map[string]any{"path": name}) }
	write := func(name string) tileReply { return call("write", map[string]any{"path": name, "content": "mine\n"}) }
	theirs := func(name string) func() { return func() { writeFile(t, at(name), "one\ntwo\nTHEIRS\n") } }
	f := newTileFakeModel(t, nil)
	run := func(h *tileHarness, steps []step) []string {
		t.Helper()
		was := 0
		if len(f.calls("turn")) > 0 {
			was = len(toolResults(f))
		}
		steps = append(steps, step{reply: tileReply{Text: "End."}})
		f.script = func(r *tileReq) tileReply {
			s := steps[r.results()-was]
			if s.first != nil {
				s.first()
			}
			return s.reply
		}
		h.prompt("go")
		return toolResults(f)[was:]
	}
	env := tileTestEnv(t, f)
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	refused := func(what, got, name string) {
		t.Helper()
		if !strings.HasPrefix(got, "error: not written: somebody else, or a command, changed "+at(name)+" since you last read it") {
			t.Errorf("%s: %q", what, got)
		}
		if b, _ := os.ReadFile(at(name)); !strings.Contains(string(b), "THEIRS") {
			t.Errorf("%s: their change is gone: %q", what, b)
		}
	}
	wrote := func(what, got string) {
		t.Helper()
		if !strings.HasPrefix(got, "wrote ") {
			t.Errorf("%s: %q", what, got)
		}
	}

	res := run(h, []step{
		{reply: read("a.txt")},
		{first: theirs("a.txt"), reply: write("a.txt")},
		{reply: read("b.txt")},
		{first: theirs("b.txt"), reply: call("edit", map[string]any{"path": "b.txt", "old_string": "one", "new_string": "ONE"})},
		{reply: write("b.txt")},
		{first: theirs("c.txt"), reply: write("c.txt")},
		{reply: read("d.txt")},
		{reply: write("d.txt")},
		{reply: write("d.txt")},
	})
	refused("a changed file", res[1], "a.txt")
	if b, _ := os.ReadFile(at("b.txt")); !strings.HasPrefix(res[3], "edited ") || string(b) != "ONE\ntwo\nTHEIRS\n" {
		t.Errorf("an edit of a changed file: %q, it is %q", res[3], b)
	}
	refused("it has edited another part", res[4], "b.txt")
	wrote("a file it never read", res[5])
	wrote("a file as it read it", res[7])
	wrote("a file as it wrote it", res[8])
	res = run(h, []step{{reply: read("a.txt")}, {reply: write("a.txt")}})
	wrote("read again", res[1])
	sid, _ := h.c.Session()
	h.close()

	theirs("a.txt")()
	if h, err = startTile(t, env, cwd, tileStart{resume: sid}); err != nil {
		t.Fatal(err)
	}
	res = run(h, []step{{reply: write("a.txt")}, {reply: write("d.txt")}})
	refused("changed while the session was closed", res[0], "a.txt")
	wrote("not changed since", res[1])
	res = run(h, []step{{reply: read("a.txt")}, {reply: write("a.txt")}})
	wrote("read again in the new process", res[1])
}

// TestTileKidsImage: an image a sub-agent reads is shown to the sub-agent,
// in its own conversation, and not to the one it works for.
func TestTileKidsImage(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "p.png"), tinyPNG(t, 4, 3), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.results() == 0:
			return tileReply{Calls: []tileFakeCall{fcall("r", "read", map[string]any{"path": "p.png", "summary": "Look"})}}
		case r.kid():
			return tileReply{Text: "Seen."}
		case r.results() == 0:
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "look", false)}}
		}
		return tileReply{Text: "End."}
	}
	env := tileTestEnv(t, f)
	env.LLMModels = []acp.ConnectorModel{{ID: "gpt-4o"}}
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("go")
	for _, r := range f.calls("turn") {
		has := strings.Contains(string(r.raw), "data:image/png;base64")
		if want := r.kid() && r.results() == 1; has != want {
			t.Errorf("an image in the request (sub-agent %v, %d results): %v, want %v", r.kid(), r.results(), has, want)
		}
	}
}

// TestTileKidsJobs: a sub-agent reads the conversation's job from its start
// though the conversation has read it already, and leaves the
// conversation's place as it was; it can't stop it; the job it leaves
// running itself is stopped with it, which its answer says.
func TestTileKidsJobs(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	cwd := t.TempDir()
	f := newTileFakeModel(t, nil)
	call := func(name string, args map[string]any) tileReply {
		args["summary"] = "Do it"
		return tileReply{Calls: []tileFakeCall{fcall("", name, args)}}
	}
	kid := []tileReply{
		call("bash_output", map[string]any{"job": 1}),
		call("bash_kill", map[string]any{"job": 1}),
		call("bash", map[string]any{"command": "echo mine; exec sleep 300", "background": true}),
		{Text: "The server runs."},
	}
	own := []tileReply{
		call("bash", map[string]any{"command": "echo first; while [ ! -e go ]; do sleep 0.02; done; echo second; exec sleep 300", "background": true}),
		call("bash_output", map[string]any{"job": 1}),
		{Calls: []tileFakeCall{spawn("k", "helper", "help", false)}},
		call("bash", map[string]any{"command": "touch go"}),
		call("bash_output", map[string]any{"job": 1}),
		{Text: "End."},
	}
	env := tileTestEnv(t, f)
	said := func(word string) { // the job has said it, however long the machine takes to run it
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			found := false
			_ = filepath.WalkDir(env.StateDir, func(p string, d os.DirEntry, err error) error {
				if err == nil && strings.HasSuffix(p, ".out") {
					b, _ := os.ReadFile(p)
					found = found || strings.Contains(string(b), word+"\n")
				}
				return nil
			})
			if found {
				return
			}
		}
		t.Errorf("the job never said %q", word)
	}
	f.script = func(r *tileReq) tileReply {
		if r.kid() {
			return kid[r.results()]
		}
		switch r.results() { // before it reads the job
		case 1:
			said("first")
		case 4:
			said("second")
		}
		return own[r.results()]
	}
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h.prompt("go")
	var kidRes, ownRes []string
	for _, r := range f.calls("turn") {
		var res []string
		for _, m := range r.Msgs {
			if m["role"] == "tool" {
				res = append(res, stripReminder(msgText(m)))
			}
		}
		if r.kid() {
			kidRes = res
		} else {
			ownRes = res
		}
	}
	if !strings.HasPrefix(kidRes[0], "first\n") || !strings.Contains(kidRes[1], "job 1 isn't yours") {
		t.Fatalf("the sub-agent's results %q", kidRes)
	}
	if !strings.Contains(ownRes[1], "first") || strings.Contains(ownRes[4], "first") || !strings.Contains(ownRes[4], "second") {
		t.Fatalf("the conversation's results %q", ownRes)
	}
	if want := "The server runs.\n\n[xbin: stopped with the sub-agent, which had left them running: job 2 (echo mine; exec sleep 300)]"; firstTextOf(h.tool(from, end, "k").merged) != want || !strings.Contains(ownRes[2], want) {
		t.Fatalf("its answer %q", ownRes[2])
	}
	ss := open()
	for n, running := range map[int]bool{1: true, 2: false} {
		if j, err := ss.db.job(ss.root, n); err != nil || j.running() != running {
			t.Errorf("job %d after the prompt: %+v %v", n, j, err)
		}
	}
}

// TestTileKidsTrace: "Inspect request" on what a sub-agent said finds the
// request that wrote it, by the message's id on the wire; "Diagnose" on its
// card, the call that started it, leads to its run.
func TestTileKidsTrace(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Text: "From below."}
		case r.results() == 0:
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help below", true)}}
		}
		return tileReply{Text: "End."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h.prompt("go")
	evs, _ := h.under(from, end, "a")
	msg, _ := evs[0]["messageId"].(string)
	steps := traceOver(t, h.c.Trace, "steps", map[string]any{"kinds": []string{"msg", "tool"}})
	said, started := map[string]any{}, map[string]any{}
	for _, x := range steps["items"].([]any) {
		st := x.(map[string]any)
		if st["msg"] == msg {
			said = st
		}
		if st["id"] == "a" {
			started = st
		}
	}
	if said["run"] != "2" || said["role"] != "assistant" || started["run"] != "1" || started["spawned"] != "run:2" {
		t.Fatalf("message %q: %v; its start %v", msg, said, started)
	}
	calls := traceOver(t, h.c.Trace, "calls", map[string]any{"fields": []string{"run"}})
	for n := 1; n <= int(calls["total"].(float64)); n++ {
		c := traceOver(t, h.c.Trace, "call", map[string]any{"n": n})
		if b, _ := json.Marshal(c); c["run"] == "2" && strings.Contains(string(b), msg) {
			return
		}
	}
	t.Fatalf("no request of the sub-agent's names its message %q", msg)
}
