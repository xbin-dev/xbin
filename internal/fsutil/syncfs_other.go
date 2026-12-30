//go:build !linux

package fsutil

import (
	"io/fs"
	"os"
	"path/filepath"
)

// SyncFS puts dir's tree on the drive, file by file.
func SyncFS(dir string) error {
	return filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return f.Sync()
	})
}
