package boot

// xbinagent.go — xbin Agent's program for tile agent sessions (D342,
// internal/xbinagent): the workspace agent's own build (the sealed row
// sealed.WorkspaceAgent), which a tile's agent session starts in tile mode.
// A release has it beside xbind (bin/sealed/wsagent-<id>); a development
// xbind compiles it once, through the runner as it compiles the sealed
// backend itself (confined under isolation, D78); a test's stand-in
// (XBIN_AGENT_PROGRAM) replaces both. Wired with the coding agents'
// versions (stepHarnesses), before any session starts.

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/sealed"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// xbinProgram is xbin Agent's program as this xbind has it.
func (st *State) xbinProgram() *xbinagent.Program {
	if f := strings.Fields(os.Getenv(xbinagent.StandInEnv)); len(f) > 0 {
		return xbinagent.New(xbinagent.Options{StandIn: f})
	}
	path := util.SealedPrefix + sealed.WorkspaceAgent
	c, ok := st.Sealed.Component(path)
	if !ok {
		return xbinagent.New(xbinagent.Options{Missing: "this xbind ships no workspace agent, whose build it is"})
	}
	release, missing := st.Sealed.ReleaseBuild(path)
	o := xbinagent.Options{Release: release, Missing: missing}
	if release != "" {
		o.Verify = func() error { return st.Sealed.Verify(path) } // the install's manifest, before its first session and after a change
	} else if missing == "" { // a development xbind: built once, from the tree this binary embeds
		o.Dev, o.DevDir = true, filepath.Join(xbinagent.DevRoot(st.WS), c.ID())
		reg, run := st.Reg, st.Run
		o.Compile = func(_ context.Context, out string) error {
			rc, ok := reg.Component(path)
			if !ok {
				return os.ErrNotExist
			}
			return run.CompileSealed(rc, out)
		}
	}
	return xbinagent.New(o)
}
