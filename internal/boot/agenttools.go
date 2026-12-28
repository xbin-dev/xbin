package boot

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/push"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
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
	r.AddNote(st.severalNote)                                          // a session on several tiles: what that means (severalnote.go)
	r.AddNote(st.rulesNote)                                            // where the rules are that this coding agent doesn't read by itself (below)
	r.AddNote(st.severalList)                                          // … and which they are
	r.AddLastNote(st.iconNote)                                         // a tile without an icon is told so (D369, below)
	return r
}

// rulesNote names the AGENTS.md a session's coding agent starts without
// (agent.Provider.Docs). The workspace's lies above the tile, which is a git
// repository of its own: Codex and OpenCode read their repository's alone and
// Gemini CLI neither, so none of them knew how a tile is built here. The
// tile's own is read by none that starts in its $HOME (a partitioned tile's
// session), and never by Gemini. What an agent may have been given in part
// (Codex keeps 32 KB, and reads the workspace's from a $HOME that lies in the
// root's repository) isn't called missing.
//
// It is the first of what these instructions say after what the server is:
// Claude Code keeps their first 4096 characters, 2048 before 2.1.341 or so.
func (st *State) rulesNote(s agenttools.Session) string {
	docs := docsOf(s)
	var said []string
	if f := filepath.Join(st.WS, "AGENTS.md"); docs != sdkacp.DocsUp && hasFile(f) {
		said = append(said, "How a tile is built and changed in this workspace is written in "+f+". You may have been given none of it, or only its beginning: read it before you build or change anything here.")
	}
	if s.Tile != "" && len(s.Tiles) < 2 && (s.AtHome || docs == "") { // (on several: severalList says it of each)
		if f := st.ownRules(s.Tile); f != "" {
			said = append(said, "What holds for this tile alone is in "+f+", which you were not given: read it before you work on the tile.")
		}
	}
	return strings.Join(said, " ")
}

// docsOf is which AGENTS.md s's coding agent reads by itself.
func docsOf(s agenttools.Session) string {
	if p, ok := agent.Lookup(s.Provider); ok {
		return p.Docs
	}
	return sdkacp.DocsUp // an agent the catalog doesn't know: nothing is said
}

// ownRules is tile's own AGENTS.md, or CLAUDE.md where that is all it has;
// "" for none. Named, not read: a link is fine.
func (st *State) ownRules(tile string) string {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if f := filepath.Join(st.WS, filepath.FromSlash(tile), name); hasFile(f) {
			return f
		}
	}
	return ""
}

func hasFile(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && (fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0)
}

// iconNote is the line a session's instructions carry when its tile has
// no usable icon of its own (D369): the building agent has one drawn by a
// sub-agent. Not for a sub-agent (it may be the one drawing it), a
// scheduled job's run (a fixed task), a session on several tiles (a change
// that has to fit in all of them, not an icon for each) or on no tile. The server
// is read at each session's start: boot makes it after the terminal
// manager that holds the registry.
func (st *State) iconNote(s agenttools.Session) string {
	if s.Tile == "" || len(s.Tiles) > 1 || s.Parent != "" || s.Job != "" || st.Server == nil {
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
