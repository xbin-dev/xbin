//go:build unix

package assetscan

import "syscall"

// oNonblock opens a FIFO without waiting for a writer (it is then refused
// as no regular file).
const oNonblock = syscall.O_NONBLOCK
