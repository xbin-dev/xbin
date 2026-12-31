//go:build linux

package resenc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

// slowFile is a file full of 'p' whose pages come at once, but for all from the
// second on: whoever reads one of these waits until free is closed.
type slowFile struct {
	fs.Inode
	size  int
	asked chan struct{} // closed when somebody waits
	free  chan struct{}
	once  sync.Once
}

func (s *slowFile) Open(context.Context, uint32) (fs.FileHandle, uint32, syscall.Errno) {
	return nil, 0, 0
}

func (s *slowFile) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Mode, out.Size = 0o400, uint64(s.size)
	return 0
}

func (s *slowFile) Read(_ context.Context, _ fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	if off > 0 {
		s.once.Do(func() { close(s.asked) })
		<-s.free
	}
	return fuse.ReadResultData(bytes.Repeat([]byte("p"), min(len(dest), max(0, s.size-int(off))))), 0
}

// slowBuffer is memory full of 'p' that a system call can read only as far as
// its first page, until free is closed. Only system calls may touch it: a
// thread of Go's that waits for memory holds up all others.
func slowBuffer(t *testing.T, size int) ([]byte, *slowFile) {
	t.Helper()
	s := &slowFile{size: size, asked: make(chan struct{}), free: make(chan struct{})}
	dir := t.TempDir()
	root := &fs.Inode{}
	srv, err := fs.Mount(dir, root, &fs.Options{OnAdd: func(ctx context.Context) {
		root.AddChild("slow", root.NewPersistentInode(ctx, s, fs.StableAttr{Mode: syscall.S_IFREG}), false)
	}})
	if err != nil {
		t.Skipf("no FUSE here: %v", err)
	}
	t.Cleanup(func() { srv.Unmount() })
	fd, err := unix.Open(filepath.Join(dir, "slow"), unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	b, err := unix.Mmap(fd, 0, size, unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Munmap(b) })
	if err := unix.Madvise(b, unix.MADV_RANDOM); err != nil { // one page at a time
		t.Fatal(err)
	}
	if err := unix.Madvise(b[:os.Getpagesize()], unix.MADV_POPULATE_READ); err != nil {
		t.Skipf("this kernel has no MADV_POPULATE_READ: %v", err)
	}
	return b, s
}

// SQLite uses its journal again (journal_mode=PERSIST, or DELETE with an
// exclusive lock), and somebody looks at the folder while it writes a page
// there: another connection, ls, a backup. gocryptfs empties the journal when
// it is begun anew, and the kernel isn't told; so it learns the new length from
// that look, and what lies behind it in its own memory it makes zeros, also
// what the write has put there and gocryptfs hasn't got yet.
func TestJournalUsedAgainWhileOthersLook(t *testing.T) {
	v := newKillable(t)
	mnt, _ := v.mount()
	defer v.unmount()
	const page = 65536
	if err := os.WriteFile(filepath.Join(mnt, "x.db"), []byte("SQLite format 3\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(mnt, "x.db-journal")
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	write := func(b []byte, at int64) {
		t.Helper()
		if _, err := f.WriteAt(b, at); err != nil {
			t.Fatal(err)
		}
	}
	magic := []byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7, 0, 0, 0, 1}
	head := make([]byte, 512)
	head[12], head[19], head[22], head[25] = 7, 4, 2, 1 // a number, 4 pages, sectors of 512 bytes, pages of 65536
	number := []byte{0, 0, 0, 1}
	// The first use of the journal
	write(head, 0)
	write(number, 512)
	write(bytes.Repeat([]byte("o"), page), 516)
	write([]byte("sum."), 516+page)
	write(magic, 0)
	if _, err := f.ReadAt(make([]byte, 4096), 0); err != nil { // as a rollback does
		t.Fatal(err)
	}
	// The second one
	buf, slow := slowBuffer(t, 516+page) // its pages lie as those of the file do
	write(head, 0)
	write(number, 512)
	done := make(chan error)
	go func() {
		n, err := unix.Pwrite(int(f.Fd()), buf[516:], 516)
		if err == nil && n != page {
			err = syscall.EIO
		}
		done <- err
	}()
	<-slow.asked // the write has got as far as the second page of its bytes
	if _, err := os.Stat(name); err != nil {
		t.Error(err)
	}
	close(slow.free)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.Close()
	v.unmount() // so that what is read is what gocryptfs got
	mnt, _ = v.mount()
	got, err := os.ReadFile(filepath.Join(mnt, "x.db-journal"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 516+page {
		t.Fatalf("the journal has %d bytes, not %d", len(got), 516+page)
	}
	if n := bytes.Count(got[516:], []byte("p")); n != page {
		first := 516 + bytes.IndexFunc(got[516:], func(r rune) bool { return r != 'p' })
		t.Errorf("of the page that was written into the journal %d of %d bytes are there; wrong from %d on (%q)", n, page, first, got[first])
	}
}
