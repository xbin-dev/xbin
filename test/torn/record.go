package main

// The recording file system: it lies under the ciphertext folder, passes every
// call through to a plain folder and writes down, in the order they took
// effect, all calls that change something and all syncs. Nothing is cached:
// files are opened for direct requests, so each pwrite of the program arrives
// here by itself, with its own offset and length, before the program goes on.
//
// The kernel doesn't tell a FUSE file system about syncfs(2) and sync(2);
// watch.go sees those. Nor about sync_file_range(2), which promises nothing.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

// opKind is what a recorded call did.
type opKind uint8

const (
	opWrite   opKind = iota // data at off
	opSetSize               // the length became size, by truncation or by fallocate
	opAlloc                 // fallocate that changed neither content nor length
	opCreate                // a regular file called name in dir
	opMkdir                 //
	opSymlink               // to target
	opLink                  // one more name for file
	opUnlink                //
	opRmdir                 //
	opRename                // name in dir is now name2 in dir2
	opAttr                  // mode
	opXattr                 // the extended attribute name is now data (nil: gone)
	opTime                  // its time became the present one, by a call for that
	opSync                  // fsync or fdatasync (data is true) of a file
	opSyncDir               // fsync of a folder
	opSyncAll               // syncfs or sync: everything
)

func (k opKind) String() string {
	return [...]string{"write", "length", "allocate", "create", "mkdir", "symlink", "link", "unlink", "rmdir", "rename", "mode", "xattr", "time", "sync", "sync of folder", "sync of everything"}[k]
}

// op is one recorded call. Files and folders have numbers of our own, given
// at their creation and never used twice; 0 is the ciphertext folder itself.
type op struct {
	kind      opKind
	file      int
	dir, dir2 int
	name      string
	name2     string
	target    string
	off, size int64
	data      []byte
	mode      uint32
	exchange  bool // opRename: the two names changed places
	datasync  bool // opSync: fdatasync
}

// names reports whether the call changed the folders: which names there are.
func (o *op) names() bool {
	switch o.kind {
	case opCreate, opMkdir, opSymlink, opLink, opUnlink, opRmdir, opRename:
		return true
	}
	return false
}

// recorder holds the calls recorded so far.
type recorder struct {
	root string // the plain folder

	mapped bool // files called *-shm can be mapped, which takes the kernel's cache
	guard  bool // it is a mistake when this process opens a file (see serve)

	mu   sync.Mutex
	ops  []op
	ids  map[uint64]int // inode number of the plain folder's file system -> our number
	next int
	err  error // something was called that the model doesn't know
}

func newRecorder(root string) (*recorder, error) {
	r := &recorder{root: root, ids: map[uint64]int{}}
	var st syscall.Stat_t
	if err := syscall.Stat(root, &st); err != nil {
		return nil, err
	}
	r.ids[st.Ino] = 0
	r.next = 1
	return r, nil
}

// add records a call; the caller holds mu, and held it during the call.
func (r *recorder) add(o op) { r.ops = append(r.ops, o) }

// mark is how many calls were made so far.
func (r *recorder) mark() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.ops)
}

// notOurs notes it when a file is opened by a thread of this process.
func (r *recorder) notOurs(ctx context.Context, name string) {
	if c, ok := fuse.FromContext(ctx); r.guard && ok && unix.Tgkill(os.Getpid(), int(c.Pid), 0) == nil {
		r.fail("a mistake in this test: it opened %q on the recording file system itself", name)
	}
}

// fail notes a call that a recording can't hold.
func (r *recorder) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format, args...)
	}
}

// born gives a new file its number; the caller holds mu.
func (r *recorder) born(ino uint64) int {
	n := r.next
	r.next++
	r.ids[ino] = n
	return n
}

// adopt numbers what is in the plain folder before the recording starts, and
// answers it as the calls that would have made it.
func (r *recorder) adopt() ([]op, error) {
	var made []op
	err := filepath.WalkDir(r.root, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == r.root {
			return err
		}
		var st, up syscall.Stat_t
		if err := syscall.Lstat(p, &st); err != nil {
			return err
		}
		if err := syscall.Stat(filepath.Dir(p), &up); err != nil {
			return err
		}
		o := op{dir: r.ids[up.Ino], name: d.Name(), mode: st.Mode & 0o7777}
		switch st.Mode & syscall.S_IFMT {
		case syscall.S_IFDIR:
			o.kind = opMkdir
		case syscall.S_IFREG:
			o.kind = opCreate
		default:
			return fmt.Errorf("%s: neither a file nor a folder", p)
		}
		o.file = r.born(st.Ino)
		made = append(made, o)
		xattrs, err := xattrsOf(p)
		if err != nil {
			return err
		}
		for _, k := range slices.Sorted(maps.Keys(xattrs)) {
			made = append(made, op{kind: opXattr, file: o.file, name: k, data: []byte(xattrs[k])})
		}
		if o.kind == opCreate && st.Size > 0 {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			made = append(made, op{kind: opWrite, file: o.file, data: b})
		}
		return nil
	})
	return made, err
}

// xattrsOf is the attributes of a file or folder that a program may set.
func xattrsOf(path string) (map[string]string, error) {
	names := make([]byte, 64<<10)
	n, err := unix.Llistxattr(path, names)
	if errors.Is(err, unix.EOPNOTSUPP) {
		return nil, nil
	}
	if err != nil {
		return nil, &os.PathError{Op: "list the attributes of", Path: path, Err: err}
	}
	xs := map[string]string{}
	for _, k := range strings.Split(string(names[:n]), "\x00") {
		if !strings.HasPrefix(k, "user.") {
			continue
		}
		v := make([]byte, 64<<10)
		n, err := unix.Lgetxattr(path, k, v)
		if err != nil {
			return nil, &os.PathError{Op: "read the attribute " + k + " of", Path: path, Err: err}
		}
		xs[k] = string(v[:n])
	}
	return xs, nil
}

// serve mounts the recording file system at dir; stop takes it away again.
//
// Nothing in this process may ever have a file open on it. A child that is
// being started has a copy of all that is open, and closes it on its way to
// become another program; a file of ours closes only when we answer. The
// thread that starts a child waits for that and can't be stopped, so as soon
// as Go wants all threads to stop, to collect garbage, nobody answers any
// more, for ever. (Calls that open nothing, such as stat or unlink, are fine.)
//
// The mount is made here and not by go-fuse, which opens a file on it, and
// leaves the connection open to all programs that are started: a gocryptfs
// that holds that of the file system below it doesn't end when we die.
func (r *recorder) serve(dir string) (stop func() error, err error) {
	var st syscall.Stat_t
	if err := syscall.Stat(r.root, &st); err != nil {
		return nil, err
	}
	data := &fs.LoopbackRoot{Path: r.root, Dev: uint64(st.Dev)}
	data.NewNode = func(rd *fs.LoopbackRoot, _ *fs.Inode, _ string, _ *syscall.Stat_t) fs.InodeEmbedder {
		return &recNode{LoopbackNode: fs.LoopbackNode{RootData: rd}, r: r}
	}
	root := &recNode{LoopbackNode: fs.LoopbackNode{RootData: data}, r: r}
	data.RootNode = root
	const most = 1 << 20 // bytes in one request
	fd, err := unix.Open("/dev/fuse", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	how := fmt.Sprintf("fd=%d,rootmode=40000,user_id=%d,group_id=%d,max_read=%d", fd, os.Getuid(), os.Getgid(), most)
	if err := unix.Mount("torn-recording", dir, "fuse.torn", unix.MS_NOSUID|unix.MS_NODEV, how); err != nil {
		unix.Close(fd)
		return nil, err
	}
	opts := &fs.Options{ // nothing is remembered between calls
		RootStableAttr: &fs.StableAttr{Ino: st.Ino, Gen: 1},
		MountOptions:   fuse.MountOptions{MaxWrite: most, Logger: log.New(butPoll{}, "", 0)},
	}
	// go-fuse takes a mount that is there when it is told its descriptor
	srv, err := fuse.NewServer(eachSync{fs.NewNodeFS(root, opts)}, fmt.Sprintf("/dev/fd/%d", fd), &opts.MountOptions)
	if err == nil {
		go srv.Serve()
		err = srv.WaitMount()
	}
	if err != nil {
		unix.Unmount(dir, unix.MNT_DETACH)
		return nil, err
	}
	return func() error {
		if err := unix.Unmount(dir, 0); err != nil {
			unix.Unmount(dir, unix.MNT_DETACH)
			return err
		}
		srv.Wait()
		return nil
	}, nil
}

// butPoll writes what go-fuse has to say to the standard error, but for the
// line that it doesn't poll files, which it writes for every mount.
type butPoll struct{}

func (butPoll) Write(b []byte) (int, error) {
	if strings.Contains(string(b), "opcode POLL") {
		return len(b), nil
	}
	return os.Stderr.Write(b)
}

// eachSync is the file system as go-fuse makes it, with one thing that it
// keeps from us: a write is to be synced before it returns when the file was
// opened with O_DSYNC or O_SYNC, or when the call itself says so (RWF_DSYNC).
type eachSync struct{ fuse.RawFileSystem }

func (f eachSync) Write(cancel <-chan struct{}, in *fuse.WriteIn, data []byte) (uint32, fuse.Status) {
	n, st := f.RawFileSystem.Write(cancel, in, data)
	if st == fuse.OK && in.Flags&syscall.O_DSYNC != 0 {
		st = f.Fsync(cancel, &fuse.FsyncIn{InHeader: in.InHeader, Fh: in.Fh, FsyncFlags: 1})
	}
	return n, st
}

type recNode struct {
	fs.LoopbackNode
	r *recorder
}

func (n *recNode) path() string { return filepath.Join(n.RootData.Path, n.Path(n.Root())) }

// id is the number of the node; the caller holds mu.
func (n *recNode) id() int {
	id, ok := n.r.ids[n.StableAttr().Ino]
	if !ok {
		n.r.fail("a call for a file that was never made (inode %d)", n.StableAttr().Ino)
	}
	return id
}

// made finishes the creation of name in n: its number, the record, the node.
func (n *recNode) made(ctx context.Context, name string, o op, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	var st syscall.Stat_t
	if err := syscall.Lstat(filepath.Join(n.path(), name), &st); err != nil {
		return nil, fs.ToErrno(err)
	}
	if o.kind == opLink {
		o.file = n.r.ids[st.Ino]
	} else {
		o.file = n.r.born(st.Ino)
	}
	o.dir, o.name = n.id(), name
	n.r.add(o)
	out.Attr.FromStat(&st)
	child := &recNode{LoopbackNode: fs.LoopbackNode{RootData: n.RootData}, r: n.r}
	return n.NewInode(ctx, child, fs.StableAttr{Mode: st.Mode, Gen: 1, Ino: st.Ino}), 0
}

func (n *recNode) Mknod(ctx context.Context, name string, mode, rdev uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	if mode&syscall.S_IFMT != syscall.S_IFREG && mode&syscall.S_IFMT != 0 {
		n.r.fail("mknod of a special file (mode %o)", mode)
		return nil, syscall.EPERM
	}
	if err := syscall.Mknod(filepath.Join(n.path(), name), mode, int(rdev)); err != nil {
		return nil, fs.ToErrno(err)
	}
	return n.made(ctx, name, op{kind: opCreate, mode: mode & 0o7777}, out)
}

func (n *recNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	if err := syscall.Mkdir(filepath.Join(n.path(), name), mode); err != nil {
		return nil, fs.ToErrno(err)
	}
	return n.made(ctx, name, op{kind: opMkdir, mode: mode & 0o7777}, out)
}

func (n *recNode) Symlink(ctx context.Context, target, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	if err := syscall.Symlink(target, filepath.Join(n.path(), name)); err != nil {
		return nil, fs.ToErrno(err)
	}
	return n.made(ctx, name, op{kind: opSymlink, target: target}, out)
}

func (n *recNode) Link(ctx context.Context, target fs.InodeEmbedder, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	old := filepath.Join(n.RootData.Path, target.EmbeddedInode().Path(n.Root()))
	if err := syscall.Link(old, filepath.Join(n.path(), name)); err != nil {
		return nil, fs.ToErrno(err)
	}
	return n.made(ctx, name, op{kind: opLink}, out)
}

// lookup is the number of the file called name in n; the caller holds mu.
func (n *recNode) lookup(name string) (int, syscall.Errno) {
	var st syscall.Stat_t
	if err := syscall.Lstat(filepath.Join(n.path(), name), &st); err != nil {
		return 0, fs.ToErrno(err)
	}
	return n.r.ids[st.Ino], 0
}

func (n *recNode) remove(name string, kind opKind, how func(string) error) syscall.Errno {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	id, errno := n.lookup(name)
	if errno != 0 {
		return errno
	}
	if err := how(filepath.Join(n.path(), name)); err != nil {
		return fs.ToErrno(err)
	}
	n.r.add(op{kind: kind, file: id, dir: n.id(), name: name})
	return 0
}

func (n *recNode) Unlink(ctx context.Context, name string) syscall.Errno {
	return n.remove(name, opUnlink, syscall.Unlink)
}

func (n *recNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	return n.remove(name, opRmdir, syscall.Rmdir)
}

func (n *recNode) Rename(ctx context.Context, name string, newParent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	to, ok := newParent.(*recNode)
	if !ok {
		return syscall.EXDEV
	}
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	if flags&^(unix.RENAME_NOREPLACE|unix.RENAME_EXCHANGE) != 0 {
		n.r.fail("rename with flags %#x", flags)
		return syscall.EINVAL
	}
	id, errno := n.lookup(name)
	if errno != 0 {
		return errno
	}
	err := unix.Renameat2(unix.AT_FDCWD, filepath.Join(n.path(), name), unix.AT_FDCWD, filepath.Join(to.path(), newName), uint(flags))
	if err != nil {
		return fs.ToErrno(err)
	}
	n.r.add(op{kind: opRename, file: id, dir: n.id(), name: name, dir2: to.id(), name2: newName, exchange: flags&unix.RENAME_EXCHANGE != 0})
	return 0
}

func (n *recNode) Create(ctx context.Context, name string, flags, mode uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	n.r.notOurs(ctx, name)
	p := filepath.Join(n.path(), name)
	// the kernel looked the name up and found nothing, and only we change the folder
	fd, err := syscall.Open(p, int(flags)&^(syscall.O_APPEND|syscall.O_TRUNC)|syscall.O_CREAT|syscall.O_EXCL|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return nil, nil, 0, fs.ToErrno(err)
	}
	child, errno := n.made(ctx, name, op{kind: opCreate, mode: mode & 0o7777}, out)
	if errno != 0 {
		syscall.Close(fd)
		return nil, nil, 0, errno
	}
	return child, &recFile{r: n.r, fd: fd, id: n.r.ids[out.Attr.Ino]}, n.r.direct(name), 0
}

// direct is how a file is opened: each request by itself.
func (r *recorder) direct(name string) uint32 {
	if r.mapped && strings.HasSuffix(name, "-shm") {
		return 0
	}
	return fuse.FOPEN_DIRECT_IO
}

func (n *recNode) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	n.r.notOurs(ctx, n.Path(nil))
	fd, err := syscall.Open(n.path(), int(flags)&^(syscall.O_APPEND|syscall.O_TRUNC)|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, 0, fs.ToErrno(err)
	}
	f := &recFile{r: n.r, fd: fd, id: n.id()}
	if flags&syscall.O_TRUNC != 0 {
		if errno := f.setSize(0); errno != 0 {
			syscall.Close(fd)
			return nil, 0, errno
		}
	}
	return f, n.r.direct(n.Path(nil)), 0
}

// Setattr changes one thing after the other, as separate calls do.
func (n *recNode) Setattr(ctx context.Context, h fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	p := n.path()
	if f, ok := h.(*recFile); ok { // the name may be gone already
		p = fmt.Sprintf("/proc/self/fd/%d", f.fd)
	}
	if mode, ok := in.GetMode(); ok {
		if err := syscall.Chmod(p, mode); err != nil {
			return fs.ToErrno(err)
		}
		n.r.add(op{kind: opAttr, file: n.id(), mode: mode & 0o7777})
	}
	uid, gid := -1, -1
	if u, ok := in.GetUID(); ok {
		uid = int(u)
	}
	if g, ok := in.GetGID(); ok {
		gid = int(g)
	}
	if uid >= 0 || gid >= 0 { // there is one user here
		if err := syscall.Chown(p, uid, gid); err != nil {
			return fs.ToErrno(err)
		}
	}
	atime, aok := in.GetATime()
	mtime, mok := in.GetMTime()
	if aok || mok {
		ts := []unix.Timespec{{Nsec: unix.UTIME_OMIT}, {Nsec: unix.UTIME_OMIT}}
		if aok {
			ts[0], _ = unix.TimeToTimespec(atime)
		}
		if mok {
			ts[1], _ = unix.TimeToTimespec(mtime)
		}
		if err := unix.UtimesNanoAt(unix.AT_FDCWD, p, ts, 0); err != nil {
			return fs.ToErrno(err)
		}
	}
	if mok { // a program may go by it (stateFile.later)
		if d := time.Since(mtime); d.Abs() > time.Minute {
			n.r.fail("%s was given another time than the present one", p)
		}
		n.r.add(op{kind: opTime, file: n.id()})
	}
	if size, ok := in.GetSize(); ok {
		f, ok := h.(*recFile)
		if !ok {
			fd, err := syscall.Open(p, syscall.O_WRONLY|syscall.O_CLOEXEC, 0)
			if err != nil {
				return fs.ToErrno(err)
			}
			defer syscall.Close(fd)
			f = &recFile{r: n.r, fd: fd, id: n.id()}
		}
		if errno := f.setSize(int64(size)); errno != 0 {
			return errno
		}
	}
	var st syscall.Stat_t
	if err := syscall.Stat(p, &st); err != nil {
		return fs.ToErrno(err)
	}
	out.FromStat(&st)
	return 0
}

func (n *recNode) Setxattr(ctx context.Context, attr string, data []byte, flags uint32) syscall.Errno {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	if errno := n.LoopbackNode.Setxattr(ctx, attr, data, flags); errno != 0 {
		return errno
	}
	n.r.add(op{kind: opXattr, file: n.id(), name: attr, data: append([]byte{}, data...)})
	return 0
}

func (n *recNode) Removexattr(ctx context.Context, attr string) syscall.Errno {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	if errno := n.LoopbackNode.Removexattr(ctx, attr); errno != 0 {
		return errno
	}
	n.r.add(op{kind: opXattr, file: n.id(), name: attr})
	return 0
}

// Fsync is fsync, fdatasync and the fsync of a folder. What was recorded for
// the file before it is on the disk from here on.
func (n *recNode) Fsync(ctx context.Context, h fs.FileHandle, flags uint32) syscall.Errno {
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	kind := opSync
	if n.IsDir() {
		kind = opSyncDir
	}
	n.r.add(op{kind: kind, file: n.id(), datasync: flags&1 != 0})
	return 0
}

// OpendirHandle: an open folder reads as go-fuse does it, but a sync of it is
// ours to note. (go-fuse asks the handle first, and its own would sync the
// plain folder without a word to us.)
func (n *recNode) OpendirHandle(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	h, fuseFlags, errno := n.LoopbackNode.OpendirHandle(ctx, flags)
	if errno != 0 {
		return nil, 0, errno
	}
	return &recDir{h, n}, fuseFlags, 0
}

type recDir struct {
	stream fs.FileHandle
	n      *recNode
}

func (d *recDir) Readdirent(ctx context.Context) (*fuse.DirEntry, syscall.Errno) {
	return d.stream.(fs.FileReaddirenter).Readdirent(ctx)
}

func (d *recDir) Seekdir(ctx context.Context, off uint64) syscall.Errno {
	return d.stream.(fs.FileSeekdirer).Seekdir(ctx, off)
}

func (d *recDir) Releasedir(ctx context.Context, flags uint32) {
	d.stream.(fs.FileReleasedirer).Releasedir(ctx, flags)
}

func (d *recDir) Fsyncdir(ctx context.Context, flags uint32) syscall.Errno {
	return d.n.Fsync(ctx, nil, flags)
}

// CopyFileRange isn't there: the kernel copies by reads and writes, which we see.
func (n *recNode) CopyFileRange(ctx context.Context, fhIn fs.FileHandle, offIn uint64, out *fs.Inode, fhOut fs.FileHandle, offOut, length, flags uint64) (uint32, syscall.Errno) {
	return 0, syscall.ENOSYS
}

// recFile is an open file.
type recFile struct {
	r  *recorder
	fd int
	id int
}

func (f *recFile) Read(ctx context.Context, buf []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, err := syscall.Pread(f.fd, buf, off)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	return fuse.ReadResultData(buf[:n]), 0
}

func (f *recFile) Write(ctx context.Context, data []byte, off int64) (uint32, syscall.Errno) {
	f.r.mu.Lock()
	defer f.r.mu.Unlock()
	n, err := syscall.Pwrite(f.fd, data, off)
	if err != nil {
		return 0, fs.ToErrno(err)
	}
	f.r.add(op{kind: opWrite, file: f.id, off: off, data: append([]byte{}, data[:n]...)})
	return uint32(n), 0
}

// setSize truncates or extends; the caller holds mu.
func (f *recFile) setSize(size int64) syscall.Errno {
	if err := syscall.Ftruncate(f.fd, size); err != nil {
		return fs.ToErrno(err)
	}
	f.r.add(op{kind: opSetSize, file: f.id, size: size})
	return 0
}

func (f *recFile) Allocate(ctx context.Context, off, size uint64, mode uint32) syscall.Errno {
	f.r.mu.Lock()
	defer f.r.mu.Unlock()
	if mode&^unix.FALLOC_FL_KEEP_SIZE != 0 {
		f.r.fail("fallocate with mode %#x", mode)
		return syscall.EOPNOTSUPP
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(f.fd, &st); err != nil {
		return fs.ToErrno(err)
	}
	if err := syscall.Fallocate(f.fd, mode, int64(off), int64(size)); err != nil {
		return fs.ToErrno(err)
	}
	if end := int64(off + size); mode == 0 && end > st.Size {
		f.r.add(op{kind: opSetSize, file: f.id, size: end})
	} else {
		f.r.add(op{kind: opAlloc, file: f.id, off: int64(off), size: int64(size)})
	}
	return 0
}

func (f *recFile) Getattr(ctx context.Context, out *fuse.AttrOut) syscall.Errno {
	var st syscall.Stat_t
	if err := syscall.Fstat(f.fd, &st); err != nil {
		return fs.ToErrno(err)
	}
	out.FromStat(&st)
	return 0
}

func (f *recFile) Lseek(ctx context.Context, off uint64, whence uint32) (uint64, syscall.Errno) {
	n, err := unix.Seek(f.fd, int64(off), int(whence))
	return uint64(n), fs.ToErrno(err)
}

func (f *recFile) Flush(ctx context.Context) syscall.Errno { return 0 }

func (f *recFile) Release(ctx context.Context) syscall.Errno {
	return fs.ToErrno(syscall.Close(f.fd))
}

// Each of these must be ours: go-fuse would quietly use its own otherwise.
var _ interface {
	fs.NodeCreater
	fs.NodeOpener
	fs.NodeOpendirHandler
	fs.NodeMknoder
	fs.NodeMkdirer
	fs.NodeSymlinker
	fs.NodeLinker
	fs.NodeUnlinker
	fs.NodeRmdirer
	fs.NodeRenamer
	fs.NodeSetattrer
	fs.NodeSetxattrer
	fs.NodeRemovexattrer
	fs.NodeFsyncer
	fs.NodeCopyFileRanger
} = (*recNode)(nil)

var _ interface {
	fs.FileReader
	fs.FileWriter
	fs.FileAllocater
	fs.FileGetattrer
	fs.FileLseeker
	fs.FileFlusher
	fs.FileReleaser
} = (*recFile)(nil)

var _ interface {
	fs.FileReaddirenter
	fs.FileSeekdirer
	fs.FileReleasedirer
	fs.FileFsyncdirer
} = (*recDir)(nil)
