package boot

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/push"
)

// agentTools is the door's tools (D343): what every agent session's one
// MCP server from xbind offers (internal/agenttools; the term manager
// answers the sessions' calls with it). A tool of another part of xbind
// is registered here, at boot, before the first session.
func (st *State) agentTools() *agenttools.Registry {
	r := agenttools.New(st.Cfg.Version)
	r.MustRegister(agenttools.Docs(func() fs.FS { return st.docsFS })) // the docs served at /docs/ (stepAssets sets them)
	st.registerTileTools(r)                                            // tile_status, tile_build, tile_logs, tile_deploy, tile_deployment (tiletools.go)
	st.subagentTools(r)                                                // xbin Agent's sub-agents (D345, subagents.go)
	st.jobTools(r)                                                     // schedule_propose, schedule_list, schedule_remove (D346, agentjobs.go)
	st.notifyTool(r)                                                   // notify_user (D347, below)
	r.AddNote(st.rulesNote)                                            // where the rules are that this coding agent doesn't read by itself (below)
	r.AddNote(st.iconNote)                                             // a tile without an icon is told so (D369, below)
	return r
}

// rulesNote names the AGENTS.md a session starts without. The workspace's
// lies above the tile, which is a git repository of its own: Codex and
// OpenCode read their repository's alone and Gemini CLI reads GEMINI.md
// (agent.Provider.RootDocs), so none of them knew how a tile is built here.
// The tile's own is above nothing a session reads that starts in its $HOME
// (a partitioned tile's). It comes first of the notes: Claude Code keeps
// only the first 4096 characters of these instructions (2048 before 2.1.341
// or so).
func (st *State) rulesNote(s agenttools.Session) string {
	has := func(p string) bool {
		fi, err := os.Lstat(p)
		return err == nil && fi.Mode().IsRegular()
	}
	var said string
	if p, ok := agent.Lookup(s.Provider); ok && !p.RootDocs {
		if f := filepath.Join(st.WS, "AGENTS.md"); has(f) {
			said = "How a tile is built and changed in this workspace is written in " + f + ", which you were not given: read it before you build or change anything here."
		}
	}
	if s.AtHome && s.Tile != "" {
		if f := filepath.Join(st.WS, filepath.FromSlash(s.Tile), "AGENTS.md"); has(f) {
			if said != "" {
				said += " "
			}
			said += "What holds for this tile alone is in " + f + ", which you were not given, as you start in your $HOME: read it before you work on the tile."
		}
	}
	return said
}

// iconNote is the line a session's instructions carry when its tile has
// no usable icon of its own (D369): the building agent has one drawn by a
// sub-agent. Not for a sub-agent (it may be the one drawing it), a
// scheduled job's run (a fixed task) or a session on no tile. The server
// is read at each session's start: boot makes it after the terminal
// manager that holds the registry.
func (st *State) iconNote(s agenttools.Session) string {
	if s.Tile == "" || s.Parent != "" || s.Job != "" || st.Server == nil {
		return ""
	}
	return st.Server.IconNote(s.Tile)
}

// notifyTool adds the door's notify_user (internal/push door.go): the
// session's own POST /notify, served in-process as its terminal's principal
// (server.ServeAPIAs) — judged as that token's call, with the session's link
// and group. The push plane and the server are read at each call: boot
// makes them after the terminal manager that holds r.
func (st *State) notifyTool(r *agenttools.Registry) {
	r.MustRegister(push.DoorTool(func() *push.Service { return st.Push }, func() push.Serve {
		if st.Server == nil {
			return nil
		}
		return st.Server.ServeAPIAs
	}))
}
