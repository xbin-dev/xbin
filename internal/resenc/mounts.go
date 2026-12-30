package resenc

// mounts.go: the machine's mounts, looked at and taken away.

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// refusedUnmount is told of each refused try (tests).
var refusedUnmount = func(mount string) {}

// freeUnmount unmounts mount (never lazily), trying again while it is
// refused, for grace at most; its error is the last refusal, and mount is
// then still mounted.
func freeUnmount(mount string, grace time.Duration) error {
	end := time.Now().Add(grace)
	for pause := 5 * time.Millisecond; ; pause = min(2*pause, 100*time.Millisecond) {
		err := fusermountU(mount, false)
		if err == nil || !isMounted(mount) {
			return nil
		}
		refusedUnmount(mount)
		if time.Now().Add(pause).After(end) {
			return err
		}
		time.Sleep(pause)
	}
}

// removeMountpoint removes the directory of a view xbind no longer mounts
// (true when there was one to remove). That ends the view in every mount
// namespace, not only xbind's: each sandbox started while it was mounted
// holds a copy of the mount on that directory — in the old root it
// detached, locked in its user namespace, or carried in by a terminal's
// recursive workspace bind — and the kernel (since 3.18) detaches every
// namespace's mounts on a directory that is removed. Without it the
// gocryptfs keeps serving those copies until the last such sandbox exits,
// and the view's next mount starts a second one on the same ciphertext
// (I2). A sandbox's own bind of the view, on a directory of its root,
// stays: an instance still using it keeps working. Ensure makes the
// directory again. One something wrote into while unmounted isn't empty
// and stays, with what it holds: an error.
func removeMountpoint(mount string) (bool, error) {
	err := os.Remove(mount)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// IsMountPoint reports whether dir is itself a mount point (an encrypted
// view is up there), not the bare directory under it: the runner's check
// before it binds a user partition's volume into a sandbox.
func IsMountPoint(dir string) bool { return isMounted(dir) }

// isMounted reports whether something is mounted at dir. It costs one call
// (mountRootAt), so a request may ask it. Only a kernel that can't say has
// its table of mounts read instead, which grows with every mount of the
// machine: 2 ms at a thousand volumes, 44 at twenty thousand.
func isMounted(dir string) bool {
	if is, _, known := mountRootAt(dir); known {
		return is
	}
	return inTable(dir)
}

// inTable is isMounted by the table of mounts.
func inTable(dir string) bool {
	abs, err := filepath.Abs(dir)
	return err == nil && slices.Contains(mountsUnder(""), abs)
}

// tableReads counts how often the table of mounts was read (TableReads).
var tableReads atomic.Int64

// TableReads is how often this process has read the machine's table of
// mounts: what a test looks at that wants no request to do it.
func TableReads() int64 { return tableReads.Load() }

// mountsUnder returns current mount points; if prefix != "", only those under it.
func mountsUnder(prefix string) []string {
	tableReads.Add(1)
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		// mountinfo field 5 (index 4) is the mount point, octal-escaped.
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		mp := unescapeMountField(fields[4])
		if prefix == "" || strings.HasPrefix(mp, prefix) {
			out = append(out, mp)
		}
	}
	return out
}

// unescapeMountField decodes the octal escapes (\040 space, \011 tab, …) the
// kernel writes in mountinfo paths.
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			var v int
			if _, err := fmt.Sscanf(s[i+1:i+4], "%o", &v); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func fusermountU(dir string, lazy bool) error {
	bin := "fusermount3"
	if _, err := exec.LookPath(bin); err != nil {
		bin = "fusermount"
	}
	args := []string{"-u", dir}
	if lazy {
		args = []string{"-uz", dir}
	}
	out, err := exec.Command(bin, args...).CombinedOutput() // exec-ok: fusermount -u of xbind's own mountpoint
	if err != nil {
		return fmt.Errorf("%s -u %s: %v: %s", bin, dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}
