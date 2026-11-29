//go:build !linux

package homestore

import (
	"errors"
	"os"
	"syscall"
)

func dirIDOf(path string) (DirID, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return DirID{}, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.IsDir() {
		return DirID{}, errors.New("not a directory")
	}
	return DirID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)}, nil
}
