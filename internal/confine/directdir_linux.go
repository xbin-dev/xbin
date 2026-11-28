package confine

import (
	"os"
	"strconv"
)

// openedDir is the path a child changes into to be in the directory f: its
// /proc/self/fd entry, which the child resolves on its own copy of the
// descriptor before it execs — the file that was opened, never the path
// again.
func openedDir(f *os.File, _ string) string {
	return "/proc/self/fd/" + strconv.Itoa(int(f.Fd()))
}
