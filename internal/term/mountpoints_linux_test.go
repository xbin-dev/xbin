//go:build linux && integration

// Run with: go test -tags=integration -run '^TestTermMountPoints' ./internal/term/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs from `make rootfs`); skips otherwise.
package term

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// covers WP-2b — a real terminal on the shipped rootfs starts with its mount
// points never followed through its persistent layer: the SDK's /opt bind,
// /proc and the rest work, a mount point through the image's own absolute
// /var/run → /run lands inside the sandbox, and a symlink the layer holds
// where a mount point goes (/opt → a host dir, /proc) fails the start with
// the path and the reset hint, makes nothing on the host and doesn't wedge;
// a reset clears it.
func TestTermMountPoints(t *testing.T) {
	rootfs := layerRootfs(t)
	if fi, err := os.Lstat(filepath.Join(rootfs, "var", "run")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Skip("this rootfs doesn't ship /var/run as a symlink")
	}
	root, host := t.TempDir(), t.TempDir()
	sdk, outside := filepath.Join(host, "sdk"), filepath.Join(host, "outside")
	for _, d := range []string{filepath.Join(root, "apps", "x"), sdk, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sdk, "go.mod"), []byte("module sdk-marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	confine.Configure(rootfs)
	t.Cleanup(func() {
		_ = confine.RemoveAll(context.Background(), root)
		confine.Configure("")
	})
	m := NewManager(root, nil)
	m.Isolate, m.Rootfs = true, rootfs
	m.ExtraBinds = []sandbox.Bind{
		{Src: sdk, Dst: "/opt/xbin/sdk", RO: true},     // where an install binds it
		{Src: sdk, Dst: "/var/run/xbin-sdk", RO: true}, // through the image's /var/run → /run
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.ServeWS(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true})))
	}))
	t.Cleanup(srv.Close)

	script := "cat /opt/xbin/sdk/go.mod /run/xbin-sdk/go.mod; test -r /proc/self/status && echo PROC-''OK; echo DONE-''MARK; exit\n"
	out, ended := termRun(t, srv.URL, "apps/x", script, "DONE-MARK")
	if ended || strings.Count(out, "module sdk-marker") < 2 || !strings.Contains(out, "PROC-OK") {
		t.Fatalf("a terminal on the rootfs (ended early %v):\n%s", ended, out)
	}
	waitNoSessions(t, m)

	upper := filepath.Join(root, ".xbin", "term", termKey("apps/x"), "upper")
	for _, c := range []struct{ plant, want string }{
		{"opt", "nested mount point /opt: a symlink is in the way (" + termRootHint + ")"},
		{"proc", "nested mount point /proc: a symlink is in the way (" + termRootHint + ")"},
	} {
		// the first session made /opt/xbin/sdk in the layer: the plant replaces it
		if err := os.RemoveAll(filepath.Join(upper, c.plant)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(upper, c.plant)); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		out, ended := termRun(t, srv.URL, "apps/x", "echo NEVER-''HERE\n", "NEVER-HERE")
		if !ended || !strings.Contains(out, c.want) {
			t.Errorf("planted /%s: ended %v, want %q in\n%s", c.plant, ended, c.want, out)
		}
		if d := time.Since(start); d > 30*time.Second {
			t.Errorf("planted /%s: the refusal took %v", c.plant, d)
		}
		if ents, _ := os.ReadDir(outside); len(ents) != 0 {
			t.Fatalf("planted /%s: made %v on the host where it points", c.plant, ents)
		}
		waitNoSessions(t, m)
		if err := os.Remove(filepath.Join(upper, c.plant)); err != nil {
			t.Fatal(err)
		}
	}

	// the reset the refusal names clears what the layer holds
	if err := os.Symlink(outside, filepath.Join(upper, "opt")); err != nil {
		t.Fatal(err)
	}
	if err := m.ResetEnv("apps/x"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if out, ended := termRun(t, srv.URL, "apps/x", script, "DONE-MARK"); ended || !strings.Contains(out, "module sdk-marker") {
		t.Fatalf("after the reset (ended early %v):\n%s", ended, out)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("made %v on the host", ents)
	}
}

// termRun opens a terminal on rel, types script and reads until the output
// holds marker (false) or the session ends first (true), with what it saw.
func termRun(t *testing.T, url, rel, script, marker string) (string, bool) {
	t.Helper()
	c, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+"/ws/term?net=none&cwd="+rel, nil)
	if err != nil {
		body := ""
		if resp != nil {
			b := make([]byte, 512)
			n, _ := resp.Body.Read(b)
			body = string(b[:n])
		}
		t.Fatalf("open a terminal: %v %s", err, body)
	}
	defer c.Close()
	if err := c.WriteMessage(websocket.BinaryMessage, []byte(script)); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for !strings.Contains(out.String(), marker) {
		_ = c.SetReadDeadline(time.Now().Add(60 * time.Second))
		mt, b, err := c.ReadMessage()
		if err != nil {
			if ne, ok := err.(interface{ Timeout() bool }); ok && ne.Timeout() {
				t.Fatalf("no %s and no end in 60s (wedged?):\n%s", marker, out.String())
			}
			return out.String(), true // closed
		}
		if mt == websocket.BinaryMessage {
			out.Write(b)
			continue
		}
		var ctl map[string]any
		if json.Unmarshal(b, &ctl) == nil && ctl["op"] == "exit" {
			return out.String(), true
		}
	}
	return out.String(), false
}

// waitNoSessions waits for every session to be gone (the layer is free).
func waitNoSessions(t *testing.T, m *Manager) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); len(m.List()) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			// what each is waiting on: the manager's goroutines, and the
			// processes under this one
			var stacks bytes.Buffer
			_ = pprof.Lookup("goroutine").WriteTo(&stacks, 1)
			tree, _ := exec.Command("ps", "-o", "pid,ppid,stat,etimes,cmd", "--forest", "-g", strconv.Itoa(os.Getpid())).CombinedOutput()
			for _, s := range m.sorted() {
				t.Logf("session %s: pid %d, pty closed %v; its process tree, with what each waits on:\n%s", s.ID, s.cmd.Process.Pid, s.pty == nil, procTree(s.cmd.Process.Pid))
			}
			t.Fatalf("sessions left: %v\nprocesses:\n%s\ngoroutines:\n%s", m.List(), tree, stacks.String())
		}
	}
}

// procTree is pid and its descendants (by /proc's ppid links), one line
// each: pid, state, wait channel, command line — what a session that would
// not end was stuck on (its sandbox's processes are in groups of their
// own, which ps -g doesn't list).
func procTree(pid int) string {
	kids := map[int][]int{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		p, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
		if len(f) > 1 {
			pp, _ := strconv.Atoi(f[1])
			kids[pp] = append(kids[pp], p)
		}
	}
	var out strings.Builder
	var walk func(int, string)
	walk = func(p int, indent string) {
		st, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", p))
		state := "?"
		if i := bytes.LastIndexByte(st, ')'); i > 0 && i+2 < len(st) {
			state = string(st[i+2])
		}
		wchan, _ := os.ReadFile(fmt.Sprintf("/proc/%d/wchan", p))
		cl, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", p))
		fmt.Fprintf(&out, "%s%d %s %s %.120s\n", indent, p, state, wchan, bytes.ReplaceAll(cl, []byte{0}, []byte{' '}))
		for _, k := range kids[p] {
			walk(k, indent+"  ")
		}
	}
	walk(pid, "  ")
	return out.String()
}

// covers the WP-2b regressions, on the shipped rootfs: an operator's homes/
// symlink in the workspace — to a dir inside it, or to another disk — no
// longer fails every terminal's start, and $HOME is the user's real home
// on the host; and a GPU-style file bind at /usr/bin/nvidia-smi starts over
// a layer whose apt-installed nvidia-smi is a Debian alternatives symlink,
// shows the host's tool, and leaves the layer's link as it was.
func TestTermMountPointsHostLinks(t *testing.T) {
	rootfs := layerRootfs(t)
	root, disk, host := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	smi := filepath.Join(host, "nvidia-smi")
	if err := os.WriteFile(smi, []byte("host-smi-marker\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	confine.Configure(rootfs)
	t.Cleanup(func() {
		_ = confine.RemoveAll(context.Background(), root)
		confine.Configure("")
	})
	m := NewManager(root, nil)
	m.Isolate, m.Rootfs = true, rootfs
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.ServeWS(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true})))
	}))
	t.Cleanup(srv.Close)
	key := HomeKey(auth.Principal{Owner: true})

	for _, c := range []struct{ name, target, real string }{
		{"in the workspace", ".homes", filepath.Join(root, ".homes")},
		{"to another disk", filepath.Join(disk, "homes"), filepath.Join(disk, "homes")},
	} {
		_ = os.Remove(filepath.Join(root, "homes"))
		if err := os.MkdirAll(c.real, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(c.target, filepath.Join(root, "homes")); err != nil {
			t.Fatal(err)
		}
		script := "cd && echo home-''ok > f && cat \"$HOME/f\" && echo DONE-''MARK; exit\n"
		out, ended := termRun(t, srv.URL, "apps/x", script, "DONE-MARK")
		if ended || !strings.Contains(out, "home-ok") {
			t.Fatalf("homes → %s: the terminal (ended early %v):\n%s", c.name, ended, out)
		}
		if b, err := os.ReadFile(filepath.Join(c.real, key, "f")); err != nil || string(b) != "home-ok\n" {
			t.Errorf("homes → %s: $HOME/f on the host = %q, %v", c.name, b, err)
		}
		waitNoSessions(t, m)
	}

	// the GPU's nvidia-smi bind over the layer's alternatives link
	m.ExtraBinds = []sandbox.Bind{{Src: smi, Dst: "/usr/bin/nvidia-smi", RO: true}} // as gpu.Binds
	upper := filepath.Join(root, ".xbin", "term", termKey("apps/x"), "upper")
	layerSmi := filepath.Join(upper, "usr", "lib", "nvidia", "current", "nvidia-smi")
	for _, d := range []string{filepath.Join(upper, "usr", "bin"), filepath.Join(upper, "etc", "alternatives"), filepath.Dir(layerSmi)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(layerSmi, []byte("layer-smi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"usr/bin/nvidia-smi":          "/etc/alternatives/nvidia-smi",
		"etc/alternatives/nvidia-smi": "/usr/lib/nvidia/current/nvidia-smi",
	} {
		if err := os.Symlink(target, filepath.Join(upper, link)); err != nil {
			t.Fatal(err)
		}
	}
	out, ended := termRun(t, srv.URL, "apps/x", "cat /usr/bin/nvidia-smi; echo DONE-''MARK; exit\n", "DONE-MARK")
	if ended || !strings.Contains(out, "host-smi-marker") {
		t.Fatalf("a GPU bind over the layer's nvidia-smi link (ended early %v):\n%s", ended, out)
	}
	waitNoSessions(t, m)
	if got, err := os.Readlink(filepath.Join(upper, "usr", "bin", "nvidia-smi")); err != nil || got != "/etc/alternatives/nvidia-smi" {
		t.Errorf("the layer's nvidia-smi link is now %q (%v)", got, err)
	}
	if b, _ := os.ReadFile(layerSmi); string(b) != "layer-smi\n" {
		t.Errorf("the layer's own nvidia-smi = %q", b)
	}
}

// covers the confirm review's item 8 — one person's home linked to another
// disk works, as it did when a home was mounted by its path (v0.3.79):
// homes/<key> is the operator's symlink to a directory elsewhere, and a
// terminal's $HOME is that directory. homes/ holds only what xbind and the
// operator make — it is masked in every sandbox — so the link there is
// theirs and is followed; a home was refused there ("a symlink is in the
// way") since the bind fixes, which follow nothing a sandbox could have
// made. With the sandbox's users mapped to a sub-uid range and to xbind's
// uid alone.
func TestTermHomeLinkedToAnotherDisk(t *testing.T) {
	rootfs := layerRootfs(t)
	for _, mode := range []string{"sub-uids", "single-uid"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "single-uid" {
				t.Setenv("PATH", t.TempDir()) // no newuidmap: the 1:1 map
			}
			if ranged, why := sandbox.IDMapStatus(os.Getuid(), os.Getgid()); ranged != (mode == "sub-uids") {
				t.Skipf("this host can't run the %s half: %s", mode, why)
			}
			root, disk := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
				t.Fatal(err)
			}
			confine.Configure(rootfs)
			t.Cleanup(func() {
				_ = confine.RemoveAll(context.Background(), root) // bind-ok: the test's own workspace
				confine.Configure("")
			})
			m := NewManager(root, nil)
			m.Isolate, m.Rootfs = true, rootfs
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				m.ServeWS(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true})))
			}))
			t.Cleanup(srv.Close)
			key := HomeKey(auth.Principal{Owner: true})
			elsewhere := filepath.Join(disk, "home-of-"+key)
			for _, d := range []string{elsewhere, filepath.Join(root, "homes")} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(elsewhere, filepath.Join(root, "homes", key)); err != nil {
				t.Fatal(err)
			}
			script := "cd && echo home-''ok > f && cat \"$HOME/f\" && echo DONE-''MARK; exit\n"
			out, ended := termRun(t, srv.URL, "apps/x", script, "DONE-MARK")
			if ended || !strings.Contains(out, "home-ok") {
				t.Fatalf("a home linked to another disk: the terminal (ended early %v):\n%s", ended, out)
			}
			if b, err := os.ReadFile(filepath.Join(elsewhere, "f")); err != nil || string(b) != "home-ok\n" {
				t.Errorf("$HOME/f on the other disk = %q, %v", b, err)
			}
			if fi, err := os.Lstat(filepath.Join(root, "homes", key)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the operator's link at homes/%s is now %v (%v)", key, fi, err)
			}
			waitNoSessions(t, m)
		})
	}
}
