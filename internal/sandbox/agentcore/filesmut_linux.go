//go:build linux

package agentcore

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
	"github.com/xbin-dev/xbin/sdk/savefile"
)

// The file operations that change the tree: write, mkdir, remove, move.

// write puts the data (all of it, up to the terminator) in a temporary file
// beside the file, and that one in the file's place once it is on the disk. A
// connection that ends before the terminator commits nothing. A write with a
// precondition replaces only what it holds for: the two files change places in
// one step, and what somebody saved meanwhile goes back (sdk/savefile).
func (f *files) write(op *proto.FileOp, rel string, conn *proto.Conn) proto.FileResult {
	if op.Mode > 0o7777 {
		return refuse(proto.RefuseInvalid, "mode is permission bits")
	}
	if op.Mkdirs && rel != "." {
		if err := f.mkdirAll(path.Dir(rel), 0o755, op.Owner); err != nil {
			return fail(path.Dir(op.Path), err)
		}
	}
	dir, name, err := f.parentRW(rel)
	if err != nil {
		return fail(op.Path, err)
	}
	d := os.NewFile(uintptr(dir), path.Dir(path.Clean(op.Path)))
	defer d.Close()
	body := &bodyReader{r: proto.NewFrameReader(conn.Reader())}
	if op.Max > 0 {
		body.r = &capReader{r: body.r, left: op.Max}
	}
	o := savefile.Options{At: f.c.writeStep, Dress: func(n *os.File, was os.FileInfo) error {
		dressAs(int(n.Fd()), op, was)
		return nil
	}}
	if op.Create || op.IfMatch != "" {
		o.Check = func(_ savefile.Dir, _ string, now os.FileInfo) error { return precondition(op, now) }
	}
	st, err := savefile.WriteIn(openDir{d}, name, body, o)
	var refused *refusedError
	switch {
	case err == nil:
		return proto.FileResult{OK: true, Stat: toStat(path.Clean(op.Path), statOf(st), "")}
	case errors.As(err, &refused):
		return refused.result
	case body.err == errTooLarge:
		return refuse(proto.RefuseTooLarge, fmt.Sprintf("%s: over %d bytes", op.Path, op.Max))
	case body.err != nil:
		return proto.FileResult{Error: op.Path + ": the data: " + body.err.Error()} // (unexpected EOF: nothing committed)
	case errors.Is(err, unix.EISDIR):
		return refuse(proto.RefuseInvalid, op.Path+" is a directory")
	}
	var errno unix.Errno
	if errors.As(err, &errno) { // without the temporary file's name
		err = errno
	}
	return fail(op.Path, err)
}

// dressAs gives the new file open at fd its mode and its owner: those of the
// file it replaces (was) where op names no mode, and always that one's owner.
func dressAs(fd int, op *proto.FileOp, was os.FileInfo) {
	mode := op.Mode
	replacing := was != nil && was.Mode().IsRegular()
	var cur *unix.Stat_t
	if replacing {
		cur = statOf(was)
	}
	if mode == 0 {
		mode = 0o644
		if replacing {
			mode = cur.Mode & 0o7777 // a replaced file keeps its mode
		}
	}
	_ = unix.Fchmod(fd, mode) // (no umask)
	switch {
	case replacing:
		_ = unix.Fchown(fd, int(cur.Uid), int(cur.Gid)) // and its owner
	case op.Owner != nil:
		_ = unix.Fchown(fd, int(op.Owner[0]), int(op.Owner[1]))
	}
}

// bodyReader keeps what the data ended with, when that isn't its end.
type bodyReader struct {
	r   io.Reader
	err error
}

func (b *bodyReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}

// refusedError is a refusal on its way out of a write.
type refusedError struct{ result proto.FileResult }

func (e *refusedError) Error() string { return e.result.Error }

// precondition checks a write's IfMatch / Create against the current entry
// (nil: none).
func precondition(op *proto.FileOp, now os.FileInfo) error {
	var cur *unix.Stat_t
	if now != nil {
		cur = statOf(now)
	}
	want := strings.Trim(strings.TrimPrefix(op.IfMatch, "W/"), `"`) // as an ETag header quotes it
	if !(op.Create && now != nil || want != "" && (now == nil || etag(cur) != want)) {
		return nil
	}
	r := refuse(proto.RefusePrecondition, op.Path+" changed")
	if op.Create {
		r.Error = op.Path + " exists"
	}
	if now != nil {
		r.Stat = toStat(path.Clean(op.Path), cur, "")
	}
	return &refusedError{r}
}

// openDir is a directory of the sandbox, held open: a savefile.Dir whose
// names are looked up in it whatever is linked onto its path meanwhile, and
// never followed when they are links.
type openDir struct{ d *os.File }

func (o openDir) Name() string { return o.d.Name() }
func (o openDir) fd() int      { return int(o.d.Fd()) }

func (o openDir) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	fd, err := unix.Openat(o.fd(), name, flag|unix.O_NOFOLLOW|unix.O_NOCTTY|unix.O_CLOEXEC, uint32(perm.Perm()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func (o openDir) Lstat(name string) (os.FileInfo, error) {
	f, err := o.OpenFile(name, unix.O_PATH, 0) // (a link itself, and no device or FIFO is opened)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

func (o openDir) Rename(from, to string) error { return unix.Renameat(o.fd(), from, o.fd(), to) }
func (o openDir) Remove(name string) error     { return unix.Unlinkat(o.fd(), name, 0) }

// statOf is what an etag and a stat are made of, from fi.
func statOf(fi os.FileInfo) *unix.Stat_t {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return &unix.Stat_t{}
	}
	return &unix.Stat_t{Ino: st.Ino, Size: st.Size, Mode: st.Mode, Uid: st.Uid, Gid: st.Gid, Mtim: unix.Timespec{Sec: st.Mtim.Sec, Nsec: st.Mtim.Nsec}}
}

func (f *files) preconditionFailed(p string, dir int, name string) proto.FileResult {
	r := refuse(proto.RefusePrecondition, p+" exists")
	var cur unix.Stat_t
	if unix.Fstatat(dir, name, &cur, unix.AT_SYMLINK_NOFOLLOW) == nil {
		r.Stat = toStat(path.Clean(p), &cur, "")
	}
	return r
}

// parentRW is parent, opened for reading (fsync wants a real descriptor).
func (f *files) parentRW(rel string) (int, string, error) {
	if rel == "." {
		return -1, "", unix.EISDIR
	}
	fd, err := f.open(path.Dir(rel), unix.O_RDONLY|unix.O_DIRECTORY, 0)
	return fd, path.Base(rel), err
}

// renameNoReplace renames unless the destination exists (EEXIST).
func renameNoReplace(fromDir int, from string, toDir int, to string) error {
	err := unix.Renameat2(fromDir, from, toDir, to, unix.RENAME_NOREPLACE)
	if err != unix.EINVAL && err != unix.ENOSYS {
		return err
	}
	return renameUnlessThere(fromDir, from, toDir, to)
}

// renameUnlessThere is renameNoReplace where the filesystem can't say so in
// one step: a file gets its new name as a hard link, which refuses one that is
// taken; what has no hard link (a directory) is renamed after a look.
func renameUnlessThere(fromDir int, from string, toDir int, to string) error {
	switch err := unix.Linkat(fromDir, from, toDir, to, 0); err {
	case nil:
		return unix.Unlinkat(fromDir, from, 0)
	case unix.EEXIST, unix.ENOENT, unix.EXDEV:
		return err
	}
	var st unix.Stat_t
	if unix.Fstatat(toDir, to, &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
		return unix.EEXIST
	}
	return unix.Renameat(fromDir, from, toDir, to)
}

// capReader fails with errTooLarge past left bytes.
type capReader struct {
	r    io.Reader
	left int64
}

var errTooLarge = errors.New("too large")

func (c *capReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return n, errTooLarge
	}
	return n, err
}

func (f *files) mkdir(op *proto.FileOp, rel string) proto.FileResult {
	mode := op.Mode
	if mode == 0 {
		mode = 0o755
	}
	if mode > 0o7777 {
		return refuse(proto.RefuseInvalid, "mode is permission bits")
	}
	if op.Parents {
		if err := f.mkdirAll(rel, mode, op.Owner); err != nil {
			return fail(op.Path, err)
		}
		return proto.FileResult{OK: true}
	}
	dir, name, err := f.parent(rel)
	if err != nil {
		if rel == "." {
			return refuse(proto.RefuseInvalid, "/ exists")
		}
		return fail(op.Path, err)
	}
	defer unix.Close(dir)
	if err := f.mkdirAt(dir, name, mode, op.Owner); err != nil {
		return fail(op.Path, err)
	}
	return proto.FileResult{OK: true}
}

func (f *files) mkdirAt(dir int, name string, mode uint32, owner *[2]uint32) error {
	if err := unix.Mkdirat(dir, name, mode); err != nil {
		return err
	}
	_ = unix.Fchmodat(dir, name, mode, 0) // past the umask
	if owner != nil {
		_ = unix.Fchownat(dir, name, int(owner[0]), int(owner[1]), unix.AT_SYMLINK_NOFOLLOW)
	}
	return nil
}

// mkdirAll creates rel and its missing parents inside the root (each
// existing component may be a symlink, resolved inside it).
func (f *files) mkdirAll(rel string, mode uint32, owner *[2]uint32) error {
	if rel == "." {
		return nil
	}
	cur := "."
	for _, part := range strings.Split(rel, "/") {
		next := path.Join(cur, part)
		fd, err := f.open(next, unix.O_PATH|unix.O_DIRECTORY, 0)
		if err == nil {
			unix.Close(fd)
			cur = next
			continue
		}
		if err != unix.ENOENT {
			return err
		}
		dir, err := f.open(cur, unix.O_PATH|unix.O_DIRECTORY, 0)
		if err != nil {
			return err
		}
		err = f.mkdirAt(dir, part, mode, owner)
		unix.Close(dir)
		if err != nil && err != unix.EEXIST {
			return err
		}
		cur = next
	}
	return nil
}

func (f *files) remove(op *proto.FileOp, rel string) proto.FileResult {
	dir, name, err := f.parent(rel)
	if err != nil {
		if rel == "." {
			return refuse(proto.RefuseInvalid, "won't remove the sandbox's root")
		}
		return fail(op.Path, err)
	}
	defer unix.Close(dir)
	var st unix.Stat_t
	if err := unix.Fstatat(dir, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fail(op.Path, err)
	}
	switch {
	case st.Mode&unix.S_IFMT != unix.S_IFDIR:
		err = unix.Unlinkat(dir, name, 0)
	case op.Recursive:
		err = removeAll(dir, name, 0)
	default:
		if err = unix.Unlinkat(dir, name, unix.AT_REMOVEDIR); err == unix.ENOTEMPTY || err == unix.EEXIST {
			return refuse(proto.RefuseInvalid, op.Path+" is a directory that isn't empty (remove it recursively)")
		}
	}
	if err != nil {
		return fail(op.Path, err)
	}
	return proto.FileResult{OK: true}
}

// removeAll removes name under dir and everything beneath it, never
// following a symlink (a symlink is removed, not what it points at).
func removeAll(dir int, name string, depth int) error {
	err := unix.Unlinkat(dir, name, 0)
	if err == nil || err == unix.ENOENT {
		return nil
	}
	if err != unix.EISDIR && err != unix.EPERM {
		return err
	}
	if depth > 1024 {
		return errors.New("too deep")
	}
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	d := os.NewFile(uintptr(fd), name)
	defer d.Close()
	// passes until one finds nothing: removing entries moves readdir's offsets
	for removed := false; ; {
		names, err := d.Readdirnames(1024)
		if len(names) == 0 {
			if err != io.EOF {
				return err
			}
			if !removed {
				break
			}
			removed = false
			if _, err := d.Seek(0, io.SeekStart); err != nil {
				return err
			}
			continue
		}
		for _, n := range names {
			if err := removeAll(fd, n, depth+1); err != nil {
				return err
			}
		}
		removed = true
	}
	if err := unix.Unlinkat(dir, name, unix.AT_REMOVEDIR); err != nil && err != unix.ENOENT {
		return err
	}
	return nil
}

func (f *files) move(op *proto.FileOp, rel string) proto.FileResult {
	toRel, err := relPath(op.To)
	if err != nil {
		return refuse(proto.RefuseInvalid, "to: "+err.Error())
	}
	if rel == "." || toRel == "." {
		return refuse(proto.RefuseInvalid, "won't move the sandbox's root")
	}
	fromDir, from, err := f.parent(rel)
	if err != nil {
		return fail(op.Path, err)
	}
	defer unix.Close(fromDir)
	var st unix.Stat_t
	if err := unix.Fstatat(fromDir, from, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fail(op.Path, err)
	}
	toDir, to, err := f.parent(toRel)
	if err != nil {
		return fail(op.To, err)
	}
	defer unix.Close(toDir)
	f.c.wmu.Lock()
	if op.Overwrite {
		err = unix.Renameat(fromDir, from, toDir, to)
	} else {
		err = renameNoReplace(fromDir, from, toDir, to)
	}
	f.c.wmu.Unlock()
	switch {
	case err == unix.EEXIST && !op.Overwrite:
		return f.preconditionFailed(op.To, toDir, to)
	case err == unix.EXDEV:
		return refuse(proto.RefuseInvalid, "can't move across filesystems ("+op.Path+" → "+op.To+")")
	case err != nil:
		return fail(op.Path+" → "+op.To, err)
	}
	return proto.FileResult{OK: true}
}
