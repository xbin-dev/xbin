//go:build linux && integration

package isolated

// harnesslive_test.go — the coding agents' managed versions against the
// real registries (D339), gated by XBIN_HARNESS_LIVE=1: on a base older
// than the registries' latest, a check finds an update for every harness,
// an update of claude installs both its packages in a sandbox with
// internet, its check passes with no network, and a new agent session's
// adapter reports the new version (its initialize's agentInfo); a
// terminal runs the new CLI. It contacts registry.npmjs.org (and the
// download hosts npm answers with), api.github.com and github.com, only
// through xbind's own code path. Not in a plain integration run.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

func TestHarnessLiveRegistries(t *testing.T) {
	if os.Getenv("XBIN_HARNESS_LIVE") != "1" {
		t.Skip("talks to the real npm registry and GitHub: set XBIN_HARNESS_LIVE=1")
	}
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	const tile = "apps/live"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title":"Live"}`, "index.html": "<!doctype html><title>live</title>"})
	d.WaitComponent(t, tile)

	type pkg struct{ Name, Version string }
	var v struct {
		Available bool
		Reason    string
		Busy      string
		Harnesses []struct {
			ID, State, Error string
			Update           bool
			Builtin          struct{ Packages []pkg }
			Active           struct {
				Source, Release string
				Packages        []pkg
			}
			Latest struct {
				Packages []pkg
				Error    string
			}
		}
	}
	start := time.Now()
	d.Must(t, "POST", "/api/xbin/agent/harnesses/check", nil, 200).Decode(t, &v)
	if !v.Available {
		t.Fatalf("unavailable: %s", v.Reason)
	}
	t.Logf("check took %s", time.Since(start).Round(time.Millisecond))
	var claude []pkg
	for _, h := range v.Harnesses {
		t.Logf("%s: built in %v, latest %v, update %v, latest error %q", h.ID, h.Builtin.Packages, h.Latest.Packages, h.Update, h.Latest.Error)
		if h.Latest.Error != "" || !h.Update {
			t.Errorf("%s: no update found (%q)", h.ID, h.Latest.Error)
		}
		if h.ID == "claude" {
			claude = h.Latest.Packages
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	start = time.Now()
	d.Must(t, "POST", "/api/xbin/agent/harnesses/claude/update", nil, 202)
	last := ""
	xbindtest.Eventually(t, 20*time.Minute, "claude's update to end", func() (bool, string) {
		d.Must(t, "GET", "/api/xbin/agent/harnesses", nil, 200).Decode(t, &v)
		for _, h := range v.Harnesses {
			if h.ID == "claude" && h.State != last {
				t.Logf("claude: %s after %s", h.State, time.Since(start).Round(time.Second))
				last = h.State
			}
		}
		return v.Busy == "", v.Busy
	})
	for _, h := range v.Harnesses {
		if h.ID != "claude" {
			continue
		}
		if h.Active.Source != "managed" || h.State == "failed" {
			t.Fatalf("claude's update: state %s, error %q, active %+v", h.State, h.Error, h.Active)
		}
		t.Logf("claude runs release %s: %v (took %s)", h.Active.Release, h.Active.Packages, time.Since(start).Round(time.Second))
	}
	acpVersion, cliVersion := claude[0].Version, claude[1].Version

	// a new agent session: its adapter is the new claude-agent-acp
	var info struct{ ID string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": "claude", "net": "none"}, 200).Decode(t, &info)
	f := d.FollowSession(t, info.ID)
	var agentInfo struct{ Name, Version string }
	xbindtest.Eventually(t, 3*time.Minute, "the session's adapter to say who it is", func() (bool, string) {
		for _, e := range f.Events() {
			var st struct {
				Status string
				Agent  *struct{ Name, Version string }
			}
			if e.Type == "status" && json.Unmarshal(e.Data, &st) == nil && st.Agent != nil {
				agentInfo = *st.Agent
				return true, ""
			}
		}
		return false, f.Tail(5)
	})
	t.Logf("the agent session's adapter: %s %s", agentInfo.Name, agentInfo.Version)
	if agentInfo.Version != acpVersion {
		t.Fatalf("the session's adapter is %s %s, not the release's %s", agentInfo.Name, agentInfo.Version, acpVersion)
	}
	d.Must(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil, 204)

	// a terminal runs the new CLI from the release
	out, code := d.RunInSession(t, tile, "command -v claude claude-agent-acp; claude --version")
	t.Logf("a terminal:\n%s", strings.TrimSpace(out))
	if code != 0 || !strings.Contains(out, "/opt/xbin/harness/claude/") || !strings.Contains(out, cliVersion+" (Claude Code)") {
		t.Fatalf("the terminal doesn't run the release's claude %s", cliVersion)
	}
}
