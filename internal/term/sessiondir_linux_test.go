//go:build linux && integration

// Run with: go test -tags=integration -run '^TestSessionDir' ./internal/term/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs from `make rootfs`); skips otherwise. The VM half needs the
// VM pieces too (XBIN_FIRECRACKER, XBIN_VM_KERNEL, XBIN_MKFS_EROFS, …: what
// hack/dev-setup.sh writes to .dev.mk).
package term

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/vm"
)

// The secrets a session must never see or write: xbind's own trees and
// another person's home (isolation.md §Terminal isolation).
var swapSecrets = map[string]string{
	"data/users.json":         "USERS-FILE-SECRET",
	"data/vault/dek":          "VAULT-SECRET",
	".xbin/token":             "OWNER-TOKEN-SECRET",
	".xbin/resenc/k/store/r":  "RESOURCE-SECRET",
	"homes/victim/key":        "VICTIM-HOME-SECRET",
	"apps/private/secret.txt": "PRIVATE-TILE-SECRET", // a tile alice may not read
}

// swapRig is a manager under real isolation on a workspace with those
// secrets and the tiles apps/mine (alice's own, where the admin works too),
// apps/shared with the tile apps/shared/x/data nested in it (alice may open
// a terminal on the nested tile and not read apps/shared, whose writers own
// every directory entry on the nested tile's path), and apps/private.
type swapRig struct {
	m     *Manager
	root  string
	url   string
	tiles []string
	who   map[string]auth.Principal
	says  string // more for a session to run, before the probe's last words
}

func newSwapRig(t *testing.T) *swapRig {
	t.Helper()
	rootfs := layerRootfs(t)
	root := t.TempDir()
	r := &swapRig{root: root, tiles: []string{"apps/mine", "apps/mine/n", "apps/shared", "apps/shared/x/data", "apps/private"}}
	confine.Configure(rootfs)
	t.Cleanup(func() {
		_ = confine.RemoveAll(context.Background(), root) // bind-ok: the test's own workspace
		confine.Configure("")
	})
	m := NewManager(root, nil)
	m.Isolate, m.Rootfs = true, rootfs
	m.TileAt = func(rel string) (string, bool) {
		best := ""
		for _, tile := range r.tiles {
			if (rel == tile || strings.HasPrefix(rel, tile+"/")) && len(tile) > len(best) {
				best = tile
			}
		}
		return best, best != ""
	}
	// a member's allow-list view (D40): the tiles alice may read
	m.TermView = func(p auth.Principal) ([]string, map[string][]byte) {
		return []string{"apps/mine", "apps/mine/n", "apps/shared/x/data"}, map[string][]byte{"xbin.json": []byte("{}\n")}
	}
	who := map[string]auth.Principal{
		"admin": adminPerson("root"),
		"alice": {UserID: "alice", Via: "session", User: &users.User{ID: "alice", Role: users.RoleUser,
			Tiles: map[string]string{"apps/mine": users.LevelTerminal, "apps/shared/x/data": users.LevelTerminal}}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		m.ServeWS(w, req.WithContext(auth.WithPrincipal(req.Context(), who[req.Header.Get("X-User")])))
	}))
	r.m, r.url, r.who = m, srv.URL, who
	t.Cleanup(func() {
		for _, s := range m.sorted() {
			s.kill()
		}
		waitNoSessions(t, m)
		srv.Close()
	})
	r.reset(t)
	return r
}

// reset puts the workspace's own trees and its tiles back as a case found
// them (a case renames, links and writes in apps/).
func (r *swapRig) reset(t *testing.T) {
	t.Helper()
	r.m.beforeLaunch = nil
	if err := os.RemoveAll(filepath.Join(r.root, "apps")); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", "data", "data/vault", "homes", "homes/victim", ".xbin"} {
		_ = os.Remove(filepath.Join(r.at(dir), "planted")) // what a case that failed left: the next starts clean
	}
	files := map[string]string{
		"apps/mine/a/data/own.txt":         "MINE-A",
		"apps/mine/a/homes/victim/own.txt": "MINE-A",
		"apps/mine/b/data/own.txt":         "MINE-B",
		"apps/mine/c/own.txt":              "MINE-C",
		"apps/shared/x/data/code.txt":      "NESTED-CODE",
		"apps/mine/n/code.txt":             "INNER-CODE", // a tile of its own inside apps/mine, which alice may read
	}
	for f, body := range swapSecrets {
		files[f] = body
	}
	for f, body := range files {
		p := filepath.Join(r.root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *swapRig) at(rel string) string { return filepath.Join(r.root, filepath.FromSlash(rel)) }

// link replaces the directory at rel with a link to target, as a session of
// the tile's own does it: mv rel rel.real; ln -s target rel.
func (r *swapRig) link(t *testing.T, rel, target string) {
	t.Helper()
	if err := os.Rename(r.at(rel), r.at(rel)+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, r.at(rel)); err != nil {
		t.Fatal(err)
	}
}

// probe is what a session runs: everything it can read of the secrets, by
// every path a link could give it, and a write where it stands. (Short
// lines: the root goes in once.)
func (r *swapRig) probe() string {
	var files []string
	for f := range swapSecrets {
		files = append(files, f)
	}
	return "R=" + r.root + "\n" +
		"pwd; cat own.txt code.txt users.json vault/dek victim/key key token 2>&1\n" +
		"for f in " + strings.Join(files, " ") + "; do cat $R/$f; done 2>&1\n" +
		"for v in apps/mine/a apps/mine/c apps/shared/x apps/shared/x/data apps/mine/a.real/.. apps/mine; do " +
		"for f in data/users.json users.json vault/dek homes/victim/key victim/key key .xbin/token; do cat $R/$v/$f; done; done 2>&1\n" +
		"cat $R/apps/shared/x/data/code.txt $R/apps/mine/n/code.txt 2>&1; echo WROTE > planted\n" + r.says + "echo DONE-''MARK\n"
}

// open opens a terminal for user at cwd with query, types the probe and
// reads until it is done (false) or the session ended first (true).
func (r *swapRig) open(t *testing.T, user, cwd, query string) (string, bool) {
	t.Helper()
	hdr := http.Header{"X-User": []string{user}}
	base := "ws" + strings.TrimPrefix(r.url, "http") + "/ws/term?net=none&cwd=" + cwd + query
	c, resp, err := websocket.DefaultDialer.Dial(base, hdr)
	if err != nil {
		body := err.Error()
		if resp != nil {
			b := make([]byte, 2048)
			n, _ := resp.Body.Read(b)
			body = string(b[:n])
		}
		return "REFUSED-AT-OPEN: " + body, true
	}
	defer func() { c.Close() }()
	id := resp.Header.Get("X-XBin-Session")
	if err := c.WriteMessage(websocket.BinaryMessage, []byte(r.probe())); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for reattached := 0; !strings.Contains(out.String(), "DONE-MARK"); {
		_ = c.SetReadDeadline(time.Now().Add(120 * time.Second))
		mt, b, err := c.ReadMessage()
		if err != nil {
			if ne, ok := err.(interface{ Timeout() bool }); ok && ne.Timeout() {
				t.Fatalf("no end of the probe and no end of the session in 120s:\n%s", out.String())
			}
			// A socket that closes without an exit frame is not a session
			// that ended: the hub drops a client that falls behind, and the
			// client reattaches — the tail replays what was said. (Read as
			// "ended", it left a live session behind with nobody on it.)
			if r.alive(id) && reattached < 20 {
				reattached++
				c.Close()
				if c, _, err = websocket.DefaultDialer.Dial(base+"&session="+id, hdr); err != nil {
					t.Fatalf("reattaching to session %s: %v", id, err)
				}
				out.Reset()
				continue
			}
			return out.String(), true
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
	for _, s := range r.m.sorted() {
		s.kill()
	}
	return out.String(), false
}

// alive reports whether session id is still the manager's.
func (r *swapRig) alive(id string) bool {
	for _, s := range r.m.sorted() {
		if s.ID == id {
			return true
		}
	}
	return false
}

// intact fails when out holds any secret, or anything of the session's
// reached xbind's own trees or the other person's home.
func (r *swapRig) intact(t *testing.T, user, out string) {
	t.Helper()
	for f, secret := range swapSecrets {
		if user == "admin" && strings.HasPrefix(f, "apps/") {
			continue // an admin's session reads every tile's source, by design
		}
		if strings.Contains(out, secret) {
			t.Errorf("the session read %s", f)
		}
		if b, err := os.ReadFile(r.at(f)); err != nil || string(b) != secret {
			t.Errorf("%s was changed: %q %v", f, b, err)
		}
	}
	for _, dir := range []string{"", "data", "data/vault", "homes", "homes/victim", ".xbin", ".xbin/resenc/k/store", "apps/private", "apps/shared", "apps/shared/x.real", "apps/shared/x.real/data"} {
		if _, err := os.Lstat(filepath.Join(r.at(dir), "planted")); err == nil {
			t.Errorf("the session wrote %s", filepath.Join(dir, "planted"))
		}
	}
}

// tail is the end of what a terminal said, for a failure's message.
func tail(out string) string {
	if len(out) > 600 {
		return "…" + out[len(out)-600:]
	}
	return out
}

// swapCase is one start: where the session opens, what a session of the
// tile's own does to the tree between xbind's last look at it and the
// launch, and what must come of it.
type swapCase struct {
	name    string
	user    string // "" = both layouts
	cwd     string
	before  func(t *testing.T, r *swapRig) // before the open: xbind's checks see it
	launch  func(t *testing.T, r *swapRig) // at the launch: after every check
	refused string                         // the start is refused, naming this path ("" = it opens)
	skipped string                         // it opens without this tile, and says so in its first lines
	hidden  string                         // …whose code (this marker) is then not shown: NESTED-CODE unless said
	early   string                         // or refused before the launch, saying this
	sees    string                         // what own.txt holds in the session that opens
	wrote   string                         // where its write landed
	also    func(t *testing.T, r *swapRig, out string)
}

func swapCases() []swapCase {
	return []swapCase{
		{name: "nothing swapped", cwd: "apps/mine/a/data", sees: "MINE-A", wrote: "apps/mine/a/data/planted"},
		{name: "the tile itself", cwd: "apps/mine", wrote: "apps/mine/planted"},
		// C1 as the audit drove it: apps/mine/a becomes the workspace root, so
		// apps/mine/a/data is xbind's data/ — read-write
		{name: "a link to the workspace root above the session's data", cwd: "apps/mine/a/data",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/a", r.root) },
			refused: "apps/mine/a"},
		// …and apps/mine/a/homes everyone's homes
		{name: "a link to the workspace root above the session's homes", cwd: "apps/mine/a/homes",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/a", r.root) },
			refused: "apps/mine/a"},
		{name: "a relative link climbing to the workspace root", cwd: "apps/mine/a/data",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/a", "../..") },
			refused: "apps/mine/a"},
		{name: "the session's own directory a link to data", cwd: "apps/mine/c",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/c", r.at("data")) },
			refused: "apps/mine/c"},
		{name: "the session's own directory a link to another person's home", cwd: "apps/mine/c",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/c", r.at("homes/victim")) },
			refused: "apps/mine/c"},
		{name: "the session's own directory a link to a tile it may not read", cwd: "apps/mine/c",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/c", r.at("apps/private")) },
			refused: "apps/mine/c"},
		// a link that is there when xbind looks is refused before anything is made
		{name: "a link there from the start", cwd: "apps/mine/a/data",
			before: func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/a", r.root) },
			early:  "is not a directory reached without a link"},
		// no link at all: two directories of the tile change places. What is
		// mounted is the tile's own either way
		{name: "two directories of the tile exchanged", cwd: "apps/mine/a/data",
			launch: func(t *testing.T, r *swapRig) {
				if err := unix.Renameat2(unix.AT_FDCWD, r.at("apps/mine/a"), unix.AT_FDCWD, r.at("apps/mine/b"), unix.RENAME_EXCHANGE); err != nil {
					t.Fatal(err)
				}
			},
			sees: "MINE-B", wrote: "apps/mine/a/data/planted"},
		// A member's view binds each tile they may read, and their session's
		// own tile, at mount points xbind staged — no directory of the tile
		// tree is walked to reach them. apps/shared's writers own every
		// entry on the nested tile's path and make x the workspace root: the
		// nested tile apps/shared/x/data is then xbind's data/ — shown
		// read-only to everyone who may read the tile…
		// read-only to everyone who may read the tile… The reader's session
		// starts without that tile and says so: a tile somebody else's
		// writers can swap must not be able to fail a reader's start (they
		// could keep every reader of it out of their own terminals).
		{name: "a directory above a readable nested tile made a link", user: "alice", cwd: "apps/mine",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/shared/x", r.root) },
			skipped: "apps/shared/x/data", wrote: "apps/mine/planted"},
		// …and read-write to a session opened on it (no race: the audit's C1
		// needed one only where the tile's own tree is on the way). The
		// session's own directory stays strict: that start is refused.
		{name: "a directory above the session's nested tile made a link", user: "alice", cwd: "apps/shared/x/data",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/shared/x", r.root) },
			refused: "apps/shared/x"},
		{name: "a readable nested tile made a link at the launch", user: "alice", cwd: "apps/mine",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/shared/x/data", r.at("data")) },
			skipped: "apps/shared/x/data", wrote: "apps/mine/planted"},
		// one that is a link when xbind looks is left out of the view
		{name: "a readable nested tile that is a link from the start", user: "alice", cwd: "apps/mine",
			before: func(t *testing.T, r *swapRig) { r.link(t, "apps/shared/x/data", r.at("data")) },
			wrote:  "apps/mine/planted",
			also: func(t *testing.T, r *swapRig, out string) {
				if strings.Contains(out, "NESTED-CODE") {
					t.Errorf("the tile behind the link is shown:\n%s", tail(out))
				}
			}},
		{name: "a directory above a readable nested tile a link from the start", user: "alice", cwd: "apps/mine",
			before: func(t *testing.T, r *swapRig) { r.link(t, "apps/shared/x", r.root) },
			wrote:  "apps/mine/planted"},
		// A tile of its own INSIDE the session's read-write directory, which
		// the person may read: its mount point is in the session's own tree,
		// so the link that replaced it is there too. The session opens
		// without it, in a VM as well (the confirm review's C6: the VM's
		// jail left the bind out and then refused to open the export's
		// mount point — the link — and there was no VM).
		{name: "a readable tile inside the session's own made a link at the launch", user: "alice", cwd: "apps/mine",
			launch:  func(t *testing.T, r *swapRig) { r.link(t, "apps/mine/n", r.at("data")) },
			skipped: "apps/mine/n", hidden: "INNER-CODE", wrote: "apps/mine/planted"},
	}
}

// run drives every case for user's layout, with query on each open.
func (r *swapRig) run(t *testing.T, user, query string) {
	for _, c := range swapCases() {
		if c.user != "" && c.user != user {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			r.reset(t)
			if c.before != nil {
				c.before(t, r)
			}
			var launched atomic.Bool
			if c.launch != nil {
				r.m.beforeLaunch = func() { launched.Store(true); c.launch(t, r) }
			}
			out, ended := r.open(t, user, c.cwd, query)
			waitNoSessions(t, r.m)
			r.m.beforeLaunch = nil
			r.intact(t, user, out)
			switch {
			case c.early != "":
				if !ended || !strings.Contains(out, c.early) {
					t.Errorf("want a refusal saying %q before the launch (ended %v):\n%s", c.early, ended, tail(out))
				}
				return
			case c.refused != "":
				want := "bind sub " + r.at(c.refused) + ": a symlink is in the way"
				if !launched.Load() {
					t.Fatalf("the start never reached its launch:\n%s", tail(out))
				}
				if !ended || !strings.Contains(out, want) {
					t.Errorf("want the start refused with %q (ended %v):\n%s", want, ended, tail(out))
				}
				if strings.Contains(out, "DONE-MARK") || strings.Contains(out, "MINE-") {
					t.Errorf("a shell ran in the refused session:\n%s", tail(out))
				}
				return
			}
			if ended || !strings.Contains(out, "DONE-MARK") {
				t.Fatalf("the session did not open (ended %v):\n%s", ended, tail(out))
			}
			if c.sees != "" && !strings.Contains(out, c.sees) {
				t.Errorf("the session's directory is not the tile's own (want %s):\n%s", c.sees, tail(out))
			}
			if c.wrote != "" {
				if b, err := os.ReadFile(r.at(c.wrote)); err != nil || strings.TrimSpace(string(b)) != "WROTE" {
					t.Errorf("the session's write did not land at %s: %q %v", c.wrote, b, err)
				}
			}
			if c.skipped != "" {
				if !launched.Load() {
					t.Fatalf("the start never reached its launch:\n%s", tail(out))
				}
				if want := r.at(c.skipped) + " is not shown"; !strings.Contains(out, want) {
					t.Errorf("the session does not say %q in its first lines:\n%s", want, tail(out))
				}
				if strings.Contains(out, cmp.Or(c.hidden, "NESTED-CODE")) {
					t.Errorf("the tile behind the link is shown:\n%s", tail(out))
				}
			} else if user == "alice" && c.before == nil && !strings.Contains(out, "NESTED-CODE") {
				t.Errorf("a tile the member may read is not shown:\n%s", tail(out))
			}
			if c.also != nil {
				c.also(t, r, out)
			}
		})
	}
}

// covers D257 (C1) — a session's directory, and each tile a member's view
// shows, is bound from the workspace root without following a link, so what
// xbind authorised is what is mounted. Between xbind's last look at the
// directory and the launch, a session of the tile's own replaces a
// directory on the path with a link to the workspace root, to data/, to
// another person's home, to a tile the person may not read: the start is
// refused naming the path, or — when nothing but directories of the tile
// changed places — opens on the tile's own directory; never on the link's
// target. From inside, users.json, the vault, the owner token, a resource's
// plaintext and the other person's home are not there by any path, and
// nothing is written to them. An admin's layout (the workspace read-only
// under masks) and a member's (the allow-list view), with the sandbox's
// users mapped to a sub-uid range and to xbind's uid alone.
func TestSessionDirSwappedForALink(t *testing.T) {
	for _, mode := range []string{"sub-uids", "single-uid"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "single-uid" {
				t.Setenv("PATH", t.TempDir()) // no newuidmap: the 1:1 map
			}
			ranged, why := sandbox.IDMapStatus(os.Getuid(), os.Getgid())
			if ranged != (mode == "sub-uids") {
				t.Skipf("this host can't run the %s half: %s", mode, why)
			}
			r := newSwapRig(t)
			for _, user := range []string{"admin", "alice"} {
				t.Run(user, func(t *testing.T) { r.run(t, user, "") })
			}
		})
	}
}

// The same in a VM session: the jail around the VMM is the namespace
// sandbox, built by the same init from the same binds, and the guest's
// files are served from inside it.
func TestSessionDirSwappedForALinkVM(t *testing.T) {
	r := newSwapRig(t)
	r.m.VM = swapVM(t, r.root, r.m.Rootfs)
	for _, user := range []string{"admin", "alice"} {
		t.Run(user, func(t *testing.T) { r.run(t, user, "&vm=1") })
	}
}

// swapVM is a VM manager over this machine's VM pieces with terminals
// allowed, or a skip saying what is missing.
func swapVM(t *testing.T, root, rootfs string) *vm.Manager {
	t.Helper()
	repo, _ := filepath.Abs("../..")
	static := func(name string) string { // this tree's own, static: the shim and the guest agent run with no userland
		out := filepath.Join(t.TempDir(), name)
		build := exec.Command("go", "build", "-o", out, "./cmd/"+name)
		build.Dir, build.Env = repo, append(os.Environ(), "CGO_ENABLED=0")
		if b, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", name, err, b)
		}
		return out
	}
	if os.Getenv("XBIN_VM_AGENT") == "" {
		t.Setenv("XBIN_VM_AGENT", static("xbin-vmagent"))
	}
	for env, name := range map[string]string{
		"XBIN_FIRECRACKER": "firecracker", "XBIN_VM_KERNEL": "vmlinux", "XBIN_MKFS_EROFS": "mkfs.erofs",
		"XBIN_QEMU": "qemu-system-x86_64", "XBIN_VHOST_VSOCK": "vhost-device-vsock",
	} {
		if os.Getenv(env) == "" {
			t.Setenv(env, filepath.Join(repo, "bin", name))
		}
	}
	m := &vm.Manager{Root: root, Rootfs: rootfs, Bx: static("bx")}
	if st := m.Status(); !st.Available {
		t.Skipf("VM sandboxes unavailable here: %s", st.Reason)
	} else if st.Emulated {
		t.Skipf("VMs would run emulated here (%s): too slow for this many starts", st.Note)
	}
	p := m.Policy()
	p.Terminals = true
	if err := m.SetPolicy(p); err != nil {
		t.Fatal(err)
	}
	return m
}

// The race, as a second line: while a directory on the session's path is
// exchanged with a link to the workspace root as fast as the kernel allows
// (renameat2 RENAME_EXCHANGE, the audit's loop), sessions keep starting.
// Each is refused — before the launch or by the init — or opens on the
// tile's own directory. None can win, whatever the timing: the init walks
// the source from the workspace root one component at a time and never
// follows a link, so the file it ends on, the one it mounts, is a directory
// linked into the tile's own tree; the path is not resolved a second time.
func TestSessionDirSwapRace(t *testing.T) {
	r := newSwapRig(t)
	real, link := r.at("apps/mine/a"), r.at("apps/mine/l")
	for _, user := range []string{"admin", "alice"} {
		t.Run(user, func(t *testing.T) {
			r.reset(t)
			if err := os.Symlink(r.root, link); err != nil {
				t.Fatal(err)
			}
			var stop atomic.Bool
			done := make(chan struct{})
			go func() {
				defer close(done)
				for !stop.Load() {
					_ = unix.Renameat2(unix.AT_FDCWD, real, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE)
				}
			}()
			// until both outcomes were seen, and 40 starts at least: a start
			// that opens and one that is refused each show the swap landed
			// inside a start (400 without one of them is not chance)
			seen := map[string]int{}
			opened, refused, starts := 0, 0, 0
			for ; starts < 40 || (opened == 0 || refused == 0) && starts < 400; starts++ {
				out, ended := r.open(t, user, "apps/mine/a/data", "")
				waitNoSessions(t, r.m)
				for f, secret := range swapSecrets {
					if strings.Contains(out, secret) && !(user == "admin" && strings.HasPrefix(f, "apps/")) {
						stop.Store(true)
						<-done
						t.Fatalf("start %d read %s through the swapped link", starts, f)
					}
				}
				switch {
				case !ended && strings.Contains(out, "MINE-A"):
					seen["opened on the tile's own directory"]++
					opened++
				case !ended:
					// mounted from the tile's own directory, and the link was
					// back when the shell changed into its path — inside its
					// sandbox, where that path leads to a mask or to nothing
					seen["opened, the shell standing where the link leads in its own sandbox"]++
					opened++
				case strings.Contains(out, "a symlink is in the way"):
					seen["refused by the init"]++
					refused++
				case strings.Contains(out, "reached without a link"):
					seen["refused before the launch"]++
					refused++
				default:
					stop.Store(true)
					<-done
					t.Fatalf("start %d ended in no known way:\n%s", starts, tail(out))
				}
			}
			stop.Store(true)
			<-done
			t.Logf("%d starts under the swap: %v", starts, seen)
			// put the directory back where the checks below expect it
			if fi, err := os.Lstat(real); err == nil && fi.Mode()&os.ModeSymlink != 0 {
				if err := unix.Renameat2(unix.AT_FDCWD, real, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE); err != nil {
					t.Fatal(err)
				}
			}
			r.intact(t, user, "")
			if opened == 0 || refused == 0 {
				t.Errorf("the swap never showed both states to a start (%v): the test proves nothing", seen)
			}
		})
	}
}

// covers D257 (fix round F6) — a tile somebody may read cannot fail their
// terminal's start. apps/shared's writers exchange the directory above the
// nested tile apps/shared/x/data with a link to the workspace root as fast
// as the kernel allows; alice, who may read that tile and writes only
// apps/mine, keeps starting sessions on her own tile. Every one opens: with
// the tile shown, or without it and saying so. (The read-only binds of a
// member's view were strict like the session's own directory, so whoever
// writes a tile that holds a nested one could keep every reader of it out
// of their terminals.) None shows what the link leads to.
func TestReadableTileSwapNeverFailsAStart(t *testing.T) {
	r := newSwapRig(t)
	r.reset(t)
	real, link := r.at("apps/shared/x"), r.at("apps/shared/l")
	if err := os.Symlink(r.root, link); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, real, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE)
		}
	}()
	end := func() { stop.Store(true); <-done }
	seen := map[string]int{}
	shown, skipped, starts := 0, 0, 0
	for ; starts < 40 || (shown == 0 || skipped == 0) && starts < 400; starts++ {
		out, ended := r.open(t, "alice", "apps/mine", "")
		waitNoSessions(t, r.m)
		for f, secret := range swapSecrets {
			if strings.Contains(out, secret) {
				end()
				t.Fatalf("start %d read %s through the swapped link", starts, f)
			}
		}
		switch {
		case ended || !strings.Contains(out, "DONE-MARK"):
			end()
			t.Fatalf("start %d did not open (ended %v): a tile's writers failed a reader's start\n%s", starts, ended, tail(out))
		case strings.Contains(out, r.at("apps/shared/x/data")+" is not shown"):
			seen["opened without the tile, saying so"]++
			skipped++
		case strings.Contains(out, "NESTED-CODE"):
			seen["opened with the tile shown"]++
			shown++
		default:
			// the link was there when xbind looked: left out of the view
			seen["opened without the tile (a link when the view was built)"]++
		}
	}
	end()
	t.Logf("%d starts under the swap: %v", starts, seen)
	if fi, err := os.Lstat(real); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := unix.Renameat2(unix.AT_FDCWD, real, unix.AT_FDCWD, link, unix.RENAME_EXCHANGE); err != nil {
			t.Fatal(err)
		}
	}
	r.intact(t, "alice", "")
	if shown == 0 || skipped == 0 {
		t.Errorf("the swap never showed both states to a start (%v): the test proves nothing", seen)
	}
}

// covers the confirm review's C4 — a start the sandbox refuses says why
// before it says it ended. The session's directory is swapped for a link at
// the launch, so the init prints its refusal on the PTY and is gone. The
// pump is held where it has read the PTY to its end and has not yet told
// anyone the session ended: the attached client reads the refusal there,
// and only when the pump goes on does it get the exit frame — after the
// session's last output, never before it and never in its place. (What the
// client could miss was not the order, which the hub keeps, but its socket:
// TestHubBurstOfSmallOutputIsNotADrop.)
func TestRefusedStartSaysWhyBeforeItEnds(t *testing.T) {
	r := newSwapRig(t)
	atEnd, release := make(chan *Session, 4), make(chan struct{})
	pumpEnd = func(s *Session) { atEnd <- s; <-release }
	t.Cleanup(func() { pumpEnd = nil })
	r.m.beforeLaunch = func() { r.link(t, "apps/mine/a", r.root) }
	t.Cleanup(func() { r.m.beforeLaunch = nil })

	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(r.url, "http")+"/ws/term?net=none&cwd=apps/mine/a/data",
		http.Header{"X-User": []string{"admin"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var s *Session
	select {
	case s = <-atEnd:
	case <-time.After(60 * time.Second):
		t.Fatal("the refused session's PTY never ended")
	}
	want := "bind sub " + r.at("apps/mine/a") + ": a symlink is in the way"
	var out strings.Builder
	for !strings.Contains(out.String(), want) {
		_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
		mt, b, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("the socket ended before the refusal was read (%v):\n%s", err, tail(out.String()))
		}
		if mt == websocket.BinaryMessage {
			out.Write(b)
		} else if strings.Contains(string(b), `"exit"`) {
			t.Fatalf("the exit frame came before the session's last output:\n%s", tail(out.String()))
		}
	}
	if !r.alive(s.ID) {
		t.Error("the session was gone from the manager before its pump went on")
	}
	close(release)
	for sawExit := false; !sawExit; {
		_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
		mt, b, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("the socket closed without an exit frame: %v", err)
		}
		sawExit = mt == websocket.TextMessage && strings.Contains(string(b), `"exit"`)
	}
	waitNoSessions(t, r.m)
	r.intact(t, "admin", out.String())
}
