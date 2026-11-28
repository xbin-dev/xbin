//go:build linux && integration

package homestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// tileFixtureScript fills a tile home at /home/h: files, a directory, a
// link, an attribute — and, argv[1] "1", a file of another uid; argv[2] is
// what marks this tree's files; argv[3] "1" adds what the volume cannot be
// given (an overlay's own attribute).
const tileFixtureScript = `
import os, sys
h, multi, mark, bad = "/home/h", sys.argv[1] == "1", sys.argv[2], sys.argv[3] == "1"
os.makedirs(h + "/.config/tool", exist_ok=True)
for i in range(24):
    with open("%s/f%02d" % (h, i), "wb") as f:
        f.write(("%s %d\n" % (mark, i)).encode() * (i + 1))
with open(h + "/.config/tool/login", "w") as f:
    f.write("login of " + mark + "\n")
os.chmod(h + "/.config/tool/login", 0o600)
os.symlink(".config/tool/login", h + "/login-link")
os.setxattr(h + "/f01", "user.mark", mark.encode())
if multi:
    with open(h + "/theirs", "w") as f:
        f.write("another uid's\n")
    os.chown(h + "/theirs", 1000, 1000)
if bad:
    os.setxattr(h + "/f02", "user.overlay.opaque", b"y")
    try:
        os.mknod(h + "/wh", 0o20600, 0)  # an overlay's whiteout (0:0)
    except OSError:
        pass
if sys.argv[4] == "1":
    os.utime(h + "/f03", (32503680000, 32503680000))  # the year 3000: past what the volume keeps
print("tile fixture ok")
`

// fixtureTile makes data/home-copies/<id>/<tile>/home, as D255 keeps a
// plaintext person's tile home, and fills it in a sandbox.
func (w *world) fixtureTile(id, tile, mark string, bad bool) string {
	return w.fixtureTileWith(id, tile, mark, bad, false)
}

// fixtureTileWith is fixtureTile, with a file whose mtime the volume does
// not keep (late).
func (w *world) fixtureTileWith(id, tile, mark string, bad, late bool) string {
	w.t.Helper()
	dir := filepath.Join(w.root, "data", "home-copies", id, tile, "home")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.t.Fatal(err)
	}
	multi, b := "0", "0"
	if rangeModeNow() {
		multi = "1"
	}
	if bad {
		b = "1"
	}
	l := "0"
	if late {
		l = "1"
	}
	out := w.runSpec(nil, func(s *sandbox.Spec) {
		s.Binds = append(s.Binds, sandbox.Bind{Src: dir, Dst: "/home/h"})
		s.Entry, s.Argv = "/usr/bin/python3", []string{"python3", "-I", "-c", tileFixtureScript, multi, mark, b, l}
	}, "")
	if !strings.Contains(out, "tile fixture ok") {
		w.t.Fatalf("the tile fixture: %s", out)
	}
	return dir
}

// volumeTileSum is bx __treesum of a tile home in a's volume, through a
// hold of the volume alone (as volumeSum).
func (w *world) volumeTileSum(o MigrateOptions, a Account, tile string) hometree.Sum {
	w.t.Helper()
	h, gone, err := w.s.startVolumeHold(a, nil)
	if err != nil {
		w.t.Fatalf("open %s's volume: %v", a.ID, err)
	}
	defer gone()
	defer func() { _ = h.End() }()
	b, done, err := confine.MountedVolume(rawOf{h}, volMount, true)
	if err != nil {
		w.t.Fatal(err)
	}
	defer done()
	sum, err := w.s.treesum(context.Background(), o, []sandbox.Bind{b}, volMount+"/tiles/"+tile+"/home")
	if err != nil {
		w.t.Fatalf("treesum of %s's tile home %s: %v", a.ID, tile, err)
	}
	return sum
}

const (
	mtA = "hc_aaaaaaaaaaaaaaaaaaaaaaaa"
	mtB = "hc_bbbbbbbbbbbbbbbbbbbbbbbb"
	mtC = "hc_cccccccccccccccccccccccc"
)

// withTiles is o taking the two tile homes.
func withTiles(o MigrateOptions, _ ...string) MigrateOptions {
	o.TileLabel = func(id string) string { return "apps/" + id[len(id)-1:] }
	return o
}

// A MIGRATION TAKES THE PERSON'S TILE HOMES: each moved into its own
// directory of the volume, byte for byte (each tree's digest is its
// source's), all made the volume's in the flip's one write (the state
// names each with its digest; xbind's record lists them moved in and
// seeded); the originals under data/home-copies are untouched; a tile's
// overlay in a session's hold then has the tile home, and the real home's
// has none of it. In both uid modes.
func TestMigrateTileHomes(t *testing.T) {
	for _, mode := range []string{"sub-uids", "single-uid"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "single-uid" {
				singleUID(t)
			} else if !rangeModeNow() {
				t.Skip("no sub-uid range here")
			}
			w, o := migWorld(t, nil)
			a := acct("alice")
			home := w.fixtureHome("alice", false)
			ta, tb := w.fixtureTile("alice", mtA, "MARK-A", false), w.fixtureTile("alice", mtB, "MARK-B", false)
			before := map[string]string{home: snapshot(t, home), ta: snapshot(t, ta), tb: snapshot(t, tb)}
			sums := map[string]hometree.Sum{"": w.sumOf(o, home), mtA: w.sumOf(o, ta), mtB: w.sumOf(o, tb)}
			out := w.migrate(a, withTiles(o, mtA, mtB))
			if out.Result != ResultEncrypted || len(out.Trees) != 3 {
				t.Fatalf("the run: %+v", out)
			}
			for _, tr := range out.Trees {
				if tr.Digest != sums[tr.ID].Digest {
					t.Fatalf("tree %q: digest %s, its source's %s", tr.ID, tr.Digest, sums[tr.ID].Digest)
				}
			}
			for _, id := range []string{mtA, mtB} {
				if got := w.volumeTileSum(o, a, id); got.Digest != sums[id].Digest {
					t.Fatalf("the volume's tile home %s: %s, its source's %s", id, got.Digest, sums[id].Digest)
				}
			}
			if got := w.volumeSum(o, a); got.Digest != sums[""].Digest {
				t.Fatal("the volume's home is not the home")
			}
			st, _ := readState(w.s.dir(a), a)
			if st.State != StateEncrypted || len(st.Migration.Tiles) != 2 {
				t.Fatalf("the state: %+v", st.Migration)
			}
			for _, tm := range st.Migration.Tiles {
				if tm.Digest != sums[tm.ID].Digest || tm.Source != "data/home-copies/alice/"+tm.ID+"/home" || tm.From == nil {
					t.Fatalf("the state's tile %+v", tm)
				}
			}
			homes, err := w.s.TileHomes(a)
			if err != nil || len(homes) != 2 || !homes[0].Migrated || !homes[0].Seeded || !homes[1].Migrated {
				t.Fatalf("the record: %+v %v", homes, err)
			}
			for dir, snap := range before {
				if after := snapshot(t, dir); after != snap {
					t.Fatalf("%s changed", dir)
				}
			}
			// in a session's hold: the tile's overlay has its home, the real
			// home's has none of it
			l, err := w.s.Acquire(a)
			if err != nil {
				t.Fatal(err)
			}
			f, err := l.MountTile(mtA)
			if err != nil {
				t.Fatal(err)
			}
			if got := w.runMount(f, "cat ~/f03 ~/.config/tool/login; ls ~"); !strings.Contains(got, "MARK-A 3") || !strings.Contains(got, "login of MARK-A") || strings.Contains(got, "plain.txt") {
				t.Fatalf("the tile's home in a session:\n%s", got)
			}
			_ = l.Release()
			l2, _ := w.s.Acquire(a)
			if got := w.run(l2, "ls -a ~; cat ~/f03 2>&1"); strings.Contains(got, "MARK-A") || !strings.Contains(got, "plain.txt") {
				t.Fatalf("the real home in a session:\n%s", got)
			}
			_ = l2.Release()
		})
	}
}

// The copy killed at point after point — in the home, then in each tile
// home as the earlier trees are done — and run again after a restart:
// each time encrypted at last, every tree its source's digest, every
// source unchanged.
func TestMigrateTileHomesKilled(t *testing.T) {
	w, o := migWorld(t, nil)
	o = withTiles(o, mtA, mtB)
	points := []int64{1, 2, 4, 7, 11, 17, 26, 40, 60}
	stoppedIn := map[string]int{}
	for i, n := range points {
		id := "tk" + strconv.Itoa(i)
		a := acct(id)
		home := filepath.Join(w.root, "homes", id)
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "one"), []byte("the home\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ta, tb := w.fixtureTile(id, mtA, "A"+id, false), w.fixtureTile(id, mtB, "B"+id, false)
		snaps := []string{snapshot(t, home), snapshot(t, ta), snapshot(t, tb)}
		sums := map[string]string{"": w.sumOf(o, home).Digest, mtA: w.sumOf(o, ta).Digest, mtB: w.sumOf(o, tb).Digest}
		w.s.toolEnv = []string{hometree.StopAfterEnv + "=" + strconv.FormatInt(n, 10)}
		out := w.migrate(a, o)
		w.s.toolEnv = nil
		if out.Result != ResultMigrating || !strings.Contains(out.Why, "the copy did not finish") {
			t.Fatalf("killed at %d: %+v", n, out)
		}
		stoppedIn[out.Tree]++
		// killed again and again as it resumes, each time later — so that
		// kills land in the tile homes' copies once the earlier trees are
		// done — each after a restart
		var done *Outcome
		for k, stop := 0, 2*n; k < 12; k, stop = k+1, stop*2 {
			w.s = w.store(w.s.o.Gocryptfs, w.barrier, nil)
			if err := w.s.Probe(); err != nil {
				t.Fatal(err)
			}
			w.s.toolEnv = []string{hometree.StopAfterEnv + "=" + strconv.FormatInt(stop, 10)}
			again := w.migrate(a, o)
			w.s.toolEnv = nil
			if again.Result != ResultMigrating {
				done = &again
				break
			}
			if !strings.Contains(again.Why, "the copy did not finish") {
				t.Fatalf("killed at %d, resumed and killed at %d: %+v", n, stop, again)
			}
			stoppedIn[again.Tree]++
		}
		w.s = w.store(w.s.o.Gocryptfs, w.barrier, nil)
		if err := w.s.Probe(); err != nil {
			t.Fatal(err)
		}
		if done != nil {
			out = *done
		} else {
			out = w.migrate(a, o)
		}
		if out.Result != ResultEncrypted || len(out.Trees) != 3 {
			t.Fatalf("killed at %d, run again: %+v", n, out)
		}
		for _, tr := range out.Trees {
			if tr.Digest != sums[tr.ID] {
				t.Fatalf("killed at %d: tree %q has %s, its source %s", n, tr.ID, tr.Digest, sums[tr.ID])
			}
		}
		for _, tile := range []string{mtA, mtB} {
			if got := w.volumeTileSum(o, a, tile); got.Digest != sums[tile] {
				t.Fatalf("killed at %d: the volume's %s", n, tile)
			}
		}
		for j, dir := range []string{home, ta, tb} {
			if snapshot(t, dir) != snaps[j] {
				t.Fatalf("killed at %d: %s changed", n, dir)
			}
		}
	}
	if stoppedIn[""] == 0 || stoppedIn[mtA] == 0 || stoppedIn[mtB] == 0 {
		t.Fatalf("no kill landed in each tile home's copy: %v", stoppedIn)
	}
	t.Logf("kills by tree: %v", stoppedIn)
}

// A record an older xbind rewrote (it drops the tiles it does not know):
// the volume's state still names the tile homes its migration moved, so
// they are listed, and mounted, as before.
func TestMigratedTileHomesOutliveTheRecord(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	if out := w.migrate(a, withTiles(o, mtA)); out.Result != ResultEncrypted {
		t.Fatalf("the run: %+v", out)
	}
	if err := w.s.updateRecord(func(rec *recordFile) bool {
		e := rec.Homes[a.volume()]
		e.Tiles = nil
		rec.Homes[a.volume()] = e
		return true
	}); err != nil {
		t.Fatal(err)
	}
	homes, err := w.s.TileHomes(a)
	if err != nil || len(homes) != 1 || homes[0].ID != mtA || !homes[0].Migrated || !homes[0].Seeded {
		t.Fatalf("after the record lost them: %+v %v", homes, err)
	}
	l, err := w.s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	f, err := l.MountTile(mtA)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.runMount(f, "cat ~/f04"); !strings.Contains(got, "MARK-A 4") {
		t.Fatalf("the tile home: %s", got)
	}
}

// A tile home changed after the copy (its copy no longer matches): not
// switched over, the tree named; changed after its digest (the last
// look): not switched over either, the tree named. A run again moves the
// tile home as it is now.
func TestMigrateTileHomeChangedMeanwhile(t *testing.T) {
	w, o := migWorld(t, nil)
	o = withTiles(o, mtA)
	for _, c := range []struct{ point, want string }{
		{"copied", "the copy does not match it"},
		{"source-summed", "it changed after its digest was taken"},
	} {
		t.Run(c.point, func(t *testing.T) {
			id := "ch" + c.point[:4]
			a := acct(id)
			w.fixtureHome(id, false)
			ta := w.fixtureTile(id, mtA, "MARK-"+id, false)
			w.s.migrateHook = func(p string) error {
				if p == c.point {
					return os.WriteFile(filepath.Join(ta, "f05"), []byte("changed from the host\n"), 0o644)
				}
				return nil
			}
			out := w.migrate(a, o)
			w.s.migrateHook = nil
			if out.Result != ResultMigrating || !strings.Contains(out.Why, c.want) || !strings.Contains(out.Why, "apps/a") {
				t.Fatalf("a tile home changed at %s: %+v", c.point, out)
			}
			if st, _ := w.s.StateOf(a); st != StateMigrating {
				t.Fatalf("the state: %s", st)
			}
			sum := w.sumOf(o, ta)
			out = w.migrate(a, o)
			if out.Result != ResultEncrypted || len(out.Trees) != 2 || out.Trees[1].Digest != sum.Digest {
				t.Fatalf("run again: %+v", out)
			}
		})
	}
}

// A drop looks at every tree of the unfinished copy: a tile home's copy
// that a session's overlay was ever over (its work directory beside it) is
// not dropped.
func TestMigrateDropLooksAtTheTileTrees(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	w.s.migrateHook = func(p string) error {
		if p == "copied" {
			return errors.New("stopped here (a test's hook)")
		}
		return nil
	}
	_, _ = w.s.Migrate(context.Background(), a, withTiles(o, mtA))
	w.s.migrateHook = nil
	// a session's trace in the tile tree's copy: the overlay's work dir
	l, err := w.s.openMigration(a)
	if err != nil {
		t.Fatal(err)
	}
	vb, done, err := confine.MountedVolume(l, volMount, false)
	if err != nil {
		t.Fatal(err)
	}
	// (in a tile tree the state does not name: the drop lists vol/tiles)
	if _, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"mkdir", "-p", volMount + "/tiles/hc_dddddddddddddddddddddddd/work"}, Binds: []sandbox.Bind{vb}, FSCaps: true}); err != nil {
		t.Fatal(err)
	}
	done()
	_ = l.Release()
	if _, err := w.s.DropMigration(context.Background(), a, o); err == nil || !errors.Is(err, ErrNotMigrating) {
		t.Fatalf("a drop of a copy whose tile tree a session's overlay was over: %v", err)
	}
	if st, _ := w.s.StateOf(a); st != StateMigrating {
		t.Fatalf("after the refused drop: %s", st)
	}
}

// A TILE TREE REFUSED FOR WHAT IT HOLDS NEVER KEEPS THE HOME (the security
// review's F1: the untrusted tile's code writes it). Bob's code plants an
// overlay's attribute and a whiteout in alice's fresh home on his tile:
// the home and the other tile home move; that tile home is LEFT OUT — the
// outcome says so per tree, the state records it with why, its original is
// kept untouched, nothing of it is in the volume; xbind's record does not
// list it as moved.
func TestMigrateTileHomeRefused(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	tb := w.fixtureTile("alice", mtB, "MARK-B", true)
	before := snapshot(t, tb)
	sumA := w.sumOf(o, filepath.Join(w.root, "data", "home-copies", "alice", mtA, "home"))
	out := w.migrate(a, withTiles(o))
	if out.Result != ResultEncrypted || len(out.Trees) != 3 {
		t.Fatalf("a tile home the volume cannot be given, with the home: %+v", out)
	}
	byID := map[string]TreeOutcome{}
	for _, tr := range out.Trees {
		byID[tr.ID] = tr
	}
	if r := byID[""]; r.Result != TreeMoved {
		t.Fatalf("the home: %+v", r)
	}
	if r := byID[mtA]; r.Result != TreeMoved || r.Digest != sumA.Digest {
		t.Fatalf("the other tile home: %+v", r)
	}
	if r := byID[mtB]; r.Result != TreeLeft || r.Path != "f02" || !strings.Contains(r.Why, "user.overlay") {
		t.Fatalf("the refused tile home: %+v", r)
	}
	st, _ := readState(w.s.dir(a), a)
	var rec TileMigration
	for _, tm := range st.Migration.Tiles {
		if tm.ID == mtB {
			rec = tm
		}
	}
	if rec.Left == "" || rec.Digest != "" || rec.Path != "f02" {
		t.Fatalf("the state's record of the left-out tile home: %+v", rec)
	}
	if after := snapshot(t, tb); after != before {
		t.Fatal("the left-out tile home's original changed")
	}
	homes, _ := w.s.TileHomes(a)
	for _, h := range homes {
		if h.ID == mtB {
			t.Fatalf("the left-out tile home is listed in the volume: %+v", homes)
		}
	}
	if got := (&Policy{Store: w.s, UID: func(id string) (string, bool) { return a.Instance, id == "alice" }}).LeftTiles("alice"); !strings.Contains(got[mtB], "user.overlay") || len(got) != 1 {
		t.Fatalf("LeftTiles: %v", got)
	}
	l, err := w.s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	f, err := l.MountTile(mtB)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.runMount(f, "ls -A ~ | wc -l"); strings.TrimSpace(got) != "0" {
		t.Fatalf("the left-out tile home's next session finds something of it in the volume:\n%s", got)
	}
}

// Each tree is probed on its own: a tile home with a modification time the
// volume does not keep is left out, naming the entry; the home moves.
func TestMigrateTileHomeProbed(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTileWith("alice", mtA, "MARK-A", false, true)
	out := w.migrate(a, withTiles(o))
	if out.Result != ResultEncrypted || len(out.Trees) != 2 || out.Trees[1].Result != TreeLeft || out.Trees[1].Path != "f03" || !strings.Contains(out.Trees[1].Why, "modification time") {
		t.Fatalf("a tile home with a time the volume does not keep: %+v", out)
	}
}

// The space: the home first, then the tile homes in their order as far as
// the margin allows. Room for the home and half the tile home: the home
// moves, the tile home is left out ("not enough free space for it"); room
// for both (another account): both move.
func TestMigrateTileHomesSpace(t *testing.T) {
	w, o := migWorld(t, nil)
	chk := func(a Account, dir, root string) hometree.Check {
		fi, err := os.Lstat(dir)
		if err != nil {
			t.Fatal(err)
		}
		c, err := w.s.preflight(context.Background(), a, o, &mtree{src: dir, root: root, fi: fi})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	const bs = 4096
	var avail int64
	w.s.statfsHook = func(_ string, st *syscall.Statfs_t) error {
		st.Bsize, st.Blocks, st.Bavail = bs, uint64(1<<40/bs), uint64(avail/bs)
		return nil
	}
	o.MarginPercent = 1e-9
	for _, c := range []struct {
		id   string
		half bool
	}{{"alice", true}, {"bob", false}} {
		a := acct(c.id)
		home := w.fixtureHome(c.id, false)
		ta := w.fixtureTile(c.id, mtA, "MARK-"+c.id, false)
		hc, tc := chk(a, home, w.s.homesRoot()), chk(a, ta, w.s.freshHomesRoot())
		if tc.Cipher < 64<<10 {
			t.Fatalf("the tile home is too small to tell (%d bytes)", tc.Cipher)
		}
		avail = hc.Cipher + tc.Cipher + o.MarginMin + 1<<20
		if c.half {
			avail = hc.Cipher + o.MarginMin + tc.Cipher/2
		}
		out := w.migrate(a, withTiles(o))
		if out.Result != ResultEncrypted || len(out.Trees) != 2 {
			t.Fatalf("%s: %+v", c.id, out)
		}
		tr := out.Trees[1]
		if c.half && (tr.Result != TreeLeft || !strings.Contains(tr.Why, "not enough free space for it")) {
			t.Fatalf("room for the home, not for its tile home: %+v", tr)
		}
		if !c.half && tr.Result != TreeMoved {
			t.Fatalf("room for both: %+v", tr)
		}
	}
	// no room for the home itself: refused, nothing made
	c := acct("carol")
	ch := w.fixtureHome("carol", false)
	avail = chk(c, ch, w.s.homesRoot()).Cipher / 2
	if out := w.migrate(c, withTiles(o)); out.Result != ResultNotMigrated || !strings.Contains(out.Why, "not enough free space") {
		t.Fatalf("no room for the home: %+v", out)
	}
}

// Resuming an unfinished copy with tile homes, each a person's act that
// does not need an admin: a tile home forgotten since — its unfinished
// copy is removed from the volume and the move goes on without it; made
// again since (another directory) — its copy removed, the new one copied
// in full; new since — taken. A drop removes an unfinished copy, tile
// homes and all, and no source.
func TestMigrateTileHomesResume(t *testing.T) {
	w, o := migWorld(t, nil)
	o = withTiles(o)
	stop := func() {
		w.s.migrateHook = func(p string) error {
			if p == "copied" {
				return errors.New("stopped here (a test's hook)")
			}
			return nil
		}
	}
	// alice: a tile home new since the first run is taken
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	stop()
	if _, err := w.s.Migrate(context.Background(), a, o); err == nil {
		t.Fatal("the hook did not stop the run")
	}
	w.s.migrateHook = nil
	w.fixtureTile("alice", mtB, "MARK-B", false)
	if out := w.migrate(a, o); out.Result != ResultEncrypted || len(out.Trees) != 3 {
		t.Fatalf("with a tile home added between runs: %+v", out)
	}
	// bob: forgotten since
	b := acct("bob")
	w.fixtureHome("bob", false)
	tbA := w.fixtureTile("bob", mtA, "BOB-A", false)
	stop()
	_, _ = w.s.Migrate(context.Background(), b, o)
	w.s.migrateHook = nil
	aside := filepath.Dir(tbA) + ".forgotten"
	if err := os.Rename(filepath.Dir(tbA), aside); err != nil {
		t.Fatal(err)
	}
	snapAside := snapshot(t, aside)
	out := w.migrate(b, o)
	if out.Result != ResultEncrypted || len(out.Trees) != 1 {
		t.Fatalf("a tile home forgotten between runs: %+v", out)
	}
	if got := w.volumeTiles(o, b); got != "" {
		t.Fatalf("the forgotten tile home's unfinished copy is still in the volume: %q", got)
	}
	if snapshot(t, aside) != snapAside {
		t.Fatal("the forgotten tile home's directory was touched")
	}
	// carol: made again since — the new one is the one moved
	c := acct("carol")
	w.fixtureHome("carol", false)
	tcA := w.fixtureTile("carol", mtA, "CAROL-OLD", false)
	stop()
	_, _ = w.s.Migrate(context.Background(), c, o)
	w.s.migrateHook = nil
	if err := os.Rename(filepath.Dir(tcA), filepath.Dir(tcA)+".old"); err != nil {
		t.Fatal(err)
	}
	tcA = w.fixtureTile("carol", mtA, "CAROL-NEW", false)
	sum := w.sumOf(o, tcA)
	out = w.migrate(c, o)
	if out.Result != ResultEncrypted || len(out.Trees) != 2 || out.Trees[1].Digest != sum.Digest {
		t.Fatalf("a tile home made again between runs: %+v", out)
	}
	if got := w.volumeTileSum(o, c, mtA); got.Digest != sum.Digest {
		t.Fatal("the volume holds the old tile home, not the one made again")
	}
	// dave: a drop
	d := acct("dave")
	w.fixtureHome("dave", false)
	tdA := w.fixtureTile("dave", mtA, "DAVE-A", false)
	snapD := snapshot(t, tdA)
	stop()
	_, _ = w.s.Migrate(context.Background(), d, o)
	w.s.migrateHook = nil
	if _, err := w.s.DropMigration(context.Background(), d, o); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if st, _ := w.s.StateOf(d); st != StatePlain {
		t.Fatalf("after the drop: %s", st)
	}
	if snapshot(t, tdA) != snapD {
		t.Fatal("the drop touched a source")
	}
}

// volumeTiles lists a's volume's tiles/ (through a hold of the volume
// alone), one name per line.
func (w *world) volumeTiles(o MigrateOptions, a Account) string {
	w.t.Helper()
	h, gone, err := w.s.startVolumeHold(a, nil)
	if err != nil {
		w.t.Fatalf("open %s's volume: %v", a.ID, err)
	}
	defer gone()
	defer func() { _ = h.End() }()
	names, err := w.s.volumeTileNames(context.Background(), h)
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.Join(names, "\n")
}

// A TILE HOME BORN WHILE THE HOME IS COPIED — a session on a new tile that
// starts and ends between the listing and the flip (the data-loss review's
// F1) — is not left behind: the flip sees it on disk, is no tree of the
// run, and refuses ("a run again takes it"); a run again moves it.
func TestMigrateTileHomeBornDuringTheCopy(t *testing.T) {
	w, o := migWorld(t, nil)
	o = withTiles(o)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	born := ""
	w.s.migrateHook = func(p string) error {
		if p != "copied" {
			return nil
		}
		rel, err := w.s.usePlain("alice", func() string { return a.Instance }, nil)
		if err != nil {
			t.Fatalf("the session's plain use: %v", err)
		}
		born = w.fixtureTile("alice", mtC, "MARK-C", false)
		rel()
		return nil
	}
	out := w.migrate(a, o)
	w.s.migrateHook = nil
	if out.Result != ResultMigrating || !strings.Contains(out.Why, "was made while the home was copied") {
		t.Fatalf("a tile home born during the copy: %+v", out)
	}
	sum := w.sumOf(o, born)
	out = w.migrate(a, o)
	if out.Result != ResultEncrypted || len(out.Trees) != 3 {
		t.Fatalf("run again: %+v", out)
	}
	if got := w.volumeTileSum(o, a, mtC); got.Digest != sum.Digest {
		t.Fatal("the tile home born during the first run is not in the volume")
	}
}

// A listing of the tile homes that fails refuses the run: none is left
// behind unseen.
func TestMigrateTileListingFails(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	dir := filepath.Join(w.root, "data", "home-copies", "alice")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if os.Getuid() == 0 {
		t.Skip("root reads a mode-0 directory")
	}
	out := w.migrate(a, withTiles(o))
	if out.Result != ResultNotMigrated || !strings.Contains(out.Why, "could not be listed") {
		t.Fatalf("a listing that fails: %+v", out)
	}
	if ents := encEntries(w.s); len(ents) != 0 {
		t.Fatalf("a volume was made: %v", ents)
	}
}

// A tile home forgotten DURING the copy (its person's Forget holds the
// plain use while it removes — here, the removal itself) stops that run
// in words, not "exit 127"; the next run goes on without it — no admin's
// drop needed (the data-loss review's F2).
func TestMigrateTileHomeForgottenDuringTheCopy(t *testing.T) {
	w, o := migWorld(t, nil)
	o = withTiles(o)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	tb := w.fixtureTile("alice", mtB, "MARK-B", false)
	w.s.migrateHook = func(p string) error {
		if p != "copied" {
			return nil
		}
		rel, err := w.s.usePlain("alice", func() string { return a.Instance }, nil)
		if err != nil {
			t.Fatalf("the forget's plain use: %v", err)
		}
		defer rel()
		return os.Rename(filepath.Dir(tb), filepath.Dir(tb)+".forgotten")
	}
	out := w.migrate(a, o)
	w.s.migrateHook = nil
	if out.Result != ResultMigrating || strings.Contains(out.Why, "exit 127") {
		t.Fatalf("a tile home forgotten during the copy: %+v", out)
	}
	for i := 0; i < 2; i++ {
		out = w.migrate(a, o)
		if out.Result == ResultEncrypted {
			break
		}
	}
	if out.Result != ResultEncrypted || len(out.Trees) != 2 {
		t.Fatalf("the runs after: %+v", out)
	}
	if got := w.volumeTiles(o, a); got != mtA {
		t.Fatalf("the volume's tile homes: %q", got)
	}
}

// A FORGET THAT MEETS THE FLIP waits for it — the flip holds the id's lock
// the plain use takes — and is then refused, "moved just now": it never
// removes the original while the flip records its copy, so that what the
// person forgot is never brought back by the volume (the data-loss
// review's F3). Forgetting again forgets the volume's copy.
func TestMigrateForgetInTheFlipWindow(t *testing.T) {
	w, o := migWorld(t, nil)
	o = withTiles(o)
	a := acct("alice")
	w.fixtureHome("alice", false)
	ta := w.fixtureTile("alice", mtA, "MARK-A", false)
	layer := filepath.Dir(ta)
	forgot := make(chan error, 1)
	w.s.migrateHook = func(p string) error {
		if p != "flip" {
			return nil
		}
		go func() {
			// the person's Forget, as term does it: the plain use first
			rel, err := w.s.usePlain("alice", func() string { return a.Instance }, nil)
			if err != nil {
				forgot <- err
				return
			}
			defer rel()
			forgot <- os.Rename(layer, layer+".forgotten")
		}()
		select {
		case err := <-forgot:
			t.Fatalf("the forget ran inside the flip: %v", err)
		case <-time.After(300 * time.Millisecond): // (it waits on the flip's lock)
		}
		return nil
	}
	out := w.migrate(a, o)
	w.s.migrateHook = nil
	if out.Result != ResultEncrypted {
		t.Fatalf("the run: %+v", out)
	}
	if err := <-forgot; !errors.Is(err, ErrNowEncrypted) {
		t.Fatalf("the forget after the flip: %v", err)
	}
	if _, err := os.Lstat(layer); err != nil {
		t.Fatalf("the original was removed: %v", err)
	}
	if err := w.s.ForgetTile(context.Background(), a, mtA); err != nil {
		t.Fatal(err)
	}
	if homes, _ := w.s.TileHomes(a); len(homes) != 0 {
		t.Fatalf("forgotten again, still listed: %+v", homes)
	}
}

// A migrated tile home is never seeded again, and stays "migrated", when
// xbind's record lost its tiles (the data-loss review's F4); one its
// person forgot is never listed again, whatever the record (F5).
func TestMigratedTileHomeRecordLost(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	w.fixtureTile("alice", mtB, "MARK-B", false)
	if out := w.migrate(a, withTiles(o)); out.Result != ResultEncrypted {
		t.Fatalf("the run: %+v", out)
	}
	lose := func() {
		if err := w.s.updateRecord(func(rec *recordFile) bool {
			e := rec.Homes[a.volume()]
			e.Tiles = nil
			rec.Homes[a.volume()] = e
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	lose()
	l, err := w.s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := l.MountTile(mtA); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	_ = l.Release()
	if !w.s.TileSeeded(a, mtA) {
		t.Fatal("a migrated tile home taken for an unseeded one after the record lost its tiles")
	}
	homes, _ := w.s.TileHomes(a)
	for _, h := range homes {
		if !h.Migrated {
			t.Fatalf("a migrated tile home no longer says so: %+v", h)
		}
	}
	if err := w.s.ForgetTile(context.Background(), a, mtB); err != nil {
		t.Fatal(err)
	}
	lose()
	homes, _ = w.s.TileHomes(a)
	for _, h := range homes {
		if h.ID == mtB {
			t.Fatalf("a forgotten migrated tile home is listed again: %+v", homes)
		}
	}
}

// The kept originals after what happens near them: a session's write in a
// migrated tile home, a forget of another, a measure, a restart, a new
// tile home, a real-home session — every entry's lstat and content, before
// and after (the data-loss reviewer's probe).
func TestMigrateKeptOriginalsUntouchedAfterUse(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	ta, tb := w.fixtureTile("alice", mtA, "MARK-A", false), w.fixtureTile("alice", mtB, "MARK-B", false)
	if out := w.migrate(a, withTiles(o)); out.Result != ResultEncrypted {
		t.Fatalf("the run: %+v", out)
	}
	before := map[string]string{home: snapshot(t, home), ta: snapshot(t, ta), tb: snapshot(t, tb)}
	l, err := w.s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	f, err := l.MountTile(mtA)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.runMount(f, "echo AFTER > ~/after; rm ~/f04; cat ~/f05"); !strings.Contains(got, "MARK-A 5") {
		t.Fatalf("the tile session: %s", got)
	}
	_ = l.Release()
	if err := w.s.ForgetTile(context.Background(), a, mtB); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.MeasureTiles(context.Background(), a); err != nil {
		t.Logf("measure: %v", err)
	}
	w.s = w.store(w.s.o.Gocryptfs, w.barrier, nil)
	if err := w.s.Probe(); err != nil {
		t.Fatal(err)
	}
	l, err = w.s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	f, err = l.MountTile(mtC)
	if err != nil {
		t.Fatal(err)
	}
	_ = w.runMount(f, "echo NEW > ~/new")
	_ = l.Release()
	l, _ = w.s.Acquire(a)
	_ = w.run(l, "echo OWN > ~/own-after")
	_ = l.Release()
	for dir, snap := range before {
		if after := snapshot(t, dir); after != snap {
			t.Errorf("the kept original %s changed", dir)
		}
	}
}
