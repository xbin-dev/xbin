package broker

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// A volume's type record is that volume's state, laid out as its
// ciphertext is (data/resource-types/<dir key>/<name>.json beside
// data/resources-enc/<dir key>/<name>): a deployment's under .deployments,
// a person's partition's under .partitions, main's under the scope key.
// Where a volume is removed its record goes, and nothing of main's moves
// when a deployment's or a partition's does (TestDataSeparation, e2e).

func recordExists(t *testing.T, b *Broker, k resKeys) bool {
	t.Helper()
	_, err := os.Lstat(b.volumeTypePath(k))
	return err == nil
}

// covers the e2e follow-up of the 2026-11-27 fix round — the record follows
// the volume: a deployment's reset (wipeNS), its namespace dropped whole, a
// person's partition dropped, main's volumes wiped (wipeMain), a restore
// that replaces a volume (removeVolumes): each removes the records of the
// volumes it removes, and empty directories with them, and touches no
// other record — main's least of all.
func TestVolumeTypeRecordFollowsTheVolume(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	useMain(t, b)
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": nsCheckpoint(t, calDevScope)})
	key := func(name, dep, pkey string) resKeys {
		k, err := b.resKeysIn(resTarget{Scope: fxCalendar, Name: name}, dep, pkey)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	mainFiles, mainPics := key("files", util.MainDeployment, ""), key("pics", util.MainDeployment, "")
	devFiles, devPics := key("files", "dev", ""), key("devpics", "dev", "")
	for _, k := range []resKeys{devFiles, devPics} {
		usedAs(t, b, k, fxCalendar, map[bool]string{true: "filesystem", false: "blob"}[k == devFiles])
	}
	for _, k := range []resKeys{mainFiles, mainPics, devFiles, devPics} {
		if !recordExists(t, b, k) {
			t.Fatalf("fixture: no record of %s/%s", k.DirKey, k.Name)
		}
	}
	if got, want := b.volumeTypePath(devFiles), filepath.Join(b.Reg.Root, "data", "resource-types", ".deployments", "apps~calendar", "dev", "fs", "files.json"); got != want {
		t.Errorf("dev's record at %s, want beside its ciphertext's layout: %s", got, want)
	}
	mainBefore, _ := os.ReadFile(b.volumeTypePath(mainFiles))

	if err := b.wipe(nsOf(fxCalendar, "dev"), "a reset"); err != nil { // a reset
		t.Fatal(err)
	}
	if recordExists(t, b, devFiles) || recordExists(t, b, devPics) {
		t.Error("dev's reset left its volumes' records")
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "data", "resource-types", ".deployments")); err == nil {
		t.Error("dev's reset left data/resource-types/.deployments behind, empty")
	}
	if after, _ := os.ReadFile(b.volumeTypePath(mainFiles)); string(after) != string(mainBefore) || !recordExists(t, b, mainPics) {
		t.Error("dev's reset touched main's records")
	}

	// a person's partition, dropped whole
	pkey := util.PartitionKey("alice", "uid-alice")
	part := key("pics", util.MainDeployment, pkey)
	if usedAs(t, b, part, fxCalendar, "blob"); !recordExists(t, b, part) {
		t.Fatal("fixture: alice's partition volume")
	}
	if err := b.dropPartitionNS(partNS(fxCalendar, util.MainDeployment, pkey), "a removal"); err != nil {
		t.Fatal(err)
	}
	if recordExists(t, b, part) {
		t.Error("a dropped partition left its volume's record")
	}
	// every partition of the scope, removed (a partition mode switch)
	if usedAs(t, b, part, fxCalendar, "filesystem"); !recordExists(t, b, part) {
		t.Fatal("fixture: alice's partition volume, again")
	}
	if _, err := b.wipePartitionNamespaces(fxCalendar, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "data", "resource-types", ".partitions", "apps~calendar")); err == nil || recordExists(t, b, part) {
		t.Error("removing the scope's partitions left their records")
	}

	// a restore replacing one of main's volumes, then main's wiped
	if err := b.removeVolumes("a restore", []resKeys{mainPics}); err != nil {
		t.Fatal(err)
	}
	if recordExists(t, b, mainPics) || !recordExists(t, b, mainFiles) {
		t.Error("removeVolumes: pics' record kept, or files' removed")
	}
	if err := b.wipeMain(fxCalendar, "a reset"); err != nil {
		t.Fatal(err)
	}
	if recordExists(t, b, mainFiles) {
		t.Error("wipeMain left main's records")
	}
}

// What a program wrote unencrypted to a view's folder while the view was down
// was moved aside (resenc.LeftPath), and is as much a person's or a tile's as the
// volume. It goes where the volume goes, and nobody else's does.
func TestPlainFilesGoWithTheirVolumes(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	useMain(t, b)
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": nsCheckpoint(t, calDevScope)})
	pkey, other := util.PartitionKey("alice", "uid-alice"), util.PartitionKey("bob", "uid-bob")
	left := map[string]string{ // whose they are → where
		"main's files": "apps~calendar/files", "main's pics": "apps~calendar/pics", "dev's": ".deployments/apps~calendar/dev/fs/files",
		"alice's": ".partitions/apps~calendar/main/" + pkey + "/fs/files", "bob's": ".partitions/apps~calendar/main/" + other + "/fs/files",
		"another tile's": "apps~calendar~side/files",
	}
	goes := func(what string, act func() error, whose ...string) {
		t.Helper()
		for _, folder := range left {
			nsWrite(t, b.Reg.Root, map[string]string{".xbin/resenc-left/" + folder + "/20261231-1/note": "in plain"})
		}
		if err := act(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		for who, folder := range left {
			_, err := os.Lstat(resenc.LeftPath(b.Reg.Root, folder))
			if gone := os.IsNotExist(err); gone != slices.Contains(whose, who) {
				t.Errorf("after %s %s plain files are gone: %v", what, who, gone)
			}
		}
	}
	goes("a reset of dev", func() error { return b.wipe(nsOf(fxCalendar, "dev"), "a reset") }, "dev's")
	goes("alice's removal", func() error {
		return b.dropPartitionNS(partNS(fxCalendar, util.MainDeployment, pkey), "a removal")
	}, "alice's")
	goes("a restore of main's pics", func() error {
		k, err := b.resKeys(resTarget{Scope: fxCalendar, Name: "pics"}, util.MainDeployment)
		if err != nil {
			return err
		}
		return b.removeVolumes("a restore", []resKeys{k})
	}, "main's pics")
	goes("a mode switch, of people", func() error { return b.removePartitionsOf(fxCalendar) }, "alice's", "bob's")
	goes("a mode switch, of main", func() error {
		return b.wipeMainNamespace(wipeTarget{Tile: fxCalendar, Scope: fxCalendar, OwnsMain: true}, &wipeSummary{})
	}, "main's files", "main's pics")
}

// covers the e2e follow-up of the 2026-11-27 fix round — with a real
// gocryptfs (XBIN_GOCRYPTFS; skipped without it): a volume removed and made
// again at the same keys is another volume — a new gocryptfs.diriv — so a
// record of the old one, were it left, reads as none.
func TestVolumeIdentityAfterReinit(t *testing.T) {
	b, _ := newNSBroker(t)
	realGocryptfs(t, b)
	useMain(t, b)
	k, _ := b.resKeys(resTarget{Scope: fxCalendar, Name: "files"}, util.MainDeployment)
	old, err := os.ReadFile(b.volumeTypePath(k))
	if err != nil || b.volumeType(k) != "filesystem" || b.volumeID(k) == "" {
		t.Fatalf("fixture: %s %v %q", old, err, b.volumeID(k))
	}
	id := b.volumeID(k)
	if err := b.removeVolumes("a restore", []resKeys{k}); err != nil {
		t.Fatal(err)
	}
	usedAs(t, b, k, fxCalendar, "blob")
	if b.volumeID(k) == id || b.volumeID(k) == "" {
		t.Fatalf("the volume made again has diriv %q (the old one's %q)", b.volumeID(k), id)
	}
	if err := os.WriteFile(b.volumeTypePath(k), old, 0o600); err != nil { // as if the record were left
		t.Fatal(err)
	}
	if got := b.volumeType(k); got != "" {
		t.Errorf("the old volume's record reads %q for the volume made again, want none", got)
	}
}

// Every start and every blob request comes by the note of its volume's type. One
// that takes long, for its drive is slow, keeps nobody else's volume waiting, new
// ones neither.
func TestTypesAreNotedSideBySide(t *testing.T) {
	f := newActFx(t)
	b := f.b
	b.volTypeMu.RLock() // somebody notes the calendar's files
	defer b.volTypeMu.RUnlock()
	busy := b.typeLock(f.key(util.MainDeployment, "files"))
	busy.Lock()
	defer busy.Unlock()
	others := 0
	for name, typ := range calVolumes {
		k := f.key(util.MainDeployment, name)
		if b.typeLock(k) == busy {
			continue
		}
		others++
		for range 2 { // new, then noted
			done := make(chan bool, 1)
			go func() { done <- b.recordHanded(k, fxCalendar, typ) }()
			select {
			case ok := <-done:
				if !ok || b.volumeType(k) != typ {
					t.Errorf("%s is noted as %q", name, b.volumeType(k))
				}
			case <-time.After(time.Minute):
				t.Fatalf("%s waits for somebody else's", name)
			}
		}
	}
	if others == 0 {
		t.Error("no other volume was looked at")
	}
}
