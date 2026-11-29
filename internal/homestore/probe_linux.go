//go:build linux

package homestore

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// exerciseClone does, through a detached clone of a home's overlay, what
// a session does first: make a directory, write a file, rename it, read
// it back, remove both. The clone is the probe's own throwaway volume —
// xbind never works in a person's home this way.
func exerciseClone(clone *os.File) error {
	at := int(clone.Fd())
	const dir, a, b = "probe.d", "probe.d/a", "probe.d/b"
	body := []byte("xbind's availability probe\n")
	if err := unix.Mkdirat(at, dir, 0o700); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	fd, err := unix.Openat(at, a, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	f := os.NewFile(uintptr(fd), a)
	_, err = f.Write(body)
	if serr := f.Sync(); err == nil {
		err = serr
	}
	f.Close()
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}
	// removes-ok: the probe's own file, inside the probe's throwaway volume
	if err := unix.Renameat(at, a, at, b); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	fd, err = unix.Openat(at, b, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	f = os.NewFile(uintptr(fd), b)
	got := make([]byte, len(body)+1)
	n, _ := f.Read(got)
	f.Close()
	if !bytes.Equal(got[:n], body) {
		return errors.New("a file read back is not what was written")
	}
	// removes-ok: the probe's own file, inside the probe's throwaway volume
	if err := unix.Unlinkat(at, b, 0); err != nil {
		return fmt.Errorf("unlink: %w", err)
	}
	// removes-ok: the probe's own directory, inside the probe's throwaway volume
	if err := unix.Unlinkat(at, dir, unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("rmdir: %w", err)
	}
	return nil
}

// syncfs puts the filesystem f is on to disk (syncfs(2)).
func syncfs(f *os.File) error { return unix.Syncfs(int(f.Fd())) }
