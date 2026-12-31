package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	ok(unix.UtimesNanoAt(unix.AT_FDCWD, at("f"), []unix.Timespec{{Nsec: unix.UTIME_OMIT}, {Nsec: unix.UTIME_NOW}}, 0))
	ok(os.Chtimes(at("f"), time.Now(), time.Time{})) // when it was read: nobody goes by that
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
	for _, flags := range []int{0, unix.RWF_DSYNC, unix.RWF_SYNC} {
		if _, err := unix.Pwritev2(f, [][]byte{[]byte("vector")}, 6, flags); err != nil {
			t.Fatal(err)
		}
	}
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
		"length 2 5000", "length 2 100", "length 2 300", "mode 2", "xattr 2 user.x", "xattr 2 user.x", "time 2",
		"mkdir 3 d", "link 2 l", "symlink 4 s", "rename 2 l m", "rename 2 m s",
		"sync of folder 0", "sync of folder 0 data", "sync of folder 3", "sync of folder 3 data",
		"length 1 0", "create 5 g", "write 5 at 0 len 6", "sync 5 data", "unlink 5 g",
		"write 2 at 6 len 6", "write 2 at 6 len 6", "sync 2 data", "write 2 at 6 len 6", "sync 2 data", "sync 2",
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
	if _, err := r.complete(store); err != nil {
		t.Fatal(err)
	}
}

// TestAdoptedAttributes: a program may keep something in the attributes of a
// folder, and what a cut left of a volume has to have them.
func TestAdoptedAttributes(t *testing.T) {
	store := t.TempDir()
	if err := unix.Mkdir(filepath.Join(store, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Setxattr(filepath.Join(store, "d"), "user.key", []byte("k\x00ey"), 0); err != nil {
		t.Skip("no attributes here: ", err)
	}
	rec, err := newRecorder(store)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := rec.adopt()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(ops); n != 2 || ops[1].kind != opXattr || ops[1].file != ops[0].file || ops[1].name != "user.key" || string(ops[1].data) != "k\x00ey" {
		t.Errorf("a folder with an attribute is adopted as %+v", ops)
	}
}

// TestSyncOfEverything: the kernel doesn't tell a FUSE file system about
// syncfs, so a program that is recorded has to be asked. It is no matter which
// of its threads calls.
func TestSyncOfEverything(t *testing.T) {
	needMounts(t)
	store, seen, other := t.TempDir(), t.TempDir(), t.TempDir()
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
	for _, watched := range []bool{false, true} {
		cmd := exec.Command("/proc/self/exe", serveArg)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = os.Stderr
		r := rec
		if !watched {
			r = nil
		}
		if err := begin(cmd, r, seen); err != nil {
			t.Fatal(err)
		}
		h := &helper{cmd: cmd, in: in, out: bufio.NewReader(out), errs: &tail{}}
		before := rec.mark()
		for _, rq := range []request{
			{Do: "write", Path: seen + "/f", Data: []byte("x")},
			{Do: "syncfs", Path: other},
			{Do: "syncfs", Path: seen},
			{Do: "syncfs", Path: seen + "/f"},
			{Do: "write", Path: seen + "/f", Data: []byte("y")},
		} {
			if _, err := h.must(rq); err != nil {
				t.Fatal(err)
			}
		}
		h.stop()
		var got []opKind
		for _, o := range rec.ops[before:] {
			got = append(got, o.kind)
		}
		want := []opKind{opWrite, opSyncAll, opSyncAll, opWrite}
		if !watched {
			want = []opKind{opCreate, opWrite, opWrite}
		}
		if !slices.Equal(got, want) {
			t.Errorf("watched %v: noted %v, want %v", watched, got, want)
		}
	}
	d := newDisk(nil, rec.ops)
	for range rec.ops[:len(rec.ops)-1] {
		d.step()
	}
	rec.guard = true
	if err := os.WriteFile(seen+"/f", []byte("z"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec.err == nil {
		t.Error("it isn't noticed when this process opens a file itself")
	}
	files, _, who := d.build(d.journal, oldest{}, 0, nobody)
	if len(files) != 1 || string(files[0].bytes(nil)) != "x" || !who.ext4 || !who.xfs {
		t.Errorf("after a sync of everything %d files may be there, want the one with its content (%v)", len(files), who)
	}
}
