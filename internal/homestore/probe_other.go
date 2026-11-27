//go:build !linux

package homestore

import (
	"errors"
	"os"
)

func exerciseClone(*os.File) error { return errors.New("encrypted homes need Linux") }

func syncfs(f *os.File) error { return f.Sync() }
