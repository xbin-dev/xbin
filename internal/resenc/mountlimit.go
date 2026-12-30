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
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrMountLimit: a volume wasn't mounted because the server has as many FUSE
// mounts as it allows.
var ErrMountLimit = errors.New("the server's limit of FUSE mounts is reached: mount_max in /etc/fuse.conf")

const (
	// fuseMountMaxDefault is fusermount3's own limit.
	fuseMountMaxDefault = 1000
	// WantMountMax is the limit the installer sets (deploy/install.sh,
	// FUSE_MOUNT_MAX) and bx doctor names.
	WantMountMax = 20000
)

// Variables so that tests can point them elsewhere.
var (
	fuseConf  = "/etc/fuse.conf"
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
	b, err := os.ReadFile(fuseConf) // fusermount3 opens it as the same user: what we can't read it can't
	if err != nil {
		return fuseMountMaxDefault
	}
	return mountMaxOf(string(b))
}

// mountMaxLine is fusermount3's sscanf("mount_max = %i").
var mountMaxLine = regexp.MustCompile(`^\s*mount_max\s*=\s*([+-]?(?:0[xX][0-9a-fA-F]+|0[0-7]*|[1-9][0-9]*))`)

// mountMaxOf is the limit a fuse.conf's text sets, read as fusermount3 does:
// the last mount_max counts, # begins a comment, and neither a line longer
// than its buffer nor a last one without its end is read.
func mountMaxOf(conf string) int {
	n := fuseMountMaxDefault
	for {
		line, rest, ended := strings.Cut(conf, "\n")
		if !ended {
			break
		}
		conf = rest
		if len(line) > 254 {
			continue
		}
		line, _, _ = strings.Cut(line, "#")
		m := mountMaxLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v, err := strconv.ParseInt(m[1], 0, 32)
		if err != nil {
			v = math.MaxInt32
		}
		if v >= -1 {
			n = int(v)
		}
	}
	return max(n, 0) // -1: no limit
}

// mountLimitErr is err, in words when it is fusermount3's refusal at the
// limit (ErrMountLimit).
func mountLimitErr(err error) error {
	if err == nil || !strings.Contains(err.Error(), "too many FUSE filesystems mounted") {
		return err
	}
	is := MountMax()
	how := fmt.Sprintf("run the installer again, which raises it, or write `mount_max = %d` there", WantMountMax)
	if is >= WantMountMax { // the installer keeps that one
		how = fmt.Sprintf("write a higher one there, `mount_max = %d`", 2*is)
	}
	return fmt.Errorf("%w — %w (%d, and each encrypted volume is one). As root, %s: it is read at every mount (/docs/resources.md, Encryption at rest)",
		err, ErrMountLimit, is, how)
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

// Most is the most views at once, and when that was.
type Most struct {
	N  int
	At time.Time
}

// counted notes that a view was mounted (m.mu held).
func (m *Manager) counted() {
	if n := len(m.mounts); n > m.most.N {
		m.most = Most{n, time.Now()}
	}
}

// Count is how many views are mounted, and the most at once since the last
// call: nothing between two calls is missed, however short it was.
func (m *Manager) Count() (now int, most Most) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now, most = len(m.mounts), m.most
	m.most = Most{now, time.Now()}
	return now, most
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
