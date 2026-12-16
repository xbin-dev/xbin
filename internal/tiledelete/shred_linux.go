//go:build linux

package tiledelete

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// loopMajor is the loop devices' block major number.
const loopMajor = 7

// probeViability reads abs's filesystem (statfs) and, for ext4 and xfs,
// its block device's rotational flag from sysfs (the partition's disk for
// a partition): host state, one read each — nothing of the tree is read.
func probeViability(abs string) (bool, string) {
	var sf unix.Statfs_t
	if err := unix.Statfs(abs, &sf); err != nil {
		return false, "its filesystem couldn't be read (" + err.Error() + ") — " + unlinkedOnly
	}
	magic := int64(sf.Type)
	if magic != magicExt && magic != magicXFS {
		return viability(magic, nil, false)
	}
	var st unix.Stat_t
	if err := unix.Lstat(abs, &st); err != nil {
		return viability(magic, nil, false)
	}
	maj, min := unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev))
	if maj == loopMajor {
		return viability(magic, nil, true)
	}
	return viability(magic, rotationalOf(maj, min), false)
}

// rotationalOf is the block device maj:min's queue/rotational, or its
// disk's for a partition; nil when sysfs doesn't say.
func rotationalOf(maj, min uint32) *bool {
	dev, err := filepath.EvalSymlinks("/sys/dev/block/" + uitoa(maj) + ":" + uitoa(min))
	if err != nil {
		return nil
	}
	for _, d := range []string{dev, filepath.Dir(dev)} { // a partition's queue is its disk's
		b, err := os.ReadFile(filepath.Join(d, "queue", "rotational"))
		if err != nil {
			continue
		}
		r := strings.TrimSpace(string(b)) == "1"
		return &r
	}
	return nil
}

func uitoa(n uint32) string {
	if n == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
