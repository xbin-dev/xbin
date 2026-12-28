package term

import (
	"path/filepath"
	"slices"
	"strings"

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
//
// A session on several tiles works in all of them, and starts in one: its
// agent is told the others first, by the same setting. That holds with
// isolation off too: its person named them.

// sandboxTmp is every sandbox's own /tmp (a tmpfs its init mounts).
const sandboxTmp = "/tmp"

// agentReach is what prov's CLI is started with in a session whose $HOME
// is homeDir and whose further tiles are the directories tiles
// (otherTileDirs): its environment's additions, its argv's, the session's
// additional directories and its _meta. Zero where isolation is off and the
// session is on one tile.
func (m *Manager) agentReach(prov agent.Provider, homeDir string, tiles ...string) sdkacp.ReachSetup {
	if !m.Isolate {
		if len(tiles) == 0 {
			return sdkacp.ReachSetup{}
		}
		return prov.ReachSetup(sdkacp.SandboxDirs{Tiles: tiles})
	}
	// Confined: nothing of the host's is in the sandbox but what it binds
	// read-only (sandboxShell), so the whole filesystem the agent sees is
	// the sandbox's own
	d := sdkacp.SandboxDirs{Tiles: tiles, Workspace: m.Root, Tmp: sandboxTmp, Home: homeDir, Confined: true}
	for _, b := range m.ExtraBinds {
		if !b.Mask && !b.Optional { // a directory named must be there: gemini fails its start on one that isn't
			d.Binds = append(d.Binds, b.Dst)
		}
	}
	return prov.ReachSetup(d)
}

// otherTileDirs are the directories of a session's tiles beside start, the
// directory its process starts in: nil for a session on one tile. The tile
// start lies in is left out, being the working directory; one that starts in
// its $HOME (a person's partition) has all of them named.
func (m *Manager) otherTileDirs(start string, tiles []string) []string {
	if len(tiles) < 2 {
		return nil
	}
	var out []string
	for _, t := range tiles {
		dir := filepath.Join(m.Root, filepath.FromSlash(t))
		if start != dir && !strings.HasPrefix(start, dir+string(filepath.Separator)) && !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}
