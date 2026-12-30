//go:build linux && integration

package sandbox

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/relay"
)

// A sandbox holds nothing of another's, nor anything of xbind's that is not
// for it. Each one that was started while another's relay ran held that one's
// TUN device: whoever wrote its code could read the other's packets and send
// it some.
func TestASandboxHoldsNothingOfAnothers(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	lower := filepath.Join(t.TempDir(), "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "fdprobe"), fdProbeSrc)
	start := func(net string) (stop func() map[string]string, tun int) {
		t.Helper()
		cmd, h, err := Launch(&Spec{Lower: []string{lower}, Entry: "/fdprobe", Env: []string{"PATH=/"}, Cwd: "/", Net: net, HostUID: os.Getuid(), HostGID: os.Getgid()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Cleanup)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err := h.SetupUserns(); err != nil {
			t.Fatal(err)
		}
		if net == "relay" {
			if tun, err = h.RecvTUN(); err != nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				if strings.Contains(out.String(), "operation not permitted") {
					t.Skipf("sandbox creation denied by environment:\n%s", out.String())
				}
				t.Fatalf("recv tun: %v\n%s", err, out.String())
			}
		}
		return func() map[string]string { // its own list, once it is told to end
			t.Helper()
			_, _ = io.WriteString(in, "end\n")
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("fdprobe: %v\n%s", err, out.String())
				}
			case <-time.After(60 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("fdprobe never ended\n%s", out.String())
			}
			held := map[string]string{}
			if err := json.Unmarshal(lastJSONLine([]byte(out.String())), &held); err != nil {
				t.Fatalf("fdprobe's output: %v\n%s", err, out.String())
			}
			return held
		}, tun
	}

	first, tun := start("relay")
	if flags, err := unix.FcntlInt(uintptr(tun), unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC == 0 {
		t.Errorf("a sandbox's TUN is not close-on-exec in xbind (flags %#x, %v)", flags, err)
	}
	rl, err := relay.Start(relay.Config{TunFD: tun, CloseTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	defer rl.Close()
	// a mistake of tomorrow's: a descriptor without the flag
	var p [2]int
	if err := unix.Pipe(p[:]); err != nil {
		t.Fatal(err)
	}
	defer unix.Close(p[0])
	defer unix.Close(p[1])

	second, _ := start("")
	third, tun3 := start("relay")
	defer unix.Close(tun3)
	for name, held := range map[string]map[string]string{"without a network": second(), "with a relay of its own": third(), "the first": first()} {
		for fd, what := range held {
			t.Errorf("%s: the sandbox's program was started with %s: %s", name, fd, what)
		}
	}
}

// fdprobe says what it was started with beyond stdin, stdout and stderr: what
// is close-on-exec here is its own (Go's).
const fdProbeSrc = `package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strconv"
	"syscall"
)

func main() {
	held := map[string]string{}
	for fd := 3; fd < 1024; fd++ {
		flags, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
		if e != 0 || flags&syscall.FD_CLOEXEC != 0 {
			continue
		}
		what, _ := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
		held[strconv.Itoa(fd)] = what
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	_ = json.NewEncoder(os.Stdout).Encode(held)
}
`
