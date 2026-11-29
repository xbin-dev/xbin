//go:build !linux

package sandbox

// SealInherited is a no-op where there are no sandboxes (inherited_linux.go).
func SealInherited() int { return 0 }
