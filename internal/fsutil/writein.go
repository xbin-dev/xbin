package fsutil

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/sdk/savefile"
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
	// Check, when set, is asked whether what is there may be replaced: with
	// its Lstat (a link itself, never what it names; nil when nothing is
	// there), the directory WriteIn holds as an os.Root and the name in it
	// to read the file through. It is asked before anything is written,
	// again just before the new file takes the name, and a last time of the
	// file that then came out from under it, by the name that one has by
	// now: only what Check accepted is ever thrown away. Its error stops the
	// write, leaves what was there where it was, and is returned as it is.
	// Without it whatever is there is replaced.
	Check Check
}

// Check is the question WriteInOpts.Check and RemoveIn ask.
type Check func(dir *os.Root, name string, fi os.FileInfo) error

// WriteIn writes data as the file rel (slash-separated, local) beneath
// root, as a write into a tree a sandbox can write must be made: the
// file's directory is reached — and, with Mkdir, made — beneath root with
// no symbolic link on the way (ErrEscapes, or ENOTDIR for a file where a
// directory belongs) and then held open (OpenRootIn), so a directory
// swapped for a link after that check still takes the write in the
// directory that was checked; the data goes to a temporary file beside the
// target (IsTemp's name, which the workspace watcher ignores), created
// exclusively, chmod-ed, written and synced, and then takes the target's
// place (WriteAt) — a link or a FIFO at the target is replaced, never
// followed or opened. A directory at the target is refused (EISDIR). root
// is the trust boundary (it may be reached through links).
func WriteIn(root, rel string, data []byte, opt WriteInOpts) error {
	dir, name, err := splitIn(root, rel, "write")
	if err != nil {
		return err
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
	return WriteAt(r, name, data, opt)
}

// splitIn is rel's directory beneath root ("" for root itself) and its
// name, or ErrEscapes when it names no file beneath root.
func splitIn(root, rel, op string) (dir, name string, err error) {
	clean := path.Clean(strings.TrimPrefix(rel, "/"))
	dir, name = path.Split(clean)
	if name == "" || name == "." || name == ".." || !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "", "", &os.PathError{Op: op, Path: filepath.Join(root, filepath.FromSlash(rel)), Err: ErrEscapes}
	}
	return strings.TrimSuffix(dir, "/"), name, nil
}

// WriteAt is WriteIn of the file name in a directory that is held open
// already (opt.Mkdir says nothing here).
//
// How the new file takes the place of what Check looked at is sdk/savefile's:
// another program may save the file between the look and the rename, and a
// rename over it would throw that save away unseen. So the two files change
// places in one step, what came out is looked at, and when it isn't what
// Check accepted it is put back in one step.
func WriteAt(dir *os.Root, name string, data []byte, opt WriteInOpts) error {
	_, err := savefile.WriteIn(dir, name, bytes.NewReader(data), savefile.Options{Mode: opt.Perm.Perm(), Check: opt.Check.in(dir), At: swapHook})
	return err
}

// RemoveIn removes the file rel beneath root (a link itself, never what it
// names), its directory reached as WriteIn reaches it, when check accepts
// what is there: it is taken away under another name first, looked at
// again, and put back when it is no longer what check accepted. A file that
// isn't there is no error; a directory is refused (EISDIR). check may be nil.
func RemoveIn(root, rel string, check Check) error {
	dir, name, err := splitIn(root, rel, "remove")
	if err != nil {
		return err
	}
	r, err := OpenRootIn(root, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer r.Close()
	return savefile.RemoveIn(r, name, savefile.Options{Check: check.in(r), At: swapHook})
}

// in is c as savefile asks it, of a file in dir.
func (c Check) in(dir *os.Root) savefile.Check {
	if c == nil {
		return nil
	}
	return func(_ savefile.Dir, name string, now os.FileInfo) error { return c(dir, name, now) }
}

// IsTemp reports whether base is the name of WriteIn's temporary file: a
// write under way, or what one that was killed left. It is no file of the
// tree it lies in: the watcher drives nothing by it, and the code view
// doesn't list it.
func IsTemp(base string) bool { return savefile.IsTemp(base) }

// The steps a test can act at (SetSwapHookForTests).
const (
	StepChecked = savefile.StepChecked // what is there was looked at; next, the new file takes its place
	StepSwapped = savefile.StepSwapped // it has taken it; next, what came out is looked at
	StepBack    = savefile.StepBack    // that wasn't what was looked at; next, it is put back
)

var swapHook func(step string)

// SetSwapHookForTests runs at at each step (Step…) of every WriteIn and
// RemoveIn until restore: what another program does at that moment.
func SetSwapHookForTests(at func(step string)) (restore func()) {
	was := swapHook
	swapHook = at
	return func() { swapHook = was }
}
