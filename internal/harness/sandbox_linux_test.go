//go:build linux && integration

// Run with: go test -tags=integration -run '^TestSandboxed' ./internal/harness/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs); skips otherwise. No network: the release comes from a
// local directory (the fixture harness), through the same confined
// install run as a registry's.
package harness

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The test binary doubles as the sandbox's re-exec init.
func init() {
	if len(os.Args) > 2 && os.Args[1] == sandbox.InitArg {
		sandbox.RunInit(os.Args[2])
	}
}

func sandboxRootfs(t *testing.T) string {
	t.Helper()
	fs := os.Getenv("XBIN_TEST_ROOTFS")
	if fs == "" {
		fs, _ = filepath.Abs("../../.rootfs")
	}
	for _, tool := range []string{"bin/sh", "usr/bin/cp", "usr/bin/du", "usr/bin/find"} {
		if _, err := os.Stat(filepath.Join(fs, tool)); err != nil || !sandbox.Available() {
			t.Skip("no rootfs with sh, cp, du and find, or no user namespaces")
		}
	}
	return fs
}

var built struct {
	once        sync.Once
	bx, fakeacp string
	err         error
}

// buildBins builds bx and the scripted ACP agent, static, once.
func buildBins(t *testing.T) (bx, fakeacp string) {
	t.Helper()
	built.once.Do(func() {
		dir, err := os.MkdirTemp("", "harness-bins-*")
		if err != nil {
			built.err = err
			return
		}
		repo, _ := filepath.Abs("../..")
		built.bx, built.fakeacp = filepath.Join(dir, "bx"), filepath.Join(dir, "fakeacp")
		for _, b := range [][2]string{{built.bx, "./cmd/bx"}, {built.fakeacp, "./hack/fakeacp"}} {
			c := exec.Command("go", "build", "-o", b[0], b[1])
			c.Dir, c.Env = repo, append(os.Environ(), "CGO_ENABLED=0")
			if out, err := c.CombinedOutput(); err != nil {
				built.err = &buildErr{b[1], string(out)}
				return
			}
		}
	})
	if built.err != nil {
		t.Fatal(built.err)
	}
	return built.bx, built.fakeacp
}

type buildErr struct{ what, out string }

func (e *buildErr) Error() string { return "build " + e.what + ": " + e.out }

// fixtureRelease writes the fixture's release: bin/fakeacp — a node
// script, as an npm package's programs are (`#!/usr/bin/env node`: node
// must be on the PATH the probe gives it) — says version v for --version
// and otherwise runs the real scripted agent beside it.
func fixtureRelease(t *testing.T, dir, v, fakeacp string) {
	t.Helper()
	for _, d := range []string{"release/bin", "release/libexec"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wrapper := "#!/usr/bin/env node\nconst path = require('path'), cp = require('child_process');\n" +
		"if (process.argv[2] === '--version') { console.log('fakeacp " + v + "'); process.exit(0); }\n" +
		"const r = cp.spawnSync(path.join(__dirname, '..', 'libexec', 'fakeacp'), process.argv.slice(2), {stdio: 'inherit'});\n" +
		"process.exit(r.status === null ? 1 : r.status);\n"
	if err := os.WriteFile(filepath.Join(dir, "release/bin/fakeacp"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(fakeacp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release/libexec/fakeacp"), b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// covers D339 — a release made and checked in real sandboxes: the install
// run mounts the staging directory where sandboxes will see the release,
// the check runs the release's program and the real bx probe with no
// network, the release is then active, read-only in every launch and first
// on PATH; a release whose check fails is removed and never active.
func TestSandboxedInstallAndCheck(t *testing.T) {
	rootfs := sandboxRootfs(t)
	bx, fakeacp := buildBins(t)
	confine.Configure(rootfs)
	t.Cleanup(func() { confine.Configure("") })
	fixture, store := t.TempDir(), filepath.Join(t.TempDir(), "harness")
	fixtureRelease(t, fixture, "1.2.3", fakeacp)
	if err := os.WriteFile(filepath.Join(fixture, "version"), []byte("1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(Config{Dir: store, Rootfs: rootfs, Bx: bx, Isolated: true, cat: []Harness{fixtureAt(fixture)},
		Provider: func(id string) (agent.Provider, bool) {
			return agent.Provider{ID: "fake", Name: "Fake agent", Argv: []string{"fakeacp", "--steer"}}, id == "fake"
		}})
	t.Cleanup(s.Close)
	if !s.Available() {
		t.Fatal(s.View().Reason)
	}
	if cg := cgroup.New(); cg.Enabled() { // in a delegated scope (make integration's DELEGATE): the installs' real cap
		s.SetCgroup(cg)
		t.Log("installs run in a capped cgroup leaf")
	}
	wait := func() HarnessView {
		t.Helper()
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) {
			v := s.View()
			if v.Busy == "" {
				return harnessOf(v, "fake") // (after xbin Agent's row: part of xbin)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the install never ended")
		return HarnessView{}
	}
	if err := s.Update("fake"); err != nil {
		t.Fatal(err)
	}
	h := wait()
	if h.Active.Source != "managed" || h.State != "idle" {
		t.Fatalf("not activated: %+v", h)
	}
	rel := h.Active.Release
	if _, err := os.Stat(filepath.Join(store, "store", "fake", rel, "libexec", "fakeacp")); err != nil {
		t.Fatalf("the release: %v", err)
	}
	if ents, _ := os.ReadDir(filepath.Join(store, "staging")); len(ents) != 0 {
		t.Fatalf("staging left: %v", ents)
	}

	// a launch: the release on PATH, the store read-only — as root in the
	// sandbox too (a confined run here; the terminals' own test is term's)
	m := s.Mount("")
	defer m.Release()
	script := `command -v fakeacp; fakeacp --version
for t in "touch /opt/xbin/harness/x" "rm -f /opt/xbin/harness/fake/` + rel + `/bin/fakeacp" "chmod 777 /opt/xbin/harness/fake" "mkdir /opt/xbin/harness/fake/r1"; do
  if sh -c "$t" 2>/dev/null; then echo "WROTE: $t"; else echo "refused: $t"; fi
done; id -u`
	res, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"sh", "-c", script}, Binds: []sandbox.Bind{m.Bind},
		Env: []string{"PATH=" + m.PATH()}, FSCaps: true})
	out := string(res.Stdout)
	if err != nil || !strings.Contains(out, MountPoint+"/fake/"+rel+"/bin/fakeacp") || !strings.Contains(out, "fakeacp 1.2.3") ||
		strings.Contains(out, "WROTE") || strings.Count(out, "refused:") != 4 {
		t.Fatalf("in a launch (%v):\n%s%s", err, out, res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(store, "store", "fake", rel, "bin", "fakeacp")); err != nil {
		t.Fatal("the release's program went")
	}

	// a release whose check fails: its program says another version
	if err := os.WriteFile(filepath.Join(fixture, "version"), []byte("1.2.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Update("fake"); err != nil {
		t.Fatal(err)
	}
	h = wait()
	if h.Active.Release != rel || h.State != "failed" || !strings.Contains(h.Error, `fakeacp --version said "fakeacp 1.2.3", not 1.2.4`) {
		t.Fatalf("a failed check: %+v", h)
	}
	if ents, _ := os.ReadDir(filepath.Join(store, "store", "fake")); len(ents) != 1 {
		t.Fatalf("store: %v", ents)
	}
	// …and one whose adapter doesn't answer initialize
	fixtureRelease(t, fixture, "1.2.4", "/bin/true")
	if err := s.Update("fake"); err != nil {
		t.Fatal(err)
	}
	if h = wait(); h.Active.Release != rel || h.State != "failed" || !strings.Contains(h.Error, "Fake agent didn't start") {
		t.Fatalf("a mute adapter: %+v", h)
	}
	if ents, _ := os.ReadDir(filepath.Join(store, "staging")); len(ents) != 0 {
		t.Fatalf("staging left: %v", ents)
	}
}

// measureScript wraps an install script: a sampler beside it records, every
// 200 ms, the largest /tmp (the tmpfs), cache directory, summed VmRSS of
// every process in the sandbox and the largest single process's VmRSS
// (KiB), and prints them to stderr at the end.
const measureScript = `( mt=0; mc=0; mr=0; mx=0
  while :; do
    t=$(du -sk /tmp 2>/dev/null | cut -f1); [ "${t:-0}" -gt "$mt" ] && mt=$t
    c=$(du -sk "$XBIN_RELEASE/.xbin-cache" 2>/dev/null | cut -f1); [ "${c:-0}" -gt "$mc" ] && mc=$c
    r=$(awk '/^VmRSS/{s+=$2; if($2>m)m=$2} END{print s+0, m+0}' /proc/[0-9]*/status 2>/dev/null)
    set -- $r
    [ "${1:-0}" -gt "$mr" ] && mr=$1; [ "${2:-0}" -gt "$mx" ] && mx=$2
    echo "PEAK tmp=$mt cache=$mc rss=$mr maxproc=$mx" > /tmp/.xbin-peak
    sleep 0.2
  done ) &
s=$!
rc=0; sh -c "$XBIN_ORIG" harness-install "$@" || rc=$?
kill $s 2>/dev/null; wait $s 2>/dev/null; cat /tmp/.xbin-peak >&2; exit $rc`

// TestInstallCostLive (XBIN_HARNESS_LIVE=1: the real registries) measures
// each harness's install as the service runs it — time, the release's size,
// and the peaks measureScript samples — and removes what it made.
func TestInstallCostLive(t *testing.T) {
	if os.Getenv("XBIN_HARNESS_LIVE") != "1" {
		t.Skip("talks to the real npm registry and GitHub: set XBIN_HARNESS_LIVE=1")
	}
	rootfs := sandboxRootfs(t)
	confine.Configure(rootfs)
	t.Cleanup(func() { confine.Configure("") })
	store := filepath.Join(t.TempDir(), "harness")
	s := New(Config{Dir: store, Rootfs: rootfs, Bx: "/nonexistent/bx", Isolated: true})
	t.Cleanup(s.Close)
	if cg := cgroup.New(); cg.Enabled() { // run it in a delegated scope to install under the real cap
		s.SetCgroup(cg)
		t.Logf("installs run in a cgroup leaf capped at %s", sizeWords(installMem))
	}
	var peaks string
	s.runner = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if len(c.Argv) > 2 && c.Argv[0] == "sh" {
			c.Env = append(c.Env, "XBIN_ORIG="+c.Argv[2])
			c.Argv = append([]string{"sh", "-c", measureScript}, c.Argv[3:]...)
		}
		res, err := confine.Run(ctx, c)
		for _, l := range strings.Split(string(res.Stderr), "\n") {
			if strings.HasPrefix(l, "PEAK ") {
				peaks = l
			}
		}
		if err != nil {
			var ee *confine.ExitError
			if errors.As(err, &ee) {
				t.Logf("stderr: %s", tail(ee.Stderr))
			}
		}
		return res, err
	}
	for _, h := range s.cat {
		found, err := s.index.latest(context.Background(), h)
		if err != nil {
			t.Fatalf("%s: %v", h.ID, err)
		}
		s.mu.Lock()
		j := s.newJob(h, found, false)
		s.mu.Unlock()
		if err := os.MkdirAll(s.stagingDir(h.ID, j.rel), 0o755); err != nil {
			t.Fatal(err)
		}
		peaks = ""
		start := time.Now()
		err = s.installInto(context.Background(), j)
		took := time.Since(start)
		size, _ := confine.DiskUsage(context.Background(), s.stagingDir(h.ID, j.rel))
		t.Logf("%s (%s): install %s, err %v, release %s, %s", h.ID, j.words(), took.Round(100*time.Millisecond), err, sizeWords(size), peaks)
		if err := confine.RemoveAll(context.Background(), s.stagingDir(h.ID, j.rel)); err != nil {
			t.Fatal(err)
		}
	}
}
