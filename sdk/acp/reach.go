package acp

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

// reach.go — what a coding agent in a sandbox may read and write outside
// its working directory without stopping to ask its person.
//
// A sandbox like xbind's (the session's directory read-write, the rest of
// the workspace read-only with its secrets masked, the SDK bound
// read-only, a /tmp and a $HOME of the session's own, and every other path
// in its own root layer) already bounds what the agent can touch there.
// The CLIs don't know that: each asks before it reads a directory outside
// the one it was started in — or refuses to — and a person clicks through
// every one of them. So a host that runs a CLI in such a sandbox tells it,
// in the CLI's own setting (Provider.ReachSetup): the directories it bounds
// and, where the whole filesystem the CLI sees is the sandbox's own
// (SandboxDirs.Confined), that every read is. It is no bypass: a mode that
// asks before edits and commands still does, and an ask that isn't about
// where a path is stays (opencode's before a .env file is read). A host
// that runs the CLI with no sandbox around it renders nothing: nothing
// bounds it there.
//
// Read from the pinned CLIs (docker/rootfs.Dockerfile):
//
//   - opencode 2.5.1 asks about no path outside its project: every agent
//     starts from {"*": "allow"}, its asks a .env read's (seen with a
//     scripted model: reads in /srv and /tmp went ahead unasked, a .env
//     read asked). A person's or a tile's opencode.json can ask again
//     ("external_directory": {"*": "ask"}), and 2.5.1 no longer reads
//     OPENCODE_PERMISSION; it takes ACP's additionalDirectories as the
//     session's own external_directory allows ("<dir>/*"), which outrank
//     those configs (seen: a tile's ask, then the same read with the
//     directory named, unasked). So it is given every directory. opencode
//     1.18.32 asked (external_directory "*": ask) before any tool read,
//     listed or wrote outside its project, a command's path arguments
//     included, allowing only its own tool-output and /tmp/opencode
//     directories, and read OPENCODE_PERMISSION — JSON merged over the
//     whole config's permission last — which allows external_directory
//     "<dir>/*" for each directory, or "*" in a confined sandbox (a write
//     the sandbox doesn't allow fails by itself; one it allows lands in the
//     session's own layers); that stays for a base image a tile still
//     pins. Its own rules stay in both: the .env asks are the read
//     permission's, and the plan agent's edit deny is its own.
//   - Claude Code (claude-agent-acp 0.117.1, which runs the 2.1.341 its
//     agent SDK bundles) asks before it reads a path outside its working
//     directories (in auto mode its classifier decides). The adapter takes
//     ACP's additionalDirectories as Claude Code's own (--add-dir): reads
//     there never ask; an edit there asks as the mode says (acceptEdits
//     takes it, default asks). In a confined sandbox its session also gets
//     the allow rule Read(//**) (_meta.claudeCode.options.allowedTools,
//     the CLI's --allowedTools), which Claude Code applies to its Read
//     tool, to Glob and Grep where it offers them (it offers neither in an
//     adapter's session: it searches through Bash) and to a read-only
//     command's paths (cat, ls, grep, rg, find, …) — and to no write. A
//     person's own deny and ask rules still win over it. (Seen with a
//     scripted model, as before with 2.1.280 and 0.81.1: /etc read asked,
//     and with Read(//**) went through, cat /etc/hostname too; a /tmp in
//     additionalDirectories read unasked, a write there asked in default
//     and went through in acceptEdits; the session offered no Glob or
//     Grep.)
//   - Codex 0.177.4 (codex-acp 2.15.0) reads the whole filesystem in each
//     of its modes; in workspace-write and agent it writes its directory
//     and /tmp, in read-only nothing; anywhere else is an escalation it
//     asks for (its mode table). The adapter merges additionalDirectories
//     into its sandbox's writable roots (sandbox_workspace_write
//     .writable_roots, read from 2.15.0) — so it is given what the session
//     may write beside its directory, its other tiles and $HOME, and never a
//     read-only bind it would try to write.
//   - Gemini CLI 0.60.0 refuses (does not ask) a read, listing or write
//     outside its workspace directories, and asks before it reads a
//     prompt's attachment outside them (xbind drops those in /tmp). Its
//     --include-directories adds workspace directories — which its
//     unqualified search walks and its first message lists — so it is given
//     the session's other tiles, the read-only binds and /tmp, never the
//     workspace root or $HOME, which can be large. One that doesn't exist fails its initialize (0.73.0
//     too: "Directory does not exist" to initialize and session/new; its
//     tools still answer "Path not in workspace" — read from its bundle,
//     not run: it takes no connector to script a turn with).
//
// Checked against those binaries offline (a scripted endpoint, no model):
// each read above that asked or was refused went through with its setting
// (opencode and Claude Code: /etc and /usr too, confined), opencode's .env
// ask and its plan agent's edit deny stayed, and Claude Code still asked
// before a write as its mode says (default: /tmp too; acceptEdits: /etc) —
// for 1.18.32, 2.1.280 and 0.60.0; for the binaries pinned now each
// bullet says what was run.

// SandboxDirs are the directories outside a session's working directory
// that its sandbox bounds, as the CLI sees them: absolute paths ("" for
// none), each one that exists where the CLI runs (gemini fails its start
// on one that doesn't).
type SandboxDirs struct {
	// Tiles are the directories a session on several tiles works in beside
	// its working directory, read-write as that one is (none: a session on
	// one tile). They come first in everything a CLI is told, so that one
	// that lists its directories to the model names them before the rest.
	Tiles     []string
	Workspace string   // the workspace root: read-only, but for the session's own directory and $HOME in it
	Binds     []string // the sandbox's other read-only binds (the SDK, …)
	Tmp       string   // the session's own /tmp
	Home      string   // the session's own $HOME
	// Confined: the whole filesystem the CLI sees outside its working
	// directory is the sandbox's own — read-only binds, masks, and a root
	// layer of the session's — so a read anywhere is bounded, a write the
	// sandbox doesn't allow fails by itself and one it allows stays in the
	// sandbox. xbind's sandboxes are; a host whose sandbox shows the CLI
	// anything of its own (a host directory bound read-write, say) leaves
	// it false.
	Confined bool
}

// ReachSetup is SandboxDirs as one CLI takes them.
type ReachSetup struct {
	Env  map[string]string // variables to add to the CLI's environment
	Args []string          // arguments to add after its argv
	// Dirs are ACP's additionalDirectories (Config.Dirs): sent on
	// session/new and session/load, to an agent that advertises them.
	Dirs []string
	// SessionMeta is the session's _meta in place of Provider.SessionMeta
	// (nil: the provider's, as it is): the provider's own with this setup's
	// additions merged in — a fresh map; the catalog's is never changed.
	SessionMeta map[string]any
}

// Reach is how a provider's CLI is told a sandboxed session's
// SandboxDirs (Provider.ReachSetup renders it). Shared: read-only.
type Reach struct {
	setup func(d SandboxDirs) ReachSetup
}

// ReachSetup renders d for p's CLI: zero for a provider without a Reach. A
// directory no CLI's setting can carry — a relative path, the filesystem
// root (that would be everything, not a directory the sandbox bounds) — is
// left out, and so is a path a CLI's setting would misread (a comma in
// gemini's list, a wildcard in opencode's pattern). For a session in a
// sandbox only.
func (p Provider) ReachSetup(d SandboxDirs) ReachSetup {
	if p.Reach == nil || p.Reach.setup == nil {
		return ReachSetup{}
	}
	s := p.Reach.setup(d.clean())
	if s.SessionMeta != nil {
		s.SessionMeta = mergeMeta(p.SessionMeta, s.SessionMeta)
	}
	return s
}

// mergeMeta is base with add merged in, base unchanged: a key both hold as
// objects merges, as lists concatenates (base's first), else add's wins.
func mergeMeta(base, add map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(add))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range add {
		bm, bok := out[k].(map[string]any)
		am, aok := v.(map[string]any)
		bl, blok := out[k].([]string)
		al, alok := v.([]string)
		switch {
		case bok && aok:
			out[k] = mergeMeta(bm, am)
		case blok && alok:
			out[k] = append(append([]string(nil), bl...), al...)
		default:
			out[k] = v
		}
	}
	return out
}

// clean is d with every path Clean'd, and those that aren't directories a
// CLI could take emptied.
func (d SandboxDirs) clean() SandboxDirs {
	ok := func(p string) string {
		if p == "" || !filepath.IsAbs(p) {
			return ""
		}
		if p = filepath.Clean(p); p == string(filepath.Separator) {
			return ""
		}
		return p
	}
	all := func(list []string) (out []string) {
		for _, p := range list {
			if p = ok(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return SandboxDirs{Tiles: all(d.Tiles), Workspace: ok(d.Workspace), Binds: all(d.Binds), Tmp: ok(d.Tmp), Home: ok(d.Home), Confined: d.Confined}
}

// dirs are the given paths that are set, each once, in order.
func dirs(paths ...string) []string {
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		dup := false
		for _, have := range out {
			dup = dup || have == p
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

// all is every directory of d: the other tiles, the workspace root, the
// binds, /tmp, $HOME.
func (d SandboxDirs) all() []string {
	return dirs(slices.Concat(d.Tiles, []string{d.Workspace}, d.Binds, []string{d.Tmp, d.Home})...)
}

// xbinReach: the other tiles, and nothing for a session on one. xbin Agent
// asks about no path (the sandbox is its boundary, D312); its prompt, its
// searches and what an "always allow edits" covers follow the tiles.
var xbinReach = &Reach{setup: func(d SandboxDirs) ReachSetup { return ReachSetup{Dirs: dirs(d.Tiles...)} }}

// claudeReach: every directory, as additional working directories; and,
// confined, every read, by an allow rule in the session's options.
var claudeReach = &Reach{setup: func(d SandboxDirs) ReachSetup {
	s := ReachSetup{Dirs: d.all()}
	if d.Confined {
		s.SessionMeta = map[string]any{"claudeCode": map[string]any{"options": map[string]any{"allowedTools": []string{"Read(//**)"}}}}
	}
	return s
}}

// codexReach: the other tiles and $HOME, as writable roots — the only ones
// its own policy doesn't already let it read and write as it should.
var codexReach = &Reach{setup: func(d SandboxDirs) ReachSetup {
	return ReachSetup{Dirs: dirs(slices.Concat(d.Tiles, []string{d.Home})...)}
}}

// geminiReach: the other tiles, the read-only binds and /tmp, as include
// directories.
var geminiReach = &Reach{setup: func(d SandboxDirs) ReachSetup {
	var list []string
	for _, p := range dirs(slices.Concat(d.Tiles, d.Binds, []string{d.Tmp})...) {
		if !strings.Contains(p, ",") { // its list is comma-separated
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return ReachSetup{}
	}
	return ReachSetup{Args: []string{"--include-directories", strings.Join(list, ",")}}
}}

// opencodeReach: every directory as ACP's additionalDirectories, which
// opencode 2.5.1 takes as the session's own external_directory allows
// ("<dir>/*", above a config file's asks); and, for opencode 1.x, which
// takes no additionalDirectories (the SDK sends them only to an agent that
// advertises them), OPENCODE_PERMISSION allowing external_directory under
// every directory ("<dir>/*": its * matches across slashes) — confined,
// anywhere ("*"; an object, so a tile's narrower rules after its own "*"
// key keep their place). Confined, 2.5.1 gets the directories too, not
// "/": its search tools would take the whole tree as theirs, a workspace
// on a network filesystem included.
var opencodeReach = &Reach{setup: func(d SandboxDirs) ReachSetup {
	allow := map[string]string{}
	var more []string
	for _, p := range d.all() {
		if !strings.ContainsAny(p, "*?") { // its patterns' wildcards
			more = append(more, p)
			if !d.Confined {
				allow[p+"/*"] = "allow"
			}
		}
	}
	if d.Confined {
		allow["*"] = "allow"
	}
	if len(allow) == 0 {
		return ReachSetup{}
	}
	b, _ := json.Marshal(map[string]any{"external_directory": allow})
	return ReachSetup{Env: map[string]string{"OPENCODE_PERMISSION": string(b)}, Dirs: more}
}}

// InSandbox is how a provider's modes differ in a confined sandbox
// (SandboxDirs.Confined), where a mode that lifts only the CLI's own
// sandbox and its asks lifts nothing the sandbox doesn't bound.
type InSandbox struct {
	// DefaultMode and AutoMode replace the provider's there: the mode a
	// session starts in when nobody picks one, and its work mode
	// (WorkMode).
	DefaultMode, AutoMode string
	// Ordinary are Explicit modes that are an ordinary choice there: not
	// a bypass of anything the sandbox doesn't bound (Safe, a default,
	// remembered like any other).
	Ordinary []string
}

// Confined is p as it is in a confined sandbox (SandboxDirs.Confined):
// p itself for a provider whose modes mean the same there. A host whose
// every session of p runs in such a sandbox uses it for p's mode table —
// the defaults it starts in, what is Safe, what a person picks by name.
// The catalog's own entry is not changed.
func (p Provider) Confined() Provider {
	s := p.InSandbox
	if s == nil {
		return p
	}
	modes := append([]Mode(nil), p.Modes...)
	for i := range modes {
		if slices.Contains(s.Ordinary, modes[i].ID) {
			modes[i].Explicit = false
		}
	}
	p.Modes = modes
	if s.DefaultMode != "" {
		p.DefaultMode = s.DefaultMode
	}
	if s.AutoMode != "" {
		p.AutoMode = s.AutoMode
	}
	return p
}
