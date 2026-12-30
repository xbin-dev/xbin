//go:build linux

package fsutil

import (
	"os"

	"golang.org/x/sys/unix"
)

// SyncFS puts all that was written to dir's filesystem on the drive: for a
// tree of many files that is to take its name only when it is there whole.
func SyncFS(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := unix.Syncfs(int(f.Fd())); err != nil {
		return &os.PathError{Op: "syncfs", Path: dir, Err: err}
	}
	return nil
}
