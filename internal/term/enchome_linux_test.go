//go:build linux && integration

// Run with: go test -tags=integration -run '^TestEncHomeLive' ./internal/term/
// Needs user namespaces, FUSE in one, a rootfs (XBIN_TEST_ROOTFS or the
// repo's .rootfs) and xbin's gocryptfs with -xbin-fuse-fd (XBIN_GOCRYPTFS);
// skips otherwise — FAILS under XBIN_E2E_REQUIRE. Real sandboxes, the real
// homestore: D254's sessions (enchome.go).
package term

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/vault"
)

// encLive is homeLive with people's homes kept by a real Store: accounts'
// uids in a map of the test's, a vault the test seals and unseals.
type encLive struct {
	*homeLive
	store  *homestore.Store
	mu     sync.Mutex
	uids   map[string]string
	sealed bool
	off    bool // the operator's switch (--homes-encrypt=off)
	opts   homestore.Options
	policy *homestore.Policy
}

func newEncLive(t *testing.T) *encLive {
	t.Helper()
	bin := os.Getenv("XBIN_GOCRYPTFS")
	skip := func(why string) {
		if os.Getenv("XBIN_E2E_REQUIRE") != "" {
			t.Fatalf("XBIN_E2E_REQUIRE: %s", why)
		}
		t.Skip(why)
	}
	if err := homestore.CheckGocryptfs(bin); err != nil {
		skip("no gocryptfs with -xbin-fuse-fd (XBIN_GOCRYPTFS): " + err.Error())
	}
	h := newHomeLive(t)
	x := &encLive{homeLive: h, uids: map[string]string{}}
	derive := func(label string) ([]byte, error) {
		x.mu.Lock()
		sealed := x.sealed
		x.mu.Unlock()
		if sealed {
			return nil, vault.ErrSealed
		}
		sum := sha256.Sum256([]byte("enclive/" + label))
		return sum[:], nil
	}
	x.opts = homestore.Options{
		Root: h.root, Gocryptfs: bin, Derive: derive, Isolated: true,
		EndSessions: func(a homestore.Account, why string) int { return h.m.EndEncryptedHomes(a.ID, why) },
		Ended:       func(a homestore.Account, why string) { h.m.EndDeadEncryptedHomes(a.ID, why) },
	}
	x.store = homestore.New(x.opts)
	if err := x.store.Probe(); err != nil {
		skip("an encrypted home cannot be mounted here: " + err.Error())
	}
	n := 0
	x.policy = &homestore.Policy{
		Store: x.store,
		UID: func(id string) (string, bool) {
			x.mu.Lock()
			defer x.mu.Unlock()
			if _, ok := h.who[id]; !ok || id == "token" {
				return "", false
			}
			return x.uids[id], true
		},
		EnsureUID: func(id string) (string, error) {
			x.mu.Lock()
			defer x.mu.Unlock()
			if x.uids[id] == "" {
				n++
				sum := sha256.Sum256([]byte(fmt.Sprintf("uid/%s/%d", id, n)))
				x.uids[id] = fmt.Sprintf("%x", sum[:16])
			}
			return x.uids[id], nil
		},
		Sealed: func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.sealed },
		Off:    func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.off },
	}
	h.m.Homes = x.policy
	h.m.SeedFiles = func() map[string][]byte {
		return map[string][]byte{".bashrc": []byte("# the skeleton's bashrc\n"), ".zshrc": []byte("# the skeleton's zshrc\n")}
	}
	t.Cleanup(func() {
		// (after the sessions have gone: homeLive's cleanup runs later, LIFO)
		if err := x.store.Close(); err != nil {
			t.Errorf("closing the store: %v", err)
		}
		if procs := encProcs(); len(procs) > 0 {
			t.Errorf("left running: %v", procs)
		}
	})
	return x
}

// restart gives the sessions a new Store over the same homes — the next
// xbind's — once the last one was closed (xbind stopped).
func (x *encLive) restart(t *testing.T) {
	t.Helper()
	x.store = homestore.New(x.opts)
	if err := x.store.Probe(); err != nil {
		t.Fatalf("the next store's probe: %v", err)
	}
	x.policy.Store = x.store
}

func (x *encLive) seal(on bool) {
	x.mu.Lock()
	x.sealed = on
	x.mu.Unlock()
}

func (x *encLive) account(id string) homestore.Account {
	x.mu.Lock()
	defer x.mu.Unlock()
	return homestore.Account{ID: id, Instance: x.uids[id]}
}

// encProcs lists the gocryptfs processes this test process started.
func encProcs() []string {
	var out []string
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(b) == 0 {
			continue
		}
		cmd := strings.ReplaceAll(string(b), "\x00", " ")
		if strings.Contains(cmd, "gocryptfs") && strings.Contains(cmd, "xbin-fuse-fd") && procUnder(e.Name(), os.Getpid()) {
			out = append(out, e.Name()+": "+cmd)
		}
	}
	return out
}

// hostMounts are the lines of the host's mount tables (this process's and
// pid 1's) that are this test's: they name its workspace, a home volume
// (homes/.enc) or a hold's private tmpfs. Nothing else — other processes on
// the machine (another xbind's tile data, another test's sandboxes) mount
// and unmount as they run, and say nothing about these homes.
func hostMounts(root string) []string {
	var out []string
	for _, p := range []string{"/proc/self/mountinfo", "/proc/1/mountinfo"} {
		b, _ := os.ReadFile(p)
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, root) || strings.Contains(l, "bxhold.") || strings.Contains(l, "homes/.enc") {
				out = append(out, p+": "+l)
			}
		}
	}
	return out
}

// mountsSince is what hostMounts has now that it did not have in before.
func mountsSince(root string, before []string) []string {
	had := map[string]int{}
	for _, l := range before {
		had[l]++
	}
	var out []string
	for _, l := range hostMounts(root) {
		if had[l] > 0 {
			had[l]--
			continue
		}
		out = append(out, l)
	}
	return out
}

// grepTree reports every file under dir whose name or content holds
// needle, but under a directory whose path ends in one of skip.
func grepTree(dir, needle string, skip ...string) []string {
	var hits []string
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		for _, s := range skip {
			if fi.IsDir() && strings.HasSuffix(p, string(filepath.Separator)+s) {
				return filepath.SkipDir
			}
		}
		if strings.Contains(fi.Name(), needle) {
			hits = append(hits, p+" (name)")
		}
		if fi.Mode().IsRegular() && fi.Size() < 64<<20 {
			if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), needle) {
				hits = append(hits, p)
			}
		}
		return nil
	})
	return hits
}

// A new account's home is born encrypted at its first session: the host
// finds only ciphertext under homes/.enc/<id>.<instance> — no plaintext
// name or content under the workspace or the test's temp dir — and no
// mount, while the session is open; the skeleton's dotfiles are in it,
// mode 0644; two terminals and a coding-agent session share it; the row
// says "encrypted"; it is there again in the next session.
func TestEncHomeLiveSessions(t *testing.T) {
	x := newEncLive(t)
	mounts := hostMounts(x.root)
	marker := fmt.Sprintf("PLAIN-%d-MARK", time.Now().UnixNano())
	a := x.mustOpen(t, "alice", "apps/alice")
	out, ended := a.run("stat -c '%a %s' ~/.bashrc ~/.zshrc; cat ~/.bashrc; echo " + marker + " > ~/" + marker + ".txt; echo " + marker + " >> ~/notes; echo HOME=$HOME; echo WROTE-''OK")
	if ended || !strings.Contains(out, "WROTE-OK") || !strings.Contains(out, "HOME="+HomeDir(x.root, "alice")) {
		t.Fatalf("the first session:\n%s", out)
	}
	if !strings.Contains(out, "644 24") || !strings.Contains(out, "644 23") || !strings.Contains(out, "the skeleton's bashrc") {
		t.Fatalf("the skeleton in a new encrypted home:\n%s", out)
	}
	if !strings.Contains(a.out.String(), "stored encrypted on this host") {
		t.Fatalf("the first session did not say where its new home is kept:\n%s", a.out.String())
	}
	acct := x.account("alice")
	if acct.Instance == "" {
		t.Fatal("alice was given no instance")
	}
	if _, err := os.Lstat(HomeDir(x.root, "alice")); err == nil {
		t.Fatal("a plaintext homes/alice exists beside the encrypted home")
	}
	if fi, err := os.Stat(filepath.Join(x.root, "homes", ".enc", acct.ID+"."+acct.Instance, "vol", "gocryptfs.conf")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("the volume: %v", err)
	}
	// with the session open: ciphertext only, and no mount on the host
	for _, dir := range []string{x.root, os.TempDir()} {
		if hits := grepTree(dir, marker); len(hits) > 0 {
			t.Fatalf("the plaintext is on the host under %s: %v", dir, hits)
		}
	}
	if m := mountsSince(x.root, mounts); len(m) > 0 {
		t.Fatalf("a home's mount is in the host's mount table: %v", m)
	}
	// the row
	rows := x.m.ListFor("alice", "", nil)
	if len(rows) != 1 || rows[0].Home == nil || rows[0].Home.Encryption != HomeEncrypted || rows[0].Home.EncryptionWhy != "" {
		t.Fatalf("the row: %+v", rows)
	}
	// a second terminal at once: the same home, both ways
	b := x.mustOpen(t, "alice", "apps/alice")
	if out, _ := b.run("cat ~/" + marker + ".txt; echo FROM-''B >> ~/notes"); !strings.Contains(out, marker) {
		t.Fatalf("the second session does not see the first's write:\n%s", out)
	}
	if out, _ := a.run("cat ~/notes"); !strings.Contains(out, "FROM-B") {
		t.Fatalf("the first session does not see the second's:\n%s", out)
	}
	if strings.Contains(b.out.String(), "stored encrypted on this host") {
		t.Fatal("a later session said the home is new")
	}
	if n := x.store.Open(acct); n != 2 {
		t.Fatalf("leases on alice's home with two sessions: %d", n)
	}
	// a coding-agent session: the same home
	fake, bx, bins := homeBins(t)
	t.Setenv(agent.FakeEnv, fake)
	x.m.BxPath = bx
	x.m.ExtraBinds = []sandbox.Bind{{Src: bins, Dst: bins, RO: true}}
	x.m.AgentPolicy = delegation.OpenPolicy{}
	row := x.openAgent(t, x.who["alice"], AgentOpen{Cwd: "apps/alice", Mode: "auto"})
	if row.Home == nil || row.Home.Encryption != HomeEncrypted {
		t.Fatalf("the agent session's row: %+v", row.Home)
	}
	if said := agentSay(t, x.m, row.ID, "fakeacp-steps: cat ~/"+marker+".txt && echo FROM-AGENT >> ~/notes"); !strings.Contains(said, marker) {
		t.Fatalf("the agent session does not see the home: %q", said)
	}
	if out, _ := a.run("cat ~/notes"); !strings.Contains(out, "FROM-AGENT") {
		t.Fatalf("the terminal does not see the agent's write:\n%s", out)
	}
	x.endAgent(t, row.ID)
	a.exit(x.m)
	b.exit(x.m)
	x.idle(t, "alice")
	waitHoldGone(t, x.store, acct)
	// (what an agent SAID is in its transcript, data/agent-history — plaintext
	// on the host: not the home, and not this release's (the plan's §1.5,
	// decision 6a, WP9). The agent here printed the marker)
	for _, dir := range []string{x.root, os.TempDir()} {
		if hits := grepTree(dir, marker, "data/agent-history"); len(hits) > 0 {
			t.Fatalf("the plaintext is on the host after the sessions under %s: %v", dir, hits)
		}
	}
	// the next session: it is all there
	if out := x.once(t, "alice", "apps/alice", "cat ~/notes ~/"+marker+".txt"); !strings.Contains(out, "FROM-B") || !strings.Contains(out, "FROM-AGENT") || !strings.Contains(out, marker) {
		t.Fatalf("the next session's home:\n%s", out)
	}
}

// waitHoldGone waits until a's home has no lease and its hold is gone.
func waitHoldGone(t *testing.T, s *homestore.Store, a homestore.Account) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); s.Open(a) > 0 || len(encProcs()) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s's home is still open: %d leases, %v", a.ID, s.Open(a), encProcs())
		}
	}
}

// Every session gives its lease back, on every path: 200 open/close cycles
// — a few at once — leave no lease, no hold and no gocryptfs.
func TestEncHomeLiveCycles(t *testing.T) {
	x := newEncLive(t)
	x.once(t, "alice", "apps/alice", "echo 0 > ~/cycles")
	acct := x.account("alice")
	n := 200
	if testing.Short() {
		n = 20
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := 1; i <= n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			lt, why := x.openRaw(t, "alice", "apps/alice")
			if lt == nil {
				t.Errorf("cycle %d: %s", i, why)
				return
			}
			if i%3 == 0 { // some are killed before their shell has done anything
				for lt.id == "" {
					if lt.read() {
						return
					}
				}
				x.m.Kill(lt.id)
				lt.untilEnd()
				return
			}
			if out, ended := lt.run(fmt.Sprintf("echo %d >> ~/cycles", i)); ended {
				t.Errorf("cycle %d ended early:\n%s", i, out)
			}
			lt.exit(x.m)
		}(i)
	}
	wg.Wait()
	for _, s := range x.m.sorted() {
		s.kill()
	}
	x.idle(t, "alice")
	waitHoldGone(t, x.store, acct)
	// every cycle that ran its shell wrote its line: one each, and the first
	want := 1
	for i := 1; i <= n; i++ {
		if i%3 != 0 {
			want++
		}
	}
	out := x.once(t, "alice", "apps/alice", "echo LINES=$(wc -l < ~/cycles)")
	if !strings.Contains(out, fmt.Sprintf("LINES=%d\r", want)) && !strings.Contains(out, fmt.Sprintf("LINES=%d\n", want)) {
		t.Fatalf("the home after the cycles (want %d lines):\n%s", want, out)
	}
	waitHoldGone(t, x.store, acct)
}

// gocryptfs, or the hold's init, killed -9 under a session: the session
// ends with the reason in its last lines, nothing is left mounted or
// running, and the next session works on the home as it was.
func TestEncHomeLiveDeath(t *testing.T) {
	x := newEncLive(t)
	mounts := hostMounts(x.root)
	x.once(t, "alice", "apps/alice", "echo kept > ~/kept")
	acct := x.account("alice")
	for _, victim := range []string{"gocryptfs", "the hold's init"} {
		a := x.mustOpen(t, "alice", "apps/alice")
		procs := encProcs()
		if len(procs) != 1 {
			t.Fatalf("%s: gocryptfs processes: %v", victim, procs)
		}
		pid, _ := strconv.Atoi(strings.SplitN(procs[0], ":", 2)[0])
		if victim != "gocryptfs" {
			pid = parentOf(pid)
		}
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		said := a.untilEnd()
		if !strings.Contains(said, "Your home stopped being served") {
			t.Fatalf("%s killed: the session's last lines:\n%s", victim, said)
		}
		x.idle(t, "alice")
		waitHoldGone(t, x.store, acct)
		if m := mountsSince(x.root, mounts); len(m) > 0 {
			t.Fatalf("%s killed: a mount is left on the host: %v", victim, m)
		}
		if out := x.once(t, "alice", "apps/alice", "cat ~/kept"); !strings.Contains(out, "kept") {
			t.Fatalf("%s killed: the next session's home:\n%s", victim, out)
		}
		waitHoldGone(t, x.store, acct)
	}
}

// xbind's stop as a service manager makes it. systemd's stop
// (KillMode=control-group, the unit's default) sends SIGTERM to every
// process of xbind's unit at once — the home's hold, its gocryptfs, the
// session's shell — and xbind then stops in order (boot/serve.go): it hangs
// up the terminals on encrypted homes while their homes are still served
// (HangUpEncryptedHomes) and only then ends the homes' holds (Store.Close).
// What the shell writes on its way out — its history, an EXIT trap's
// file — is in the home at the next start. Through v0.3.88 the hold and gocryptfs
// exited on that SIGTERM, and the holds ended before the terminals: the
// shell was killed as its home went, and what it would have written was
// lost (a home that is not encrypted outlives xbind, and gets it).
func TestEncHomeLiveStopKeepsTheHangup(t *testing.T) {
	x := newEncLive(t)
	x.once(t, "alice", "apps/alice", "true") // her home, made
	lt := x.mustOpen(t, "alice", "apps/alice")
	if out, ended := lt.run(`trap 'echo kept-on-the-way-out > ~/on-exit' EXIT; history -s typed-before-the-stop`); ended {
		t.Fatalf("the terminal ended:\n%s", out)
	}
	procs := encProcs()
	if len(procs) != 1 {
		t.Fatalf("gocryptfs processes: %v", procs)
	}
	gc, _ := strconv.Atoi(strings.SplitN(procs[0], ":", 2)[0])
	var shell int
	for _, s := range x.m.sorted() {
		if s.home.enc != nil {
			shell = s.cmd.Process.Pid
		}
	}
	if shell == 0 {
		t.Fatal("no session on the encrypted home")
	}
	// the service manager's stop signal, to every process of the stack and
	// of the session
	for _, pid := range []int{gc, parentOf(gc), shell} {
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			t.Fatalf("SIGTERM to %d: %v", pid, err)
		}
	}
	// xbind's stop
	if hung, left := x.m.HangUpEncryptedHomes(); hung != 1 || left != 0 {
		t.Fatalf("hung up %d terminals, %d still there (want 1, 0)", hung, left)
	}
	said := lt.untilEnd()
	if strings.Contains(said, "Your home stopped being served") {
		t.Fatalf("the terminal was ended by its home's going, not by its hangup:\n%s", said)
	}
	if err := x.store.Close(); err != nil {
		t.Fatalf("closing the store: %v", err)
	}
	if procs := encProcs(); len(procs) > 0 {
		t.Fatalf("left running after the store closed: %v", procs)
	}
	// the next xbind
	x.restart(t)
	out := x.once(t, "alice", "apps/alice", "cat ~/on-exit; grep -c typed-before-the-stop ~/.bash_history")
	if !strings.Contains(out, "kept-on-the-way-out") {
		t.Fatalf("what the shell wrote on its way out is not in the home:\n%s", out)
	}
	if !strings.Contains(out, "\n1\r") && !strings.Contains(out, "\n1\n") {
		t.Fatalf("the shell's history did not reach the home:\n%s", out)
	}
}

func parentOf(pid int) int {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
	n, _ := strconv.Atoi(f[1])
	return n
}

// The vault's seal ends the sessions on encrypted homes, saying why, and
// their hold; while it is sealed a new session of that person is refused,
// and so is one of a person whose home would be born encrypted, and one of
// a person whose plaintext home would be replaced by an encrypted one —
// told to ask an admin to unseal it, nothing made; unsealed, all is as it
// was.
func TestEncHomeLiveSeal(t *testing.T) {
	x := newEncLive(t)
	x.once(t, "alice", "apps/alice", "echo kept > ~/kept")
	acct := x.account("alice")
	carol := x.seedHome(t, "carol") // a plaintext home, from before
	carolWas := treeHash(t, carol)
	a := x.mustOpen(t, "alice", "apps/alice")
	x.seal(true)
	accounts, ended, err := x.store.Seal("The vault was sealed, so this session — whose home is encrypted with it — was ended.")
	if err != nil || ended != 1 || len(accounts) != 1 || accounts[0] != acct {
		t.Fatalf("the seal: %v %d %v", accounts, ended, err)
	}
	if said := a.untilEnd(); !strings.Contains(said, "The vault was sealed") {
		t.Fatalf("the sealed session's last lines:\n%s", said)
	}
	waitHoldGone(t, x.store, acct)
	if _, why := x.open(t, "carol", "apps/ws"); !strings.Contains(why, "the vault is sealed") || !strings.Contains(why, "ask an admin to unseal it") {
		t.Fatalf("carol's session while sealed (her plaintext home to be replaced): %q", why)
	}
	if treeHash(t, carol) != carolWas || len(x.store.Volumes()) != 1 {
		t.Fatalf("a refused replacement changed carol's home or made a volume: %+v", x.store.Volumes())
	}
	if _, why := x.open(t, "alice", "apps/alice"); !strings.Contains(why, "the vault is sealed") {
		t.Fatalf("alice's session while sealed: %q", why)
	}
	if _, why := x.open(t, "root", "apps/ws"); !strings.Contains(why, "the vault is sealed") || !strings.Contains(why, "to be created encrypted") {
		t.Fatalf("a new account's first session while sealed: %q", why)
	}
	if _, err := os.Lstat(HomeDir(x.root, "root")); err == nil {
		t.Fatal("a plaintext home was made for an account whose home would be encrypted")
	}
	x.seal(false)
	if out := x.once(t, "alice", "apps/alice", "cat ~/kept"); !strings.Contains(out, "kept") {
		t.Fatalf("unsealed: %s", out)
	}
}

// procUnder reports whether pid descends from ancestor.
func procUnder(pid string, ancestor int) bool {
	for i := 0; i < 64 && pid != "" && pid != "0" && pid != "1"; i++ {
		if pid == fmt.Sprint(ancestor) {
			return true
		}
		b, err := os.ReadFile(filepath.Join("/proc", pid, "stat"))
		if err != nil {
			return false
		}
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
		if len(f) < 2 {
			return false
		}
		pid = f[1]
	}
	return false
}
