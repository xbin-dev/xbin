//go:build linux && integration

package sandbox

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Who has the kernel's ciphers, io_uring and user namespaces of its own: a
// network provider and a container host, which an admin gave more, as before.
// A backend, and xbind's own tools on files sandboxes wrote, are told of each
// what docs/isolation.md says, and have no cipher socket by a ring either.
func TestKernelInterfacesClosedInASandbox(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	lower := filepath.Join(t.TempDir(), "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "probe"), closedProbeSrc)
	b, err := exec.Command(filepath.Join(lower, "probe")).Output() // what this machine answers without any filter of ours
	if err != nil {
		t.Fatal(err)
	}
	var here map[string]string
	if err := json.Unmarshal(b, &here); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	t.Logf("without a sandbox: %v", here)
	eperm, enosys := unix.EPERM.Error(), unix.ENOSYS.Error()
	refused := map[string]string{
		"socket": unix.EAFNOSUPPORT.Error(), "key": unix.ENOPROTOOPT.Error(),
		"io_uring_setup": enosys, "io_uring_enter": enosys, "io_uring_register": enosys, "socket by a ring": enosys,
		"clone": eperm, "unshare": eperm, "clone3": enosys, "setns": eperm,
		"fork": "ok", "limit": "0",
	}
	before := maps.Clone(here)
	before["setns"] = eperm // (in the list of every backend)
	host := maps.Clone(here)
	for what, c := range map[string]struct {
		more func(*Spec)
		want map[string]string
	}{
		"a backend":              {func(*Spec) {}, refused},
		"xbind's own file tools": {func(s *Spec) { s.FileCaps = true }, refused},
		"a network provider":     {func(s *Spec) { s.NetAdmin = true }, before},
		"a container host":       {func(s *Spec) { s.Containers = true }, host},
	} {
		s := &Spec{Lower: []string{lower}, Entry: "/probe", Env: []string{"PATH=/"}, Unprivileged: true, HostUID: os.Getuid(), HostGID: os.Getgid()}
		c.more(s)
		cmd, h, err := Launch(s)
		if err != nil {
			t.Fatal(err)
		}
		defer h.Cleanup()
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err := h.SetupUserns(); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			if strings.Contains(out.String(), "operation not permitted") {
				t.Skipf("sandbox creation denied by environment:\n%s", out.String())
			}
			t.Fatalf("%s: %v\n%s", what, err, out.String())
		}
		var got map[string]string
		if err := json.Unmarshal(lastJSONLine([]byte(out.String())), &got); err != nil {
			t.Fatalf("%s said: %v\n%s", what, err, out.String())
		}
		for call, want := range c.want {
			if call == "limit" && want != "0" {
				if got[call] == "0" {
					t.Errorf("%s may make no user namespace", what)
				}
			} else if got[call] != want {
				t.Errorf("%s: %s: %q, want %q", what, call, got[call], want)
			}
		}
	}
}

// closedProbeSrc makes each call and says what it was told. clone and unshare
// are made as a program makes them: a child of its own in a new user
// namespace, by the one call or the other.
const closedProbeSrc = `package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var setns = map[string]uintptr{"amd64": 308, "arm64": 268}

const (
	setup, enter, register = 425, 426, 427
	clone3                 = 435
	alg                    = 38
)

func say(err error) string {
	var e syscall.Errno
	if err == nil || errors.As(err, &e) && e == 0 {
		return "ok"
	} else if errors.As(err, &e) {
		return e.Error()
	}
	return err.Error()
}

func call(nr uintptr, a ...uintptr) string {
	var v [6]uintptr
	copy(v[:], a)
	_, _, e := syscall.Syscall6(nr, v[0], v[1], v[2], v[3], v[4], v[5])
	return say(e)
}

func child(attr *syscall.SysProcAttr) string {
	c := exec.Command(os.Args[0], "child")
	c.SysProcAttr = attr
	return say(c.Run())
}

// ring asks a ring of io_uring for a socket of the kernel's ciphers: the
// first step that fails, or what the ring answers.
func ring() string {
	var p [30]uint32 // struct io_uring_params: sq_entries, cq_entries, flags, …, sq_off at 10, cq_off at 20
	fd, _, e := syscall.Syscall(setup, 4, uintptr(unsafe.Pointer(&p)), 0)
	if e != 0 {
		return say(e)
	}
	m := func(off int64, size int) []byte {
		b, err := syscall.Mmap(int(fd), off, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
		if err != nil {
			panic(err)
		}
		return b
	}
	at := func(b []byte, off uint32) *uint32 { return (*uint32)(unsafe.Pointer(&b[off])) }
	sq, cq, sqes := m(0, 4096), m(0x8000000, 4096), m(0x10000000, 4096)
	sqes[0] = 45 // IORING_OP_SOCKET: the family is the descriptor, the type the offset
	*at(sqes, 4), *at(sqes, 8) = alg, syscall.SOCK_SEQPACKET
	*at(sq, p[10+6]) = 0 // array[0]
	*at(sq, p[10+1])++   // the tail
	if _, _, e = syscall.Syscall6(enter, fd, 1, 1, 1, 0, 0); e != 0 {
		return say(e)
	}
	if res := int32(*at(cq, p[20+5]+8)); res < 0 { // cqes[0].res
		return say(syscall.Errno(-res))
	}
	return "ok"
}

func main() {
	if len(os.Args) > 1 {
		return
	}
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		panic(err)
	}
	none := ^uintptr(0)
	limit, _ := os.ReadFile("/proc/sys/user/max_user_namespaces")
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{
		"socket":            call(syscall.SYS_SOCKET, alg, syscall.SOCK_SEQPACKET, 0),
		"key":               call(syscall.SYS_SETSOCKOPT, uintptr(fd), 279, 1, 0, 0), // SOL_ALG, ALG_SET_KEY
		"io_uring_setup":    call(setup, 0, 0),
		"io_uring_enter":    call(enter, none, 0, 0, 0, 0, 0),
		"io_uring_register": call(register, none, 0, 0, 0),
		"socket by a ring":  ring(),
		"clone":             child(&syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER}),
		"unshare":           child(&syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWUSER}),
		"clone3":            call(clone3, 0, 0),
		"setns":             call(setns[runtime.GOARCH], none, syscall.CLONE_NEWUSER),
		"fork":              child(nil),
		"limit":             strings.TrimSpace(string(limit)),
	})
}
`
