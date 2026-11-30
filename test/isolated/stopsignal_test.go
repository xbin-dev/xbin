//go:build linux && integration

package isolated

// stopsignal_test.go — D274: what a tile and a terminal keep when xbind's
// service stops. systemd's default stop of a unit (KillMode=control-group)
// sends SIGTERM to every process of it at once: xbind, each backend, each
// terminal, and the FUSE servers under them — the sandboxes' roots
// (fuse-overlayfs) and the tiles' encrypted volumes (gocryptfs). xbin's
// unit stops with KillMode=mixed since D274 (SIGTERM to xbind alone), but a
// unit written before, or by hand, still stops the old way; these stop
// xbind both ways (xbindtest's StopAll, StopMixed) and look at the next
// start.
//
//	set -a; eval "$(sed -n 's/^export \([A-Z_]*\) := \(.*\)$/\1=\2/p' .dev.mk | grep -v ^PATH)"; set +a
//	go test -tags=integration -count=1 -v -run '^TestStop' ./test/isolated/

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// stopSaverSource is a backend that saves on SIGTERM, as a careful one
// does: 300 ms later (a request it still finishes) it reads a file of its
// root it never read before, appends a line to a file of its encrypted
// filesystem resource and fsyncs it. /arm names the line and writes the
// file a reader in xbind's namespace then holds open across the stop.
const stopSaverSource = `package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

func main() {
	files := os.Getenv("XBIN_RES_FILES")
	var mu sync.Mutex
	tag := ""
	mux := http.NewServeMux()
	mux.HandleFunc("GET /arm", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tag = r.URL.Query().Get("tag")
		mu.Unlock()
		fmt.Fprintf(w, "armed %v", os.WriteFile(filepath.Join(files, "held"), []byte("held"), 0o644))
	})
	mux.HandleFunc("GET /check", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(filepath.Join(files, "saved"))
		fmt.Fprintf(w, "saved %q %v", b, err)
	})
	ln, err := net.Listen("unix", os.Getenv("XBIN_SOCKET"))
	if err != nil {
		fmt.Println("listen:", err)
		os.Exit(1)
	}
	go http.Serve(ln, mux)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	<-sig
	time.Sleep(300 * time.Millisecond)
	_, rerr := os.ReadFile("/etc/os-release")
	mu.Lock()
	line := fmt.Sprintf("%s root=%v\n", tag, rerr == nil)
	mu.Unlock()
	f, err := os.OpenFile(filepath.Join(files, "saved"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		if _, err = f.WriteString(line); err == nil {
			err = f.Sync()
		}
		f.Close()
	}
	fmt.Printf("saved on SIGTERM: %v (the root: %v)\n", err, rerr)
}
`

// stopNeedsGocryptfs skips without a gocryptfs that has -xbin-stop-fd
// (hack/gocryptfs-patches/0003): one without it ends a view at the stop
// signal, the loss these tests are about.
func stopNeedsGocryptfs(t *testing.T, a *xbindtest.Assets) {
	t.Helper()
	if a.Gocryptfs == "" {
		xbindtest.Skip(t, "no gocryptfs: a tile's resources are encrypted volumes")
	}
	if out, _ := exec.Command(a.Gocryptfs, "-hh").CombinedOutput(); !strings.Contains(string(out), "xbin-stop-fd") {
		xbindtest.Skip(t, a.Gocryptfs+" lacks -xbin-stop-fd (hack/gocryptfs-patches/0003): make helpers, or hack/build-gocryptfs.sh")
	}
}

// covers D274 — the stop signal to every process of xbind's at once (a
// unit written before D274) while a reader in xbind's own mount namespace
// holds a file of the tile's encrypted volume open (a backup reading it):
// the backend's save on SIGTERM, 300 ms in, reaches the volume, and its
// root still serves it. Through v0.3.88 gocryptfs unmounted the view on
// that signal, lazily when the open file refused it, and exited — the save
// failed with "transport endpoint is not connected" — and the root's
// fuse-overlayfs exited on it as well.
func TestStopSignalToEveryProcessKeepsATilesSave(t *testing.T) {
	a := xbindtest.Require(t)
	stopNeedsGocryptfs(t, a)
	d := xbindtest.Start(t, a, xbindtest.Options{Env: []string{"XBIN_VAULT_PASSPHRASE=stopsignal-test"}})
	const tile = "apps/saver"
	if err := d.WriteFiles(tile, map[string]string{
		"go.mod":          "module saver\n\ngo 1.24\n",
		"backend/main.go": stopSaverSource,
		"scope.json":      `{"resources": {"files": {"type": "filesystem"}}}`,
	}); err != nil {
		t.Fatal(err)
	}
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"runtime": "go", "uses": [{"target": "res:apps/saver/files", "role": "writer"}]}`})
	d.WaitComponent(t, tile)
	xbindtest.Eventually(t, 3*time.Minute, "the backend arms", func() (bool, string) {
		r := d.Call(t, "GET", "/api/"+tile+"/arm?tag=one", nil)
		return r.Status == 200 && r.String() == "armed <nil>", r.String()
	})
	held, err := os.Open(filepath.Join(d.WS, ".xbin", "resenc", "apps~saver", "files", "held"))
	if err != nil {
		t.Fatalf("the view's file, from xbind's namespace: %v", err)
	}
	d.StopAll(t)
	held.Close()

	d.Boot(t)
	var r xbindtest.Resp
	xbindtest.Eventually(t, 3*time.Minute, "the backend answers again", func() (bool, string) {
		r = d.Call(t, "GET", "/api/"+tile+"/check", nil)
		return r.Status == 200, r.String()
	})
	if !strings.Contains(r.String(), `"one root=true\n"`) {
		t.Fatalf("what the backend saved at the stop: %s (want the line, and its root read)", r)
	}
}

// covers D274 — the unit's stop since D274 (KillMode=mixed): SIGTERM to
// xbind alone, SIGKILL to what is left the moment it exits. xbind hangs up
// every terminal while it runs and waits for them (HangUpTerminals), so
// what a shell does on its way out — an EXIT trap that takes 300 ms, its
// history — reaches a home that is not encrypted too; such a terminal was
// hung up only by xbind's exit closing its PTY, and the SIGKILL right after
// cut it short.
func TestStopMixedKeepsATerminalsHangup(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{})
	ehTiles(t, d, "apps/ws")
	d.WaitComponent(t, "apps/ws")
	s := w2OpenTerm(t, d, "apps/ws", xbindtest.H("X-None", ""))
	// what it does on its way out takes a moment, as a program's save does
	if out, rc := s.run(t, `trap 'sleep 0.3; echo kept-on-the-way-out > ~/on-exit' EXIT; history -s typed-before-the-stop; rm -f ~/on-exit`, time.Minute); rc != 0 {
		t.Fatalf("the session: %d %s", rc, out)
	}
	d.StopMixed(t)

	d.Boot(t)
	out, rc := d.RunInSession(t, "apps/ws", "cat ~/on-exit; grep -c typed-before-the-stop ~/.bash_history")
	if rc != 0 || !strings.Contains(out, "kept-on-the-way-out") || !strings.HasSuffix(strings.TrimSpace(out), "1") {
		t.Fatalf("what the shell wrote on its way out (exit %d):\n%s", rc, out)
	}
}

// covers D273 end to end, and D274 — an encrypted home's terminal when the
// stop signal reaches every process of xbind's at once: the shell's EXIT
// trap and history are in the home at the next start.
func TestStopSignalToEveryProcessKeepsAnEncryptedHomesHangup(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	ehNeed(t, d)
	ehTiles(t, d, "apps/hers")
	d.AddUser(t, "alice", "pw-alice-3e7d10", "user", map[string]string{"apps/hers": "terminal"})
	ehOwn(t, d, map[string]string{"apps/hers": "user:alice"})
	alice := xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-3e7d10"))
	s := w2OpenTerm(t, d, "apps/hers", alice)
	if out, rc := s.run(t, `trap 'echo kept-on-the-way-out > ~/on-exit' EXIT; history -s typed-before-the-stop; rm -f ~/on-exit; echo HOME=$HOME`, time.Minute); rc != 0 {
		t.Fatalf("the session: %d %s", rc, out)
	}
	ehSaid(t, s, "stored encrypted on this host")
	d.StopAll(t)

	d.Boot(t)
	alice = xbindtest.H("Authorization", "Bearer "+d.Login(t, "alice", "pw-alice-3e7d10"))
	out, rc := d.RunInSession(t, "apps/hers", "cat ~/on-exit; grep -c typed-before-the-stop ~/.bash_history", alice)
	if rc != 0 || !strings.Contains(out, "kept-on-the-way-out") || !strings.HasSuffix(strings.TrimSpace(out), "1") {
		t.Fatalf("what the shell wrote on its way out (exit %d):\n%s", rc, out)
	}
}
