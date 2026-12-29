//go:build linux && !amd64

package main

// docProcDenyArch: arm64 has no other calls than docProcDeny's.
func docProcDenyArch() []uintptr { return nil }
