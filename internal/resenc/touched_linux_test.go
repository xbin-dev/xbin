//go:build linux

package resenc

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// A program writes into a file while another reads it, and then somebody sets
// the file's mode or times: chmod -R, touch, a backup that puts the time of
// access back. Who reads the file afterwards has to find what was written.
//
// The kernel keeps a file's pages in its own memory. It can take a page from
// there that a write has just put there and that gocryptfs hasn't got yet, if
// it hears that the file was changed by an earlier write; whoever reads then
// brings the old page back. The next time it hears of a change it drops that
// page too, but after such a setting it takes the file's new time without a
// look at its pages, and there is no next time. SQLite then read an old page of
// its own log or journal, and wrote it into the database.
func TestWhatWasWrittenIsReadAfterTheFileWasTouched(t *testing.T) {
	v := newKillable(t)
	mnt, _ := v.mount()
	defer v.unmount()
	name := filepath.Join(mnt, "x.db-wal")
	for what, touch := range map[string]func() error{
		"its owner is set": func() error { return os.Chown(name, os.Getuid(), os.Getgid()) },
		"its mode is set":  func() error { return os.Chmod(name, 0o600) },
		"the time it was read last is set": func() error {
			return unix.UtimesNanoAt(unix.AT_FDCWD, name, []unix.Timespec{{Nsec: unix.UTIME_NOW}, {Nsec: unix.UTIME_OMIT}}, 0)
		},
		"both its times are set": func() error {
			return unix.UtimesNanoAt(unix.AT_FDCWD, name, []unix.Timespec{{Nsec: unix.UTIME_NOW}, {Nsec: unix.UTIME_NOW}}, 0)
		},
		"nobody touches it": func() error { return nil },
	} {
		t.Run(what, func(t *testing.T) {
			// Somebody else on this machine who looks at the file between the first
			// write and the look below takes the change that look is to hear of. So it
			// is tried until the old page is there
			for try := 0; !oldPageStays(t, name, touch); try++ {
				if try == 20 {
					t.Skip("this kernel keeps the page of a write that is under way")
				}
			}
		})
	}
}

// oldPageStays writes "p" over a page of "o", has the old page brought back into
// the kernel's memory meanwhile, touches the file, and fails if the page still
// reads as it was. False: the old page didn't come back.
func oldPageStays(t *testing.T, name string, touch func() error) bool {
	const page = 4096
	if err := os.WriteFile(name, bytes.Repeat([]byte("o"), 3*page), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	first := func() byte {
		t.Helper()
		b := make([]byte, page)
		if _, err := r.ReadAt(b, 0); err != nil {
			t.Fatal(err)
		}
		return b[0]
	}
	buf, slow := slowBuffer(t, 2*page)
	first()                                                   // the kernel has the page
	if _, err := w.WriteAt([]byte("x"), 2*page); err != nil { // a change it hasn't heard of
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		n, err := unix.Pwrite(int(w.Fd()), buf, 0)
		if err == nil && n != 2*page {
			err = syscall.EIO
		}
		done <- err
	}()
	<-slow.asked // the first page of it is in the kernel's memory, and not with gocryptfs yet
	if _, err := os.Stat(name); err != nil {
		t.Error(err)
	}
	was := first()
	close(slow.free)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if was != 'o' {
		return false
	}
	if err := touch(); err != nil {
		t.Fatal(err)
	}
	if got := first(); got != 'p' {
		t.Errorf("a page that was written reads as it was before: %q, not \"p\"", got)
	}
	return true
}
