//go:build !linux

package fsutil

import (
	"os"
	"time"
)

// Off Linux (a development build) a write renames over the name right after
// the last look, and no file is leased.

func swapNames(*os.File, string, string) error { return errNoSwap }

func renameNew(*os.File, string, string) error { return errNoSwap }

func lease(*os.File) (leased, busy bool) { return false, false }

func leaseHeld(*os.File) bool { return true }

func namedAt(fi os.FileInfo) time.Time { return fi.ModTime() }
