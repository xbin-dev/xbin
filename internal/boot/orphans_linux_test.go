package boot

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The real thing, in a process of its own that is made a child subreaper, so
// that orphans come to it as they do to a container's first process: an
// orphan that ended is reaped, and a child of our own keeps its exit status
// for whoever started it, who comes after the orphan's end.
func TestOrphansAreReapedAndOwnChildrenAreNot(t *testing.T) {
	const env = "XBIN_TEST_ORPHANS"
	if os.Getenv(env) != "1" {
		c := exec.Command(os.Args[0], "-test.run=^TestOrphansAreReapedAndOwnChildrenAreNot$", "-test.v")
		c.Env = append(os.Environ(), env+"=1")
		if out, err := c.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- ") {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		t.Skipf("no child subreaper here: %v", err)
	}
	graces := make(chan struct{}) // the test says when a grace is over
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGCHLD)
	go reapOrphans(signals, endedChildren, func(pid int) {
		var ws syscall.WaitStatus
		_, _ = syscall.Wait4(pid, &ws, syscall.WNOHANG, nil)
	}, func() { <-graces })

	own := exec.Command("/bin/sh", "-c", "exit 7")
	if err := own.Start(); err != nil {
		t.Fatal(err)
	}
	// an orphan: it outlives the shell that started it, and ends when the pipe does
	gate, open, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	sh := exec.Command("/bin/sh", "-c", "(read x <&3) & echo $!")
	sh.ExtraFiles = []*os.File{gate}
	out, err := sh.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := sh.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	orphan, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("%q", line)
	}
	if err := sandbox.Wait(sh); err != nil {
		t.Fatal(err)
	}
	gate.Close()
	open.Close()
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not within a minute: %s", what)
			}
		}
	}
	until("the orphan and our own child have ended", func() bool {
		e := endedChildren()
		return e[orphan] != "" && e[own.Process.Pid] != ""
	})
	// our own is waited for before its grace is over
	var ee *exec.ExitError
	if err := sandbox.Wait(own); !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Errorf("our own child's wait: %v, want exit status 7", err)
	}
	// the orphan was perhaps not there at the look the first signal asked
	// for: it is at the next, and is reaped at the one after
	until("the orphan is reaped", func() bool {
		select {
		case graces <- struct{}{}:
		default:
		}
		return endedChildren()[orphan] == "" && syscall.Kill(orphan, 0) != nil
	})
}
