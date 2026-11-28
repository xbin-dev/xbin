//go:build linux

package hometree

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// tree_linux.go — how every tool here reaches an entry: through a
// directory it opened, by ONE name, never following a link. A directory is
// opened with O_NOFOLLOW|O_DIRECTORY relative to its parent's descriptor;
// every other call is the *at form on (parent, name) with the no-follow
// flag where the call has one. So nothing a tree holds can send a tool
// anywhere but into that tree.

// The kinds of entry, as the digest names them.
const (
	kDir  = 'd'
	kReg  = 'f'
	kLink = 'l'
	kFifo = 'p'
	kSock = 's'
	kChr  = 'c'
	kBlk  = 'b'
)

// kindOf is an entry's kind from its mode (0: none of them).
func kindOf(mode uint32) byte {
	switch mode & unix.S_IFMT {
	case unix.S_IFDIR:
		return kDir
	case unix.S_IFREG:
		return kReg
	case unix.S_IFLNK:
		return kLink
	case unix.S_IFIFO:
		return kFifo
	case unix.S_IFSOCK:
		return kSock
	case unix.S_IFCHR:
		return kChr
	case unix.S_IFBLK:
		return kBlk
	}
	return 0
}

// validName is a single path component a directory can hold.
func validName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsRune(name, '/') && !strings.ContainsRune(name, 0)
}

// join is rel/name ("." is the root).
func join(rel, name string) string {
	if rel == "." {
		return name
	}
	return rel + "/" + name
}

// openRoot opens a tree's root directory, refusing a link.
func openRoot(path string) (int, unix.Stat_t, error) {
	var st unix.Stat_t
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, st, fmt.Errorf("open %s: %w", path, err)
	}
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, st, fmt.Errorf("stat %s: %w", path, err)
	}
	return fd, st, nil
}

// openDir opens the directory name in parent, refusing a link.
func openDir(parent int, name string) (int, error) {
	for {
		fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return fd, err
	}
}

// openPath opens the directory rel beneath root ONE COMPONENT AT A TIME —
// each never through a link (O_NOFOLLOW) and never onto another filesystem
// than root's — so that a path has no length limit: openat2 resolves at
// most PATH_MAX at once, and a tree may be deeper than that (the confirm
// review's V1, V2: a tile's code made one to fail the probe and the copy's
// hard links). The fd is O_PATH; the caller closes it.
func openPath(root int, rel string) (int, error) {
	var rst unix.Stat_t
	if err := unix.Fstat(root, &rst); err != nil {
		return -1, err
	}
	cur, err := unix.Dup(root)
	if err != nil {
		return -1, err
	}
	unix.CloseOnExec(cur)
	for _, c := range strings.Split(rel, "/") {
		if c == "" || c == "." {
			continue
		}
		if !validName(c) {
			unix.Close(cur)
			return -1, fmt.Errorf("%q is not a path in the tree", rel)
		}
		var next int
		for {
			next, err = unix.Openat(cur, c, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if !errors.Is(err, unix.EINTR) {
				break
			}
		}
		unix.Close(cur)
		if err != nil {
			return -1, err
		}
		var st unix.Stat_t
		if err := unix.Fstat(next, &st); err != nil || st.Dev != rst.Dev {
			unix.Close(next)
			if err == nil {
				err = unix.EXDEV
			}
			return -1, err
		}
		cur = next
	}
	return cur, nil
}

// lstatAt is fstatat(parent, name) without following a link.
func lstatAt(parent int, name string) (unix.Stat_t, error) {
	var st unix.Stat_t
	for {
		err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return st, err
	}
}

// names lists a directory's entries (but . and ..), sorted by their bytes:
// the walk's order.
func names(dir int) ([]string, error) {
	d, err := unix.Dup(dir)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(d), "dir")
	defer f.Close()
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	// read in batches, and never more than the limit: a directory the
	// person filled cannot make this run hold more than that
	var out []string
	for {
		batch, err := f.Readdirnames(4096)
		out = append(out, batch...)
		if len(out) > MaxDirEntries {
			return nil, errTooManyEntries
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out) // (Go compares strings by their bytes)
	for _, n := range out {
		if !validName(n) {
			return nil, fmt.Errorf("a directory entry named %q", n)
		}
	}
	return out, nil
}

// The limits a walk keeps to, whatever the tree holds (D256 review F7):
// each is a refusal that names it, never a run that eats the machine.
var (
	// MaxDirEntries is the most entries one directory may hold.
	MaxDirEntries = 1 << 20
	// MaxDepth is how deep directories may nest beneath the root (each
	// level holds a descriptor or two while its subtree is walked).
	MaxDepth = 512
	// MaxLinkGroups is how many inodes with more than one name a tree may
	// hold (a walk remembers the first name of each).
	MaxLinkGroups = 1 << 20
)

// errTooManyEntries: a directory holds more than MaxDirEntries names.
var errTooManyEntries = errors.New("too many entries")

// limitWhy says a limit in a sentence.
func limitWhy(which string) string {
	switch which {
	case "entries":
		return fmt.Sprintf("a directory with more than %d entries — more than the copy keeps track of (MaxDirEntries)", MaxDirEntries)
	case "depth":
		return fmt.Sprintf("directories nested more than %d deep — deeper than the copy goes (MaxDepth)", MaxDepth)
	}
	return fmt.Sprintf("more than %d files with more than one name (hard links) — more than the copy keeps track of (MaxLinkGroups)", MaxLinkGroups)
}

// depthOf is how deep rel lies beneath the root ("." is 0).
func depthOf(rel string) int {
	if rel == "." {
		return 0
	}
	return strings.Count(rel, "/") + 1
}

// overflowIDs are the ids the kernel shows for an owner the user
// namespace does not map (/proc/sys/kernel/overflowuid, overflowgid;
// 65534 by default). Where the sandboxes map a RANGE, 65534 is inside it:
// an unmapped owner and a real "nobody" look the same, and both are
// refused (Check).
func overflowIDs() (uid, gid uint32) {
	read := func(name string) uint32 {
		b, err := os.ReadFile("/proc/sys/kernel/" + name)
		if err != nil {
			return 65534
		}
		v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
		if err != nil {
			return 65534
		}
		return uint32(v)
	}
	return read("overflowuid"), read("overflowgid")
}

// fdPath names an open descriptor as a path (the directory itself).
func fdPath(fd int) string { return "/proc/self/fd/" + strconv.Itoa(fd) }

// entryPath names name in the directory parent as a path whose last
// component is name itself — for the calls that have no *at form (the
// l*xattr family). Everything before name is the descriptor: no lookup
// of the tree's but that one name, and the l* calls do not follow it.
func entryPath(parent int, name string) string { return fdPath(parent) + "/" + name }

// xattr is one extended attribute.
type xattr struct {
	name  string
	value []byte
}

// listXattrs is every extended attribute of an entry, sorted by name: of
// the open directory fd when name is "", else of name in fd (not
// followed).
func listXattrs(fd int, name string) ([]xattr, error) {
	list := func(buf []byte) (int, error) {
		if name == "" {
			return unix.Flistxattr(fd, buf)
		}
		return unix.Llistxattr(entryPath(fd, name), buf)
	}
	get := func(attr string, buf []byte) (int, error) {
		if name == "" {
			return unix.Fgetxattr(fd, attr, buf)
		}
		return unix.Lgetxattr(entryPath(fd, name), attr, buf)
	}
	var raw []byte
	for try := 0; ; try++ {
		n, err := list(nil)
		if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) {
			return nil, nil // (a filesystem without them has none)
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, nil
		}
		raw = make([]byte, n)
		n, err = list(raw)
		if errors.Is(err, unix.ERANGE) && try < 8 {
			continue // (one was added meanwhile)
		}
		if err != nil {
			return nil, err
		}
		raw = raw[:n]
		break
	}
	var out []xattr
	for _, a := range bytes.Split(raw, []byte{0}) {
		if len(a) == 0 {
			continue
		}
		attr := string(a)
		var val []byte
		for try := 0; ; try++ {
			n, err := get(attr, nil)
			if errors.Is(err, unix.ENODATA) {
				val = nil // removed meanwhile
				break
			}
			if err != nil {
				return nil, fmt.Errorf("xattr %s: %w", attr, err)
			}
			val = make([]byte, n)
			n, err = get(attr, val)
			if errors.Is(err, unix.ERANGE) && try < 8 {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("xattr %s: %w", attr, err)
			}
			val = val[:n]
			break
		}
		out = append(out, xattr{name: attr, value: val})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// personal keeps the attributes that are the person's (drops HostOwned).
func personal(xs []xattr) []xattr {
	out := xs[:0:0]
	for _, x := range xs {
		if !HostOwned(x.name) {
			out = append(out, x)
		}
	}
	return out
}

// idMap is a user namespace's uid or gid map (/proc/self/uid_map).
type idMap [][3]uint64

// readIDMap reads this process's map of path ("uid_map", "gid_map"). No
// map at all (outside any user namespace on an old kernel): every id
// is mapped.
func readIDMap(name string) idMap {
	b, err := os.ReadFile("/proc/self/" + name)
	if err != nil {
		return nil
	}
	var m idMap
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		var r [3]uint64
		ok := true
		for i := range f {
			v, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				ok = false
			}
			r[i] = v
		}
		if ok {
			m = append(m, r)
		}
	}
	return m
}

// mapped reports whether id is one the namespace maps (an unmapped owner
// shows as the overflow id, 65534, and cannot be given to a copy).
func (m idMap) mapped(id uint32) bool {
	if m == nil {
		return true
	}
	for _, r := range m {
		if uint64(id) >= r[0] && uint64(id) < r[0]+r[2] {
			return true
		}
	}
	return false
}

// openRead opens a regular file for reading without following a link and
// without moving its atime where the kernel lets it (O_NOATIME needs the
// file's owner or CAP_FOWNER; the source is bound read-only anyway, which
// moves no atime).
func openRead(parent int, name string) (int, error) {
	for {
		fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NOATIME|unix.O_NONBLOCK, 0)
		if errors.Is(err, unix.EPERM) {
			fd, err = unix.Openat(parent, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return fd, err
	}
}

// sameInode reports whether two stats are of one inode.
func sameInode(a, b *unix.Stat_t) bool { return a.Dev == b.Dev && a.Ino == b.Ino }

// devKey is an inode's identity within one walk.
type devKey struct{ dev, ino uint64 }

func keyOf(st *unix.Stat_t) devKey { return devKey{uint64(st.Dev), st.Ino} }

// raiseFileLimit lifts this process's soft limit on open files to its hard
// one: a walk MaxDepth deep holds that many directories open.
func raiseFileLimit() {
	var r unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_NOFILE, &r) == nil && r.Cur < r.Max {
		r.Cur = r.Max
		_ = unix.Setrlimit(unix.RLIMIT_NOFILE, &r)
	}
}
