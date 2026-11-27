//go:build unix

package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// baseLockWait is how long a process waits for its shared lock while
// another one sweeps (an exclusive lock held for a directory listing and
// a few rmdirs).
var baseLockWait = 3 * time.Second

// lockBaseDir opens dir and locks it for this process: exclusively when
// no other process holds it (alone: the caller may sweep, then shares it
// — shareBaseDir), shared otherwise. The lock is flock's, on the
// directory itself: it lives as long as the returned file is open and
// goes with the process, however it dies.
func lockBaseDir(dir string) (lock *os.File, alone bool, err error) {
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, false, &os.PathError{Op: "open", Path: dir, Err: err}
	}
	lock = os.NewFile(uintptr(fd), dir)
	if err := flockRetry(fd, syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		return lock, true, nil
	} else if !errors.Is(err, syscall.EWOULDBLOCK) {
		lock.Close()
		return nil, false, fmt.Errorf("lock %s: %w", dir, err)
	}
	// in use: share it — waiting out a process that is sweeping right now
	deadline := time.Now().Add(baseLockWait)
	for {
		err := flockRetry(fd, syscall.LOCK_SH|syscall.LOCK_NB)
		if err == nil {
			return lock, false, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			lock.Close()
			return nil, false, fmt.Errorf("lock %s: another process holds it exclusively (%w)", dir, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// shareBaseDir turns the exclusive lock of a process that has swept into
// the shared one every user of the directory holds.
// (flock does not convert in one step: between letting go and taking
// again another process may get the exclusive lock for its own sweep —
// of a directory in which this process has launched nothing yet. It is
// waited out, with a bound.)
func shareBaseDir(lock *os.File) error {
	deadline := time.Now().Add(baseLockWait)
	for {
		err := flockRetry(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			return fmt.Errorf("lock %s: %w", lock.Name(), err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func flockRetry(fd, how int) error {
	for {
		if err := syscall.Flock(fd, how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// ownedByUs reports whether fi belongs to this process's user.
func ownedByUs(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
