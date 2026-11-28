//go:build linux && integration

// Run with: go test -tags=integration -run '^TestEncHomeTile' ./internal/term/
// As TestEncHomeLive* (enchome_linux_test.go): real sandboxes, the real
// homestore, xbin's gocryptfs. A tile's fresh home for a person whose home
// is encrypted, kept in their volume (hometile.go, homestore/tiles.go).
package term

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// inVolume runs script in a confined run with a's raw volume at /mnt/v (a
// lease of the test's own) and answers what it printed.
func (x *encLive) inVolume(t *testing.T, a homestore.Account, script string) string {
	t.Helper()
	l, err := x.store.Acquire(a)
	if err != nil {
		t.Fatalf("a lease to look into the volume: %v", err)
	}
	defer l.Release()
	b, done, err := confine.MountedVolume(l, "/mnt/v", true)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	res, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"sh", "-c", script}, Binds: []sandbox.Bind{b}, FSCaps: true, Timeout: time.Minute})
	if err != nil {
		t.Fatalf("a look into the volume: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	return string(res.Stdout)
}

// tileID is D255's id of user's home for tile.
func (x *encLive) tileID(t *testing.T, user, tile string) string {
	t.Helper()
	dir, err := x.m.freshHomeAt(HomeKey(x.who[user]), mustSource(t, x.tiles, user, tile))
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(dir)
}

// hostXattrs reports every extended attribute under dir — name or value —
// that holds needle, read as the host can: in sub-uid mode through a user
// namespace with the sandboxes' mapping (getfattr), else directly.
func hostXattrs(t *testing.T, dir, needle string) []string {
	t.Helper()
	if out, err := exec.Command("/usr/bin/unshare", "-U", "--map-root-user", "--map-auto",
		"/usr/bin/getfattr", "-R", "-P", "-d", "-m", "-", "--absolute-names", dir).Output(); err == nil {
		var hits []string
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, needle) {
				hits = append(hits, l)
			}
		}
		return hits
	}
	var hits []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		buf := make([]byte, 64<<10)
		n, err := unix.Llistxattr(p, buf)
		if err != nil {
			return nil
		}
		for _, name := range strings.Split(string(buf[:n]), "\x00") {
			if name == "" {
				continue
			}
			v := make([]byte, 64<<10)
			k, _ := unix.Lgetxattr(p, name, v)
			if strings.Contains(name, needle) || (k > 0 && bytes.Contains(v[:k], []byte(needle))) {
				hits = append(hits, p+": "+name)
			}
		}
		return nil
	})
	return hits
}

// noPlaintext fails when any of marks is on the host in plaintext: a name,
// a file's content or an extended attribute under the workspace or the
// test's temp dir.
func (x *encLive) noPlaintext(t *testing.T, when string, marks ...string) {
	t.Helper()
	for _, dir := range []string{x.root, os.TempDir()} {
		for _, mark := range marks {
			if hits := grepTree(dir, mark); len(hits) > 0 {
				t.Fatalf("%s: the plaintext %q is on the host under %s: %v", when, mark, dir, hits)
			}
			if hits := hostXattrs(t, dir, mark); len(hits) > 0 {
				t.Fatalf("%s: the plaintext %q is in an extended attribute on the host under %s: %v", when, mark, dir, hits)
			}
		}
	}
}

// A TILE'S FRESH HOME FOR A PERSON WHOSE HOME IS ENCRYPTED, end to end, with
// the sandboxes' users mapped to a sub-uid range and to xbind's uid alone:
// kept in their volume (tiles/<id>/home) — the host finds no name, content
// or extended attribute of it in plaintext, with the session open and
// after, and no mount; from inside, nothing of the real home by any path
// (~, the workspace's path, the mount table, ~/..); two tiles' homes are
// apart; the real home has none of them; trusting the tile gives the real
// home; the list says where each is kept, measured.
func TestEncHomeTileLive(t *testing.T) {
	for _, mode := range []string{"sub-uids", "single-uid"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "single-uid" {
				t.Setenv("PATH", t.TempDir()) // no newuidmap: the 1:1 map
			}
			ranged, why := sandbox.IDMapStatus(os.Getuid(), os.Getgid())
			if ranged != (mode == "sub-uids") {
				t.Skipf("this host can't run the %s half: %s", mode, why)
			}
			encTileLive(t, newEncLive(t))
		})
	}
}

func encTileLive(t *testing.T, x *encLive) {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	real, key := "REAL-"+stamp, "KEY-"+stamp
	x.once(t, "alice", "apps/alice", "echo "+real+" > ~/real-canary; mkdir -p ~/.ssh; echo "+key+" > ~/.ssh/id")
	acct := x.account("alice")
	home := HomeDir(x.root, "alice")
	mounts := hostMounts(x.root)
	name, mark, xname, xval := "TILE-NAME-"+stamp, "TILE-MARK-"+stamp, "user.TILE-XNAME-"+stamp, "TILE-XVAL-"+stamp

	lt := x.mustOpen(t, "alice", "apps/bob")
	out, ended := lt.run(readsHome(x.root, "alice") + "; echo " + mark + " > ~/" + name +
		`; python3 -c 'import os,sys; os.setxattr(os.path.expanduser("~/` + name + `"), sys.argv[1], sys.argv[2].encode())' ` + xname + " " + xval +
		"; echo XA=$(python3 -c 'import os; print(os.getxattr(os.path.expanduser(\"~/" + name + "\"), \"" + xname + "\").decode())')" +
		"; echo UP:; ls -a ~/..; echo :UP; echo MI:; cat /proc/self/mountinfo; echo :MI; echo ENV-HOME=$HOME; " + seesAll(real, "real-canary") + "; echo DONE-''OK")
	if ended || !strings.Contains(out, "DONE-OK") || !strings.Contains(out, "XA="+xval) || !strings.Contains(out, "ENV-HOME="+home) {
		t.Fatalf("alice's session on bob's tile:\n%s", lt.out.String())
	}
	for _, secret := range []string{real, key} {
		if strings.Contains(out, secret) {
			t.Fatalf("a session on bob's tile read %q of alice's real home:\n%s", secret, out)
		}
	}
	if hits := canaryHits(out); hits != "" {
		t.Fatalf("the real home's canary is somewhere in the tile session's tree:\n%s", hits)
	}
	if l := realHomeMounted(out, home); l != "" {
		t.Fatalf("the real home's path is a mount root in the tile's session: %s", l)
	}
	_, mi, _ := strings.Cut(out, "MI:")
	mi, _, _ = strings.Cut(mi, ":MI")
	homeLine := ""
	for _, l := range strings.Split(mi, "\n") {
		for _, bad := range []string{".enc", "/v/home", "/v/tiles", "tiles/", "home-copies", "bxhold"} {
			if strings.Contains(l, bad) {
				t.Fatalf("the tile session's mount table names %q: %s", bad, l)
			}
		}
		if f := strings.Fields(l); len(f) > 4 && f[4] == home {
			homeLine = l
		}
	}
	if !strings.Contains(homeLine, " - overlay ") {
		t.Fatalf("the tile session's home is not an overlay's clone:\n%s", mi)
	}
	t.Logf("the tile session's home, as its mount table has it: %s", homeLine)
	_, up, _ := strings.Cut(out, "UP:")
	up, _, _ = strings.Cut(up, ":UP")
	for _, l := range strings.Fields(up) {
		if l != "." && l != ".." && l != "alice" {
			t.Fatalf("~/.. in the tile's session holds %q:\n%s", l, up)
		}
	}
	if !strings.Contains(lt.out.String(), "This session has a fresh home for apps/bob") {
		t.Fatalf("the session did not say what its home is:\n%s", lt.out.String())
	}
	if rows := x.m.ListFor("alice", "", nil); len(rows) != 1 || rows[0].Home == nil || rows[0].Home.Mode != HomeFresh || rows[0].Home.Encryption != HomeEncrypted {
		t.Fatalf("the session's row: %+v", rows)
	}
	// with the session open: nothing in plaintext, no mount on the host
	x.noPlaintext(t, "with the session open", mark, name, xval, "TILE-XNAME-"+stamp)
	if m := mountsSince(x.root, mounts); len(m) > 0 {
		t.Fatalf("a mount is in the host's mount table: %v", m)
	}
	// where it is: inside the volume, beside the real home
	bob := x.tileID(t, "alice", "apps/bob")
	if got := x.inVolume(t, acct, "ls /mnt/v/tiles; cat /mnt/v/tiles/"+bob+"/home/"+name+" /mnt/v/home/real-canary"); !strings.Contains(got, bob) || !strings.Contains(got, mark) || !strings.Contains(got, real) {
		t.Fatalf("the volume:\n%s", got)
	}
	layer := filepath.Join(x.m.homeCopiesRoot("alice"), bob)
	if _, err := os.Lstat(filepath.Join(layer, "home")); err == nil {
		t.Fatal("a plaintext home/ was made under data/home-copies for an encrypted home")
	}
	if _, err := os.Stat(filepath.Join(layer, "meta.json")); err != nil {
		t.Fatalf("the tile's record: %v", err)
	}
	lt.exit(x.m)
	x.idle(t, "alice")
	waitHoldGone(t, x.store, acct)
	x.noPlaintext(t, "after the session", mark, name, xval, "TILE-XNAME-"+stamp)

	// the same tile again: as it was left; another tile: a home of its own;
	// the real home: none of the tile's
	if again := x.once(t, "alice", "apps/bob", "cat ~/"+name+"; ls -a ~"); !strings.Contains(again, mark) || strings.Contains(again, "real-canary") || !strings.Contains(again, ".bashrc") {
		t.Fatalf("back on bob's tile:\n%s", again)
	}
	other := x.once(t, "alice", "apps/other", "echo OTHER-''"+stamp+" > ~/other; ls -a ~; cat ~/"+name+" 2>&1")
	if strings.Contains(other, mark) || strings.Contains(other, real) {
		t.Fatalf("bob's other tile sees the first tile's home, or the real one:\n%s", other)
	}
	if own := x.once(t, "alice", "apps/alice", "cat ~/real-canary; ls -a ~; cat ~/"+name+" ~/other 2>&1"); !strings.Contains(own, real) || strings.Contains(own, mark) || strings.Contains(own, "OTHER-"+stamp) {
		t.Fatalf("the real home has a tile's files, or lost its own:\n%s", own)
	}
	// the list: both, kept encrypted, measured
	rows := x.m.HomeCopies("alice")
	if len(rows) != 2 {
		t.Fatalf("alice's homes on tiles: %+v", rows)
	}
	for _, r := range rows {
		if !r.Encrypted || r.Kept || r.Before || r.Bytes <= 0 || r.BytesAt != 0 || r.Sessions != 0 {
			t.Fatalf("a row: %+v", r)
		}
	}
	// trusted: the real, encrypted home
	trustNow(t, x.homeLive.store, x.tiles, "alice", "apps/bob")
	if tr := x.once(t, "alice", "apps/bob", "cat ~/real-canary; cat ~/"+name+" 2>&1"); !strings.Contains(tr, real) || strings.Contains(tr, mark) {
		t.Fatalf("on the trusted tile:\n%s", tr)
	}
	waitHoldGone(t, x.store, acct)
	x.noPlaintext(t, "at the end", mark, name, xval, "OTHER-"+stamp)
}

// The seal ends a tile-home session — and the real home's — saying why;
// no gocryptfs is left; while it is sealed a tile-home session is refused,
// "forget" is refused with nothing removed, and the list says each size as
// last measured, with when. gocryptfs killed -9 under a tile-home session
// ends it with the reason. Unsealed, the tile's home is as it was.
func TestEncHomeTileSealAndDeath(t *testing.T) {
	x := newEncLive(t)
	x.once(t, "alice", "apps/alice", "echo kept > ~/kept")
	acct := x.account("alice")
	x.once(t, "alice", "apps/bob", "echo ON-''BOB > ~/on-bob")
	if rows := x.m.HomeCopies("alice"); len(rows) != 1 || rows[0].Bytes <= 0 {
		t.Fatalf("measured before the seal: %+v", rows)
	}
	waitHoldGone(t, x.store, acct)
	lt := x.mustOpen(t, "alice", "apps/bob")
	a := x.mustOpen(t, "alice", "apps/alice")
	x.seal(true)
	accounts, ended, err := x.store.Seal("The vault was sealed, so this session — whose home is encrypted with it — was ended.")
	if err != nil || ended != 2 || len(accounts) != 1 {
		t.Fatalf("the seal: %v %d %v", accounts, ended, err)
	}
	for _, s := range []*liveTerm{lt, a} {
		if said := s.untilEnd(); !strings.Contains(said, "The vault was sealed") {
			t.Fatalf("a sealed session's last lines:\n%s", said)
		}
	}
	waitHoldGone(t, x.store, acct)
	if procs := encProcs(); len(procs) > 0 {
		t.Fatalf("gocryptfs left after the seal: %v", procs)
	}
	if _, why := x.open(t, "alice", "apps/bob"); !strings.Contains(why, "the vault is sealed") {
		t.Fatalf("a tile-home session while sealed: %q", why)
	}
	bob := x.tileID(t, "alice", "apps/bob")
	if _, _, err := x.m.ForgetHomeCopy("alice", bob, "forget"); err == nil || !strings.Contains(err.Error(), "the vault is sealed") || !strings.Contains(err.Error(), "nothing was removed") {
		t.Fatalf("forget while sealed: %v", err)
	}
	rows := x.m.HomeCopies("alice")
	if len(rows) != 1 || !rows[0].Encrypted || rows[0].Bytes <= 0 || rows[0].BytesAt == 0 {
		t.Fatalf("the list while sealed (the last measure, with when): %+v", rows)
	}
	if procs := encProcs(); len(procs) > 0 {
		t.Fatalf("the list started gocryptfs while sealed: %v", procs)
	}
	x.seal(false)
	if out := x.once(t, "alice", "apps/bob", "cat ~/on-bob"); !strings.Contains(out, "ON-BOB") {
		t.Fatalf("unsealed, bob's tile:\n%s", out)
	}
	// gocryptfs killed under a tile-home session
	waitHoldGone(t, x.store, acct)
	lt = x.mustOpen(t, "alice", "apps/bob")
	lt.run("true")
	procs := encProcs()
	if len(procs) != 1 {
		t.Fatalf("gocryptfs processes: %v", procs)
	}
	pid, _ := strconv.Atoi(strings.SplitN(procs[0], ":", 2)[0])
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if said := lt.untilEnd(); !strings.Contains(said, "Your home stopped being served") {
		t.Fatalf("gocryptfs killed: the tile session's last lines:\n%s", said)
	}
	x.idle(t, "alice")
	waitHoldGone(t, x.store, acct)
	if out := x.once(t, "alice", "apps/bob", "cat ~/on-bob"); !strings.Contains(out, "ON-BOB") {
		t.Fatalf("after the kill, bob's tile:\n%s", out)
	}
	waitHoldGone(t, x.store, acct)
}

// Forget removes that tile's home alone — from the volume, by a confined
// run — ending the session on it first and telling it why; the other
// tile's home and the real home are untouched; the next session there
// gets a new, seeded home.
func TestEncHomeTileForget(t *testing.T) {
	x := newEncLive(t)
	x.once(t, "alice", "apps/alice", "echo kept > ~/kept")
	acct := x.account("alice")
	x.once(t, "alice", "apps/bob", "echo ON-''BOB > ~/on-bob")
	x.once(t, "alice", "apps/other", "echo ON-''OTHER > ~/on-other")
	bob, other := x.tileID(t, "alice", "apps/bob"), x.tileID(t, "alice", "apps/other")
	live := x.mustOpen(t, "alice", "apps/bob")
	live.run("true")
	tile, ended, err := x.m.ForgetHomeCopy("alice", bob, "You had xbin forget this tile's home, so this session was ended.")
	if err != nil || tile != "apps/bob" || ended != 1 {
		t.Fatalf("forget: %q ended %d: %v", tile, ended, err)
	}
	if said := live.untilEnd(); !strings.Contains(said, "forget this tile's home") {
		t.Fatalf("the session on the forgotten home was not told:\n%s", said)
	}
	x.idle(t, "alice")
	got := x.inVolume(t, acct, "ls /mnt/v/tiles; cat /mnt/v/tiles/"+other+"/home/on-other /mnt/v/home/kept; ls /mnt/v/tiles/"+bob+" 2>&1; true")
	if strings.Contains(got, bob+"\n") || !strings.Contains(got, "ON-OTHER") || !strings.Contains(got, "kept") || !strings.Contains(got, "No such file") {
		t.Fatalf("the volume after forgetting bob's tile's home:\n%s", got)
	}
	if _, err := os.Lstat(filepath.Join(x.m.homeCopiesRoot("alice"), bob)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the forgotten tile's record is still there: %v", err)
	}
	if rows := x.m.HomeCopies("alice"); len(rows) != 1 || rows[0].ID != other {
		t.Fatalf("the list after the forget: %+v", rows)
	}
	if out := x.once(t, "alice", "apps/bob", "cat ~/on-bob 2>&1; ls -a ~"); strings.Contains(out, "ON-BOB") || !strings.Contains(out, ".bashrc") {
		t.Fatalf("after the forget, a new home on bob's tile:\n%s", out)
	}
	waitHoldGone(t, x.store, acct)
}

// The same in a VM session: the jail around the VMM attaches the tile
// home's clone, and the guest sees it through the jail's export — the
// tile's home, never the real one, nothing of it on the host in plaintext.
func TestEncHomeTileVM(t *testing.T) {
	x := newEncLive(t)
	x.m.VM = swapVM(t, x.root, x.m.Rootfs)
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	real, mark := "REAL-"+stamp, "TILE-VM-"+stamp
	x.once(t, "alice", "apps/alice", "echo "+real+" > ~/real-canary")
	acct := x.account("alice")
	x.once(t, "alice", "apps/bob", "echo FROM-NS-"+mark+" > ~/from-ns")
	lt, why := x.openQ(t, "alice", "apps/bob", "&vm=1")
	if lt == nil {
		t.Fatalf("alice's VM terminal on bob's tile: %s", why)
	}
	out, ended := lt.run("uname -r; cat ~/from-ns; cat ~/real-canary 2>&1; echo FROM-VM-" + mark + " > ~/from-vm; echo HOME=$HOME; " + seesAll(real, "real-canary") + "; echo VM-''DONE")
	if hits := canaryHits(out); hits != "" {
		t.Fatalf("the real home's canary is somewhere in the VM session's tree:\n%s", hits)
	}
	if ended || !strings.Contains(out, "VM-DONE") || !strings.Contains(out, "FROM-NS-"+mark) || strings.Contains(out, real) || !strings.Contains(out, "HOME="+HomeDir(x.root, "alice")) {
		t.Fatalf("alice's VM terminal on bob's tile:\n%s", lt.out.String())
	}
	if rows := x.m.ListFor("alice", "", nil); len(rows) != 1 || !rows[0].VM || rows[0].Home == nil || rows[0].Home.Mode != HomeFresh || rows[0].Home.Encryption != HomeEncrypted {
		t.Fatalf("the VM session's row: %+v", rows)
	}
	x.noPlaintext(t, "with the VM session open", mark, real)
	lt.exit(x.m)
	x.idle(t, "alice")
	waitHoldGone(t, x.store, acct)
	if got := x.inVolume(t, acct, "cat /mnt/v/tiles/"+x.tileID(t, "alice", "apps/bob")+"/home/from-vm; ls /mnt/v/home"); !strings.Contains(got, "FROM-VM-"+mark) || strings.Contains(got, "from-vm") {
		t.Fatalf("the VM's write is not in the tile's home in the volume, or is in the real home:\n%s", got)
	}
	x.noPlaintext(t, "after the VM session", mark, real)
}

// A SESSION ON ANY TILE OF A PLAINTEXT PERSON'S BLOCKS THEIR MOVE — on an
// untrusted tile (its fresh home) as on their own: the plain-use gate
// counts every session of theirs. The move takes the home alone: the next
// session on that tile has a NEW fresh home in the volume and says, once,
// that the earlier one was not carried over; the earlier one is kept
// where it was, untouched, listed as kept.
func TestFreshHomeSessionBlocksTheMove(t *testing.T) {
	x := newEncLive(t)
	x.seedHome(t, "alice") // a home from before: plaintext
	_, bx, _ := homeBins(t)
	pol := x.m.Homes.(*homestore.Policy)
	opts := homestore.MigrateOptions{Tool: bx, Busy: func() int { return x.m.LiveSessionsOf("alice") }, MarginPercent: 0.0001, MarginMin: 1 << 20}
	lt := x.mustOpen(t, "alice", "apps/bob")
	lt.run("echo ON-THE-''TILE > ~/tile-file")
	out, err := pol.Migrate(context.Background(), "alice", opts)
	if err != nil || out.Result != homestore.ResultNotMigrated || !strings.Contains(out.Why, "session") {
		t.Fatalf("a move with a fresh-home session open: %+v %v", out, err)
	}
	lt.exit(x.m)
	x.idle(t, "alice")
	for deadline := time.Now().Add(20 * time.Second); x.store.PlainUses("alice") > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the fresh-home session's plain use was never released")
		}
	}
	layer, _ := x.m.freshHomeAt("alice", mustSource(t, x.tiles, "alice", "apps/bob"))
	before := treeHash(t, filepath.Join(layer, "home"))
	out, err = pol.Migrate(context.Background(), "alice", opts)
	if err != nil || out.Result != homestore.ResultEncrypted {
		t.Fatalf("the move once no session is open: %+v %v", out, err)
	}
	got := x.once(t, "alice", "apps/bob", "cat ~/tile-file 2>&1; ls -a ~")
	if strings.Contains(got, "ON-THE-TILE") || !strings.Contains(got, ".bashrc") || !strings.Contains(got, "was not carried over") {
		t.Fatalf("the tile after the move (a new fresh home, and the note):\n%s", got)
	}
	if again := x.once(t, "alice", "apps/bob", "true"); strings.Contains(again, "was not carried over") {
		t.Fatal("the note was said twice")
	}
	if after := treeHash(t, filepath.Join(layer, "home")); after != before {
		t.Fatal("the earlier tile home changed")
	}
	kept := false
	for _, r := range x.m.HomeCopies("alice") {
		kept = kept || (r.Kept && strings.HasSuffix(r.ID, keptID))
	}
	if !kept {
		t.Fatalf("the earlier tile home is not listed as kept: %+v", x.m.HomeCopies("alice"))
	}
}

// The plain use of a FRESH-home session is given back on the real release
// path, after the session's process is reaped and the session removed
// (the data-loss reviewer's probe).
func TestFreshHomePlainUseReleasedAfterTheSession(t *testing.T) {
	h := newHomeLive(t)
	m := h.m
	var lt *liveTerm
	ready := make(chan struct{})
	rw := &releaseWatch{fakeHomes: &fakeHomes{look: map[string]homestore.Home{"alice": {Why: homestore.WhyExisting, Says: "made before"}}},
		m: m, report: make(chan string, 4)}
	var pid int
	rw.pid = func() int { <-ready; return pid }
	rw.id = func() string { <-ready; return lt.id }
	m.Homes = rw
	lt = h.mustOpen(t, "alice", "apps/bob")
	if out, _ := lt.run("echo FRESH-$((6*7)) > ~/mark; cat ~/mark"); !strings.Contains(out, "FRESH-42") {
		t.Fatalf("the fresh-home session: %s", out)
	}
	m.mu.Lock()
	s := m.sessions[lt.id]
	m.mu.Unlock()
	if s == nil || s.home.plan.mode != HomeFresh || s.home.dir == "" {
		t.Fatalf("not a fresh-home session: %+v", s)
	}
	pid = s.cmd.Process.Pid
	close(ready)
	if n := rw.uses("alice"); n != 1 {
		t.Fatalf("the fresh-home session holds %d plain uses", n)
	}
	lt.exit(m)
	select {
	case why := <-rw.report:
		if why != "released after the session's process was reaped and the session removed" {
			t.Fatal(why)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the fresh-home session's plain use was never released")
	}
	if n := rw.uses("alice"); n != 0 {
		t.Fatalf("after the session: %d uses", n)
	}
}

// A file of a tile home handed out of the session — to a process outside
// it (the tile's backend, played by the test) — keeps that overlay alive:
// the next session on the tile cannot have its home mounted again, and
// says what is true (the security review's F2), not "needs Linux 5.11".
func TestEncHomeTileHeldOutside(t *testing.T) {
	x := newEncLive(t)
	x.once(t, "alice", "apps/alice", "echo kept > ~/kept")
	keep := x.mustOpen(t, "alice", "apps/alice") // keeps the hold up
	sock := filepath.Join(x.root, "apps", "bob", "fd.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_ = os.Chmod(sock, 0o777)
	got := make(chan int, 1)
	go func() {
		c, err := ln.AcceptUnix()
		if err != nil {
			got <- -1
			return
		}
		defer c.Close()
		buf, oob := make([]byte, 8), make([]byte, 64)
		_, n, _, _, _ := c.ReadMsgUnix(buf, oob)
		msgs, _ := syscall.ParseSocketControlMessage(oob[:n])
		for _, m := range msgs {
			if fds, err := syscall.ParseUnixRights(&m); err == nil && len(fds) > 0 {
				got <- fds[0]
				return
			}
		}
		got <- -1
	}()
	lt := x.mustOpen(t, "alice", "apps/bob")
	lt.run(`python3 -c 'import os,socket,sys; s=socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); socket.send_fds(s,[b"x"],[os.open(os.path.expanduser("~"),os.O_RDONLY)])' ` + sock)
	fd := <-got
	if fd < 0 {
		t.Fatal("no fd came out of the session")
	}
	defer syscall.Close(fd)
	lt.exit(x.m)
	for deadline := time.Now().Add(20 * time.Second); len(x.m.ListFor("alice", "", nil)) > 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the tile session is still there")
		}
	}
	_, why := x.open(t, "alice", "apps/bob")
	if !strings.Contains(why, "a process outside your sessions still holds this tile's home open") || strings.Contains(why, "5.11") {
		t.Fatalf("a session while the old overlay is held outside: %q", why)
	}
	keep.exit(x.m)
}

// seesAll is a script that looks for the real home's canary in the WHOLE
// tree a session can see — every name on every mount (not /proc, /sys) and
// the content of every file outside the rootfs's own mount — and prints
// each hit after SEEN: (the security review's F3: a look at ~'s top and
// at the mount table's strings is not a search).
func seesAll(content, name string) string {
	split := func(v string) string { return v[:1] + "''" + v[1:] } // (the echoed command line never holds the needle)
	return `echo SEEN-BEGIN; find / \( -path /proc -o -path /sys \) -prune -o -name '` + split(name) + `' -print 2>/dev/null | sed 's/^/SEEN: /'; ` +
		`for m in $(awk '$5 != "/" && $5 !~ "^/(proc|sys|dev)" {print $5}' /proc/self/mountinfo); do grep -rlsF '` + split(content) + `' "$m" 2>/dev/null; done | sed 's/^/SEEN: /'; echo SEEN-END`
}

// canaryHits are the hits seesAll printed ("" none).
func canaryHits(out string) string {
	_, rest, _ := strings.Cut(out, "SEEN-BEGIN")
	rest, _, _ = strings.Cut(rest, "SEEN-END")
	var hits []string
	for _, l := range strings.Split(rest, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "SEEN: ") {
			hits = append(hits, strings.TrimSpace(l))
		}
	}
	return strings.Join(hits, "\n")
}
