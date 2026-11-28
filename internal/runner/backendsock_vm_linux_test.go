//go:build linux && integration

package runner

import (
	"context"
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
	"github.com/xbin-dev/xbin/internal/vm"
)

// covers H1 (sweep 2026-11-27) in a VM backend — the guest's process listens
// inside the microVM, and the shim, inside the generation's namespace
// sandbox, serves it on the host path: that listener passes both checks
// (the name, and the pid namespace xbind pinned) and answers; a listener of
// xbind's own renamed over the name is refused. Run with: go test
// -tags=integration ./internal/runner/ -run VMListener (KVM, the VM assets
// of .dev.mk or bin/, XBIN_TEST_ROOTFS); skips without KVM or the assets.
func TestVMListenerIsTheGenerations(t *testing.T) {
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
	if _, err := os.Stat("/dev/kvm"); err != nil {
		t.Skip("no KVM")
	}
	repo, _ := filepath.Abs("../..")
	assets := filepath.Join(repo, "bin")
	for env, name := range map[string]string{
		"XBIN_FIRECRACKER": "firecracker", "XBIN_VM_KERNEL": "vmlinux", "XBIN_MKFS_EROFS": "mkfs.erofs",
	} {
		if os.Getenv(env) == "" {
			t.Setenv(env, filepath.Join(assets, name))
		}
	}
	fromTree := func(name string) string {
		out := filepath.Join(t.TempDir(), name)
		build := exec.Command("go", "build", "-o", out, "./cmd/"+name)
		build.Dir = repo
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := build.CombinedOutput(); err != nil {
			t.Fatalf("building %s: %v\n%s", name, err, b)
		}
		return out
	}
	t.Setenv("XBIN_VM_AGENT", fromTree("xbin-vmagent")) // this tree's guest agent and shim
	bx := fromTree("bx")

	root := t.TempDir()
	host, err := os.MkdirTemp("", "vl") // short: a socket path holds 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(host) })
	runDir := filepath.Join(host, "run")
	key := util.CompKey("apps/x")
	for _, d := range []string{filepath.Join(root, "apps", "x"), filepath.Join(runDir, key), filepath.Join(host, "src")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gw := filepath.Join(runDir, "gateway.sock") // a socket, as xbind's is: the guest bridges it in
	gln, err := net.Listen("unix", gw)
	if err != nil {
		t.Fatal(err)
	}
	defer gln.Close()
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
		io.WriteString(c, "vm")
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

	m := &vm.Manager{Root: root, Rootfs: fs, Bx: bx}
	st := m.Status()
	if !st.Available {
		t.Skipf("VM sandboxes unavailable here: %s", st.Reason)
	}
	r := &Runner{Root: root, Isolate: true, Rootfs: fs, RunDir: runDir}
	c := &registry.Component{Path: "apps/x", Dir: filepath.Join(root, "apps", "x"), Manifest: registry.Manifest{Runtime: "go"}}
	dir := filepath.Join(runDir, key)
	sock := filepath.Join(dir, "g1.sock")
	env := []string{"PATH=/usr/bin:/bin", "XBIN_SOCKET=" + sock}
	spec := r.launchSpec(c, bin, dir, env, sandbox.EgressPolicy{}, "")
	if err := m.Apply(context.Background(), spec, vm.Options{MemMiB: 512, Hostname: "x", Local: []string{dir}, Listen: sock, Gateway: gw}); err != nil {
		t.Fatal(err)
	}
	cmd, h, err := sandbox.Launch(spec)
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
	timeout := 2 * time.Minute
	if st.Emulated {
		timeout = 6 * time.Minute
	}
	if err := waitHealthy(s, make(chan struct{}), timeout, nil); err != nil {
		t.Fatalf("the VM backend's listener: %v", err)
	}
	if got, err := reach(s); err != nil || got != "vm" {
		t.Fatalf("the VM backend: %q, %v", got, err)
	}

	// a listener of xbind's own renamed over the name
	other := filepath.Join(dir, "other.sock")
	ln, err := net.Listen("unix", other)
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
	if err := os.Rename(other, sock); err != nil {
		t.Fatal(err)
	}
	if got, err := reach(s); !errors.Is(err, errNotThisGeneration) {
		t.Fatalf("xbind's own listener at the VM backend's name: %q, %v; want refused", got, err)
	}
}
