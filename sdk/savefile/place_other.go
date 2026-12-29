//go:build !linux

package savefile

import (
	"os"
	"time"
)

// Off Linux (a tile tried on a laptop) a write renames over the name right
// after the last look, and no file is leased.

const openStill, openNames = os.O_RDONLY, os.O_RDONLY

func swapNames(*os.File, string, string) error { return errNoSwap }

func renameNew(*os.File, string, string) error { return errNoSwap }

func lease(*os.File) (leased, busy bool) { return false, false }

func leaseHeld(*os.File) bool { return true }

func ownerOf(os.FileInfo) (uid, gid uint32) { return 0, 0 }

func namedAt(fi os.FileInfo) time.Time { return fi.ModTime() }
