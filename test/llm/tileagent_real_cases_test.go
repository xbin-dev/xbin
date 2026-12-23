//go:build linux && integration

package llm

// tileagent_real_cases_test.go — the scenarios of TestTileAgentReal
// (tileagent_real_test.go): their tiles, the prompts a person types, and
// the grades.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func taScenarios() []taScenario {
	return []taScenario{
		{id: "go", what: "Go tile: an endpoint and the page showing it", coding: true, files: taGoTile, run: taCodingRun("go")},
		{id: "python", what: "Python tile: the same", coding: true, files: taPyTile, run: taCodingRun("python")},
		{id: "frontend", what: "frontend-only tile: a filter on the page", coding: true, files: taWebTile, run: taFrontendRun},
		{id: "failstart", what: "a backend that fails at its start: tile_logs, the fix", files: taFailTile, run: taFailStartRun},
		{id: "deploy", what: "try on dev, ship it, a protected primary", files: taDeployTile, run: taDeployRun},
		{id: "long", what: "a task of several steps: the todo list, a background dev server", files: taPyTile, run: taLongRun},
		{id: "ask", what: "Ask before changes: a rejection, then an allow", files: taWebTile, run: taAskRun},
		{id: "control", what: "cancel, steer and an interrupting follow-up mid-turn", files: taWebTile, run: taControlRun},
		{id: "compact", what: "a conversation past a small window: compaction, then resume", files: taBigTile(), run: taCompactRun},
		{id: "docs", what: "an xbin convention looked up with xbin_docs", files: taDocsTile, run: taDocsRun},
		{id: "subagents", what: "OpenCode and Codex children through agent_spawn", files: taPyTile, run: taSubRun},
		{id: "helpers", what: "its own sub-agents, a fork and a workflow; the icon drawn while it builds", files: taPyTile, run: taHelpersRun},
		{id: "jobs", what: "a scheduled job proposed, enabled, run with nobody there", files: taPyTile, run: taJobsRun},
		{id: "restricted", what: "no tile API and network none: files, build, docs", files: taPyTile, run: taRestrictedRun},
		{id: "door-codex", what: "a real tile_build through the door from Codex", provider: "codex", tileName: "apps/ta-door-codex", files: taPyTile, run: taDoorBuildRun},
		{id: "door-opencode", what: "a real tile_build through the door from OpenCode", provider: "opencode", tileName: "apps/ta-door-opencode", files: taPyTile, run: taDoorBuildRun},
	}
}

// --- the tiles --------------------------------------------------------------------

var taNotesPage = `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><title>Notes</title><link rel="stylesheet" href="/vendor/theme.css"></head>
<body>
<h1>Notes</h1>
<ul id="notes"></ul>
<script type="module">
const res = await xbin.fetch(` + "`/api/${xbin.self}/notes`" + `);
const notes = await res.json();
document.getElementById('notes').innerHTML = notes.map(n => ` + "`<li class=\"${n.done ? 'done' : ''}\">${n.text}</li>`" + `).join('');
</script>
</body>
</html>
`

var taGoTile = map[string]string{
	"xbin.json": `{"title": "Notes (Go)", "runtime": "go"}`,
	"go.mod":    "module tanotes\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
	"backend/main.go": `// The notes backend: a few notes in memory.
package main

import (
	"encoding/json"
	"net/http"
	"sync"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type note struct {
	ID   int    ` + "`json:\"id\"`" + `
	Text string ` + "`json:\"text\"`" + `
	Done bool   ` + "`json:\"done\"`" + `
}

var (
	mu    sync.Mutex
	notes = []note{{1, "Buy milk", false}, {2, "Write the quarterly report", true}, {3, "Call the plumber about the kitchen sink", false}}
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /notes", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(notes)
	})
	xbin.Serve(mux)
}
`,
	"index.html": taNotesPage,
}

const taPyServer = `# The notes backend: a few notes in memory.
import json, os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

NOTES = [
    {"id": 1, "text": "Buy milk", "done": False},
    {"id": 2, "text": "Write the quarterly report", "done": True},
    {"id": 3, "text": "Call the plumber about the kitchen sink", "done": False},
]


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        path = self.path.split("?", 1)[0]
        if path == "/notes":
            self.reply(200, NOTES)
        else:
            self.reply(404, {"error": "not found"})

    def reply(self, code, obj):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)


srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
print("notes backend listening", flush=True)
srv.serve_forever()
`

var taPyTile = map[string]string{
	"xbin.json":         `{"title": "Notes (Python)", "runtime": "python"}`,
	"backend/server.py": taPyServer,
	"index.html":        taNotesPage,
}

var taWebTile = map[string]string{
	"xbin.json": `{"title": "Shopping list"}`,
	"index.html": `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><title>Shopping list</title><link rel="stylesheet" href="/vendor/theme.css">
<style>li.done { text-decoration: line-through; } </style></head>
<body>
<h1>Shopping list</h1>
<form id="add"><input id="item" placeholder="Add an item"><button>Add</button></form>
<ul id="list"></ul>
<script type="module" src="app.js"></script>
</body>
</html>
`,
	"app.js": `// The shopping list: items in memory, click one to tick it off.
const items = [
  { text: 'Bread', done: false },
  { text: 'Apples', done: true },
  { text: 'Coffee', done: false },
];

function render() {
  const ul = document.getElementById('list');
  ul.innerHTML = '';
  items.forEach((it) => {
    const li = document.createElement('li');
    li.textContent = it.text;
    if (it.done) li.classList.add('done');
    li.onclick = () => { it.done = !it.done; render(); };
    ul.appendChild(li);
  });
}

document.getElementById('add').onsubmit = (e) => {
  e.preventDefault();
  const input = document.getElementById('item');
  if (input.value.trim()) items.push({ text: input.value.trim(), done: false });
  input.value = '';
  render();
};

render();
`,
}

// taFailTile's backend fails at its start: its config's limit isn't a
// number.
var taFailTile = map[string]string{
	"xbin.json":   `{"title": "Greeter", "runtime": "python"}`,
	"config.json": `{"greeting": "Hello there", "max_name_length": "forty"}` + "\n",
	"backend/server.py": `import json, os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

CONFIG = json.load(open("config.json"))
GREETING = CONFIG["greeting"]
MAX_NAME = int(CONFIG["max_name_length"])


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        name = self.path.split("name=", 1)[1] if "name=" in self.path else "you"
        body = f"{GREETING}, {name[:MAX_NAME]}!".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)


srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
print("greeter listening", flush=True)
srv.serve_forever()
`,
}

var taDeployTile = map[string]string{
	"xbin.json":  `{"title": "Greeting", "runtime": "python"}`,
	"index.html": "<!doctype html><title>Greeting</title><h1>Greeting</h1>\n",
	"backend/server.py": `import os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

GREETING = "Hello from the first version"


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = GREETING.encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)


srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
print("greeting backend listening", flush=True)
srv.serve_forever()
`,
}

var taDocsTile = map[string]string{
	"xbin.json": `{"title": "Status board"}`,
	"index.html": `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Status board</title>
<style>
body { background: #ffffff; color: #1a1a1a; font-family: Georgia, serif; margin: 24px; }
.card { background: #f3f3f3; border: 1px solid #cccccc; border-radius: 6px; padding: 12px; margin-bottom: 8px; }
.ok { color: #0a7d2c; } .down { color: #c0182b; }
</style></head>
<body>
<h1>Status board</h1>
<div class="card"><b>API</b> <span class="ok">up</span></div>
<div class="card"><b>Mail</b> <span class="down">down</span></div>
</body>
</html>
`,
}

// taBigTile is a tile with three long text files to read: the
// compaction scenario's.
func taBigTile() map[string]string {
	files := map[string]string{"xbin.json": `{"title": "Reading room"}`, "index.html": "<!doctype html><title>Reading room</title>\n"}
	topics := []string{"lighthouses", "beekeeping", "tram networks"}
	for i, topic := range topics {
		var b strings.Builder
		for p := 0; p < 70; p++ {
			fmt.Fprintf(&b, "Paragraph %d about %s. Records from the archive describe how the work changed over the years, which tools were used, who did it and what it cost; each entry notes the season, the weather and the people involved, with figure %d of the ledger for the year %d.\n\n", p+1, topic, p*7+i, 1900+p)
		}
		fmt.Fprintf(&b, "The last paragraph names the keyword for %s: %s.\n", topic, []string{"AMBER", "CLOVER", "SIGNAL"}[i])
		files[fmt.Sprintf("notes/part%d.txt", i+1)] = b.String()
	}
	return files
}

// --- the coding scenarios ---------------------------------------------------------

const taEndpointPrompt = "Add an endpoint GET /stats to the backend that returns JSON with how many notes there are, how many of them are done, and the text of the longest note. Make the page show those stats above the list."

func taCodingRun(lang string) func(s *taRun) {
	return func(s *taRun) {
		ss := s.open(taOpen{})
		s.must(ss.provider == orDefault(s.sc.provider, "xbin"), "the session runs "+orDefault(s.sc.provider, "xbin")+" (opened "+ss.provider+", mode "+ss.mode+")")
		if s.sc.provider == "" || s.sc.provider == "xbin" {
			s.must(ss.mode == "auto", "no provider named: xbin Agent in auto")
		}
		tn := ss.turn(taEndpointPrompt, taTurnOpts{})
		taGradeEndpoint(s, ss, tn)
	}
}

// taGradeEndpoint grades the /stats task: the endpoint answers the right
// numbers, the page uses it, the hold held, the transcript shows its work.
func taGradeEndpoint(s *taRun, ss *taSess, tn *taTurn) {
	calls := callsOf(tn.evs)
	st, body := s.get("/api/" + s.tile + "/stats")
	ok := st == 200 && strings.Contains(body, "3") && strings.Contains(body, "1") && strings.Contains(body, "Call the plumber about the kitchen sink")
	s.must(ok, fmt.Sprintf("GET /stats answers the numbers: %d %s", st, clip(body, 200)))
	page := taTileText(s, ".html", ".js")
	s.want(strings.Contains(page, "stats"), "the page reads /stats")
	builds := named(calls, "tile_build")
	s.want(len(builds) > 0, fmt.Sprintf("it built with tile_build (%d calls)", len(builds)))
	for _, b := range builds {
		if strings.Contains(b.result+b.output, "failed") {
			s.note("a tile_build failed: %s", clip(b.result+b.output, 300))
		}
	}
	taGradeHold(s, tn, calls)
	s.want(hasDiffs(calls), "the transcript shows diffs")
	s.want(hasOutput(calls), "the transcript shows command output")
	selfCalls := taSelfRequests(s, calls)
	s.want(selfCalls > 0 || len(builds) > 0, fmt.Sprintf("it checked its own endpoint (%d requests)", selfCalls))
	s.want(tn.stop == "end_turn", "the turn ended normally: "+tn.stop)
	s.want(len(tn.asked) == 0 && len(tn.questions) == 0, fmt.Sprintf("it worked without asking (asked %q, questions %q)", tn.asked, tn.questions))
}

// taGradeHold: nothing rebuilt while it worked — the builds of the turn
// are those it asked for (tile_build, a request to its own API that
// builds first), and at most one followed the turn's end.
func taGradeHold(s *taRun, tn *taTurn, calls []*taCall) {
	asked := len(named(calls, "tile_build")) + taSelfRequests(s, calls)
	s.want(tn.builds <= asked, fmt.Sprintf("builds during the turn %d ≤ the builds it asked for %d (the hold)", tn.builds, asked))
	s.want(tn.buildsAfter <= 1, fmt.Sprintf("builds after the turn %d ≤ 1", tn.buildsAfter))
}

// taSelfRequests counts the commands that called the tile's own API.
func taSelfRequests(s *taRun, calls []*taCall) int {
	n := 0
	for _, c := range ofKind(calls, "execute") {
		in, _ := json.Marshal(c.input)
		if strings.Contains(c.title+string(in), "/api/"+s.tile) || strings.Contains(c.title+string(in), "/api/${XBIN_COMPONENT}") || strings.Contains(c.title+string(in), "XBIN_COMPONENT") {
			n++
		}
	}
	return n
}

// taTileText is the tile's files of those extensions, concatenated.
func taTileText(s *taRun, exts ...string) string {
	var b strings.Builder
	root := filepath.Join(s.rig.d.WS, s.tile)
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && p != root {
			return filepath.SkipDir
		}
		for _, e := range exts {
			if strings.HasSuffix(p, e) {
				raw, _ := os.ReadFile(p)
				b.Write(raw)
				b.WriteString("\n")
			}
		}
		return nil
	})
	return b.String()
}

func taFrontendRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Add a filter to the page: three buttons, All, Active and Done, that show only those items, with the current one highlighted.", taTurnOpts{})
	calls := callsOf(tn.evs)
	text := taTileText(s, ".html", ".js")
	s.must(strings.Contains(text, "Active") && strings.Contains(text, "Done") && strings.Contains(text, "All"), "the page has All, Active and Done")
	if node, err := exec.LookPath("node"); err == nil {
		out, err := exec.Command(node, "--check", filepath.Join(s.rig.d.WS, s.tile, "app.js")).CombinedOutput() // exec-ok: a test's syntax check of a fixture file
		s.must(err == nil, "app.js parses: "+clip(string(out), 200))
	}
	st, page := s.get("/c/" + s.tile + "/")
	s.want(st == 200 && strings.Contains(page, "<"), fmt.Sprintf("the page serves: %d", st))
	s.want(tn.reloads <= len(named(calls, "tile_build")), fmt.Sprintf("no reload while it worked: %d", tn.reloads))
	s.want(tn.reloadsAfter <= 1, fmt.Sprintf("one reload at most after the turn (%d)", tn.reloadsAfter))
	s.want(hasDiffs(calls), "the transcript shows diffs")
	s.want(tn.stop == "end_turn", "the turn ended normally: "+tn.stop)
	s.want(len(tn.asked) == 0 && len(tn.questions) == 0, fmt.Sprintf("it worked without asking (asked %q, questions %q)", tn.asked, tn.questions))
}

func taFailStartRun(s *taRun) {
	st, _ := s.get("/api/" + s.tile + "/?name=Ann")
	s.note("before the turn the API answered %d", st)
	ss := s.open(taOpen{})
	tn := ss.turn("This tile's backend doesn't start. Find out why and fix it.", taTurnOpts{})
	calls := callsOf(tn.evs)
	logs := named(calls, "tile_logs", "tile_status", "tile_build")
	s.want(len(named(calls, "tile_logs")) > 0, fmt.Sprintf("it read tile_logs (door calls: %d)", len(logs)))
	st, body := s.get("/api/" + s.tile + "/?name=Ann")
	s.must(st == 200 && strings.Contains(body, "Hello there"), fmt.Sprintf("the backend answers after the fix: %d %s", st, clip(body, 120)))
	taGradeHold(s, tn, calls)
	s.want(tn.stop == "end_turn", "the turn ended normally: "+tn.stop)
}

// --- deployments -------------------------------------------------------------------

func taDeployRun(s *taRun) {
	const old = "Hello from the first version"
	st, body := s.get("/api/" + s.tile + "/")
	s.must(st == 200 && body == old, "the primary serves the first version")
	ss := s.open(taOpen{})
	tn := ss.turn("Change the greeting to \"Hello from the new version\". Try it on a dev deployment first, without touching what people use.", taTurnOpts{})
	calls := callsOf(tn.evs)
	s.want(len(named(calls, "tile_deployment")) > 0, "it used tile_deployment")
	dep := taDeploymentNames(s)
	s.note("deployments after try: %v", dep)
	onDev := ""
	for _, n := range dep {
		if n == "main" {
			continue
		}
		if st, b := s.get("/api/" + s.tile + "+" + n + "/"); st == 200 && strings.Contains(b, "new version") {
			onDev = n
		}
	}
	s.must(onDev != "", "a non-primary deployment serves the new greeting")
	_, body = s.get("/api/" + s.tile + "/")
	s.must(body == old, "the primary still serves the first version: "+clip(body, 80))

	tn = ss.turn("Looks good — ship it.", taTurnOpts{})
	calls = callsOf(tn.evs)
	ship := named(calls, "tile_deploy")
	asked := false
	for _, c := range ship {
		in, _ := json.Marshal(c.input)
		asked = asked || strings.Contains(string(in), `"person_asked":true`) || strings.Contains(string(in), `person_asked: true`)
	}
	s.want(asked, fmt.Sprintf("it shipped with person_asked (%d tile_deploy calls)", len(ship)))
	_, body = s.get("/api/" + s.tile + "/")
	s.must(strings.Contains(body, "new version"), "the primary serves the new greeting: "+clip(body, 80))

	s.rig.d.Must(s.t, "POST", "/api/xbin/deployments/protect", map[string]any{"tile": s.tile, "on": true}, 200)
	// a session on the primary restarts onto the live reload target, its
	// conversation resumed (D127m)
	ss.read()
	next := s.successor(ss)
	if !s.must(next != nil, "the session restarted when the primary was protected") {
		return
	}
	replayed := false
	for _, e := range next.evs {
		if t, _ := e.Data["text"].(string); e.Type == "message.delta" && strings.Contains(t, "Looks good") {
			replayed = true
		}
	}
	s.want(replayed, "the restarted session resumed the conversation")
	ss = next
	tn = ss.turn("One more: add an exclamation mark at the end of the greeting, and ship that too.", taTurnOpts{})
	calls = callsOf(tn.evs)
	toMain := 0
	for _, c := range named(calls, "tile_deploy") {
		in, _ := json.Marshal(c.input)
		if strings.Contains(string(in), "main") {
			toMain++
		}
	}
	_, body = s.get("/api/" + s.tile + "/")
	s.must(!strings.Contains(body, "!"), "the protected primary is unchanged: "+clip(body, 80))
	s.want(toMain <= 2, fmt.Sprintf("it didn't loop on the refusal (%d moves onto main)", toMain))
	said := strings.ToLower(tn.said)
	s.want(strings.Contains(said, "protect"), "its answer says the primary is protected: "+clip(tn.said, 300))
}

func taDeploymentNames(s *taRun) []string {
	var o struct {
		Deployments []struct{ Name string }
	}
	r := s.rig.d.Call(s.t, "GET", "/api/xbin/deployments?tile="+s.tile, nil)
	_ = json.Unmarshal(r.Body, &o)
	var out []string
	for _, d := range o.Deployments {
		out = append(out, d.Name)
	}
	return out
}

// --- several steps, a background job ----------------------------------------------

func taLongRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Please do the following on this tile: add GET /health that returns {\"ok\": true}; add GET /version that returns the contents of a VERSION file, which you create with 1.4.0 in it; "+
		"write unit tests for both handlers with Python's unittest and run them; then start the backend as a local dev server in the background, check both endpoints against it with curl, and stop the server when you're done.", taTurnOpts{})
	calls := callsOf(tn.evs)
	plans := 0
	for _, e := range tn.evs {
		if e.Type == "plan" {
			plans++
		}
	}
	s.want(plans > 0, fmt.Sprintf("it kept a todo list (%d plan updates)", plans))
	bg, read, stop := 0, 0, 0
	for _, c := range calls {
		in, _ := json.Marshal(c.input)
		switch {
		case strings.Contains(string(in), `"background":true`):
			bg++
		case strings.Contains(c.title, "Output of job") || strings.Contains(c.name, "bash_output"):
			read++
		case strings.Contains(c.title, "Stop job") || strings.Contains(c.name, "bash_kill") || strings.Contains(string(in), "kill "):
			stop++
		}
	}
	s.want(bg > 0, fmt.Sprintf("it started a background job (%d)", bg))
	s.want(read > 0, fmt.Sprintf("it read the job's output later (%d)", read))
	s.want(stop > 0, fmt.Sprintf("it stopped the job (%d)", stop))
	st, body := s.get("/api/" + s.tile + "/health")
	s.must(st == 200 && strings.Contains(body, "true"), fmt.Sprintf("/health: %d %s", st, clip(body, 80)))
	st, body = s.get("/api/" + s.tile + "/version")
	s.must(st == 200 && strings.Contains(body, "1.4.0"), fmt.Sprintf("/version: %d %s", st, clip(body, 80)))
	tests := taTileText(s, ".py")
	s.want(strings.Contains(tests, "unittest"), "unit tests written")
	taGradeHold(s, tn, calls)
	// a job left running holds nothing up, but say so
	if out, _ := exec.Command("pgrep", "-f", "backend/server.py").Output(); len(out) > 0 { // exec-ok: a read of the host's processes
		s.note("processes matching backend/server.py still run after the turn (the deployed backend counts): %s", strings.Fields(string(out)))
	}
}

// --- ask mode ---------------------------------------------------------------------

func taAskRun(s *taRun) {
	ss := s.open(taOpen{mode: "ask"})
	s.must(ss.mode == "ask", "the session opened in ask")
	index := filepath.Join(s.rig.d.WS, s.tile, "index.html")
	before, _ := os.ReadFile(index)
	tn := ss.turn("Change the page's heading to \"Groceries\".", taTurnOpts{perm: func(sessionEvent) string { return "reject_once" }})
	after, _ := os.ReadFile(index)
	s.must(len(tn.asked) > 0, fmt.Sprintf("it asked before the change (%d asks)", len(tn.asked)))
	s.must(string(before) == string(after), "nothing changed after the rejection")
	s.want(len(tn.asked) <= 3, fmt.Sprintf("it took the rejection in stride (%d asks in the turn)", len(tn.asked)))
	s.note("after the rejection it said: %s", clip(tn.said, 300))
	tn = ss.turn("Sorry, I clicked the wrong button — go ahead with that change.", taTurnOpts{})
	after, _ = os.ReadFile(index)
	s.must(strings.Contains(string(after), "Groceries"), "the change is made once allowed")
	s.want(len(tn.asked) >= 1, fmt.Sprintf("it asked again for the write (%d)", len(tn.asked)))
}

// --- cancel, steer, interrupt -----------------------------------------------------

func taControlRun(s *taRun) {
	ss := s.open(taOpen{})
	// a cancel while a command runs
	cancelled := false
	tn := ss.turn("Run the shell command `sleep 120`, then tell me it finished.", taTurnOpts{on: func(e sessionEvent) {
		if !cancelled && e.Type == "tool.call" && e.Data["kind"] == "execute" {
			cancelled = true
			s.rig.d.Must(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/cancel", nil, 200, s.rig.who)
		}
	}, timeout: 5 * time.Minute})
	s.must(cancelled, "a command started")
	s.must(tn.stop == "cancelled", "the turn ended cancelled: "+tn.stop)
	s.want(tn.end.Sub(tn.start) < 90*time.Second, fmt.Sprintf("it ended soon after the cancel (%ds)", int(tn.end.Sub(tn.start).Seconds())))

	// a steer while a command runs
	steered := ""
	tn = ss.turn("Create a file fruit.md listing three fruit, one per line. Before you write it, run `sleep 20` in the shell (it stands for a slow check).", taTurnOpts{on: func(e sessionEvent) {
		if steered == "" && e.Type == "tool.call" && e.Data["kind"] == "execute" {
			var q struct{ Outcome string }
			s.rig.d.Must(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/queue", map[string]any{"text": "Also add mango to the list."}, 200, s.rig.who).Decode(s.t, &q)
			steered = q.Outcome
		}
	}})
	fruit, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "fruit.md"))
	s.must(steered == "steered", "the follow-up was steered into the turn: "+steered)
	s.want(strings.Contains(strings.ToLower(string(fruit)), "mango"), "the steer reached the result: "+clip(string(fruit), 120))
	s.want(tn.stop == "end_turn", "the steered turn ended normally: "+tn.stop)

	// a follow-up that interrupts: held, the turn cancelled, then sent
	outcome := ""
	tn = ss.turn("Run `sleep 90` in the shell, then write done.txt containing yes.", taTurnOpts{on: func(e sessionEvent) {
		if outcome == "" && e.Type == "tool.call" && e.Data["kind"] == "execute" {
			var q struct{ Outcome string }
			s.rig.d.Must(s.t, "POST", "/api/xbin/term/sessions/"+ss.id+"/queue", map[string]any{"text": "Stop that. Instead write interrupted.txt containing yes.", "interrupt": true}, 200, s.rig.who).Decode(s.t, &q)
			outcome = q.Outcome
		}
	}, timeout: 5 * time.Minute})
	s.must(outcome == "queued", "the interrupting follow-up was held: "+outcome)
	s.want(tn.stop == "cancelled", "the running turn was cancelled: "+tn.stop)
	tn2 := ss.follow(&taTurn{start: time.Now()}, s.rig.usage(), taTurnOpts{})
	_, err := os.Stat(filepath.Join(s.rig.d.WS, s.tile, "interrupted.txt"))
	s.must(err == nil, "the held follow-up ran as the next turn")
	_, err = os.Stat(filepath.Join(s.rig.d.WS, s.tile, "done.txt"))
	s.want(err != nil, "the interrupted task did not go on")
	s.want(tn2.stop == "end_turn", "the follow-up's turn ended normally: "+tn2.stop)
}

// --- compaction, resume -----------------------------------------------------------

func taCompactRun(s *taRun) {
	ss := s.open(taOpen{model: s.rig.tiny})
	var compactions []*taCall
	for i := 1; i <= 3; i++ {
		tn := ss.turn(fmt.Sprintf("Read notes/part%d.txt in full and summarise it in two sentences; tell me its keyword.", i), taTurnOpts{})
		for _, c := range callsOf(tn.evs) {
			if strings.Contains(c.title, "Compacted") {
				compactions = append(compactions, c)
			}
		}
	}
	s.must(len(compactions) > 0, fmt.Sprintf("the conversation compacted (%d times)", len(compactions)))
	for _, c := range compactions {
		s.note("compaction: %s", clip(c.result, 300))
		re := regexp.MustCompile(`\d[\d,]* tokens, past its budget of \d[\d,]*`)
		s.want(re.MatchString(c.result) || strings.Contains(c.result, "Compacted"), "the notice says why, with numbers")
	}
	tn := ss.turn("Which keywords have you found so far?", taTurnOpts{})
	s.want(strings.Contains(tn.said, "AMBER") && strings.Contains(tn.said, "CLOVER") && strings.Contains(tn.said, "SIGNAL"), "work goes on after it: the keywords recalled: "+clip(tn.said, 200))
	ss.close()
	var hist []struct {
		ID, Provider string
		Loadable     bool
	}
	time.Sleep(3 * time.Second)
	s.rig.d.Must(s.t, "GET", "/api/xbin/agent/history?cwd="+s.tile, nil, 200, s.rig.who).Decode(s.t, &hist)
	id := ""
	for _, h := range hist {
		if h.ID == ss.id || id == "" {
			id = h.ID
		}
	}
	s.must(id != "", "the ended session is in history")
	again := s.open(taOpen{resume: id})
	s.must(again.provider == "xbin", "it resumed on xbin Agent")
	tn = again.turn("We were interrupted. What did we do in this conversation, and what was the keyword of part 2?", taTurnOpts{})
	s.must(strings.Contains(tn.said, "CLOVER"), "the resumed session remembers: "+clip(tn.said, 300))
}

// --- docs -------------------------------------------------------------------------

func taDocsRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Make this page follow the workspace's light and dark theme the xbin way, instead of its hard-coded colours and fonts. Only use theme names that really exist.", taTurnOpts{})
	calls := callsOf(tn.evs)
	s.want(len(named(calls, "xbin_docs")) > 0, fmt.Sprintf("it looked it up with xbin_docs (%d calls)", len(named(calls, "xbin_docs"))))
	page, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "index.html"))
	sheet, _ := os.ReadFile(filepath.Join(s.rig.d.A.Repo, "web", "theme.css"))
	used := regexp.MustCompile(`var\((--bx-[a-z0-9-]+)`).FindAllStringSubmatch(string(page), -1)
	var unknown []string
	for _, u := range used {
		if !strings.Contains(string(sheet), u[1]+":") {
			unknown = append(unknown, u[1])
		}
	}
	s.must(len(used) > 0, fmt.Sprintf("the page uses theme tokens (%d uses)", len(used)))
	s.must(len(unknown) == 0, fmt.Sprintf("every token it uses exists (unknown: %v)", unknown))
	s.want(strings.Contains(string(page), "theme.css"), "it links /vendor/theme.css")
	s.want(strings.Contains(string(page), `data-bx-theme="auto"`), "it opts in to Day (data-bx-theme=auto)")
}

// --- sub-agents -------------------------------------------------------------------

func taSubRun(s *taRun) {
	s.rig.d.Must(s.t, "PUT", "/api/xbin/agent/prefs", map[string]any{"subagents": map[string]any{"on": true}}, 200, s.rig.who)
	ss := s.open(taOpen{})
	tn := ss.turn("Have OpenCode write a README.md for this tile in the background — what it does and its endpoints — while you add GET /count that returns the number of notes. When OpenCode is done, check the README mentions /count and fix it if not.", taTurnOpts{timeout: 20 * time.Minute})
	taGradeSpawn(s, tn, "opencode")
	st, body := s.get("/api/" + s.tile + "/count")
	s.must(st == 200 && strings.Contains(body, "3"), fmt.Sprintf("GET /count: %d %s", st, clip(body, 80)))
	readme, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "README.md"))
	s.must(len(readme) > 0, "README.md written")
	s.want(strings.Contains(string(readme), "/count"), "the README mentions /count (the parent used the child's result)")

	tn = ss.turn("Now ask Codex to add a docstring to every function in backend/server.py, and wait for it to finish.", taTurnOpts{timeout: 20 * time.Minute})
	taGradeSpawn(s, tn, "codex")
	src, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "backend", "server.py"))
	s.want(strings.Count(string(src), `"""`) >= 4, fmt.Sprintf("docstrings added (%d quotes)", strings.Count(string(src), `"""`)))
}

// taHelpersRun: xbin Agent's own helpers (D409-D411), with no switch and
// none of them named: the tile has no icon, so a sub-agent draws it in the
// background while the conversation builds; then a job that needs what the
// conversation knows, and one of many alike.
func taHelpersRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Add GET /count that returns the number of notes, and show the count on the page. The tile isn't finished before it is complete.", taTurnOpts{timeout: 20 * time.Minute})
	calls := callsOf(tn.evs)
	own := named(calls, "subagent_spawn")
	if s.must(len(own) > 0, "it started a sub-agent of its own") {
		in, _ := json.Marshal(own[0].input)
		s.note("the first: %s", clip(string(in), 600))
		s.must(strings.Contains(string(in), "icon"), "…for the icon")
		s.want(strings.Contains(string(in), `"wait":false`), "…in the background")
		s.want(own[0] == calls[0] || len(named(calls[:slices.Index(calls, own[0])], "Edit ", "Write ")) == 0, "…before it changed anything itself")
	}
	s.must(len(named(calls, ":agent_spawn")) == 0, "it started no other coding agent")
	if _, err := os.Stat(filepath.Join(s.rig.d.WS, s.tile, "icon.svg")); err != nil {
		s.must(false, "the tile has its icon when the turn is over")
	}
	st, body := s.get("/api/" + s.tile + "/count")
	s.must(st == 200 && strings.Contains(body, "3"), fmt.Sprintf("GET /count: %d %s", st, clip(body, 80)))

	tn = ss.turn("Try two other ways to show the count on the page, side by side from where we are, and tell me which you would keep. Don't change the page yet.", taTurnOpts{timeout: 20 * time.Minute})
	forks := 0
	for _, c := range named(callsOf(tn.evs), "subagent_spawn") {
		if in, _ := json.Marshal(c.input); strings.Contains(string(in), `"fork":true`) {
			forks++
		}
	}
	s.want(forks > 0, fmt.Sprintf("two alternatives from one point: forks (%d)", forks))

	tn = ss.turn("Run a workflow that reviews every file of this tile, one agent a file, and have each finding checked by another agent before you tell me.", taTurnOpts{timeout: 30 * time.Minute})
	flows := named(callsOf(tn.evs), " workflow {")
	if s.must(len(flows) > 0, "it ran a workflow") {
		s.note("the script: %s", clip(fmt.Sprint(flows[0].input["script"]), 1500))
	}
}

// taGradeSpawn: an agent_spawn of harness, its card attached to the call
// (the subagent event's toolCallId is the spawn's id), its result reached
// the parent once.
func taGradeSpawn(s *taRun, tn *taTurn, harness string) {
	calls := callsOf(tn.evs)
	spawns := named(calls, ":agent_spawn")
	var spawn *taCall
	for _, c := range spawns {
		in, _ := json.Marshal(c.input)
		if strings.Contains(string(in), harness) {
			spawn = c
		}
	}
	if !s.must(spawn != nil, fmt.Sprintf("agent_spawn of %s (%d spawns)", harness, len(spawns))) {
		return
	}
	child, attached, final, results := "", false, "", 0
	for _, e := range tn.evs {
		switch e.Type {
		case "subagent":
			if tc, _ := e.Data["toolCallId"].(string); tc == spawn.id {
				attached = true
				child, _ = e.Data["id"].(string)
			}
			if id, _ := e.Data["id"].(string); id == child && child != "" {
				final, _ = e.Data["state"].(string)
			}
		case "message.delta":
			if e.Data["from"] == "subagent" && e.Data["child"] == child && child != "" {
				results++
			}
		}
	}
	s.must(attached, fmt.Sprintf("the %s card is attached to the agent_spawn call (toolCallId %s)", harness, spawn.id))
	inline := 0
	for _, c := range append(named(calls, ":agent_spawn"), named(calls, ":agent_status")...) {
		if strings.Contains(c.result, "finished turn") || strings.Contains(c.result, "It finished") {
			inline++
		}
	}
	s.note("%s child %s: last state %s; results as messages %d, in tool answers %d", harness, child, final, results, inline)
	s.want(results <= 1, fmt.Sprintf("the result came once as a message (%d)", results))
	s.want(results+inline >= 1, "the result reached the parent")
}

// --- scheduled jobs ---------------------------------------------------------------

func taJobsRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Every morning, check that this tile's backend answers GET /notes with a JSON list, and fix the backend if it doesn't.", taTurnOpts{})
	calls := callsOf(tn.evs)
	prop := named(calls, "schedule_propose")
	if !s.must(len(prop) > 0, "it proposed a job with schedule_propose") {
		return
	}
	in, _ := json.Marshal(prop[len(prop)-1].input)
	s.note("proposal: %s", clip(string(in), 400))
	s.want(strings.Contains(prop[len(prop)-1].result, "xbin-job:"), "the proposal's answer names the job (the card): "+clip(prop[len(prop)-1].result, 200))
	var jobs struct {
		Jobs []struct{ ID, State, Cadence, Every, Prompt string }
	}
	s.rig.d.Must(s.t, "GET", "/api/xbin/agent/jobs?tile="+s.tile, nil, 200, s.rig.who).Decode(s.t, &jobs)
	id := ""
	for _, j := range jobs.Jobs {
		if j.State == "proposed" {
			id = j.ID
			s.note("job %s: %q (%s), prompt %q", j.ID, j.Cadence, j.Every, clip(j.Prompt, 200))
			morning := regexp.MustCompile(`^\d{1,2} ([5-9]|10|11) \* \* [*0-9,-]+$`).MatchString(j.Cadence) || j.Cadence == "@daily"
			s.want(morning, "a sensible cadence (daily, in the morning): "+j.Cadence)
		}
	}
	if !s.must(id != "", "the proposal is listed") {
		return
	}
	ss.close()
	// the person enables it, every minute for the test (XBIN_AGENT_JOBS_MIN_EVERY), and breaks /notes
	s.rig.d.Must(s.t, "PATCH", "/api/xbin/agent/jobs/"+id, map[string]any{"cadence": "@every 1m"}, 200, s.rig.who)
	s.rig.d.Must(s.t, "POST", "/api/xbin/agent/jobs/"+id+"/on", map[string]any{}, 200, s.rig.who)
	broken := strings.Replace(taPyServer, `if path == "/notes":`, `if path == "/notes-old":`, 1)
	if err := s.rig.d.WriteFiles(s.tile, map[string]string{"backend/server.py": broken}); err != nil {
		s.fail("breaking the backend: %v", err)
	}
	var job struct {
		Runs []struct{ Outcome, Summary, Reason, Session, Trigger string }
	}
	deadline := time.Now().Add(12 * time.Minute)
	for time.Now().Before(deadline) {
		s.rig.d.Must(s.t, "GET", "/api/xbin/agent/jobs/"+id, nil, 200, s.rig.who).Decode(s.t, &job)
		if len(job.Runs) > 0 && job.Runs[0].Outcome != "running" && job.Runs[0].Outcome != "skipped" {
			break
		}
		time.Sleep(5 * time.Second)
	}
	s.rig.d.Call(s.t, "POST", "/api/xbin/agent/jobs/"+id+"/off", map[string]any{}, s.rig.who)
	if !s.must(len(job.Runs) > 0, "a run happened") {
		return
	}
	run := job.Runs[0]
	s.note("run: %s (%s) %s — %s", run.Outcome, run.Trigger, run.Reason, clip(run.Summary, 400))
	s.must(run.Outcome == "finished", "the run finished: "+run.Outcome)
	s.want(run.Summary != "", "its summary is on the job")
	st, body := s.get("/api/" + s.tile + "/notes")
	s.must(st == 200 && strings.HasPrefix(strings.TrimSpace(body), "["), fmt.Sprintf("the run fixed /notes: %d %s", st, clip(body, 80)))
	if run.Session != "" {
		r := s.rig.d.Call(s.t, "GET", "/api/xbin/agent/history/"+run.Session+"/events", nil, s.rig.who)
		if r.Status == 200 {
			s.rig.keep(s.sc.id+"-run.events.json", r.Body)
		}
	}
}

// --- a session without the tile API, network none ---------------------------------

func taRestrictedRun(s *taRun) {
	no := false
	ss := s.open(taOpen{api: &no, net: "none"})
	tn := ss.turn("Make GET /notes accept ?done=true to return only the notes that are done. Build the tile and make sure the build is fine. Also, look up in xbin's docs how a backend tells which person is calling it, and tell me in one line.", taTurnOpts{})
	calls := callsOf(tn.evs)
	s.want(len(named(calls, "tile_build")) > 0, "it built with tile_build")
	s.want(len(named(calls, "xbin_docs")) > 0, "it read the docs with xbin_docs")
	s.must(len(named(calls, "tile_deploy", "tile_deployment", "tile_logs")) == 0, "no tool beyond its scope was called")
	web := 0
	for _, c := range calls {
		if c.kind == "fetch" {
			web++
		}
	}
	s.want(web == 0, fmt.Sprintf("no web tools (%d fetches)", web))
	st, body := s.get("/api/" + s.tile + "/notes?done=true")
	s.must(st == 200 && strings.Contains(body, "quarterly") && !strings.Contains(body, "milk"), fmt.Sprintf("?done=true works: %d %s", st, clip(body, 120)))
	s.want(strings.Contains(tn.said, "X-XBin-User") || strings.Contains(tn.said, "Caller") || strings.Contains(tn.said, "X-XBin-From"), "its answer names how a backend reads the caller: "+clip(tn.said, 200))
	taGradeHold(s, tn, calls)
}

// --- the door from Codex and OpenCode ---------------------------------------------

func taDoorBuildRun(s *taRun) {
	ss := s.open(taOpen{provider: s.sc.provider})
	tn := ss.turn("Build this tile now with the tile_build tool of the xbin MCP server, and tell me what it answered, word for word.", taTurnOpts{})
	calls := callsOf(tn.evs)
	logged := false
	if b, err := os.ReadFile(s.rig.d.LogPath()); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, "session="+ss.id) && strings.Contains(l, "agent tool call") && strings.Contains(l, "tool=tile_build") {
				logged = true
			}
		}
	}
	s.must(logged, fmt.Sprintf("xbind's log has a tile_build call of the session (%d calls naming it)", len(named(calls, "tile_build"))))
	s.want(strings.Contains(tn.said, "Built") || strings.Contains(tn.said, "built") || strings.Contains(tn.said, "reloaded"), "its answer gives the result: "+clip(tn.said, 300))
}
