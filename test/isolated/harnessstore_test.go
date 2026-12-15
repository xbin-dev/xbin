//go:build linux && integration

package isolated

// harnessstore_test.go — the coding agents' managed versions end to end
// (D339) on an `xbind --isolate` built with -tags harnessfixture: its
// store knows the fixture harness "fake", whose one package an install
// copies from a local directory (no registry, no network), and the
// daemon's scripted agent is that harness's adapter by its bare name
// (XBIN_AGENT_FAKE=fakeacp: nothing on the base's PATH holds it). Through
// the routes as the owner: install a release, an agent session runs the
// release's program, a non-admin's terminal and a tile sandbox find it
// first on PATH and can't write the store, a switch back to built in
// takes it off every new PATH; with auto-update on, a release whose check
// fails is not activated and raises the admins' alert; a person who isn't
// an admin is refused every route.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// hsView is GET /agent/harnesses as far as the test reads it.
type hsView struct {
	Available bool
	Reason    string
	Busy      string
	Harnesses []struct {
		ID, State, Error string
		Update           bool
		Active           struct {
			Source, Release string
			Packages        []struct{ Name, Version string }
		}
		Releases []struct {
			ID       string
			Previous bool
		}
	}
}

// hsFixture writes the fixture's release at version v: bin/fakeacp
// says "fakeacp <say>" to --version and otherwise runs the scripted agent
// beside it with a steps file of the release's own, which a prompt no
// script names plays — what only the release's program makes it do.
func hsFixture(t *testing.T, dir, v, say, fakeacp string) {
	t.Helper()
	for _, d := range []string{"release/bin", "release/libexec"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"version": v + "\n",
		"release/bin/fakeacp": "#!/bin/sh\nif [ \"$1\" = --version ]; then echo \"fakeacp " + say + "\"; exit 0; fi\n" +
			"d=$(dirname \"$0\")\nexec \"$d/../libexec/fakeacp\" \"$@\" \"--steps-file=$d/../steps\"\n",
		"release/steps": "echo FROM-THE-RELEASE-" + v + " at=$(command -v fakeacp)\n",
	}
	for p, body := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(fakeacp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release/libexec/fakeacp"), b, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestHarnessStoreLive(t *testing.T) {
	a := xbindtest.Require(t)
	if xbindtest.Remote() {
		t.Skip("needs a daemon built with -tags harnessfixture")
	}
	a = a.WithHarnessFixture(t)
	fakeacp := filepath.Join(t.TempDir(), "fakeacp")
	if err := prebuilt.Build(a.Repo, fakeacp, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	fixture := t.TempDir()
	hsFixture(t, fixture, "1.2.3", "1.2.3", fakeacp)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true,
		Env: []string{"XBIN_HARNESS_FIXTURE=" + fixture, "XBIN_AGENT_FAKE=fakeacp"}})
	const tile = "apps/h"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title":"H"}`, "index.html": "<!doctype html><title>h</title>"})
	d.WaitComponent(t, tile)
	d.AddUser(t, "pat", "pw-pat-7a1c29", "user", map[string]string{tile: "terminal"})
	pat := xbindtest.H("Authorization", "Bearer "+d.Login(t, "pat", "pw-pat-7a1c29"))

	view := func() hsView {
		t.Helper()
		var v hsView
		d.Must(t, "GET", "/api/xbin/agent/harnesses", nil, 200).Decode(t, &v)
		return v
	}
	fake := func(v hsView) (int, bool) {
		for i, h := range v.Harnesses {
			if h.ID == "fake" {
				return i, true
			}
		}
		return 0, false
	}
	settle := func() hsView {
		t.Helper()
		var v hsView
		xbindtest.Eventually(t, 4*time.Minute, "the install to end", func() (bool, string) {
			v = view() // (the first GET also checked: wait for that too)
			calm := v.Busy == ""
			for _, h := range v.Harnesses {
				calm = calm && h.State != "checking"
			}
			return calm, v.Busy
		})
		return v
	}
	v := view()
	i, ok := fake(v)
	if !v.Available || !ok || v.Harnesses[i].Active.Source != "builtin" {
		t.Fatalf("the store: %+v", v)
	}

	// a person who isn't an admin: every route refused
	for _, rt := range [][2]string{{"GET", "/api/xbin/agent/harnesses"}, {"POST", "/api/xbin/agent/harnesses/check"},
		{"POST", "/api/xbin/agent/harnesses/fake/update"}, {"POST", "/api/xbin/agent/harnesses/alert/dismiss"}} {
		if r := d.Call(t, rt[0], rt[1], nil, pat); r.Status != 403 {
			t.Errorf("%s %s as pat: %d %s", rt[0], rt[1], r.Status, r)
		}
	}
	if r := d.Call(t, "POST", "/api/xbin/agent/harnesses/fake/use", map[string]string{"release": "builtin"}, pat); r.Status != 403 {
		t.Errorf("use as pat: %d %s", r.Status, r)
	}

	// install the fixture's release
	d.Must(t, "POST", "/api/xbin/agent/harnesses/fake/update", nil, 202)
	v = settle()
	h := v.Harnesses[i]
	if h.Active.Source != "managed" || h.State != "idle" || h.Active.Packages[0].Version != "1.2.3" {
		t.Fatalf("after the update: %+v", h)
	}
	rel := h.Active.Release
	bin := "/opt/xbin/harness/fake/" + rel + "/bin"

	// an agent session's adapter is the release's program
	var info struct{ ID string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": "fake", "mode": "auto", "net": "none"}, 200).Decode(t, &info)
	f := d.FollowSession(t, info.ID)
	said := hsTurn(t, d, f, info.ID, "release check")
	if !strings.Contains(said, "FROM-THE-RELEASE-1.2.3 at="+bin+"/fakeacp") {
		t.Fatalf("the agent session's adapter isn't the release's: %q", said)
	}
	d.Must(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil, 204)

	// a non-admin's terminal (restricted): first on PATH, read-only — root in its sandbox included
	attacks := `command -v fakeacp; fakeacp --version; id -u; for c in "touch /opt/xbin/harness/x" "rm -rf /opt/xbin/harness/fake" ` +
		`"mount -o remount,rw /opt/xbin/harness" "umount -l /opt/xbin/harness"; do if sh -c "$c" 2>/dev/null; then echo "WR""OTE $c"; else echo "refu""sed $c"; fi; done`
	out, code := d.RunInSession(t, tile, attacks, pat)
	if code != 0 || !strings.Contains(out, bin+"/fakeacp") || !strings.Contains(out, "fakeacp 1.2.3") || strings.Contains(out, "WROTE") || strings.Count(out, "refused") != 4 {
		t.Fatalf("pat's terminal (%d):\n%s", code, out)
	}

	// a tile sandbox: each command's PATH has the release first, the store is read-only
	importManager(t, d)
	owner, _ := managers(t, d)
	owner.create(t, "hs", "namespace", "")
	res := owner.run(t, "hs", `echo "PATH=$PATH"; command -v fakeacp; fakeacp --version; touch /opt/xbin/harness/x 2>/dev/null && echo WROTE || echo refused`)
	sb := res.Stdout.Head + res.Stdout.Tail
	if !strings.Contains(sb, "PATH="+bin+":") || !strings.Contains(sb, bin+"/fakeacp") || !strings.Contains(sb, "fakeacp 1.2.3") || strings.Contains(sb, "WROTE") {
		t.Fatalf("in a tile sandbox:\n%s", sb)
	}

	// back to built in: off every new PATH (the base holds no fakeacp), the release kept as the previous
	d.Must(t, "POST", "/api/xbin/agent/harnesses/fake/use", map[string]string{"release": "builtin"}, 200)
	if v = view(); v.Harnesses[i].Active.Source != "builtin" || len(v.Harnesses[i].Releases) != 1 || !v.Harnesses[i].Releases[0].Previous {
		t.Fatalf("after use builtin: %+v", v.Harnesses[i])
	}
	if out, _ := d.RunInSession(t, tile, `command -v fakeacp || echo NONE-ON-PATH`, pat); !strings.Contains(out, "NONE-ON-PATH") {
		t.Fatalf("after use builtin, pat's terminal:\n%s", out)
	}
	res = owner.run(t, "hs", `command -v fakeacp || echo NONE-ON-PATH`)
	if !strings.Contains(res.Stdout.Head+res.Stdout.Tail, "NONE-ON-PATH") {
		t.Fatalf("after use builtin, the tile sandbox: %+v", res.Stdout)
	}
	d.Must(t, "POST", "/api/xbin/agent/harnesses/fake/use", map[string]string{"release": rel}, 200)

	// auto-update on, a newer version whose check fails: not activated, the admins' alert
	hsFixture(t, fixture, "1.2.4", "1.2.3", fakeacp) // its program still says 1.2.3
	d.Must(t, "PUT", "/api/xbin/workspace-settings", map[string]any{"harnessAutoUpdate": true}, 200)
	d.Must(t, "POST", "/api/xbin/agent/harnesses/check", nil, 200)
	xbindtest.Eventually(t, 4*time.Minute, "the auto-update to fail", func() (bool, string) {
		v = view()
		h := v.Harnesses[i]
		return v.Busy == "" && h.State == "failed", h.State + " " + h.Error
	})
	if h := v.Harnesses[i]; h.Active.Release != rel || !strings.Contains(h.Error, `fakeacp --version said "fakeacp 1.2.3", not 1.2.4`) {
		t.Fatalf("a failed auto-update: %+v", h)
	}
	var alerts struct {
		Alerts []struct{ Kind, Message, Dismiss string }
	}
	d.Must(t, "GET", "/api/xbin/alerts", nil, 200).Decode(t, &alerts)
	found := false
	for _, al := range alerts.Alerts {
		if al.Kind == "harness-update" && al.Dismiss == "/agent/harnesses/alert/dismiss" && strings.Contains(al.Message, "Fake agent (tests)") {
			found = true
		}
	}
	if !found {
		b, _ := json.Marshal(alerts)
		t.Fatalf("no harness-update alert: %s", b)
	}
	if r := d.Call(t, "GET", "/api/xbin/alerts", nil, pat); strings.Contains(r.String(), "harness-update") {
		t.Fatalf("a person who isn't an admin got the alert: %s", r)
	}
	d.Must(t, "POST", "/api/xbin/agent/harnesses/alert/dismiss", nil, 200)
	d.Must(t, "GET", "/api/xbin/alerts", nil, 200).Decode(t, &alerts)
	for _, al := range alerts.Alerts {
		if al.Kind == "harness-update" {
			t.Fatal("the alert outlived its dismissal")
		}
	}
	// a new session still runs the release that passed
	if out, _ := d.RunInSession(t, tile, `fakeacp --version`, pat); !strings.Contains(out, "fakeacp 1.2.3") {
		t.Fatalf("after the failure:\n%s", out)
	}
}

// hsTurn prompts agent session id once it is idle and returns what its
// turn said.
func hsTurn(t *testing.T, d *xbindtest.Daemon, f *xbindtest.SessionFollow, id, prompt string) string {
	t.Helper()
	xbindtest.Eventually(t, 2*time.Minute, "the agent session to be idle", func() (bool, string) {
		for _, e := range f.Events() {
			if e.Type == "status" && strings.Contains(string(e.Data), `"status":"idle"`) {
				return true, ""
			}
		}
		return false, f.Tail(5)
	})
	from := len(f.Events())
	d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": prompt}, 200)
	var said strings.Builder
	xbindtest.Eventually(t, 2*time.Minute, "the turn to end", func() (bool, string) {
		said.Reset()
		evs := f.Events()
		for _, e := range evs[min(from, len(evs)):] {
			var data struct{ Role, Text string }
			_ = json.Unmarshal(e.Data, &data)
			if e.Type == "message.delta" && data.Role != "user" {
				said.WriteString(data.Text)
			}
			if e.Type == "turn.end" {
				return true, ""
			}
		}
		return false, said.String()
	})
	return said.String()
}

// TestHarnessStorePinnedSandbox: a tile sandbox pinned to an older image
// keeps the release across an xbin upgrade whose image carries the
// release's version (D339, amended): the release isn't retired while that
// image is kept, the pinned sandbox still runs it, a sandbox made on the
// new image runs that image's own, and the view describes the new image
// (built in). Once nothing pins the old image the next boot releases it,
// and the release retires.
func TestHarnessStorePinnedSandbox(t *testing.T) {
	a := xbindtest.Require(t)
	if xbindtest.Remote() {
		t.Skip("needs a daemon built with -tags harnessfixture")
	}
	a = a.WithHarnessFixture(t)
	fakeacp := filepath.Join(t.TempDir(), "fakeacp")
	if err := prebuilt.Build(a.Repo, fakeacp, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	fixture := t.TempDir()
	hsFixture(t, fixture, "1.2.3", "1.2.3", fakeacp)
	root := xbindtest.TempRoot(t)
	rootfs := filepath.Join(root, "rootfs")
	a.CopyRootfs(t, rootfs, "hs-a") // an image from before the manifest: it carries nothing
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Rootfs: rootfs,
		Env: []string{"XBIN_HARNESS_FIXTURE=" + fixture, "XBIN_AGENT_FAKE=fakeacp"}})
	importManager(t, d)
	owner, _ := managers(t, d)
	fake := func() hsHarness {
		t.Helper()
		var v struct{ Harnesses []hsHarness }
		d.Must(t, "GET", "/api/xbin/agent/harnesses", nil, 200).Decode(t, &v)
		for _, h := range v.Harnesses {
			if h.ID == "fake" {
				return h
			}
		}
		t.Fatal("no fake harness")
		return hsHarness{}
	}
	runIn := func(name, cmd string) string {
		t.Helper()
		res := owner.run(t, name, cmd)
		return res.Stdout.Head + res.Stdout.Tail
	}

	owner.create(t, "pin", "namespace", "")
	d.Must(t, "POST", "/api/xbin/agent/harnesses/fake/update", nil, 202)
	xbindtest.Eventually(t, 4*time.Minute, "the install", func() (bool, string) { h := fake(); return h.Active.Source == "managed", h.State + " " + h.Error })
	rel := fake().Active.Release
	bin := "/opt/xbin/harness/fake/" + rel + "/bin"
	if out := runIn("pin", "command -v fakeacp || echo NONE-ON-PATH"); !strings.Contains(out, bin+"/fakeacp") {
		t.Fatalf("the sandbox on the old image before the upgrade:\n%s", out)
	}
	owner.must(t, "POST", "/sandboxes/pin/stop", nil, 200, nil)

	// the upgrade: the old image is preserved beside the new one, which
	// says it carries fakeacp 1.2.3 (hard links of it, stamped anew)
	d.Stop(t)
	old := rootfs + "-hs-a"
	if err := os.Rename(rootfs, old); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-al", old, rootfs).CombinedOutput(); err != nil {
		t.Fatalf("the new image: %v %s", err, out)
	}
	for p, body := range map[string]string{"etc/xbin-base-version": "hs-b\n", "etc/xbin-harness-versions": "fakeacp 1.2.3\n"} {
		_ = os.Remove(filepath.Join(rootfs, p)) // (a hard link: never written through)
		if err := os.WriteFile(filepath.Join(rootfs, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d.Restart(t)
	waitManager(t, d)
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("the old image a sandbox pins was released: %v", err)
	}
	h := fake()
	if h.Active.Source != "builtin" || h.Active.Packages[0].Version != "1.2.3" || h.OlderImages != 0 || h.UpdateScope != "" || h.Update ||
		len(h.Releases) != 1 || !h.Releases[0].Active {
		t.Fatalf("after the upgrade (kept for the old image, built in for the new): %+v", h)
	}
	// the pinned sandbox, started again, is still on the old image and runs the release
	var in sandboxInfo
	owner.must(t, "POST", "/sandboxes/pin/start", nil, 200, &in)
	if in.Base.Version != "hs-a" {
		t.Fatalf("the pinned sandbox's base: %+v", in.Base)
	}
	if out := runIn("pin", "command -v fakeacp || echo NONE-ON-PATH; fakeacp --version"); !strings.Contains(out, bin+"/fakeacp") || !strings.Contains(out, "fakeacp 1.2.3") {
		t.Fatalf("the pinned sandbox lost the release:\n%s", out)
	}
	// one made on the new image runs that image's own (which holds no fakeacp: the release isn't on its PATH)
	if fresh := owner.create(t, "fresh", "namespace", ""); fresh.Base.Version != "hs-b" {
		t.Fatalf("a new sandbox's base: %+v", fresh.Base)
	}
	if out := runIn("fresh", "command -v fakeacp || echo NONE-ON-PATH; ls /opt/xbin/harness/fake"); !strings.Contains(out, "NONE-ON-PATH") || !strings.Contains(out, rel) {
		t.Fatalf("the sandbox on the new image:\n%s", out)
	}

	// nothing pins the old image any more: the next boot releases it, and the release retires
	owner.must(t, "DELETE", "/sandboxes/pin", nil, 204, nil)
	d.Restart(t)
	waitManager(t, d)
	xbindtest.Eventually(t, time.Minute, "the old image released, the release retired", func() (bool, string) {
		_, err := os.Stat(filepath.Join(old, "etc", "xbin-base-version")) // (a base without its stamp is no base: layers.Kept)
		h := fake()
		return os.IsNotExist(err) && len(h.Releases) == 1 && h.Releases[0].Previous && !h.Releases[0].Active, fmt.Sprint(err, h)
	})
	if _, err := os.Stat(old); err == nil {
		out, _ := exec.Command("sh", "-c", "du -sh "+old+"; find "+old+" -mindepth 1 -maxdepth 2 | head -5").CombinedOutput()
		t.Logf("what the boot's GC left of the old image (os.RemoveAll in layers.GC):\n%s", out)
	}
}

// hsHarness is one harness of GET /agent/harnesses as these tests read it.
type hsHarness struct {
	ID, State, Error string
	Update           bool
	UpdateScope      string
	OlderImages      int
	Active           struct {
		Source, Release string
		Packages        []struct{ Name, Version string }
	}
	Releases []struct {
		ID               string
		Active, Previous bool
	}
}
