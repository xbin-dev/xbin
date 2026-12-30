//go:build linux && integration

package isolated

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// hostRing and hostCipher are what this machine's kernel answers the calls
// without any filter of xbind's: nil, or an error it may have of its own (a
// module that isn't there, kernel.io_uring_disabled).
func hostRing() error {
	var params [120]byte
	fd, _, e := unix.Syscall(unix.SYS_IO_URING_SETUP, 8, uintptr(unsafe.Pointer(&params)), 0)
	if e != 0 {
		return e
	}
	unix.Close(int(fd))
	return nil
}

func hostCipher() error {
	fd, err := unix.Socket(unix.AF_ALG, unix.SOCK_SEQPACKET, 0)
	if err != nil {
		return err
	}
	unix.Close(fd)
	return nil
}
