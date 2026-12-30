package resenc

// mounts.go: the machine's mounts, looked at and taken away.

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
)

// Unmount implements Kernel.
//
// Removing the folder ends the view in every mount namespace, not only in
// xbind's. Each sandbox that was started while it was mounted has a copy of
// the mount on that folder: in the old root it detached, locked in its user
// namespace, or carried in by a terminal's recursive bind of the workspace.
// The kernel (since 3.18) detaches all namespaces' mounts on a folder that is
// removed. Otherwise the gocryptfs would serve those copies until the last
// such sandbox ends. A sandbox's own bind of the view is on a folder of its
// own and stays.
func (g *gocryptfs) Unmount(dir string, lazy bool) error {
	if !isMounted(dir) {
		return nil
	}
	if err := fusermountU(dir, lazy); err != nil && isMounted(dir) {
		return err
	}
	if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		// written into in this very moment: the next mount moves it aside (bareFolder)
		slog.Warn("resource encryption: the folder of an unmounted view stays, so copies of its mount in sandboxes may keep its gocryptfs running", "mount", dir, "err", err)
	}
	return nil
}

// Mounted implements Kernel.
func (g *gocryptfs) Mounted(dir string) bool { return isMounted(dir) }

// MountedUnder implements Kernel.
func (g *gocryptfs) MountedUnder(dir string) []string { return mountsUnder(dir) }

// Open implements Kernel: what it looks at is the folder it opened, not what
// is at the path by now.
func (g *gocryptfs) Open(dir string) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err == nil {
		is, _, known := mountRootOf(f)
		if !known {
			is = inTable(dir)
		}
		if !is {
			err = fmt.Errorf("%s: no view is mounted there", dir)
		}
		_ = f.Close()
	}
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return root, nil
}

// IsMountPoint reports whether dir is itself a mount point (an encrypted
// view is up there), not the bare directory under it: the runner's check
// before it binds a volume into a sandbox.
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
func inTable(dir string) bool { return slices.Contains(mountsUnder(dir), realPath(dir)) }

// realPath is dir as the table of mounts names it, where the way to it leads
// through a link (a workspace that is one). dir itself isn't looked at: it
// can be a view that answers nobody.
func realPath(dir string) string {
	dir = absPath(dir)
	if up, err := filepath.EvalSymlinks(filepath.Dir(dir)); err == nil {
		return filepath.Join(up, filepath.Base(dir))
	}
	return dir
}

// tableReads counts how often the table of mounts was read (TableReads).
var tableReads atomic.Int64

// TableReads is how often this process has read the machine's table of
// mounts: what a test looks at that wants no request to do it.
func TableReads() int64 { return tableReads.Load() }

// mountsUnder lists what is mounted at dir and under it, by its real path.
func mountsUnder(dir string) []string {
	tableReads.Add(1)
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	dir = realPath(dir)
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		// mountinfo field 5 (index 4) is the mount point, octal-escaped.
		if fields := strings.Fields(sc.Text()); len(fields) > 4 {
			if mp := unescapeMountField(fields[4]); covers(dir, mp) {
				out = append(out, mp)
			}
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

// unmounting is a place for each fusermount that may run at once: a seal of a
// thousand volumes starts sixteen, not a thousand.
var unmounting = make(chan struct{}, 16)

func fusermountU(dir string, lazy bool) error {
	unmounting <- struct{}{}
	defer func() { <-unmounting }()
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
