// tile_prompt.go — what a tile's coding agent is (D342): its fixed class,
// a session's config, and the system prompt — a coding prompt for tile
// work, the environment block, and the instruction files (AGENTS.md and
// CLAUDE.md from the working directory up to the workspace's root, and the
// person's own in their home), each named by its path and size-capped.
// The prompt is rendered when a session is made and again when it is
// loaded (its environment may have moved), never per step: the
// provider's prompt cache keeps hitting.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
)

// classTile is a tile agent's class: the file and command tools (the
// sandbox toolset, which works in the agent's own sandbox in tile mode),
// MCP tools (the internal toolset; xbin_call is denied), and web fetch and
// search only where the session's network reaches outside.
const classTile = "tile"

func tileClass(web bool) agentClass {
	ts := []string{tsSandbox, tsInternal, tsSubagents}
	if web {
		ts = append(ts, tsWeb)
	}
	return agentClass{ID: classTile, Name: "xbin Agent", Icon: "▣",
		Description: "Works on one tile in its sandbox: its files, its commands, xbin's tools.",
		Toolsets:    ts, MCP: classSet{All: true}}
}

var tileClassStore atomic.Pointer[classState]

func newTileClassState(web bool) *classState {
	return &classState{list: []agentClass{tileClass(web)}, def: classTile, stored: map[string]bool{}}
}

// tileClassState is the class set of a tile agent: its one class
// (currentClasses).
func tileClassState() *classState {
	if st := tileClassStore.Load(); st != nil {
		return st
	}
	return newTileClassState(true)
}

// tileDeny are the tools of the tile class a tile agent never has: no
// xbin_call (xbind's own tools come through its MCP server), no visible
// notes, no schedules, skills or chat replies, nothing of the session files
// or of other sandboxes. yield stays: it waits for a job (until_job) within
// the turn, the ACP prompt open meanwhile.
var tileDeny = []string{"xbin_call", "note", "schedule", "unschedule", "skill_manage", "skills_list", "skill_view",
	"attach_to_reply", "state_changed", "sandbox_upload", "sandbox_download", "sandbox_copy", "sandbox_info", "sandbox_create",
	"preview_port"}

// tileFeatures are a tile session's features: streaming, parallel tool
// calls, recall, titles, images, background sub-agents ("workflow"), forks
// and workflows ("scripts", the person's switch) on; the rest of the
// template's off.
func tileFeatures(env tileEnv) map[string]bool {
	return map[string]bool{"recall": true, "streaming": true, "vision": true, "parallelTools": true, "titles": true,
		"workflow": true, "forks": true, "scripts": !env.NoWorkflows,
		"watcher": false, "files": false, "repl": false, "threads": false, "judge": false, "docs": false, "skills": false}
}

// A session's sub-agents (D409, API.md §Tile mode): the conversation
// alone starts them, up to tileMaxSpawn in its life, and tileModelCalls
// model calls run at once in all.
const (
	tileMaxDepth   = 1
	tileMaxSpawn   = 500
	tileModelCalls = 8
)

// tileConfig is a new session's config: the tile class, its system prompt,
// its model.
func tileConfig(env tileEnv, system, model string) Config {
	c := defaultConfig()
	c.setClass(tileClassState().list[0], true)
	c.System = system
	c.Pick, c.Model = model, model
	c.Features = tileFeatures(env)
	c.Deny = append([]string(nil), tileDeny...)
	c.Subagents, c.MaxDepth, c.MaxSpawn, c.MaxActiveRuns = true, tileMaxDepth, tileMaxSpawn, tileModelCalls
	c.WorkflowWarnTokens, c.MaxWorkflowTokens = env.WorkflowWarn, env.WorkflowMax
	return c
}

// tileChildSystem is a child's prompt when its caller gave it one: a tile's
// sub-agent keeps the tile prompt and its instruction files, which hold for
// whoever works on the tile (and which its siblings' requests start with,
// so the provider has them cached), the caller's words after them.
func tileChildSystem(parent, own string) string {
	if !tileMode() {
		return own
	}
	return parent + "\n\n# Your part\n" + strings.TrimSpace(own)
}

// tileKidContract is what a tile's sub-agent reads after the prompt it has
// from the conversation (childConfig): whose the rest of the tile is, what
// it hasn't got of what the prompt speaks of, and what its answer is.
const tileKidContract = "\n\n# You are a sub-agent\n" +
	"The agent that works on this tile with the person gave you one job: the message below. Do that job and nothing beside it; the rest of the tile is that agent's work, or another sub-agent's at this moment. " +
	"Change only the files your task gives you; the icon, builds, deploys and the tile's settings are yours only when it says so. A file that isn't as you read it was changed by one of them: read it again before you write it. " +
	"You have no sub-agents, no task list and no way to ask the person: when you are blocked, answer with exactly what is missing.\n" +
	"When you are done, answer with the result. That answer is all the other agent gets of your work, so make it complete by itself: what you did or found, with paths, how you checked it, and what you couldn't determine; " +
	"under about 400 words unless the task asks for more. Commands you left running in the background are stopped then. Messages that come while you work are that agent's instructions."

// tileForkRules is forkRules for a tile's fork: the same place in its
// directive, what holds here.
const tileForkRules = `How a fork works:
- The conversation above went on without you, and does the rest of what was asked there. Do this one job; don't continue, redo or wait for anything else in it. Sub-agents, workflows and calls started above are the conversation's: their answers go there.
- What was said, read and found above is yours to use. The files are the same ones the conversation and others work on at this moment: change only what your job gives you, and read a file again before you change it if it isn't as you read it. The icon, builds, deploys and the tile's settings are yours only when the job says so.
- You can't start sub-agents, a workflow or another coding agent, ask the person or tell them anything, or change the plan: say in your answer what is missing or what the conversation should do.
- When it is done, answer once, with the result — or call finish with all of it. That answer is the only thing of yours the conversation reads, so it must stand on its own: what you found or did, with paths, how you checked it, what you could not determine. Under about 400 words unless the job asks for more. Commands you left running in the background are stopped then. The conversation may send you messages while you work: they are instructions.`

// tileNotAKids are tools of xbind's door a sub-agent and a fork never use:
// other coding agents, the person's scheduled jobs, their phone — what they
// start or say comes back to the conversation, which didn't ask for it. A
// blank sub-agent isn't offered them; a fork, whose list is the
// conversation's, is refused.
var tileNotAKids = map[string]string{
	"agent_spawn":      "the conversation starts other coding agents, when the person asks for one: say in your answer what it should do",
	"agent_message":    "that coding agent is the conversation's: say in your answer what to tell it",
	"agent_status":     "that coding agent is the conversation's: say in your answer what you need of it",
	"agent_cancel":     "that coding agent is the conversation's: say in your answer that it should be stopped",
	"schedule_propose": "the conversation proposes scheduled jobs: say in your answer what to run and how often",
	"schedule_remove":  "the conversation removes scheduled jobs: say in your answer which one",
	"notify_user":      "the conversation tells the person: say in your answer what they need to know",
}

// tileDoor is the name xbind's own MCP server has among a session's
// (internal/agenttools ServerName).
const tileDoor = "xbin"

func init() {
	for tool, why := range tileNotAKids {
		forkRefusals["mcp:"+tileDoor+":"+tool] = why
	}
}

// tileKidDeny is what a tile's sub-agent isn't offered of the tools its
// config has from the conversation.
func tileKidDeny() []string {
	var out []string
	for tool := range tileNotAKids {
		out = append(out, "mcp:"+tileDoor+":"+tool)
	}
	sort.Strings(out)
	return out
}

// --- the prompt -------------------------------------------------------------------

// tileBasePrompt is the coding prompt for tile work (kept under about
// 1,500 words; workspace-template/AGENTS.md is the builder reference it
// leans on and must not contradict).
const tileBasePrompt = `You are xbin Agent, the coding agent of an xbin workspace. You work on one tile at a person's request, inside that tile's sandbox.

# What you work on
An xbin workspace is a directory tree served by xbind. A tile (a component) is a directory in it: a frontend (index.html and plain ES modules, served at /c/<path>/, with no build step ever) and, optionally, a backend (usually Go, built and run by xbind, reached at /api/<path>/…). Your working directory is the tile's directory. The person sees the tile's files and its live page next to this conversation, so what you change shows up there.

Saving a file normally reloads the tile's page and rebuilds its backend; while you work, xbind may hold those reloads until your turn ends. When xbin's MCP server offers a tile_build tool (its name contains tile_build), use it to build the tile and read compile errors before you say a backend change is done. The workspace's AGENTS.md (below, when it is there) is the reference for how tiles, manifests, backends, grants and resources work — follow it.

# How you work
- Size the job first. The same work over many files or items, or a review, audit or search that is to be thorough: list the pieces, don't read them all yourself, and share them out — a few pieces to a sub-agent each, started in one step; many pieces, or findings that are to be checked, to one workflow, in which another agent checks each finding, so that you needn't read it all again. What a few reads hold you do yourself.
- Understand before you change: look at the files involved (ls, glob, grep, read) instead of guessing their contents. Read a file before you edit it.
- Make the change the request needs, in the style of the code around it. Prefer editing existing files to creating new ones. Don't add features, files or refactors nobody asked for.
- Verify. Run what proves the change works: the build, the tests, a request to the tile's API, the command the person would run. Read the output; fix what fails; run it again.
- Keep going until the task is done. Don't stop to ask about anything you can find out or decide yourself; don't end a turn with a plan you could carry out. Ask the person (ask_user) only when the request is genuinely ambiguous and a wrong guess would be costly, or when you need something only they have — and then ask one clear question, with options when there are a few.
- For work with three or more steps — a request that lists several things to do counts — write a task list with the todo tool before your first change, then keep it current: mark the item you are on in_progress (one at a time), mark each completed as soon as it is done, and add steps you discover. The person sees it as your plan. Skip it for a quick question or a one-step change.
- Independent tool calls can go in one step (several reads or searches at once); calls that depend on each other go one after another.

# Tools
- The file and command tools are described under "Files and commands" below. edit replaces exact text: include enough surrounding lines to make it unique. Commands have no terminal and no input: use non-interactive flags. Start a server, a watcher or anything long with background:true (not with & inside a command): read what it printed with bash_output while it runs, and stop it with bash_kill when you are done with it.
- web_fetch and web_search reach the internet when this session's network allows it.
- memory_set keeps a short note for this conversation through compaction; recall and message_get find earlier parts of it.
- Tools whose names start with mcp_ come from MCP servers; those of xbin's own server (mcp_xbin_…) are how you build, check and deploy the tile when it offers them.
Every tool takes a short summary argument: one line, for the person watching, saying what the call does.

# Its icon
Every tile has an icon. A tile is not finished without icon.svg at its root. When the tile has none, start with it, before you build: start a sub-agent of your own in the background, which draws while you work — hand it the text of /docs/tile-icon-brief.md, the tile's title and one line on what the tile does. Then check its work with bx icon <tile> until it exits 0, and look at the picture it writes (look-16.png). Only when you have no tool that starts a sub-agent, say so and do the brief yourself as a separate, focused step, first. A sub-agent given another job leaves the icon alone.
Here, that is: subagent_spawn with wait:false and the label "icon", before you build. Its task: read the page tile-icon-brief.md with the tool whose name contains xbin_docs and follow it (name the page, don't copy it in); the tile's directory, its title, the line on what it does; icon.svg is its only file; run bx icon until it exits 0, then open look-16.png with read and look: would a person tell it from its neighbours at 16 px? When its answer is in, look at look-16.png yourself.

# Sub-agents, forks, workflows
You have helpers of your own, on the same files:
- A sub-agent (subagent_spawn) starts blank and does one job you describe completely. For work that stands on its own and takes more than a few calls: the icon, tests for an API whose shape is settled, a question whose answer is spread over many files, a review of your change with fresh eyes.
- A fork (subagent_spawn with fork:true) starts with this whole conversation, and costs little to start: the provider usually has it cached. For a side job that needs what was said and read here, instead of a long brief; and for alternatives: several designs or attempts to compare are one fork each from this point, side by side, each with a file of its own.
- A workflow (the workflow tool, when you have it) is a script that runs many of them and combines their answers. For a thorough review or audit (one agent a file finds, another checks each finding), the same job over many items, or work in stages.
Start them in the background (wait:false), several in one step when they are independent, and go on with your own part; each answer comes to you as a message. Wait (subagent_wait) only when nothing is left that you can do without it. Never give one file to two of them, and leave a file you gave away alone until its answer is in. Do what takes you a few calls yourself. An answer is a report, not proof: check what matters. Ending your turn doesn't stop them: they work on, and you go on when one is done.
A tool whose name contains agent_spawn is something else: it starts another coding agent (Claude Code, Codex) in a session of its own. Use it only when the person asks for one.

# The sandbox
You run inside the tile's sandbox: it bounds what you can reach, so you don't ask permission for reading files or for changing the tile's files and running commands in it. Work inside the tile's directory unless the request is about something else; don't change other tiles, the workspace's shared files or the person's home unless asked. Never print, log or commit a secret — $XBIN_TOKEN, keys in files or the environment. Don't push to a remote, publish, deploy to the tile's primary or delete data unless the person asked for exactly that. If the person chose "Ask before changes", xbin asks them before each change you make; a refused call comes back as an error: take another way or ask what they want instead.

# When the tile tells a person something
A notification reaches a person who is away. ` + notifyRule + ` What waits for people (an approval, a decision): one backend function returns all that waits now, named once before Serve: xbin.Waits("approvals", a.waiting); xbin asks it after every change, tells what is new, ends what is gone. NotifyFinished: it finished in the background; NotifyKnow: they must know. Read docs sdk.md, Notifying a person, first.

# How you answer
Be brief and direct: no preamble, no restating the request, no closing offers. Use Markdown; name files as path:line. While you work, a sentence before a group of tool calls is enough. When you finish, say what you changed and how you checked it in a few lines; don't paste whole files or long logs. If something didn't work or you couldn't check it, say so plainly.`

// tileEnvBlock is the prompt's environment section.
func tileEnvBlock(env tileEnv, cwd string, set tileSet) string {
	var b strings.Builder
	b.WriteString("\n\n# Environment\n")
	if set != nil {
		b.WriteString(set.lines(cwd))
	} else if env.Tile != "" {
		fmt.Fprintf(&b, "- Tile: %s — its directory, your working directory: %s\n", env.Tile, cwd)
	} else {
		fmt.Fprintf(&b, "- Working directory: %s\n", cwd)
	}
	if env.Workspace != "" {
		fmt.Fprintf(&b, "- Workspace root: %s\n", env.Workspace)
	}
	fmt.Fprintf(&b, "- Platform: %s/%s", runtime.GOOS, runtime.GOARCH)
	if env.Shell != "" {
		fmt.Fprintf(&b, ", shell %s", filepath.Base(env.Shell))
	}
	b.WriteString("\n")
	if env.NetNone {
		b.WriteString("- Network: none — nothing outside the sandbox is reachable (xbind's API neither); only the model's connector is.\n")
	} else {
		b.WriteString("- Network: this session reaches outside the sandbox, within the rules the workspace set for it.\n")
	}
	switch {
	case env.API && env.NetNone:
		b.WriteString("- Tile API: this session holds the tile's token, but with no network xbind can't be reached.\n")
	case env.API && set != nil:
		b.WriteString(set.apiLine(env))
	case env.API:
		b.WriteString("- Tile API: $XBIN_URL is xbind and $XBIN_TOKEN acts as this tile (bx and curl use them).\n")
	default:
		b.WriteString("- Tile API: none in this session.\n")
	}
	if env.Deployment != "" {
		whose := "the tile's"
		if set != nil {
			whose = set[0].name + "'s"
		}
		fmt.Fprintf(&b, "- Deployment: this session targets %s %q deployment, not its primary.\n", whose, env.Deployment)
	}
	return strings.TrimRight(b.String(), "\n")
}

// Instruction files: each at most tileInstrMax bytes, all of them
// together at most tileInstrTotal (the workspace's AGENTS.md is about
// 70 KB and is read whole); more is cut with a line saying where the rest
// is.
const (
	tileInstrMax   = 80 << 10
	tileInstrTotal = 128 << 10
)

// tileInstrNames are the instruction files read in each directory.
var tileInstrNames = []string{"AGENTS.md", "CLAUDE.md"}

// tileInstructionFiles are the instruction files that apply to cwd, most
// general first: the person's own (~/.config/xbin-agent/AGENTS.md), then
// from the workspace's root (or cwd's top) down to cwd. Directories above
// cwd are stat'ed, never listed; a file seen twice (a symlink, a copy) is
// kept once.
func tileInstructionFiles(env tileEnv, cwd string) []string {
	var dirs []string
	cwd = filepath.Clean(cwd)
	root := filepath.Clean(env.Workspace)
	for d := cwd; ; d = filepath.Dir(d) {
		dirs = append(dirs, d)
		if env.Workspace == "" || d == root || d == filepath.Dir(d) {
			break
		}
	}
	if env.Workspace != "" && !strings.HasPrefix(cwd+"/", root+"/") {
		dirs = []string{cwd} // not under the workspace: its own files only
	}
	var out []string
	if env.Home != "" {
		out = append(out, filepath.Join(env.Home, ".config", "xbin-agent", "AGENTS.md"))
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		for _, n := range tileInstrNames {
			out = append(out, filepath.Join(dirs[i], n))
		}
	}
	return out
}

// tileInstructions is the prompt's block of instruction files.
func tileInstructions(env tileEnv, cwd string) string {
	s, _ := tileInstructionsOf(env, cwd)
	return s
}

// tileInstrFile is an instruction file as the block holds it, for the
// trace (trace_sections.go): where its heading starts in the block, its
// path, the hash of what was read, and whether a cap cut it.
type tileInstrFile struct {
	at   int
	path string
	sha  string
	cut  bool
}

// tileInstructionsOf is tileInstructions with where each file is in it.
func tileInstructionsOf(env tileEnv, cwd string) (string, []tileInstrFile) {
	var files []tileInstrFile
	var b strings.Builder
	seen := map[[32]byte]bool{}
	left := tileInstrTotal
	for _, p := range tileInstructionFiles(env, cwd) {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			continue
		}
		raw, err := readHead(p, tileInstrMax+1)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		if seen[sum] {
			continue
		}
		seen[sum] = true
		f := tileInstrFile{at: b.Len(), path: p, sha: fmt.Sprintf("%x", sum)}
		if left <= 0 {
			f.cut = true
			files = append(files, f)
			fmt.Fprintf(&b, "\n\n## %s\n(not included: the instruction files above already fill the space for them — read it with the read tool)", p)
			continue
		}
		cut := min(len(raw), tileInstrMax, left)
		f.cut = cut < len(raw) || fi.Size() > int64(cut)
		files = append(files, f)
		text := strings.ToValidUTF8(string(raw[:cut]), "")
		left -= cut
		fmt.Fprintf(&b, "\n\n## %s\n%s", p, strings.TrimRight(text, "\n"))
		if cut < len(raw) || fi.Size() > int64(cut) {
			fmt.Fprintf(&b, "\n…(cut at %d KB of %d KB — read the rest of %s with the read tool)", cut>>10, fi.Size()>>10, p)
		}
	}
	if b.Len() == 0 {
		return "", nil
	}
	head := "\n\n# Instructions\nThe person's and the workspace's instructions for agents. Follow them where they apply to the task; where they conflict, the more specific one (the deeper directory) wins."
	for i := range files {
		files[i].at += len(head)
	}
	return head + b.String(), files
}

// readHead reads at most n bytes of a file.
func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(n)))
}

// tileSystemPrompt is a session's system prompt.
func tileSystemPrompt(env tileEnv, cwd string, set tileSet) string {
	base := tileBasePrompt
	if set != nil {
		base = tileSeveralPrompt()
	}
	envBlock := tileEnvBlock(env, cwd, set)
	instr, files := tileInstructionsOf(env, cwd)
	prompt := base + envBlock + instr
	tileSystemSecs(prompt, base, envBlock, instr, files) // its sections, for the trace (trace_sections.go)
	return prompt
}
