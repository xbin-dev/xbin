package acptest

// analyst.go — the analysis side of the trace extension, scripted (D356,
// stage B; sdk/acp traceanalysis.go):
//
//   - with --trace, the analyses xbind hands a session's program to keep
//     (_xbin/trace/keep) and reads back (_xbin/trace/analyses,
//     _xbin/trace/analysis), kept in a file beside the session's
//     database in the state folder ($XDG_STATE_HOME, else
//     $HOME/.local/state, /xbin-agent/<id>.analyses.json) — so the trace
//     mode of an ended session (another process) reads what the live one
//     kept, as xbin Agent's database does;
//   - with XBIN_AGENT_MODE=analyst, xbin Agent's analyst mode: initialize
//     says _meta.analyst; session/new takes the analysis from its _meta;
//     the prompt (its task) plays the scripted analyst through the door
//     named in session/new (the MCP server "xbin"), saying each "model
//     call" as a usage_update — as hack/fakeopenai's analyst.go does:
//
//     why ("Ask why … call N"): traj_call N → traj_part on its last part
//     → answer_emit: claim 1 cites the part's first sentence two units off
//     (moved by the host: verified, fixed), claim 2 its second sentence
//     with a word changed (rejected) → the repair round: exact (verified),
//     or wrong again when the task says "cite wrong twice" (rejected).
//     "slowly": 1.5 s between steps; "no emit": ends without writing;
//     "spend": says 40 model calls of 100,000 prompt tokens first;
//     "try tools": calls tools the door must refuse it (tile_build,
//     xbin_docs) and says what they answered.
//     overview: traj_calls → traj_call on its first call → traj_part →
//     overview_emit: two phases, an edge, a decision citing a sentence.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// analystMode: this run plays xbin Agent's analyst mode.
func (f *fake) analystMode() bool { return f.getenv("XBIN_AGENT_MODE") == acp.TraceAnalystMode }

// analystStarts is the analysis session/new named, by process (one each).
var analystStarts struct {
	mu    sync.Mutex
	start acp.TraceAnalystStart
}

// analystNew takes session/new's _meta in analyst mode.
func (f *fake) analystNew(params json.RawMessage) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(params, &p)
	analystStarts.mu.Lock()
	_ = json.Unmarshal(p.Meta[acp.TraceAnalystMetaKey], &analystStarts.start)
	analystStarts.mu.Unlock()
}

// --- the analyses kept beside a session -------------------------------------------

var analysesFile sync.Mutex

func (f *fake) analysesPath(sid string) string {
	state := f.getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(f.getenv("HOME"), ".local", "state")
	}
	return filepath.Join(state, "xbin-agent", sid+".analyses.json")
}

// analysesRead answers keep, analyses, analysis for session sid.
func (f *fake) analysesRead(read, sid string, p map[string]json.RawMessage) (any, *acp.Error) {
	analysesFile.Lock()
	defer analysesFile.Unlock()
	path := f.analysesPath(sid)
	var kept []map[string]json.RawMessage // newest last
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &kept)
	}
	switch read {
	case "keep":
		var a map[string]json.RawMessage
		if json.Unmarshal(p["analysis"], &a) != nil || a == nil {
			return nil, traceRefusal("bad_request", "no analysis")
		}
		var st string
		_ = json.Unmarshal(a["status"], &st)
		if st != "done" && st != "error" && st != "stopped" {
			return nil, traceRefusal("bad_request", "an ended analysis is kept")
		}
		delete(a, "budget")
		out := kept[:0]
		for _, k := range kept {
			if string(k["id"]) != string(a["id"]) {
				out = append(out, k)
			}
		}
		kept = append(out, a)
		if len(kept) > 20 {
			kept = kept[len(kept)-20:]
		}
		b, _ := json.Marshal(kept)
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return nil, traceRefusal("gone", err.Error())
		}
		return map[string]any{}, nil
	case "analyses":
		items := []map[string]json.RawMessage{}
		for i := len(kept) - 1; i >= 0; i-- {
			s := map[string]json.RawMessage{}
			for k, v := range kept[i] {
				switch k {
				case "overview", "answer", "rounds", "rejected":
				default:
					s[k] = v
				}
			}
			items = append(items, s)
		}
		return map[string]any{"from": 0, "next": nil, "items": items}, nil
	case "analysis":
		var id string
		_ = json.Unmarshal(p["id"], &id)
		for _, k := range kept {
			var kid string
			_ = json.Unmarshal(k["id"], &kid)
			if kid == id {
				return k, nil
			}
		}
		return nil, traceRefusal("not_found", "no such analysis")
	}
	return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found"}
}

// --- the scripted analyst -----------------------------------------------------------

var (
	anCall = regexp.MustCompile(`about call (\d+)|cite call (\d+)'s request`)
	anFrom = regexp.MustCompile(`calls (\d+) to (\d+)`)
	anPart = regexp.MustCompile(`#\d+ part ([0-9a-f]{64}) kind (\S+),`)
	anText = regexp.MustCompile(`(?s)first character below is unit (\d+):\n<<data [0-9a-f]+>>\n(.*)\n<<end data [0-9a-f]+>>`)
)

// mcpConn is one MCP client connection kept for a turn's calls.
type mcpConn struct {
	c    *acp.Conn
	cmd  *exec.Cmd
	stop func()
}

func openMCP(s acp.MCPServer) (*mcpConn, []string, error) {
	cmd := exec.Command(s.Command, s.Args...)
	cmd.Env = []string{}
	for _, e := range s.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	m := &mcpConn{c: acp.NewConn(out, in), cmd: cmd}
	m.stop = func() {
		_ = in.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}
	go func() { _ = m.c.Serve() }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := m.c.CallCtx(ctx, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "fakeacp-analyst", "version": "1"}}, nil); err != nil {
		m.stop()
		return nil, nil, err
	}
	_ = m.c.Notify("notifications/initialized", map[string]any{})
	var list struct {
		Tools []struct{ Name string } `json:"tools"`
	}
	if err := m.c.CallCtx(ctx, "tools/list", map[string]any{}, &list); err != nil {
		m.stop()
		return nil, nil, err
	}
	var names []string
	for _, t := range list.Tools {
		names = append(names, t.Name)
	}
	return m, names, nil
}

// call is one tools/call: its text, and whether it is an error.
func (m *mcpConn) call(tool string, args any) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var res struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := m.c.CallCtx(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &res); err != nil {
		return "rpc error: " + err.Error(), true
	}
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	return text, res.IsError
}

// analystTurn plays the analyst on task.
func (f *fake) analystTurn(task string) {
	f.mu.Lock()
	servers := f.mcpServers
	f.mu.Unlock()
	var door *acp.MCPServer
	for i := range servers {
		if servers[i].Name == "xbin" {
			door = &servers[i]
		}
	}
	if door == nil {
		f.say("analyst: no door")
		return
	}
	m, tools, err := openMCP(*door)
	if err != nil {
		f.say("analyst: the door: " + err.Error())
		return
	}
	defer m.stop()
	low := strings.ToLower(task)
	pause := func() {
		if strings.Contains(low, "slowly") {
			time.Sleep(1500 * time.Millisecond)
		}
	}
	calls := 0
	model := func() { // one "model call" of the analyst's: said as its usage
		calls++
		pause()
		f.update(map[string]any{"sessionUpdate": acp.UpUsage, "used": 1100, "size": 128000,
			"_meta": map[string]any{acp.TraceAnalystMetaKey: map[string]any{"in": 1000}}})
	}
	if strings.Contains(low, "spend") {
		for i := 0; i < 40; i++ {
			f.update(map[string]any{"sessionUpdate": acp.UpUsage, "used": 100000, "size": 128000,
				"_meta": map[string]any{acp.TraceAnalystMetaKey: map[string]any{"in": 100000}}})
		}
	}
	if strings.Contains(low, "try tools") {
		var said []string
		for _, t := range []string{"tile_build", "xbin_docs", "notify_user"} {
			text, isErr := m.call(t, map[string]any{})
			said = append(said, fmt.Sprintf("%s: %t %s", t, isErr, text))
		}
		f.say("tools: " + strings.Join(tools, ",") + "\n" + strings.Join(said, "\n"))
	}
	if strings.HasPrefix(task, "Ask why") {
		call := 1
		if mm := anCall.FindStringSubmatch(task); mm != nil {
			fmt.Sscan(mm[1]+mm[2], &call)
		}
		model()
		ct, _ := m.call("traj_call", map[string]any{"n": call})
		hs := partsOf(ct)
		if len(hs) == 0 {
			f.say("analyst: call " + fmt.Sprint(call) + " lists no part: " + ct)
			return
		}
		model()
		h, pt := "", ""
		for i, cand := range hs { // the latest part with two sentences to cite (else the latest)
			if i == 6 {
				break
			}
			text, _ := m.call("traj_part", map[string]any{"hash": cand})
			if i == 0 {
				h, pt = cand, text
			}
			if mm := anText.FindStringSubmatch(text); mm != nil && len(sentencesOf(utf16.Encode([]rune(mm[2])))) >= 2 {
				h, pt = cand, text
				break
			}
		}
		if strings.Contains(low, "no emit") {
			f.say("Read it; writing nothing.")
			return
		}
		model()
		c1, c2 := citesFrom(h, pt, false)
		emit := func(c1, c2 map[string]any) string {
			text, _ := m.call("answer_emit", map[string]any{"claims": []any{
				map[string]any{"text": "The request said it in these words.", "cites": []any{c1}},
				map[string]any{"text": "It was told a second thing as well.", "cites": []any{c2}}}})
			return text
		}
		if res := emit(c1, c2); strings.Contains(res, "could not be verified") {
			model()
			c1, c2 = citesFrom(h, pt, !strings.Contains(low, "cite wrong twice"))
			emit(c1, c2)
		}
		f.say(fmt.Sprintf("Answered in %d model calls.", calls))
		return
	}
	from, to := 1, 1
	if mm := anFrom.FindStringSubmatch(task); mm != nil {
		fmt.Sscan(mm[1], &from)
		fmt.Sscan(mm[2], &to)
	}
	model()
	m.call("traj_calls", map[string]any{"from": from, "to": to})
	model()
	ct, _ := m.call("traj_call", map[string]any{"n": from})
	h := lastPart(ct)
	model()
	pt, _ := m.call("traj_part", map[string]any{"hash": h})
	c1, _ := citesFrom(h, pt, true)
	phase := func(id, title string, a, b int, kind string) map[string]any {
		return map[string]any{"id": id, "title": title, "summary": "What the agent did.", "calls": []int{a, b}, "kind": kind, "outcome": "done", "confidence": 0.6}
	}
	model()
	m.call("overview_emit", map[string]any{"phases": []any{phase("p1", "Reads the request", from, from, "explore"), phase("p2", "Answers it", from, to, "implement")},
		"edges":     []any{map[string]any{"from": "p1", "to": "p2", "kind": "then"}},
		"decisions": []any{map[string]any{"call": from, "text": "It took the request's words as its task.", "cites": []any{c1}}}, "problems": []any{}})
	f.say("Overview written.")
}

// partsOf are the msg.user parts a traj_call answer lists, the latest
// first, else its last part of any kind.
func partsOf(text string) []string {
	var out []string
	all := anPart.FindAllStringSubmatch(text, -1)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i][2] == "msg.user" {
			out = append(out, all[i][1])
		}
	}
	if len(out) == 0 && len(all) > 0 {
		out = append(out, all[len(all)-1][1])
	}
	return out
}

// lastPart is the last msg.user part a traj_call answer lists, else its
// last part of any kind.
func lastPart(text string) string {
	all := anPart.FindAllStringSubmatch(text, -1)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i][2] == "msg.user" {
			return all[i][1]
		}
	}
	if len(all) > 0 {
		return all[len(all)-1][1]
	}
	return ""
}

// citesFrom is two citations of part h from a traj_part answer: its first
// sentence two units off, its second exact (right) or with a word changed.
func citesFrom(h, answer string, right bool) (map[string]any, map[string]any) {
	at, text := 0, ""
	if mm := anText.FindStringSubmatch(answer); mm != nil {
		fmt.Sscan(mm[1], &at)
		text = mm[2]
	}
	u := utf16.Encode([]rune(text))
	sents := sentencesOf(u)
	if len(sents) < 2 { // one sentence (a canned part): its words, in two halves
		sents = halvesOf(u)
	}
	q := func(s [2]int) string { return string(utf16.Decode(u[s[0]:s[1]])) }
	first := [2]int{0, min(len(u), 12)}
	if len(sents) > 0 {
		first = sents[0]
	}
	c1 := map[string]any{"part": h, "start": at + first[0] + 2, "end": at + first[1] + 2, "quote": q(first)}
	c2 := map[string]any{"part": h, "start": at, "end": at + 4, "quote": "words this request never held"}
	if len(sents) > 1 {
		quote := q(sents[1])
		if !right {
			quote = strings.Replace(quote, " ", " never ", 1)
		}
		c2 = map[string]any{"part": h, "start": at + sents[1][0], "end": at + sents[1][1], "quote": quote}
	}
	return c1, c2
}

// halvesOf is u's words in two runs, as UTF-16 ranges (none when it has
// fewer than two words).
func halvesOf(u []uint16) [][2]int {
	var words [][2]int
	start := -1
	for i, c := range u {
		space := c == ' ' || c == '\n' || c == '\t'
		if start < 0 && !space {
			start = i
		}
		if start >= 0 && (space || i+1 == len(u)) {
			end := i
			if !space {
				end = i + 1
			}
			words = append(words, [2]int{start, end})
			start = -1
		}
	}
	if len(words) < 2 {
		return nil
	}
	h := len(words) / 2
	return [][2]int{{words[0][0], words[h-1][1]}, {words[h][0], words[len(words)-1][1]}}
}

func sentencesOf(u []uint16) [][2]int {
	var out [][2]int
	start := -1
	for i, c := range u {
		if start < 0 && c != ' ' && c != '\n' && c != '\t' {
			start = i
		}
		if start >= 0 && (c == '.' || c == '?' || c == '!') && (i+1 == len(u) || u[i+1] == ' ' || u[i+1] == '\n') {
			out = append(out, [2]int{start, i + 1})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, [2]int{start, len(u)})
	}
	return out
}
