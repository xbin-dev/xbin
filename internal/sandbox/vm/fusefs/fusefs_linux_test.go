//go:build linux

package fusefs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

func newFS(t *testing.T, root string, ro bool, nested map[string]bool) *FS {
	t.Helper()
	fs, err := New(root, ro, nested)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fs.Close)
	return fs
}

func look(t *testing.T, fs *FS, parent uint64, name string) (fuse.EntryOut, fuse.Status) {
	t.Helper()
	var out fuse.EntryOut
	st := fs.Lookup(nil, &fuse.InHeader{NodeId: parent}, name, &out)
	return out, st
}

func TestLookupStaysBeneath(t *testing.T) {
	ws, secret := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(secret, "key"), []byte("s3cret"), 0o600)
	os.Symlink(secret, filepath.Join(ws, "escape"))
	fs := newFS(t, ws, false, nil)

	l, st := look(t, fs, fuse.FUSE_ROOT_ID, "escape")
	if !st.Ok() || l.NodeId == 0 || l.Mode&unix.S_IFMT != unix.S_IFLNK {
		t.Fatalf("the symlink should be a symlink node: %v %o", st, l.Mode)
	}
	if out, st := look(t, fs, l.NodeId, "key"); st.Ok() && out.NodeId != 0 {
		t.Fatalf("walked through a symlink out of the export")
	}
	for _, bad := range []string{"..", ".", "a/b", ""} {
		if out, st := look(t, fs, fuse.FUSE_ROOT_ID, bad); st.Ok() && out.NodeId != 0 {
			t.Errorf("looked up %q", bad)
		}
	}
	// readlink returns the target for the guest kernel to resolve itself
	target, st := fs.Readlink(nil, &fuse.InHeader{NodeId: l.NodeId})
	if !st.Ok() || string(target) != secret {
		t.Fatalf("readlink = %q %v", target, st)
	}
}

func TestNegativeLookupIsCached(t *testing.T) {
	fs := newFS(t, t.TempDir(), false, nil)
	out, st := look(t, fs, fuse.FUSE_ROOT_ID, "missing")
	if !st.Ok() || out.NodeId != 0 || out.EntryTimeout() == 0 {
		t.Fatalf("a missing name should be a cached negative entry: %v %+v", st, out)
	}
}

func TestReadOnlyAndNestedExports(t *testing.T) {
	ws := t.TempDir()
	t1 := filepath.Join(ws, "tiles", "t1")
	os.MkdirAll(t1, 0o755)
	os.MkdirAll(filepath.Join(ws, "tiles", "t2"), 0o755)
	os.WriteFile(filepath.Join(ws, "f"), []byte("x"), 0o644)
	fs := newFS(t, ws, true, map[string]bool{t1: false})

	caller := fuse.Caller{}
	if st := fs.Mkdir(nil, &fuse.MkdirIn{InHeader: fuse.InHeader{NodeId: fuse.FUSE_ROOT_ID, Caller: caller}, Mode: 0o755}, "new", &fuse.EntryOut{}); st != fuse.EROFS {
		t.Errorf("mkdir in a read-only export: %v, want EROFS", st)
	}
	f, _ := look(t, fs, fuse.FUSE_ROOT_ID, "f")
	if _, st := fs.Write(nil, &fuse.WriteIn{InHeader: fuse.InHeader{NodeId: f.NodeId}}, []byte("y")); st != fuse.EROFS {
		t.Errorf("write in a read-only export: %v, want EROFS", st)
	}
	tiles, _ := look(t, fs, fuse.FUSE_ROOT_ID, "tiles")
	n1, _ := look(t, fs, tiles.NodeId, "t1")
	n2, _ := look(t, fs, tiles.NodeId, "t2")
	var out fuse.EntryOut
	if st := fs.Mkdir(nil, &fuse.MkdirIn{InHeader: fuse.InHeader{NodeId: n1.NodeId}, Mode: 0o755}, "ok", &out); !st.Ok() {
		t.Errorf("mkdir in the writable nested export: %v", st)
	}
	if st := fs.Mkdir(nil, &fuse.MkdirIn{InHeader: fuse.InHeader{NodeId: n2.NodeId}, Mode: 0o755}, "no", &out); st != fuse.EROFS {
		t.Errorf("mkdir elsewhere under the read-only export: %v, want EROFS", st)
	}
}

func TestWriteReadAndNoDevices(t *testing.T) {
	dir := t.TempDir()
	fs := newFS(t, dir, false, nil)
	var e fuse.EntryOut
	if st := fs.Mknod(nil, &fuse.MknodIn{InHeader: fuse.InHeader{NodeId: fuse.FUSE_ROOT_ID}, Mode: unix.S_IFCHR | 0o600, Rdev: 1}, "dev", &e); st != fuse.EPERM {
		t.Errorf("a device node: %v, want EPERM", st)
	}
	if st := fs.Mknod(nil, &fuse.MknodIn{InHeader: fuse.InHeader{NodeId: fuse.FUSE_ROOT_ID}, Mode: unix.S_IFREG | 0o644}, "f", &e); !st.Ok() {
		t.Fatal(st)
	}
	if n, st := fs.Write(nil, &fuse.WriteIn{InHeader: fuse.InHeader{NodeId: e.NodeId}}, []byte("hello")); !st.Ok() || n != 5 {
		t.Fatalf("write %d %v", n, st)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "f")); string(b) != "hello" {
		t.Fatalf("host sees %q", b)
	}
	buf := make([]byte, 16)
	res, st := fs.Read(nil, &fuse.ReadIn{InHeader: fuse.InHeader{NodeId: e.NodeId}, Size: 16}, buf)
	if !st.Ok() {
		t.Fatal(st)
	}
	got, _ := res.Bytes(buf)
	if string(got) != "hello" {
		t.Fatalf("read %q", got)
	}
	// directory listing, with attributes
	list := fuse.NewDirEntryList(make([]byte, 4096), 0)
	if st := fs.ReadDirPlus(nil, &fuse.ReadIn{InHeader: fuse.InHeader{NodeId: fuse.FUSE_ROOT_ID}, Size: 4096}, list); !st.Ok() {
		t.Fatal(st)
	}
}

// An export served from the descriptor the jail's init opened (NewFD) is
// that directory, whatever its path leads to afterwards: a directory on the
// path swapped for a link to somewhere else in the jail — its /proc, the
// workspace's masked trees — changes nothing the guest is served, at its
// first mount or at any later one. (New opens the path each time a guest
// asks: D257.)
func TestExportByDescriptorIgnoresItsPath(t *testing.T) {
	jail := t.TempDir()
	export, elsewhere := filepath.Join(jail, "ws", "apps", "t", "x", "data"), filepath.Join(jail, "proc")
	for dir, body := range map[string]string{export: "the session's own", elsewhere: "the jail's"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fd, err := unix.Open(export, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) // as the init's walk leaves it
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	// the tile's other session: mv x x.real; ln -s <jail>/proc/.. x — the
	// export's path now leads to the jail's own directory
	x := filepath.Join(jail, "ws", "apps", "t", "x")
	if err := os.Rename(x, x+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(jail, "via"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(jail, "via", "data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(jail, "via"), x); err != nil {
		t.Fatal(err)
	}
	read := func(fs *FS) string {
		t.Helper()
		l, st := look(t, fs, fuse.FUSE_ROOT_ID, "marker")
		if !st.Ok() || l.NodeId == 0 {
			return "none"
		}
		n := fs.node(l.NodeId)
		b, err := os.ReadFile(procPath(n.fd))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for i := 0; i < 2; i++ { // a guest's first mount, and one it asks for later
		fs, err := NewFD(fd, export, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := read(fs); got != "the session's own" {
			t.Errorf("mount %d of the export by its descriptor serves %q", i, got)
		}
		if fs.Root() != export {
			t.Errorf("the export is named %q", fs.Root())
		}
		fs.Close()
	}
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil {
		t.Errorf("closing a filesystem closed the shim's own descriptor: %v", err)
	}
	// by its path, the same export is now whatever the link leads to — or
	// nothing: what NewFD is for
	if fs, err := New(export, false, nil); err == nil {
		got := read(fs)
		fs.Close()
		if got == "the session's own" {
			t.Errorf("the fixture's swap changed nothing: the test proves nothing")
		}
	}
}
