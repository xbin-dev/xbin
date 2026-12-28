// fakeopenai is a scripted OpenAI-compatible upstream for the UI harness: the
// agent template reaches it through the llm-gw tile, so a harness pass can
// drive real turns — streamed thinking, tool calls with summaries, subagents,
// slow turns to steer — without a real model. It speaks both wires the agent
// uses: Chat Completions (reasoning as delta.reasoning_content) for "fake-chat",
// and the Responses API (reasoning summaries) for "gpt-5-fake".
//
// The script is chosen by words in the last user message (lower-cased) —
// the coding-agent ones (D147 §7.2) before every other:
//
//	harness spawn
//	             subagent_spawn {task "perm", label "fake coder", harness
//	             "fake"} (foreground: the coding agent asks a person first)
//	             → "The coding agent said: <its answer's first line>"
//	harness fan out
//	             three background spawns {harness "fake", wait false} with
//	             tasks perm, slow, todo → "Started three coding agents."
//	harness steer
//	             subagent_message {id: the newest coding agent this
//	             conversation started, text "steer: use tabs"} → "Steered it."
//	shell echo   (a coding CLI's turn, coder.go) the request's own shell tool
//	             running `echo connector-tool-ok` → "Shell said: <its output>"
//	hello        thinking "Considering the greeting…", then "Hello from the fake model."
//	use a tool   a note call with summary "Jot down a quick note" → "Noted it."
//	ask me a day ask_user "Which day suits you?"; "On Friday…" → "Booked for Friday."
//	make a file  file_write note.txt, then attach_to_reply it (a chat channel's
//	             reply files, D86) → "Here is the file."
//	delegate     subagent_spawn {task:"count to three", label:"counter"} → the
//	             subagent thinks and answers "one, two, three" → "The helper counted."
//	slow tool    2.5 s, then a note "Take a slow note"; a later steer is answered
//	steer…       "Got your steer: <text>"
//	fan out      three background subagent_spawn (slow jobs, 6 s each) → "Started three helpers."
//	quick        "Quick answer."
//	notify check: met | notify check: not met
//	             (D347) a check that tells its person: met — and only when the
//	             system prompt says nobody watches the run ("notify_user is
//	             how you tell the person") — notify_user {title "ACME is
//	             below 100", level important, needs, key acme-below-100} → "Told:
//	             <its answer's first line>"; not met → "ACME is at 120:
//	             nothing to tell." — but where the agent's closing note says
//	             one it told still stands (D438), it ends that one:
//	             notify_user {key, done: true} → "Told: Ended …"
//	i saw to it  the same, said by the person: ends what still stands, else
//	             "Nothing stands."
//	my schedules schedules_list (this conversation's, D111) → "Found: <its first line>"
//	all my threads
//	             threads_list scope all — the owner is asked to allow it
//	             (D111) → "Found: <its first line>"
//	sandbox pwd  bash "pwd; echo $SANDBOX_NAME" in the bound sandbox (D115) → "Ran: <its first line>"
//	sandbox write
//	             write hello.txt "hi from the agent" → "Wrote it."
//	sandbox edit edit hello.txt hi → hello → "Edited it."
//	sandbox write three
//	             write three-1.txt, three-2.txt and three-3.txt, a step
//	             each (xbin Agent's turn hold: one build at the turn's end,
//	             D344) → "Wrote three files."
//	sandbox find glob **/*.txt → "Found: <its first line>"
//	sandbox cat  bash "cat hello.txt" → "Ran: <its first line>" (what write/edit left)
//	sandbox long bash "sleep 3; echo slow done" with timeout_s 1 → it becomes a
//	             job → bash_output {job, wait_s 20} → "Job: <its first line>"
//	sandbox pkill
//	             bash "echo before; pkill -f marker-h1; echo after marker-h1":
//	             refused (it kills by name, D134) → the same with force:true →
//	             "Ran: <its first line>" (the job outlived its own pkill -f)
//	sandbox kill bash "…3000 lines…; echo last words; sleep 60" in the background
//	             → bash_kill {job} → "Killed: <its last line>" (the footer)
//	sandbox restart [until <path>]
//	             bash "sleep 8; echo survived" — with until, a loop that ends
//	             once <path> exists (≤ 120 s): the harness restarts the
//	             agent's backend under it, then makes the file; the lost call
//	             names its job → bash_output
//	sandbox browser
//	             browser_check {target "./page.html", screenshots [0], a script
//	             reading #out} (D136) → "Checked: <its first line>", plus
//	             " · saw the screenshots" when the next request carried them
//	sandbox download twice
//	             sandbox_download hello.txt, then again → "Downloaded: <the
//	             second result's first line>" (in place: "unchanged: …")
//	sandbox serve
//	             write site/index.html (a page whose script reports what it can
//	             reach: cookie, storage, whoami, the tile API), bash
//	             "python3 -m http.server <port> --bind 127.0.0.1" as a background
//	             job (port: this server's + 1), then preview_port {port,
//	             "/index.html"} (D135) → "Showing it live."
//	sandbox report
//	             bash writing rep/index.html — a report over 64 KB (4000
//	             rows), then render_html "./rep/index.html"; the answer then
//	             takes 6 s → "Report shown." (the pane opens during the turn)
//	html report  (no sandbox) file_write figures.csv and report.html — a
//	             report of 40 rows linking to the figures — then render_html
//	             "report.html" → "Report rendered." (D208's UI test)
//	new sandbox  sandbox_create {name "scratch"} — the owner is asked to allow
//	             it → "Created: <its first line>"
//	restart me   the FIRST request of that turn hangs 30 s (the harness restarts
//	             the agent's backend under it), a re-issue answers at once:
//	             a note "Survive a restart" → "Noted it."
//	long N       (starts the message) N units, streamed without pauses: each a
//	             markdown line "**Unit k** of the long turn…" with a note call
//	             "Note unit k", then "done: N units" — a long transcript fast
//	             (N ≤ the agent's maxTurnSteps − 1)
//	             ("starts the message" allows a shared conversation's
//	             "[<user id>] " before it)
//	paras N      (starts the message) an answer of N paragraphs "Paragraph k of
//	             the answer, streamed.", word by word
//	doc tour     the document tools (D201): doc_read paper.pdf, doc_view its
//	             page 1, sheet_write sales.xlsx (values, a formula, a style, a
//	             chart), slides_write deck.pptx (three slides), doc_write
//	             report.docx → "Docs done: <doc_read's first line> · saw the
//	             page" (the page's picture reached the model)
//	report links file_write out/data.csv and out/report.html (a report linking
//	             data.csv, a missing file and a web page), then render_html
//	             it (D207: the step's links) → "Report shown with its files."
//	ws: <steps>  (a line of the message) the steps it lists, one tool call a
//	             request — any tools, in the test's own order (ws.go; a
//	             step "wait <words>" ends the turn until xbin's workspace
//	             update with those words arrives; "$say" and "$think" among
//	             a call's arguments are its words and its reasoning) →
//	             "Done: <each result's first line>", or a last step
//	             "answer {text}"
//	huge context "ok: <text>", reporting a 5 000 000-token prompt: the agent's
//	             next step compacts (D133)
//	(else)       "ok: <text>"
//
// The trace analyst (D356: the agent template's analyst class, its system
// prompt "You are the analyst …" or a window's "You read one window …") is
// played by analyst.go: it reads through the traj_* tools and emits with
// citations built from what they answered (a range the host moves, one it
// rejects and the repair round fixes; "cite wrong twice" and "slowly" in the
// question).
//
// The agent naming a conversation (its title prompt) gets "Titled <the first
// three words of the first message>"; its compaction summarizer (D133) gets
// "SUMMARY: <n> transcript line(s) folded".
//
// "fake-think" (D249) is a thinking model as DeepSeek's API runs one: every
// chat answer reasons (reasoning_content), its list entry describes its
// effort (effort: low · high · max, default high, can be off), its answers
// say what effort they were asked for ("[effort high] …"), and — DeepSeek's
// documented rule — a request that offers tools while an earlier assistant
// message lacks its reasoning_content is refused, 400.
//
// Every request reports a 100-token prompt and 20 completion tokens unless
// its plan says otherwise (a -script answer reports its own sizes), with
// their sum as total_tokens on both wires.
// The agent's task reminder (D133: a <task-reminder> block appended to the
// last message, never stored) is cut off before a message is scripted, and
// recorded on its own; so is its live block (a <live-prompt> block before
// the reminder: the part of its system prompt that changes from call to
// call), which is read as the system prompt's end. /v1/models lists a
// 128 000-token context window.
//
// A subagent's task (its first user message) drives it the same way:
// "count…" → thinking + "one, two, three"; "slow job…" → 6 s, then "slow job done".
//
// GET /debug/requests lists every model request (start/end in unix ms, the
// last user text, whether the caller hung up first, the start of the system
// prompt, the task reminder) so a pass can measure, e.g., how long a
// restarted backend took to re-issue its call, or check what a call after a
// compaction carried.
//
// -chat-only leaves the Responses API out (POST /v1/responses is a 404,
// as on a provider that has only chat completions): the LLM connector then
// translates Responses calls for it (D244; wire_test.go holds the two
// wires to the same answers).
//
// -cache reports each prompt's size from its bytes, and the part of it a
// provider's prompt cache would have read (cache.go), on both wires.
//
// -script FILE answers from a demo script instead (demo.go: the demo film
// set's conversations, hack/demo), with its own model list — none of the
// keywords above then answers; -day YYYY-MM-DD pins the day its answers
// name days from.
//
//	go run ./hack/fakeopenai -addr 127.0.0.1:18977
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

var callSeq, callIDs atomic.Int64

// cacheOn is -cache (cache.go).
var cacheOn = new(bool)

// reqRec is one model request, for GET /debug/requests.
type reqRec struct {
	ID       int64    `json:"id"`
	Wire     string   `json:"wire"`
	Model    string   `json:"model"`
	Last     string   `json:"last"` // the last user text
	Sub      bool     `json:"sub"`  // a subagent's request
	Start    int64    `json:"start"`
	End      int64    `json:"end"`
	Canceled bool     `json:"canceled"` // the caller hung up before the answer
	System   string   `json:"system"`   // the system prompt's first 4000 characters
	Reminder string   `json:"reminder"` // the task reminder on the last message ("" = none)
	Purpose  string   `json:"purpose"`  // turn | compact | title
	Tools    []string `json:"tools"`    // the tools the request offered, by name
}

// Where the agent's task reminder and its live block start (the agent's
// asks.go, live_prompt.go): after two newlines in a text, or as a parts
// array's last text parts (which contentText joins on without a
// separator) — the live block first.
const (
	reminderOpen = "<task-reminder>"
	liveOpen     = "<live-prompt>"
)

// cutReminder splits a message's text from what the agent appends to it:
// the live block (dropped here: cutTail keeps it) and the task reminder.
func cutReminder(s string) (text, reminder string) {
	text, _, reminder = cutTail(s)
	return text, reminder
}

// cutTail splits a message's text, the live block and the task reminder
// appended to it.
func cutTail(s string) (text, live, reminder string) {
	text = s
	if i := strings.Index(text, reminderOpen); i >= 0 {
		text, reminder = text[:i], strings.TrimSpace(text[i:])
	}
	if i := strings.Index(text, liveOpen); i >= 0 {
		text, live = text[:i], strings.TrimSpace(text[i:])
	}
	if live == "" && reminder == "" {
		return s, "", ""
	}
	return strings.TrimRight(text, "\n"), live, reminder
}

var (
	recMu sync.Mutex
	recs  []*reqRec
	seen  = map[string]bool{} // "restart me" turns already asked once
	jobRe = regexp.MustCompile(`\bjob (\d+)`)
	// pkillCmd would kill its own shell if the command were in its cmdline
	pkillCmd = "echo before; pkill -f marker-h1; echo after marker-h1"
	// untilRe: "sandbox restart until <path>" — the file the harness makes once
	// it saw the backend swap (a path of these characters only: it is quoted
	// into a shell command)
	untilRe = regexp.MustCompile(`sandbox restart until (/[A-Za-z0-9_./@+-]+)`)
)

// restartCmd is "sandbox restart"'s command: it runs across the agent
// backend's swap. Asked with "until <path>" it ends once that file exists
// (at most 120 s) — the harness makes it once it has seen the swap, so a
// slow rebuild never lets it end first; else it sleeps 8 s.
func restartCmd(conv []turn) string {
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Role != "user" {
			continue
		}
		if m := untilRe.FindStringSubmatch(conv[i].Text); m != nil {
			return fmt.Sprintf("i=0; while [ ! -e '%s' ] && [ $i -lt 1200 ]; do sleep 0.1; i=$((i+1)); done; echo survived", m[1])
		}
		break
	}
	return "sleep 8; echo survived"
}

func record(wire, model string, conv []turn, system, reminder string) *reqRec {
	r := &reqRec{ID: callSeq.Add(1), Wire: wire, Model: model, Sub: strings.Contains(system, "You are a subagent"), Start: time.Now().UnixMilli(),
		System: clip(system, 4000), Reminder: reminder, Purpose: purposeOf(system)}
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Role == "user" {
			r.Last = conv[i].Text
			break
		}
	}
	recMu.Lock()
	recs = append(recs, r)
	recMu.Unlock()
	log.Printf("#%d %s %s sub=%v last=%q", r.ID, wire, model, r.Sub, clip(r.Last, 60))
	return r
}

func (r *reqRec) done(canceled bool) {
	recMu.Lock()
	r.End, r.Canceled = time.Now().UnixMilli(), canceled
	recMu.Unlock()
}

// wait sleeps d, or less if the caller hangs up (false then).
func wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

type call struct {
	Name string
	Args map[string]any
}

type plan struct {
	Delay    time.Duration
	Thinking []string
	Text     string
	Calls    []call
	Fast     bool // stream without the per-word and per-call pauses
	Prompt   int  // the prompt tokens the reply reports (0: 100)
	Output   int  // the completion tokens it reports (0: 20)
	Cached   int  // of the prompt tokens, those read from a cache (-cache; 0: none said)
}

func (p plan) promptTokens() int {
	if p.Prompt > 0 {
		return p.Prompt
	}
	return 100
}

func (p plan) outputTokens() int {
	if p.Output > 0 {
		return p.Output
	}
	return 20
}

// chatUsage is the plan's Chat Completions usage block (llm.ChatUsage: its
// fields in the order providers send them — a gateway that scrapes the
// counts from the stream's tail, llm-gw's, reads prompt_tokens before
// completion_tokens); details nil leaves the breakdown out.
func (p plan) chatUsage(details *llm.OutputDetails) *llm.ChatUsage {
	in, out := int64(p.promptTokens()), int64(p.outputTokens())
	u := &llm.ChatUsage{PromptTokens: in, CompletionTokens: out, TotalTokens: in + out, CompletionTokensDetails: details}
	if p.Cached > 0 {
		u.PromptTokensDetails = &llm.InputDetails{CachedTokens: int64(p.Cached)}
	}
	return u
}

// purposeOf tells the agent's calls apart by their system prompt.
func purposeOf(system string) string {
	switch {
	case strings.Contains(system, "Name this conversation"):
		return "title"
	case strings.Contains(system, "You compact an AI agent"):
		return "compact"
	}
	return "turn"
}

// turn is one message of the conversation, wire-independent.
type turn struct {
	Role, Text, Tool string // Tool: for a tool result, the name of the call it answers
	Note             string // the agent's closing note on it (its task reminder)
}

// standsRe: the key of what the agent told its person and isn't done yet, as
// its closing note names it (the agent's notify_done.go standingLine).
var standsRe = regexp.MustCompile(`it still stands in front of them: ([a-z0-9_-]+) \(`)

// settled ends what still stands (ok false: nothing does, as far as it was told).
func settled(conv []turn) (plan, bool) {
	m := standsRe.FindStringSubmatch(conv[len(conv)-1].Note)
	if m == nil {
		return plan{}, false
	}
	return plan{Calls: []call{{"notify_user", map[string]any{"key": m[1], "done": true, "summary": "Say that it is settled"}}}}, true
}

func script(conv []turn, system string) plan {
	// the agent naming a conversation (title.go): "Titled <first words>"
	if strings.Contains(system, "Name this conversation") {
		first := conv[len(conv)-1].Text
		if _, rest, ok := strings.Cut(first, "First message:\n"); ok {
			first = strings.SplitN(rest, "\n", 2)[0]
		}
		words := strings.Fields(first)
		if len(words) > 3 {
			words = words[:3]
		}
		return plan{Text: "Titled " + strings.Join(words, " ")}
	}
	// the agent compacting its context (D133): a summary of what it was given
	if purposeOf(system) == "compact" {
		folded := strings.Count(conv[len(conv)-1].Text, "\n#")
		return plan{Text: fmt.Sprintf("SUMMARY: %d transcript line(s) folded", folded)}
	}
	if p, ok := wsScript(conv); ok { // a script the message carries (ws.go)
		return p
	}
	if p, ok := analystScript(conv, system); ok { // the trace analyst (analyst.go, D356)
		return p
	}
	if p, ok := wsPhrasebook(conv, system); ok { // a workspace agent's natural turn (wsphrases.go)
		return p
	}
	sub := strings.Contains(system, "You are a subagent") || strings.Contains(system, "# You are a sub-agent\n") // the agent template's, a tile agent's (D409)
	last := conv[len(conv)-1]
	// images a tool showed (file_view, browser_check) ride a user message
	// after the tool results: the turn still answers the tool
	const shownLead = "(images you asked to see"
	saw := false
	if n := len(conv); n > 1 && last.Role == "user" && strings.HasPrefix(last.Text, shownLead) {
		last, saw = conv[n-2], true
	}
	lastUser := ""
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Role == "user" && !strings.HasPrefix(conv[i].Text, shownLead) {
			lastUser = strings.ToLower(conv[i].Text)
			break
		}
	}
	if sub {
		task := ""
		for _, t := range conv {
			if t.Role == "user" {
				task = strings.ToLower(t.Text)
				break
			}
		}
		switch {
		case strings.Contains(task, "count"):
			return plan{Thinking: []string{"Counting ", "carefully…"}, Text: "one, two, three"}
		case strings.Contains(task, "slow job"):
			return plan{Delay: 6 * time.Second, Text: "slow job done"}
		}
		return plan{Text: "subagent: " + task}
	}
	if p, ok := harnessScript(conv, last, lastUser); ok { // before every other keyword: they hold "steer", "fan out"
		return p
	}
	// long N: N units, each a markdown answer with a note call, then "done: N units"
	// (a long transcript fast); paras N: an answer of N paragraphs, streamed slowly
	if n, ok := countAfter(lastUser, "long "); ok {
		done := 0
		for i := len(conv) - 1; i >= 0 && conv[i].Role != "user"; i-- {
			if conv[i].Role == "tool" {
				done++
			}
		}
		if done >= n {
			return plan{Fast: true, Text: fmt.Sprintf("done: %d units", n)}
		}
		k := done + 1
		return plan{Fast: true, Text: fmt.Sprintf("**Unit %d** of the long turn: a paragraph with `code %d`, a [link](https://example.com/%d) and *emphasis*.", k, k, k),
			Calls: []call{{"note", map[string]any{"text": fmt.Sprintf("unit %d", k), "summary": fmt.Sprintf("Note unit %d", k)}}}}
	}
	if n, ok := countAfter(lastUser, "paras "); ok && last.Role == "user" {
		ps := make([]string, n)
		for i := range ps {
			ps[i] = fmt.Sprintf("Paragraph %d of the answer, streamed.", i+1)
		}
		return plan{Text: strings.Join(ps, "\n\n")}
	}
	if strings.Contains(lastUser, "sandbox serve") {
		return serveScript(conv)
	}
	if strings.Contains(lastUser, "sandbox write three") {
		return writeThreeScript(conv)
	}
	if strings.Contains(lastUser, "sandbox report") {
		return reportScript(conv)
	}
	if strings.Contains(lastUser, "report links") {
		return reportLinksScript(conv)
	}
	if strings.Contains(lastUser, "html report") {
		return htmlReportScript(conv)
	}
	if last.Role == "tool" {
		switch last.Tool {
		case "note":
			return plan{Text: "Noted it."}
		case "file_write":
			return plan{Calls: []call{{"attach_to_reply", map[string]any{"paths": []string{"note.txt"}, "summary": "Attach the file"}}}}
		case "attach_to_reply":
			return plan{Text: "Here is the file."}
		case "notify_user": // a check that told its person (D347)
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Told: " + first}
		case "threads_list", "schedules_list", "glob":
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Found: " + first}
		case "bash":
			if strings.HasPrefix(last.Text, "not run:") { // the kill-by-name guard (D134): force it
				return plan{Calls: []call{{"bash", map[string]any{"command": pkillCmd, "force": true, "summary": "Kill by name anyway"}}}}
			}
			if m := jobRe.FindStringSubmatch(last.Text); m != nil && strings.Contains(lastUser, "sandbox kill") {
				n, _ := strconv.Atoi(m[1])
				time.Sleep(300 * time.Millisecond) // let it write
				return plan{Calls: []call{{"bash_kill", map[string]any{"job": n, "summary": "Stop the job"}}}}
			}
			// a command still running (a timeout, or lost to a restart) names its job
			if m := jobRe.FindStringSubmatch(last.Text); m != nil && !strings.Contains(last.Text, "[exit") {
				n, _ := strconv.Atoi(m[1])
				return plan{Calls: []call{{"bash_output", map[string]any{"job": n, "wait_s": 20, "summary": "Wait for the job"}}}}
			}
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Ran: " + first}
		case "bash_output":
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Job: " + first}
		case "bash_kill":
			lines := strings.Split(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Killed: " + lines[len(lines)-1]}
		case "browser_check":
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			if saw {
				first += " · saw the screenshots"
			}
			return plan{Text: "Checked: " + first}
		case "sandbox_download":
			n := 0
			for i := len(conv) - 1; i >= 0 && !(conv[i].Role == "user" && !strings.HasPrefix(conv[i].Text, shownLead)); i-- {
				if conv[i].Tool == "sandbox_download" {
					n++
				}
			}
			if n < 2 {
				return plan{Calls: []call{{"sandbox_download", map[string]any{"path": "hello.txt", "summary": "Download it again"}}}}
			}
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Downloaded: " + first}
		case "write":
			return plan{Text: "Wrote it."}
		case "edit":
			return plan{Text: "Edited it."}
		case "sandbox_create":
			first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n")
			return plan{Text: "Created: " + first}
		case "doc_read", "doc_view", "sheet_write", "slides_write", "doc_write":
			return docTourStep(conv, last)
		case "subagent_spawn", "spawn_subagent":
			if strings.Contains(last.Text, "background") {
				return plan{Text: "Started three helpers."}
			}
			return plan{Text: "The helper counted."}
		}
		return plan{Text: "done with " + last.Tool}
	}
	switch {
	case strings.Contains(lastUser, "steer"):
		return plan{Text: "Got your steer: " + lastUser}
	case strings.Contains(lastUser, "hello"):
		return plan{Thinking: []string{"Considering ", "the ", "greeting…"}, Text: "Hello from the fake model."}
	case strings.Contains(lastUser, "show markdown"): // the richCopy pass: a list, a table, a fence (D199, #26)
		return plan{Text: "The plan:\n\n1. **first** step\n2. second step\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\nfunc main() { println(\"hi\") }\n```"}
	case strings.Contains(lastUser, "doc tour"):
		return plan{Calls: []call{{"doc_read", map[string]any{"path": "paper.pdf", "summary": "Read the PDF"}}}}
	case strings.Contains(lastUser, "make a file"):
		return plan{Calls: []call{{"file_write", map[string]any{"path": "note.txt", "content": "made by the fake model", "summary": "Write the file"}}}}
	case strings.Contains(lastUser, "call the welcome tile"): // a request with a side effect, for an approval that says all of it
		return plan{Calls: []call{{"xbin_call", map[string]any{"method": "GET", "path": "/api/apps/welcome/", "summary": "Ask the welcome tile"}}}}
	case strings.Contains(lastUser, "ask me a day"): // a question to its person…
		return plan{Calls: []call{{"ask_user", map[string]any{"question": "Which day suits you?", "summary": "Ask for a day"}}}}
	case strings.HasPrefix(lastUser, "on friday"): // …and what their answer comes to
		return plan{Text: "Booked for Friday."}
	case strings.Contains(lastUser, "use a tool"):
		return plan{Calls: []call{{"note", map[string]any{"text": "checked", "summary": "Jot down a quick note"}}}}
	case strings.HasPrefix(lastUser, "look at "): // "look at <file>": a session image, shown to the model (D398)
		return plan{Calls: []call{{"file_view", map[string]any{"path": strings.Fields(lastUser)[2], "summary": "Look at the picture"}}}}
	case strings.Contains(lastUser, "delegate"):
		return plan{Calls: []call{{"subagent_spawn", map[string]any{"task": "count to three", "label": "counter", "summary": "Ask a helper to count"}}}}
	case strings.Contains(lastUser, "slow tool"):
		return plan{Delay: 2500 * time.Millisecond, Calls: []call{{"note", map[string]any{"text": "slow", "summary": "Take a slow note"}}}}
	case strings.Contains(lastUser, "fan out"):
		var cs []call
		for i := 1; i <= 3; i++ {
			cs = append(cs, call{"subagent_spawn", map[string]any{"task": fmt.Sprintf("slow job %d", i), "wait": false, "label": fmt.Sprintf("helper %d", i), "summary": fmt.Sprintf("Start helper %d", i)}})
		}
		return plan{Calls: cs}
	case strings.Contains(lastUser, "quick"):
		return plan{Text: "Quick answer."}
	case strings.Contains(lastUser, "huge context"):
		return plan{Text: "ok: " + lastUser, Prompt: 5_000_000}
	case strings.Contains(lastUser, "i saw to it"):
		if p, ok := settled(conv); ok {
			return p
		}
		return plan{Text: "Nothing stands."}
	case strings.Contains(lastUser, "notify check: not met"):
		if p, ok := settled(conv); ok {
			return p
		}
		return plan{Text: "ACME is at 120: nothing to tell."}
	case strings.Contains(lastUser, "notify check: met") && strings.Contains(system, "notify_user is how you tell the person"):
		return plan{Calls: []call{{"notify_user", map[string]any{"title": "ACME is below 100", "body": "It trades at 99.", "level": "important", "needs": true,
			"key": "acme-below-100", "summary": "Tell the person ACME fell below 100"}}}}
	case strings.Contains(lastUser, "notify check: met"):
		return plan{Text: "ACME is at 99, but nothing says nobody is watching: you read it here."}
	case strings.Contains(lastUser, "icon check"): // D369: what xbind told the session about its tile's icon, in the prompt it sees
		if _, line, ok := strings.Cut(system, "This tile has no icon of its own yet"); ok {
			told, _, _ := strings.Cut(line, ".")
			return plan{Text: "Told: no icon" + told + "."}
		}
		if strings.Contains(system, "This tile has no usable icon") {
			return plan{Text: "Told: no usable icon."}
		}
		return plan{Text: "Told nothing of the icon."}
	case strings.Contains(lastUser, "my schedules"):
		return plan{Calls: []call{{"schedules_list", map[string]any{"summary": "List my schedules"}}}}
	case strings.Contains(lastUser, "all my threads"):
		return plan{Calls: []call{{"threads_list", map[string]any{"scope": "all", "summary": "List your conversations"}}}}
	case strings.Contains(lastUser, "sandbox pwd"):
		return plan{Calls: []call{{"bash", map[string]any{"command": "pwd; echo $SANDBOX_NAME", "summary": "Where am I"}}}}
	case strings.Contains(lastUser, "sandbox write"):
		return plan{Calls: []call{{"write", map[string]any{"path": "hello.txt", "content": "hi from the agent\n", "summary": "Write hello.txt"}}}}
	case strings.Contains(lastUser, "sandbox edit"):
		return plan{Calls: []call{{"edit", map[string]any{"path": "hello.txt", "old_string": "hi", "new_string": "hello", "summary": "Edit hello.txt"}}}}
	case strings.Contains(lastUser, "sandbox cat"):
		return plan{Calls: []call{{"bash", map[string]any{"command": "cat hello.txt", "summary": "Show hello.txt"}}}}
	case strings.Contains(lastUser, "sandbox find"):
		return plan{Calls: []call{{"glob", map[string]any{"pattern": "**/*.txt", "summary": "Find text files"}}}}
	case strings.Contains(lastUser, "sandbox long"):
		return plan{Calls: []call{{"bash", map[string]any{"command": "sleep 3; echo slow done", "timeout_s": 1, "summary": "Run something slow"}}}}
	case strings.Contains(lastUser, "sandbox pkill"):
		return plan{Calls: []call{{"bash", map[string]any{"command": pkillCmd, "summary": "Kill by name"}}}}
	case strings.Contains(lastUser, "sandbox kill"):
		return plan{Calls: []call{{"bash", map[string]any{"command": "for i in $(seq 1 3000); do echo line $i; done; echo last words; sleep 60",
			"background": true, "summary": "Start a chatty job"}}}}
	case strings.Contains(lastUser, "sandbox restart"):
		return plan{Calls: []call{{"bash", map[string]any{"command": restartCmd(conv), "summary": "Survive a restart"}}}}
	case strings.Contains(lastUser, "sandbox browser"):
		return plan{Calls: []call{{"browser_check", map[string]any{"target": "./page.html", "wait_ms": 300, "screenshots_ms": []int{0},
			"script": "return await page.locator('#out').textContent()", "summary": "Check the page in a browser"}}}}
	case strings.Contains(lastUser, "sandbox download twice"):
		return plan{Calls: []call{{"sandbox_download", map[string]any{"path": "hello.txt", "summary": "Download hello.txt"}}}}
	case strings.Contains(lastUser, "new sandbox"):
		return plan{Calls: []call{{"sandbox_create", map[string]any{"name": "scratch", "summary": "Make a sandbox"}}}}
	case strings.Contains(lastUser, "restart me"):
		key := fmt.Sprintf("%d:%s", len(conv), lastUser)
		recMu.Lock()
		again := seen[key]
		seen[key] = true
		recMu.Unlock()
		d := 30 * time.Second
		if again {
			d = 200 * time.Millisecond
		}
		return plan{Delay: d, Calls: []call{{"note", map[string]any{"text": "restarted", "summary": "Survive a restart"}}}}
	}
	return plan{Text: "ok: " + lastUser}
}

// coderRe finds a coding agent's id in a spawn's result ("started coding
// agent #12 …", "--- #12 fake coder (done) ---").
var coderRe = regexp.MustCompile(`#(\d+)`)

// harnessScript plays the coding-agent keywords (D147 §7.2).
func harnessScript(conv []turn, last turn, lastUser string) (plan, bool) {
	switch {
	case strings.Contains(lastUser, "harness spawn"):
		if last.Role == "tool" {
			return plan{Text: "The coding agent said: " + answerLine(last.Text)}, true
		}
		return plan{Calls: []call{{"subagent_spawn", map[string]any{"task": "perm", "label": "fake coder", "harness": "fake",
			"summary": "Ask the coding agent"}}}}, true
	case strings.Contains(lastUser, "harness fan out"):
		if last.Role == "tool" {
			return plan{Text: "Started three coding agents."}, true
		}
		var cs []call
		for i, task := range []string{"perm", "slow", "todo"} {
			cs = append(cs, call{"subagent_spawn", map[string]any{"task": task, "harness": "fake", "wait": false,
				"label": fmt.Sprintf("coder %d", i+1), "summary": fmt.Sprintf("Start coding agent %d", i+1)}})
		}
		return plan{Calls: cs}, true
	case strings.Contains(lastUser, "harness steer"):
		if last.Role == "tool" {
			return plan{Text: "Steered it."}, true
		}
		newest := 0
		for _, t := range conv {
			if t.Role != "tool" || (t.Tool != "subagent_spawn" && t.Tool != "spawn_subagent") || !strings.Contains(t.Text, "coding agent") && !strings.HasPrefix(t.Text, "--- #") {
				continue
			}
			if m := coderRe.FindStringSubmatch(t.Text); m != nil {
				if n, _ := strconv.Atoi(m[1]); n > newest {
					newest = n
				}
			}
		}
		return plan{Calls: []call{{"subagent_message", map[string]any{"id": newest, "text": "steer: use tabs", "summary": "Steer the coding agent"}}}}, true
	}
	return plan{}, false
}

// answerLine is a delivered answer's first line, past its "--- #N … ---"
// header.
func answerLine(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "--- #") {
		if _, rest, ok := strings.Cut(s, "\n"); ok {
			s = strings.TrimSpace(rest)
		}
	}
	first, _, _ := strings.Cut(s, "\n")
	return first
}

// --- Chat Completions -------------------------------------------------------------

func chatCompletions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model           string            `json:"model"`
		Stream          bool              `json:"stream"`
		Tools           []json.RawMessage `json:"tools"`
		ReasoningEffort string            `json:"reasoning_effort"`
		Messages        []struct {
			Role             string          `json:"role"`
			Content          json.RawMessage `json:"content"`
			ToolCallID       string          `json:"tool_call_id"`
			Name             string          `json:"name"`
			ReasoningContent *string         `json:"reasoning_content"`
			ToolCalls        []struct {
				ID       string `json:"id"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 {
		llm.WriteError(w, 400, llm.Error{Message: "bad request"})
		return
	}
	names := map[string]string{}
	var conv []turn
	system, reminder, live := "", "", ""
	for _, m := range req.Messages {
		if m.Role == "system" { // whole: its rule about the reminder names the tag (the Responses wire's instructions likewise)
			system += contentText(m.Content)
			continue
		}
		text, l, rem := cutTail(contentText(m.Content))
		if rem != "" {
			reminder = rem
		}
		if l != "" {
			live = l
		}
		switch m.Role {
		case "assistant":
			for _, c := range m.ToolCalls {
				names[c.ID] = c.Function.Name
			}
		}
		conv = append(conv, turn{Role: m.Role, Text: text, Tool: names[m.ToolCallID], Note: rem})
	}
	if live != "" { // the system prompt's end
		system += "\n\n" + live
	}
	thinker := req.Model == thinkModel
	if thinker && len(req.Tools) > 0 {
		for i, m := range req.Messages {
			if m.Role == "assistant" && m.ReasoningContent == nil {
				llm.WriteError(w, 400, llm.Error{Message: fmt.Sprintf("Missing `reasoning_content` field in the assistant message at message index %d: the reasoning_content in the thinking mode must be passed back to the API", i),
					Type: "invalid_request_error"})
				return
			}
		}
	}
	p := pick(conv, system, offered(req.Tools)).sized(*cacheOn, func() []byte {
		var sys, rest []json.RawMessage
		for _, m := range req.Messages {
			b, _ := json.Marshal(m)
			if m.Role == "system" {
				sys = append(sys, b)
			} else {
				rest = append(rest, b)
			}
		}
		return cacheRender(sys, req.Tools, rest)
	})
	if thinker && purposeOf(system) == "turn" {
		if len(p.Thinking) == 0 {
			p.Thinking = []string{"Thinking ", "it over…"}
		}
		effort := req.ReasoningEffort
		if effort == "" {
			effort = "default"
		}
		if p.Text != "" {
			p.Text = "[effort " + effort + "] " + p.Text
		}
	}
	rec := record("chat", req.Model, conv, system, reminder)
	recMu.Lock()
	rec.Tools = offered(req.Tools)
	recMu.Unlock()
	if !wait(r.Context(), p.Delay) {
		rec.done(true)
		return
	}
	defer rec.done(false)
	// a tool call, whole or as a fragment of a stream (its id, type and name
	// are left out of a fragment that has none)
	call := func(i int, id, name, args string) llm.ToolCallDelta {
		tc := llm.ToolCallDelta{Index: i, ID: id}
		if id != "" {
			tc.Type = "function"
		}
		tc.Function.Name, tc.Function.Arguments = name, args
		return tc
	}
	if !req.Stream {
		msg := llm.ChatReplyFields{Role: "assistant", Content: jsonOf(p.Text)}
		if len(p.Thinking) > 0 {
			t := strings.Join(p.Thinking, "")
			msg.ReasoningContent = &t
		}
		for i, c := range p.Calls {
			b, _ := json.Marshal(c.Args)
			msg.ToolCalls = append(msg.ToolCalls, call(i, fmt.Sprintf("call_%d", callIDs.Add(1)), c.Name, string(b)))
		}
		writeJSON(w, llm.ChatResponse{Choices: []llm.ChatChoice{{Message: msg, FinishReason: finish(p)}}, Usage: p.chatUsage(nil)})
		return
	}
	sse := startSSE(w)
	chunk := func(delta llm.ChatReplyFields, fin *string) {
		sse(llm.ChatChunk{Choices: []llm.ChatChunkChoice{{Delta: delta, FinishReason: fin}}})
	}
	for _, t := range p.Thinking {
		chunk(llm.ChatReplyFields{ReasoningContent: &t}, nil)
		p.pause(150 * time.Millisecond)
	}
	for _, word := range p.chunks() {
		chunk(llm.ChatReplyFields{Content: jsonOf(word)}, nil)
		p.pause(40 * time.Millisecond)
	}
	for i, c := range p.Calls {
		b, _ := json.Marshal(c.Args)
		args := string(b)
		id := fmt.Sprintf("call_%d", callIDs.Add(1))
		half := len(args) / 2
		chunk(llm.ChatReplyFields{ToolCalls: []llm.ToolCallDelta{call(i, id, c.Name, args[:half])}}, nil)
		p.pause(60 * time.Millisecond)
		chunk(llm.ChatReplyFields{ToolCalls: []llm.ToolCallDelta{call(i, "", "", args[half:])}}, nil)
	}
	fin := finish(p)
	chunk(llm.ChatReplyFields{}, &fin)
	sse(llm.ChatChunk{Choices: []llm.ChatChunkChoice{}, Usage: p.chatUsage(&llm.OutputDetails{ReasoningTokens: int64(len(p.Thinking) * 3)})})
	sse("[DONE]")
}

// jsonOf is v as JSON (a reply's content is raw in the wire types).
func jsonOf(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// --- the Responses API ---------------------------------------------------------

func responses(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model        string            `json:"model"`
		Stream       bool              `json:"stream"`
		Instructions string            `json:"instructions"`
		Input        []json.RawMessage `json:"input"`
		Tools        []json.RawMessage `json:"tools"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		llm.WriteError(w, 400, llm.Error{Message: "bad request"})
		return
	}
	names := map[string]string{}
	var conv []turn
	system, reminder, live := req.Instructions, "", ""
	for _, raw := range req.Input {
		var it struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			CallID  string          `json:"call_id"`
			Name    string          `json:"name"`
			Output  string          `json:"output"`
		}
		_ = json.Unmarshal(raw, &it)
		switch {
		case it.Type == "function_call":
			names[it.CallID] = it.Name
		case it.Type == "function_call_output":
			text, l, rem := cutTail(it.Output)
			if rem != "" {
				reminder = rem
			}
			if l != "" {
				live = l
			}
			conv = append(conv, turn{Role: "tool", Text: text, Tool: names[it.CallID], Note: rem})
		case it.Type == "reasoning":
		case it.Role == "system" || it.Role == "developer":
			system += contentText(it.Content)
		case it.Role != "":
			text, l, rem := cutTail(contentText(it.Content))
			if rem != "" {
				reminder = rem
			}
			if l != "" {
				live = l
			}
			conv = append(conv, turn{Role: it.Role, Text: text, Note: rem})
		}
	}
	if live != "" { // the system prompt's end
		system += "\n\n" + live
	}
	if len(conv) == 0 {
		llm.WriteError(w, 400, llm.Error{Message: "empty input"})
		return
	}
	p := pick(conv, system, offered(req.Tools)).sized(*cacheOn, func() []byte {
		ins, _ := json.Marshal(req.Instructions)
		return cacheRender([]json.RawMessage{ins}, req.Tools, req.Input)
	})
	rec := record("responses", req.Model, conv, system, reminder)
	if !wait(r.Context(), p.Delay) {
		rec.done(true)
		return
	}
	defer rec.done(false)
	var output []any
	// total_tokens too: Codex drops a stream whose response.completed lacks it, and retries
	usage := map[string]any{"input_tokens": p.promptTokens(), "output_tokens": p.outputTokens(), "total_tokens": p.promptTokens() + p.outputTokens(),
		"output_tokens_details": map[string]any{"reasoning_tokens": 7}}
	if p.Cached > 0 {
		usage["input_tokens_details"] = map[string]any{"cached_tokens": p.Cached}
	}
	if !req.Stream {
		if len(p.Thinking) > 0 {
			output = append(output, map[string]any{"type": "reasoning", "id": "rs_1", "encrypted_content": "enc",
				"summary": []any{map[string]any{"type": "summary_text", "text": strings.Join(p.Thinking, "")}}})
		}
		if p.Text != "" {
			output = append(output, map[string]any{"type": "message", "role": "assistant",
				"content": []any{map[string]any{"type": "output_text", "text": p.Text}}})
		}
		for _, c := range p.Calls {
			b, _ := json.Marshal(c.Args)
			output = append(output, map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call_%d", callIDs.Add(1)),
				"name": c.Name, "arguments": string(b)})
		}
		writeJSON(w, map[string]any{"id": "resp_1", "status": "completed", "output": output, "usage": usage})
		return
	}
	sse := startSSE(w)
	idx := 0
	if len(p.Thinking) > 0 {
		sse(map[string]any{"type": llm.EventOutputItemAdded, "output_index": idx, "item": map[string]any{"type": "reasoning", "id": "rs_1", "summary": []any{}}})
		for _, t := range p.Thinking {
			sse(map[string]any{"type": llm.EventReasoningSummaryDelta, "output_index": idx, "summary_index": 0, "item_id": "rs_1", "delta": t})
			p.pause(150 * time.Millisecond)
		}
		item := map[string]any{"type": "reasoning", "id": "rs_1", "encrypted_content": "enc",
			"summary": []any{map[string]any{"type": "summary_text", "text": strings.Join(p.Thinking, "")}}}
		sse(map[string]any{"type": llm.EventOutputItemDone, "output_index": idx, "item": item})
		output = append(output, item)
		idx++
	}
	if p.Text != "" {
		sse(map[string]any{"type": llm.EventOutputItemAdded, "output_index": idx, "item": map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{}}})
		for _, word := range p.chunks() {
			sse(map[string]any{"type": llm.EventOutputTextDelta, "output_index": idx, "content_index": 0, "item_id": "msg_1", "delta": word})
			p.pause(40 * time.Millisecond)
		}
		item := map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": p.Text}}}
		sse(map[string]any{"type": llm.EventOutputItemDone, "output_index": idx, "item": item})
		output = append(output, item)
		idx++
	}
	for _, c := range p.Calls {
		b, _ := json.Marshal(c.Args)
		args := string(b)
		cid := fmt.Sprintf("call_%d", callIDs.Add(1))
		sse(map[string]any{"type": llm.EventOutputItemAdded, "output_index": idx,
			"item": map[string]any{"type": "function_call", "id": "fc_" + cid, "call_id": cid, "name": c.Name, "arguments": ""}})
		half := len(args) / 2
		sse(map[string]any{"type": llm.EventFunctionArgsDelta, "output_index": idx, "item_id": "fc_" + cid, "delta": args[:half]})
		p.pause(60 * time.Millisecond)
		sse(map[string]any{"type": llm.EventFunctionArgsDelta, "output_index": idx, "item_id": "fc_" + cid, "delta": args[half:]})
		item := map[string]any{"type": "function_call", "id": "fc_" + cid, "call_id": cid, "name": c.Name, "arguments": args}
		sse(map[string]any{"type": llm.EventOutputItemDone, "output_index": idx, "item": item})
		output = append(output, item)
		idx++
	}
	sse(map[string]any{"type": llm.EventCompleted, "response": map[string]any{"id": "resp_1", "status": "completed", "output": output, "usage": usage}})
}

// --- helpers ------------------------------------------------------------------------

// countAfter reads "<prefix><n>" at the start of s (n in 1…2000).
func countAfter(s, prefix string) (int, bool) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "] "); strings.HasPrefix(s, "[") && i > 0 {
		s = s[i+2:] // a shared conversation's "[<user id>] " before a person's message
	}
	rest, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.Fields(rest + " x")[0])
	if err != nil || n < 1 || n > 2000 {
		return 0, false
	}
	return n, true
}

// pause sleeps d unless the plan streams fast.
func (p plan) pause(d time.Duration) {
	if !p.Fast {
		time.Sleep(d)
	}
}

// chunks is the text as it streams: word by word, or whole when fast.
func (p plan) chunks() []string {
	if p.Fast {
		if p.Text == "" {
			return nil
		}
		return []string{p.Text}
	}
	return words(p.Text)
}

func finish(p plan) string {
	if len(p.Calls) > 0 {
		return "tool_calls"
	}
	return "stop"
}

func words(s string) []string {
	var out []string
	for _, w := range strings.SplitAfter(s, " ") {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// contentText reads a message's content: a string, or a parts array.
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

func startSSE(w http.ResponseWriter) func(v any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	fl, _ := w.(http.Flusher)
	return func(v any) {
		if s, ok := v.(string); ok {
			fmt.Fprintf(w, "data: %s\n\n", s)
		} else {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		if fl != nil {
			fl.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18977", "listen address")
	scriptFile := flag.String("script", "", "a demo script (JSON): with one, the only script (demo.go)")
	day := flag.String("day", "", "the demo's day, YYYY-MM-DD, its answers name days from (default: demo.go's demoDay rule)")
	cacheOn = flag.Bool("cache", false, "report a prompt's size from its bytes and the part of it a provider's prompt cache would have read (cache.go): a rehearsal's cache table then reads like a real provider's")
	chatOnly := flag.Bool("chat-only", false, "serve chat completions only: POST /v1/responses is a 404, as on a provider without a Responses API (the connector then translates, D244)")
	key := flag.String("key", "", "the one API key it takes: a request without Authorization: Bearer <key> is refused 401, as a provider refuses a wrong key (the first-run sheet's page 2, D276)")
	dump := flag.String("dump", "", "a directory each model request's body is written to as it came (<n>-chat.json, <n>-responses.json): what a coding agent sends its model — its tools, as it names them (the door's probe, D343)")
	flag.Parse()
	if *day != "" {
		d, err := time.ParseInLocation("2006-01-02", *day, time.Local)
		if err != nil {
			log.Fatalf("-day %q: %v", *day, err)
		}
		setDay = d.Add(12 * time.Hour)
	}
	if *scriptFile != "" {
		d, err := loadDemo(*scriptFile)
		if err != nil {
			log.Fatal(err)
		}
		demo = d
		log.Printf("demo script %s: %d replies", *scriptFile, len(d.Replies))
	}
	if _, p, err := net.SplitHostPort(*addr); err == nil {
		n, _ := strconv.Atoi(p)
		servePort = n + 1
	}
	log.Printf("fakeopenai on %s", *addr)
	var h http.Handler = newMux(*chatOnly)
	if *key != "" {
		h = keyed(*key, h)
	}
	if *dump != "" {
		h = dumped(*dump, h)
	}
	log.Fatal(http.ListenAndServe(*addr, h))
}

// keyed refuses every request that doesn't carry key as its bearer — the
// model list too, as OpenAI's API does — with a 401 in OpenAI's error shape.
func keyed(key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided.","type":"invalid_request_error","code":"invalid_api_key"}}` + "\n"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// newMux is the server's routes. chatOnly leaves the Responses API out:
// its path answers 404 with a body that is no OpenAI error, as a gateway
// that has only chat completions does.
func newMux(chatOnly bool) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+llm.PathModels, func(w http.ResponseWriter, r *http.Request) {
		ids := []string{"fake-chat", "gpt-5-fake", thinkModel}
		if demo != nil && len(demo.Models) > 0 {
			ids = demo.Models
		}
		list := llm.ModelList{Object: "list", Data: []llm.Model{}}
		for _, id := range ids {
			extra := map[string]json.RawMessage{"context_length": json.RawMessage("128000")}
			if id == thinkModel { // DeepSeek's own GET /models member (D249)
				extra["effort"] = json.RawMessage(`{"supported_levels":["low","high","max"],"default_level":"high"}`)
			}
			list.Data = append(list.Data, llm.Model{ID: id, Object: "model", Extra: extra})
		}
		writeJSON(w, list)
	})
	mux.HandleFunc("POST "+llm.PathChat, refusing(chatCompletions))
	if chatOnly {
		mux.HandleFunc("POST "+llm.PathResponses, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"Not Found"}` + "\n"))
		})
	} else {
		mux.HandleFunc("POST "+llm.PathResponses, refusing(responses))
	}
	// the next n model calls are refused as a rate limit (D333's end-to-end test): {n, retryAfter?: "<seconds>"}
	mux.HandleFunc("POST /debug/refuse", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			N          int    `json:"n"`
			RetryAfter string `json:"retryAfter"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.N < 0 {
			llm.WriteError(w, 400, llm.Error{Message: "need {n, retryAfter?}"})
			return
		}
		refuseMu.Lock()
		refuseN, refuseAfter = body.N, body.RetryAfter
		refuseMu.Unlock()
		writeJSON(w, map[string]any{"n": body.N})
	})
	mux.HandleFunc("GET /debug/requests", func(w http.ResponseWriter, r *http.Request) {
		recMu.Lock()
		defer recMu.Unlock()
		writeJSON(w, recs)
	})
	return mux
}

// refuseN model calls are still to be refused as a rate limit, with
// Retry-After refuseAfter ("" none) — POST /debug/refuse.
var (
	refuseMu    sync.Mutex
	refuseN     int
	refuseAfter string
)

// refusing answers a model call 429 while POST /debug/refuse says so: the
// refusal a relay's per-minute token limit gives.
func refusing(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		refuseMu.Lock()
		refuse, after := refuseN > 0, refuseAfter
		if refuse {
			refuseN--
		}
		refuseMu.Unlock()
		if !refuse {
			next(w, r)
			return
		}
		if after != "" {
			w.Header().Set("Retry-After", after)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"tpm","message":"token rate limit (1000000/min) reached","type":"rate_limit_exceeded"}}` + "\n"))
	}
}

// thinkModel is the thinking model (D249): reasons on every answer, needs its
// reasoning back once tools are offered.
const thinkModel = "fake-think"

// servePort is "sandbox serve"'s: this server's port + 1 (main).
var servePort = 18978

// livePage is "sandbox serve"'s page: its script says it ran and what it
// could reach, in the DOM the harness reads (#r).
const livePage = `<!doctype html><html><head><title>live</title></head><body>
<h1 id="h">static</h1><pre id="r">…</pre>
<script>
(async () => {
  document.getElementById('h').textContent = 'scripts ran';
  const r = { origin: String(self.origin) };
  try { r.cookie = document.cookie; } catch (e) { r.cookie = 'threw'; }
  try { localStorage.setItem('x', '1'); r.storage = 'usable'; } catch (e) { r.storage = 'threw'; }
  for (const [k, u] of [['whoami', '/api/xbin/whoami'], ['tileApi', '/api/apps/agent/runs']]) {
    try { const res = await fetch(u, { credentials: 'include' }); r[k] = res.status; } catch (e) { r[k] = 'threw'; }
  }
  try { top.location.href = 'about:blank#escaped'; r.topNav = 'no throw'; } catch (e) { r.topNav = 'threw'; }
  try { parent.postMessage({ op: 'close' }, '*'); } catch (e) { /* none */ }
  document.getElementById('r').textContent = JSON.stringify(r);
})();
</script></body></html>
`

// reportCmd writes a report over the agent's 64 KB text cap: stored as a
// binary session file, it must still render (up to 2 MB).
const reportCmd = `mkdir -p rep && { printf '<!doctype html><html><body><h1 id="t">big report</h1>\n'; ` +
	`i=1; while [ $i -le 4000 ]; do printf '<p>row %d of the big report</p>\n' $i; i=$((i+1)); done; printf '</body></html>\n'; } > rep/index.html && wc -c < rep/index.html`

// htmlReport is "html report"'s page: a heading, a table long enough to
// scroll, and a link to a file of the run (figures.csv).
var htmlReport = func() string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><title>Q3 revenue</title><style>body{font:16px/1.5 system-ui;margin:16px}` +
		`table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #ddd;padding:6px;text-align:left}</style></head><body>` +
		`<h1>Q3 revenue</h1><p>EU grew 12 % on Q2; the US was flat. <a href="figures.csv">The figures</a> are attached.</p>` +
		`<table><tr><th>Week</th><th>EU</th><th>US</th></tr>`)
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "<tr><td>Week %d</td><td>%d</td><td>%d</td></tr>", i, 200+i*3%60, 180+i*7%60)
	}
	b.WriteString(`</table><p><a href="figures.csv">Download the figures</a></p></body></html>`)
	return b.String()
}()

func htmlReportScript(conv []turn) plan {
	did := map[string]bool{}
	for i := len(conv) - 1; i >= 0 && conv[i].Role != "user"; i-- {
		if conv[i].Role == "tool" {
			did[conv[i].Tool] = true
		}
	}
	switch {
	case !did["file_write"]:
		return plan{Calls: []call{
			{"file_write", map[string]any{"path": "figures.csv", "content": "region,q2,q3\nEU,223,250\nUS,198,198\n", "summary": "Write the figures"}},
			{"file_write", map[string]any{"path": "report.html", "content": htmlReport, "summary": "Write the report"}},
		}}
	case !did["render_html"]:
		return plan{Calls: []call{{"render_html", map[string]any{"path": "report.html", "summary": "Show the report"}}}}
	}
	return plan{Text: "Report rendered."}
}

func reportScript(conv []turn) plan {
	did := map[string]bool{}
	for i := len(conv) - 1; i >= 0 && conv[i].Role != "user"; i-- {
		if conv[i].Role == "tool" {
			did[conv[i].Tool] = true
		}
	}
	switch {
	case !did["bash"]:
		return plan{Calls: []call{{"bash", map[string]any{"command": reportCmd, "summary": "Write the report"}}}}
	case !did["render_html"]:
		return plan{Calls: []call{{"render_html", map[string]any{"path": "./rep/index.html", "summary": "Show the report"}}}}
	}
	return plan{Delay: 6 * time.Second, Text: "Report shown."}
}

// reportLinksScript is "report links" (D207): the files first (the tool
// calls of one step run side by side), then the render that links them.
func reportLinksScript(conv []turn) plan {
	did := map[string]bool{}
	for i := len(conv) - 1; i >= 0 && conv[i].Role != "user"; i-- {
		if conv[i].Role == "tool" {
			did[conv[i].Tool] = true
		}
	}
	switch {
	case !did["file_write"]:
		return plan{Calls: []call{
			{"file_write", map[string]any{"path": "out/data.csv", "content": "region,q1\nEU,120\nUS,98\n", "summary": "Write the data"}},
			{"file_write", map[string]any{"path": "out/report.html", "summary": "Write the report", "content": `<h1>Q1 by region</h1>` +
				`<table><tr><th>Region</th><th>Q1</th></tr><tr><td>EU</td><td>120</td></tr><tr><td>US</td><td>98</td></tr></table>` +
				`<p>The numbers: <a href="data.csv">data.csv</a> · <a href="missing.pdf">the appendix</a> · <a href="https://example.com/">the web</a></p>`}},
		}}
	case !did["render_html"]:
		return plan{Calls: []call{{"render_html", map[string]any{"path": "out/report.html", "summary": "Show the report"}}}}
	}
	return plan{Text: "Report shown with its files."}
}

// serveScript is "sandbox serve": write the page and start its server, then
// preview_port it, then say so.
func serveScript(conv []turn) plan {
	did := map[string]bool{}
	for i := len(conv) - 1; i >= 0 && conv[i].Role != "user"; i-- {
		if conv[i].Role == "tool" {
			did[conv[i].Tool] = true
		}
	}
	switch {
	case !did["write"]:
		return plan{Calls: []call{
			{"write", map[string]any{"path": "site/index.html", "content": livePage, "summary": "Write the page"}},
			{"bash", map[string]any{"command": fmt.Sprintf("cd site && exec python3 -m http.server %d --bind 127.0.0.1", servePort), "background": true, "summary": "Serve it"}},
		}}
	case !did["preview_port"]:
		return plan{Delay: 1500 * time.Millisecond, Calls: []call{{"preview_port", map[string]any{"port": servePort, "path": "/index.html", "summary": "Show it live"}}}}
	}
	return plan{Text: "Showing it live."}
}

// docTourStep: the "doc tour" script's next step after one of the document
// tools answered (D201).
func docTourStep(conv []turn, last turn) plan {
	switch last.Tool {
	case "doc_read":
		return plan{Calls: []call{{"doc_view", map[string]any{"path": "paper.pdf", "page": 1, "summary": "Look at page 1"}}}}
	case "doc_view":
		return plan{Calls: []call{{"sheet_write", map[string]any{"path": "sales.xlsx", "summary": "Write the sales sheet", "ops": []any{
			map[string]any{"op": "set", "sheet": "Sales", "cell": "A1", "values": []any{[]any{"Region", "Q1", "Q2", "Total"}, []any{"EU", 120, 130, "=B2+C2"}, []any{"US", 98, 100, "=B3+C3"}}},
			map[string]any{"op": "style", "range": "A1:D1", "bold": true, "fill": "#E8E9EE"},
			map[string]any{"op": "chart", "cell": "F2", "type": "col", "title": "By region", "categories": "A2:A3", "series": []any{map[string]any{"name": "Q1", "values": "B2:B3"}}},
		}}}}}
	case "sheet_write":
		return plan{Calls: []call{{"slides_write", map[string]any{"path": "deck.pptx", "title": "Q3", "summary": "Write the deck", "slides": []any{
			map[string]any{"layout": "title", "title": "Q3 review", "subtitle": "From the fake model"},
			map[string]any{"title": "Highlights", "bullets": []any{"EU **up**", []any{"driven by DE"}, "US flat"}, "notes": "Say thanks."},
			map[string]any{"title": "By region", "table": map[string]any{"header": []any{"Region", "Total"}, "rows": []any{[]any{"EU", "250"}, []any{"US", "198"}}}},
		}}}}}
	case "slides_write":
		return plan{Calls: []call{{"doc_write", map[string]any{"path": "report.docx", "summary": "Write the report",
			"markdown": "# Q3 report\n\nSales grew **12%**.\n\n- EU up\n- US flat\n\n| Region | Total |\n|---|---|\n| EU | 250 |\n"}}}}
	}
	first := ""
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Tool == "doc_read" {
			first, _, _ = strings.Cut(strings.TrimSpace(conv[i].Text), "\n")
			break
		}
	}
	saw := ""
	for _, t := range conv {
		if t.Role == "user" && strings.HasPrefix(t.Text, "(images you asked to see") {
			saw = " · saw the page"
		}
	}
	return plan{Text: "Docs done: " + first + saw}
}

// writeThreeScript is "sandbox write three": a write a step, three steps,
// then the answer.
func writeThreeScript(conv []turn) plan {
	n := 0
	for i := len(conv) - 1; i >= 0 && conv[i].Role != "user"; i-- {
		if conv[i].Role == "tool" && conv[i].Tool == "write" {
			n++
		}
	}
	if n >= 3 {
		// past the save watcher's debounce (300 ms): the last save reaches
		// the hold before the turn ends (one that reaches it after is
		// driven on its own — a second reload)
		return plan{Delay: 600 * time.Millisecond, Text: "Wrote three files."}
	}
	// a step 0.4 s apart: the hold's event (coalesced ~200 ms) shows the
	// files waiting while the turn runs
	return plan{Delay: 400 * time.Millisecond, Calls: []call{{"write", map[string]any{"path": fmt.Sprintf("three-%d.txt", n+1), "content": fmt.Sprintf("file %d\n", n+1),
		"summary": fmt.Sprintf("Write file %d", n+1)}}}}
}
