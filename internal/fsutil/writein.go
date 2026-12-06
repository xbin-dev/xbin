package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// WriteInOpts says how WriteIn writes.
type WriteInOpts struct {
	// Perm is a new file's mode; an existing regular file keeps its own
	// permission bits (never setuid, setgid or sticky: Perm has none).
	Perm os.FileMode
	// Mkdir makes the file's missing parent directories (0755) beneath
	// root, never through a link (MkdirAllIn). Without it a missing parent
	// fails the write (os.ErrNotExist) and nothing is made.
	Mkdir bool
	// Check, when set, is asked before anything is written, with what is at
	// the file's name now as the directory WriteIn holds sees it: its Lstat
	// (a link itself, never what it names; nil when nothing is there), the
	// directory as an os.Root and the name in it, to read the file through.
	// Its error stops the write and is returned as it is.
	Check func(dir *os.Root, name string, fi os.FileInfo) error
}

// WriteIn writes data as the file rel (slash-separated, local) beneath
// root, as a write into a tree a sandbox can write must be made: the
// file's directory is reached — and, with Mkdir, made — beneath root with
// no symbolic link on the way (ErrEscapes, or ENOTDIR for a file where a
// directory belongs) and then held open (OpenRootIn), so a directory
// swapped for a link after that check still takes the write in the
// directory that was checked; the data goes to a temporary file beside the
// target (".<name>.<random>.tmp", a name the workspace watcher ignores),
// created exclusively, chmod-ed, written, synced and renamed over the
// target — a link or a FIFO at the target is replaced, never followed or
// opened. A directory at the target is refused (EISDIR). root is the trust
// boundary (it may be reached through links).
func WriteIn(root, rel string, data []byte, opt WriteInOpts) error {
	clean := path.Clean(strings.TrimPrefix(rel, "/"))
	dir, name := path.Split(clean)
	dir = strings.TrimSuffix(dir, "/")
	if name == "" || name == "." || name == ".." || !filepath.IsLocal(filepath.FromSlash(clean)) {
		return &os.PathError{Op: "write", Path: filepath.Join(root, filepath.FromSlash(rel)), Err: ErrEscapes}
	}
	if opt.Mkdir && dir != "" {
		if err := MkdirAllIn(root, filepath.FromSlash(dir), 0o755); err != nil {
			return err
		}
	}
	r, err := OpenRootIn(root, dir)
	if err != nil {
		return err
	}
	defer r.Close()
	perm := opt.Perm.Perm()
	fi, err := r.Lstat(name)
	switch {
	case err == nil && fi.IsDir():
		return &os.PathError{Op: "write", Path: filepath.Join(root, filepath.FromSlash(clean)), Err: syscall.EISDIR}
	case err == nil && fi.Mode().IsRegular():
		perm = fi.Mode().Perm()
	case err != nil && !os.IsNotExist(err):
		return err
	case err != nil:
		fi = nil
	}
	if opt.Check != nil {
		if err := opt.Check(r, name, fi); err != nil {
			return err
		}
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := "." + name + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	werr := f.Chmod(perm) // the umask doesn't decide it
	if werr == nil {
		_, werr = f.Write(data)
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = r.Rename(tmp, name)
	}
	if werr != nil {
		_ = r.Remove(tmp)
		return werr
	}
	if d, err := r.Open("."); err == nil { // the rename on disk, too
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
