package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// threads is how many threads this process has.
func threads(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(b), "\nThreads:")
	n, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(rest, "\n", 2)[0]))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// pidfds is how many descriptors of processes this one has.
func pidfds(t *testing.T) (n int) {
	t.Helper()
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if to, _ := os.Readlink("/proc/self/fd/" + e.Name()); strings.Contains(to, "pidfd") {
			n++
		}
	}
	return n
}

// waiting is how many goroutines are in a Wait and stay there: in Go's poller
// or, with a thread each, in the kernel.
func waiting() (n int) {
	buf := make([]byte, 4<<20)
	for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if head, _, _ := strings.Cut(g, "\n"); strings.Contains(g, "sandbox.Wait(") && (strings.Contains(head, "[IO wait") || strings.Contains(head, "[syscall")) {
			n++
		}
	}
	return n
}

// Four hundred children that are waited for together cost xbind no thread
// each; every one is reaped, once, with its own exit status, and no
// descriptor of one is left. Go ends a program that has 10,000 threads, and a
// workspace has a child for each backend that runs.
func TestWaitHoldsNoThread(t *testing.T) {
	if !havePidfds(t) {
		t.Skip("no pidfds here (Linux 5.3, and none refused to this process)")
	}
	const n = 400
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	before, held := threads(t), pidfds(t)
	var wg sync.WaitGroup
	codes := make([]int, n)
	for i := range n {
		cmd := exec.Command("/bin/sh", "-c", fmt.Sprintf("read x; exit %d", i%7)) // it ends when the pipe does
		cmd.Stdin = r
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = Wait(cmd)
			codes[i] = cmd.ProcessState.ExitCode()
		}()
	}
	r.Close()
	for end := time.Now().Add(60 * time.Second); waiting() < n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d of %d children are waited for", waiting(), n)
		}
	}
	if more := threads(t) - before; more > n/4 {
		t.Errorf("%d children waited for: %d threads more (%d before)", n, more, before)
	}
	w.Close()
	wg.Wait()
	for i, c := range codes {
		if c != i%7 {
			t.Fatalf("child %d: exit status %d, want %d", i, c, i%7)
		}
	}
	if left := pidfds(t); left > held {
		t.Errorf("%d descriptors of processes are left, there were %d", left, held)
	}
}

// A child that ended before anybody waited is seen at once and stays there to
// be reaped; one that is reaped already is an error, whoever has its pid now.
func TestAwaitExitOfOneThatEnded(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "exit 5")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	for end := time.Now().Add(10 * time.Second); procState(pid) != 'Z'; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the child is in state %q", procState(pid))
		}
	}
	for range 2 { // asked twice, it is still there
		if err := AwaitExit(cmd.Process); err != nil {
			t.Fatal(err)
		}
		if s := procState(pid); s != 'Z' {
			t.Fatalf("after AwaitExit it is in state %q, want 'Z' (ended, unreaped)", s)
		}
	}
	var ee *exec.ExitError
	if err := Wait(cmd); !errors.As(err, &ee) || ee.ExitCode() != 5 {
		t.Errorf("its wait: %v, want exit status 5", err)
	}
	if err := AwaitExit(cmd.Process); err == nil {
		t.Error("AwaitExit of a child that was reaped is no error")
	}
	if err := Wait(cmd); err == nil {
		t.Error("a second Wait is no error")
	}
	if err := Wait(exec.Command("true")); err == nil {
		t.Error("a Wait of what never started is no error")
	}
}

func havePidfds(t *testing.T) bool {
	t.Helper()
	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	return p.WithHandle(func(uintptr) {}) == nil
}
