// tile_mode.go — tile mode (D342): the same backend started as a TILE'S
// CODING AGENT, "xbin Agent" in the launchers. xbind starts it as an agent
// session's process inside the tile's sandbox, like the other coding agents
// (XBIN_AGENT_MODE=tile, from xbind's own provider catalog), and the process
// is then a third product with the same engine:
//
//   - it serves no HTTP and holds no partition: it is an ACP agent on its
//     own stdin and stdout, for one person, and ends with its session;
//   - its conversations live in a sqlite file of its own, per session, in
//     the person's home;
//   - its file and command tools work in the sandbox it runs in, directly —
//     there is no sandbox manager between them;
//   - its model is the workspace's LLM connector, reached with the session's
//     own key.
//
// Outside tile mode nothing here is reachable.
package main

import (
	"log"
	"sync/atomic"
)

// tileModeValue is XBIN_AGENT_MODE's value for a tile's coding agent
// (detectWsMode reads it).
const tileModeValue = "tile"

var tileModeOn atomic.Bool

// tileMode: this process is a tile's coding agent.
func tileMode() bool { return tileModeOn.Load() }

// tileMain runs the process as a tile's coding agent and returns its exit
// code.
func tileMain() int {
	log.Printf("xbin agent: tile mode is not built into this binary yet")
	return 3
}
