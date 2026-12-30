package resenc

// mountlimit.go: how many FUSE mounts this server lets xbind have. Each
// volume is one. A user that isn't root mounts through fusermount3, which
// refuses once the server has mount_max of them (/etc/fuse.conf, 1000 where
// it doesn't say), everybody's counted: another user's sshfs, another
// workspace's volumes. (A sandbox's root is a FUSE mount too, but made in
// the sandbox's own namespaces, where fusermount3 has no part and counts
// nothing.)
//
// xbind knows its own mounts, so it counts them as it makes and ends them
// (Count); only the others are read from the system's table
// (OtherFuseMounts), which grows with every mount: for a slow clock, never
// for a request.

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// FuseConf is the file fusermount3 reads.
var FuseConf = fuseConfIn("/etc")

// fuseConfIn is that file in directory etc: openSUSE's fuse3 has one of its own.
func fuseConfIn(etc string) string {
	if p := filepath.Join(etc, "fuse3.conf"); fileThere(p) {
		return p
	}
	return filepath.Join(etc, "fuse.conf")
}

func fileThere(p string) bool { _, err := os.Stat(p); return err == nil }

// ErrMountLimit: a volume wasn't mounted because the server has as many FUSE
// mounts as it allows.
var ErrMountLimit = errors.New("the server's limit of FUSE mounts is reached: mount_max in " + FuseConf)

const (
	// fuseMountMaxDefault is fusermount3's own limit.
	fuseMountMaxDefault = 1000
	// WantMountMax is the limit the installer sets (deploy/install.sh,
	// FUSE_MOUNT_MAX) and bx doctor names.
	WantMountMax = 20000
)

// Variables so that tests can point them elsewhere.
var (
	mountInfo = "/proc/self/mountinfo"
	euid      = os.Geteuid
)

// MountMax is how many FUSE mounts the server may have before xbind gets no
// further one: mount_max as fusermount3 reads it. 0: there is no limit (the
// file says -1, or xbind runs as root, whom fusermount3 lets pass), or the
// file says 0 and allows none at all, as every mount that is refused says.
func MountMax() int {
	if euid() == 0 {
		return 0
	}
	b, err := os.ReadFile(FuseConf) // fusermount3 opens it as the same user: what we can't read it can't
	if err != nil {
		return fuseMountMaxDefault
	}
	return mountMaxOf(string(b))
}

// mountMaxLine is a line of the file that sets it.
var mountMaxLine = regexp.MustCompile(`(?m)^[ \t]*mount_max[ \t]*=[ \t]*(-?\d+)`)

// mountMaxOf is the limit a fuse.conf's text sets: its last mount_max. A last
// line that doesn't end isn't read, as fusermount3 doesn't.
func mountMaxOf(conf string) int {
	n := fuseMountMaxDefault
	for _, m := range mountMaxLine.FindAllStringSubmatch(conf[:strings.LastIndexByte(conf, '\n')+1], -1) {
		n, _ = strconv.Atoi(m[1])
	}
	return max(n, 0) // -1: no limit
}

// RaiseMountMax is what root does about a limit of is: words for the log and
// bx doctor. Not "run the installer": as root that is a system-wide install,
// also beside a user's own.
func RaiseMountMax(is int) string {
	return fmt.Sprintf("as root, set `mount_max = %d` in %s, which is read at every mount", max(WantMountMax, 2*is), FuseConf)
}

// mountLimitErr is err, in words when it is fusermount3's refusal at the
// limit (ErrMountLimit).
func mountLimitErr(err error) error {
	if err == nil || !strings.Contains(err.Error(), "too many FUSE filesystems mounted") {
		return err
	}
	is := MountMax()
	return fmt.Errorf("%w — %w (%d, and each encrypted volume is one): %s (/docs/resources.md, Encryption at rest)", err, ErrMountLimit, is, RaiseMountMax(is))
}

// noteLimit is mountLimitErr for volume k's failed mount, remembered until
// one of it works (AtMountLimit).
func (m *Manager) noteLimit(k string, err error) error {
	err = mountLimitErr(err)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !errors.Is(err, ErrMountLimit) {
		delete(m.refused, k)
		return err
	}
	if m.refused == nil {
		m.refused = map[string]bool{}
	}
	m.refused[k] = true
	return err
}

// AtMountLimit reports whether the last try to mount a volume was refused at
// the server's limit: what a tile that waits for it can say.
func (m *Manager) AtMountLimit(scopeKey, name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refused[mkey(scopeKey, name)]
}

// Count is how many views are mounted.
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.mounts)
}

// OtherFuseMounts is how many FUSE mounts the server has beside this
// workspace's volumes, as fusermount3 counts them (the types "fuse" and
// "fuse.<name>"). It reads the whole table of mounts: a slow clock's. 0
// where that can't be read.
func (m *Manager) OtherFuseMounts() (n int) {
	f, err := os.Open(mountInfo)
	if err != nil {
		return 0
	}
	defer f.Close()
	own := []string{filepath.Join(absPath(m.root), ".xbin", "resenc") + "/"}
	if real, err := filepath.EvalSymlinks(m.root); err == nil { // the table has a mount point's real path
		own = append(own, filepath.Join(absPath(real), ".xbin", "resenc")+"/")
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		left, right, _ := strings.Cut(sc.Text(), " - ")
		typ, _, _ := strings.Cut(right, " ")
		if typ != "fuse" && !strings.HasPrefix(typ, "fuse.") {
			continue
		}
		at := ""
		if fields := strings.Fields(left); len(fields) > 4 {
			at = unescapeMountField(fields[4])
		}
		if !strings.HasPrefix(at, own[0]) && !strings.HasPrefix(at, own[len(own)-1]) {
			n++
		}
	}
	return n
}
