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

// started runs a program on a new pair and returns the pair's number and
// everything the program wrote to its terminal.
func started(t *testing.T, ws *Winsize, name string, arg ...string) (n uint32, pid int, out string) {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("no %s", name)
	}
	cmd := exec.Command(path, arg...)
	master, err := StartWithSize(cmd, ws)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	if n, err = unix.IoctlGetUint32(int(master.Fd()), unix.TIOCGPTN); err != nil {
		t.Fatal(err)
	}
	var all []byte
	buf := make([]byte, 4096)
	for {
		k, err := master.Read(buf)
		all = append(all, buf[:k]...)
		if err != nil {
			break // EIO: the program is gone and its slave with it
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, all)
	}
	in, _ := cmd.Stdin.(*os.File)
	if o, _ := cmd.Stdout.(*os.File); in == nil || o != in || cmd.Stderr != cmd.Stdout {
		t.Fatalf("%s: its streams are not one terminal", name)
	}
	return n, cmd.Process.Pid, string(all)
}

// A program started on a pair leads its own session, the pair's slave is
// its controlling terminal, and the terminal has the size asked for. (No
// shell in between: one that finds itself without a controlling terminal
// opens its standard input's by name and takes it — bash does — which is
// the start's work done for it.)
func TestStartIsTheProgramsTerminal(t *testing.T) {
	// The program's own line of /proc/<pid>/stat:
	// pid (comm) state ppid pgrp session tty_nr …
	n, pid, out := started(t, nil, "cat", "/proc/self/stat")
	f := strings.Fields(out)
	if len(f) < 7 {
		t.Fatalf("cat /proc/self/stat said %q", out)
	}
	ttyNr := fmt.Sprint(n&0xff | ptsMajor<<8 | (n&^0xff)<<12) // the kernel's encoding of the slave's device
	got := []string{"pid=" + f[0], "session=" + f[5], "tty=" + f[6]}
	want := []string{fmt.Sprint("pid=", pid), fmt.Sprint("session=", pid), "tty=" + ttyNr}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("the program is %q, want %q\n%s", got, want, out)
	}

	n, _, out = started(t, &Winsize{Rows: 32, Cols: 120}, "stty", "size")
	if strings.TrimSpace(out) != "32 120" {
		t.Fatalf("a terminal started 32 by 120 is %q", out)
	}
	n, _, out = started(t, nil, "tty")
	if want := fmt.Sprintf("/dev/pts/%d", n); strings.TrimSpace(out) != want {
		t.Fatalf("the program's terminal is %q, the pair's slave is %s", out, want)
	}
}
