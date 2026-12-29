//go:build cgo

package main

// docProcStacks is what the threads' stacks of a reader take of its memory
// where cgo starts them: 8 MB each, which counts whether it is used or not.
// (A tile is built without: these are a developer's machine and the tests.)
const docProcStacks = 128 << 20
