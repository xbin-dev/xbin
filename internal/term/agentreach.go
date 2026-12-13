package term

import (
	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// agentreach.go — what a coding agent in a tile's sandbox reads and writes
// outside its working directory without stopping to ask its person (sdk/acp
// reach.go). The sandbox bounds it: the workspace is read-only there but
// for the session's own directory and $HOME, its secrets masked, the SDK
// and the other ExtraBinds read-only, /tmp the sandbox's own. So the
// harness is told about those directories in its own setting — never
// switched to a bypass mode, and only in a sandbox: with isolation off the
// agent runs on the host as xbind, and nothing is loosened there.

// sandboxTmp is every sandbox's own /tmp (a tmpfs its init mounts).
const sandboxTmp = "/tmp"

// agentReach is what prov's CLI is started with in a session whose $HOME
// is homeDir: its environment's additions, its argv's and the session's
// additional directories. Zero where isolation is off.
func (m *Manager) agentReach(prov agent.Provider, homeDir string) sdkacp.ReachSetup {
	if !m.Isolate {
		return sdkacp.ReachSetup{}
	}
	d := sdkacp.SandboxDirs{Workspace: m.Root, Tmp: sandboxTmp, Home: homeDir}
	for _, b := range m.ExtraBinds {
		if !b.Mask && !b.Optional { // a directory named must be there: gemini fails its start on one that isn't
			d.Binds = append(d.Binds, b.Dst)
		}
	}
	return prov.ReachSetup(d)
}
