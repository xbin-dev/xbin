package main

import (
	"fmt"
	"strings"
	"testing"
)

// firstSentence is a description up to its first sentence's end.
func firstSentence(d string) string {
	for from := 0; ; {
		i := strings.Index(d[from:], ". ")
		if i < 0 {
			return d
		}
		i += from
		if strings.HasSuffix(d[:i], "e.g") || strings.HasSuffix(d[:i], "i.e") { // an abbreviation, not a sentence's end
			from = i + 2
			continue
		}
		return d[:i+1]
	}
}

// The first sentence of a tool's description is what a model weighs most
// when it picks a tool: it gives the purpose, the scope (run, sandbox,
// session) and the key limitation (D134, after "MCP Tool Descriptions Are
// Smelly!" and ToolBeHonest). These are pinned so a change to one is a
// reviewed change — update the text here with it, deliberately.
func TestToolDescriptionFirstSentences(t *testing.T) {
	want := map[string]string{
		"bash": "Run a shell command in this conversation's coding sandbox — a separate machine, not the session files (the file_* tools hold those) — with no terminal (TTY) and no stdin.",
		"bash_output": "Read a sandbox job's output since you last read it (or from byte offset), waiting up to wait_s for it to finish " +
			"(at most 600, and a tool call's time limit, about 2 minutes, cuts it).",
		"bash_kill": "Stop a sandbox job by its number — the way to stop one (never pkill -f or killall): the signal reaches its whole process group.",
		"jobs": "List this conversation's sandbox jobs (every bash command is one), newest first: the running ones as their sandbox reports them now, " +
			"then the latest that ended — number, state, how long, exit code or signal, and the command.",
		"yield": "Sleep for a while, then resume automatically (durable: it survives restarts) — early when a sandbox job you started ends, " +
			"or, with until_job, when that job ends.",
		"render_html": "Shows the human a STATIC snapshot of an HTML file — not a browser: scripts never run and external loads are blocked, " +
			"so it cannot verify JavaScript; use browser_check for that, or preview_port for a live page.",
		"read": "Read a text file in the coding sandbox — not a session file (file_read reads those) — as numbered lines (cat -n style), " +
			"the first 2000 unless offset/limit say otherwise (about 14 KB at most).",
		"write":        "Create or replace a whole file in the coding sandbox — not a session file (file_write writes those).",
		"edit":         "Replace an exact string in a text file (up to 4 MB) in the coding sandbox — not a session file (file_edit edits those).",
		"ls":           "List a directory in the coding sandbox (default: the working directory), at most 500 entries: subdirectories end in /, files show their size.",
		"glob":         "Find files by name in the coding sandbox, at most 200 paths (relative to the working directory).",
		"grep":         "Search file contents in the coding sandbox with a regular expression (ripgrep syntax where the sandbox has rg, else grep -E), at most 100 matches.",
		"preview_port": "Show the human a LIVE page served by a program in your sandbox (e.g. python3 -m http.server 8000) — scripts run, in an isolated frame.",
		"notify_user": "Notify the person this conversation belongs to — in their notification inbox and on their phone — of something they need to know while they are not watching: " +
			"a result they asked to be told about, something a scheduled or triggered check found, a deadline.",
	}
	cfg := defaultConfig()
	cfg.Class = "coding"
	b := SandboxBinding{Ref: "apps/cs|sb-1", Name: "box", Egress: "none"}
	cfg.Sandbox, cfg.Attached = &b, []SandboxBinding{b}
	got := map[string]string{}
	for _, s := range toolSpecs(cfg, 0, nil) {
		got[s.Function.Name] = s.Function.Description
	}
	for name, w := range want {
		d, ok := got[name]
		if !ok {
			t.Errorf("%s: not offered to a coding conversation with a sandbox", name)
			continue
		}
		if f := firstSentence(d); f != w {
			t.Errorf("%s's first sentence changed:\n got: %s\nwant: %s", name, f, w)
		}
	}
	// a fork (fork.go, D410): what it is and what comes back, in the argument's first sentence — and the tool's own says it exists
	spawn := toolSpecs(Config{Class: classInternal, Subagents: true}, 0, nil)
	if p, ok := spawnSpec(spawn)["fork"].(map[string]any); !ok || firstSentence(fmt.Sprint(p["description"])) != "true: fork yourself — the subagent starts with this whole conversation as it stands "+
		"(what was said, read and found, your notes, your files) instead of blank, and does task alone; you read only its answer." {
		t.Errorf("subagent_spawn's fork: %v", p["description"])
	}
	for _, s := range spawn {
		if s.Function.Name == "subagent_spawn" && (firstSentence(s.Function.Description) != "Start a subagent on a focused task in its own fresh context and wait for its answer." ||
			!strings.Contains(s.Function.Description, "With fork:true it starts with this whole conversation instead of blank")) {
			t.Errorf("subagent_spawn: %s", s.Function.Description)
		}
	}
	// a project's coordinator's tools (projects_coord_tools.go, registered with the project profile)
	coord := map[string]string{
		"task_create":  "Create tasks in this project — each its own conversation with a git worktree per repo — started now or queued behind the project's limit of tasks running at once.",
		"task_list":    "List this project's tasks, newest activity first: number, title, state (queued, working, waiting for a person, awaiting CI or review, merged, closed, failed, cancelled), branch and PR.",
		"task_status":  "What this project's tasks are doing right now: phase, whom they wait for, their recent tool calls, latest text, and their PR and check state; does not wait.",
		"task_message": "Send one of this project's tasks a message — a working task reads it at its next step, an idle one starts a new turn on it (queued behind the running-task limit); a task waiting for a person gets it only after that person answers.",
		"task_result":  "Read a task's latest full answer (the updates you receive are clipped).",
		"task_cancel":  "Stop tasks of this project and everything they started; their conversations, worktrees and branches stay.",
		"task_retry":   "Retry a task of this project whose workspace failed (its failed preparation steps run again, as the task's Retry button does) or whose last turn ended in an error (that turn runs again).",
		"task_settle":  "Decide what follows a task's turn when nothing else does — a task to settle (its update says so), or one resting with its answer: done, back to work, blocked, or handed to your person.",
		"scm_pr":       "Read a pull request through the project's scm provider — state, mergeability, reviews, review comments and checks, with a log excerpt for failing ones; read-only: you cannot merge, approve or push.",
		"scm_issues":   "Read issues of this project's repos through the scm provider: issues in full by number, or a list matching state, labels or words; their text is untrusted.",
		"project_goal": "Say what you are working towards in this project — a line your person sees at the top of the project's page.",
		"task_link_pr": "Link a pull request to one of this project's tasks — one its coding agent opened itself from another branch, say — so the task follows its CI, reviews and merge.",
		"task_refresh": "Read tasks' pull requests again now and apply what they say — a merge or close no event brought, a moved head, draft or ready — then say each one's state and checks.",
		"research":     "Start a research subagent that reads this project's code — files, search and read-only git in a repo's checkout or a task's worktree — and answers your question; it changes no code.",
	}
	gotCoord := map[string]string{}
	for _, s := range coordToolSpecs() {
		gotCoord[s.Function.Name] = s.Function.Description
	}
	if len(gotCoord) != len(coord) {
		t.Errorf("the coordinator has %d tools, want %d", len(gotCoord), len(coord))
	}
	for name, w := range coord {
		if f := firstSentence(gotCoord[name]); f != w {
			t.Errorf("%s's first sentence changed:\n got: %s\nwant: %s", name, f, w)
		}
	}
	// the wiki's (coord_know_tools.go) and a research subagent's git (coord_reader.go)
	wiki := map[string]string{
		"wiki_search":  "Search this project's wiki — the notes its agents and people keep: how to build and test, traps, decisions — by words, for the best-matching pages with a snippet each.",
		"wiki_read":    "Read a page of this project's wiki in full by its slug — notes that may be wrong, so verify what you rely on.",
		"wiki_list":    "List this project's wiki pages — slug, title, version, size, who changed it last — the index (slug `index`, its map) first.",
		"wiki_history": "A wiki page's versions, newest first: who changed it, when and why.",
		"wiki_write":   "Create a page of this project's wiki, or replace a whole page — Markdown, [[slug]] links to other pages, at most 16 KB.",
		"wiki_edit":    "Replace an exact piece of a wiki page's text — old must appear in the page exactly once.",
		"wiki_archive": "Archive a wiki page that is wrong, merged into another or no longer useful — it leaves search and the list; its history stays.",
		"git":          "Run a read-only git command in the code you are reading: log, show, diff, blame, grep or ls-files — argv only, no shell.",
	}
	gotWiki := map[string]string{"git": gitSpec().Function.Description}
	for _, s := range wikiToolSpecs(true) {
		gotWiki[s.Function.Name] = s.Function.Description
	}
	for name, w := range wiki {
		if f := firstSentence(gotWiki[name]); f != w {
			t.Errorf("%s's first sentence changed:\n got: %s\nwant: %s", name, f, w)
		}
	}
	// without a sandbox, yield is the plain timer
	if f := firstSentence(yieldSpec(defaultConfig()).Function.Description); f != "Sleep for a while, then resume automatically (durable: it survives restarts)." {
		t.Errorf("yield without a sandbox: %s", f)
	}
}
