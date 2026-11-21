//go:build linux

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The init's side of a STACK (hold_linux.go's header, "The stack"; D254):
// a gocryptfs volume the hold mounts for itself and the named overlays
// inside it.

// The stack's paths in the hold's root, after the pivot.
const (
	holdCipherDir = "/c"   // the cipher directory
	holdVolumeDir = "/v"   // the volume
	holdEmptyDir  = "/e"   // the lower of an overlay without one
	holdMountsDir = "/m/o" // the overlays, by name
	holdLowersDir = "/m/l" // the read-only binds of their lowers, by name
)

// volumeScryptN is the scrypt cost (log2 N) a new volume is created with:
// its password is a 256-bit subkey of the vault's key already, so
// stretching it buys nothing (resenc's partitionScryptN, for the same
// reason).
const volumeScryptN = "10"

// holdStack builds a stack's world, pivots into it and brings the stack up:
// gocryptfs on the volume, then the spec's overlays. For the run that
// creates a volume (HoldVolume.Init) it runs `gocryptfs -init` instead and
// answers nil.
func holdStack(s *Spec) (*holdState, error) {
	v := s.Hold.Volume
	if v.KeyFD <= 0 {
		return nil, errors.New("the volume's key was not handed over")
	}
	key := os.NewFile(uintptr(v.KeyFD), "volume-key")
	defer key.Close()
	// The hold hands a home's key to gocryptfs, which keeps it: no core
	// file of this process, nor (RLIMIT_CORE is inherited; gocryptfs makes
	// itself non-dumpable too) of that one.
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}); err != nil {
		return nil, must(err, "switch core dumps off")
	}
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return nil, must(err, "switch core dumps off")
	}
	// Detach mount propagation so nothing we do leaks to the host.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return nil, must(err, "make-rprivate /")
	}
	base := filepath.Join(os.TempDir(), fmt.Sprintf("bxhold.%d", os.Getpid()))
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, must(err, "mkdir base")
	}
	if err := unix.Mount("tmpfs", base, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755,size=1m"); err != nil {
		return nil, must(err, "mount base tmpfs")
	}
	root := filepath.Join(base, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		return nil, must(err, "mkdir "+root)
	}
	const tflags = unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC
	if err := unix.Mount("tmpfs", root, "tmpfs", tflags, "mode=0555,size=64k"); err != nil {
		return nil, must(err, "mount the hold's root")
	}
	in := func(p string) string { return filepath.Join(root, p) }
	for _, d := range []string{"proc", "old", "dev", holdCipherDir, holdVolumeDir, holdEmptyDir, "m"} {
		if err := os.Mkdir(in(d), 0o555); err != nil {
			return nil, must(err, "mkdir "+d)
		}
	}
	// /dev/null, the host's node: gocryptfs opens it before anything else
	// (and exits where it cannot), and os/exec gives it to a child as stdin
	if err := os.WriteFile(in("dev/null"), nil, 0o444); err != nil {
		return nil, must(err, "make /dev/null's mount point")
	}
	if err := unix.Mount("/dev/null", in("dev/null"), "", unix.MS_BIND, ""); err != nil {
		return nil, must(err, "bind /dev/null")
	}
	if err := unix.Mount("proc", in("proc"), "proc", tflags, ""); err != nil {
		return nil, must(err, "mount the hold's /proc")
	}
	if err := unix.Mount("tmpfs", in("m"), "tmpfs", tflags, "mode=0700,size=64k"); err != nil {
		return nil, must(err, "mount the overlays' directory")
	}
	for _, d := range []string{holdMountsDir, holdLowersDir} {
		if err := os.Mkdir(in(d), 0o700); err != nil {
			return nil, must(err, "mkdir "+d)
		}
	}
	// The ciphertext: the one thing of the host's this hold keeps. A
	// directory that is not there fails here — never a new, empty volume
	// in its place.
	if fi, err := os.Lstat(v.Cipher); err != nil || !fi.IsDir() {
		if err == nil {
			err = errors.New("not a directory")
		}
		return nil, must(err, "the volume's cipher directory")
	}
	if err := unix.Mount(v.Cipher, in(holdCipherDir), "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return nil, must(err, "bind the volume's cipher directory")
	}
	bin, err := os.Open(v.Bin)
	if err != nil {
		return nil, must(err, "open gocryptfs")
	}
	defer bin.Close()
	var dev *os.File
	if !v.Init {
		// The FUSE mount is OURS: made here, on a /dev/fuse we opened,
		// without allow_other (the header says why). gocryptfs only
		// serves it.
		if dev, err = os.OpenFile("/dev/fuse", os.O_RDWR, 0); err != nil {
			return nil, must(err, "open /dev/fuse")
		}
		defer dev.Close() // gocryptfs holds its own: its death then aborts the connection
		data := fmt.Sprintf("fd=%d,rootmode=40000,user_id=0,group_id=0,default_permissions", dev.Fd())
		if err := unix.Mount("gocryptfs", in(holdVolumeDir), "fuse.gocryptfs", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOATIME, data); err != nil {
			return nil, must(err, "mount fuse")
		}
	}
	// leave the host's tree: the hold — and gocryptfs, started from here —
	// keep a root that holds /proc, the ciphertext, the volume and its
	// overlays, and nothing else
	if err := unix.Mount("", root, "", unix.MS_REMOUNT|unix.MS_RDONLY|tflags, ""); err != nil {
		return nil, must(err, "remount the hold's root read-only")
	}
	if err := unix.PivotRoot(root, in("old")); err != nil {
		return nil, must(err, "pivot_root")
	}
	if err := unix.Chdir("/"); err != nil {
		return nil, must(err, "chdir /")
	}
	if err := unix.Unmount("/old", unix.MNT_DETACH); err != nil {
		return nil, must(err, "detach the host's tree")
	}
	if v.Init {
		return nil, holdInitVolume(bin, key)
	}
	gc, err := holdGocryptfs(s, bin, dev, key)
	if err != nil {
		return nil, err
	}
	vfd, err := unix.Open(holdVolumeDir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, must(err, "open the volume")
	}
	st := &holdState{main: -1, server: gc, vol: vfd, overlays: map[string]*heldOverlay{}}
	for _, o := range s.Hold.Overlays {
		if err := st.mountOverlay(o); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// gocryptfsCmd is gocryptfs started from the hold's root: the binary is an
// open file (the host's tree is gone), run through /proc/self/fd; files
// become fds 3, 4, … in it. Its environment is empty — xbind's own may
// hold the vault's passphrase (auto-unseal).
func gocryptfsCmd(bin *os.File, files []*os.File, args ...string) *exec.Cmd {
	gc := exec.Command("/proc/self/fd/3", args...)
	gc.Args[0] = "gocryptfs"
	gc.ExtraFiles = append([]*os.File{bin}, files...)
	gc.Env = []string{"PATH=/"}
	gc.Dir = "/"
	gc.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return gc
}

// holdInitVolume creates the volume: gocryptfs -init on the cipher
// directory, the password read from key.
func holdInitVolume(bin, key *os.File) error {
	gc := gocryptfsCmd(bin, []*os.File{key},
		"-init", "-q", "-xbin-fuse-fd", "-scryptn", volumeScryptN, "-passfile", "/proc/self/fd/4", holdCipherDir)
	out, err := gc.CombinedOutput()
	if err != nil {
		return fmt.Errorf("gocryptfs -init: %v: %s", err, tailOf(out))
	}
	return nil
}

// tailOf is the end of a helper's output, for an error.
func tailOf(b []byte) string {
	if len(b) > fuseOutputMax {
		b = b[len(b)-fuseOutputMax:]
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return s
	}
	return "(no output)"
}

// outputTail keeps the last bytes a helper wrote, whatever it goes on to
// write: gocryptfs logs for as long as it runs (a damaged block, an opcode
// it does not implement), and that must not pile up in the hold.
type outputTail struct {
	mu sync.Mutex
	b  []byte
}

func (o *outputTail) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.b = append(o.b, p...)
	if len(o.b) > fuseOutputMax {
		o.b = append(o.b[:0], o.b[len(o.b)-fuseOutputMax:]...)
	}
	return len(p), nil
}

func (o *outputTail) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return tailOf(o.b)
}

// holdGocryptfs starts gocryptfs on the FUSE mount the init made, in the
// foreground: our child, so its exit is ours to see. It returns once the
// volume answers. The password is on key, which gocryptfs opens by fd
// (-passfile): it is never in an argument, the environment, or a file.
//
// -xbin-fuse-fd is passed always: a gocryptfs without the mode exits on
// the unknown flag instead of mounting a filesystem of its own
// (hack/gocryptfs-patches/0002). -allow_other mounts nothing here; with an
// inherited fd it only makes gocryptfs create files as the calling uid, so
// a session's other uids own what they write. It is left out where the
// hold maps a single uid: there is no other uid to preserve, and
// gocryptfs's setgroups before every create is denied there.
func holdGocryptfs(s *Spec, bin, dev, key *os.File) (*exec.Cmd, error) {
	args := []string{"-fg", "-q", "-nosyslog", "-xbin-fuse-fd"}
	if holdManyUIDs() {
		args = append(args, "-allow_other")
	}
	args = append(args, "-passfile", "/proc/self/fd/5", holdCipherDir, "/dev/fd/4")
	gc := gocryptfsCmd(bin, []*os.File{dev, key}, args...)
	out := &outputTail{}
	gc.Stdout, gc.Stderr = out, out // (a pipe each, drained by os/exec for as long as it runs)
	if err := gc.Start(); err != nil {
		return nil, must(err, "start gocryptfs")
	}
	dev.Close()
	key.Close()
	pid := gc.Process.Pid
	// statfs is answered by gocryptfs: it waits until it serves, and fails
	// once it is dead (the connection is aborted) or killed below
	late := make(chan struct{})
	watchdog := time.AfterFunc(fuseMountWait, func() { close(late); _ = gc.Process.Kill() })
	defer watchdog.Stop()
	var st unix.Statfs_t
	err := unix.Statfs(holdVolumeDir, &st)
	for errors.Is(err, unix.EINTR) {
		err = unix.Statfs(holdVolumeDir, &st)
	}
	if err == nil && st.Type == fuseMagic && !childExited(pid) {
		dbg(s.Debug, "hold: gocryptfs pid %d serves the volume (args %v)", pid, args)
		return gc, nil
	}
	_ = gc.Process.Kill()
	_ = gc.Wait()
	select {
	case <-late:
		return nil, fmt.Errorf("gocryptfs: no answer after %s: %s", fuseMountWait, out)
	default:
	}
	return nil, fmt.Errorf("gocryptfs: it exited before serving the volume: %s", out)
}

// holdManyUIDs reports whether this user namespace maps more than one uid
// (the sub-uid range mode): only then is there another owner to preserve.
func holdManyUIDs() bool {
	b, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return false
	}
	var total int64
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(line); len(f) == 3 {
			n, _ := strconv.ParseInt(f[2], 10, 64)
			total += n
		}
	}
	return total > 1
}

// holdDir opens the directory rel inside the volume (vfd) without
// following a symlink anywhere on the way, making it — and its parents,
// mode 0700 — with mode where it is missing and create says so. What a
// session writes is inside an overlay's upper; the path to an upper is
// the hold's own, and a link found on it is refused, never followed.
func holdDir(vfd int, rel string, mode uint32, create bool) (int, error) {
	if !holdPath(rel) {
		return -1, fmt.Errorf("%q is not a plain path inside the volume", rel)
	}
	dir, err := unix.Dup(vfd)
	if err != nil {
		return -1, err
	}
	unix.CloseOnExec(dir)
	segs := strings.Split(rel, "/")
	for i, c := range segs {
		if create {
			m := uint32(0o700)
			if i == len(segs)-1 {
				m = mode
			}
			if err := unix.Mkdirat(dir, c, m); err != nil && !errors.Is(err, unix.EEXIST) {
				unix.Close(dir)
				return -1, must(err, "mkdir "+strings.Join(segs[:i+1], "/")+" in the volume")
			}
		}
		next, err := openNoFollow(dir, c, unix.O_PATH|unix.O_DIRECTORY)
		unix.Close(dir)
		switch {
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV), errors.Is(err, unix.ENOTDIR):
			return -1, fmt.Errorf("%s in the volume is not a directory of its own (a link, or a file)", strings.Join(segs[:i+1], "/"))
		case err != nil:
			return -1, must(err, strings.Join(segs[:i+1], "/")+" in the volume")
		}
		dir = next
	}
	return dir, nil
}

// mountOverlay mounts one named overlay of the stack: the kernel's, user
// xattrs, upper and work inside the volume, the lower an empty directory
// or a read-only bind of a directory inside the volume. Its directories
// are named to the kernel through the fds this opened, never by a path
// resolved again.
func (st *holdState) mountOverlay(o HoldOverlay) (err error) {
	if err := o.Check(); err != nil {
		return err
	}
	if st.overlays[o.Name] != nil {
		return fmt.Errorf("overlay %s is already mounted", o.Name)
	}
	// two overlays over one upper are unsafe (the header): never mounted
	for _, h := range st.overlays {
		for _, a := range []string{o.Upper, o.Work} {
			for _, b := range []string{h.spec.Upper, h.spec.Work} {
				if within(a, b) || within(b, a) {
					return fmt.Errorf("overlay %s would share a directory with overlay %s", o.Name, h.spec.Name)
				}
			}
		}
	}
	mode := o.Mode
	if mode == 0 {
		mode = 0o700
	}
	// the lower first: it must be there, and an overlay that cannot be
	// mounted for the lack of it makes nothing in the volume
	lfd := -1
	if o.Lower != "" {
		if lfd, err = holdDir(st.vol, o.Lower, 0, false); err != nil {
			return err
		}
		defer unix.Close(lfd)
	}
	upper, err := holdDir(st.vol, o.Upper, mode, true)
	if err != nil {
		return err
	}
	defer unix.Close(upper)
	work, err := holdDir(st.vol, o.Work, 0o700, true)
	if err != nil {
		return err
	}
	defer unix.Close(work)
	mp, lmp := filepath.Join(holdMountsDir, o.Name), filepath.Join(holdLowersDir, o.Name)
	lower := holdEmptyDir
	if o.Lower != "" {
		if err := os.Mkdir(lmp, 0o700); err != nil {
			return must(err, "mkdir "+lmp)
		}
		// the lower read-only here, whatever the overlay does with it
		if err := unix.Mount(fdPath(lfd), lmp, "", unix.MS_BIND, ""); err != nil {
			_ = os.Remove(lmp)
			return must(err, "bind overlay "+o.Name+"'s lower")
		}
		defer func() {
			if err != nil {
				_ = unix.Unmount(lmp, unix.MNT_DETACH)
				_ = os.Remove(lmp)
			}
		}()
		if err := remountRO(lmp); err != nil {
			return must(err, "remount overlay "+o.Name+"'s lower read-only")
		}
		lower = lmp
	}
	if err := os.Mkdir(mp, 0o700); err != nil {
		return must(err, "mkdir "+mp)
	}
	opt := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", lower, fdPath(upper), fdPath(work))
	if err := holdKernel(mp, opt); err != nil {
		_ = os.Remove(mp)
		return fmt.Errorf("overlay %s: %w", o.Name, err)
	}
	fd, err := unix.Open(mp, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Unmount(mp, unix.MNT_DETACH)
		_ = os.Remove(mp)
		return must(err, "open overlay "+o.Name)
	}
	st.overlays[o.Name] = &heldOverlay{spec: o, fd: fd}
	return nil
}

// dropOverlay unmounts a named overlay in the hold. What it wrote stays in
// the volume.
func (st *holdState) dropOverlay(name string) error {
	o := st.overlays[name]
	if o == nil {
		return fmt.Errorf("this hold has no overlay %q", name)
	}
	delete(st.overlays, name)
	unix.Close(o.fd)
	mp, lmp := filepath.Join(holdMountsDir, name), filepath.Join(holdLowersDir, name)
	// detached: a sandbox's clone is a mount of its own and stays; ours goes
	// now, or once nothing of ours is in it
	if err := unix.Unmount(mp, unix.MNT_DETACH); err != nil {
		return must(err, "unmount overlay "+name)
	}
	_ = os.Remove(mp)
	if o.spec.Lower != "" {
		_ = unix.Unmount(lmp, unix.MNT_DETACH)
		_ = os.Remove(lmp)
	}
	return nil
}
