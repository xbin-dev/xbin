//go:build linux && integration

// Run with: go test -tags=integration -run '^TestLiveSourceMount' ./internal/tilesbx/
// Needs unprivileged user namespaces (skips without them).
package tilesbx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// covers D257 (H3) — a tile sandbox's {source:true} mount is its manager
// tile's code, named from the workspace root and never through a link.
// Whoever writes a directory above the manager tile (the tile it is nested
// in) turns it into a link, so that the tile's path leads into xbind's
// data/: the sandbox does not start — its state says which path — and
// nothing of data/ is shown in it. (Bound by its path, /opt/probe was then
// data/'s directory, to every session the manager ran there.)
func TestLiveSourceMountNeverThroughALink(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	bin := liveBinaries(t)
	t.Setenv("XBIN_FUSE_OVERLAYFS", "none") // the kernel overlay: nothing here is about the root
	le := newLiveEnv(t, bin, "")
	root := le.m.root
	tile := filepath.Join(root, "apps", "mgr")
	if err := os.WriteFile(filepath.Join(tile, "marker"), []byte("MANAGER-CODE"), 0o644); err != nil {
		t.Fatal(err)
	}
	le.create(map[string]any{"name": "sb-src", "mode": "namespace", "mounts": []any{probeMount}})
	le.start("sb-src")
	if out := le.probeOK("sb-src", "cat", "/opt/probe/marker"); out != "MANAGER-CODE" {
		t.Fatalf("the manager tile's code at its mount: %q", out)
	}
	le.stop("sb-src")

	// xbind's data/ holds a directory named as the tile is, with a probe
	// and a secret in it; apps becomes a link to data/
	secret := filepath.Join(root, "data", "mgr")
	if err := os.MkdirAll(secret, 0o755); err != nil {
		t.Fatal(err)
	}
	probe, _ := os.ReadFile(filepath.Join(tile, "probe"))
	for name, body := range map[string][]byte{"marker": []byte("XBIND-DATA-SECRET"), "probe": probe} {
		if err := os.WriteFile(filepath.Join(secret, name), body, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	apps := filepath.Join(root, "apps")
	if err := os.Rename(apps, apps+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "data"), apps); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // (the runtime's own teardown walks the workspace as it was)
		_ = os.Remove(apps)
		_ = os.Rename(apps+".real", apps)
	})

	w := le.do(mgr, "POST", "/sandboxes/sb-src/start", nil)
	in, _ := le.m.infoOf(le.k, "sb-src")
	said := w.Body.String() + "\n" + in.StateDetail + "\n" + le.logOf("sb-src")
	if in.State == StateRunning {
		out, _ := le.probe("sb-src", "cat", "/opt/probe/marker")
		t.Errorf("the sandbox started with the tile's path a link; /opt/probe/marker = %q", out)
		if strings.Contains(out, "XBIND-DATA-SECRET") {
			t.Errorf("the sandbox was shown xbind's data/ as its manager's code")
		}
		le.m.StopAll("the test")
	}
	if want := "bind sub " + apps + ": a symlink is in the way"; !strings.Contains(said, want) {
		t.Errorf("the refusal does not name the path (%q): status %d\n%s", want, w.Code, said)
	}
	if strings.Contains(said, "XBIND-DATA-SECRET") {
		t.Errorf("the refusal carries data/'s content:\n%s", said)
	}
}
