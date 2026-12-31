// Package volproc is what the end-to-end suites ask about an xbind's volumes:
// which gocryptfs serve one, for there is never more than one for the same data,
// and whether xbind ever unmounted one under somebody it hadn't counted.
package volproc

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Proc is a gocryptfs that serves a volume.
type Proc struct {
	PID          int
	SingleTenant bool // for a tile that runs containers
}

// Serving answers the gocryptfs that serve the volume whose ciphertext is at
// cipher. More than one means that they do so at the same moment: a look at all
// processes takes a while, in which one can end and the next begin, so each is
// looked at once more after the last was found.
func Serving(cipher string) []Proc {
	var out []Proc
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		if pid, err := strconv.Atoi(e.Name()); err == nil {
			if p, ok := serves(pid, cipher); ok {
				out = append(out, p)
			}
		}
	}
	if len(out) > 1 {
		out = slices.DeleteFunc(out, func(p Proc) bool { _, ok := serves(p.PID, cipher); return !ok })
	}
	return out
}

// serves says whether process pid serves the volume at cipher. gocryptfs starts
// itself again as its daemon, with -fg first: that one alone counts.
func serves(pid int, cipher string) (Proc, bool) {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return Proc{}, false
	}
	args := strings.Split(string(b), "\x00")
	if len(args) < 3 || args[1] != "-fg" || !slices.Contains(args, cipher) {
		return Proc{}, false
	}
	return Proc{PID: pid, SingleTenant: slices.Contains(args, "-xbin-single-tenant")}, true
}

// Uncounted is the first line of the xbind's log at path that says a volume was
// unmounted, or was to be, while somebody had it whom xbind didn't know of, or "".
// Who has a volume says so before he uses it, so this is an error of xbind's; in
// a test there is nobody else who could open a file of one.
func Uncounted(path string) string {
	log, _ := os.ReadFile(path)
	for line := range bytes.Lines(log) {
		for _, says := range []string{"in use by somebody xbind doesn't count", "a program on the host has it open"} {
			if bytes.Contains(line, []byte(says)) {
				return string(line)
			}
		}
	}
	return ""
}
