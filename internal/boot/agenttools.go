package boot

import (
	"io/fs"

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
	return r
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
