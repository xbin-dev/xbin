//go:build linux && integration

package isolated

// kerneluse_test.go — what a tile's backends ask of the kernel that the next
// release refuses them (sandbox.Surface, internal/kerneluse), in a real
// xbind: every call goes on, the people who can change the tile are told
// once, also after a restart, and one of them ends it. Node, which sets up
// io_uring at every start and does without, is told of nowhere.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// asksSource is a backend that makes one of the three calls and answers what
// the kernel said.
const asksSource = `package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

func main() {
	http.HandleFunc("GET /do", func(w http.ResponseWriter, r *http.Request) {
		var err error
		var fd uintptr
		var e syscall.Errno
		switch r.URL.Query().Get("what") {
		case "ring":
			var p [120]byte
			fd, _, e = syscall.Syscall(425, 8, uintptr(unsafe.Pointer(&p)), 0)
		case "cipher":
			fd, _, e = syscall.Syscall(syscall.SYS_SOCKET, 38, 5, 0)
		case "namespace":
			cmd := exec.Command("/bin/true")
			cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER}
			err = cmd.Run()
		case "node":
			err = exec.Command("/usr/local/node/bin/node", "-e", "0").Run()
		}
		if e != 0 {
			err = e
		} else if fd > 2 {
			syscall.Close(int(fd))
		}
		fmt.Fprint(w, err)
	})
	ln, err := net.Listen("unix", os.Getenv("XBIN_SOCKET"))
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	http.Serve(ln, nil)
}
`

const nodeSource = `const http = require('http'), fs = require('fs');
http.createServer((q, r) => fs.readFile('/etc/hostname', () => r.end('node ' + fs.readdirSync('/proc/self/fd').filter((f) => {
  try { return fs.readlinkSync('/proc/self/fd/' + f).includes('io_uring'); } catch { return false; } }).length + ' rings'))).listen(process.env.XBIN_SOCKET);
`

func TestKernelUseIsTold(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	const asks, quiet, node = "apps/asks", "apps/quiet", "apps/node"
	for _, tile := range []string{asks, quiet} {
		if err := d.WriteFiles(tile, map[string]string{"go.mod": "module asks\n\ngo 1.24\n", "backend/main.go": asksSource}); err != nil {
			t.Fatal(err)
		}
		d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime": "go"}`})
	}
	d.WriteTile(t, node, map[string]string{"backend/server.js": nodeSource, "xbin.json": `{"runtime": "node"}`})
	for _, tile := range []string{asks, quiet, node} {
		d.WaitComponent(t, tile)
	}
	d.AddUser(t, "alice", "pw-alice-3e7d10", "user", map[string]string{asks: "terminal"})
	d.AddUser(t, "bob", "pw-bob-3e7d10", "user", map[string]string{asks: "read"})
	ehOwn(t, d, map[string]string{asks: "user:alice"})
	as := func(id string) xbindtest.Header {
		return xbindtest.H("Authorization", "Bearer "+d.Login(t, id, "pw-"+id+"-3e7d10"))
	}

	call := func(tile, path string) string {
		t.Helper()
		var r xbindtest.Resp
		xbindtest.Eventually(t, 3*time.Minute, tile+" answers", func() (bool, string) {
			r = d.Call(t, "GET", "/api/"+tile+path, nil)
			return r.Status == 200, r.String()
		})
		return r.String()
	}
	type use struct{ Tile, Kind, Program, Message string }
	uses := func(who ...xbindtest.Header) (out []string) {
		t.Helper()
		var list struct {
			Watched bool
			Why     string
			Uses    []use
		}
		d.Must(t, "GET", "/api/xbin/kernel-use", nil, 200, who...).Decode(t, &list)
		if !list.Watched {
			xbindtest.Skip(t, "xbind can't be asked here: "+list.Why)
		}
		for _, u := range list.Uses {
			out = append(out, u.Tile+" "+u.Kind+" "+u.Program)
		}
		return out
	}
	alerts := func(who ...xbindtest.Header) (out []string, dismiss map[string]string) {
		t.Helper()
		var list struct {
			Alerts []struct{ Kind, Tile, Message, Dismiss string }
		}
		d.Must(t, "GET", "/api/xbin/alerts", nil, 200, who...).Decode(t, &list)
		dismiss = map[string]string{}
		for _, a := range list.Alerts {
			if a.Kind == "kernel-use" {
				out = append(out, a.Message)
				dismiss[a.Message] = a.Dismiss
			}
		}
		slices.Sort(out)
		return out, dismiss
	}
	const told = ". From the next release on a backend may not. Why, and what to do: /docs/changes/2026-12-30-kernel-interfaces.md"
	ring, cipher := asks+" uses io_uring"+told, asks+" uses AF_ALG sockets"+told
	both := []string{cipher, ring}

	if got := uses(); len(got) != 0 {
		t.Fatalf("before anything ran: %q", got)
	}
	// nobody is told of what does without: Node as a tile, Node started by one
	if got := call(node, "/"); !strings.HasPrefix(got, "node ") {
		t.Fatalf("the Node tile: %s", got)
	} else if got == "node 0 rings" {
		t.Log("this Node sets up no ring here: it says nothing about being left alone")
	}
	if got := call(quiet, "/do?what=node"); got != "<nil>" {
		t.Fatalf("Node, started by a tile: %s", got)
	}
	// each call goes on (what the kernel itself refuses here, it refuses)
	for what, plain := range map[string]error{"ring": hostRing(), "cipher": hostCipher()} {
		if got := call(asks, "/do?what="+what); got != fmt.Sprint(plain) {
			t.Fatalf("a %s: %s, without a sandbox: %v", what, got, plain)
		}
	}
	xbindtest.Eventually(t, time.Minute, "both uses are known", func() (bool, string) {
		got := uses()
		return slices.Equal(got, []string{asks + " af_alg backend", asks + " io_uring backend"}), fmt.Sprintf("%q", got)
	})
	for i := 0; i < 5; i++ { // (known, and not told again)
		call(asks, "/do?what=ring")
	}
	alice, bob := as("alice"), as("bob")
	for who, h := range map[string][]xbindtest.Header{"an admin": nil, "the tile's owner": {alice}} {
		if got, _ := alerts(h...); !slices.Equal(got, both) {
			t.Errorf("%s is told %q, want %q", who, got, both)
		}
	}
	if got, _ := alerts(bob); len(got) != 0 {
		t.Errorf("a reader is told %q", got)
	}
	doctor := func() string {
		t.Helper()
		cmd := exec.Command(filepath.Join(a.Bin, "bx"), "doctor")
		cmd.Dir, cmd.Env = d.WS, append(os.Environ(), "XBIN_URL="+d.URL, "XBIN_TOKEN="+d.Token())
		out, _ := cmd.CombinedOutput() // (it fails when there is a problem)
		return string(out)
	}
	if out := doctor(); !strings.Contains(out, "✗ "+ring) || !strings.Contains(out, "✗ "+cipher) {
		t.Errorf("bx doctor:\n%s", out)
	}
	_, dismiss := alerts(alice)
	d.Must(t, "POST", "/api/xbin"+dismiss[cipher], nil, 204, alice)
	if out := doctor(); !strings.Contains(out, "✗ "+ring) || !strings.Contains(out, "- (dismissed) "+cipher) {
		t.Errorf("bx doctor, once she knows of one:\n%s", out)
	}
	if got, _ := alerts(); !slices.Equal(got, []string{ring}) {
		t.Errorf("once its owner said she knows, an admin is told %q", got)
	}

	// a restart: it is known before the tile runs, and not said again when it does
	d.Restart(t)
	alice = as("alice")
	if got, _ := alerts(alice); !slices.Equal(got, []string{ring}) {
		t.Errorf("after a restart: %q", got)
	}
	call(asks, "/do?what=cipher")
	call(asks, "/do?what=ring")
	call(asks, "/do?what=namespace")
	xbindtest.Eventually(t, time.Minute, "the third use is known", func() (bool, string) {
		got := uses()
		return len(got) == 3, fmt.Sprintf("%q", got)
	})
	if got, _ := alerts(); len(got) != 2 || !strings.HasPrefix(got[1], asks+" uses user namespaces.") {
		t.Errorf("after a restart and one more: %q", got)
	}
	// (a use is listed a moment before the log has it; whatever the log says
	// once too often, it says before the third)
	var log string
	xbindtest.Eventually(t, time.Minute, "the log has the third use", func() (bool, string) {
		b, err := os.ReadFile(d.LogPath())
		log = string(b)
		return strings.Contains(log, "component="+asks+` interface="user namespaces"`), fmt.Sprintf("not in %d bytes (%v)", len(b), err)
	})
	if n := strings.Count(log, "uses a kernel interface that the next release refuses"); n != 3 {
		t.Errorf("the log says it %d times, want once for each of the three", n)
	}
	for _, tile := range []string{node, quiet} {
		if strings.Contains(log, "component="+tile+" interface=") {
			t.Errorf("the log tells of %s", tile)
		}
	}
}

// hostRing and hostCipher are what this machine's kernel answers the calls
// without any filter of xbind's: nil, or an error it may have of its own (a
// module that isn't there, kernel.io_uring_disabled).
func hostRing() error {
	var params [120]byte
	fd, _, e := unix.Syscall(unix.SYS_IO_URING_SETUP, 8, uintptr(unsafe.Pointer(&params)), 0)
	if e != 0 {
		return e
	}
	unix.Close(int(fd))
	return nil
}

func hostCipher() error {
	fd, err := unix.Socket(unix.AF_ALG, unix.SOCK_SEQPACKET, 0)
	if err != nil {
		return err
	}
	unix.Close(fd)
	return nil
}
