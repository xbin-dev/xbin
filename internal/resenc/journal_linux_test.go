//go:build linux

package resenc

import (
	"bytes"
	"context"
	"errors"
	"io"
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
// it is begun anew. If it were shorter then, the kernel, which isn't told,
// would learn the new length from that look, and make zeros of what lies behind
// it in its own memory, also of what the write has put there and gocryptfs
// hasn't got yet. So the journal stays as long as it was, up to the end of its
// last block of 4,096 bytes.
func TestJournalUsedAgainWhileOthersLook(t *testing.T) { journalUsedAgain(t, false) }

// The same, and the journal is closed and opened again in between, as when one
// connection ends and the next one goes on: what the kernel hears of the
// journal's length doesn't depend on who has it open.
func TestJournalOpenedAgainWhileOthersLook(t *testing.T) { journalUsedAgain(t, true) }

func journalUsedAgain(t *testing.T, again bool) {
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
	if again {
		// Another connection goes on with it: nobody has the journal open for a moment
		f.Close()
		if f, err = os.OpenFile(name, os.O_RDWR, 0o600); err != nil {
			t.Fatal(err)
		}
		defer f.Close()
	}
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
	if len(got) != endOfBlock(516+page+4) { // as long as it was after its first use
		t.Fatalf("the journal has %d bytes, not %d", len(got), endOfBlock(516+page+4))
	}
	if n := bytes.Count(got[516:516+page], []byte("p")); n != page {
		first := 516 + bytes.IndexFunc(got[516:], func(r rune) bool { return r != 'p' })
		t.Errorf("of the page that was written into the journal %d of %d bytes are there; wrong from %d on (%q)", n, page, first, got[first])
	}
}

// endOfBlock is where the block ends that the last of size bytes is in.
func endOfBlock(size int) int { return (size + 4095) / 4096 * 4096 }

// What others have of a journal that gocryptfs has emptied by itself, through
// the kernel: for all of them it is as long as it was, up to the end of its last
// block, with zeros where its bytes were, until a program gives it another
// length. So the kernel, which keeps the length and the pages of a file in its
// own memory, never hears of one that is shorter than a program made it. And it
// is so on the disk: nothing changes when the last one closes the file, or with
// the next mount.
func TestJournalThatWasEmptiedIsAsLongForAll(t *testing.T) {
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
	head := make([]byte, 512)
	head[12], head[19], head[22], head[25] = 7, 4, 2, 1 // as in the test above
	write(head, 0)
	write([]byte{0, 0, 0, 1}, 512)
	write(bytes.Repeat([]byte("o"), page), 516)
	write([]byte("sum."), 516+page)
	write([]byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7, 0, 0, 0, 1}, 0)
	was := endOfBlock(516 + page + 4)
	write(head, 0) // the second use: gocryptfs empties it here
	want := append(bytes.Clone(head), make([]byte, was-len(head))...)

	long := func(who string, n int64, err error) {
		t.Helper()
		if err != nil || n != int64(len(want)) {
			t.Errorf("%s: the journal has %d bytes (%v), want %d", who, n, err, len(want))
		}
	}
	size := func(fi os.FileInfo, err error) (int64, error) {
		if err != nil {
			return 0, err
		}
		return fi.Size(), nil
	}
	is := func(who string, got []byte, err error) {
		t.Helper()
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %d bytes (%v), of which %d are right; want %d", who, len(got), err, sameBytes(got, want), len(want))
		}
	}
	// Who has it open, who asks by its name, and who opens it only now
	n, err := size(f.Stat())
	long("its writer", n, err)
	n, err = size(os.Stat(name))
	long("by its name", n, err)
	g, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	n, err = size(g.Stat())
	if long("opened later", n, err); n != int64(was) {
		return // (a file that is shorter can't be mapped as far)
	}
	n, err = g.Seek(0, io.SeekEnd)
	long("its end", n, err)
	if _, err = g.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(g)
	is("read", got, err)
	if m, err := unix.Mmap(int(g.Fd()), 0, was, unix.PROT_READ, unix.MAP_SHARED); err != nil {
		t.Error(err)
	} else {
		is("mapped", m, nil)
		unix.Munmap(m)
	}
	// A copy made by the kernel
	if c, err := os.Create(filepath.Join(mnt, "copy")); err != nil {
		t.Error(err)
	} else {
		var from, done int64
		for err == nil && done < int64(was) {
			var k int
			if k, err = unix.CopyFileRange(int(g.Fd()), &from, int(c.Fd()), nil, was-int(done), 0); k == 0 {
				break
			}
			done += int64(k)
		}
		c.Close()
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EXDEV) || errors.Is(err, unix.EOPNOTSUPP) {
			t.Logf("no copy_file_range here: %v", err)
		} else {
			got, err2 := os.ReadFile(filepath.Join(mnt, "copy"))
			is("copied", got, errors.Join(err, err2))
		}
	}
	// What a second connection writes goes where it says, and is read there
	write([]byte{0, 0, 0, 2}, 512)
	copy(want[512:], []byte{0, 0, 0, 2})
	got = make([]byte, was)
	_, err = g.ReadAt(got, 0)
	is("after a write", got, err)
	// Who adds to it adds behind its end
	a, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Write([]byte("more")); err != nil {
		t.Fatal(err)
	}
	want = append(want, "more"...)
	n, err = size(os.Stat(name))
	long("added to", n, err)
	got, err = os.ReadFile(name)
	is("added to", got, err)
	// A program cuts it: that is its length for all
	if err := a.Truncate(100); err != nil {
		t.Fatal(err)
	}
	want = want[:100]
	n, err = size(f.Stat())
	long("cut by a program", n, err)
	got, err = os.ReadFile(name)
	is("cut by a program", got, err)
	// And made longer again: nothing comes back
	if err := os.Truncate(name, 5000); err != nil {
		t.Fatal(err)
	}
	want = append(want, make([]byte, 4900)...)
	got, err = os.ReadFile(name)
	is("made longer", got, err)
	// Emptied once more, all closed, and another mount: as long as it was
	write(head, 0)
	write([]byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7, 0, 0, 0, 1}, 0)
	write(make([]byte, 28), 0)
	want = make([]byte, endOfBlock(5000))
	f.Close()
	g.Close()
	a.Close()
	n, err = size(os.Stat(name))
	long("with nobody who has it open", n, err)
	v.unmount()
	mnt, _ = v.mount()
	got, err = os.ReadFile(filepath.Join(mnt, "x.db-journal"))
	is("in the next mount", got, err)
}

// sameBytes is how many bytes of a and b are the same, at the same place.
func sameBytes(a, b []byte) (n int) {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] == b[i] {
			n++
		}
	}
	return n
}
