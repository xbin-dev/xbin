//go:build linux

package resenc

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Whether a view is mounted is asked at every request to a tile with files.
// The answer comes from the kernel about that one folder: the table of all
// mounts isn't read, and a gocryptfs that hangs holds nobody up, as a stat
// of its view would.
func TestMountedLooksAtOneFolder(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	mnt, _, pid := pinnedView(t, m)
	if _, _, known := mountRootAt(mnt); !known {
		t.Skip("this kernel doesn't say whether a folder is a mount's root (Linux 5.8)")
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	defer syscall.Kill(pid, syscall.SIGCONT)
	before, answered := TableReads(), make(chan bool, 1)
	go func() {
		up := true
		for range 1000 {
			up = up && m.Mounted(pinnedKey, "db") && IsMountPoint(mnt)
		}
		answered <- up
	}()
	select {
	case up := <-answered:
		if !up {
			t.Error("a mounted view isn't said to be mounted")
		}
	case <-time.After(30 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGCONT)
		t.Fatal("the question waits for a gocryptfs that hangs")
	}
	if n := TableReads() - before; n != 0 {
		t.Errorf("the table of mounts was read %d times", n)
	}
}

// The kernel's answer is the table's, for what is a mount and what isn't;
// the table is what is left where the kernel can't say.
func TestMountRootIsTheTable(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink("/proc", link); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[string]bool{"/": true, "/proc": true, "/proc/self": false, dir: false, filepath.Join(dir, "missing"): false, link: false, "/proc/version/x": false} {
		is, _, known := mountRootAt(d)
		if !known {
			t.Skipf("this kernel doesn't say whether %s is a mount's root", d)
		}
		if is != want || inTable(d) != want {
			t.Errorf("%s: the kernel says %v, the table %v, want %v", d, is, inTable(d), want)
		}
	}
	f, err := os.Open("/proc")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if is, _, known := mountRootOf(f); !is || !known {
		t.Errorf("the open /proc: a mount's root %v, known %v", is, known)
	}
}
