package term

import (
	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// agentreach.go — what a coding agent in a tile's sandbox reads and writes
// outside its working directory without stopping to ask its person (sdk/acp
// reach.go). The sandbox bounds it: the workspace is read-only there but
// for the session's own directory and $HOME, its secrets masked, the SDK
// and the other ExtraBinds read-only, /tmp the sandbox's own, and every
// other path is the session's root layer (the tile's base, its changes in
// the tile's own layer). So the harness is told so in its own setting —
// never switched to a bypass mode, and only in a sandbox: with isolation
// off the agent runs on the host as xbind, and nothing is loosened there.

// sandboxTmp is every sandbox's own /tmp (a tmpfs its init mounts).
const sandboxTmp = "/tmp"

// agentReach is what prov's CLI is started with in a session whose $HOME
// is homeDir: its environment's additions, its argv's, the session's
// additional directories and its _meta. Zero where isolation is off.
func (m *Manager) agentReach(prov agent.Provider, homeDir string) sdkacp.ReachSetup {
	if !m.Isolate {
		return sdkacp.ReachSetup{}
	}
	// Confined: nothing of the host's is in the sandbox but what it binds
	// read-only (sandboxShell), so the whole filesystem the agent sees is
	// the sandbox's own
	d := sdkacp.SandboxDirs{Workspace: m.Root, Tmp: sandboxTmp, Home: homeDir, Confined: true}
	for _, b := range m.ExtraBinds {
		if !b.Mask && !b.Optional { // a directory named must be there: gemini fails its start on one that isn't
			d.Binds = append(d.Binds, b.Dst)
		}
	}
	return prov.ReachSetup(d)
}
