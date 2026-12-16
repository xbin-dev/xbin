package boot

import (
	"io/fs"

	"github.com/xbin-dev/xbin/internal/agentjobs"
	"github.com/xbin-dev/xbin/internal/agenttools"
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
	agentjobs.Register(r, st.jobs.Load)                                // scheduled jobs: an agent proposes one (D346; built with the server)
	return r
}
