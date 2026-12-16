package tiledelete

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// covers D352 — the schedule: a week after the commit; at once when asked
// (not overdue); a start that finds it due gives it 24 hours from that
// start, told once; a restart inside the grace doesn't lengthen it, one
// after it ended (xbind down meanwhile) gives a new one; a postpone moves it
// later than it would run (or than now) and ends a grace; 1..30 days only.
func TestWipeSchedule(t *testing.T) {
	r := &Record{Schema: Schema, ID: "d20261216T120000Z-0000abcd", State: Deleted, Committed: t0, WipeAt: t0.Add(Hold)}
	if !Due(r).Equal(t0.Add(Hold)) || WipeState(r) != WipeScheduled {
		t.Fatalf("a week: %v %s", Due(r), WipeState(r))
	}
	if MarkOverdue(r, t0.Add(Hold-time.Second)) {
		t.Fatal("a start before it was due marked it overdue")
	}
	start := t0.Add(Hold + time.Hour)
	if !MarkOverdue(r, start) || !r.OverdueSince.Equal(start) || !Due(r).Equal(start.Add(Grace)) || WipeState(r) != WipeGrace {
		t.Fatalf("overdue at a start: %v %v %s", r.OverdueSince, Due(r), WipeState(r))
	}
	if MarkOverdue(r, start.Add(12*time.Hour)) || !Due(r).Equal(start.Add(Grace)) {
		t.Fatal("a restart inside the grace lengthened it")
	}
	later := start.Add(30 * time.Hour) // the grace ended while xbind was down
	if !MarkOverdue(r, later) || !Due(r).Equal(later.Add(Grace)) {
		t.Fatalf("a start after the grace ended: %v", Due(r))
	}
	// postpone: later than it would run, the grace ended
	if err := PostponeBy(r, 3, Who{User: "admin"}, later); err != nil {
		t.Fatal(err)
	}
	if !Due(r).Equal(later.Add(Grace+72*time.Hour)) || !r.OverdueSince.IsZero() || WipeState(r) != WipeScheduled || len(r.Postponed) != 1 {
		t.Fatalf("postponed: %v %v %s %+v", Due(r), r.OverdueSince, WipeState(r), r.Postponed)
	}
	for _, d := range []int{0, -1, 31} {
		if PostponeBy(r, d, Who{}, later) == nil {
			t.Errorf("postponed by %d days", d)
		}
	}
	// a postpone of a wipe already due counts from now
	r2 := &Record{Schema: Schema, ID: r.ID, State: Deleted, WipeAt: t0}
	if err := PostponeBy(r2, 1, Who{}, t0.Add(time.Hour)); err != nil || !Due(r2).Equal(t0.Add(25*time.Hour)) {
		t.Fatalf("from now: %v %v", Due(r2), err)
	}
	// asked at once: due now, no grace
	AskNow(r, Who{User: "admin"}, later)
	if !Due(r).Equal(later) || r.WipeNow == nil || !r.OverdueSince.IsZero() {
		t.Fatalf("asked now: %v", Due(r))
	}
	// wiping, failed
	r.State, r.Wipe = Wiping, &Wipe{}
	if WipeState(r) != WipeRunning || !Due(r).IsZero() || MarkOverdue(r, later) || PostponeBy(r, 1, Who{}, later) == nil {
		t.Fatal("a wiping record is waited on, marked or postponed")
	}
	r.Wipe.Error = "x"
	if WipeState(r) != WipeFailed {
		t.Fatal("not failed")
	}
}

// wipeRecord is a record in a fresh area with a tree: the tile's source, a
// main volume with its key, a deployment's and a partition's volume, the
// vault's held files, a kv copy.
func wipeRecord(t *testing.T) (root string, r *Record) {
	t.Helper()
	root = t.TempDir()
	a := &Area{Root: root}
	r = newRecord(t, a, "apps/x")
	own := HoldRel(Dir, r.ID)
	r.Holds = []string{own}
	r.Volumes = []string{own + "/tree/data/resources-enc/SK", own + "/tree/data/resources-enc/.deployments/ES", own + "/tree/data/resources-enc/.partitions/ES"}
	r.BackupKeys = []string{"bk-0123456789abcdef0123456789abcdef"}
	if err := a.Save(r); err != nil {
		t.Fatal(err)
	}
	write(t, root, map[string]string{
		own + "/tree/apps/x/index.html":                                                "source",
		own + "/tree/apps/x/sub/deep.txt":                                              "deep",
		own + "/tree/data/resources-enc/SK/files/gocryptfs.conf":                       "key main",
		own + "/tree/data/resources-enc/SK/files/AbCdEf":                               "cipher",
		own + "/tree/data/resources-enc/.deployments/ES/dev/fs/files/gocryptfs.conf":   "key dev",
		own + "/tree/data/resources-enc/.deployments/ES/dev/kv.db":                     "dev kv",
		own + "/tree/data/resources-enc/.partitions/ES/main/u-1/fs/f/gocryptfs.conf":   "key part",
		own + "/tree/data/resources-enc/.partitions/ES/main/u-1/kv.db":                 "part kv",
		own + "/tree/data/vault/CK.json":                                               "vault",
		own + "/tree/data/vault/.partitions/TK/main/u-1.json":                          "part vault",
		own + "/tree/data/vault/.backup-keys/bk-0123456789abcdef0123456789abcdef.json": "bk",
		own + "/kv.db": "kv copy",
	})
	return root, r
}

// covers D352 — the keys: every held volume's key (main's, a deployment's,
// a partition's) destroyed, overwritten first where asked, none left; the
// vault's held files and every kv file removed; running it again finds
// nothing.
func TestDestroyKeys(t *testing.T) {
	root, r := wipeRecord(t)
	if err := r.CheckWipeTargets(); err != nil {
		t.Fatal(err)
	}
	n, ow, err := DestroyVolumeKeys(root, r, true)
	if err != nil || n != 3 || ow != 3 {
		t.Fatalf("volume keys: %d %d %v", n, ow, err)
	}
	if left, err := VolumeKeysLeft(root, r); err != nil || len(left) > 0 {
		t.Fatalf("left: %v %v", left, err)
	}
	if n, _, _ := DestroyVolumeKeys(root, r, true); n != 0 {
		t.Fatal("a second run found keys")
	}
	c, err := RemoveSealed(root, r, false)
	if err != nil || c != 6 {
		t.Fatalf("sealed: %d %v", c, err)
	}
	own := HoldRel(Dir, r.ID)
	for _, rel := range []string{own + "/kv.db", own + "/tree/data/vault", own + "/tree/data/resources-enc/.deployments/ES/dev/kv.db"} {
		if exists(root, rel) {
			t.Errorf("still there: %s", rel)
		}
	}
	if !exists(root, own+"/tree/data/resources-enc/SK/files/AbCdEf") || !exists(root, own+"/tree/apps/x/index.html") {
		t.Error("the keys' step took data")
	}
}

// covers D352 — no wipe acts on a record whose holding roots, volumes or
// backup keys aren't its own: another record's root, a path outside the
// area, a second root that isn't its .xbin twin, a volume outside its tree.
func TestWipeTargetsAreTheRecordsOwn(t *testing.T) {
	_, r := wipeRecord(t)
	other := "d20261216T120000Z-ffffffff"
	for name, mut := range map[string]func(r *Record){
		"another record's root first": func(r *Record) { r.Holds = []string{HoldRel(Dir, other)} },
		"another record's root too":   func(r *Record) { r.Holds = append(r.Holds, HoldRel(XbinDir, other)) },
		"a tile":                      func(r *Record) { r.Holds = []string{"apps/y"} },
		"a third root":                func(r *Record) { r.Holds = append(r.Holds, HoldRel(XbinDir, r.ID), "data") },
		"a volume elsewhere":          func(r *Record) { r.Volumes = []string{HoldRel(Dir, other) + "/tree/data/resources-enc/SK"} },
		"a volume out":                func(r *Record) { r.Volumes = []string{"data/resources-enc/SK"} },
		"a volume climbing":           func(r *Record) { r.Volumes = []string{HoldRel(Dir, r.ID) + "/tree/data/resources-enc/../../../x"} },
		"a key that is a path":        func(r *Record) { r.BackupKeys = []string{"../../users"} },
	} {
		c := *r
		c.Holds, c.Volumes, c.BackupKeys = append([]string(nil), r.Holds...), append([]string(nil), r.Volumes...), append([]string(nil), r.BackupKeys...)
		mut(&c)
		if err := c.CheckWipeTargets(); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, err := holdAbs("/w", "data/deleted"); err == nil {
		t.Error("the area itself is a holding root")
	}
	if _, err := holdAbs("/w", "data/deleted/x/tree"); err == nil {
		t.Error("a holding root's tree is one")
	}
}

// outsideWorld is a directory beside the workspace with a file, and a
// hard link to it from the tile's held tree.
func outsideWorld(t *testing.T, root string, r *Record) (outside string) {
	t.Helper()
	outside = filepath.Join(filepath.Dir(root), filepath.Base(root)+"-outside")
	if err := os.MkdirAll(filepath.Join(outside, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(outside) })
	write(t, outside, map[string]string{"secret": "outside's own", "dir/inner": "outside's inner"})
	held := filepath.Join(root, filepath.FromSlash(HoldRel(Dir, r.ID)), "tree", "apps", "x")
	if err := os.Link(filepath.Join(outside, "secret"), filepath.Join(held, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "dir"), filepath.Join(held, "dirlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(held, "filelink")); err != nil {
		t.Fatal(err)
	}
	return outside
}

func assertOutside(t *testing.T, outside string) {
	t.Helper()
	for rel, want := range map[string]string{"secret": "outside's own", "dir/inner": "outside's inner"} {
		if got, err := os.ReadFile(filepath.Join(outside, rel)); err != nil || string(got) != want {
			t.Errorf("outside %s: %q %v", rel, got, err)
		}
	}
}

// covers D352 — a held tree's overwrite and unlink touch nothing outside the
// record: a hard link to a file outside is never overwritten (its other
// name keeps its content), a planted link to a file or a directory outside
// is unlinked, never followed; everything of the record but its record
// file is gone.
func TestOverwriteAndUnlinkStayInside(t *testing.T) {
	root, r := wipeRecord(t)
	outside := outsideWorld(t, root, r)
	defer SetTestViability(func(string) (bool, string) { return true, "a test's disk" })()
	hold := HoldRel(Dir, r.ID)
	n, skipped, err := Overwrite(context.Background(), root, hold)
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 1 || n < 5 {
		t.Errorf("overwritten %d, skipped %d", n, skipped)
	}
	if got, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(hold), "tree/apps/x/index.html")); strings.Trim(string(got), "\x00") != "" || len(got) != len("source") {
		t.Errorf("a file of the tile wasn't overwritten: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(hold), "tree/data/resources-enc/SK/files/AbCdEf")); string(got) != "cipher" {
		t.Errorf("ciphertext was overwritten (its key is the point): %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(hold), RecordFile)); !strings.Contains(string(got), r.ID) {
		t.Error("the record was overwritten")
	}
	assertOutside(t, outside)
	if err := Unlink(context.Background(), root, hold); err != nil {
		t.Fatal(err)
	}
	if left, err := HoldLeft(root, hold); err != nil || len(left) > 0 {
		t.Fatalf("left: %v %v", left, err)
	}
	assertOutside(t, outside)
	if err := RemoveHold(root, hold, true); err != nil || exists(root, hold) {
		t.Fatalf("the record stays: %v", err)
	}
}

// covers D352 — a directory swapped for a link after the checks, before the
// confined run: inside the tree (a sub-directory become a link out) and
// the holding root itself (become a link to a directory outside) — nothing
// outside is overwritten or removed.
func TestSwappedDirectoryAfterTheCheck(t *testing.T) {
	defer SetTestViability(func(string) (bool, string) { return true, "a test's disk" })()
	for _, which := range []string{"sub", "hold"} {
		t.Run(which, func(t *testing.T) {
			root, r := wipeRecord(t)
			outside := outsideWorld(t, root, r)
			hold := HoldRel(Dir, r.ID)
			swap := filepath.Join(root, filepath.FromSlash(hold), "tree", "apps", "x", "sub")
			to := filepath.Join(outside, "dir")
			if which == "hold" {
				swap, to = filepath.Join(root, filepath.FromSlash(hold)), outside
			}
			done := false
			defer SetTestBeforeConfined(func(string) {
				if done {
					return
				}
				done = true
				if err := os.Rename(swap, swap+".away"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(to, swap); err != nil {
					t.Fatal(err)
				}
			})()
			_, _, oerr := Overwrite(context.Background(), root, hold)
			uerr := Unlink(context.Background(), root, hold)
			if which == "hold" && (oerr == nil || uerr == nil) {
				t.Errorf("a holding root that became a link was worked in: %v %v", oerr, uerr)
			}
			assertOutside(t, outside)
			if which == "sub" {
				if _, err := os.Lstat(swap); err == nil {
					t.Error("the planted link wasn't unlinked")
				}
			}
		})
	}
}

// covers D352 — a volume root or a volume that is a link: its key is never
// reached through it.
func TestVolumeKeysNeverThroughALink(t *testing.T) {
	root, r := wipeRecord(t)
	outside := filepath.Join(t.TempDir(), "vol")
	write(t, outside, map[string]string{"files/gocryptfs.conf": "outside key"})
	own := HoldRel(Dir, r.ID)
	sk := filepath.Join(root, filepath.FromSlash(own), "tree/data/resources-enc/SK")
	if err := os.RemoveAll(sk); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, sk); err != nil {
		t.Fatal(err)
	}
	if _, _, err := DestroyVolumeKeys(root, r, true); err == nil {
		t.Error("a volume root that is a link was gone through")
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "files/gocryptfs.conf")); string(got) != "outside key" {
		t.Fatal("the key outside was touched")
	}
	// a volume (one level down) that is a link: not a volume, skipped
	if err := os.Remove(sk); err != nil {
		t.Fatal(err)
	}
	write(t, root, map[string]string{own + "/tree/data/resources-enc/SK/real/gocryptfs.conf": "k"})
	if err := os.Symlink(filepath.Join(outside, "files"), filepath.Join(sk, "files")); err != nil {
		t.Fatal(err)
	}
	if n, _, err := DestroyVolumeKeys(root, r, true); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "files/gocryptfs.conf")); string(got) != "outside key" {
		t.Fatal("the key behind a link was touched")
	}
}

// covers D352 — shredding is said only where an overwrite reaches a file's
// blocks: ext4 or xfs on a local spinning disk; never on copy-on-write,
// network, memory or overlay filesystems, a solid-state disk, a loop
// device, or a disk that can't be told; xfs says its reflink caveat.
func TestViabilityWords(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		magic int64
		rot   *bool
		loop  bool
		ok    bool
		says  string
	}{
		{magicExt, &yes, false, true, "overwritten once"},
		{magicXFS, &yes, false, true, "reflink"},
		{magicExt, &no, false, false, "solid-state"},
		{magicExt, nil, false, false, "can't tell"},
		{magicExt, &yes, true, false, "loop"},
		{magicBtrfs, &yes, false, false, "copy-on-write"},
		{magicCeph, nil, false, false, "network"},
		{magicTmpfs, nil, false, false, "memory"},
		{magicOverlay, nil, false, false, "beneath"},
		{magicZFS, nil, false, false, "copy-on-write"},
		{0x1234, nil, false, false, "not one where"},
	} {
		ok, why := viability(c.magic, c.rot, c.loop)
		if ok != c.ok || !strings.Contains(why, c.says) {
			t.Errorf("%s: %v %q", fsWords(c.magic), ok, why)
		}
		if strings.Contains(why, "unlinked") && !ok {
			t.Errorf("%s: the reason says what is done (the step does): %q", fsWords(c.magic), why)
		}
	}
	// the host's own scratch: whatever it is, it says it in words
	if sh := Viability(t.TempDir(), "."); sh.Why == "" {
		t.Error("no words")
	}
}
