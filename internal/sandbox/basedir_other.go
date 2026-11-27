//go:build !unix

package sandbox

import "io/fs"

// ownedByUs is unknown off Unix (no sandbox is launched there).
func ownedByUs(fs.FileInfo) bool { return false }
