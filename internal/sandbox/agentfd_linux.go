//go:build linux

package sandbox

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// The init's side of a tile sandbox's launch (plans/tile-sandbox-runtime.md
// §2.1, §5): fd hygiene for the agent's factory and the state lock, the
// hostname and Bind.Sub. Mount points that are never followed (NoFollow)
// are mountpoint_linux.go.

// initFDs runs first in the init's final stage — after a range-mode re-exec,
// which must keep every fd — and before it starts anything: the agent's
// factory, the relay's control socket and Spec.Exe become close-on-exec,
// so fuse-overlayfs never inherits them (the entry gets the factory back in
// handAgentFD; the init execs Exe through /proc/self/fd, which a static
// program needs no open fd for once running); the lock stays inheritable, since fuse-overlayfs holding it
// is the point. A number the spec names that isn't open fails the start.
// What the spec doesn't name is dropped first (dropForeign). Then the
// hostname.
func initFDs(s *Spec) error {
	dropForeign(s)
	// a hold's socket, the entry pipe's end (WatchEntry: its close at the
	// entry's exec is what it says) and the detached mounts to attach
	// (Bind.Mount) are the init's alone: nothing it starts inherits them,
	// nor does the entry
	mine := []int{s.HoldFD, s.EntryFD}
	if s.Hold != nil && s.Hold.Volume != nil {
		// the volume's key: gocryptfs gets it by name (holdGocryptfs),
		// nothing else the init starts does
		mine = append(mine, s.Hold.Volume.KeyFD)
	}
	for _, b := range s.Binds {
		mine = append(mine, b.MountFD)
	}
	for _, fd := range append([]int{s.CtrlFD, s.AgentFD, s.LockFD, s.ExeFD}, mine...) {
		if fd <= 0 {
			continue
		}
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil {
			return must(err, "inherited fd "+strconv.Itoa(fd))
		}
	}
	for _, fd := range append([]int{s.CtrlFD, s.AgentFD, s.ExeFD}, mine...) {
		if fd > 0 {
			unix.CloseOnExec(fd)
		}
	}
	if s.Hostname != "" {
		if err := unix.Sethostname([]byte(s.Hostname)); err != nil {
			return must(err, "sethostname "+strconv.Quote(s.Hostname))
		}
	}
	return nil
}

// dropForeign closes what this process was started with and the spec doesn't
// name. xbind's descriptors are close-on-exec, but for one that a library
// opens otherwise or that a flag was forgotten on, and such a one is somebody
// else's: it would go through here into the code this sandbox is for. (The
// TUN of every running sandbox did: a way into another tile's network.) Go's
// own descriptors in this process are close-on-exec, which tells them apart.
func dropForeign(s *Spec) {
	named := []int{s.CtrlFD, s.AgentFD, s.LockFD, s.ExeFD, s.HoldFD, s.EntryFD}
	if s.Hold != nil && s.Hold.Volume != nil {
		named = append(named, s.Hold.Volume.KeyFD)
	}
	for _, b := range s.Binds {
		named = append(named, b.MountFD)
	}
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil { // (no /proc to look in: whatever lies above them all goes no further)
		_ = unix.CloseRange(uint(max(2, slices.Max(named))+1), math.MaxInt32, unix.CLOSE_RANGE_CLOEXEC)
		return
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil || fd <= 2 || slices.Contains(named, fd) {
			continue
		}
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC != 0 {
			continue
		}
		dbg(s.Debug, "fd %d is not this sandbox's: closed", fd)
		unix.Close(fd)
	}
}

// entryArgv is the argv the init execs the entry with. A namespace-mode
// agent learns its factory's and lock's numbers here, never from the
// environment (a VM's shim reads them from its HostSpec), the pid of the
// fuse-overlayfs it watches (fusePID > 0: FuseWatch), and its sessions'
// cgroup's number (SessionLeaf, when the split was made).
func entryArgv(s *Spec, fusePID int) []string {
	argv := s.Argv
	if len(argv) == 0 {
		argv = []string{s.Entry}
	}
	if s.AgentFD > 0 && s.VM == nil {
		argv = append(slices.Clip(argv), "--fd", strconv.Itoa(s.AgentFD))
		if s.LockFD > 0 {
			argv = append(argv, "--lock", strconv.Itoa(s.LockFD))
		}
		if fusePID > 0 {
			argv = append(argv, "--fuse-pid", strconv.Itoa(fusePID))
		}
		if s.sessionsFD > 0 {
			argv = append(argv, "--sessions-cgroup", strconv.Itoa(s.sessionsFD))
		}
	}
	return argv
}

// handAgentFD clears the factory's close-on-exec — and the sessions'
// cgroup's — immediately before the init execs the entry: the entry alone
// inherits them.
func handAgentFD(s *Spec) error {
	if s.AgentFD <= 0 {
		return nil
	}
	_, err := unix.FcntlInt(uintptr(s.AgentFD), unix.F_SETFD, 0)
	if err == nil && s.sessionsFD > 0 {
		_, err = unix.FcntlInt(uintptr(s.sessionsFD), unix.F_SETFD, 0)
	}
	return must(err, "hand the agent its factory")
}

// bindSource opens what a bind is mounted from — once — and answers the path
// the mount is made from, whether it is a directory, and what releases it.
// The path is the opened file's /proc/self/fd entry, never the bind's own
// path resolved a second time: mount(2) follows a link in every component of
// a path it is given, so a look at the path and then a mount of it were two
// resolutions, and whoever writes a directory on it could put a link there in
// between (D257). What is looked at here is what is mounted.
//
// With Sub, Src is a root opened as it is named and Sub is walked beneath it
// one component at a time without following a symlink (openSub). Without
// Sub, Src is opened as it is named (openPlain): see Bind for what each form
// promises.
func bindSource(b Bind) (src string, isDir bool, release func(), err error) {
	fd, st, err := openSource(b)
	if err != nil {
		return "", false, nil, err
	}
	return fdPath(fd), st.Mode&unix.S_IFMT == unix.S_IFDIR, func() { unix.Close(fd) }, nil
}

// leftOut reports whether a bind whose source could not be opened (err) is
// one the start goes on without (Bind.Optional: read-only, with a Sub), and
// says so on stderr — the first lines of a session — naming where it would
// have been and why.
func leftOut(b Bind, err error) bool {
	if !b.Optional || !b.RO || b.Sub == "" || b.Mask {
		return false
	}
	fmt.Fprintf(os.Stderr, "xbin: %s is not shown here: %v\r\n", b.Dst, err)
	return true
}

// openSource is the file b binds, opened O_PATH, with its stat.
func openSource(b Bind) (int, *unix.Stat_t, error) {
	fd, err := -1, error(nil)
	if b.Sub != "" {
		fd, err = openSub(b.Src, b.Sub, b.Follow)
	} else {
		fd, err = openPlain(b.Src, b.Follow)
	}
	if err != nil {
		return -1, nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, nil, must(err, "bind src "+path.Join(b.Src, b.Sub))
	}
	if b.Dev != 0 && uint64(st.Dev) != b.Dev { // (Bind.Dev)
		unix.Close(fd)
		return -1, nil, fmt.Errorf("bind src %s: the volume that was mounted there is gone", path.Join(b.Src, b.Sub))
	}
	return fd, &st, nil
}

// openPlain opens the source of a bind without Sub: a path whose every
// component is xbind's or the host's own (Bind). The links on the way to its
// last component are theirs and are followed, as mount(2) followed them —
// the workspace under /home → /mnt/home, homes/ → another disk. The last
// component is opened without following it, and that is the file bound: so
// a directory is bound only when the name itself is one. A last component
// that is a link is the host's too (a driver library's SONAME link, an
// installed tool's alternative): it is bound when it leads to a file, as it
// always was, and refused when it leads to a directory, which never
// mounted (the mount point was made a file). Nothing here is safe for a path
// a sandbox writes a component of: that takes a root and Sub.
func openPlain(src string, follow bool) (int, error) {
	if follow { // the last link is xbind's or the operator's own (Bind.Follow)
		fd, err := unix.Open(src, unix.O_PATH|unix.O_CLOEXEC, 0)
		return fd, must(err, "bind src "+src)
	}
	fd, err := unix.Open(src, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, must(err, "bind src "+src)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, must(err, "bind src "+src)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFLNK {
		return fd, nil
	}
	unix.Close(fd)
	if fd, err = unix.Open(src, unix.O_PATH|unix.O_CLOEXEC, 0); err != nil {
		return -1, must(err, "bind src "+src)
	}
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, must(err, "bind src "+src)
	}
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		unix.Close(fd)
		return -1, fmt.Errorf("bind src %s: a symlink to a directory is not bound (name the directory itself)", src)
	}
	return fd, nil
}

// SubMode is the type and permission bits of what b's source names, opened
// as the init opens it to bind it (openSource: no symlink followed anywhere
// in Sub; without Sub, a last component that is a link only to a file) — so
// a VM exports a file bind as a file and a directory bind as a directory,
// and refuses what the init would.
func SubMode(b Bind) (os.FileMode, error) {
	if b.Mount != nil {
		// a detached mount is a directory the init attaches (attachMount);
		// Src is not looked at — for an encrypted home there is no host
		// directory to look at (D254)
		return os.ModeDir | 0o755, nil
	}
	fd, st, err := openSource(b)
	if err != nil {
		return 0, err
	}
	unix.Close(fd)
	mode := os.FileMode(st.Mode & 0o777)
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		mode |= os.ModeDir
	case unix.S_IFSOCK:
		mode |= os.ModeSocket
	case unix.S_IFCHR:
		mode |= os.ModeDevice | os.ModeCharDevice
	case unix.S_IFBLK:
		mode |= os.ModeDevice
	case unix.S_IFIFO:
		mode |= os.ModeNamedPipe
	}
	return mode, nil
}

// openSub opens sub beneath src without following a symlink anywhere in sub
// — but in its last component when followLast says that entry is xbind's or
// the operator's own (Bind.Follow): it is then opened as it is named.
func openSub(src, sub string, followLast bool) (int, error) {
	if path.IsAbs(sub) || path.Clean(sub) != sub || slices.Contains(strings.Split(sub, "/"), "..") {
		return -1, fmt.Errorf("bind %s sub %q: not a clean relative path inside it", src, sub)
	}
	dir, err := unix.Open(src, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, must(err, "bind src "+src)
	}
	at := src
	comps := strings.Split(sub, "/")
	for i, c := range comps {
		at = path.Join(at, c)
		var next int
		var err error
		if followLast && i == len(comps)-1 {
			next, err = unix.Openat(dir, c, unix.O_PATH|unix.O_CLOEXEC, 0)
		} else {
			next, err = openNoFollow(dir, c, unix.O_PATH)
		}
		unix.Close(dir)
		switch {
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
			return -1, fmt.Errorf("bind sub %s: a symlink is in the way", at)
		case err != nil:
			return -1, must(err, "bind sub "+at)
		}
		dir = next
	}
	return dir, nil
}
