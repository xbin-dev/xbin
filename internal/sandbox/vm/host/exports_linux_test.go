package host

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// covers D257 (fix round F4) — the shim serves an export only from the
// descriptor its jail's init passed: one that was not passed open is
// refused at the start, so a spec that lost its walked mount points fails
// instead of going back to opening paths a guest can redirect. A spec that
// says exportsByPath itself (tests) is served by path; a descriptor that is
// passed is the shim's alone, closed across the VMM's exec.
func TestExportsNotPassedOpenAreRefused(t *testing.T) {
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	fd, err := unix.Dup(int(dir.Fd())) // (as the init leaves it: open across an exec)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)

	hs := &proto.HostSpec{Mounts: []proto.Mount{{Path: "/w/tile", FD: fd}, {Path: "/w/tile/data"}}}
	if err := adoptExports(hs); err == nil || !strings.Contains(err.Error(), "/w/tile/data was not passed open") {
		t.Errorf("an export without a descriptor: %v, want the start refused naming it", err)
	}
	hs.ExportsByPath = true
	if err := adoptExports(hs); err != nil {
		t.Errorf("a spec that says exportsByPath: %v", err)
	}
	if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC == 0 {
		t.Errorf("the passed descriptor is not close-on-exec (%d, %v): the VMM would inherit it", flags, err)
	}
	hs = &proto.HostSpec{Mounts: []proto.Mount{{Path: "/w/tile", FD: 1 << 20}}}
	if err := adoptExports(hs); err == nil || !strings.Contains(err.Error(), "not passed open") {
		t.Errorf("a descriptor number that is not open: %v", err)
	}
}
