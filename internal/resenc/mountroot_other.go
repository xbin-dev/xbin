//go:build !linux

package resenc

import "os"

// Only Linux says whether a folder is the root of a mount
// (mountroot_linux.go).
func mountRootAt(string) (is bool, dev uint32, known bool)   { return false, 0, false }
func mountRootOf(*os.File) (is bool, dev uint32, known bool) { return false, 0, false }
