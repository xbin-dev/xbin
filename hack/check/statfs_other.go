//go:build !linux

package main

import "golang.org/x/sys/unix"

// statfs: free bytes and inodes for this user; RAM filesystems are told
// apart on Linux only.
func statfs(dir string) (freeBytes, freeIno uint64, ram, ok bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, 0, false, false
	}
	return st.Bavail * uint64(st.Bsize), uint64(st.Ffree), false, true
}
