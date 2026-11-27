package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
)

// The base directory: where a launch puts the two things it has to make
// on the host — the spec file its init reads, and the directory the init
// mounts its private tmpfs on (privateBase), which is there only until the
// init has pivoted. xbind names one that nobody else can write, 0700,
// beside its run directory (boot: runner.LaunchDirs — /run/xbin/… under
// systemd, $XDG_RUNTIME_DIR/… for a user's install), so that no other
// local user can make, guess or race anything in it. It is never under
// the workspace: a terminal binds the workspace recursively, and an
// init's private tmpfs must not ride into a sandbox with it. A program that names
// none — the tests, a tool run by hand — uses the temp directory, where
// both still get names nobody knows beforehand and modes nobody else can
// open.
var baseDir struct {
	sync.RWMutex
	dir string
	// lock is the base directory itself, open and flocked for as long as
	// this process uses it (lockBaseDir): SHARED by every process that
	// launches from it, EXCLUSIVE only for the moment of a sweep.
	lock *os.File
}

// What a launch leaves in the base directory when xbind, or an init, is
// killed at the wrong moment: a spec file (os.CreateTemp's name) or an
// empty mount-point directory (os.MkdirTemp's). The sweep takes exactly
// these names.
var (
	baseSpecName  = regexp.MustCompile(`^bx-spec-[0-9]+\.json$`)
	baseMountName = regexp.MustCompile(`^bx(root|hold)\.[0-9]+$`)
)

// SetBaseDir names the base directory: it is made if missing (it and its
// parent; what is above them has to be there), must be a
// real directory of this user's (never a link), is held to mode 0700, and
// is swept of what an earlier run left (sweepBaseDir). Call it once,
// before the first launch. On an error nothing is set and launches keep
// using the temp directory.
//
// The sweep and other processes. Two xbinds can share one base directory
// (the same workspace started twice; a tool beside the daemon), and one
// process's "leftover" is then the other's LIVE launch: rmdir of a mount
// point that is mounted in another process's namespace succeeds, and the
// kernel detaches the tmpfs there — under an init that is building its
// root on it. So every process that uses the directory holds a shared
// lock on it for its whole life, and a sweep needs the exclusive one:
// it runs only when NO other process is using the directory. A process
// that finds it in use takes its shared lock, does not sweep, and says
// so; what is left is swept by the next start that finds itself alone.
func SetBaseDir(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	// It and its parent are this user's, no link, and the parent is one
	// only this user writes: nobody else put them there, and nobody else
	// can move the directory away and put another in its place. Each is
	// made with Mkdir — which follows no link at its last name — and
	// checked before the next: a link planted where the parent goes has
	// nothing made behind it, and nothing is made under a parent that is
	// then refused.
	for _, d := range []string{filepath.Dir(abs), abs} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		fi, err := os.Lstat(d)
		switch {
		case err != nil:
			return err
		case !fi.IsDir():
			return fmt.Errorf("%s is not a directory", d)
		case !ownedByUs(fi):
			return fmt.Errorf("%s belongs to another user", d)
		case d != abs && fi.Mode().Perm()&0o022 != 0:
			return fmt.Errorf("%s can be written by other users (mode %o)", d, fi.Mode().Perm())
		}
	}
	if err := os.Chmod(abs, 0o700); err != nil {
		return err
	}
	baseDir.Lock()
	defer baseDir.Unlock()
	if baseDir.lock != nil { // (a second call: this process's own earlier lock would be "another user" of it)
		baseDir.lock.Close()
		baseDir.lock, baseDir.dir = nil, ""
	}
	lock, alone, err := lockBaseDir(abs)
	if err != nil {
		return err
	}
	if alone {
		sweepBaseDir(abs)
		if err := shareBaseDir(lock); err != nil {
			lock.Close()
			return err
		}
	} else {
		slog.Info("sandboxes: another process is using the launch directory — what an earlier run left in it is not swept by this one", "dir", abs)
	}
	baseDir.dir, baseDir.lock = abs, lock
	return nil
}

// launchBaseDir is the base directory a launch uses ("" = the temp directory).
func launchBaseDir() string {
	baseDir.RLock()
	defer baseDir.RUnlock()
	return baseDir.dir
}

// baseDirGone reports an error that says the base directory itself is no
// longer there to be used (not one any directory would give: too many
// open files, a full disk).
func baseDirGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.EROFS)
}

// baseDirLost notes, once per loss, that a launch could not use the base
// directory and used the temp directory instead: a runtime directory can
// go while xbind runs ($XDG_RUNTIME_DIR, when the user's last login
// session ends), and a sandbox that will not start for that would be a
// terminal broken by a tidy-up. In the temp directory both things a launch
// makes still have names nobody knows beforehand and modes nobody else
// can open.
func baseDirLost(dir string, err error) {
	baseDir.Lock()
	lost := baseDir.dir == dir
	if lost {
		baseDir.dir = ""
		if baseDir.lock != nil {
			baseDir.lock.Close()
			baseDir.lock = nil
		}
	}
	baseDir.Unlock()
	if lost {
		slog.Warn("sandboxes: their private launch directory is gone — launches use the temp directory from here on", "dir", dir, "err", err)
	}
}

// sweepBaseDir removes what an earlier run left in the base directory,
// and nothing else: an entry is taken only when its name is exactly one a
// launch makes, it is what a launch makes under that name — a regular
// file for a spec, a directory for a mount point — and it is this user's.
// A directory goes by rmdir, which takes an empty one only. The directory
// is xbind's own and holds nothing but these; a name that is not a
// launch's stays whatever it is. The caller holds the directory's
// exclusive lock (SetBaseDir): no other process has a launch under way
// in it.
func sweepBaseDir(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		name := e.Name()
		fi, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !ownedByUs(fi) {
			continue
		}
		switch {
		case baseSpecName.MatchString(name) && fi.Mode().IsRegular():
		case baseMountName.MatchString(name) && fi.IsDir():
		default:
			continue
		}
		// (os.Remove is unlink for the file and rmdir for the directory:
		// never a tree)
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("sandbox: a launch's leftover could not be removed", "path", filepath.Join(dir, name), "err", err)
		}
	}
}
