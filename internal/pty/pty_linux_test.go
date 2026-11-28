//go:build linux

package pty

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The pair under test: this package's (a red run puts the library's here).
var (
	openPair = Open
	setSize  = Setsize
)

//go:noinline
func deep(n int) int {
	if n == 0 {
		return 0
	}
	return deep(n-1) + 1
}

// stackAt is where the caller's stack is now (a number, not a pointer: it
// is only compared).
//
//go:noinline
func stackAt() uintptr {
	var here byte
	return uintptr(unsafe.Pointer(&here))
}

// covers D257 (confirm round) — a pseudo-terminal's slave is its master's
// own, and its size the one set, while the runtime moves the opener's
// stack. Every round the goroutine's stack has been deep and is mostly
// unused when the pair is opened, and a collector that runs without a pause
// halves it wherever it catches it. (The library xbind used before kept
// the pair's number in a stack variable it had named to the kernel as a
// uintptr some calls earlier: about one open in a hundred here read 0 and
// opened /dev/pts/0, another session's terminal.)
func TestOpenIsThePairsOwnWhileTheStackMoves(t *testing.T) {
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			runtime.GC()
		}
	}()
	defer func() { stop.Store(true); <-done }()

	// (The moves counted are the ones that left the stack at another
	// address: a lower bound, there to say that the runtime moved it at all.)
	const rounds = 3000
	moves, last := 0, stackAt()
	deadline := time.Now().Add(60 * time.Second)
	i := 0
	for ; (i < rounds || moves == 0) && time.Now().Before(deadline); i++ {
		deep(4000)
		if at := stackAt(); at != last {
			moves, last = moves+1, at
		}
		master, slave, err := openPair()
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		n, err := unix.IoctlGetUint32(int(master.Fd()), unix.TIOCGPTN)
		if err != nil {
			t.Fatal(err)
		}
		var st unix.Stat_t
		if err := unix.Fstat(int(slave.Fd()), &st); err != nil {
			t.Fatal(err)
		}
		if got := unix.Minor(uint64(st.Rdev)); got != n || slave.Name() != fmt.Sprintf("/dev/pts/%d", n) {
			t.Fatalf("open %d: the pair is pseudo-terminal %d, the slave opened is %s (device minor %d): another terminal's", i, n, slave.Name(), got)
		}
		want := Winsize{Rows: uint16(10 + i%50), Cols: uint16(40 + i%200), X: uint16(i % 7), Y: uint16(i % 5)}
		if err := setSize(master, &want); err != nil {
			t.Fatalf("open %d: set size: %v", i, err)
		}
		sz, err := unix.IoctlGetWinsize(int(slave.Fd()), unix.TIOCGWINSZ)
		if err != nil {
			t.Fatal(err)
		}
		if got := (Winsize{Rows: sz.Row, Cols: sz.Col, X: sz.Xpixel, Y: sz.Ypixel}); got != want {
			t.Fatalf("open %d: size set %+v, the terminal has %+v", i, want, got)
		}
		if i%100 == 0 { // and what the master is told, the slave reads
			if _, err := master.Write([]byte("ping\n")); err != nil {
				t.Fatal(err)
			}
			fds := []unix.PollFd{{Fd: int32(slave.Fd()), Events: unix.POLLIN}}
			if k, err := unix.Poll(fds, 5000); err != nil && err != unix.EINTR || err == nil && k == 0 {
				t.Fatalf("open %d: nothing reaches the slave (%v)", i, err)
			}
			buf := make([]byte, 16)
			if k, err := slave.Read(buf); err != nil || string(buf[:k]) != "ping\n" {
				t.Fatalf("open %d: the slave read %q, %v", i, buf[:k], err)
			}
		}
		master.Close()
		slave.Close()
	}
	if moves == 0 {
		t.Skipf("the runtime never moved the stack in %d opens: this proved nothing", i)
	}
	t.Logf("%d pairs opened, each its own; the stack was seen at %d other addresses", i, moves)
}

// The slave by its name, for a kernel whose master does not hand it out:
// the name must lead to the pair's own number.
func TestOpenNamedChecksTheNumber(t *testing.T) {
	master, slave, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	n, err := unix.IoctlGetUint32(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	fd, err := openNamed(n, slave.Name())
	if err != nil {
		t.Fatalf("the pair's own name: %v", err)
	}
	unix.Close(fd)
	other, otherSlave, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	defer otherSlave.Close()
	if fd, err := openNamed(n, otherSlave.Name()); err == nil {
		unix.Close(fd)
		t.Fatalf("pseudo-terminal %d took %s for its slave", n, otherSlave.Name())
	} else if !strings.Contains(err.Error(), "is not the slave of pseudo-terminal") {
		t.Fatalf("another terminal's name: %v", err)
	}
	if fd, err := openNamed(n, "/dev/null"); err == nil {
		unix.Close(fd)
		t.Fatal("pseudo-terminal took /dev/null for its slave")
	}
}

// A program started on a pair leads its own session on it, at the size
// asked for.
func TestStartWithSizeIsTheProgramsTerminal(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, tool := range []string{"stty", "tty", "ps"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s", tool)
		}
	}
	cmd := exec.Command(sh, "-c", `stty size; tty; ps -o tty= -p $$; echo sid=$(ps -o sid= -p $$) pid=$$`)
	master, err := StartWithSize(cmd, &Winsize{Rows: 32, Cols: 120})
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	n, err := unix.IoctlGetUint32(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	buf := make([]byte, 4096)
	for {
		k, err := master.Read(buf)
		out = append(out, buf[:k]...)
		if err != nil {
			break // EIO: the program is gone and its slave with it
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	f := strings.Fields(string(out))
	pid := fmt.Sprint(cmd.Process.Pid)
	want := []string{"32", "120", fmt.Sprintf("/dev/pts/%d", n), fmt.Sprintf("pts/%d", n), "sid=" + pid, "pid=" + pid}
	if strings.Join(f, " ") != strings.Join(want, " ") {
		t.Fatalf("the program saw %q, want %q", f, want)
	}
	in, _ := cmd.Stdin.(*os.File)
	if o, _ := cmd.Stdout.(*os.File); in == nil || o != in || cmd.Stderr != cmd.Stdout {
		t.Fatal("the program's streams are not one terminal")
	}
}
