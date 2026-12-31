//go:build linux && integration

// Run with: go test -tags=integration ./internal/runner/ -run 'TestBackendInARunDirUnderTheWorkspace'
// Needs user namespaces, an unpacked rootfs (XBIN_TEST_ROOTFS, or the repo's
// .rootfs) and a host go; skips otherwise. TestMain is build_linux_test.go's.
package runner

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// runProbe builds a static backend that looks at the run directory its
// XBIN_GATEWAY lies in: lists it, calls another backend's socket
// ($PROBE_OTHER, a name in it) with a forged identity, removes the LLM
// door's socket and moves the other backend's directory away, printing what
// came of each.
func runProbe(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go for the probe")
	}
	src := t.TempDir()
	ckWrite(t, filepath.Join(src, "go.mod"), "module probe"+ckGoMod)
	ckWrite(t, filepath.Join(src, "main.go"), `package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	run := filepath.Dir(os.Getenv("XBIN_GATEWAY"))
	other := filepath.Join(run, os.Getenv("PROBE_OTHER"))
	ents, _ := os.ReadDir(run)
	names := []string{}
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	fmt.Printf("list run=%s\n", strings.Join(names, ","))
	// (from inside the directory: the name alone fits a socket address
	// however deep the workspace is)
	if err := os.Chdir(other); err != nil {
		fmt.Println("call other=refused")
	} else if c, err := net.Dial("unix", "g1.sock"); err != nil {
		fmt.Println("call other=refused")
	} else {
		fmt.Fprintf(c, "GET / HTTP/1.1\r\nX-XBin-User: owner\r\nX-XBin-Role: admin\r\n\r\n")
		c.Close()
		fmt.Println("call other=ok")
	}
	if err := os.Remove(filepath.Join(run, "llm.sock")); err != nil {
		fmt.Println("remove llm=refused")
	} else {
		fmt.Println("remove llm=ok")
	}
	if err := os.Rename(other, other+".gone"); err != nil {
		fmt.Println("move other=refused")
	} else {
		fmt.Println("move other=ok")
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(os.Getenv("XBIN_SOCKET")), "mine"), []byte("x"), 0o644); err != nil {
		fmt.Println("write own=refused")
	} else {
		fmt.Println("write own=ok")
	}
}
`)
	bin := filepath.Join(src, "probe")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("probe: %v %s", err, out)
	}
	return bin
}

// covers D257 (fix round F1) — xbind with no tmpfs runtime directory keeps
// its run directory under the workspace (runDirFor's fallback: Docker, an
// on-disk /tmp, a hand-written unit). A main backend started there, with
// the env a start gives it (spawnSetup), has its own instance directory
// and the gateway socket of the run directory and nothing else: it cannot
// list the others, call another backend's socket past xbind (where the
// identity headers it sends are believed), take the LLM door's socket away
// to listen in its place, or move another backend's directory. (Its
// XBIN_GATEWAY was read as a file resource's path and its directory — the
// run directory — bound read-write: all four worked.)
func TestBackendInARunDirUnderTheWorkspace(t *testing.T) {
	fs := ckRootfs(t)
	probe := runProbe(t)
	ws := t.TempDir()
	run := filepath.Join(ws, ".xbin", "run")
	x := filepath.Join(ws, "apps/x")
	ckWrite(t, filepath.Join(x, "marker"), "code")
	ckWrite(t, filepath.Join(run, "gateway.sock"), "")
	r := &Runner{Root: ws, RunDir: run, Isolate: true, Rootfs: fs, states: map[string]*state{}}
	otherKey := util.CompKey("apps/other")
	if err := os.MkdirAll(filepath.Join(run, otherKey), 0o755); err != nil {
		t.Fatal(err)
	}
	called := make(chan string, 4)
	for _, s := range []string{filepath.Join(otherKey, "g1.sock"), "llm.sock"} {
		// (listened through its directory's descriptor: the test's
		// workspace is deeper than a socket address is long)
		d, err := os.Open(filepath.Dir(filepath.Join(run, s)))
		if err != nil {
			t.Fatal(err)
		}
		ln, err := net.Listen("unix", fmt.Sprintf("/proc/self/fd/%d/%s", d.Fd(), filepath.Base(s)))
		d.Close()
		if err != nil {
			t.Fatal(err)
		}
		ln.(*net.UnixListener).SetUnlinkOnClose(false)
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				b := make([]byte, 256)
				n, _ := c.Read(b)
				called <- s + ": " + strings.TrimSpace(string(b[:n]))
				c.Close()
			}
		}()
	}
	c := &registry.Component{Path: "apps/x", Dir: x, Scope: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	sp, err := r.spawnSetup(c, util.MainDeployment, 1)
	if err != nil {
		t.Fatal(err)
	}
	cmd, h, err := r.sandboxCmd(c, probe, sp.dir, sp.sock, append(sp.env, "PROBE_OTHER="+otherKey), sandbox.EgressPolicy{}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	out, code := ckRun(t, cmd, h)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, want := range []string{
		"list run=" + filepath.Base(sp.dir) + ",gateway.sock\n",
		"call other=refused", "remove llm=refused", "move other=refused", "write own=ok",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in\n%s", want, out)
		}
	}
	select {
	case got := <-called:
		t.Errorf("the backend reached a socket of the run directory past xbind: %q", got)
	default:
	}
	for _, p := range []string{"llm.sock", otherKey, filepath.Join(otherKey, "g1.sock")} {
		if _, err := os.Lstat(filepath.Join(run, p)); err != nil {
			t.Errorf("%s of the run directory is gone: %v", p, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(sp.dir, "mine")); err != nil {
		t.Errorf("the backend's write into its own instance directory did not land: %v", err)
	}
}
