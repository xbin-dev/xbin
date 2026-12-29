//go:build !linux

package main

// sealDocProc: a tile runs in xbin's sandbox on Linux; anywhere else (a
// developer's Mac) a document is read in a process of its own and no more.
func sealDocProc(uint64, bool) string { return "only Linux has filters" }
