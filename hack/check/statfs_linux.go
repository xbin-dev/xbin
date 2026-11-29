package main

import "golang.org/x/sys/unix"

// statfs: free bytes and inodes for this user, and whether dir is in RAM.
func statfs(dir string) (freeBytes, freeIno uint64, ram, ok bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, 0, false, false
	}
	ram = st.Type == unix.TMPFS_MAGIC || st.Type == unix.RAMFS_MAGIC
	return st.Bavail * uint64(st.Bsize), st.Ffree, ram, true
}
