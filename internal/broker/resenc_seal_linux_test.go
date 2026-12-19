package broker

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// covers D127c SC-DATA 08-data §3.5 — TestNamespaceVolumeMounts's seal
// with a file of dev's sqlite volume open as it comes (a backup or a blob
// read in flight, a terminal in the view), closed once the seal has taken
// the view's mountpoint away. On a busy machine something held that volume
// as the seal unmounted it: the unmount was refused and the view
// forgotten, left mounted — decrypted, its gocryptfs and key running — for
// nothing to end it any more, the seal saying nothing (the test's
// temporary directory then could not be removed: "unlinkat …/dev/fs/db:
// device or resource busy"). The holder here does that every time: the
// seal detaches the view, the holder lets go, the gocryptfs exits, and
// the seal answers nil.
func TestSealEndsAVolumeInUse(t *testing.T) {
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if fi, err := os.Stat(bin); bin == "" || err != nil || fi.Mode()&0o111 == 0 {
		t.Skip("XBIN_GOCRYPTFS names no gocryptfs binary: skipping the FUSE test")
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		t.Skip("/dev/fuse absent: skipping the FUSE test")
	}
	b, f := newNSBroker(t)
	root := b.Reg.Root
	b.resenc = resenc.New(root, bin, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	t.Cleanup(func() { b.resenc.UnmountAll() })
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	cpDev := nsCheckpoint(t, calDevScope)
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": cpDev})
	cal, _ := b.Reg.Component(fxCalendar)
	v, err := b.Reg.View(cal, registry.ViewCode{Deployment: "dev", Tree: "tree-dev", Root: cpDev})
	if err != nil {
		t.Fatal(err)
	}
	b.DeploymentEnv(v, "dev")
	const dirKey = ".deployments/apps~calendar/dev/fs"
	if !b.resenc.Mounted(dirKey, "db") {
		t.Skip("dev's db volume didn't mount: no FUSE mount allowed here?")
	}
	mnt := b.resenc.MountDir(dirKey, "db")
	held, err := os.Create(filepath.Join(mnt, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release := func() { once.Do(func() { held.Close() }) }
	defer release()
	if _, err := held.WriteString("dev rows"); err != nil {
		t.Fatal(err)
	}
	gone := mountpointGone(t, mnt) // readable at each removal beside db
	doneR, doneW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer doneR.Close()
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		defer release()
		fds := []unix.PollFd{{Fd: int32(gone), Events: unix.POLLIN}, {Fd: int32(doneR.Fd()), Events: unix.POLLIN}}
		for {
			if _, err := unix.Poll(fds, -1); err != nil && !errors.Is(err, unix.EINTR) || fds[1].Revents != 0 || removedName(gone, "db") {
				return
			}
		}
	}()
	err = b.SealResources()
	doneW.Close()
	<-watched
	if err != nil {
		t.Errorf("the seal: %v", err)
	}
	if b.resenc.Mounted(dirKey, "db") {
		t.Error("the seal left dev's db volume mounted, decrypted: a file of it was open as it came")
	}
}

// mountpointGone is an inotify descriptor watching dir's parent for the
// removal of its entries (removedName reads them).
func mountpointGone(t *testing.T, dir string) int {
	t.Helper()
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	if _, err := unix.InotifyAddWatch(fd, filepath.Dir(dir), unix.IN_DELETE); err != nil {
		t.Fatal(err)
	}
	return fd
}

// removedName reads the events waiting on fd (mountpointGone): whether one
// is name's removal.
func removedName(fd int, name string) bool {
	buf := make([]byte, 4096)
	n, err := unix.Read(fd, buf)
	for off := 0; err == nil && off+unix.SizeofInotifyEvent <= n; {
		l := int(binary.NativeEndian.Uint32(buf[off+12:]))
		if string(bytes.TrimRight(buf[off+unix.SizeofInotifyEvent:off+unix.SizeofInotifyEvent+l], "\x00")) == name {
			return true
		}
		off += unix.SizeofInotifyEvent + l
	}
	return false
}
