package tiledelete

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrTaken is a move whose destination is there already: nothing moved.
var ErrTaken = errors.New("its place is taken")

// ErrCrossDevice is a store on another filesystem than its holding root:
// moving it would be a copy, which a delete never does on its request path.
var ErrCrossDevice = errors.New("on another filesystem than its holding root")

// checkRel refuses a workspace-relative path that isn't one: absolute,
// empty, with a "." or ".." segment, a doubled or trailing slash, or a NUL.
func checkRel(rel string) error {
	if rel == "" || strings.ContainsRune(rel, 0) || path.IsAbs(rel) || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return fmt.Errorf("%q is no workspace-relative path", rel)
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%q is no workspace-relative path", rel)
		}
	}
	return nil
}

// checkInside refuses rel unless every directory on the way to it, under
// root, is a real directory (no symbolic link, nothing else): the path
// names a place inside the workspace and no link takes it out. rel itself
// may be anything, or nothing.
func checkInside(root, rel string) error {
	if err := checkRel(rel); err != nil {
		return err
	}
	segs := strings.Split(rel, "/")
	cur := root
	for _, seg := range segs[:len(segs)-1] {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // nothing further down exists either
		}
		if err != nil {
			return err
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			return fmt.Errorf("%s: %s is a link or no directory — a path that leaves the workspace is never moved", rel, strings.TrimPrefix(cur, root+string(filepath.Separator)))
		}
	}
	return nil
}

// under reports whether rel is base or beneath it.
func under(rel, base string) bool { return rel == base || strings.HasPrefix(rel, base+"/") }

// mkdirsIn makes rel and its parents under root (0700), refusing a link on
// the way.
func mkdirsIn(root, rel string) error { return mkdirsMode(root, rel, 0o700) }

// mkdirsMode is mkdirsIn with the mode of the directories it makes.
func mkdirsMode(root, rel string, mode os.FileMode) error {
	if err := checkInside(root, rel+"/x"); err != nil {
		return err
	}
	cur := root
	for _, seg := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, seg)
		err := os.Mkdir(cur, mode)
		if err == nil || errors.Is(err, fs.ErrExist) {
			fi, lerr := os.Lstat(cur)
			if lerr != nil {
				return lerr
			}
			if !fi.IsDir() {
				return fmt.Errorf("%s isn't a directory", strings.TrimPrefix(cur, root+string(filepath.Separator)))
			}
			continue
		}
		return err
	}
	return nil
}

// Mover moves stores of one record between their places and its holding
// roots. Every path it is given is workspace-relative, built by the
// broker from the workspace root and the registry's own keys; it checks
// each again here: inside the workspace, no link on the way, a move into
// the area lands inside one of the record's holding roots and a move out
// leaves from one, never the other way, and never over something there.
type Mover struct {
	Root  string
	Holds []string // the record's holding roots, workspace-relative
}

func (m Mover) held(rel string) bool {
	for _, h := range m.Holds {
		if under(rel, h) && rel != h {
			return true
		}
	}
	return false
}

// In moves the store at from to to, inside a holding root. Nothing at
// from: nothing moves (false). It refuses a from that is itself in the
// area, a to that isn't, either path leaving the workspace, a to that is
// taken, and another filesystem (rename's EXDEV: nothing moved).
func (m Mover) In(from, to string) (bool, error) {
	if m.held(from) || !m.held(to) {
		return false, fmt.Errorf("refusing to move %s to %s: a store goes into its record's holding root, from outside it", from, to)
	}
	return m.rename(from, to, 0o700)
}

// Out moves a held store from (inside a holding root) back to to (outside
// every holding root). Nothing at from: nothing moves (false) — it went
// back already, or never left.
func (m Mover) Out(from, to string) (bool, error) {
	if !m.held(from) || m.held(to) {
		return false, fmt.Errorf("refusing to move %s to %s: a held store goes back to its place, from its record's holding root", from, to)
	}
	// a parent that went meanwhile (apps/, the last of its tiles deleted)
	// is made as a workspace directory is
	return m.rename(from, to, 0o755)
}

func (m Mover) rename(from, to string, mode os.FileMode) (bool, error) {
	for _, rel := range []string{from, to} {
		if err := checkInside(m.Root, rel); err != nil {
			return false, err
		}
	}
	src, dst := filepath.Join(m.Root, filepath.FromSlash(from)), filepath.Join(m.Root, filepath.FromSlash(to))
	if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if _, err := os.Lstat(dst); err == nil {
		return false, fmt.Errorf("%s: %w", to, ErrTaken)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := mkdirsMode(m.Root, path.Dir(to), mode); err != nil {
		return false, err
	}
	// The checks above say what is wrong in words; they cannot hold: a
	// tile's tree and its parents are written by sandboxes, which could
	// put a link where a directory was between a check and the rename.
	// So the rename itself is made between the two parent directories as
	// they were OPENED — each reached from the workspace root with no link
	// on the way, then held — and never over something there
	// (renameBeneath). Whatever a path names by then, what moves is the
	// entry of the directory that was checked, into the directory that
	// was checked.
	err := renameBeneath(m.Root, from, to)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return false, nil // it went between the look and the move: nothing moved
	case errors.Is(err, fs.ErrExist):
		return false, fmt.Errorf("%s: %w", to, ErrTaken)
	case errors.Is(err, syscall.EXDEV):
		return false, fmt.Errorf("%s: %w", from, ErrCrossDevice)
	default:
		return false, err
	}
	syncDir(filepath.Dir(dst))
	syncDir(filepath.Dir(src))
	return true, nil
}

// testBeforeRename, when set, runs after the two parent directories are
// held open and before the rename (a test's place to swap a path).
var testBeforeRename func()

// syncDir makes a rename in dir durable (best effort).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// Device is the filesystem device rel's nearest existing directory lives
// on (rel itself when it is one): what a rename between two places needs
// to share. ok false: nothing of it could be read.
func Device(root, rel string) (dev uint64, ok bool) {
	if checkRel(rel) != nil {
		return 0, false
	}
	p := filepath.Join(root, filepath.FromSlash(rel))
	for {
		var st syscall.Stat_t
		if err := syscall.Lstat(p, &st); err == nil {
			if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
				return uint64(st.Dev), true
			}
		}
		if p == root || len(p) <= len(root) {
			break
		}
		p = filepath.Dir(p)
	}
	var st syscall.Stat_t
	if err := syscall.Lstat(root, &st); err != nil {
		return 0, false
	}
	return uint64(st.Dev), true
}

// openNoFollow opens a regular file without following a link at its name.
func openNoFollow(p string) (*os.File, error) {
	fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, fs.ErrNotExist
		}
		return nil, err
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("%s is no regular file", p)
	}
	_ = syscall.SetNonblock(fd, false)
	return os.NewFile(uintptr(fd), p), nil
}

type limitReader struct {
	r io.Reader
	n int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errors.New("too large")
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	return n, err
}
