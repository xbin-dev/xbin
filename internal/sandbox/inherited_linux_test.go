//go:build linux

package sandbox

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// A descriptor a process was started with (not close-on-exec: its
// launcher's) reaches every child it starts — until SealInherited. The
// child here lists its own descriptors.
func TestSealInherited(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	// as if inherited: Go opened it close-on-exec, a launcher's is not
	if _, err := unix.FcntlInt(w.Fd(), unix.F_SETFD, 0); err != nil {
		t.Fatal(err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(w.Fd()), &st); err != nil {
		t.Fatal(err)
	}
	pipe := "pipe:[" + itoa(st.Ino) + "]"
	child := func() string {
		out, err := exec.Command("sh", "-c", `for f in /proc/self/fd/*; do readlink "$f"; done; true`).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if !strings.Contains(child(), pipe) {
		t.Fatalf("the test's premise: a child did not inherit %s", pipe)
	}
	if n := SealInherited(); n < 1 {
		t.Errorf("SealInherited sealed %d descriptors, want the pipe at least", n)
	}
	if strings.Contains(child(), pipe) {
		t.Errorf("a child still inherits %s after SealInherited", pipe)
	}
	if flags, err := unix.FcntlInt(w.Fd(), unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC == 0 {
		t.Errorf("the descriptor is not close-on-exec (flags %#x, %v)", flags, err)
	}
	// it is still this process's own: sealed, not closed
	if _, err := w.Write([]byte("x")); err != nil {
		t.Errorf("the sealed descriptor no longer writes: %v", err)
	}
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}
