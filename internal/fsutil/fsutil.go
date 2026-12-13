// Package fsutil holds the durable-write primitive every on-disk store in
// xbind uses. Before it, nine stores did their own tmp-then-rename (none of
// them fsync'd) and three wrote in place — including the uid map, whose
// torn write would have orphaned chowned sqlite files.
package fsutil

import (
	"os"
	"path/filepath"
	"syscall"
)

// WriteFileAtomic writes data to path so that a reader sees either the old
// file or the complete new one, never a torn write, and the bytes are on
// disk before the name is: a temp file in the same directory
// (".<base>.<random>.tmp" — a name the workspace watcher ignores), chmod to
// perm before writing (CreateTemp's 0600 would otherwise tighten a 0644
// file), write, fsync, close, rename, fsync the directory. On any error the
// temp file is removed and the old file is untouched.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	f, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	fail := func(err error) error {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Chmod(perm); err != nil {
		return fail(err)
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// WriteFileInPlace writes data as path keeping the file's inode, for a
// generated file that readers must keep finding at the same inode: the
// terminal read guard (docs/isolation.md) grants reading each
// workspace-root file by its inode when a session starts, so one replaced
// whole (WriteFileAtomic) is unreadable in every session already open. A
// regular file at path — opened without following a symbolic link at the
// name, nor waiting on a FIFO — is truncated, written in one write and
// synced: a reader opening it meanwhile can find it empty or cut short, and
// a crash can leave it so, which the next generation must repair. Anything
// else at path (nothing, a link, a directory, a device) is WriteFileAtomic's
// to create or replace: a link is replaced, never followed.
func WriteFileInPlace(path string, data []byte, perm os.FileMode) error {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return WriteFileAtomic(path, data, perm)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(fd)
		return WriteFileAtomic(path, data, perm)
	}
	_ = syscall.SetNonblock(fd, false)
	f := os.NewFile(uintptr(fd), path)
	err = f.Truncate(0)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// WriteFileAtomicIn is WriteFileAtomic after creating the parent directory
// (0755) — for stores that appear on first write.
func WriteFileAtomicIn(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return WriteFileAtomic(path, data, perm)
}
