//go:build race

package main

// The race detector maps terabytes to look things up in: a reader under a
// limit of memory doesn't start with it.
const docRace = true

var _ = func() bool { docSeal = func(uint64) string { return "" }; return true }()
