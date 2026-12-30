package runner

// surface.go — which kernel interfaces a tile's backends use that the next
// release refuses them (sandbox.Surface, internal/kerneluse): what a backend
// is watched for, and whom a call it made is put down to. A program that is
// known to do without isn't worth a word: libuv, the event loop of Node, of
// uvloop in Python and of CMake, asks for a ring at every start and goes on
// when it gets none, so nobody has anything to do about them. (Tried with Node
// 22.23 and 26.15, uvloop 0.24 and CMake 4.5, refused with ENOSYS and with
// EPERM. UV_USE_IO_URING=0 doesn't change that they ask.)

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/kerneluse"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// SurfaceHooks is the plane's (Runner embeds it); nil-safe.
type SurfaceHooks struct {
	// KernelUse keeps what was seen; nil: no backend is watched.
	KernelUse *kerneluse.Store
}

// surfaceOf is what a backend of view c is watched for; nil: nothing. The
// sandbox leaves out whoever isn't a plain backend by itself (Spec.Surface).
func (r *Runner) surfaceOf(c *registry.Component) *sandbox.Surface {
	use, tile := r.KernelUse, c.Path
	if c.Sealed || !use.Watches(tile) { // (a sealed component's program is the release's: nobody here could change it)
		return nil
	}
	// what runs in a person's own partition is nobody else's to know: the
	// tile's managers are told that it uses this, not which program did
	named := !c.UserPartition()
	return &sandbox.Surface{
		Tile:      tile,
		EventLoop: c.Manifest.Runtime == "node" || c.Manifest.Runtime == "python",
		Told:      func(u sandbox.SurfaceUse) bool { return surfaceUsed(use, "/proc", tile, named, u) },
	}
}

// surfaceUsed puts one call down to tile, with the program's name if named,
// and reports whether its kind is known now: not when it says nothing about
// the tile, and the next of its kind may.
func surfaceUsed(use *kerneluse.Store, proc, tile string, named bool, u sandbox.SurfaceUse) bool {
	if u.Kind == sandbox.SurfaceListener {
		use.OwnListener(tile)
		return true
	}
	program := programOf(proc, u.PID)
	if u.Kind == sandbox.SurfaceIOURing && (program == "" || eventLoop(proc, program, u) || ringsOff(proc)) {
		return false // (one that has ended already may have been one of those)
	}
	if !named {
		program = ""
	}
	use.Used(tile, u.Kind, program)
	return true
}

// ringsOff reports whether this server's kernel refuses io_uring to everybody
// (kernel.io_uring_disabled): whoever asks for it goes on without already.
func ringsOff(proc string) bool {
	b, _ := os.ReadFile(filepath.Join(proc, "sys/kernel/io_uring_disabled"))
	return strings.TrimSpace(string(b)) == "2"
}

// programOf is the file name of the program that runs as pid, "" when that
// has ended. The name is whatever the tile called it, and people and agents
// read it: nothing but what file names are usually made of.
func programOf(proc string, pid int) string {
	exe, err := os.Readlink(filepath.Join(proc, strconv.Itoa(pid), "exe"))
	if err != nil {
		return ""
	}
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._+-", r) {
			return r
		}
		return '_'
	}, path.Base(strings.TrimSuffix(exe, " (deleted)")))
	return name[:min(len(name), 40)]
}

// eventLoop reports whether ring u is one that libuv sets up in program:
// Node has it built in, uvloop too, others are linked against it.
func eventLoop(proc, program string, u sandbox.SurfaceUse) bool {
	if !sandbox.EventLoopRing(u.Ring) {
		return false
	}
	if program == "node" || program == "nodejs" {
		return true
	}
	f, err := os.Open(filepath.Join(proc, strconv.Itoa(u.PID), "maps"))
	if err != nil {
		return false
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 4<<20))
	return strings.Contains(string(b), "/uvloop/") || strings.Contains(string(b), "/libuv.so")
}
