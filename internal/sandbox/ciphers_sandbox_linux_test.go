//go:build linux && integration

package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Who has the kernel's ciphers: a network provider and a container host, which
// an admin gave more, as before. A backend, whose socket and key are refused,
// and xbind's own tools on files sandboxes wrote haven't.
func TestCiphersInASandbox(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	lower := filepath.Join(t.TempDir(), "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "probe"), cipherProbeSrc)
	here := "ok" // what this machine answers without any filter of ours
	if fd, err := unix.Socket(unix.AF_ALG, unix.SOCK_SEQPACKET, 0); err != nil {
		here = err.Error()
	} else {
		unix.Close(fd)
	}
	type told struct{ Socket, Key string }
	refused := told{unix.EAFNOSUPPORT.Error(), unix.ENOPROTOOPT.Error()}
	before := told{here, unix.EOPNOTSUPP.Error()} // (a key for a unix socket)
	for what, c := range map[string]struct {
		more func(*Spec)
		want told
	}{
		"a backend":              {func(*Spec) {}, refused},
		"xbind's own file tools": {func(s *Spec) { s.FileCaps = true }, refused},
		"a network provider":     {func(s *Spec) { s.NetAdmin = true }, before},
		"a container host":       {func(s *Spec) { s.Containers = true }, before},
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
		var got told
		if err := json.Unmarshal(lastJSONLine([]byte(out.String())), &got); err != nil {
			t.Fatalf("%s said: %v\n%s", what, err, out.String())
		}
		if got != c.want {
			t.Errorf("%s was told %+v, want %+v", what, got, c.want)
		}
	}
}

const cipherProbeSrc = `package main

import (
	"encoding/json"
	"os"
	"syscall"
)

func main() {
	say := func(e syscall.Errno) string {
		if e == 0 {
			return "ok"
		}
		return e.Error()
	}
	_, _, socket := syscall.Syscall(syscall.SYS_SOCKET, 38, syscall.SOCK_SEQPACKET, 0) // AF_ALG
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		panic(err)
	}
	_, _, key := syscall.Syscall6(syscall.SYS_SETSOCKOPT, uintptr(fd), 279, 1, 0, 0, 0) // SOL_ALG, ALG_SET_KEY
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"socket": say(socket), "key": say(key)})
}
`
