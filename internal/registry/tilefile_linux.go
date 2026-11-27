package registry

import (
	"os"
	"strconv"
)

// dirPath is a path that names the open directory d itself, whatever its
// own path has become: its /proc/self/fd entry.
func dirPath(d *os.File, _ string) string { return "/proc/self/fd/" + strconv.Itoa(int(d.Fd())) }
