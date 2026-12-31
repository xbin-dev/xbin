package resenc

// gocryptfs.go: the Kernel of a running xbind. Which gocryptfs, what it
// understands, how it is started, and what is made ready for it.

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Resolve finds the gocryptfs binary: $XBIN_GOCRYPTFS, a copy bundled next to
// the xbind executable (single-artifact distribution), then $PATH. "" ⇒
// encryption is unavailable: a component using a file-backed resource is
// held (broker/resenc_wire.go), never served plaintext.
func Resolve() string {
	if p := os.Getenv("XBIN_GOCRYPTFS"); p != "" {
		if isExecutable(p) {
			return p
		}
		return ""
	}
	if exe, err := os.Executable(); err == nil {
		if cand := filepath.Join(filepath.Dir(exe), "gocryptfs"); isExecutable(cand) {
			return cand
		}
	}
	if p, err := exec.LookPath("gocryptfs"); err == nil {
		return p
	}
	return ""
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// volumeScryptN is the scrypt cost (log2 N) of a new volume (PD-48; every
// volume's since D415, not only a user partition's): its password is already
// a 256-bit HKDF subkey of the vault DEK, so stretching it buys nothing,
// while the default (16) costs ~0.3 s and 64 MiB on every init and mount.
// Existing volumes keep theirs, which their gocryptfs.conf says.
const volumeScryptN = 10

// mountLimit is how long gocryptfs may take to mount a volume, and to make it
// first where there is none. Then it is ended, and whoever waits for the
// volume gets an error. A variable, for tests.
var mountLimit = 60 * time.Second

// mendLimit is how much longer it may take where the last one left its undo log
// (leftover.go). It puts SQLite's files right then before it mounts, and gives
// itself two minutes for it: a log of some GB is read to its end. One that was
// ended in the middle would begin anew each time, and the volume stay down.
var mendLimit = 2 * time.Minute

// gocryptfs is the Kernel made of the program itself, fusermount and /proc.
type gocryptfs struct {
	root string // the workspace
	bin  string // "" = there is none

	// what the binary understands, read once from its long help: our
	// patched build has -xbin-single-tenant, -xbin-stop-fd, -xbin-event-fd
	// and -xbin-no-undo, a stock or distro gocryptfs none of them
	helpOnce                     sync.Once
	single, stopFD, events, undo bool

	heard func(Event) // what a volume's gocryptfs says of its files goes here (events.go)
}

func (g *gocryptfs) probe() {
	g.helpOnce.Do(func() {
		if g.bin == "" {
			return
		}
		out, _ := exec.Command(g.bin, "-hh").CombinedOutput() // exec-ok: gocryptfs's own help, no workspace input
		g.single = strings.Contains(string(out), "xbin-single-tenant")
		g.stopFD = strings.Contains(string(out), "xbin-stop-fd")
		g.events = strings.Contains(string(out), "xbin-event-fd")
		g.undo = strings.Contains(string(out), "xbin-no-undo")
	})
}

// Mount implements Kernel. The caller has made sure that no gocryptfs serves
// the ciphertext.
func (g *gocryptfs) Mount(v View) (Server, error) {
	g.probe()
	if v.SingleTenant && !g.single {
		return nil, fmt.Errorf("this gocryptfs (%s) lacks -xbin-single-tenant, which container-store resources need — rebuild it (make build / hack/build-gocryptfs.sh), or point XBIN_GOCRYPTFS at the xbin-built binary", g.bin)
	}
	if !v.ReadOnly {
		if err := os.MkdirAll(v.Cipher, 0o700); err != nil {
			return nil, err
		}
		if err := clearUnmade(v.Cipher); err != nil {
			return nil, err
		}
	}
	if err := g.bareFolder(v.Dir); err != nil {
		return nil, err
	}
	end := time.Now().Add(mountLimit)
	if _, err := os.Lstat(filepath.Join(v.Cipher, undoFile)); err == nil {
		end = end.Add(mendLimit)
	}
	if err := g.make(v, end); err != nil {
		return nil, err
	}
	first, err := g.start(v, end)
	if err != nil {
		return g.afterFailure(v, err)
	}
	d := daemonAfter(first, v.Cipher)
	if d == nil || !isMounted(v.Dir) {
		if d != nil {
			d.Forget()
		}
		return g.afterFailure(v, errors.New("gocryptfs said that the view is mounted, and it isn't, or its process can't be found"))
	}
	d.noteView(v.Dir)
	return d, nil
}

// make makes v's volume, by end, where there is none.
func (g *gocryptfs) make(v View, end time.Time) error {
	if _, err := os.Stat(filepath.Join(v.Cipher, confFile)); err == nil || v.ReadOnly {
		return nil
	}
	if _, err := g.run(end, v.Password, nil, "-init", "-q", "-passfile", "/dev/stdin", "-scryptn", strconv.Itoa(volumeScryptN), v.Cipher); err != nil {
		return fmt.Errorf("init: %w", err)
	}
	return nil
}

// errTooLong: gocryptfs was ended because it took longer than mountLimit.
var errTooLong = errors.New("gocryptfs didn't answer in time and was ended")

// run runs gocryptfs with the password on its standard input and extra files
// from descriptor 3 on, and answers its process number. One that isn't
// through by end is ended, along with the daemon it forked.
func (g *gocryptfs) run(end time.Time, pw string, extra []*os.File, args ...string) (pid int, err error) {
	limit := time.Until(end).Round(time.Second)
	cmd := exec.Command(g.bin, args...) // exec-ok: gocryptfs on cipher dirs under data/ — xbind-only, never sandbox-writable
	cmd.Stdin = strings.NewReader(pw)   // -passfile /dev/stdin reads one line
	out, err := outputFile()
	if err != nil {
		return 0, err
	}
	defer out.Close()
	cmd.Stdout, cmd.Stderr = out, out
	cmd.ExtraFiles, cmd.Env = extra, environ(args)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a group of its own, which the daemon leaves once it is mounted
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid = cmd.Process.Pid
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err = <-ended:
	case <-time.After(time.Until(end)):
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		select {
		case <-ended:
		case <-time.After(killGrace): // it is stuck in the kernel; it does nothing any more once it leaves it
		}
		return pid, fmt.Errorf("%w (%v)", errTooLong, limit)
	}
	if err != nil {
		said, _ := io.ReadAll(io.NewSectionReader(out, 0, 64<<10))
		return pid, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(said)))
	}
	return pid, nil
}

// afterFailure is Mount's answer when the mount failed with err: what of it
// may be there is taken away again, and the reason is said in words.
func (g *gocryptfs) afterFailure(v View, err error) (Server, error) {
	out := err.Error()
	if v.SingleTenant && strings.Contains(out, "user_allow_other") {
		// fusermount3 gates -allow_other (implied by single-tenant mode)
		// behind /etc/fuse.conf for non-root; the system installer
		// enables it, user installs need it enabled once by root.
		err = fmt.Errorf("%w — container-store mounts need the line `user_allow_other` in /etc/fuse.conf (root: `echo user_allow_other >> /etc/fuse.conf`)", err)
	}
	if hint := g.mountDeniedHint(out); hint != "" {
		err = fmt.Errorf("%w — %s", err, hint)
	}
	if !errors.Is(err, errTooLong) && !isMounted(v.Dir) {
		return nil, err // it has said itself that it didn't mount
	}
	if uerr := fusermountU(v.Dir, true); uerr != nil && isMounted(v.Dir) {
		slog.Error("resource encryption: a mount that failed is still there", "mount", v.Dir, "err", uerr)
	}
	for _, d := range daemonsOn(v.Cipher) {
		if eerr := d.End(); eerr != nil {
			return d, fmt.Errorf("%w; %w", err, eerr)
		}
		d.Forget()
	}
	return nil, err
}

// bareFolder makes dir, the empty folder that a view is mounted on.
//
// What is mounted there already is no view of the Manager's: an earlier
// xbind left it and the boot couldn't unmount it. It goes, or nothing mounts.
//
// Files in it are plain text. Somebody went by the view's path while the view
// was down (a program that makes its data folder again, a copy that was
// overtaken by a seal), and gocryptfs mounts on no folder that isn't empty.
// They are somebody's, so they are moved aside and never deleted.
func (g *gocryptfs) bareFolder(dir string) error {
	if isMounted(dir) {
		if err := fusermountU(dir, true); err != nil {
			return fmt.Errorf("something is mounted at %s: %w", dir, err)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		return err
	}
	rel, err := filepath.Rel(absPath(g.root), dir)
	if err != nil {
		return err
	}
	rel = strings.ReplaceAll(strings.TrimPrefix(filepath.ToSlash(rel), ".xbin/resenc/"), "/", "+")
	aside := filepath.Join(g.root, ".xbin", "resenc-left", time.Now().Format("20060102-150405.000000")+"-"+rel[max(0, len(rel)-200):]) // (a name has 255 bytes at most)
	if err := os.MkdirAll(filepath.Dir(aside), 0o700); err != nil {
		return err
	}
	if err := os.Rename(dir, aside); err != nil {
		return fmt.Errorf("%s holds files that were written while its volume wasn't mounted, and they can't be moved aside: %w", dir, err)
	}
	slog.Error("resource encryption: files were written, unencrypted, to the folder of a volume that wasn't mounted. They were moved aside: look at them, put what is missing back through the tile, then delete them", "from", dir, "to", aside)
	return os.Mkdir(dir, 0o700)
}

// apparmorProfile is where Ubuntu keeps AppArmor's profile for fusermount3
// (a var so tests can point it elsewhere).
var apparmorProfile = "/etc/apparmor.d/fusermount3"

// mountDeniedHint explains fusermount3's "mount failed: Permission denied"
// on a host whose AppArmor confines fusermount3 (D110): Ubuntu's profile
// allows FUSE mount points only under home dirs, /mnt, /media, /tmp and
// /run/user, so a workspace elsewhere (the installer's /opt/xbin/workspace)
// can't mount encrypted resources — and the tiles using them don't start —
// until a local rule allows its resenc dir. The next mount works then. "" when
// the output isn't that denial or the host has no such profile.
func (g *gocryptfs) mountDeniedHint(out string) string {
	if !strings.Contains(out, "fusermount") || !strings.Contains(out, "mount failed: Permission denied") {
		return ""
	}
	if _, err := os.Stat(apparmorProfile); err != nil {
		return ""
	}
	dir := absPath(filepath.Join(g.root, ".xbin", "resenc"))
	return fmt.Sprintf("AppArmor's fusermount3 profile (%s) most likely refused the mount point: it allows FUSE mounts only under home dirs, /mnt, /media and /tmp. "+
		"Fix: re-run the installer (deploy/install.sh allows this workspace), or as root add "+
		"`mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> \"%s/**/\",` and `umount \"%s/**/\",` "+
		"to /etc/apparmor.d/local/fusermount3 and run `apparmor_parser -r %s` (/docs/resources.md, Encryption at rest)",
		apparmorProfile, dir, dir, apparmorProfile)
}

// The stop pipe (D274): every view's gocryptfs gets its read end as
// -xbin-stop-fd and ignores the stop signal a service manager sends every
// process of xbind's unit at once (systemd's KillMode=control-group). Stock
// gocryptfs unmounts its view on that signal and waits for the sandboxes'
// binds of it to go — but where the unmount is refused, because a file of
// the view is open in xbind's own namespace at that moment (a backup
// reading it), it unmounts lazily and exits, and every backend still
// saving into the view on its own stop signal gets ENOTCONN. With the flag
// xbind ends a view (Exclude, Close) after the backends that use it. The
// write end is xbind's for its whole life, close-on-exec, so no child of
// xbind holds it: its end of file is xbind gone — a crash, a SIGKILL — and
// each view then unmounts as a stock one does on the signal, rather than
// outliving it. A package variable: a Manager's going away never closes it.
var stopPipe struct {
	once sync.Once
	r, w *os.File
	err  error
}

// stopFD is the stop pipe's read end, made on first use.
func stopFD() (*os.File, error) {
	stopPipe.once.Do(func() { stopPipe.r, stopPipe.w, stopPipe.err = os.Pipe() })
	return stopPipe.r, stopPipe.err
}
