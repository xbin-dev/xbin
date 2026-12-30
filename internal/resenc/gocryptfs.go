package resenc

// gocryptfs.go: the program itself: which one, what it understands, how it is
// started.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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
const volumeScryptN = "10"

// apparmorProfile is where Ubuntu keeps AppArmor's profile for fusermount3
// (a var so tests can point it elsewhere).
var apparmorProfile = "/etc/apparmor.d/fusermount3"

// mountDeniedHint explains fusermount3's "mount failed: Permission denied"
// on a host whose AppArmor confines fusermount3 (D110): Ubuntu's profile
// allows FUSE mount points only under home dirs, /mnt, /media, /tmp and
// /run/user, so a workspace elsewhere (the installer's /opt/xbin/workspace)
// can't mount encrypted resources — and the tiles using them stay held —
// until a local rule allows its resenc dir. "" when the output isn't that
// denial or the host has no such profile.
func (m *Manager) mountDeniedHint(out string) string {
	if !strings.Contains(out, "fusermount") || !strings.Contains(out, "mount failed: Permission denied") {
		return ""
	}
	if _, err := os.Stat(apparmorProfile); err != nil {
		return ""
	}
	dir := filepath.Join(m.root, ".xbin", "resenc")
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return fmt.Sprintf("AppArmor's fusermount3 profile (%s) most likely refused the mount point: it allows FUSE mounts only under home dirs, /mnt, /media and /tmp. "+
		"Fix: re-run the installer (deploy/install.sh allows this workspace), or as root add "+
		"`mount fstype=@{fuse_types} options=(nosuid,nodev) options in (ro,rw,noatime,dirsync,nodiratime,noexec,sync) -> \"%s/**/\",` and `umount \"%s/**/\",` "+
		"to /etc/apparmor.d/local/fusermount3, run `apparmor_parser -r %s` and restart xbind (/docs/resources.md, Encryption at rest)",
		apparmorProfile, dir, dir, apparmorProfile)
}

// SupportsSingleTenant reports whether the gocryptfs binary carries the xbin
// single-tenant patch (probed once via its long help text).
func (m *Manager) SupportsSingleTenant() bool {
	m.probeHelp()
	return m.stSupport
}

// supportsStopFD reports whether the gocryptfs binary has -xbin-stop-fd
// (hack/gocryptfs-patches/0003): a view it serves then outlives the service
// manager's stop signal, and ends when xbind unmounts it or is gone.
func (m *Manager) supportsStopFD() bool {
	m.probeHelp()
	return m.stopFlags
}

// probeHelp reads, once, which of xbin's flags the binary understands.
func (m *Manager) probeHelp() {
	m.helpOnce.Do(func() {
		if m.bin == "" {
			return
		}
		out, _ := exec.Command(m.bin, "-hh").CombinedOutput() // exec-ok: gocryptfs's own help, no workspace input
		m.stSupport = strings.Contains(string(out), "xbin-single-tenant")
		m.stopFlags = strings.Contains(string(out), "xbin-stop-fd")
	})
}

// The stop pipe (D274): every view's gocryptfs gets its read end as
// -xbin-stop-fd and ignores the stop signal a service manager sends every
// process of xbind's unit at once (systemd's KillMode=control-group). Stock
// gocryptfs unmounts its view on that signal and waits for the sandboxes'
// binds of it to go — but where the unmount is refused, because a file of
// the view is open in xbind's own namespace at that moment (a backup
// reading it), it unmounts lazily and exits, and every backend still
// saving into the view on its own stop signal gets ENOTCONN. With the flag
// xbind ends a view (Unmount, Close) after the backends that use it. The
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

func (m *Manager) run(pw string, args ...string) error { return m.runWith(pw, nil, args...) }

// runWith is run with extra files inherited from fd 3 on.
func (m *Manager) runWith(pw string, extra []*os.File, args ...string) error {
	cmd := exec.Command(m.bin, args...) // exec-ok: gocryptfs on cipher dirs under data/ — xbind-only, never sandbox-writable
	cmd.Stdin = strings.NewReader(pw)   // -passfile /dev/stdin reads one line
	cmd.ExtraFiles = extra
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
