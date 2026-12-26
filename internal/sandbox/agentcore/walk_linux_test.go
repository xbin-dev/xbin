//go:build linux

package agentcore

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// The walk by hand leads where the kernel's does, or fails as it does: over
// random trees of directories, files and links that point up, out, at each
// other and nowhere, with every way open is asked for.
func TestWalkIsTheKernels(t *testing.T) {
	rnd := rand.New(rand.NewSource(5))
	ways := map[string]int{"path": unix.O_PATH, "path dir": unix.O_PATH | unix.O_DIRECTORY, "read": unix.O_RDONLY | unix.O_NOCTTY | unix.O_NONBLOCK, "read dir": unix.O_RDONLY | unix.O_DIRECTORY}
	names := []string{"a", "b", "c", "d"}
	word := func(n int) (p string) {
		if rnd.Intn(3) == 0 {
			p = "/"
		}
		for i := range 1 + rnd.Intn(n) {
			if i > 0 {
				p += "/"
			}
			p += []string{"..", "..", ".", "", names[rnd.Intn(4)], names[rnd.Intn(4)], names[rnd.Intn(4)], names[rnd.Intn(4)]}[rnd.Intn(8)]
		}
		return p
	}
	id := func(fd int, err error) string {
		if err != nil {
			return err.Error()
		}
		defer unix.Close(fd)
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			t.Fatal(err)
		}
		fl, _ := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		cl, _ := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
		return fmt.Sprint(st.Dev, st.Ino, st.Mode, fl&^unix.O_NOFOLLOW, cl)
	}
	same, found := 0, 0
	for range 60 {
		root := t.TempDir()
		dirs := []string{root}
		for range 14 {
			at := filepath.Join(dirs[rnd.Intn(len(dirs))], names[rnd.Intn(4)])
			switch rnd.Intn(5) {
			case 0, 1:
				if os.Mkdir(at, 0o755) == nil {
					dirs = append(dirs, at)
				}
			case 2:
				_ = os.WriteFile(at, []byte("x"), 0o600)
			default:
				if w := word(4); w != "" {
					_ = os.Symlink(w, at)
				}
			}
		}
		fd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
		f := &files{c: &Core{}, root: fd}
		for range 60 {
			rel, err := relPath(word(5))
			if err != nil {
				continue
			}
			for way, flags := range ways {
				how := unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_MAGICLINKS}
				kernel := unix.EAGAIN.Error()
				for kernel == unix.EAGAIN.Error() { // (this host's own renames)
					kernel = id(unix.Openat2(fd, rel, &how))
				}
				if walked := id(f.walk(rel, flags)); walked != kernel {
					t.Fatalf("%s %q in %s: walked to %s, the kernel to %s", way, rel, root, walked, kernel)
				}
				if same++; kernel[0] >= '0' && kernel[0] <= '9' {
					found++
				}
			}
		}
		_ = unix.Close(fd)
	}
	if found < same/5 || found == same {
		t.Fatalf("%d of %d led somewhere: the trees say too little", found, same)
	}
}

// Links of procfs aren't their words: left to the kernel.
func TestWalkLeavesProcToTheKernel(t *testing.T) {
	fd, err := unix.Open("/proc/self", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Skip(err)
	}
	defer unix.Close(fd)
	if got, err := (&files{c: &Core{}, root: fd}).walk("exe", unix.O_PATH); err != unix.EAGAIN {
		_ = unix.Close(got)
		t.Fatalf("walked a magic link: %v", err)
	}
}
