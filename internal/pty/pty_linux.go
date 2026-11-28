//go:build linux

package pty

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// ptsMajor is the device major of a pseudo-terminal's slave; its minor is
// the pair's number.
const ptsMajor = 136

// Open opens a pseudo-terminal pair. The slave is the master's own, handed
// out by the master; it is not the caller's controlling terminal.
func Open() (master, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			master.Close()
		}
	}()
	// Fd leaves the master in blocking mode, which is how every reader of
	// one has read it so far.
	fd := int(master.Fd())
	n, err := unix.IoctlGetUint32(fd, unix.TIOCGPTN)
	if err != nil {
		return nil, nil, fmt.Errorf("pty: its number: %w", err)
	}
	if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		return nil, nil, fmt.Errorf("pty: unlock: %w", err)
	}
	name := "/dev/pts/" + strconv.FormatUint(uint64(n), 10)
	sfd, err := openPeer(fd, n, name)
	if err != nil {
		return nil, nil, err
	}
	return master, os.NewFile(uintptr(sfd), name), nil
}

// peerFlags opens a slave for the program that will run on it: never as the
// opener's controlling terminal, never inherited by a program started
// meanwhile.
const peerFlags = unix.O_RDWR | unix.O_NOCTTY | unix.O_CLOEXEC

// openPeer opens the slave of the master fd. The master hands it out
// (TIOCGPTPEER, Linux 4.13): no name is resolved, so it is this pair's
// whatever /dev/pts shows. Where it does not — an older kernel, a /dev
// whose ptmx the kernel cannot place beside a /dev/pts — the slave is
// opened by its name as it always was, and the name must then lead to a
// slave with the pair's number.
func openPeer(fd int, n uint32, name string) (int, error) {
	r, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCGPTPEER, peerFlags)
	if errno == 0 {
		return int(r), nil
	}
	sfd, err := openNamed(n, name)
	if err != nil {
		return -1, fmt.Errorf("%w (its master did not hand it out: %v)", err, errno)
	}
	return sfd, nil
}

func openNamed(n uint32, name string) (int, error) {
	sfd, err := unix.Open(name, peerFlags, 0)
	if err != nil {
		return -1, &os.PathError{Op: "open", Path: name, Err: err}
	}
	var st unix.Stat_t
	if err := unix.Fstat(sfd, &st); err != nil {
		unix.Close(sfd)
		return -1, &os.PathError{Op: "stat", Path: name, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR || unix.Major(uint64(st.Rdev)) != ptsMajor || unix.Minor(uint64(st.Rdev)) != n {
		unix.Close(sfd)
		return -1, fmt.Errorf("pty: %s is not the slave of pseudo-terminal %d", name, n)
	}
	return sfd, nil
}

// Setsize sets the size of the terminal f (a master or a slave).
func Setsize(f *os.File, ws *Winsize) error {
	if ws == nil {
		return errors.New("pty: no size")
	}
	sz := unix.Winsize{Row: ws.Rows, Col: ws.Cols, Xpixel: ws.X, Ypixel: ws.Y}
	return control(f, func(fd int) error { return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &sz) })
}

// control runs fn on f's descriptor, which cannot be closed — and its
// number given to another file — while fn runs.
func control(f *os.File, fn func(fd int) error) error {
	sc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var ferr error
	if err := sc.Control(func(fd uintptr) { ferr = fn(int(fd)) }); err != nil {
		return err
	}
	return ferr
}
