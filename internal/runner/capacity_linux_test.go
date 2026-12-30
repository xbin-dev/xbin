package runner

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

const (
	heldFileEnv = "RUNNER_HELD_FILE"
	heldOwn     = 32 << 20  // what the helper has of its own
	heldFile    = 128 << 20 // and of a file, mapped and read
)

// TestHeldHelper is no test: it is the program that
// TestBackendsHeldWithoutCgroups starts and measures.
func TestHeldHelper(t *testing.T) {
	path := os.Getenv(heldFileEnv)
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := syscall.Mmap(int(f.Fd()), 0, heldFile, syscall.PROT_READ, syscall.MAP_SHARED|syscall.MAP_POPULATE); err != nil {
		t.Fatal(err)
	}
	if _, err := syscall.Mmap(-1, 0, heldOwn, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE|syscall.MAP_POPULATE); err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("ready\n")
	_, _ = io.Copy(io.Discard, os.Stdin) // until the test is over
}

// Without cgroups the memory backends hold is their processes' own: of every
// process beneath the one xbind started, and without the files they have
// mapped, which the kernel can take back.
func TestBackendsHeldWithoutCgroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mapped")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, heldFile); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", `"$0" -test.run='^TestHeldHelper$'; :`, os.Args[0]) // (the shell stays its parent)
	cmd.Env = append(os.Environ(), heldFileEnv+"="+path)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip("no shell: ", err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "ready\n" {
		t.Fatalf("the helper says %q, %v", line, err)
	}

	w := newPartWorld(t, userGlobal, registry.Manifest{})
	if got := w.ensure("user:alice"); got != "g1" {
		t.Fatal(got)
	}
	s := w.state("user:alice")
	set := func(c *exec.Cmd) (was *exec.Cmd) {
		s.mu.Lock()
		defer s.mu.Unlock()
		was, s.cur.cmd = s.cur.cmd, c
		return was
	}
	was := set(cmd)
	got := w.r.BackendsHeld()
	set(was)
	if got < heldOwn || got >= heldOwn+heldFile {
		t.Errorf("a backend with %d MiB of its own and a file of %d mapped holds %d MiB", heldOwn>>20, heldFile>>20, got>>20)
	}
}
