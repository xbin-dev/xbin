package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// TestMain runs the tests in namespaces of their own, where they may mount.
func TestMain(m *testing.M) {
	if otherSelf() {
		return
	}
	if inside() {
		dir, err := settle()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Setenv("TMPDIR", dir)
	} else if missing() == "" {
		os.Exit(goApart())
	}
	os.Exit(m.Run())
}

func needMounts(t *testing.T) {
	if os.Getpid() != 1 {
		t.Skip("this machine lacks " + missing())
	}
}

// TestRecorder makes every call there is and looks whether each was written
// down, once, in order and with the right numbers. A sync that is missed here
// would condemn a program that did everything right.
func TestRecorder(t *testing.T) {
	needMounts(t)
	store, seen := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(store, "old"), []byte("was here"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := newRecorder(store)
	if err != nil {
		t.Fatal(err)
	}
	base, err := rec.adopt()
	if err != nil {
		t.Fatal(err)
	}
	stop, err := rec.serve(seen)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	at := func(n string) string { return filepath.Join(seen, n) }
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func(n string, flags int) int {
		t.Helper()
		fd, err := unix.Open(at(n), flags, 0o600)
		ok(err)
		return fd
	}

	f := open("f", unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	big := []byte(strings.Repeat("0123456789abcdef", 64<<10/16*3)) // more than a request of 128 kB
	n, err := unix.Pwrite(f, big, 18)
	if ok(err); n != len(big) {
		t.Fatal("short write")
	}
	ok(unix.Fallocate(f, unix.FALLOC_FL_KEEP_SIZE, 0, 1<<20))
	ok(unix.Fdatasync(f))
	ok(unix.Fsync(f))
	ok(unix.Ftruncate(f, 5000))
	ok(unix.Truncate(at("f"), 100))
	ok(unix.Fallocate(f, 0, 0, 300))
	ok(unix.Fchmod(f, 0o640))
	ok(unix.Setxattr(at("f"), "user.x", []byte("y"), 0))
	ok(unix.Removexattr(at("f"), "user.x"))
	ok(unix.Mkdir(at("d"), 0o700))
	ok(unix.Link(at("f"), at("d/l")))
	ok(unix.Symlink("nowhere", at("s")))
	ok(unix.Rename(at("d/l"), at("d/m")))
	ok(unix.Renameat2(unix.AT_FDCWD, at("d/m"), unix.AT_FDCWD, at("s"), unix.RENAME_EXCHANGE))
	for _, d := range []string{"", "d"} {
		fd := open(d, unix.O_RDONLY|unix.O_DIRECTORY)
		ok(unix.Fsync(fd))
		ok(unix.Fdatasync(fd))
		ok(unix.Close(fd))
	}
	ok(unix.Close(open("old", unix.O_WRONLY|unix.O_TRUNC)))
	g := open("g", unix.O_WRONLY|unix.O_CREAT|unix.O_DSYNC)
	if _, err := unix.Write(g, []byte("synced")); err != nil {
		t.Fatal(err)
	}
	ok(unix.Close(g))
	ok(unix.Unlink(at("g")))
	ok(unix.Fsync(f)) // still open, whatever its names are
	ok(unix.Close(f))
	ok(unix.Unlink(at("d/m")))
	ok(unix.Rmdir(at("d")))
	if err := unix.Mknod(at("p"), unix.S_IFREG|0o600, 0); err != nil {
		t.Fatal(err)
	}

	const old, fn, dn, sn, gn, pn = 1, 2, 3, 4, 5, 6
	want := []string{
		"create 2 f", "write 2 at 18 len 196608", "allocate 2", "sync 2 data", "sync 2",
		"length 2 5000", "length 2 100", "length 2 300", "mode 2", "xattr 2 user.x", "xattr 2 user.x",
		"mkdir 3 d", "link 2 l", "symlink 4 s", "rename 2 l m", "rename 2 m s",
		"sync of folder 0", "sync of folder 0 data", "sync of folder 3", "sync of folder 3 data",
		"length 1 0", "create 5 g", "write 5 at 0 len 6", "sync 5 data", "unlink 5 g", "sync 2",
		"unlink 4 m", "rmdir 3 d", "create 6 p",
	}
	var got []string
	for _, o := range rec.ops {
		s := fmt.Sprintf("%v %d", o.kind, o.file)
		switch o.kind {
		case opWrite:
			s += fmt.Sprintf(" at %d len %d", o.off, len(o.data))
		case opSetSize:
			s += fmt.Sprintf(" %d", o.size)
		}
		if o.name != "" {
			s += " " + o.name
		}
		if o.name2 != "" {
			s += " " + o.name2
		}
		if o.datasync {
			s += " data"
		}
		got = append(got, s)
	}
	for i := range max(len(want), len(got)) {
		g, w := "nothing", "nothing"
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			t.Fatalf("call %d was noted as %q, want %q\nall: %q", i, g, w, got)
		}
	}
	if rec.err != nil {
		t.Fatal(rec.err)
	}
	r := &recording{base: base, ops: rec.ops}
	if err := r.complete(store); err != nil {
		t.Fatal(err)
	}
}

// TestRecorderIsBlindTo: what the kernel doesn't tell a FUSE file system. Were
// that to change, the README has to change too.
func TestRecorderIsBlindTo(t *testing.T) {
	needMounts(t)
	store, seen := t.TempDir(), t.TempDir()
	rec, err := newRecorder(store)
	if err != nil {
		t.Fatal(err)
	}
	stop, err := rec.serve(seen)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	f, err := os.Create(filepath.Join(seen, "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString("x")
	before := rec.mark()
	if err := unix.Syncfs(int(f.Fd())); err != nil {
		t.Fatal(err)
	}
	if err := unix.SyncFileRange(int(f.Fd()), 0, 0, unix.SYNC_FILE_RANGE_WAIT_BEFORE|unix.SYNC_FILE_RANGE_WRITE|unix.SYNC_FILE_RANGE_WAIT_AFTER); err != nil && err != syscall.ESPIPE {
		t.Fatal(err)
	}
	if rec.mark() != before {
		t.Fatalf("syncfs or sync_file_range is seen now: %v", rec.ops[before:])
	}
}
