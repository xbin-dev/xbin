package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Scratch is where a local run's test processes keep their trees: their
// TMPDIR (and GOTMPDIR, where go test's TempDir and go build's work go),
// the run's test binaries and helpers, the logs unless LOGS keeps them.
// It is a resource like the CPUs: an integration process holds hundreds of
// MiB and thousands of inodes there at its peak (a workspace, its
// sandboxes' layers, a tile's Go caches), and a full one fails tests that
// are not broken. So the run picks it deliberately:
//
//   - SCRATCH=<dir> (XBIN_TEST_SCRATCH) when set;
//   - else the RAM filesystem (tmpfs) with the most room for this user
//     among $TMPDIR, /dev/shm, $XDG_RUNTIME_DIR and /tmp — room being the
//     filesystem's free bytes and inodes and what is left of this user's
//     quota there (tmpfs usrquota: systemd puts 80 % of /tmp and /dev/shm
//     per user; a tmpfs /tmp also has a million inodes, nr_inodes=1m) —
//     in <it>/xs-<uid> (short: maxScratchPath);
//   - else the system's temp dir.
//
// It checks the room before it starts and says what is short; the
// scheduler budgets each process's declared peak against it (local.go),
// removes a process's tree once it passed, keeps a failed one's, and a
// failure that ran out of room (ENOSPC, EDQUOT) is reported as the scratch
// being full, first in the summary.

// room is what a directory's filesystem has free for this user.
type room struct {
	dir                   string
	fsType                string
	ram                   bool
	freeMiB, freeInodes   int64 // the filesystem's, less what the quota leaves
	totalMiB, totalInodes int64
	quota                 string // "" when none applies
	noexec                bool
}

func (r room) String() string {
	q := ""
	if r.quota != "" {
		q = ", " + r.quota
	}
	return fmt.Sprintf("%s (%s): %d GiB and %d inodes free for us%s", r.dir, r.fsType, r.freeMiB>>10, r.freeInodes, q)
}

const tmpfsMagic = 0x01021994

// probeRoom measures dir's room.
func probeRoom(dir string) (room, error) {
	r := room{dir: dir}
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return r, err
	}
	r.ram = st.Type == tmpfsMagic
	r.fsType = fsTypeName(st.Type)
	r.freeMiB = int64(st.Bavail * uint64(st.Bsize) >> 20)
	r.totalMiB = int64(st.Blocks * uint64(st.Bsize) >> 20)
	r.freeInodes, r.totalInodes = int64(st.Ffree), int64(st.Files)
	if st.Files == 0 { // no inode count (btrfs): not the limit
		r.freeInodes, r.totalInodes = 1<<40, 1<<40
	}
	r.noexec = st.Flags&0x8 != 0 // ST_NOEXEC
	if q, ok := userQuota(dir); ok {
		var parts []string
		if q.bhard > 0 {
			left := (int64(q.bhard)*1024 - int64(q.curSpace)) >> 20
			r.freeMiB = min(r.freeMiB, max(left, 0))
			parts = append(parts, fmt.Sprintf("quota %d GiB, %d GiB of it used", q.bhard>>20, q.curSpace>>30))
		}
		if q.ihard > 0 {
			r.freeInodes = min(r.freeInodes, max(int64(q.ihard)-int64(q.curInodes), 0))
			parts = append(parts, fmt.Sprintf("quota %d inodes, %d used", q.ihard, q.curInodes))
		}
		r.quota = strings.Join(parts, ", ")
	}
	return r, nil
}

func fsTypeName(t int64) string {
	switch t {
	case tmpfsMagic:
		return "tmpfs"
	case 0x9123683e:
		return "btrfs"
	case 0xef53:
		return "ext4"
	case 0x58465342:
		return "xfs"
	}
	return "fs 0x" + strconv.FormatInt(t, 16)
}

// dqblk is the kernel's struct if_dqblk (include/uapi/linux/quota.h).
type dqblk struct {
	bhard, bsoft, curSpace, ihard, isoft, curInodes, btime, itime uint64
	valid                                                         uint32
	_                                                             uint32
}

const sysQuotactlFd = 443 // quotactl_fd(2), Linux 5.14: the same number on every architecture

// userQuota is this user's quota on dir's filesystem (ok false when it has
// none, or the kernel can't say: quotactl_fd needs 5.14, a filesystem
// with quotas).
func userQuota(dir string) (dqblk, bool) {
	var q dqblk
	f, err := os.Open(dir)
	if err != nil {
		return q, false
	}
	defer f.Close()
	const qGetQuota, usrQuota = 0x800007, 0
	cmd := qGetQuota<<8 | usrQuota
	_, _, e := syscall.Syscall6(sysQuotactlFd, f.Fd(), uintptr(cmd), uintptr(os.Getuid()), uintptr(unsafe.Pointer(&q)), 0, 0)
	if e != 0 || (q.bhard == 0 && q.ihard == 0) {
		return q, false
	}
	return q, true
}

// scratchCandidates are the directories a run may put its scratch in.
func scratchCandidates() []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range []string{os.Getenv("TMPDIR"), "/dev/shm", os.Getenv("XDG_RUNTIME_DIR"), "/tmp"} {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// pickScratch chooses the scratch root (made, 0700) for a run whose
// processes need needMiB and needInodes at once, and says why.
func pickScratch(override string, needMiB, needInodes int64) (string, room, string, error) {
	if override != "" {
		if err := os.MkdirAll(override, 0o700); err != nil {
			return "", room{}, "", err
		}
		r, err := probeRoom(override)
		return override, r, "SCRATCH", err
	}
	var rooms []room
	for _, d := range scratchCandidates() {
		r, err := probeRoom(d)
		if err != nil || r.noexec || !r.ram || syscall.Access(d, 0x2|0x1) != nil {
			continue
		}
		rooms = append(rooms, r)
	}
	if len(rooms) == 0 {
		d := os.TempDir()
		r, err := probeRoom(d)
		return d, r, "no RAM filesystem: the temp dir", err
	}
	// the most room in the scarcer of the two, relative to the need
	score := func(r room) float64 {
		return min(float64(r.freeMiB)/float64(max(needMiB, 1)), float64(r.freeInodes)/float64(max(needInodes, 1)))
	}
	sort.SliceStable(rooms, func(i, j int) bool { return score(rooms[i]) > score(rooms[j]) })
	best := rooms[0]
	dir := filepath.Join(best.dir, "xs-"+strconv.Itoa(os.Getuid())) // short: see maxScratchPath
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", room{}, "", err
	}
	var others []string
	for _, r := range rooms[1:] {
		others = append(others, fmt.Sprintf("%s %d GiB/%d inodes", r.dir, r.freeMiB>>10, r.freeInodes))
	}
	why := "the RAM filesystem with the most room for us"
	if len(others) > 0 {
		why += " (over " + strings.Join(others, ", ") + ")"
	}
	return dir, best, why, nil
}

// maxScratchPath bounds a test process's TMPDIR: go test's TempDir adds up
// to ~80 bytes (the test's name, 64 at most, digits, /001), and a test
// that binds a unix socket in it must stay under the kernel's 108 — a
// TMPDIR of /tmp/claude-<uid>/wsagent/<name> (37) is what the suites
// have run under.
const maxScratchPath = 37

// shortDir makes a new directory of a short name (3 base-36 characters) in
// root: the run's, whose processes' trees are <it>/<id in base 36>.
func shortDir(root string) (string, error) {
	seed := uint64(time.Now().UnixNano()) ^ uint64(os.Getpid())<<20
	for i := 0; i < 1000; i++ {
		name := strconv.FormatUint((seed+uint64(i)*7919)%(36*36*36), 36)
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o700); err == nil {
			return d, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("%s: no free short name for the run", root)
}

// mountsUnder are the mount points at or below dir (this process's view).
func mountsUnder(dir string) []string {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) > 4 && (fl[4] == dir || strings.HasPrefix(fl[4], dir+"/")) {
			out = append(out, fl[4])
		}
	}
	return out
}

// removeTree removes a passed process's scratch tree: read-only
// directories made writable first, never through a mount (a test that left
// one is reported, its tree kept). It says what it couldn't remove.
func removeTree(dir string) error {
	if m := mountsUnder(dir); len(m) > 0 {
		return fmt.Errorf("left mounted: %s", strings.Join(m, ", "))
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	// what a sandbox's sub-uids own (range mode): removed as them, in a
	// user namespace that maps this user's range (util-linux unshare)
	if args := subIDUnshare(); args != nil {
		cmd := exec.Command(args[0], append(args[1:], "sh", "-c", `chmod -R u+w "$1" 2>/dev/null; rm -rf "$1"`, "sh", dir)...)
		if out, uerr := cmd.CombinedOutput(); uerr == nil {
			if _, serr := os.Lstat(dir); os.IsNotExist(serr) {
				return nil
			}
		} else {
			return fmt.Errorf("%v; as the sub-uids: %v %s", err, uerr, strings.TrimSpace(string(out)))
		}
	}
	return err
}

// subIDUnshare is the unshare command line that maps this user's
// sub-uid and sub-gid ranges in a user namespace of its own (root there is
// this user), or nil without a range or the tools.
func subIDUnshare() []string {
	unshare, err := exec.LookPath("unshare")
	if err != nil {
		return nil
	}
	if _, err := exec.LookPath("newuidmap"); err != nil {
		return nil
	}
	name := strconv.Itoa(os.Getuid())
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	rng := func(file string) string {
		b, err := os.ReadFile(file)
		if err != nil {
			return ""
		}
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Split(strings.TrimSpace(l), ":")
			if len(f) == 3 && (f[0] == name || f[0] == strconv.Itoa(os.Getuid())) {
				return "1:" + f[1] + ":" + f[2]
			}
		}
		return ""
	}
	u, g := rng("/etc/subuid"), rng("/etc/subgid")
	if u == "" || g == "" {
		return nil
	}
	return []string{unshare, "--user", "--map-root-user", "--map-users=" + u, "--map-groups=" + g}
}

// outOfRoom are what a process that ran out of scratch prints.
var outOfRoom = []string{"no space left on device", "disk quota exceeded", "quota exceeded", "enospc", "edquot"}

func ranOutOfRoom(line string) bool {
	l := strings.ToLower(line)
	for _, s := range outOfRoom {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}
