package broker

// restore_unregistered_test.go — a backup's restore is an act for its scope
// (actVolumeGate), not a view of the registry: into a path no tile is
// registered at (a disaster recovery into a fresh workspace, a tile removed
// long ago) its data mounts, is written and recorded, and the tile stands
// with it after a rescan; a delete's or a restore's hold of the scope still
// refuses it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

const unregComp = "apps/back-from-backup"

// unregArchive is unregComp's archive: its source, declaring one
// filesystem resource, and one file of that resource's data.
func unregArchive(t *testing.T) *strings.Reader {
	t.Helper()
	man := backup.Manifest{Component: unregComp, Scope: unregComp, ScopeRoot: true, Includes: []string{"source", "data"}}
	buf := safetyArchive(t, man,
		archiveEntry{"source/xbin.json", `{"runtime":"static"}`},
		archiveEntry{"source/scope.json", `{"resources":{"files":{"type":"filesystem"}}}`},
		archiveEntry{"source/index.html", "<html>back</html>"},
		archiveEntry{backup.FSPrefix + "files/hello.txt", "hello from the backup"})
	return strings.NewReader(buf.String())
}

// unregBroker is a broker whose vault is unsealed, with gocryptfs: the real
// one under XBIN_GOCRYPTFS (and /dev/fuse), else fakeResEnc's stand-in.
func unregBroker(t *testing.T, real bool) *Broker {
	t.Helper()
	b := testBroker(t)
	if real {
		bin := os.Getenv("XBIN_GOCRYPTFS")
		if fi, err := os.Stat(bin); bin == "" || err != nil || fi.Mode()&0o111 == 0 {
			t.Skip("XBIN_GOCRYPTFS names no gocryptfs binary: skipping the FUSE case")
		}
		if _, err := os.Stat("/dev/fuse"); err != nil {
			t.Skip("/dev/fuse absent: skipping the FUSE case")
		}
		b.resenc = resenc.New(b.Reg.Root, bin, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	} else {
		fakeResEnc(t, b)
	}
	t.Cleanup(func() { b.resenc.UnmountAll() }) // the unseal mounts the fixture's own volumes
	if err := b.UnsealOrInit("restore-pass"); err != nil {
		t.Fatal(err)
	}
	return b
}

// covers D351 — the backup restore of a tile with file-backed data into a
// path no tile is registered at: the data is restored into its volume,
// recorded as the archive holds it, and after a rescan the tile stands
// with its data.
func TestBackupRestoreIntoAnUnregisteredPath(t *testing.T) {
	for _, real := range []bool{false, true} {
		t.Run(map[bool]string{false: "stand-in", true: "gocryptfs"}[real], func(t *testing.T) {
			b := unregBroker(t, real)
			if b.Reg.HasScope(unregComp) {
				t.Fatal("premise: the scope is registered")
			}
			if _, err := b.restore(unregComp, unregArchive(t), nil); err != nil {
				t.Fatalf("restore into an unregistered path: %v", err)
			}
			k, err := b.resKeys(resTarget{Scope: unregComp, Name: "files"}, util.MainDeployment)
			must(t, err)
			if got := b.volumeType(k); got != "filesystem" {
				t.Errorf("the volume is recorded as %q", got)
			}
			must(t, b.Reg.Rescan())
			if _, ok := b.Reg.Component(unregComp); !ok || !b.Reg.HasScope(unregComp) {
				t.Fatal("the restored tile doesn't stand after a rescan")
			}
			if real && !b.resenc.Mounted(k.DirKey, k.Name) {
				t.Fatal("its volume isn't mounted")
			}
			if got, err := os.ReadFile(filepath.Join(b.resMount(k, false), "hello.txt")); err != nil || string(got) != "hello from the backup" {
				t.Errorf("its data: %q %v", got, err)
			}
		})
	}
}

// covers D351 — a backup restore into a scope a delete (or a tile restore)
// holds is refused, nothing of its data made.
func TestBackupRestoreRefusedWhileADeleteHoldsTheScope(t *testing.T) {
	b := unregBroker(t, false)
	release := b.holdScopeForDelete(unregComp, unregComp)
	_, err := b.restore(unregComp, unregArchive(t), nil)
	release()
	if err == nil || !strings.Contains(err.Error(), "being deleted or restored") {
		t.Fatalf("a restore into a held scope: %v", err)
	}
	k, _ := b.resKeys(resTarget{Scope: unregComp, Name: "files"}, util.MainDeployment)
	for _, p := range []string{b.resenc.CipherDir(k.DirKey, k.Name), b.volumeTypePath(k)} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("made while held: %s", p)
		}
	}
}
