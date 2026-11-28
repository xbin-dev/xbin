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
)

// withTiles is o taking the two tile homes.
func withTiles(o MigrateOptions, ids ...string) MigrateOptions {
	for _, id := range ids {
		o.Tiles = append(o.Tiles, TileSource{ID: id, Tile: "apps/" + id[len(id)-1:]})
	}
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

// One tree's refusal refuses the whole account, naming the tree: nothing
// is made, the home stays plaintext, every source as it was.
func TestMigrateTileHomeRefused(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	w.fixtureTile("alice", mtA, "MARK-A", false)
	tb := w.fixtureTile("alice", mtB, "MARK-B", true)
	before := snapshot(t, tb)
	out := w.migrate(a, withTiles(o, mtA, mtB))
	if out.Result != ResultNotMigrated || out.Tree != mtB || out.Path != "f02" ||
		!strings.Contains(out.Why, "its home on tile apps/b (data/home-copies/alice/"+mtB+"/home)") || !strings.Contains(out.Why, "user.overlay") {
		t.Fatalf("a tile home the volume cannot be given: %+v", out)
	}
	if st, _ := w.s.StateOf(a); st != StatePlain {
		t.Fatalf("the state after a refusal: %s", st)
	}
	if ents := encEntries(w.s); len(ents) != 0 {
		t.Fatalf("a volume was made: %v", ents)
	}
	if after := snapshot(t, tb); after != before {
		t.Fatal("the refused tile home changed")
	}
	if n, ok := w.s.MigrationNoteOf("alice"); !ok || n.Tree != mtB {
		t.Fatalf("the note: %+v", n)
	}
	_ = home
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

// Resuming an unfinished copy with tile homes: one forgotten since is not
// the tree the copy holds — refused, naming it, nothing changed; one made
// again since (another directory) — refused too; one that is new since is
// taken. A drop removes the unfinished copy, tile homes and all, and no
// source.
func TestMigrateTileHomesResume(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	ta := w.fixtureTile("alice", mtA, "MARK-A", false)
	w.s.migrateHook = func(p string) error {
		if p == "copied" {
			return errors.New("stopped here (a test's hook)")
		}
		return nil
	}
	if _, err := w.s.Migrate(context.Background(), a, withTiles(o, mtA)); err == nil {
		t.Fatal("the hook did not stop the run")
	}
	w.s.migrateHook = nil
	// a new tile home since: taken, and recorded
	tb := w.fixtureTile("alice", mtB, "MARK-B", false)
	if _, err := w.s.Migrate(context.Background(), a, withTiles(o, mtA, mtB)); err != nil {
		t.Fatal(err)
	}
	// (that run flipped: start over with another account for the refusals)
	if st, _ := w.s.StateOf(a); st != StateEncrypted {
		t.Fatalf("with a tile home added between runs: %s", st)
	}
	b := acct("bob")
	w.fixtureHome("bob", false)
	tbA := w.fixtureTile("bob", mtA, "BOB-A", false)
	w.s.migrateHook = func(p string) error {
		if p == "copied" {
			return errors.New("stopped here (a test's hook)")
		}
		return nil
	}
	_, _ = w.s.Migrate(context.Background(), b, withTiles(o, mtA))
	w.s.migrateHook = nil
	// forgotten since (its home/ gone)
	aside := tbA + ".aside"
	if err := os.Rename(tbA, aside); err != nil {
		t.Fatal(err)
	}
	out := w.migrate(b, withTiles(o, mtA))
	if out.Result != ResultMigrating || !strings.Contains(out.Why, "is not there any more") || !strings.Contains(out.Why, mtA) {
		t.Fatalf("a tile home forgotten between runs: %+v", out)
	}
	// made again (another directory at its path)
	if err := os.MkdirAll(tbA, 0o700); err != nil {
		t.Fatal(err)
	}
	out = w.migrate(b, withTiles(o, mtA))
	if out.Result != ResultMigrating || !strings.Contains(out.Why, "not the directory this unfinished copy was made from") || !strings.Contains(out.Why, "apps/a") {
		t.Fatalf("a tile home made again between runs: %+v", out)
	}
	if st, _ := w.s.StateOf(b); st != StateMigrating {
		t.Fatalf("bob's state: %s", st)
	}
	snapAside := snapshot(t, aside)
	if _, err := w.s.DropMigration(context.Background(), b, o); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if st, _ := w.s.StateOf(b); st != StatePlain {
		t.Fatalf("after the drop: %s", st)
	}
	if snapshot(t, aside) != snapAside {
		t.Fatal("the drop touched a source")
	}
	_, _, _ = home, ta, tb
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

// Each tree is probed on its own: a tile home with a modification time the
// volume does not keep refuses the move, naming the tree and the entry —
// before anything is made.
func TestMigrateTileHomeProbed(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	w.fixtureTileWith("alice", mtA, "MARK-A", false, true)
	out := w.migrate(a, withTiles(o, mtA))
	if out.Result != ResultNotMigrated || out.Tree != mtA || out.Path != "f03" || !strings.Contains(out.Why, "modification time") {
		t.Fatalf("a tile home with a time the volume does not keep: %+v", out)
	}
	if ents := encEntries(w.s); len(ents) != 0 {
		t.Fatalf("a volume was made: %v", ents)
	}
}

// The space rule counts every tree: room for the home alone, not for the
// home and its tile homes — refused, nothing made.
func TestMigrateTileHomesSpace(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	ta := w.fixtureTile("alice", mtA, "MARK-A", false)
	chk := func(dir, root string) hometree.Check {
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
	hc, tc := chk(home, w.s.homesRoot()), chk(ta, w.s.freshHomesRoot())
	if tc.Cipher < 64<<10 {
		t.Fatalf("the tile home is too small to tell (%d bytes)", tc.Cipher)
	}
	// a disk with room past the margin for the home and HALF the tile home
	const bs = 4096
	margin := o.MarginMin
	avail := hc.Cipher + margin + tc.Cipher/2
	w.s.statfsHook = func(_ string, st *syscall.Statfs_t) error {
		st.Bsize, st.Blocks, st.Bavail = bs, uint64(1<<40/bs), uint64(avail/bs)
		return nil
	}
	o.MarginPercent = 1e-9
	out := w.migrate(a, withTiles(o, mtA))
	if out.Result != ResultNotMigrated || !strings.Contains(out.Why, "not enough free space") {
		t.Fatalf("room for the home, not for its tile home: %+v", out)
	}
	if st, _ := w.s.StateOf(a); st != StatePlain {
		t.Fatalf("the state: %s", st)
	}
	// …and with room for both: moved (the control)
	avail = hc.Cipher + tc.Cipher + margin + 1<<20
	if out := w.migrate(a, withTiles(o, mtA)); out.Result != ResultEncrypted {
		t.Fatalf("room for both: %+v", out)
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
	if _, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"mkdir", volMount + "/tiles/" + mtA + "/work"}, Binds: []sandbox.Bind{vb}, FSCaps: true}); err != nil {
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
