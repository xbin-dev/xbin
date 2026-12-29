// Package fsutil holds the durable-write primitive every on-disk store in
// xbind uses. Before it, nine stores did their own tmp-then-rename (none of
// them fsync'd) and three wrote in place — including the uid map, whose
// torn write would have orphaned chowned sqlite files.
package fsutil

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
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
// file that readers must keep finding at the same inode: the terminal read
// guard (docs/isolation.md) grants reading each workspace-root file by its
// inode when a session starts, so one replaced whole (WriteFileAtomic) is
// unreadable in every session already open. A regular file at path —
// opened without following a symbolic link at the name, nor waiting on a
// FIFO — gets data in one write from offset 0, padded with newlines to the
// file's old length when data is shorter, is then cut to data's length and
// synced: never truncated first, so a reader finds the old content, or the
// new one followed by blank lines, except inside that one write, where it
// can find a mix of both. A crash can leave such a mix (or zeros past the
// old length) on disk: only a file whose next generation repairs that, or
// one written through a journal (registry wsfile.go), may be written so.
// Anything else at path (nothing, a link, a directory, a device) is
// WriteFileAtomic's to create or replace: a link is replaced, never
// followed.
func WriteFileInPlace(path string, data []byte, perm os.FileMode) error {
	_, err := writeInPlace(path, data, perm, nil)
	return err
}

// RewriteFileInPlace is WriteFileInPlace while the file still holds was;
// changed, and nothing written, when it doesn't or is gone. The file that was
// looked at is the one that is written: one renamed over the path meanwhile
// stays as it is. A program that comes to open this one waits until it is
// written (a lease), and one that has it open for writing already is waited
// for, a moment. Where the file can't be leased, or somebody reads it just
// then, a save made in it between the look and the write is lost.
func RewriteFileInPlace(path string, was, data []byte, perm os.FileMode) (changed bool, err error) {
	for wait := 0; ; wait++ {
		busy := false
		changed, err = writeInPlace(path, data, perm, func(f *os.File, size int64) (bool, error) {
			if !leaseAlone(f) && wait < rewriteWaits { // (until f is closed)
				busy = true
				return false, nil
			}
			b, err := io.ReadAll(io.NewSectionReader(f, 0, size+1))
			return bytes.Equal(b, was), err
		})
		switch {
		case !busy:
			return changed, err
		case openForWriting(path):
			if rewriteWait != nil {
				rewriteWait()
			}
			time.Sleep(time.Millisecond << wait)
		default:
			wait = rewriteWaits // somebody reads it, or it can't be leased: without
		}
	}
}

// rewriteWaits is how many times RewriteFileInPlace waits for a program that has
// the file open for writing, 1 ms and then twice as long each time: 63 ms in
// all. One that keeps it open longer doesn't keep the file from being written.
const rewriteWaits = 6

// rewriteWait (tests) runs before each of these waits.
var rewriteWait func()

// writeInPlace writes data as path keeping its inode, when same (nil: always)
// says so of the file, open for reading too.
func writeInPlace(path string, data []byte, perm os.FileMode, same func(f *os.File, size int64) (bool, error)) (changed bool, err error) {
	how := syscall.O_WRONLY
	if same != nil {
		how = syscall.O_RDWR
	}
	fd, err := syscall.Open(path, how|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		if same != nil && errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		return false, WriteFileAtomic(path, data, perm)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(fd)
		return false, WriteFileAtomic(path, data, perm)
	}
	_ = syscall.SetNonblock(fd, false)
	f := os.NewFile(uintptr(fd), path)
	if same != nil {
		if ok, err := same(f, st.Size); !ok || err != nil {
			_ = f.Close()
			return err == nil, err
		}
	}
	buf := data
	if pad := st.Size - int64(len(data)); pad > 0 {
		buf = make([]byte, st.Size)
		copy(buf, data)
		for i := len(data); i < len(buf); i++ {
			buf[i] = '\n'
		}
	}
	_, err = f.WriteAt(buf, 0)
	if err == nil && len(buf) > len(data) {
		err = f.Truncate(int64(len(data)))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return false, err
}

// WriteFileAtomicIn is WriteFileAtomic after creating the parent directory
// (0755) — for stores that appear on first write.
func WriteFileAtomicIn(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return WriteFileAtomic(path, data, perm)
}
