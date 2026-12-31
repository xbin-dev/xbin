//go:build linux

package resenc

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// daemon is one gocryptfs that serves a volume, held by a pidfd (where the
// kernel has them, 5.3+), so that its number names no other process while
// xbind looks at it, waits for it or ends it.
type daemon struct {
	pid    int
	fd     int    // the pidfd; -1 without one
	cipher string // as its command line names it
	dev    uint32 // its view's device, which is also the number of its connection to the kernel; 0: not known
	conn   uint64 // the inode of that connection's folder in fuseConnections; 0: not known
}

// serving reads process pid's command line: is it a gocryptfs that serves,
// and what. The daemon that a mount leaves running has "-fg", its ciphertext
// as the second-to-last argument, and its mount point as the last.
func serving(pid int) (cipher string, ok bool) {
	// (asked of every process at a boot: three calls, where os.ReadFile makes eight)
	fd, err := unix.Open("/proc/"+strconv.Itoa(pid)+"/cmdline", unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", false
	}
	var b [4 * unix.PathMax]byte // two paths and a few words
	size, _ := unix.Read(fd, b[:])
	_ = unix.Close(fd)
	if size <= 0 {
		return "", false
	}
	args := strings.Split(strings.TrimSuffix(string(b[:size]), "\x00"), "\x00")
	n := len(args)
	if n < 4 || !slices.Contains(args[1:n-2], "-fg") {
		return "", false
	}
	return filepath.Clean(args[n-2]), true
}

// daemonOf is process pid as the daemon of a ciphertext that ours names; nil
// if it is none.
//
// A command line is anybody's to write, and in single-uid mode a sandbox's
// processes are xbind's uid: a decoy in a terminal made every mount of the
// view wait for it and signal it, 15 s each (sweep 2026-11-27, L4). So only
// xbind's own processes are read at all. Reading another's can also be made to
// hang for good: a page fault on a file system that its owner serves himself,
// and doesn't answer for, does that.
func daemonOf(pid int, ours func(cipher string) bool) *daemon {
	if !own(pid) || pid == os.Getpid() {
		return nil
	}
	cipher, ok := serving(pid)
	if !ok || !ours(cipher) {
		return nil
	}
	fd, err := unix.PidfdOpen(pid, 0)
	switch {
	case errors.Is(err, unix.ESRCH), errors.Is(err, unix.ENOENT), errors.Is(err, unix.EINVAL):
		return nil // it ended meanwhile, or is a thread of another process
	case err != nil:
		fd = -1 // before Linux 5.3
	}
	d := &daemon{pid: pid, fd: fd, cipher: cipher}
	if c, ok := serving(pid); !ok || c != cipher || !own(pid) { // the number was another process's by the time the pidfd was opened
		d.Forget()
		return nil
	}
	return d
}

// own reports whether process pid is of xbind's uid and in xbind's own pid
// namespace, where xbind starts gocryptfs. Every sandbox runs in a new one
// (sandbox.Launch: CLONE_NEWPID).
func own(pid int) bool {
	proc := "/proc/" + strconv.Itoa(pid)
	fi, err := os.Stat(proc)
	if err != nil || fi.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return false
	}
	mine, err := os.Stat("/proc/self/ns/pid")
	if err != nil {
		return false
	}
	its, err := os.Stat(proc + "/ns/pid")
	return err == nil && os.SameFile(its, mine)
}

// daemonNear is how many of the numbers after a gocryptfs are looked at for its
// daemon first.
const daemonNear = 1000

// daemonAfter finds the daemon of cipher that the gocryptfs with the number
// first has just forked. It forks it before anything else, and numbers are
// given out in their order, so it is one of the next few dozen. Only where it
// isn't, because the numbers began anew or a thousand other processes began
// meanwhile, is every process looked at: that takes 68 ms where there are four
// thousand.
func daemonAfter(first int, cipher string) *daemon {
	ours := func(c string) bool { return c == cipher }
	for pid := first + 1; pid < first+daemonNear; pid++ {
		if d := daemonOf(pid, ours); d != nil {
			return d
		}
	}
	if all := daemons(ours); len(all) > 0 {
		return all[0]
	}
	return nil
}

// searches counts how often all processes were gone through, for the tests.
var searches atomic.Int64

// daemonsOn are the gocryptfs that serve cipher, found among all processes.
func daemonsOn(cipher string) []*daemon { return daemons(func(c string) bool { return c == cipher }) }

// daemons are the gocryptfs that serve a ciphertext which ours names. It goes
// through every process of the machine: nothing for a mount or an unmount.
func daemons(ours func(cipher string) bool) (out []*daemon) {
	searches.Add(1)
	for _, pid := range processes() {
		if d := daemonOf(pid, ours); d != nil {
			out = append(out, d)
		}
	}
	return out
}

// processes are the numbers of all processes that /proc shows.
func processes() (out []int) {
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		if pid, err := strconv.Atoi(e.Name()); err == nil {
			out = append(out, pid)
		}
	}
	return out
}

// outputFile is a file in memory without a name, for what a gocryptfs says
// until the view is mounted. It is no pipe, because the daemon keeps it for
// good where there is no logger to send its messages to: nobody would read
// them there, and the first one it writes would end it.
func outputFile() (*os.File, error) {
	fd, err := unix.MemfdCreate("gocryptfs", unix.MFD_CLOEXEC|unix.MFD_NOEXEC_SEAL) // (a server can refuse one without)
	if errors.Is(err, unix.EINVAL) {
		fd, err = unix.MemfdCreate("gocryptfs", unix.MFD_CLOEXEC) // before Linux 6.3
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "gocryptfs's output"), nil
}

// Serving implements Kernel.
func (g *gocryptfs) Serving(folders ...string) map[string][]Server {
	out := map[string][]Server{}
	if noConnection() {
		return out
	}
	for _, d := range daemons(func(cipher string) bool {
		return slices.ContainsFunc(folders, func(f string) bool { return covers(f, cipher) })
	}) {
		out[d.cipher] = append(out[d.cipher], d)
	}
	return out
}

// Alive implements Server.
func (d *daemon) Alive() bool { return !d.Wait(0) }

// Wait implements Server: on a pidfd, poll wakes at the end itself.
func (d *daemon) Wait(within time.Duration) bool {
	for deadline := time.Now().Add(within); ; {
		left := max(0, time.Until(deadline))
		if d.fd >= 0 {
			n, err := unix.Poll([]unix.PollFd{{Fd: int32(d.fd), Events: unix.POLLIN}}, int(left/time.Millisecond))
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return n > 0
		}
		// no pidfd (an old kernel): its pid until it's gone, or names
		// another process — then it is gone too
		if err := unix.Kill(d.pid, 0); errors.Is(err, unix.ESRCH) {
			return true
		}
		if left == 0 {
			return false
		}
		time.Sleep(min(left, 10*time.Millisecond))
	}
}

// killGrace is how long a process may take to end that was told to: a moment,
// but for one that is stuck in the kernel, on a disk that hangs.
var killGrace = 10 * time.Second

// End implements Server. It has the kernel end the connection first (abort):
// whoever uses the view gets errors, and the gocryptfs finishes the writes it
// is at and ends by itself, in a few milliseconds. A SIGKILL can come in the
// middle of a write and leave a block that never decrypts again: 5 files of
// 40 that were being written to, where this left none. One whose view nobody
// has any more is given the same time.
func (d *daemon) End() error {
	if d.Wait(0) || (d.abort() || !d.used()) && d.Wait(killGrace) {
		return nil
	}
	if d.fd >= 0 {
		_ = unix.PidfdSendSignal(d.fd, unix.SIGKILL, nil, 0)
	} else {
		_ = unix.Kill(d.pid, unix.SIGKILL)
	}
	if d.Wait(killGrace) {
		return nil
	}
	return fmt.Errorf("a gocryptfs (pid %d) doesn't end", d.pid)
}

// fuseConnections is where the kernel lists its FUSE connections, a folder
// for each, named by the device number of its mount.
const fuseConnections = "/sys/fs/fuse/connections"

// noConnection says that no FUSE connection of the machine is this user's:
// then nobody serves one of our volumes, and nobody has to be looked for.
func noConnection() bool {
	const fusectl = 0x65735543
	var fs unix.Statfs_t
	if err := unix.Statfs(fuseConnections, &fs); err != nil || fs.Type != fusectl {
		return false // the list isn't mounted here (a container): that can't be said
	}
	list, err := os.ReadDir(fuseConnections)
	return err == nil && !slices.ContainsFunc(list, func(c os.DirEntry) bool {
		fi, err := c.Info()
		return err != nil || fi.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid())
	})
}

// noteView remembers d's connection from its view, which is mounted at dir.
func (d *daemon) noteView(dir string) {
	if is, dev, known := mountRootAt(dir); is || !known {
		d.dev = dev
		if fi, err := os.Stat(filepath.Join(fuseConnections, strconv.Itoa(int(dev)))); err == nil {
			d.conn = fi.Sys().(*syscall.Stat_t).Ino
		}
	}
}

// Device implements Server.
func (d *daemon) Device() uint64 { return unix.Mkdev(0, d.dev) } // (a FUSE mount is on no disk: its major number is 0)

// connection opens the folder of d's connection; nil where there is none, or
// none is known. A number is given to another mount once its own is gone, an
// inode isn't: so the folder is opened, and is only d's if it is the one that
// was noted.
func (d *daemon) connection() *os.File {
	if d.conn == 0 {
		return nil
	}
	dir, err := os.Open(filepath.Join(fuseConnections, strconv.Itoa(int(d.dev))))
	if err != nil {
		return nil
	}
	if fi, err := dir.Stat(); err != nil || fi.Sys().(*syscall.Stat_t).Ino != d.conn {
		_ = dir.Close()
		return nil
	}
	return dir
}

// used says whether anybody can have d's view still, or that can't be said: the
// kernel ends a connection with the last mount and the last open file of its
// view.
func (d *daemon) used() bool {
	if d.conn == 0 {
		return true
	}
	dir := d.connection()
	if dir == nil {
		return false
	}
	_ = dir.Close()
	return true
}

// abort has the kernel end d's connection; false where it can't be done.
func (d *daemon) abort() bool {
	dir := d.connection()
	if dir == nil {
		return false
	}
	defer dir.Close()
	fd, err := unix.Openat(int(dir.Fd()), "abort", unix.O_WRONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	_, err = unix.Write(fd, []byte("1"))
	return err == nil
}

// usersLook is how long each of the two looks may take that Users has. (A
// variable for the test that must have an answer, on a machine that is busy
// with thousands of processes.)
var usersLook = 500 * time.Millisecond

// Users implements Server: a few of the processes that have the view, by name
// and number. Mostly it is in their table of mounts, and each mount namespace
// is looked at once. If it is in none, somebody has only a file or his working
// folder in it, and what every process has open is looked at, without asking
// whoever serves it. It takes a second at most: somebody waits for the volume,
// and there can be hundreds of namespaces.
func (d *daemon) Users() (out []string) {
	if d.dev == 0 || !d.used() { // (unused, its number is another mount's by now, and that one's users are not d's)
		return nil
	}
	pids := processes()
	slices.SortFunc(pids, func(a, b int) int { return b - a }) // the youngest first
	const few = 5
	line, has := []byte(fmt.Sprintf(" 0:%d ", d.dev)), map[string]bool{}
	mounted := func(proc string) bool {
		ns, err := os.Readlink(filepath.Join(proc, "ns", "mnt"))
		if err != nil {
			return false
		}
		in, looked := has[ns]
		if !looked {
			table, _ := os.ReadFile(filepath.Join(proc, "mountinfo"))
			in = bytes.Contains(table, line)
			has[ns] = in
		}
		return in
	}
	opened := func(proc string) bool {
		open, _ := filepath.Glob(filepath.Join(proc, "fd", "*"))
		return slices.ContainsFunc(append(open, filepath.Join(proc, "cwd")), func(p string) bool {
			var st unix.Statx_t
			err := unix.Statx(unix.AT_FDCWD, p, unix.AT_STATX_DONT_SYNC|unix.AT_NO_AUTOMOUNT, 0, &st)
			return err == nil && st.Dev_major == 0 && st.Dev_minor == d.dev
		})
	}
	for _, uses := range []func(proc string) bool{mounted, opened} {
		end := time.Now().Add(usersLook)
		for _, pid := range pids {
			if len(out) == few || time.Now().After(end) {
				break
			}
			if proc := filepath.Join("/proc", strconv.Itoa(pid)); uses(proc) {
				name, _ := os.ReadFile(filepath.Join(proc, "comm"))
				out = append(out, strings.TrimSpace(string(name))+" ("+strconv.Itoa(pid)+")")
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

// Forget implements Server.
func (d *daemon) Forget() {
	if d.fd >= 0 {
		_ = unix.Close(d.fd)
		d.fd = -1
	}
}
