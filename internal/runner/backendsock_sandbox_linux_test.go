//go:build linux && integration

package runner

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// covers H1 (sweep 2026-11-27) in a real backend sandbox — the listener a
// sandboxed generation makes is the one its pinned pid namespace admits
// (the health check passes through the same dial a request takes), and
// another sandbox's listener renamed over its socket's name is refused, as
// is one of xbind's own process. Run with: go test -tags=integration
// ./internal/runner/ -run SandboxedListener (XBIN_TEST_ROOTFS, or the
// repo's .rootfs).
func TestSandboxedListenerIsTheGenerations(t *testing.T) {
	fs := os.Getenv("XBIN_TEST_ROOTFS")
	if fs == "" {
		fs, _ = filepath.Abs("../../.rootfs")
	}
	if _, err := os.Stat(filepath.Join(fs, "etc", "os-release")); err != nil || !sandbox.Available() {
		t.Skip("no rootfs or no user namespaces")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go")
	}
	root := t.TempDir()
	host, err := os.MkdirTemp("", "sl") // short: a socket path holds 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(host) })
	runDir := filepath.Join(host, "run")
	for _, d := range []string{filepath.Join(root, "apps", "x"), filepath.Join(runDir, util.CompKey("apps/x")), filepath.Join(runDir, util.CompKey("apps/y")), filepath.Join(host, "src")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(runDir, "gateway.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(host, "src", "main.go")
	if err := os.WriteFile(src, []byte(`package main

import (
	"io"
	"net"
	"os"
)

func main() {
	ln, err := net.Listen("unix", os.Getenv("XBIN_SOCKET"))
	if err != nil {
		os.Exit(1)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			os.Exit(2)
		}
		io.WriteString(c, os.Getenv("NAME"))
		c.Close()
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(host, "backend")
	build := exec.Command("go", "build", "-o", bin, src)
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the backend: %v\n%s", err, out)
	}
	r := &Runner{Root: root, Isolate: true, Rootfs: fs, RunDir: runDir}
	start := func(tile, name string) backendSock {
		t.Helper()
		key := util.CompKey(tile)
		dir := filepath.Join(runDir, key)
		sock := filepath.Join(dir, "g1.sock")
		c := &registry.Component{Path: tile, Dir: filepath.Join(root, "apps", "x"), Manifest: registry.Manifest{Runtime: "go"}}
		env := []string{"PATH=/usr/bin:/bin", "XBIN_SOCKET=" + sock, "NAME=" + name}
		cmd, h, err := r.sandboxCmd(c, bin, dir, sock, env, sandbox.EgressPolicy{}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait(); h.Cleanup() })
		if err := h.SetupUserns(); err != nil {
			t.Fatal(err)
		}
		s, err := r.startedListener(true, cmd.Process.Pid, filepath.Join(key, "g1.sock"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.pidns.Close() })
		if err := waitHealthy(s, make(chan struct{}), 30*time.Second, nil); err != nil {
			t.Fatalf("%s: the sandboxed backend's own listener: %v", tile, err)
		}
		return s
	}
	x := start("apps/x", "x")
	if got, err := reach(x); err != nil || got != "x" {
		t.Fatalf("apps/x: %q, %v", got, err)
	}
	y := start("apps/y", "y")

	// apps/y's socket under apps/x's name (a shared run directory, an older
	// generation binding the newer one's name)
	if err := os.Rename(filepath.Join(runDir, y.rel), filepath.Join(runDir, x.rel)); err != nil {
		t.Fatal(err)
	}
	if got, err := reach(x); !errors.Is(err, errNotThisGeneration) {
		t.Fatalf("another sandbox's listener at apps/x's name: %q, %v; want refused", got, err)
	}
	// xbind's own listener there
	os.Remove(filepath.Join(runDir, x.rel))
	ln, err := net.Listen("unix", filepath.Join(runDir, x.rel))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "xbind")
			c.Close()
		}
	}()
	if got, err := reach(x); !errors.Is(err, errNotThisGeneration) {
		t.Fatalf("xbind's own listener at apps/x's name: %q, %v; want refused", got, err)
	}
}
