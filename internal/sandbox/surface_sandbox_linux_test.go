//go:build linux && integration

package sandbox

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// surfaceBackend is the spec of a plain backend that runs prog, with the
// directory /x of its own (a file there is how it is told and says things).
func surfaceBackend(t *testing.T, prog string) (*Spec, string) {
	t.Helper()
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	skipUnwatchable(t)
	lower, x := filepath.Join(t.TempDir(), "lower"), t.TempDir()
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "prog"), prog)
	return &Spec{Lower: []string{lower}, Entry: "/prog", Env: []string{"PATH=/"}, Cwd: "/", Binds: []Bind{{Src: x, Dst: "/x"}},
		HostUID: os.Getuid(), HostGID: os.Getgid(), Unprivileged: true}, x
}

func runSurface(t *testing.T, spec *Spec) map[string]string {
	t.Helper()
	cmd, h, err := Launch(spec)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cleanup()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err = cmd.Start(); err == nil {
		if err = h.SetupUserns(); err != nil {
			_ = cmd.Process.Kill()
		}
		if spec.Net == "relay" {
			if tun, terr := h.RecvTUN(); terr == nil {
				defer unix.Close(tun)
			}
		}
		if werr := cmd.Wait(); err == nil {
			err = werr
		}
	}
	if err != nil {
		if strings.Contains(out.String(), "operation not permitted") {
			t.Skipf("sandbox creation denied by environment: %v\n%s", err, out.String())
		}
		t.Fatalf("the backend: %v\n%s", err, out.String())
	}
	got := map[string]string{}
	if err := json.Unmarshal(lastJSONLine(out.Bytes()), &got); err != nil {
		t.Fatalf("the backend said: %v\n%s", err, out.String())
	}
	return got
}

// Who has the kernel's ciphers: a network provider and a container host, which
// an admin gave more, as before. A backend, whose socket and key are refused,
// and xbind's own tools on files sandboxes wrote haven't.
func TestCiphersInASandbox(t *testing.T) {
	spec, _ := surfaceBackend(t, surfaceProgSrc)
	here := "ok" // what this machine answers without any filter of ours
	if fd, err := unix.Socket(unix.AF_ALG, unix.SOCK_SEQPACKET, 0); err != nil {
		here = err.Error()
	} else {
		unix.Close(fd)
	}
	refused := [2]string{unix.EAFNOSUPPORT.Error(), unix.ENOPROTOOPT.Error()}
	before := [2]string{here, unix.EOPNOTSUPP.Error()} // (a key for a unix socket)
	for what, c := range map[string]struct {
		more func(*Spec)
		want [2]string
	}{
		"a backend":              {func(*Spec) {}, refused},
		"xbind's own file tools": {func(s *Spec) { s.FileCaps = true }, refused},
		"a network provider":     {func(s *Spec) { s.NetAdmin = true }, before},
		"a container host":       {func(s *Spec) { s.Containers = true }, before},
	} {
		s := *spec
		c.more(&s)
		if got := runSurface(t, &s); [2]string{got["alg"], got["key"]} != c.want {
			t.Errorf("%s: a socket: %s, a key: %s; want %q", what, got["alg"], got["key"], c.want)
		}
	}
}

// A backend in a real sandbox, with and without a network of its own: each
// call is answered as without xbind's questions, xbind is told of each kind
// with a process it can look at, and the program is started with nothing that
// has to do with it.
func TestSurfaceInASandbox(t *testing.T) {
	spec, _ := surfaceBackend(t, surfaceProgSrc)
	want := runSurface(t, spec)
	for _, net := range []string{"", "relay"} {
		s := *spec
		s.Net = net
		told := make(chan SurfaceUse, 64)
		s.Surface = &Surface{Told: func(u SurfaceUse) bool { told <- u; return true }}
		got := runSurface(t, &s)
		if !maps.Equal(got, want) {
			t.Errorf("net %q: watched %v\nwithout %v", net, got, want)
		}
		if got["held"] != "" {
			t.Errorf("net %q: the program was started with %s", net, got["held"])
		}
		kinds := map[SurfaceKind]bool{}
		for range 2 {
			u := toldOf(t, told)
			kinds[u.Kind] = u.PID > 0
		}
		if want := (map[SurfaceKind]bool{SurfaceIOURing: true, SurfaceUserNS: true}); !maps.Equal(kinds, want) {
			t.Errorf("net %q: told of %v, want %v", net, kinds, want)
		}
	}
}

// A backend whose xbind was killed (nothing else leaves one behind) isn't
// held by a call: the two are answered ENOSYS at once from then on, and it goes
// on.
func TestSurfaceXbindKilled(t *testing.T) {
	spec, x := surfaceBackend(t, surfaceWaitSrc)
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	xbind := exec.Command(os.Args[0], "-test.run=^TestSurfaceStandIn$")
	xbind.Env = append(os.Environ(), "XBIN_SURFACE_SPEC="+string(raw))
	// (a file, not a pipe: the backend it leaves behind holds it on)
	out, err := os.Create(filepath.Join(x, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	xbind.Stdout, xbind.Stderr = out, out
	if err := xbind.Start(); err != nil {
		t.Fatal(err)
	}
	said := func(name string) string {
		t.Helper()
		for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if b, err := os.ReadFile(filepath.Join(x, name)); err == nil {
				return string(b)
			}
		}
		b, _ := os.ReadFile(out.Name())
		t.Fatalf("the backend never said %s\n%s", name, b)
		return ""
	}
	before := said("watched")
	if err := xbind.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = xbind.Wait()
	if err := os.WriteFile(filepath.Join(x, "gone"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if after := said("alone"); after != "ring ENOSYS, unshare ENOSYS, inet ok" {
		t.Errorf("without its xbind: %s (with it: %s)", after, before)
	}
}

// TestSurfaceStandIn is the xbind that is killed.
func TestSurfaceStandIn(t *testing.T) {
	raw := os.Getenv("XBIN_SURFACE_SPEC")
	if raw == "" {
		t.Skip("child-only helper")
	}
	var spec Spec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatal(err)
	}
	spec.Surface = &Surface{Told: func(SurfaceUse) bool { return true }}
	cmd, h, err := Launch(&spec)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := h.SetupUserns(); err != nil {
		t.Fatal(err)
	}
	fmt.Println("backend", strconv.Itoa(cmd.Process.Pid))
	_ = cmd.Wait()
}

// Nobody pays who doesn't ask: a backend that uses neither of the two has a
// goroutine in Go's poller, and no thread of xbind's waits in the kernel for a
// question.
func TestSurfaceCostsXbindNoThread(t *testing.T) {
	spec, x := surfaceBackend(t, surfaceIdleSrc)
	const n = 3
	for i := range n {
		s := *spec
		s.Argv = []string{"/prog", strconv.Itoa(i)}
		s.Surface = &Surface{Told: func(SurfaceUse) bool { return true }}
		cmd, h, err := Launch(&s)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); h.Cleanup() })
		if err := h.SetupUserns(); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			_, err := os.Stat(filepath.Join(x, "up"+strconv.Itoa(i)))
			h.surface.mu.Lock()
			taken := h.surface.listener != nil
			h.surface.mu.Unlock()
			if err == nil && taken {
				break
			} else if time.Now().After(deadline) {
				t.Fatal("a backend never ran, or its listener never came")
			}
		}
	}
	threads, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatal(err)
	}
	waiting := 0
	for _, e := range threads {
		b, err := os.ReadFile(filepath.Join("/proc/self/task", e.Name(), "syscall"))
		if err != nil {
			continue // (it ended)
		}
		f := strings.Fields(string(b)) // the call's number, then its arguments in hex
		if len(f) > 2 && f[0] == strconv.Itoa(unix.SYS_IOCTL) && f[2] == fmt.Sprintf("%#x", uint32(unix.SECCOMP_IOCTL_NOTIF_RECV)) {
			waiting++
		}
	}
	if waiting > 0 {
		t.Errorf("%d threads wait in the kernel for the questions of %d backends", waiting, n)
	}
}

const surfaceCallsSrc = `
func ring() string {
	var p [120]byte
	fd, _, e := syscall.Syscall(425, 8, uintptr(unsafe.Pointer(&p)), 0) // io_uring_setup
	return done(fd, e)
}
func socket(family uintptr, typ uintptr) string {
	fd, _, e := syscall.Syscall(syscall.SYS_SOCKET, family, typ, 0)
	return done(fd, e)
}
func unshare() string { // of a process with threads: EINVAL, once the call went on
	_, _, e := syscall.Syscall(syscall.SYS_UNSHARE, syscall.CLONE_NEWUSER, 0, 0)
	return done(0, e)
}
func done(fd uintptr, e syscall.Errno) string {
	if e == syscall.ENOSYS {
		return "ENOSYS"
	} else if e != 0 {
		return e.Error()
	}
	if fd > 2 {
		syscall.Close(int(fd))
	}
	return "ok"
}
`

const surfaceProgSrc = `package main

import (
	"encoding/json"
	"os"
	"strconv"
	"syscall"
	"unsafe"
)
` + surfaceCallsSrc + `
func key() string { // of the kernel's ciphers, for a socket that isn't one of theirs
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return err.Error()
	}
	defer syscall.Close(fd)
	_, _, e := syscall.Syscall6(syscall.SYS_SETSOCKOPT, uintptr(fd), 279, 1, 0, 0, 0)
	return done(0, e)
}
func main() {
	held := ""
	for fd := 3; fd < 256; fd++ {
		if flags, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0); e == 0 && flags&syscall.FD_CLOEXEC == 0 {
			what, _ := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
			held += what + " "
		}
	}
	out := map[string]string{"held": held, "ring": ring(), "alg": socket(38, 5), "key": key(), "unshare": unshare(), "inet": socket(2, 1), "unix": socket(1, 1)}
	os.WriteFile("/x/done", nil, 0o644)
	json.NewEncoder(os.Stdout).Encode(out)
}
`

const surfaceWaitSrc = `package main

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)
` + surfaceCallsSrc + `
func say(name string) {
	s := "ring " + ring() + ", unshare " + unshare() + ", inet " + socket(2, 1)
	os.WriteFile("/x/."+name, []byte(s), 0o644)
	os.Rename("/x/."+name, "/x/"+name)
}
func main() {
	time.AfterFunc(120*time.Second, func() { os.Exit(3) }) // never left behind for good
	say("watched")
	for {
		if _, err := os.Stat("/x/gone"); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	say("alone")
}
`

const surfaceIdleSrc = `package main

import (
	"os"
	"time"
)

func main() {
	os.WriteFile("/x/up"+os.Args[1], nil, 0o644)
	time.Sleep(120 * time.Second)
}
`
