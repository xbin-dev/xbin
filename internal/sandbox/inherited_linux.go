//go:build linux

package sandbox

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// SealInherited marks every descriptor this process holds beyond stdin,
// stdout and stderr close-on-exec, and answers how many it found: called
// once, first, by a process that will start sandboxes (the daemon's main).
//
// What a process is started with is its launcher's doing — a supervisor's
// pipe, an IDE's socket, a CI runner's — and such a descriptor is not
// close-on-exec, so every child inherits it: a sandbox's init, and through
// it the code in the sandbox. The descriptors xbind opens itself are
// close-on-exec already (Go's are), and what a sandbox is meant to have it
// is handed by name (exec.Cmd.ExtraFiles, the spec's numbers), which this
// does not touch: it runs before any is made. xbind uses none of the
// inherited ones itself; they stay open in it, and go no further.
func SealInherited() int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil || fd <= 2 {
			continue
		}
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC != 0 {
			continue // (gone since the listing — the listing's own — or sealed already)
		}
		unix.CloseOnExec(fd)
		n++
	}
	return n
}
