package agent

import (
	"os"
	"strings"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// XbinStandInEnv names the variable whose value is the command xbin Agent's
// sessions run instead of its program (tests and the UI harness, never a
// release): the program, then its arguments, space-separated — the
// scripted ACP agent (hack/fakeacp). The provider stream's xbinagent reads
// the same variable for its stand-in (D342).
const XbinStandInEnv = "XBIN_AGENT_PROGRAM"

// withXbinStandIn offers xbin Agent as the scripted agent, under its id,
// where the catalog has no xbin entry and the stand-in is set: the
// scheduled jobs' tests (D346) on an xbind whose catalog predates D342's
// entry. With the entry there it changes nothing — the catalog's own entry
// runs the stand-in.
func withXbinStandIn(out []Provider) []Provider {
	cmd := strings.TrimSpace(os.Getenv(XbinStandInEnv))
	if cmd == "" {
		return out
	}
	for _, p := range out {
		if p.ID == "xbin" {
			return out
		}
	}
	p := acp.Fake(strings.Fields(cmd))
	p.ID, p.Name = "xbin", "xbin Agent"
	p.Login = "xbin Agent runs on the workspace's language models: it needs no sign-in"
	p.LoginCmd, p.LoginFiles = "", nil
	return append(out, p)
}
