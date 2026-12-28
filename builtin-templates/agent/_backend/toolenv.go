// toolenv.go — where the file and command tools run (D342): one seam, two
// sides.
//
//   - A sandbox manager (*sbxConn, sandbox_client.go): AgTT, Projects and the
//     workspace agent, over HTTP, exactly as before. sandboxUse checks the
//     binding, the class, the manager and the firewall on every call.
//   - This machine (*localEnv, local_fs.go and local_exec.go): tile mode only
//     (tile_mode.go). The process runs inside a tile's sandbox as the
//     session's person, so the kernel's mount view is the boundary: files
//     are read and written directly, commands run as local processes, and
//     nothing is bound, asked or checked first.
//
// The tools (sandbox_fs.go, sandbox_jobs.go) are written once, against
// toolEnv: line numbering, paging, the edit's etag retry, the job table,
// yields and the output's head and tail are the same code on both sides.
// The methods keep the manager's shape — the id names the sandbox and is
// ignored locally, refusals are *sbxError — so *sbxConn satisfies the
// interface unchanged.
package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// toolEnv is what the file and command tools do where they run.
type toolEnv interface {
	// Stat describes path itself (a symlink is not followed: Target names
	// where it points).
	Stat(ctx context.Context, id, path string) (*sbxStat, error)
	// ReadFile reads path (following symlinks) from offset, length bytes
	// (0: to its end), refusing more than maxBytes (too-large); the etag is
	// the content's.
	ReadFile(ctx context.Context, id, path string, offset, length, maxBytes int64) ([]byte, string, error)
	// WriteFile replaces path atomically (a symlink at path is replaced).
	WriteFile(ctx context.Context, id, path string, body io.Reader, w sbxWrite) (*sbxStat, error)
	// ListDir lists a directory, at most limit entries (0: 1000).
	ListDir(ctx context.Context, id, path string, limit int) (*sbxListing, error)
	// Run runs a command and waits for it (a helper's: sed, rg, find).
	Run(ctx context.Context, id string, req sbxRunReq) (*sbxRunResult, error)
	// ExecStart starts a command in the background (a job's), in a process
	// group of its own; the same ClientID finds the same command.
	ExecStart(ctx context.Context, id string, req sbxExecReq) (*sbxExec, error)
	ExecList(ctx context.Context, id string) ([]*sbxExec, error)
	ExecGet(ctx context.Context, id, eid string) (*sbxExec, error)
	// ExecOutput reads a command's combined output from byte since,
	// waiting up to waitMs while there is nothing new and it runs.
	ExecOutput(ctx context.Context, id, eid string, since int64, maxBytes, waitMs int, base64 bool) (*sbxChunk, error)
	// ExecSignal signals the command's process group (group false: the
	// process alone); an ended one is left alone.
	ExecSignal(ctx context.Context, id, eid, signal string, group bool) error
}

var (
	_ toolEnv = (*sbxConn)(nil)
	_ toolEnv = (*localEnv)(nil)
)

// env is where use's tools run: Env when it says (this machine, in tile
// mode), else its manager.
func (u *sbxUse) env() toolEnv {
	if u.Env != nil {
		return u.Env
	}
	return u.Conn
}

// localRef is the "sandbox" a tile-mode job runs in (sandbox_jobs.ref).
const localRef = "local"

// localToolNames are the tools that work on this machine in tile mode: the
// rest of the sandbox toolset (moving files to session files, ports,
// browser_check, sandbox_create, coding agents) needs a manager.
var localToolNames = map[string]bool{
	"bash": true, "bash_output": true, "bash_kill": true, "jobs": true,
	"read": true, "write": true, "edit": true, "ls": true, "glob": true, "grep": true,
}

// localToolsOn: the run's tools work on this machine — tile mode, with the
// class's sandbox toolset (the tile's class names it; no binding is
// involved).
func localToolsOn(cfg Config) bool {
	return tileMode() && classOf(cfg).has(tsSandbox)
}

// localUse is sandboxUse in tile mode: this machine, for a local tool, with
// no binding, manager, class or egress to check — the sandbox the process
// runs in bounds it.
func localUse(ctx context.Context) (*sbxUse, error) {
	e, err := localEnvNow()
	if err != nil {
		return nil, err
	}
	if n := sbxCallOf(ctx).name; !localToolNames[n] {
		return nil, &sbxError{Refusal: "unsupported", Msg: fmt.Sprintf("%s needs a sandbox manager, and a tile's agent works without one", orStr(n, "this tool"))}
	}
	wd, home, _ := e.dirsFor(ctx)
	return &sbxUse{
		Env:     e,
		ID:      localRef,
		Binding: SandboxBinding{Ref: localRef, Name: "this tile", Cwd: wd},
		Box:     &sbxSandbox{ID: localRef, Name: "this tile", State: "running", Workdir: wd, Home: home},
		Hello:   &sbxHello{Protocol: 1},
		Cwd:     wd,
		Whole:   severalTiles() != nil,
	}, nil
}

// jobEnv is where job j runs, for a watcher (sandbox_wait.go): this machine
// in tile mode; else its manager, called as the person who bound its
// sandbox — nil when the conversation no longer has it bound.
func jobEnv(cfg Config, j *sbxJob) (toolEnv, string, error) {
	if tileMode() {
		e, err := localEnvNow()
		return e, localRef, err
	}
	b, ok := cfg.sandboxBinding(j.Ref)
	if !ok {
		return nil, "", nil // detached: the detach recorded it (stopDetachedJobs)
	}
	return sbxDialRef(j.Ref, sbxUserOf(binderWho(b.By)))
}

// --- words that depend on where the tools run -----------------------------------

// byMode is the sandbox's words, or a tile's in tile mode: the tools'
// descriptions and answers say what is true where they run.
func byMode(sandbox, tile string) string {
	if tileMode() {
		return tile
	}
	return sandbox
}

// inSandbox is " in the sandbox" — nothing in tile mode, where a path is
// simply a path.
func inSandbox() string { return byMode(" in the sandbox", "") }

// localToolsPrompt is the system prompt's section on the tools in tile mode
// (sandboxPrompt's there): where they work and the rules a model needs
// that their descriptions don't carry. "" when the class has no such tools.
// It names the working directory and ~, which don't change in a session, so
// the prompt's cached prefix stays valid.
func localToolsPrompt(cfg Config) string {
	if !localToolsOn(cfg) {
		return ""
	}
	wd, home := "the tile's directory", "your home"
	if e, err := localEnvNow(); err == nil {
		w, h := e.dirs()
		wd, home = w, orStr(h, home)
	}
	where := "You work in this tile's sandbox, as the person whose session this is: read, write, edit, ls, glob and grep work on its files, and bash runs commands here. " +
		fmt.Sprintf("The working directory is %s — the tile's files, the ones people see: relative paths resolve against it, ~ against %s. ", wd, home)
	if severalTiles() != nil {
		where = "You work in one sandbox for all your tiles, as the person whose session this is: read, write, edit, ls, glob and grep work on their files, the ones people see, and bash runs commands here. " +
			fmt.Sprintf("Use whole paths: a relative one resolves against %s, ~ against %s. glob and grep without a path look in every tile. Every command starts in the working directory: cd into the tile it is for. ", wd, home)
	}
	return "\n\n# Files and commands\n" + where +
		"Every bash command is a numbered job: stop one with bash_kill {job}, never pkill -f or killall (they match other jobs too); jobs lists them, and yield {until_job} sleeps until one ends. " +
		"A result over 2000 lines or 50 KB is cut, and the whole of it is kept in a file the result names: read that with an offset, or grep it."
}

// --- a command's output, live ----------------------------------------------------

// localOutputHook, when set (tile mode's ACP side), gets a command's output
// as bash, bash_output and bash_kill read it — ctx is the tool call's — for
// the person to watch it live: whole characters, at most localOutputLive
// bytes a call. Nothing calls it outside tile mode.
var localOutputHook func(ctx context.Context, chunk string)

const localOutputLive = 256 << 10

// liveOut is what a reading call has passed on live: what it sent, and the
// start of a character a chunk cut in two.
type liveOut struct {
	sent int
	pend []byte
}

// stream passes data on to localOutputHook.
func (l *liveOut) stream(ctx context.Context, data []byte) {
	if localOutputHook == nil || !tileMode() || l.sent >= localOutputLive || len(data) == 0 {
		return
	}
	b := append(l.pend, data...)
	cut := len(b)
	if i := lastRuneStart(b); i < len(b) && !utf8.FullRune(b[i:]) {
		cut = i
	}
	capped := false
	if room := localOutputLive - l.sent; cut > room {
		cut, capped = room, true
		for cut > 0 && !utf8.RuneStart(b[cut]) {
			cut--
		}
	}
	l.pend = append([]byte(nil), b[cut:]...)
	if capped { // the cap: nothing more goes live in this call
		l.sent, l.pend = localOutputLive, nil
	} else {
		l.sent += cut
	}
	if cut == 0 {
		return
	}
	localOutputHook(ctx, strings.ToValidUTF8(string(b[:cut]), "\uFFFD"))
}
