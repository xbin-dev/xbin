package broker

import (
	"os"
	"path/filepath"
	"testing"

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
	noRemount(t)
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
		if !b.ensureVolume(k, fxCalendar, map[bool]string{true: "filesystem", false: "blob"}[k == devFiles]) {
			t.Fatal("fixture: dev's volume didn't mount")
		}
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
	if !b.ensureVolume(part, fxCalendar, "blob") || !recordExists(t, b, part) {
		t.Fatal("fixture: alice's partition volume")
	}
	if err := b.dropPartitionNS(partNS(fxCalendar, util.MainDeployment, pkey), "a removal"); err != nil {
		t.Fatal(err)
	}
	if recordExists(t, b, part) {
		t.Error("a dropped partition left its volume's record")
	}
	// every partition of the scope, removed (a partition mode switch)
	if !b.ensureVolume(part, fxCalendar, "filesystem") || !recordExists(t, b, part) {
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

// covers the e2e follow-up of the 2026-11-27 fix round — with a real
// gocryptfs (XBIN_GOCRYPTFS; skipped without it): a volume removed and made
// again at the same keys is another volume — a new gocryptfs.diriv — so a
// record of the old one, were it left, reads as none.
func TestVolumeIdentityAfterReinit(t *testing.T) {
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if fi, err := os.Stat(bin); bin == "" || err != nil || fi.Mode()&0o111 == 0 {
		t.Skip("XBIN_GOCRYPTFS names no gocryptfs binary: skipping the FUSE test")
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		t.Skip("/dev/fuse absent: skipping the FUSE test")
	}
	b, _ := newNSBroker(t)
	b.resenc = resenc.New(b.Reg.Root, bin, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	t.Cleanup(func() { b.resenc.UnmountAll() })
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	k, _ := b.resKeys(resTarget{Scope: fxCalendar, Name: "files"}, util.MainDeployment)
	if !b.resenc.Mounted(k.DirKey, k.Name) {
		t.Skip("the volume didn't mount: no FUSE mount allowed here?")
	}
	old, err := os.ReadFile(b.volumeTypePath(k))
	if err != nil || b.volumeType(k) != "filesystem" || b.volumeID(k) == "" {
		t.Fatalf("fixture: %s %v %q", old, err, b.volumeID(k))
	}
	id := b.volumeID(k)
	noRemount(t)
	if err := b.removeVolumes("a restore", []resKeys{k}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.mountVolume(k, fxCalendar, "blob"); err != nil {
		t.Fatal(err)
	}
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
