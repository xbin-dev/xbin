package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/xbin-dev/xbin/sdk/sandboxcontract"
)

// TestContractLateReaper is the suite's run and execs sections against a
// manager whose sandboxes reap a killed orphan late — here never. A child
// of a command that outlives its shell is an orphan; once the manager's
// KILL ends it, it is a zombie until the sandbox's init reaps it (the
// fake's: whatever reaps the host's orphans — PID 1, busy on a loaded
// machine; a container whose PID 1 never waits: never). `kill -0` still
// finds a zombie, and the cases ask whether the manager killed the child,
// not whether something reaped it: they read a late reaper as a manager
// that never sent KILL ("not within 3s: the child that ignored TERM is
// killed", run P2's twocore_go2, 2026-12-18). The test runs itself again
// as a child subreaper — the orphans of the commands it starts become its
// children, and it never waits for them — so a zombie is what every killed
// orphan stays.
func TestContractLateReaper(t *testing.T) {
	t.Parallel()
	if os.Getenv(lateReaperEnv) != "1" {
		c := exec.Command(os.Args[0], "-test.run=^TestContractLateReaper$", "-test.v")
		c.Env = append(os.Environ(), lateReaperEnv+"=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("the suite beside a reaper that never reaps: %v\n%s", err, out)
		}
		return
	}
	var on int32
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0); e != 0 {
		t.Fatalf("PR_SET_CHILD_SUBREAPER: %v", e)
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prGetChildSubreaper, uintptr(unsafe.Pointer(&on)), 0); e != 0 || on != 1 {
		t.Fatalf("PR_GET_CHILD_SUBREAPER: %d, %v", on, e)
	}
	// after every check: the orphans they killed are zombies of ours (the
	// case this test is for happened; it didn't pass for want of one)
	t.Cleanup(func() {
		if n := zombieSleeps(t); n == 0 {
			t.Error("no killed orphan stayed a zombie: the test checked nothing")
		} else {
			t.Logf("%d killed sleeps were zombies of this process", n)
		}
	})
	_, tg := newFake(t)
	tg.Fresh, tg.Skip = nil, map[string]string{}
	for _, s := range []string{"hello", "sandboxes", "partitions", "user-partitions", "people", "lifecycle", "tty", "stdio", "files", "tar", "snapshots", "ports", "llm", "caps"} {
		tg.Skip[s] = "TestContract runs it; this one is run's and execs' kills beside a late reaper"
	}
	sandboxcontract.Run(t, tg)
}

const (
	lateReaperEnv       = "FSB_TEST_LATE_REAPER"
	prSetChildSubreaper = 36 // PR_SET_CHILD_SUBREAPER (linux/prctl.h)
	prGetChildSubreaper = 37
)

// zombieSleeps counts this process's children that are zombies named sleep:
// the suite's killed orphans (`sleep 30 &` of a timed-out or signalled
// command) among them.
func zombieSleeps(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	n, self := 0, fmt.Sprint(os.Getpid())
	for _, e := range ents {
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue // not a process, or gone
		}
		// pid (comm) state ppid …
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 || !strings.HasSuffix(s[:i], "(sleep") {
			continue
		}
		if f := strings.Fields(s[i+1:]); len(f) > 1 && f[0] == "Z" && f[1] == self {
			n++
		}
	}
	return n
}
