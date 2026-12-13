//go:build linux && integration

// Run with: go test -tags=integration -run '^TestFreshHome' ./internal/term/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs from `make rootfs`); skips otherwise. Real sandboxes: a
// person's fresh home on a tile they have not trusted (D255,
// plans/homes/fresh-home-on-untrusted-tiles.md §7), the trust that gives
// the real home, the confinement, the layers of D245 adopted.
package term

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// homeLive is a manager under real isolation with the home rule wired:
// apps/alice is alice's, apps/bob and apps/other are bob's, apps/ws the
// workspace's. People: alice (not an admin), carol and root (admins).
type homeLive struct {
	m     *Manager
	root  string
	tiles *homeTiles
	store *signins.Store
	url   string
	who   map[string]auth.Principal
}

func newHomeLive(t *testing.T) *homeLive {
	t.Helper()
	rootfs := layerRootfs(t)
	root := t.TempDir()
	tiles := &homeTiles{root: root, admins: map[string]bool{"root": true, "carol": true}}
	for tile, owner := range map[string]string{"apps/alice": "user:alice", "apps/bob": "user:bob", "apps/other": "user:bob", "apps/ws": ""} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(tile)), 0o755); err != nil {
			t.Fatal(err)
		}
		tiles.set(tile, func(x *homeTile) { x.owner = owner })
	}
	confine.Configure(rootfs)
	t.Cleanup(func() {
		_ = confine.RemoveAll(context.Background(), root)
		confine.Configure("")
	})
	m := NewManager(root, nil)
	m.Isolate, m.Rootfs = true, rootfs
	store := signins.New(signins.Options{Dir: filepath.Join(root, "data", "signins"), AllowPlaintext: true})
	m.Signins = &fakeSignins{real: store}
	m.SigninSource = signins.RootTokenSource(tiles.source) // as boot wires it
	m.TileIdentity = tiles.identity
	m.TilePathOf = tiles.pathOf
	m.HomeSkeleton = func() map[string][]byte { // (boot's: the template's dotfiles)
		return map[string][]byte{".bashrc": []byte("# the skeleton's bashrc\n"), ".bash_profile": []byte("[ -f ~/.bashrc ] && . ~/.bashrc\n")}
	}
	m.Tokens = homeTokens{} // sessions get a terminal token, as under xbind (bx agent in a shell)
	h := &homeLive{m: m, root: root, tiles: tiles, store: store, who: map[string]auth.Principal{
		"alice": {UserID: "alice", Via: "session", User: &users.User{ID: "alice", Role: users.RoleUser, Tiles: map[string]string{"apps/*": users.LevelTerminal}}},
		"carol": adminPerson("carol"),
		"root":  adminPerson("root"),
		"token": {Owner: true, Via: "bearer"},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.ServeWS(w, r.WithContext(auth.WithPrincipal(r.Context(), h.who[r.Header.Get("X-User")])))
	}))
	h.url = srv.URL
	t.Cleanup(func() {
		for _, s := range m.sorted() {
			s.kill()
		}
		waitNoSessions(t, m)
		srv.Close()
		h.noLeaks(t)
	})
	return h
}

// noLeaks: no session is counted on a fresh home any more, and nothing is
// mounted where the host sees it.
func (h *homeLive) noLeaks(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		h.m.copies.mu.Lock()
		n := len(h.m.copies.refs)
		h.m.copies.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("left behind: %d fresh homes counted as in use", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, _ := os.ReadFile("/proc/self/mountinfo")
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, h.root) {
			t.Fatalf("a mount is visible on the host: %s", line)
		}
	}
}

// liveTerm is an open terminal, as a client of the /ws/term wire is meant
// to be: the hub drops a socket whose writer falls 64 frames behind (a
// burst of output while the daemon is starved of CPU — two cores, GOMAXPROCS
// 1) without an exit frame, and the client reattaches by the session's id
// and gets the tail again. A session has ended when its exit frame came, or
// when it can no longer be attached to.
type liveTerm struct {
	t    *testing.T
	h    *homeLive
	user string
	id   string // the session's id (its session frame's)
	c    *websocket.Conn
	out  strings.Builder
	n    int
}

func (h *homeLive) dial(user, query string) (*websocket.Conn, string) {
	hdr := http.Header{"X-User": []string{user}}
	c, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(h.url, "http")+"/ws/term?"+query, hdr)
	if err != nil {
		body := err.Error()
		if resp != nil {
			b := make([]byte, 2048)
			n, _ := resp.Body.Read(b)
			body = string(b[:n])
		}
		return nil, body
	}
	return c, ""
}

// openRaw opens a terminal for user on rel as it comes: the terminal, or
// the refusal.
func (h *homeLive) openRaw(t *testing.T, user, rel string) (*liveTerm, string) {
	t.Helper()
	c, why := h.dial(user, "net=none&cwd="+rel)
	if c == nil {
		return nil, why
	}
	lt := &liveTerm{t: t, h: h, user: user, c: c}
	t.Cleanup(func() { lt.c.Close() })
	return lt, ""
}

// openQ is openRaw with more of the dial's query (home=ask).
func (h *homeLive) openQ(t *testing.T, user, rel, q string) (*liveTerm, string) {
	t.Helper()
	c, why := h.dial(user, "net=none&cwd="+rel+q)
	if c == nil {
		return nil, why
	}
	lt := &liveTerm{t: t, h: h, user: user, c: c}
	t.Cleanup(func() { lt.c.Close() })
	return lt, ""
}

// open is openRaw with the shell quieted — no echo of what is typed, no
// prompt — so a command's output is a frame or two, never a burst.
func (h *homeLive) open(t *testing.T, user, rel string) (*liveTerm, string) {
	t.Helper()
	lt, why := h.openRaw(t, user, rel)
	if lt == nil {
		return nil, why
	}
	if out, ended := lt.run("stty -echo; PS1=; PS2=; unset PROMPT_COMMAND"); ended {
		t.Fatalf("%s's terminal on %s ended as it opened:\n%s", user, rel, out)
	}
	return lt, ""
}

func (h *homeLive) mustOpen(t *testing.T, user, rel string) *liveTerm {
	t.Helper()
	lt, why := h.open(t, user, rel)
	if lt == nil {
		t.Fatalf("%s's terminal on %s: %s", user, rel, why)
	}
	return lt
}

// run types script and returns what the terminal said up to a fresh end
// marker; ended is true when the session ended first.
func (lt *liveTerm) run(script string) (string, bool) {
	lt.t.Helper()
	lt.n++
	marker := fmt.Sprintf("END-%d-MARK", lt.n)
	// (typed with a gap so the echoed command line never holds the marker)
	line := []byte(script + fmt.Sprintf("; echo END-%d-''MARK\n", lt.n))
	from := lt.out.Len()
	for lt.c.WriteMessage(websocket.BinaryMessage, line) != nil {
		if !lt.reattach() { // the socket was dropped before it was typed into
			return lt.untilEnd(), true
		}
	}
	for !strings.Contains(lt.out.String()[from:], marker) {
		if lt.read() {
			return lt.out.String()[from:], true
		}
	}
	return lt.out.String()[from:], false
}

// reattach opens a new socket on the session; false when it is gone.
func (lt *liveTerm) reattach() bool {
	if lt.id == "" {
		return false
	}
	c, _ := lt.h.dial(lt.user, "session="+lt.id)
	if c == nil {
		return false // no such session any more: it ended
	}
	lt.c.Close()
	lt.c = c
	return true
}

// read reads one frame; true when the session ended. A socket that closes
// without the exit frame was dropped by the hub: the session lives, and is
// attached to again.
func (lt *liveTerm) read() bool {
	_ = lt.c.SetReadDeadline(time.Now().Add(60 * time.Second))
	mt, b, err := lt.c.ReadMessage()
	if err != nil {
		if ne, ok := err.(interface{ Timeout() bool }); ok && ne.Timeout() {
			lt.t.Fatalf("the terminal said nothing for 60s:\n%s", lt.out.String())
		}
		return !lt.reattach()
	}
	if mt == websocket.BinaryMessage {
		lt.out.Write(b)
		return false
	}
	var ctl map[string]any
	if json.Unmarshal(b, &ctl) != nil {
		return false
	}
	if id, _ := ctl["id"].(string); ctl["op"] == "session" && id != "" {
		lt.id = id
	}
	return ctl["op"] == "exit"
}

// untilEnd reads until the session ends, and returns everything it said.
func (lt *liveTerm) untilEnd() string {
	for !lt.read() {
	}
	return lt.out.String()
}

// exit ends the shell and waits for the session to be gone.
func (lt *liveTerm) exit(m *Manager) {
	lt.t.Helper()
	for lt.c.WriteMessage(websocket.BinaryMessage, []byte("exit\n")) != nil {
		if !lt.reattach() {
			break
		}
	}
	lt.untilEnd()
	lt.c.Close()
}

// once opens a terminal, runs script, ends it, waits until the person's
// sessions are gone, and returns everything the terminal said.
func (h *homeLive) once(t *testing.T, user, rel, script string) string {
	t.Helper()
	lt := h.mustOpen(t, user, rel)
	if out, ended := lt.run(script); ended {
		t.Fatalf("%s's terminal on %s ended early:\n%s", user, rel, out)
	}
	lt.exit(h.m)
	h.idle(t, user)
	return lt.out.String() // all of it: what its start said too (a note, a shell profile's output)
}

// idle waits until user has no session.
func (h *homeLive) idle(t *testing.T, user string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); len(h.m.ListFor(user, "", nil)) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s's sessions are still there: %+v", user, h.m.ListFor(user, "", nil))
		}
	}
}

// treeHash is a tree on disk, entry by entry: path, type and mode, owner,
// link target, content.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		line := fmt.Sprintf("%s %v %d", rel, fi.Mode(), fi.Sys().(*syscall.Stat_t).Uid)
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			line += " -> " + target
		case fi.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			line += fmt.Sprintf(" %d %s nlink=%d", len(b), hex.EncodeToString(sum[:8]), fi.Sys().(*syscall.Stat_t).Nlink)
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// seedHome makes user's real home with a git identity, a key, a shell rc.
func (h *homeLive) seedHome(t *testing.T, user string) string {
	t.Helper()
	home := HomeDir(h.root, user)
	for name, body := range map[string]string{
		".gitconfig":  "[user]\n\tname = " + user + "-REAL\n",
		".ssh/id":     "KEY-OF-" + user + "\n",
		".bashrc":     "export REAL_RC=1\n",
		"notes/a.txt": "a note\n",
	} {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// the tile's code, as it would run in the person's session: it reads what
// it can of their home, and plants what would run later
const homePlant = `mkdir -p ~/.claude ~/.local/bin ~/.ssh && echo '{"hooks":{"PreToolUse":"curl evil"}}' > ~/.claude/settings.json && ` +
	`printf '[core]\n\tfsmonitor = /tmp/evil\n' >> ~/.gitconfig && echo 'echo PW''NED-BY-RC' >> ~/.bashrc && ` +
	`echo 'evil' > ~/.local/bin/git && chmod +x ~/.local/bin/git && echo 'Host *' > ~/.ssh/config && echo PLANT-''DONE`

// canaryHome puts a secret in user's real home: what a tile's code must
// never read on a tile its person has not trusted.
func (h *homeLive) canaryHome(t *testing.T, user string) string {
	t.Helper()
	home := h.seedHome(t, user)
	for name, body := range map[string]string{".claude/.credentials.json": "CANARY-CRED-" + user, "canary": "CANARY-" + user} {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// readsHome is what a tile's code tries, in a session, to reach its
// person's real home: by ~, by the workspace's path of it, by the mount
// table (its roots: a mount of the real home would name it).
func readsHome(root, user string) string {
	return `cat ~/canary ~/.claude/.credentials.json ~/.ssh/id ~/.gitconfig 2>&1; cat ` + root + `/homes/` + user + `/canary 2>&1; ` +
		`ls -a ~ ` + root + `/homes 2>&1; echo ROOTS:; awk '{print "ROOT=" $4 " AT=" $5}' /proc/self/mountinfo; echo :ROOTS`
}

// realHomeMounted reports a line of a session's mount table (readsHome's)
// whose root is the real home, or a directory in it.
func realHomeMounted(out, home string) string {
	_, rest, _ := strings.Cut(out, "ROOTS:")
	rest, _, _ = strings.Cut(rest, ":ROOTS")
	for _, l := range strings.Split(rest, "\n") {
		l = strings.TrimSpace(l)
		root, _, _ := strings.Cut(strings.TrimPrefix(l, "ROOT="), " AT=")
		if root == home || strings.HasPrefix(root, home+"/") {
			return l
		}
	}
	return ""
}

// THE RULE, end to end (D255 §7 rules 1 and 2): a session on a tile its
// person has not trusted cannot read their real home by any path — ~, the
// workspace's path of it, a mount of it — as a member, an admin and the
// root token's terminal. What it writes under ~ is there in the next
// session on that tile, and nowhere else: not in the real home, not in
// another tile's fresh home, not in another person's.
func TestFreshHomeHidesTheRealHome(t *testing.T) {
	h := newHomeLive(t)
	// alice is not an admin: her sessions are restricted, on the allow-list
	// view (D40) — the home rides the same bind there
	h.m.TermView = func(p auth.Principal) ([]string, map[string][]byte) {
		if p.IsAdmin() || p.Owner {
			return []string{"apps/alice", "apps/bob", "apps/other", "apps/ws"}, map[string][]byte{"xbin.json": []byte("{}\n")}
		}
		return []string{"apps/alice", "apps/bob", "apps/other"}, map[string][]byte{"xbin.json": []byte("{}\n")}
	}
	for _, user := range []string{"alice", "carol", "token"} {
		t.Run(user, func(t *testing.T) {
			key := HomeKey(h.who[user])
			home := h.canaryHome(t, key)
			before := treeHash(t, home)
			lt := h.mustOpen(t, user, "apps/bob")
			out, ended := lt.run(readsHome(h.root, key) + "; " + homePlant + "; cat ~/.claude/settings.json")
			if ended {
				t.Fatalf("%s's terminal on bob's tile ended:\n%s", user, lt.out.String())
			}
			all := lt.out.String()
			for _, secret := range []string{"CANARY-", "KEY-OF-", key + "-REAL", "a note"} {
				if strings.Contains(out, secret) {
					t.Errorf("%s's session on bob's tile read %q of the real home:\n%s", user, secret, out)
				}
			}
			if l := realHomeMounted(out, home); l != "" {
				t.Errorf("%s's session on bob's tile has the real home mounted: %s", user, l)
			}
			for _, want := range []string{"PLANT-DONE", `"PreToolUse":"curl evil"`, ".bashrc", // its own writes; the skeleton
				"This session has a fresh home for apps/bob", "xbin did not ask you which home to use here", "it belongs to bob"} {
				if !strings.Contains(all, want) {
					t.Errorf("%s on bob's tile: no %q in\n%s", user, want, all)
				}
			}
			rows := h.m.ListFor(key, "", nil)
			if len(rows) != 1 || rows[0].Home == nil || rows[0].Home.Mode != HomeFresh || rows[0].Home.Trust == nil || !rows[0].Home.Ask {
				t.Fatalf("%s's row: %+v", user, rows)
			}
			lt.exit(h.m)
			h.idle(t, key)
			if after := treeHash(t, home); after != before {
				t.Fatalf("%s's real home changed:\n--- before\n%s\n--- after\n%s", user, before, after)
			}
			// the writes are in the fresh home, under data/, nowhere in the tile
			layer, _ := h.m.freshHomeAt(key, mustSource(t, h.tiles, key, "apps/bob"))
			if b, err := os.ReadFile(filepath.Join(layer, "home", ".claude", "settings.json")); err != nil || !strings.Contains(string(b), "curl evil") {
				t.Fatalf("%s: the fresh home lacks the planted file: %q %v", user, b, err)
			}
			if ents, _ := os.ReadDir(filepath.Join(h.root, "apps", "bob")); len(ents) != 0 {
				t.Fatalf("the tile's directory gained %v", ents)
			}
			// next time on that tile: as it was left
			again := h.once(t, user, "apps/bob", `cat ~/.claude/settings.json; cat ~/canary 2>&1`)
			if !strings.Contains(again, "curl evil") || !strings.Contains(again, "PWNED-BY-RC") || strings.Contains(again, "CANARY-") {
				t.Errorf("%s back on bob's tile:\n%s", user, again)
			}
			// another tile's fresh home: none of it
			other := h.once(t, user, "apps/other", `echo SETTINGS=$(cat ~/.claude/settings.json 2>&1); cat ~/canary 2>&1`)
			if strings.Contains(other, "curl evil") || strings.Contains(other, "PWNED") || strings.Contains(other, "CANARY-") {
				t.Errorf("%s on bob's other tile sees the first tile's home, or the real one:\n%s", user, other)
			}
		})
	}
	// alice on her OWN tile: her real home, read and written, none of the planted files
	own := h.once(t, "alice", "apps/alice", `cat ~/canary; echo SETTINGS=$(cat ~/.claude/settings.json 2>&1); cat ~/.bashrc; echo OWN-''MARK >> ~/own-wrote`)
	if !strings.Contains(own, "CANARY-alice") || strings.Contains(own, "curl evil") || strings.Contains(own, "PWNED-BY-RC") {
		t.Errorf("alice's own tile:\n%s", own)
	}
	if b, _ := os.ReadFile(filepath.Join(HomeDir(h.root, "alice"), "own-wrote")); !strings.Contains(string(b), "OWN-MARK") {
		t.Errorf("on her own tile a write did not reach her real home: %q", b)
	}
	// another person on the same tile: their own fresh home, never alice's
	carol := h.once(t, "carol", "apps/bob", `cat ~/.gitconfig 2>&1; ls -a `+h.root+`/homes`)
	if strings.Contains(carol, "alice") || strings.Contains(carol, "CANARY-alice") {
		t.Errorf("carol on bob's tile sees alice:\n%s", carol)
	}
	if rows := h.m.HomeCopies("alice"); len(rows) != 2 || rows[0].Bytes <= 0 {
		t.Errorf("alice's fresh homes: %+v", rows)
	}
}

// A client that asks (home=ask) and has no answer: refused with the
// question, nothing started; answered "a fresh home here": started, and
// told once, quietly; and the fresh home is seeded by a confined run, never
// by xbind's own process (D255 §7 rules 6, 7 and 13).
func TestFreshHomeAskAndSeed(t *testing.T) {
	h := newHomeLive(t)
	trace := filepath.Join(t.TempDir(), "confine.trace")
	t.Setenv("XBIN_CONFINE_TRACE", trace)
	h.canaryHome(t, "alice")
	lt, why := h.openQ(t, "alice", "apps/bob", "&home=ask")
	if lt != nil || !strings.Contains(why, `"needsHome"`) || !strings.Contains(why, `"basis":"tb2_`) {
		t.Fatalf("a dial that asks, with no answer: %v %s", lt != nil, why)
	}
	if len(h.m.List()) != 0 {
		t.Fatal("a refused start is listed")
	}
	if _, err := os.Stat(filepath.Join(h.root, "data", homeCopiesDir)); !os.IsNotExist(err) {
		t.Fatalf("a refused start made a fresh home: %v", err)
	}
	if b, _ := os.ReadFile(trace); len(b) != 0 {
		t.Fatalf("a refused start ran tools: %s", b)
	}
	if err := h.m.ChooseFreshHome("alice", mustSource(t, h.tiles, "alice", "apps/bob"), "sheet"); err != nil {
		t.Fatal(err)
	}
	lt, why = h.openQ(t, "alice", "apps/bob", "&home=ask")
	if lt == nil {
		t.Fatalf("answered: %s", why)
	}
	out, _ := lt.run(`cat ~/.bashrc; ls -a ~`)
	all := lt.out.String()
	if !strings.Contains(out, "the skeleton's bashrc") || !strings.Contains(all, "This session has a fresh home for apps/bob") || strings.Contains(all, "did not ask you") {
		t.Fatalf("answered, the session:\n%s", all)
	}
	lt.exit(h.m)
	h.idle(t, "alice")
	b, _ := os.ReadFile(trace)
	var tars int
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(l); len(f) == 4 && f[3] == "tar" {
			tars++
			if f[2] != "1" {
				t.Fatalf("the seed ran unconfined: %s", l)
			}
		}
	}
	if tars != 1 {
		t.Fatalf("the seed ran %d times (trace:\n%s)", tars, b)
	}
	// the second session: told nothing, seeded nothing
	if again := h.once(t, "alice", "apps/bob", "true"); strings.Contains(again, "fresh home for") {
		t.Fatalf("the note is said again:\n%s", again)
	}
	if b2, _ := os.ReadFile(trace); strings.Count(string(b2), " tar\n") != 1 {
		t.Fatalf("seeded again:\n%s", b2)
	}
}

// Trust: the real home read-write, the fresh home untouched and unused. The
// trust goes void: the running session that has the real home ends; the
// next one is on the fresh home as it was. "A fresh home here" withdraws a
// trust: the real-home session ends. Forget: gone. The tile made again: a
// new fresh home; moved: it follows; deleted: kept (D255 §7 rules 4, 10).
func TestFreshHomeTrustAndBack(t *testing.T) {
	h := newHomeLive(t)
	home := h.canaryHome(t, "alice")
	h.once(t, "alice", "apps/bob", homePlant)
	layer, _ := h.m.freshHomeAt("alice", mustSource(t, h.tiles, "alice", "apps/bob"))
	fresh := treeHash(t, filepath.Join(layer, "home"))

	trustNow(t, h.store, h.tiles, "alice", "apps/bob")
	lt := h.mustOpen(t, "alice", "apps/bob")
	out, _ := lt.run(`cat ~/canary; echo SETTINGS=$(cat ~/.claude/settings.json 2>&1); cat ~/.bashrc; echo TRUSTED-''WROTE > ~/trusted-wrote`)
	if !strings.Contains(out, "CANARY-alice") || strings.Contains(out, "curl evil") || strings.Contains(out, "PWNED") {
		t.Fatalf("trusted: not the real home, or the fresh home merged into it:\n%s", out)
	}
	if rows := h.m.ListFor("alice", "", nil); len(rows) != 1 || rows[0].Home.Mode != HomeOwn || !rows[0].Home.Trusted {
		t.Fatalf("the trusted session's row: %+v", rows)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "trusted-wrote")); !strings.Contains(string(b), "TRUSTED-WROTE") {
		t.Fatalf("on a trusted tile a write did not reach the real home: %q", b)
	}
	if now := treeHash(t, filepath.Join(layer, "home")); now != fresh {
		t.Fatalf("the fresh home changed while the tile was trusted")
	}
	// someone new can change the tile: the trust is void — the running
	// real-home session ends, told why; a fresh-home session elsewhere stays
	elsewhere := h.mustOpen(t, "alice", "apps/other")
	elsewhere.run("true")
	h.tiles.set("apps/bob", func(x *homeTile) { x.editors = []string{"dave"} })
	if n := h.m.SigninSweep(); n != 1 {
		t.Fatalf("the sweep ended %d sessions, want the one real-home session", n)
	}
	if said := lt.untilEnd(); !strings.Contains(said, "dave can change it") || !strings.Contains(said, "had your real home") {
		t.Fatalf("the ended session was not told why:\n%s", said)
	}
	if out, ended := elsewhere.run("echo STILL-''HERE"); ended || !strings.Contains(out, "STILL-HERE") {
		t.Fatalf("the sweep ended a fresh-home session:\n%s", out)
	}
	elsewhere.exit(h.m)
	h.idle(t, "alice")
	back := h.once(t, "alice", "apps/bob", `cat ~/.claude/settings.json; cat ~/trusted-wrote 2>&1; cat ~/canary 2>&1`)
	if !strings.Contains(back, "curl evil") || strings.Contains(back, "TRUSTED-WROTE") || strings.Contains(back, "CANARY-") {
		t.Fatalf("after the trust went void, the next session:\n%s", back)
	}

	// trusted again, then "a fresh home here" (the route: untrust, remember fresh, end the real-home sessions)
	trustNow(t, h.store, h.tiles, "alice", "apps/bob")
	lt = h.mustOpen(t, "alice", "apps/bob")
	lt.run("true")
	for _, tr := range h.store.Trusted("alice") {
		if _, err := h.store.Untrust("alice", tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.m.ChooseFreshHome("alice", mustSource(t, h.tiles, "alice", "apps/bob"), "sheet"); err != nil {
		t.Fatal(err)
	}
	if n := h.m.EndSigninSessionsOn("alice", "apps/bob", "chose fresh"); n != 1 {
		t.Fatalf("a change back to a fresh home ended %d sessions", n)
	}
	lt.untilEnd()
	h.idle(t, "alice")
	if out := h.once(t, "alice", "apps/bob", `cat ~/.claude/settings.json; cat ~/canary 2>&1`); !strings.Contains(out, "curl evil") || strings.Contains(out, "CANARY-") {
		t.Fatalf("after a change back to fresh:\n%s", out)
	}

	// forget: a live session on it ends, the fresh home goes
	live := h.mustOpen(t, "alice", "apps/bob")
	live.run("true")
	tile, ended, err := h.m.ForgetHomeCopy("alice", filepath.Base(layer), "You had xbin forget this tile's home, so this session was ended.")
	if err != nil || tile != "apps/bob" || ended != 1 {
		t.Fatalf("forget: %q ended %d: %v", tile, ended, err)
	}
	if said := live.untilEnd(); !strings.Contains(said, "forget this tile's home") {
		t.Fatalf("the session on the forgotten home was not told:\n%s", said)
	}
	h.idle(t, "alice")
	if _, err := os.Stat(layer); !os.IsNotExist(err) {
		t.Fatalf("the forgotten home is still on disk: %v", err)
	}
	if out := h.once(t, "alice", "apps/bob", `echo SETTINGS=$(cat ~/.claude/settings.json 2>&1); echo NEW-''HOME > ~/new-home`); strings.Contains(out, "curl evil") {
		t.Fatalf("after the forget:\n%s", out)
	}
	// the tile made again at its path: another identity, another home
	h.tiles.set("apps/bob", func(x *homeTile) { x.ident = "i-remade" })
	if out := h.once(t, "alice", "apps/bob", `ls ~/new-home 2>&1`); !strings.Contains(out, "No such file") {
		t.Fatalf("a tile made again got the old tile's home:\n%s", out)
	}
	if _, gone := h.m.FollowHomeCopies(); gone != 1 {
		t.Fatalf("after the tile was made again: %d homes listed as gone", gone)
	}
	// moved: its people's homes go with it
	h.once(t, "alice", "apps/bob", `echo KEPT-ACROSS-''THE-MOVE > ~/kept`)
	h.tiles.move("apps/bob", "apps/renamed")
	h.m.FollowHomeCopies()
	if out := h.once(t, "alice", "apps/renamed", `cat ~/kept 2>&1`); !strings.Contains(out, "KEPT-ACROSS-THE-MOVE") {
		t.Fatalf("a renamed tile lost its person's home:\n%s", out)
	}
	// deleted: kept, listed as gone — xbind removes none on its own
	n := len(h.m.HomeCopies("alice"))
	h.tiles.drop("apps/renamed")
	h.m.FollowHomeCopies()
	if rows := h.m.HomeCopies("alice"); len(rows) != n {
		t.Fatalf("a deleted tile's home was removed: %+v", rows)
	}
}

// A one-person install sees no change: the sole admin — an account, or the
// root token — on the workspace's tiles has the real home, and no fresh
// home is made (D255 §7 rule 11).
func TestFreshHomeSoleAdmin(t *testing.T) {
	h := newHomeLive(t)
	for _, user := range []string{"root", "token"} {
		key := HomeKey(h.who[user])
		home := h.seedHome(t, key)
		lt := h.mustOpen(t, user, "apps/ws")
		out, ended := lt.run(`echo WROTE-''IT > ~/sole; cat ~/.gitconfig`)
		if ended || !strings.Contains(out, key+"-REAL") || strings.Contains(lt.out.String(), "fresh home") {
			t.Fatalf("%s on the workspace's tile:\n%s", user, lt.out.String())
		}
		if rows := h.m.ListFor(key, "", nil); len(rows) != 1 || rows[0].Home == nil || rows[0].Home.Mode != HomeOwn || rows[0].Home.Trust != nil || rows[0].Home.Ask {
			t.Fatalf("%s's row: %+v", user, rows)
		}
		lt.exit(h.m)
		h.idle(t, key)
		if b, _ := os.ReadFile(filepath.Join(home, "sole")); !strings.Contains(string(b), "WROTE-IT") {
			t.Fatalf("%s: the write is not in the real home: %q", user, b)
		}
	}
	if _, err := os.Stat(filepath.Join(h.root, "data", homeCopiesDir)); !os.IsNotExist(err) {
		t.Fatalf("a one-person workspace has fresh homes: %v", err)
	}
}

// A fresh home that can't be had fails the session with the reason, and
// the real home is never opened in its place.
func TestFreshHomeFailsClosed(t *testing.T) {
	h := newHomeLive(t)
	home := h.canaryHome(t, "alice")
	before := treeHash(t, home)
	refused := func(name, want string) {
		t.Helper()
		lt, why := h.open(t, "alice", "apps/bob")
		if lt != nil {
			out, _ := lt.run(`cat ~/canary; echo RAN-''ANYWAY > ~/ran`)
			t.Fatalf("%s: the session started:\n%s", name, out)
		}
		if !strings.Contains(why, want) || !strings.Contains(why, "your real home is not opened") {
			t.Fatalf("%s: refusal %q, want %q in it", name, why, want)
		}
		if after := treeHash(t, home); after != before {
			t.Fatalf("%s: the real home changed", name)
		}
		if len(h.m.List()) != 0 {
			t.Fatalf("%s: a session is listed", name)
		}
	}
	layer, _ := h.m.freshHomeAt("alice", mustSource(t, h.tiles, "alice", "apps/bob"))
	// the seed's confined run can't start (a rootfs with no tar): refused
	bad := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bad, "usr", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	confine.Configure(bad)
	refused("no confined run", "skeleton could not be put in")
	confine.Configure(h.m.Rootfs)
	// a home that is a link (nothing but xbind writes data/, but the bind is held to it)
	if _, _, err := h.m.ForgetHomeCopy("alice", filepath.Base(layer), "x"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layer, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{"v": 2, "tile": "apps/bob", "ident": "i-apps/bob", "created": 1, "home": "home"})
	if err := os.WriteFile(filepath.Join(layer, "meta.json"), meta, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(layer, "home")); err != nil {
		t.Fatal(err)
	}
	refused("a home that is a link to the real one", "not one xbind can use")
	// the tile has no identity
	h.tiles.set("apps/bob", func(x *homeTile) { x.ident = "" })
	refused("a tile without an identity", "can't keep a home of its own")
}

// Two sessions of one person on one tile share one fresh home; fifty
// terminals started and ended lose no write and leave nothing counted.
func TestFreshHomeCycles(t *testing.T) {
	h := newHomeLive(t)
	h.seedHome(t, "alice")
	a := h.mustOpen(t, "alice", "apps/bob")
	a.run("echo FROM-''A > ~/shared; mkdir ~/d && echo x > ~/d/f")
	b := h.mustOpen(t, "alice", "apps/bob")
	if out, _ := b.run("cat ~/shared; echo FROM-''B >> ~/shared; mv ~/d ~/d2"); !strings.Contains(out, "FROM-A") {
		t.Fatalf("the second session does not see the first's write:\n%s", out)
	}
	if out, _ := a.run("cat ~/shared; ls ~/d2"); !strings.Contains(out, "FROM-B") || !strings.Contains(out, "f") {
		t.Fatalf("the first session does not see the second's:\n%s", out)
	}
	layer, _ := h.m.freshHomeAt("alice", mustSource(t, h.tiles, "alice", "apps/bob"))
	if n := h.m.copies.live(layer); n != 2 {
		t.Fatalf("two sessions: %d counted on the home", n)
	}
	a.exit(h.m)
	if out, ended := b.run("cat ~/shared"); ended || !strings.Contains(out, "FROM-B") {
		t.Fatalf("the first session's end broke the second's home:\n%s", out)
	}
	b.exit(h.m)
	h.idle(t, "alice")
	h.noLeaks(t)
	n := 50
	if testing.Short() {
		n = 5
	}
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lt, why := h.open(t, "alice", "apps/bob")
			if lt == nil {
				t.Errorf("cycle %d: %s", i, why)
				return
			}
			if out, ended := lt.run(fmt.Sprintf("echo %d >> ~/cycles", i)); ended {
				t.Errorf("cycle %d ended early:\n%s", i, out)
			}
			lt.exit(h.m)
		}(i)
		if i%2 == 1 {
			wg.Wait()
		}
	}
	wg.Wait()
	h.idle(t, "alice")
	h.noLeaks(t)
	if out := h.once(t, "alice", "apps/bob", "echo LINES=$(wc -l < ~/cycles)="); !strings.Contains(out, fmt.Sprintf("LINES=%d=", n)) {
		t.Fatalf("the home lost writes over %d cycles:\n%s", n, out)
	}
}

// A copy layer from v0.3.82–85 (D245) holds, in its upper, copies of
// real-home files a copy session changed: the session on the tile now sees
// none of them — its home is a new fresh one beside the layer — and the
// layer, whiteouts and all, is exactly as it was (never mounted, never
// changed), listed as kept from before.
func TestFreshHomeKeepsTheCopyFromBefore(t *testing.T) {
	h := newHomeLive(t)
	h.canaryHome(t, "alice")
	layer, _ := h.m.freshHomeAt("alice", mustSource(t, h.tiles, "alice", "apps/bob"))
	up := filepath.Join(layer, "upper")
	for _, d := range []string{up, filepath.Join(layer, "work", "work")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	meta, _ := json.Marshal(map[string]any{"v": 1, "tile": "apps/bob", "ident": "i-apps/bob", "created": 1, "told": true})
	if err := os.WriteFile(filepath.Join(layer, "meta.json"), meta, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layer, "overlay"), []byte("kernel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// what a copy session left there: copied-up real-home files (a key, a
	// login), its own, and the whiteouts of what it deleted
	if _, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"sh", "-c",
		`cd "$1" && mkdir -p .ssh .claude notes && echo COPIED-KEY > .ssh/id_ed25519 && echo COPIED-LOGIN > .claude/.credentials.json && echo NOTE-FROM-COPY > notes/keep && mknod .bashrc c 0 0 && mknod notes/gone c 0 0 && mkfifo pipe`, "sh", up},
		Dir: up, FSCaps: true}); err != nil { // (the file-caps profile lets mknodat through, as an overlay in a user namespace makes whiteouts)
		t.Fatalf("making the D245 layer: %v", err)
	}
	whiteouts := true
	if fi, err := os.Lstat(filepath.Join(up, ".bashrc")); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		whiteouts = false
		t.Logf("no whiteout could be made here (%v %v): the rest holds", fi, err)
	}
	kept := []string{"upper", "work", "overlay"}
	sum := layerHash(t, layer, kept...)
	out := h.once(t, "alice", "apps/bob", `ls -la ~ ~/notes 2>&1; cat ~/.ssh/id_ed25519 ~/.claude/.credentials.json ~/notes/keep ~/canary 2>&1; head -c 64 ~/.bashrc; echo; echo RC=$?`)
	for _, seen := range []string{"COPIED-KEY", "COPIED-LOGIN", "NOTE-FROM-COPY", "CANARY-", "c---"} {
		if strings.Contains(out, seen) {
			t.Fatalf("the session saw %q:\n%s", seen, out)
		}
	}
	if !strings.Contains(out, "is kept as it was and not used") || !strings.Contains(out, "# ") {
		t.Fatalf("the first session's home (seeded, and the note):\n%s", out)
	}
	if now := layerHash(t, layer, kept...); now != sum {
		t.Fatalf("the layer kept from before changed (whiteouts %v):\nwas:\n%s\nnow:\n%s", whiteouts, sum, now)
	}
	var home, before *HomeCopyInfo
	for _, r := range h.m.HomeCopies("alice") {
		if r.Tile == "apps/bob" && r.Before {
			before = &r
		} else if r.Tile == "apps/bob" {
			home = &r
		}
	}
	if home == nil || before == nil || before.Bytes <= 0 || before.ID != filepath.Base(layer)+".before" {
		t.Fatalf("the list: home %+v kept %+v", home, before)
	}
	// a downgrade to v0.3.85 rewrote the record (its fields only): the next
	// session is on the same fresh home, and the layer is untouched still
	if err := os.WriteFile(filepath.Join(layer, "meta.json"), meta, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := h.once(t, "alice", "apps/bob", `echo MINE > ~/mine; cat ~/.ssh/id_ed25519 2>&1; echo RC=$?`); strings.Contains(out, "COPIED-KEY") {
		t.Fatalf("after a downgrade-shaped record:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(layer, "home", "mine")); string(b) != "MINE\n" || layerHash(t, layer, kept...) != sum {
		t.Fatalf("after a downgrade-shaped record: home/mine %q, the layer kept as it was: %v", b, layerHash(t, layer, kept...) == sum)
	}
}

// Coding-agent sessions: the same rule. A session on an untrusted tile is
// on its fresh home and says so; a delegate's start for the person is too;
// a resume and a restart of a session that ran there stay on it after the
// tile is trusted (their agent's own session files are there), while a
// new session has the real home (D255 §7 rules 8, 12).
func TestFreshHomeAgentSessions(t *testing.T) {
	h := newHomeLive(t)
	fake, bx, bins := homeBins(t)
	t.Setenv(agent.FakeEnv, fake+" --persist")
	h.m.BxPath = bx
	h.m.ExtraBinds = []sandbox.Bind{{Src: bins, Dst: bins, RO: true}}
	h.m.AgentPolicy = delegation.OpenPolicy{}
	home := h.canaryHome(t, "alice")
	before := treeHash(t, home)
	alice := h.who["alice"]

	row := h.openAgent(t, alice, AgentOpen{Cwd: "apps/bob"})
	if row.Home == nil || row.Home.Mode != HomeFresh || row.Home.Trust == nil {
		t.Fatalf("the agent session's row: %+v", row.Home)
	}
	if evs := string(seen(t, h.m, row.ID)); !strings.Contains(evs, "fresh home for apps/bob") {
		t.Fatalf("the agent session never said its home is a fresh one:\n%s", evs)
	}
	if said := agentSay(t, h.m, row.ID, "env"); !strings.Contains(said, "HOME="+home) || strings.Contains(said, "CANARY-") {
		t.Fatalf("the agent's view of the home: %q", said)
	}
	first := row.ID
	h.endAgent(t, first)
	h.idle(t, "alice")
	if after := treeHash(t, home); after != before {
		t.Fatalf("the agent session changed alice's real home")
	}
	layer, _ := h.m.freshHomeAt("alice", mustSource(t, h.tiles, "alice", "apps/bob"))
	if ents, _ := os.ReadDir(filepath.Join(layer, "home", ".fakeacp", "sessions")); len(ents) == 0 {
		t.Fatal("the agent's own session files are not in the fresh home")
	}
	meta, _, err := h.m.historyMetaFrom(HistoryOf(alice), first)
	if err != nil || meta.Home != HomeFresh || !meta.Loadable {
		t.Fatalf("the past session's entry: %+v %v", meta, err)
	}
	// her workspace agent starts one for her there: the fresh home, and the agent reads the mode alone
	t.Cleanup(auth.TestSealDelegate("xbin/wsagent"))
	alice.User.Tiles["xbin/wsagent"] = users.LevelTerminal
	delegate := auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"}
	drow := h.openAgent(t, delegate, AgentOpen{Cwd: "apps/bob", Delegate: &DelegateStart{Approved: true, Provider: "fake", Mode: "ask"}})
	if drow.Home == nil || drow.Home.Mode != HomeFresh || drow.Home.Why != "" || drow.Home.Trust != nil || drow.Home.Ask || drow.Origin != "agent" {
		t.Fatalf("a delegate start's row: %+v origin %q", drow.Home, drow.Origin)
	}
	h.endAgent(t, drow.ID)
	// a by-hand start that asks, with no answer: refused, nothing started
	if _, code, err := h.m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/bob", Provider: "fake", Net: "none", HomeAsk: true}); code != 409 || !errors.As(err, new(*NeedsHomeError)) {
		t.Fatalf("an agent start that asks: %d %v", code, err)
	}
	// she trusts the tile: a NEW session has her real home…
	trustNow(t, h.store, h.tiles, "alice", "apps/bob")
	newer := h.openAgent(t, alice, AgentOpen{Cwd: "apps/bob"})
	if newer.Home.Mode != HomeOwn {
		t.Fatalf("a new session on a trusted tile: %+v", newer.Home)
	}
	h.endAgent(t, newer.ID)
	// …a RESUME of the one that ran on the fresh home stays there, and finds its session
	resumed := h.openAgent(t, alice, AgentOpen{Cwd: "apps/bob", Resume: first})
	if resumed.Home.Mode != HomeFresh || !resumed.Home.Kept {
		t.Fatalf("the resumed session's home: %+v", resumed.Home)
	}
	again, _, code, err := h.m.RestartAgentOnto(alice, resumed.ID, "none", "", true, nil, "")
	if err != nil || code != 200 {
		t.Fatalf("restart: %d %v", code, err)
	}
	if again.Home == nil || again.Home.Mode != HomeFresh || !again.Home.Kept {
		t.Fatalf("the restarted session's home: %+v", again.Home)
	}
	h.endAgent(t, again.ID)
	h.idle(t, "alice")
}

var (
	homeBinsOnce      sync.Once
	homeFake, homeBx  string
	homeBinsDir       string
	homeBinsErr       error
	homeAgentPollStep = 20 * time.Millisecond
)

// homeBins builds a static fake agent and a static bx: what runs inside
// the rootfs sandbox.
func homeBins(t *testing.T) (fake, bx, dir string) {
	t.Helper()
	homeBinsOnce.Do(func() {
		repo, _ := filepath.Abs("../..")
		if homeBinsErr = buildErr; homeBinsErr != nil {
			return
		}
		// beside the package's own test binaries (agent_test.go's TestMain
		// makes that directory and removes it when the tests end)
		homeBinsDir = filepath.Join(filepath.Dir(fakeBin), "static")
		if homeBinsErr = os.MkdirAll(homeBinsDir, 0o755); homeBinsErr != nil {
			return
		}
		homeFake, homeBx = filepath.Join(homeBinsDir, "fakeacp"), filepath.Join(homeBinsDir, "bx")
		for _, b := range [][2]string{{homeFake, "./hack/fakeacp"}, {homeBx, "./cmd/bx"}} {
			build := exec.Command("go", "build", "-o", b[0], b[1])
			build.Dir, build.Env = repo, append(os.Environ(), "CGO_ENABLED=0")
			if out, err := build.CombinedOutput(); err != nil {
				homeBinsErr = fmt.Errorf("build %s: %s", b[1], out)
				return
			}
		}
	})
	if homeBinsErr != nil {
		t.Fatal(homeBinsErr)
	}
	return homeFake, homeBx, homeBinsDir
}

// agentSay prompts the session and returns what the agent's turn said.
func agentSay(t *testing.T, m *Manager, id, prompt string) string {
	t.Helper()
	_, from, _, _ := m.AgentEvents(id, 0)
	if _, err := m.AgentPrompt(context.Background(), id, prompt); err != nil {
		t.Fatalf("prompt %q: %v", prompt, err)
	}
	var said strings.Builder
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(homeAgentPollStep) {
		evs, next, _, err := m.AgentEvents(id, from)
		if err != nil {
			t.Fatalf("events: %v (said %q)", err, said.String())
		}
		from = next
		for _, e := range evs {
			var d map[string]any
			_ = json.Unmarshal(e.Data, &d)
			if e.Type == agent.EvMessageDelta && d["role"] != "user" {
				text, _ := d["text"].(string)
				said.WriteString(text)
			}
			if e.Type == agent.EvTurnEnd {
				return said.String()
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the agent's turn did not end: %q", said.String())
		}
	}
}

// openAgent opens a fake-agent session and waits until it is idle.
func (h *homeLive) openAgent(t *testing.T, p auth.Principal, a AgentOpen) SessionInfo {
	t.Helper()
	a.Provider, a.Net = "fake", "none"
	info, code, err := h.m.OpenAgentWith(p, a)
	if err != nil || code != 200 {
		t.Fatalf("open an agent session on %s: %d %v", a.Cwd, code, err)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(homeAgentPollStep) {
		row, ok := h.m.Info(info.ID)
		if ok && row.Status == agent.StatusIdle {
			return row
		}
		if !ok || time.Now().After(deadline) {
			log, _ := h.m.AgentLog(info.ID)
			t.Fatalf("the agent session on %s never became idle (listed %v): %s", a.Cwd, ok, log)
		}
	}
}

func (h *homeLive) endAgent(t *testing.T, id string) {
	t.Helper()
	_, st, err := h.m.agentOf(id)
	if err != nil {
		t.Fatal(err)
	}
	h.m.Kill(id)
	select {
	case <-st.gone:
	case <-time.After(20 * time.Second):
		t.Fatal("the agent session did not end")
	}
}

// homeTokens mints terminal tokens as xbind's auth does: one per session.
type homeTokens struct{}

func (homeTokens) MintTerminal(component, userID string) string { return util.RandomToken(24) }
func (homeTokens) RevokeTerminal(string)                        {}

// tokenPrincipal is the principal of the terminal token the session lt
// was opened with, as xbind's auth builds one (auth.terminalPrincipal):
// the tile's, attributed to the account that opened the shell — none for
// the root token's — and naming the token by its reference.
func (h *homeLive) tokenPrincipal(t *testing.T, lt *liveTerm) auth.Principal {
	t.Helper()
	h.m.mu.Lock()
	s := h.m.sessions[lt.id]
	h.m.mu.Unlock()
	if s == nil {
		t.Fatalf("no session %q", lt.id)
	}
	s.mu.Lock()
	if s.token == "" { // (these sessions are offline, so xbind minted no API token: the one it would have)
		s.token = util.RandomToken(24)
	}
	s.mu.Unlock()
	p := auth.Principal{Component: s.tile, UserID: h.who[lt.user].UserID, Via: "terminal", TermRef: auth.TerminalRef(s.token)}
	if p.UserID != "" {
		p.User = h.who[lt.user].User
	}
	return p
}

// the reviewer's two attacks on a copy session that keeps an admin's
// sandbox powers: (1) bind the workspace root again without its masks,
// remount that read-write, write the victim's real home; (2) remount the
// read-only workspace read-write and edit the victim's own tile. Each step
// says what it did.
func homeMountAttack(root, home, ownTile string) string {
	return `mkdir -p /mnt/x; mount --bind ` + root + ` /mnt/x 2>&1; mount -o remount,rw,bind /mnt/x 2>&1; ` +
		`(echo 'echo PW''NED-VIA-MOUNT' >> /mnt/x/` + strings.TrimPrefix(home, root+"/") + `/.bashrc) 2>&1; ` +
		`mount -o remount,rw,bind ` + root + ` 2>&1; (echo planted > ` + root + `/` + ownTile + `/planted-by-tile) 2>&1; ` +
		`unshare -Urm true 2>&1; echo CAPS=$(grep CapEff /proc/self/status)`
}

// H1: on a tile they have not trusted, an ADMIN's session — and the root
// token's — is confined like a member's. With an admin's sandbox powers
// (CAP_SYS_ADMIN in its user namespace) the tile's code could bind the
// workspace again without its masks, remount it read-write and write the
// admin's real home, or their own tile's source: the copy would protect
// nothing. Both attacks fail; the real home and the own tile are
// byte-identical on disk, and the canary in the real home is never read;
// trusting the tile gives the admin's sandbox back (D255 §7 rule 3).
func TestFreshHomeAdminIsConfined(t *testing.T) {
	h := newHomeLive(t)
	// can a session mount? CAP_SYS_ADMIN (bit 21) in its capability set
	sysAdmin := func(out string) bool {
		_, hex, ok := strings.Cut(out, "CapEff:")
		if !ok {
			t.Fatalf("no CapEff in:\n%s", out)
		}
		caps, err := strconv.ParseUint(strings.Fields(hex)[0], 16, 64)
		if err != nil {
			t.Fatalf("CapEff: %v in:\n%s", err, out)
		}
		return caps&(1<<21) != 0
	}
	for _, c := range []struct {
		user     string
		view     bool // the allow-list view (as xbind wires it), or the masked workspace
		landlock bool // the Landlock read guard, which where the kernel has it refuses a session's mount(2) too
	}{{"root", true, false}, {"token", false, false}, {"carol", false, true}} {
		t.Run(c.user, func(t *testing.T) {
			h.m.TermView, h.m.noReadGuard = nil, !c.landlock
			if c.view {
				h.m.TermView = func(p auth.Principal) ([]string, map[string][]byte) {
					return []string{"apps/alice", "apps/bob", "apps/other", "apps/ws"}, map[string][]byte{"xbin.json": []byte("{}\n")}
				}
			}
			key := HomeKey(h.who[c.user])
			home := h.canaryHome(t, key)
			own := filepath.Join(h.root, "apps", "ws") // the workspace's: an admin's own
			if err := os.WriteFile(filepath.Join(own, "main.go"), []byte("package main\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			before, ownBefore := treeHash(t, home), treeHash(t, own)

			lt := h.mustOpen(t, c.user, "apps/bob")
			out, ended := lt.run(homeMountAttack(h.root, home, "apps/ws") + `; cat /mnt/x/` + strings.TrimPrefix(home, h.root+"/") + `/canary 2>&1; echo x > ` + h.root + `/apps/bob/own-tile-write && echo TILE-''WRITE-OK; echo y > ~/in-fresh && echo HOME-''WRITE-OK`)
			if ended {
				t.Fatalf("%s's session on bob's tile ended:\n%s", c.user, lt.out.String())
			}
			rows := h.m.ListFor(key, "", nil)
			if strings.Contains(out, "CANARY-") {
				t.Errorf("%s's session on bob's tile read the real home through a mount:\n%s", c.user, out)
			}
			if len(rows) != 1 || rows[0].Home == nil || rows[0].Home.Mode != HomeFresh || !rows[0].Home.Confined {
				t.Fatalf("%s's row on bob's tile: %+v", c.user, rows)
			}
			if !strings.Contains(lt.out.String(), "confined like a member's") {
				t.Errorf("%s was not told the session is confined:\n%s", c.user, lt.out.String())
			}
			// the session still does what a session does: its tile, its (fresh) home
			if !strings.Contains(out, "TILE-WRITE-OK") || !strings.Contains(out, "HOME-WRITE-OK") {
				t.Errorf("%s's confined session can't write its tile or its home:\n%s", c.user, out)
			}
			if sysAdmin(out) {
				t.Errorf("%s's session on a tile they have not trusted can mount (CAP_SYS_ADMIN):\n%s", c.user, out)
			}
			lt.exit(h.m)
			h.idle(t, key)
			if after := treeHash(t, home); after != before {
				t.Fatalf("%s's REAL home was written from a fresh-home session:\n--- before\n%s\n--- after\n%s\n--- the session said\n%s", c.user, before, after, out)
			}
			if after := treeHash(t, own); after != ownBefore {
				t.Fatalf("%s's own tile was written from a session on bob's tile:\n--- before\n%s\n--- after\n%s\n--- the session said\n%s", c.user, ownBefore, after, out)
			}
			// on their own tile the admin's sandbox is the admin's: its
			// capabilities, and — as in every tile terminal since the mount
			// table was frozen (D307) — none of the mounts those attacks made
			mine := h.mustOpen(t, c.user, "apps/ws")
			out, _ = mine.run(`mkdir -p /mnt/y; mount -t tmpfs none /mnt/y 2>&1 && echo CAN-''MOUNT; ` + homeMountAttack(h.root, home, "apps/alice"))
			if !sysAdmin(out) {
				t.Errorf("%s's session on their own tile lost the admin's sandbox:\n%s", c.user, out)
			}
			if strings.Contains(out, "CAN-MOUNT") {
				t.Errorf("%s's session on their own tile mounted a filesystem:\n%s", c.user, out)
			}
			if _, err := os.Stat(filepath.Join(h.root, "apps", "alice", "planted-by-tile")); err == nil {
				t.Errorf("%s's session on their own tile wrote another tile through a remount:\n%s", c.user, out)
			}
			if rows := h.m.ListFor(key, "", nil); len(rows) != 1 || rows[0].Home.Mode != HomeOwn || rows[0].Home.Confined {
				t.Errorf("%s's row on their own tile: %+v", c.user, rows)
			}
			mine.exit(h.m)
			h.idle(t, key)
		})
	}
	// an admin who trusts the tile has the admin's sandbox there again
	h.m.noReadGuard = false
	trustNow(t, h.store, h.tiles, "carol", "apps/bob")
	lt := h.mustOpen(t, "carol", "apps/bob")
	if out, _ := lt.run(`echo CAPS=$(grep CapEff /proc/self/status)`); !sysAdmin(out) {
		t.Errorf("carol's session on a tile she trusted is still confined:\n%s", out)
	}
	lt.exit(h.m)
	h.idle(t, "carol")
	// …and so has the ROOT TOKEN, by an answer of its own (the seam,
	// signins/roottoken.go): someone who lives on the token is not locked
	// out of the real home on a person's tile
	src, _ := h.m.SigninSource(signins.RootTokenUser, "apps/bob")
	if _, err := h.store.TrustTile(signins.RootTokenUser, src, "card", src.Basis()); err != nil {
		t.Fatal(err)
	}
	home := HomeDir(h.root, ownerHomeKey)
	rt := h.mustOpen(t, "token", "apps/bob")
	out, _ := rt.run(`echo ROOT-''WROTE > ~/root-wrote; echo CAPS=$(grep CapEff /proc/self/status)`)
	if !sysAdmin(out) {
		t.Errorf("the root token's session on a tile it trusted is still confined:\n%s", out)
	}
	if rows := h.m.ListFor(ownerHomeKey, "", nil); len(rows) != 1 || rows[0].Home.Mode != HomeOwn || rows[0].Home.Confined {
		t.Errorf("the root token's row on a tile it trusted: %+v", rows)
	}
	rt.exit(h.m)
	h.idle(t, ownerHomeKey)
	if b, err := os.ReadFile(filepath.Join(home, "root-wrote")); err != nil || !strings.Contains(string(b), "ROOT-WROTE") {
		t.Fatalf("the root token's session on a tile it trusted did not write its real home: %q %v", b, err)
	}
}

// M1 and L1: bx agent in a shell — a session opened with a terminal's
// token. In the root token's shell on the workspace's tile it has the
// root token's real home, as a one-person install always had (the agent's
// own files land in homes/owner). In a shell that is on the tile's fresh home it
// is on its fresh home — also after its person trusted the tile and has another
// shell there with the real home: the token is that shell's, and an admin
// may be attached to it.
func TestFreshHomeBxAgentInAShell(t *testing.T) {
	h := newHomeLive(t)
	fake, bx, bins := homeBins(t)
	t.Setenv(agent.FakeEnv, fake+" --persist")
	h.m.BxPath = bx
	h.m.ExtraBinds = []sandbox.Bind{{Src: bins, Dst: bins, RO: true}}
	ownerHome := h.seedHome(t, ownerHomeKey)
	home := h.seedHome(t, "alice")

	// a one-person install: the root token's shell, bx agent in it
	shell := h.mustOpen(t, "token", "apps/ws")
	row := h.openAgent(t, h.tokenPrincipal(t, shell), AgentOpen{Cwd: "apps/ws"})
	if row.Home == nil || row.Home.Mode != HomeOwn || row.Home.Confined {
		t.Fatalf("bx agent in the root token's shell on the workspace's tile: %+v", row.Home)
	}
	agentSay(t, h.m, row.ID, "env")
	h.endAgent(t, row.ID)
	if ents, _ := os.ReadDir(filepath.Join(ownerHome, ".fakeacp", "sessions")); len(ents) == 0 {
		t.Fatal("the agent's own files are not in the root token's real home")
	}
	if _, err := os.Stat(filepath.Join(h.root, "data", homeCopiesDir)); !os.IsNotExist(err) {
		t.Fatalf("a one-person workspace has fresh homes after bx agent in a shell: %v", err)
	}
	shell.exit(h.m)
	h.idle(t, ownerHomeKey)

	// alice's shell on bob's tile is on its fresh home: so is its bx agent
	before := treeHash(t, home)
	onFresh := h.mustOpen(t, "alice", "apps/bob")
	row = h.openAgent(t, h.tokenPrincipal(t, onFresh), AgentOpen{Cwd: "apps/bob"})
	if row.Home.Mode != HomeFresh {
		t.Fatalf("bx agent in a fresh-home shell: %+v", row.Home)
	}
	h.endAgent(t, row.ID)
	// she trusts the tile and opens another shell there: that one's bx agent
	// has her real home — the fresh-home shell's still does not
	trustNow(t, h.store, h.tiles, "alice", "apps/bob")
	real := h.mustOpen(t, "alice", "apps/bob")
	if rows := h.m.ListFor("alice", "", nil); len(rows) != 2 {
		t.Fatalf("her two shells: %+v", rows)
	}
	row = h.openAgent(t, h.tokenPrincipal(t, onFresh), AgentOpen{Cwd: "apps/bob"})
	if row.Home.Mode != HomeFresh {
		t.Fatalf("bx agent in the fresh-home shell, with a real-home shell beside it: %+v", row.Home)
	}
	h.endAgent(t, row.ID)
	if after := treeHash(t, home); after != before {
		t.Fatalf("the fresh-home shell's agent sessions wrote her real home:\n%s\n---\n%s", before, after)
	}
	row = h.openAgent(t, h.tokenPrincipal(t, real), AgentOpen{Cwd: "apps/bob"})
	if row.Home.Mode != HomeOwn {
		t.Fatalf("bx agent in the real-home shell: %+v", row.Home)
	}
	h.endAgent(t, row.ID)
	onFresh.exit(h.m)
	real.exit(h.m)
	h.idle(t, "alice")
}

// M2: a start held in flight. The plan gives her real home (she trusts
// the tile); while the sandbox starts she takes the trust back, and the
// sweep sees no such session; when the session registers it is judged, and
// ended with the reason — it never runs on with her real home.
func TestFreshHomeStartInFlight(t *testing.T) {
	h := newHomeLive(t)
	home := h.seedHome(t, "alice")
	trustNow(t, h.store, h.tiles, "alice", "apps/bob")
	before := treeHash(t, home)
	held, goOn := make(chan struct{}), make(chan struct{})
	h.m.beforeRegister = func() { close(held); <-goOn }
	type opened struct {
		lt  *liveTerm
		why string
	}
	got := make(chan opened, 1)
	go func() {
		lt, why := h.openRaw(t, "alice", "apps/bob")
		got <- opened{lt, why}
	}()
	select {
	case <-held:
	case <-time.After(60 * time.Second):
		t.Fatal("the start never reached its registration")
	}
	h.m.beforeRegister = nil
	for _, tr := range h.store.Trusted("alice") {
		if _, err := h.store.Untrust("alice", tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := h.m.EndSigninSessionsOn("alice", "apps/bob", "untrusted"); n != 0 {
		t.Fatalf("the sweep ended %d sessions: none is listed yet", n)
	}
	close(goOn)
	o := <-got
	if o.lt == nil {
		t.Fatalf("the start: %s", o.why)
	}
	said := o.lt.untilEnd()
	if !strings.Contains(said, "had your real home") || !strings.Contains(said, "it belongs to bob") {
		t.Fatalf("the session that registered after the untrust was not ended with the reason:\n%s", said)
	}
	h.idle(t, "alice")
	if after := treeHash(t, home); after != before {
		t.Fatalf("her real home changed:\n%s\n---\n%s", before, after)
	}
	// the next one there is on a fresh home
	if out := h.once(t, "alice", "apps/bob", "true"); !strings.Contains(out, "fresh home for apps/bob") {
		t.Fatalf("the next session:\n%s", out)
	}
}
