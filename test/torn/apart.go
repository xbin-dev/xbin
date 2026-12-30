package main

// Everything happens in a user, mount and process namespace of its own: the
// many mounts need no fusermount and count against nobody's limit, the files
// lie in a file system in memory that is nobody else's, and when the first
// process in there ends, however it ends, the kernel takes the mounts, the
// files and every process with it.

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	insideEnv = "TORN_INSIDE" // the folder for our files; set for the process in the namespaces
	serveArg  = "serve-sql"   // argument: be a helper (sqlserve.go)
	probeArg  = "probe"       // argument: try whether this works here (missing)
)

// otherSelf does what this program is for when it is started by itself. The
// tests start themselves as well.
func otherSelf() bool {
	switch {
	case len(os.Args) == 2 && os.Args[1] == serveArg:
		serveSQL()
	case len(os.Args) == 2 && os.Args[1] == probeArg:
		if err := probe(); err != nil {
			fail(1, "%v", err)
		}
	case len(os.Args) > 2 && os.Args[1] == watchArg:
		fail(2, "%v", watched(os.Args[2:]))
	case len(os.Args) > 2 && os.Args[1] == cureArg:
		fail(2, "%v", wrongCure(os.Args[2:]))
	default:
		return false
	}
	return true
}

// missing says what this machine lacks for the test, "" when it has all. It
// is tried, not guessed: some systems let everybody make a namespace and then
// allow nothing in it.
func missing() string {
	dir, err := os.MkdirTemp("", "torn-")
	if err != nil {
		return err.Error()
	}
	defer os.Remove(dir)
	cmd := exec.Command("/proc/self/exe", probeArg)
	cmd.Env = append(os.Environ(), insideEnv+"="+dir)
	cmd.SysProcAttr = namespaces()
	switch out, err := cmd.CombinedOutput(); {
	case err == nil:
		return ""
	case len(out) > 0:
		return strings.TrimPrefix(strings.TrimSpace(string(out)), "torn: ")
	default:
		return fmt.Sprintf("user namespaces without privileges (%v)", err)
	}
}

// probe is the other side of missing: may we mount what we need in here?
func probe() error {
	dir := os.Getenv(insideEnv)
	if err := ownMounts(dir); err != nil {
		return fmt.Errorf("mounts in a user namespace (%v)", err)
	}
	fd, err := unix.Open("/dev/fuse", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("FUSE (/dev/fuse: %v)", err)
	}
	if err := unix.Mount("torn", dir, "fuse.torn", unix.MS_NOSUID|unix.MS_NODEV, fmt.Sprintf("fd=%d,rootmode=40000,user_id=0,group_id=0", fd)); err != nil {
		return fmt.Errorf("FUSE in a user namespace (%v)", err)
	}
	if _, err := newFilter(); err != nil {
		return fmt.Errorf("filters that ask before a system call (%v)", err)
	}
	return nil
}

func namespaces() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWPID,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		Pdeathsig:   syscall.SIGKILL,
	}
}

// goApart runs this program again with the same arguments in namespaces of
// its own and answers how it ended.
func goApart() int {
	runtime.LockOSThread() // the thread that starts it must live as long as it does: Pdeathsig
	dir, err := os.MkdirTemp("", "torn-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "torn:", err)
		return 2
	}
	defer os.Remove(dir)
	cmd := exec.Command("/proc/self/exe", os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), insideEnv+"="+dir)
	cmd.SysProcAttr = namespaces()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "torn: namespaces:", err)
		return 2
	}
	go func() {
		<-stop
		cmd.Process.Kill()
	}()
	err = cmd.Wait()
	if cmd.ProcessState.Exited() {
		return cmd.ProcessState.ExitCode()
	}
	fmt.Fprintln(os.Stderr, "torn:", err)
	return 2
}

// settle prepares the namespaces from inside and answers the folder for our
// files, empty and in memory.
func settle() (string, error) {
	dir := os.Getenv(insideEnv)
	os.Unsetenv(insideEnv)
	err := ownMounts(dir)
	// only to say more about a program that hangs (threads); where a container
	// hides parts of /proc this isn't allowed, and the old one stays
	unix.Mount("proc", "/proc", "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "")
	return dir, err
}

// ownMounts makes the mounts nobody else's and puts a file system in memory
// at dir.
func ownMounts(dir string) error {
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make the mounts private: %w", err)
	}
	if err := unix.Mount("tmpfs", dir, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=700"); err != nil {
		return fmt.Errorf("mount a file system in memory: %w", err)
	}
	return nil
}

// inside reports whether this process is the one in the namespaces.
func inside() bool { return os.Getenv(insideEnv) != "" }

// quote puts a command line together that a shell reads the same way.
func quote(args ...string) string {
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n'\"\\$&|;<>()*?[]#~`!{}") {
			args[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(args, " ")
}
