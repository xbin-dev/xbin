package resenc

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const partKey = ".partitions/apps~docs/main/u-0123456789abcdef0123456789abcdef/fs"

// covers PD-48 — the directory keys resenc takes: main's (one segment), a
// deployment's, and now a user partition's; nothing else.
func TestPartitionDirKeys(t *testing.T) {
	for key, want := range map[string]bool{
		"apps~docs": true, ".deployments/apps~docs/dev/fs": true, partKey: true,
		".partitions/apps~docs/main/fs":               false,
		".partitions/apps~docs/main/u-1/x":            false,
		".partitions/.x/main/u-1/fs":                  false,
		".partitions/apps~docs/../u-1/fs":             false,
		".deployments/apps~docs/dev/u-1/fs":           false,
		".partitions/apps~docs/main/u-1/fs/extra":     false,
		".partitions/apps~docs/main/u-1\x00/fs":       false,
		".other/apps~docs/main/u-0123456789abcdef/fs": false,
	} {
		if dirKeyOK(key) != want {
			t.Errorf("dirKeyOK(%q) = %v", key, !want)
		}
		if PartitionVolume(key) != (want && strings.HasPrefix(key, ".partitions/")) {
			t.Errorf("PartitionVolume(%q) = %v", key, !want)
		}
	}
}

// covers PD-48 — a real user partition's volume (FUSE; skipped without it):
// initialized with the cheap scrypt cost, it round-trips its data across an
// idle unmount and the next mount.
func TestPartitionVolumeRoundTrip(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(func() { m.UnmountAll() })
	mnt, err := m.Ensure(partKey+"/files", partKey, "files", false)
	if err != nil {
		t.Skipf("gocryptfs mount failed (no userns/FUSE perms here?): %v", err)
	}
	conf, err := os.ReadFile(filepath.Join(m.CipherDir(partKey, "files"), "gocryptfs.conf"))
	if err != nil || !strings.Contains(string(conf), `"N": 1024`) {
		t.Errorf("the volume's scrypt cost isn't 2^10: %s %v", conf, err)
	}
	if err := os.WriteFile(filepath.Join(mnt, "note"), []byte("alice's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := m.UnmountIdle(time.Now().Add(2*time.Hour), time.Hour, nil); len(got) != 1 || m.Mounted(partKey, "files") {
		t.Fatalf("idle unmount: %+v, mounted %v", got, m.Mounted(partKey, "files"))
	}
	if _, err := m.Ensure(partKey+"/files", partKey, "files", false); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(mnt, "note")); err != nil || string(b) != "alice's" {
		t.Errorf("after the remount: %q %v", b, err)
	}
}

// Dear volumes and cheap ones: what their gocryptfs.conf says about the
// stretching of the password decides, and how many mount at a time.
func TestKinds(t *testing.T) {
	dir := t.TempDir()
	for conf, want := range map[string]int{
		`{"ScryptObject":{"N":1024}}`: cheap, `{"ScryptObject":{"N":2048}}`: dear, `{"ScryptObject":{"N":65536}}`: dear, `not JSON`: cheap, ``: cheap,
	} {
		if err := os.WriteFile(filepath.Join(dir, confFile), []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := kindOf(dir); got != want {
			t.Errorf("%s: kind %d, want %d", conf, got, want)
		}
	}
	if got := kindOf(filepath.Join(dir, "none")); got != cheap {
		t.Errorf("one that isn't there yet: kind %d", got)
	}
	was := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(was)
	for cpus, want := range map[int]int{1: 8, 2: 8, 32: 8, 64: 16} {
		runtime.GOMAXPROCS(cpus)
		if got := mountPlaces(); got[cheap] != want || got[dear] != 2 {
			t.Errorf("on %d processors %d and %d mount at a time, want %d and 2", cpus, got[cheap], got[dear], want)
		}
	}
}
