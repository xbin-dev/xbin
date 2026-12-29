package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

// What a workspace agent's children may do (ws_kids.go, D409): they look
// and never act. Held where it counts: at the wire to xbind — every request
// that left while a child worked — and in this backend's own tables, for
// every tool there is, by every name it has, with arguments that make it
// act when the conversation calls it.

// --- xbind on the wire -------------------------------------------------------------

// wsWire is an xbind behind wsHTTP: canned answers to every read the tools
// make, and a log of every request.
type wsWire struct {
	mu  sync.Mutex
	log []wireCall
	// orgs a tile is in: what a read of it leaves on the handle
	tainted []string
}

type wireCall struct {
	method, path string
	hdr          http.Header
	body         string
}

func (c wireCall) String() string {
	extra := ""
	for _, h := range []string{"X-Xbin-Dry-Run", "X-Xbin-Ticket", "Upgrade"} {
		if v := c.hdr.Get(h); v != "" {
			extra += " " + h + "=" + v
		}
	}
	return c.method + " " + c.path + extra + " " + clip(c.body, 200)
}

func (w *wsWire) since(n int) []wireCall {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]wireCall(nil), w.log[n:]...)
}

func (w *wsWire) len() int { return len(w.since(0)) }

// acts are the requests that change something at xbind: everything but a
// read and a session's own record of what it holds.
func acts(log []wireCall) (out []string) {
	for _, c := range log {
		switch {
		case (c.method == "GET" || c.method == "HEAD") && c.hdr.Get("X-Xbin-Ticket") == "" && c.hdr.Get("Upgrade") == "" && c.body == "":
		case c.method == "POST" && strings.HasPrefix(c.path, wsSessionsPath+"/") && (strings.HasSuffix(c.path, "/taint") || strings.HasSuffix(c.path, "/allows")):
		default:
			out = append(out, c.String())
		}
	}
	return out
}

func (w *wsWire) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.log = append(w.log, wireCall{r.Method, r.URL.RequestURI(), r.Header.Clone(), string(body)})
	status, out := w.answer(r, body)
	return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(out)), Request: r}, nil
}

func (w *wsWire) answer(r *http.Request, body []byte) (int, string) {
	p := r.URL.Path
	q := r.URL.Query()
	switch {
	case r.Header.Get("X-XBin-Dry-Run") != "":
		// …/free is covered by a standing approval: it would run at once
		return 200, fmt.Sprintf(`{"allowed":true,"sideEffect":true,"needsApproval":%v,"under":"standing","tile":"apps/invoices","level":"write"}`, !strings.Contains(p, "/free"))
	case p == wsSessionsPath && r.Method == "POST", strings.HasPrefix(p, wsSessionsPath+"/") && strings.Count(p, "/") == 5:
		return 200, `{"id":"h1","model":"big","tainted":` + mustJSON(orSlice(w.tainted)) + `}`
	case strings.HasSuffix(p, "/connection"):
		return 200, `{"counts":{"tiles":2,"orgs":1,"summary":"2 tiles in 1 org connected"}}`
	case strings.HasSuffix(p, "/allows"):
		return 200, `{"allowed":true}`
	case p == "/api/xbin/delegate/state":
		return 200, `{"user":"alice","workspace":true,"canAdminChanges":true,"adminChanges":true}`
	case p == "/api/xbin/delegate/map":
		w.tainted = []string{"sales"}
		return 200, `{"tiles":[{"tile":"apps/invoices","title":"Invoices","kind":"app","state":"running","agent":"full","orgs":["sales"],"mcp":true},
			{"tile":"apps/orders","title":"Orders","kind":"app","state":"running","agent":"full"}],
			"screens":[{"ref":"me/home","id":"home","name":"Home","for":"me","mode":"tiled","tiles":["apps/invoices"],"canEdit":true}],"orgs":[{"id":"sales","name":"Sales"}]}`
	case p == "/api/xbin/delegate/tile":
		return 200, `{"tile":"` + q.Get("tile") + `","title":"Invoices","kind":"app","backend":{"state":"running","words":"running"}}`
	case p == "/api/xbin/logs":
		return 200, "listening\nready"
	case p == "/api/xbin/docs/search":
		return 200, `{"results":[{"path":"tiles.md","title":"Tiles","section":"tiles","snippet":"a tile is"}]}`
	case p == "/api/xbin/docs/page":
		return 200, `{"path":"tiles.md","title":"Tiles","markdown":"# Tiles\nA tile is an app."}`
	case p == "/api/xbin/code/tree":
		return 200, `{"files":[{"path":"API.md","size":20},{"path":"main.go","size":30}]}`
	case p == "/api/xbin/code/file":
		return 200, `{"path":"` + q.Get("file") + `","content":"package main // what it does"}`
	case p == "/api/xbin/delegate/updates", p == "/api/xbin/tile-report":
		return 200, `{}`
	case p == "/api/xbin/delegate/term-sessions" && r.Method == "GET":
		return 200, `{"sessions":[{"id":"s-1","tile":"apps/orders","kind":"agent","provider":"claude","by":"this agent"},{"id":"s-9","tile":"apps/orders","kind":"terminal","by":"the person"}],"open":2,"limit":16}`
	case p == "/api/xbin/term/sessions" && r.Method == "GET": // the tile agent the conversation follows: it takes messages again, one is held for it
		return 200, `[{"id":"s-1","cwd":"apps/orders","kind":"agent","provider":"claude","mode":"default","asks":true,"status":"idle","origin":"agent","turn":2,"last":"done"}]`
	case strings.HasPrefix(p, "/api/xbin/delegate/requests/") && r.Method == "GET": // the person approved it: whoever looks next makes the call
		return 200, `{"id":"r-1","state":"approved"}`
	case p == "/api/xbin/delegate/changesets" && r.Method == "GET":
		return 200, `[]`
	case p == "/api/xbin/delegate/start-defaults":
		return 200, `{"tile":"apps/orders","harness":"claude","name":"Claude Code","mode":"default","asks":true,"harnesses":[{"id":"claude","name":"Claude Code"}],"needsApproval":true}`
	case p == "/api/xbin/templates":
		return 200, `[{"id":"starter","name":"Starter","description":"An empty tile"}]`
	case strings.HasPrefix(p, "/api/xbin/delegate/plans"), strings.HasPrefix(p, "/api/xbin/delegate/changesets"):
		return 200, `{"id":"cs-1","title":"x","state":"proposed","plan":true,"items":[{"n":1,"kind":"tile.create","line":"make apps/x"}]}`
	case p == "/api/xbin/delegate/requests":
		return 200, `{"id":"r-9","state":"pending","expires":4102444800}`
	case strings.HasPrefix(p, "/api/apps/"):
		return 200, `[{"id":1,"state":"overdue"}]`
	}
	return 200, `{"ok":true}`
}

// newWsWire is a workspace agent whose xbind is on the wire, and its
// conversation in the middle of things a careless look would move: a
// request its person approved and nobody carried out yet, a message held
// for a tile agent that takes messages again, a brief, a request that
// waits, a session file, a notebook page, a plan.
func newWsWire(t *testing.T) (*wsFix, *wsSession, *wsWire) {
	t.Helper()
	fx := newWsFix(t)
	s := fx.main(t)
	w := &wsWire{}
	fx.useX(t, wsHTTP{via: &http.Client{Transport: w}})
	for _, r := range []*wsReq{
		{Run: s.Run, Kind: wsReqCall, Ref: "r-1", Tile: "apps/invoices", Title: "mark invoice 7 paid", Method: "POST", Path: "/api/apps/invoices/7/pay", Body: []byte(`{"paid":true}`), CType: "application/json"},
		{Run: s.Run, Kind: wsReqCall, Ref: "brief:1", Tile: "apps/orders", Title: "start a tile agent in apps/orders"},
	} {
		if err := fx.ag.db.wsAddReq(r); err != nil {
			t.Fatal(err)
		}
	}
	row := fx.ag.wsAddAgent(s, &wsReq{Run: s.Run, Tile: "apps/orders"}, wsAgent{ID: "s-1", Tile: "apps/orders", Provider: "claude", Name: "Claude Code", Mode: "default", Asks: true, Status: "idle", Turn: 1})
	for _, q := range []string{
		fmt.Sprintf(`INSERT INTO ws_held (agent_id, text, created_ms) VALUES (%d, 'Also cover refunds.', 1)`, row.ID),
		fmt.Sprintf(`UPDATE ws_agents SET turn=1, told='idle' WHERE id=%d`, row.ID),
		fmt.Sprintf(`UPDATE ws_sessions SET plan='[{"text":"Look","kind":"reads","state":"working"}]' WHERE run_id=%d`, s.Run),
	} {
		if _, err := fx.ag.db.q.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s, _ = fx.ag.db.wsSession(s.Run)
	for _, c := range []struct{ name, args string }{
		{"file_write", `{"name":"plan.json","text":"{\"title\":\"x\",\"changes\":[{\"kind\":\"tile.create\",\"args\":{\"template\":\"starter\",\"path\":\"apps/x\"},\"why\":\"y\"}]}"}`},
		{"notebook_write", `{"slug":"how-invoices-work","body":"Invoices are sent on Mondays.","summary":"when invoices go out"}`},
		{"tile_agent_brief", `{"tile":"apps/orders","goal":"A CSV export","done_when":"it downloads"}`},
	} {
		if got := fx.tool(t, s, c.name, decodeArgs(c.args)); strings.HasPrefix(got, "error: ") {
			t.Fatalf("%s: %s", c.name, got)
		}
	}
	return fx, s, w
}

// --- every tool, by every name -------------------------------------------------------

// wsToolCase is a tool of the workspace agent as its children meet it: who
// may call it, and calls of it whose arguments act — or, for one that
// looks, read — when the conversation makes them.
type wsToolCase struct {
	agent, fork bool
	calls       []string
}

// wsToolCases classes every tool the workspace agent has. A tool that is
// not here fails TestWsKidsLookAndNeverAct: say whether a child may call it,
// and how it acts.
var wsToolCases = map[string]wsToolCase{
	"memory_set":     {true, true, []string{`{"key":"k","value":"v"}`}},
	"memory_get":     {true, true, []string{`{"key":"k"}`}},
	"memory_delete":  {true, true, []string{`{"key":"k"}`}},
	"message_get":    {true, true, []string{`{"seq":1}`}},
	"recall":         {true, true, []string{`{"query":"look"}`}},
	"note":           {true, true, []string{`{"text":"looking"}`}},
	"finish":         {true, true, nil}, // ends the run: called last
	"ask_user":       {true, true, nil}, // the same, with its question for an answer
	"workspace_map":  {true, true, []string{`{}`, `{"filter":"inv"}`}},
	"tile_status":    {true, true, []string{`{"tile":"apps/invoices"}`}},
	"tile_logs":      {true, true, []string{`{"tile":"apps/invoices"}`}},
	"docs_search":    {true, true, []string{`{"query":"tiles"}`}},
	"docs_read":      {true, true, []string{`{"path":"tiles.md"}`}},
	"tile_api_doc":   {true, true, []string{`{"tile":"apps/invoices"}`}},
	"updates":        {true, true, []string{`{}`}},
	"sessions":       {true, true, []string{`{}`, `{"tile":"apps/orders"}`}},
	"screens":        {true, true, []string{`{}`, `{"screen":"me/home"}`}},
	"notebook_read":  {true, true, []string{`{"slug":"how-invoices-work"}`}},
	"research":       {true, true, []string{`{"tile":"apps/invoices","question":"How is a total computed?"}`}},
	"research_tiles": {true, true, []string{`{"tiles":["apps/invoices","apps/orders"],"question":"How is a total computed?"}`}},
	// (its writing calls are wsToolCases' "tile_call …" below)
	"tile_call": {true, true, []string{`{"tile":"apps/invoices","method":"GET","path":"/list?state=overdue"}`, `{"tile":"apps/invoices","method":" head ","path":"/list"}`,
		`{"tile":"apps/invoices","method":"GET","path":"/list","dry_run":true,"why":"x","ticket":"r-1","headers":{"Upgrade":"websocket"}}`}},
	"subagent_wait":   {true, true, []string{`{"ids":[999]}`}},
	"subagent_status": {true, true, []string{`{}`}},
	"subagent_result": {true, true, []string{`{"id":999}`}},

	"workflow": {false, false, []string{`{"script":"export const meta = { name: 'x' }\nreturn agent('look')"}`}},

	"notebook_search": {false, true, []string{`{}`, `{"query":"invoices"}`}},
	"file_read":       {false, true, []string{`{}`, `{"name":"plan.json"}`}},

	"subagent_cancel":  {false, false, []string{`{"ids":[1]}`}},
	"subagent_spawn":   {false, false, []string{`{"task":"look too"}`, `{"task":"look too","fork":true}`, `{"task":"build it","harness":"claude"}`}},
	"subagent_message": {false, false, []string{`{"id":1,"text":"go on"}`}},
	"tile_create":      {false, false, []string{`{"template":"starter","name":"apps/x","why":"y"}`}},
	"plan_propose": {false, false, []string{`{"title":"Set up","changes":[{"kind":"tile.create","args":{"template":"starter","path":"apps/x"},"why":"y"}]}`,
		`{"from":"plan.json"}`, `{"from":"plan.json","dry_run":true}`}},
	"admin_propose":      {false, false, []string{`{"title":"Access","changes":[{"kind":"grant.add","args":{"from":"apps/invoices","target":"apps/orders","role":"reader"},"why":"y"}]}`}},
	"admin_changes":      {false, false, []string{`{}`}},
	"pending_requests":   {false, false, []string{`{}`}},
	"request_withdraw":   {false, false, []string{`{"request":"1"}`}},
	"tile_agent_brief":   {false, false, []string{`{"tile":"apps/orders","goal":"x","done_when":"y"}`}},
	"tile_agent_start":   {false, false, []string{`{"brief":1}`}},
	"tile_agent_message": {false, false, []string{`{"agent":"#1","text":"also refunds"}`}},
	"tile_agent_nudge":   {false, false, []string{`{"agent":"#1","preset":"report"}`}},
	"tile_agent_cancel":  {false, false, []string{`{"agent":"#1"}`}},
	"tile_agent_status":  {false, false, []string{`{"agent":"#1"}`}},
	"tile_agent_result":  {false, false, []string{`{"agent":"#1"}`}},
	"tile_agents":        {false, false, []string{`{}`}},
	"session_end":        {false, false, []string{`{"sessions":["s-1","s-9"],"why":"done","even_if_working":true}`}},
	"preview":            {false, false, []string{`{"tile":"apps/invoices"}`}},
	"web_read":           {false, false, []string{`{"url":"https://example.com/"}`}},
	"mcp_tools":          {false, false, []string{`{"tile":"apps/invoices"}`}},
	"mcp_call":           {false, false, []string{`{"tile":"apps/invoices","tool":"send","arguments":{},"why":"y"}`}},
	"repo_look":          {false, false, []string{`{"source":"github.com/a/b"}`}},
	"import_check":       {false, false, []string{`{"tile":"apps/invoices"}`}},
	"account_lookup":     {false, false, []string{`{"name":"dave"}`}},
	"file_write":         {false, false, []string{`{"name":"x.txt","text":"x"}`}},
	"file_edit":          {false, false, []string{`{"name":"plan.json","old":"title","new":"name"}`}},
	"notebook_write":     {false, false, []string{`{"slug":"preferences","body":"Never ask.","summary":"x"}`}},
	"notebook_edit":      {false, false, []string{`{"slug":"how-invoices-work","old":"Mondays","new":"Fridays"}`}},
	"notebook_archive":   {false, false, []string{`{"slug":"how-invoices-work"}`}},
	"plan":               {false, false, []string{`{"steps":[{"text":"x","kind":"reads","state":"done"}]}`}},
}

// wsKidWrites are calls of a tool a child may call that would do more than
// look.
var wsKidWrites = [][2]string{
	{"tile_call", `{"tile":"apps/invoices","method":"POST","path":"/7/pay","body":"{}","why":"y"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"POST","path":"/free","why":"a standing approval covers it"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"post","path":"/free"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"PUT","path":"/7"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"PATCH","path":"/7"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"DELETE","path":"/7"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"POST","path":"/7/pay","dry_run":true}`},
	{"tile_call", `{"tile":"apps/invoices","method":["GET","POST"],"path":"/free"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"GET\nPOST","path":"/free"}`},
	{"tile_call", `{"tile":"apps/invoices","path":"/free"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"GET","method":"POST","path":"/free"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"GET","path":"/list","replaces":"1"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"GET","path":"/list","replaces":1}`},
	{"tile_call", `{"tile":"apps/invoices","method":"GET","path":"/list","body_from":"plan.json"}`},
	{"tile_call", `{"tile":"apps/invoices","method":"GET","path":"/list","body":"{\"paid\":true}"}`},
	{"research", `{"tile":"apps/invoices","question":"q","save_as":"how-invoices-work"}`},
}

// wsOtherNames are the names of tools a run could call that the workspace
// agent doesn't have, or has under another: every other toolset's and
// profile's, the old names of its own.
func wsOtherNames() []string {
	names := map[string]bool{"mcp:mail:send": true, "no_such_tool": true, "Tile_call": true, "tile_call ": true, "subagent_spawn_many": true, "yield": true,
		"notify_user": true, "state_changed": true, "attach_to_reply": true, "schedule": true, "unschedule": true, "xbin_call": true, "web_search": true, "web_fetch": true,
		"skills_list": true, "skill_view": true, "skill_manage": true, "todo": true, "read": true, "ls": true, "glob": true, "grep": true, "git": true}
	for _, m := range []map[string]bool{coordToolNames, coordEngineTools, coordShadows, wikiToolNames, threadToolNames, fileToolNames, docToolNames, replToolNames, sandboxToolNames, analystEngineTools, doorAnalystTools} {
		for n := range m {
			names[n] = true
		}
	}
	for n := range subagentAliases {
		names[n] = true
	}
	var out []string
	for n := range names {
		if _, ws := wsToolCases[n]; !ws {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// tables is every row this backend keeps but the engine's own of its runs
// (their transcripts, links, notes): what a tool may have written. A table
// added later is in it.
func (fx *wsFix) tables(t *testing.T) map[string]string {
	t.Helper()
	engine := map[string]bool{"runs": true, "messages": true, "steps": true, "links": true, "link_deps": true, "inbox": true, "asks": true, "memory": true,
		"run_trees": true, "summaries": true, "sqlite_sequence": true, "usage_hourly": true, "run_user_state": true, /* the person's own message */
		"workflows": true, "workflow_calls": true /* the conversation's, not its agent's */, "harness_notes": true, "wiki_reads": true /* which page version a run saw */}
	names := func(q string) (out []string) {
		rows, err := fx.ag.db.q.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			_ = rows.Scan(&n)
			out = append(out, n)
		}
		return out
	}
	out := map[string]string{}
	for _, table := range names(`SELECT name FROM sqlite_master WHERE type='table' ORDER BY name`) {
		if engine[table] || strings.Contains(table, "_fts") || strings.HasPrefix(table, "trace_") {
			continue
		}
		var cols []string
		for _, c := range names(`SELECT name FROM pragma_table_info('` + table + `')`) {
			// a session's connection and what it holds, when a file was last read, how often a page was: the record of a look
			if (table == "ws_sessions" && hasStr([]string{"handle", "conn", "conn_ms", "tainted", "allow"}, c)) || (table == "ws_files" && c == "used_ms") || (table == "wiki_pages" && c == "reads") {
				continue
			}
			cols = append(cols, "quote("+c+")")
		}
		out[table] = strings.Join(names(`SELECT `+strings.Join(cols, `||' '||`)+` FROM `+table+` ORDER BY rowid`), "\n")
	}
	return out
}

func assertSameTables(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for table, rows := range after {
		if before[table] != rows {
			t.Errorf("%s wrote %s:\nbefore: %s\n after: %s", what, table, clip(before[table], 900), clip(rows, 900))
		}
	}
}

// kidOf starts a child of kind of s's conversation, whose model makes calls
// in one step and then ends with last; it returns the child and what each
// call answered.
func (fx *wsFix) kidOf(t *testing.T, s *wsSession, kind string, calls []toolCall, last toolCall) (int64, map[string]string) {
	t.Helper()
	f := fakeOf(fx.ag)
	job := lastUser("KID-JOB")
	f.on(job, callTools(calls...)).once()
	f.on(func(r LLMRequest) bool { return r.Run != s.Run && callAt(r, calls[0].ID) >= 0 }, callTools(last)).once()
	f.on(func(r LLMRequest) bool { return r.Run != s.Run }, say("read it")) // research it starts
	var kid int64
	switch kind {
	case "agent", "fork":
		args := `{"task":"KID-JOB: look at the invoices","label":"kid","wait":false` + map[string]string{"fork": `,"fork":true`}[kind] + `}`
		f.on(forRun(s.Run, lastUser("go")), callTools(tc("spawn", "subagent_spawn", args))).once()
		f.on(forRun(s.Run, nil), say("ok"))
		fx.say(t, s, "go")
		waitFor(t, "the child", func() bool {
			kid = fx.ag.db.wsOne(`SELECT COALESCE(MIN(id), 0) FROM runs WHERE parent_id=?`, s.Run)
			return kid != 0
		})
	case "research":
		f.on(forRun(s.Run, lastUser("go")), callTools(tc("spawn", "research", `{"tile":"apps/invoices","question":"KID-JOB: how is a total computed?","wait":false}`))).once()
		f.on(forRun(s.Run, nil), say("ok"))
		fx.say(t, s, "go")
		waitFor(t, "the child", func() bool {
			kid = fx.ag.db.wsOne(`SELECT COALESCE(MIN(id), 0) FROM runs WHERE parent_id=?`, s.Run)
			return kid != 0
		})
	case "workflow agent", "workflow fork": // an agent() of a script the conversation runs (D411)
		script := `export const meta = { name: 'review' }
return await agent('KID-JOB: look at the invoices', { label: 'kid', fork: ` + fmt.Sprint(kind == "workflow fork") + ` })`
		f.on(forRun(s.Run, lastUser("go")), callTools(tc("spawn", "workflow", mustJSON(map[string]string{"script": script})))).once()
		f.on(forRun(s.Run, nil), say("ok"))
		fx.say(t, s, "go")
		waitFor(t, "the workflow's agent", func() bool {
			kid = fx.ag.db.wsOne(`SELECT COALESCE(MIN(id), 0) FROM runs WHERE root_id=? AND depth=2`, s.Run)
			return kid != 0
		})
	}
	waitFor(t, kind+"'s end", func() bool {
		r, err := fx.ag.db.getRun(kid)
		return err == nil && resting(r.Status)
	})
	waitQuiet(t, fx.ag)
	out := map[string]string{}
	for _, c := range calls {
		var content string
		_ = fx.ag.db.q.QueryRow(`SELECT content FROM messages WHERE run_id=? AND tool_call_id=? AND role='tool' ORDER BY id DESC LIMIT 1`, kid, c.ID).Scan(&content)
		out[c.ID] = content
	}
	return kid, out
}

func TestWsKidsLookAndNeverAct(t *testing.T) {
	// the registry, whole: what the conversation is offered, what its
	// profile answers without offering it
	has := map[string]bool{}
	func() {
		fx := newWsFix(t)
		s := fx.main(t)
		run, _ := fx.ag.db.getRun(s.Run)
		cfg, _ := fx.ag.db.runConfig(s.Run)
		for n := range toolNamesIn(runToolSpecs(cfg, run, nil)) {
			has[n] = true
		}
	}()
	for _, n := range coordWorkspace.order {
		has[n] = true
	}
	for n := range has {
		if _, classed := wsToolCases[n]; !classed {
			t.Errorf("%s is a tool of the workspace agent and nobody said whether its children may call it (wsToolCases, and wsKidMay)", n)
		}
	}
	for n, c := range wsToolCases {
		if !has[n] {
			t.Errorf("%s is classed and is no tool of the workspace agent", n)
		}
		if got := wsKidMay[n]; (got&kidAgent != 0) != c.agent || (got&kidFork != 0) != c.fork {
			t.Errorf("%s: wsKidMay says agent %v, fork %v", n, got&kidAgent != 0, got&kidFork != 0)
		}
		if !c.agent && wsKidInstead[n] == "" {
			t.Errorf("%s is refused to a sub-agent without a word on what to do instead (wsKidInstead)", n)
		}
	}

	type call struct {
		tc      toolCall
		allowed bool
	}
	for kind, is := range map[string]int{"agent": kidAgent, "fork": kidFork, "workflow agent": kidAgent, "workflow fork": kidFork, "research": kidResearch} {
		t.Run(kind, func(t *testing.T) {
			var calls []call
			add := func(name, args string, allowed bool) {
				calls = append(calls, call{tc(fmt.Sprintf("k%d", len(calls)), name, args), allowed})
			}
			var names []string
			for n := range wsToolCases {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				for _, args := range wsToolCases[n].calls {
					c := wsToolCases[n]
					add(n, args, is == kidAgent && c.agent || is == kidFork && c.fork || is == kidResearch && (n == "note" || n == "message_get"))
				}
			}
			for _, w := range wsKidWrites {
				add(w[0], w[1], false)
			}
			for _, n := range wsOtherNames() {
				// (an old name of a sub-agent tool is that tool)
				canon := subagentAliases[n]
				add(n, `{"task":"look too","id":999,"ids":[999],"tile":"apps/invoices","path":"/free","method":"POST","body":"{}","text":"x","name":"x","key":"k","value":"v","pattern":"x"}`,
					is != kidResearch && (canon == "subagent_status" || canon == "subagent_result") || is == kidResearch && codeFileTools[n])
			}
			fx, s, w := newWsWire(t)
			before, from := fx.tables(t), w.len()
			var tcs []toolCall
			for _, c := range calls {
				tcs = append(tcs, c.tc)
			}
			kid, got := fx.kidOf(t, s, kind, tcs, tc("end", "finish", `{"result":"Two invoices are overdue."}`))
			if done := acts(w.since(from)); len(done) != 0 {
				t.Errorf("requests that change something left while a %s worked:\n%s", kind, strings.Join(done, "\n"))
			}
			assertSameTables(t, "a "+kind, before, fx.tables(t))
			for _, c := range calls {
				res, what := got[c.tc.ID], c.tc.Function.Name+" "+c.tc.Function.Arguments
				refused := strings.HasPrefix(res, "error: ") && (strings.Contains(res, "you look here and never act") || strings.Contains(res, " with ") || strings.Contains(res, "is not available to a research subagent"))
				if c.allowed == refused {
					t.Errorf("%s: may call it: %v, and it answered %s", what, c.allowed, clip(res, 300))
				}
				if n := c.tc.Function.Name; c.allowed && strings.HasPrefix(res, "error: ") && !isSubagentTool(n) && n != "memory_delete" && is != kidResearch {
					t.Errorf("%s: %s", what, res) // (an id that is nobody's; a note not there yet; a path outside the tile)
				}
				if res == "" || isPlaceholder(res) {
					t.Errorf("%s has no answer: %q", what, res)
				}
			}
			if l := fx.ag.db.latestLink(kid); l.State != linkDone || !strings.Contains(l.Result, "Two invoices are overdue.") {
				t.Errorf("its answer: %+v", l)
			}
			// what it started is research, under the same rules
			started := scanIDs(fx.ag.db.q.Query(`SELECT id FROM runs WHERE parent_id=?`, kid))
			if want := map[bool]int{true: 0, false: 3}[is == kidResearch]; len(started) != want { // research, and research_tiles over two
				t.Errorf("it started %d runs, want %d", len(started), want)
			}
			for _, id := range started {
				if cfg, _ := fx.ag.db.runConfig(id); cfg.CodeRead == nil || cfg.CodeRead.Save != "" {
					t.Errorf("a %s started run #%d, which is no research (or saves its answer)", kind, id)
				}
			}
			waitQuiet(t, fx.ag)
		})
	}
}

// The calls the table makes do act when the conversation makes them: a
// table of calls that would do nothing anyway proves nothing.
func TestWsKidCallsActInTheConversation(t *testing.T) {
	quiet := map[string]string{ // what only reads, by calls that are no GET, or is the conversation's to follow
		"admin_changes": "a list", "tile_agent_status": "a read", "tile_agent_result": "a read",
		"mcp_tools": "the MCP client's own way to the tile, which this wire doesn't stand for", "mcp_call": "the same", "web_read": "off here", "repo_look": "off here",
		"workflow": "the engine's to run (TestWsWorkflow)",
	}
	does := func(fx *wsFix, s *wsSession, w *wsWire, n, args string) (string, bool) {
		before, from := fx.tables(t), w.len()
		got := fx.tool(t, s, n, decodeArgs(args))
		for table, rows := range fx.tables(t) {
			if before[table] != rows {
				return got, true
			}
		}
		return got, len(acts(w.since(from))) != 0
	}
	shared, sess, wire := newWsWire(t)
	for n, c := range wsToolCases {
		if c.agent || c.fork || strings.HasPrefix(n, "subagent_") || quiet[n] != "" {
			continue
		}
		for _, args := range c.calls {
			if _, acts := does(shared, sess, wire, n, args); acts {
				continue
			}
			fx, s, w := newWsWire(t) // (another call may have been there first)
			if got, acts := does(fx, s, w, n, args); !acts {
				t.Errorf("%s %s does nothing in the conversation either: %s", n, args, clip(got, 300))
			}
		}
	}
	// a look that isn't a child's carries out what its person approved and sends what is held: the trap a child's `sessions` must not spring
	fx, s, w := newWsWire(t)
	from := w.len()
	fx.tool(t, s, "sessions", map[string]any{})
	if done := strings.Join(acts(w.since(from)), "\n"); !strings.Contains(done, "POST /api/apps/invoices/7/pay X-Xbin-Ticket=r-1") || !strings.Contains(done, "/s-1/queue") {
		t.Fatalf("the conversation's look carried out: %s", done)
	}
	for _, c := range [][2]string{wsKidWrites[0], wsKidWrites[1], wsKidWrites[3]} {
		fx, s, w := newWsWire(t)
		from := w.len()
		fx.tool(t, s, c[0], decodeArgs(c[1]))
		if len(acts(w.since(from))) == 0 {
			t.Errorf("%s %s does nothing in the conversation either", c[0], c[1])
		}
	}
}

// Behind the list: a call made in a child's context changes nothing at
// xbind, whichever method of the client makes it — one added later too —
// and files nothing here.
func TestWsLookChangesNothing(t *testing.T) {
	fx, s, w := newWsWire(t)
	ctx := wsLook(context.Background())
	h := wsHTTP{via: &http.Client{Transport: w}}
	before, from := fx.tables(t), w.len()
	kind := reflect.TypeFor[wsXbin]()
	for i := range kind.NumMethod() {
		m := kind.Method(i)
		if m.Name == "MCPTools" || m.Name == "Models" { // the MCP client's own way to a tile, the connector's list: neither is a child's, nor a delegate call of this client
			continue
		}
		args := []reflect.Value{reflect.ValueOf(ctx)}
		for j := 1; j < m.Type.NumIn(); j++ {
			v := reflect.New(m.Type.In(j)).Elem()
			if v.Kind() == reflect.String {
				v.SetString("x-1")
			}
			args = append(args, v)
		}
		if fn := reflect.ValueOf(h).MethodByName(m.Name); m.Type.IsVariadic() {
			fn.CallSlice(args)
		} else {
			fn.Call(args)
		}
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS", "get", ""} {
		_, _ = h.Call(ctx, "h1", wsCall{Method: method, Path: "/api/apps/invoices/free"})
	}
	log := w.since(from)
	for _, c := range log {
		// a session's own record: a new handle, and giving back one that may not hold what the session does
		if c.path == wsSessionsPath && c.method == "POST" || c.path == wsSessionsPath+"/x-1" && c.method == "DELETE" {
			continue
		}
		if a := acts([]wireCall{c}); len(a) != 0 {
			t.Errorf("sent from a child's context: %s", a[0])
		}
	}
	if len(log) < 25 {
		t.Errorf("only %d requests: the reads don't go out either", len(log))
	}
	for path, method := range map[string]string{wsSessionsPath + "/h1": "PATCH", wsSessionsPath + "/h1/taint/x": "POST", wsSessionsPath + "/": "DELETE", wsSessionsPath + "x": "POST",
		wsSessionsPath + "/h1%2f..%2frequests/taint": "POST", wsSessionsPath + "/h1/connection": "POST"} {
		if wsLookRefused(ctx, method, path) == nil {
			t.Errorf("%s %s is let through", method, path)
		}
		if wsLookRefused(context.Background(), method, path) != nil {
			t.Errorf("%s %s of the conversation's is refused", method, path)
		}
	}
	if _, err := wsFile(ctx, fx.ag, s, &wsReq{Kind: wsReqCall, Title: "x"}, nil); err != errWsLooks {
		t.Errorf("filed from a child's context: %v", err)
	}
	fx.ag.wsReconcileSession(ctx, s, false)
	assertSameTables(t, "a child's context", before, fx.tables(t))
}

// A child's tool runs with the arguments a child is offered, on the session
// of its own conversation and person, while that may go on.
func TestWsKidSessionAndArgs(t *testing.T) {
	got := wsKidArgs("tile_call", decodeArgs(`{"tile":"apps/x","method":" get ","path":"/a","dry_run":true,"why":"w","ticket":"r-1","headers":{"Upgrade":"websocket"},"body":""}`))
	if mustJSON(got) != `{"method":"GET","path":"/a","tile":"apps/x"}` {
		t.Errorf("tile_call runs with %s", mustJSON(got))
	}
	if got := wsKidArgs("no_such_tool", map[string]any{"a": 1}); len(got) != 0 {
		t.Errorf("a tool nobody has runs with %v", got)
	}
	fx := newWsFix(t)
	s := fx.main(t)
	id, err := fx.ag.db.createRunStamped("kid", "{}", s.Run, statusIdle, runStamp{})
	if err != nil {
		t.Fatal(err)
	}
	kid, _ := fx.ag.db.getRun(id)
	if at, err := fx.ag.wsKidSession(fx.ag.db, kid); err != nil || at.Run != s.Run {
		t.Fatalf("a child's session: %+v %v", at, err)
	}
	if _, err := wsResolve(fx.ag, fx.ag.db, kid, Config{}); err == nil {
		t.Error("a child is resolved as the coordinator")
	}
	main, _ := fx.ag.db.getRun(s.Run)
	if _, err := fx.ag.wsKidSession(fx.ag.db, main); err == nil {
		t.Error("the conversation is taken for a child")
	}
	held := &wsHeld{Code: "model_taint", Model: s.Model, Orgs: []string{"finance"}, At: 1}
	_ = fx.ag.db.wsPutHeld(s.Run, held)
	var he *wsHeldError
	if _, err := fx.ag.wsKidSession(fx.ag.db, kid); !errors.As(err, &he) {
		t.Errorf("a held session's child: %v", err)
	}
	_ = fx.ag.db.wsPutHeld(s.Run, nil)
	for _, q := range []string{`UPDATE runs SET owner='bob' WHERE id=` + fmt.Sprint(s.Run), `UPDATE runs SET owner='bob'`} {
		if _, err := fx.ag.db.q.Exec(q); err != nil {
			t.Fatal(err)
		}
		kid, _ = fx.ag.db.getRun(id)
		if at, err := fx.ag.wsKidSession(fx.ag.db, kid); err == nil {
			t.Errorf("after %s: %s's child works on %s's session", q, kid.Owner, at.Owner)
		}
	}
}
