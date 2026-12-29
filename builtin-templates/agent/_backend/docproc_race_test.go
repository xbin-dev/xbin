//go:build race

package main

// The race detector maps terabytes to look things up in: a reader under a
// limit of memory doesn't start with it (docproc_linux_test.go).
const docRace = true
