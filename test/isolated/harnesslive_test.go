//go:build linux && integration

package isolated

// harnesslive_test.go — the coding agents' managed versions against the
// real registries (D339), gated by XBIN_HARNESS_LIVE=1: on a base older
// than the registries' latest, a check finds an update for every harness,
// and each one — claude and codex (two npm packages each), gemini, opencode
// (GitHub's tarball and digest) — installs in a sandbox with internet,
// passes its check with no network and is switched to; a new agent
// session's adapter says what it is (claude's must be the new version) and
// a terminal runs the new CLI from the release. It logs each install's
// time and size on disk. It contacts registry.npmjs.org (and the
// download hosts npm answers with), api.github.com and github.com, only
// through xbind's own code path. Not in a plain integration run.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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
	for _, h := range v.Harnesses {
		t.Logf("%s: built in %v, latest %v, update %v, latest error %q", h.ID, h.Builtin.Packages, h.Latest.Packages, h.Update, h.Latest.Error)
		if h.Latest.Error != "" || !h.Update {
			t.Errorf("%s: no update found (%q)", h.ID, h.Latest.Error)
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	// every harness: install, check, activate; then a session's adapter
	// and a terminal run the new programs from the release
	latest := map[string][]pkg{}
	for _, h := range v.Harnesses {
		latest[h.ID] = h.Latest.Packages
	}
	cli := map[string]string{"claude": "claude", "codex": "codex", "gemini": "gemini", "opencode": "opencode"}
	for _, id := range []string{"claude", "codex", "gemini", "opencode"} {
		start = time.Now()
		d.Must(t, "POST", "/api/xbin/agent/harnesses/"+id+"/update", nil, 202)
		last := ""
		xbindtest.Eventually(t, 20*time.Minute, id+"'s update to end", func() (bool, string) {
			d.Must(t, "GET", "/api/xbin/agent/harnesses", nil, 200).Decode(t, &v)
			for _, h := range v.Harnesses {
				if h.ID == id && h.State != last {
					t.Logf("%s: %s after %s", id, h.State, time.Since(start).Round(time.Second))
					last = h.State
				}
			}
			return v.Busy == "", v.Busy
		})
		took := time.Since(start).Round(100 * time.Millisecond)
		rel := ""
		for _, h := range v.Harnesses {
			if h.ID != id {
				continue
			}
			if h.Active.Source != "managed" || h.State == "failed" {
				t.Fatalf("%s's update: state %s, error %q, active %+v", id, h.State, h.Error, h.Active)
			}
			rel = h.Active.Release
		}
		size := "?"
		if out, err := exec.Command("du", "-sh", filepath.Join(d.Workspace(), ".xbin", "harness", "store", id, rel)).Output(); err == nil {
			size = strings.Fields(string(out))[0]
		}
		want := latest[id]
		t.Logf("%s runs release %s: %v (install, check and switch: %s; on disk: %s)", id, rel, want, took, size)

		// a new agent session: what its adapter says it is
		var info struct{ ID string }
		d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": id, "net": "none"}, 200).Decode(t, &info)
		f := d.FollowSession(t, info.ID)
		var agentInfo struct{ Name, Version string }
		said := ""
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) && agentInfo.Version == "" && said == "" {
			for _, e := range f.Events() {
				var st struct {
					Status, Detail string
					Agent          *struct{ Name, Version string }
				}
				if e.Type == "status" && json.Unmarshal(e.Data, &st) == nil {
					if st.Agent != nil {
						agentInfo = *st.Agent
					}
					if st.Status == "error" || st.Status == "exited" {
						said = st.Status + ": " + st.Detail
					}
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Logf("%s: the agent session's adapter: %s %s %s", id, agentInfo.Name, agentInfo.Version, said)
		if id == "claude" && agentInfo.Version != want[0].Version {
			t.Fatalf("the session's adapter is %s %s, not the release's %s", agentInfo.Name, agentInfo.Version, want[0].Version)
		}
		d.Call(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil)

		// a terminal runs the new CLI from the release
		cliVer := want[len(want)-1].Version
		out, code := d.RunInSession(t, tile, "command -v "+cli[id]+"; "+cli[id]+" --version")
		t.Logf("%s: a terminal:\n%s", id, strings.TrimSpace(out))
		if code != 0 || !strings.Contains(out, "/opt/xbin/harness/"+id+"/"+rel+"/bin/"+cli[id]) || !strings.Contains(out, cliVer) {
			t.Fatalf("the terminal doesn't run the release's %s %s", cli[id], cliVer)
		}
	}
}
