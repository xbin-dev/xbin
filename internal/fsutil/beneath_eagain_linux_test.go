//go:build linux

package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// covers T2 — openat2's EAGAIN is retried: under RESOLVE_BENEATH the kernel
// refuses a ".." step that races any rename on the host with EAGAIN, and a
// busy host would turn a legitimate in-tree "../x" into a plain error. With
// renames running flat out beside it, every open through ".." succeeds.
func TestOpenBeneathRetriesEAGAIN(t *testing.T) {
	stormers := min(8, max(2, runtime.NumCPU()/2))
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// renames as fast as several CPUs can make them: what a sandbox renaming
	// in a loop, or a busy host, does to the seqlock every ".." checks
	var stop atomic.Bool
	var wg sync.WaitGroup
	for range stormers {
		storm := t.TempDir()
		one, two := filepath.Join(storm, "1"), filepath.Join(storm, "2")
		if err := os.WriteFile(one, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				_ = os.Rename(one, two)
				_ = os.Rename(two, one)
			}
		}()
	}
	defer func() { stop.Store(true); wg.Wait() }()
	failed := 0
	for i := 0; i < 3000; i++ {
		f, err := OpenBeneath(root, "a/b/../x")
		if err != nil {
			if errors.Is(err, unix.ENOSYS) {
				t.Skip("no openat2 on this kernel")
			}
			failed++
			continue
		}
		f.Close()
	}
	if failed > 0 {
		t.Errorf("%d of 3000 opens through \"..\" failed beside a rename storm", failed)
	}
}

// The retries go past a handful but stay bounded: a rename anywhere on the
// host makes a ".." step answer EAGAIN, and on a loaded machine — the
// lookup preempted mid-walk while hundreds of processes rename — sixteen
// back to back did all fail ("1 of 3000 opens … failed" at a load of 86;
// runs of 19 measured). Sixty EAGAINs end in an open; one that never ends
// gives up after openat2Tries, within tens of milliseconds — what a rename
// storm on the host can cost an open through "..".
func TestOpenat2RetriesBounded(t *testing.T) {
	was := sysOpenat2
	defer func() { sysOpenat2 = was }()
	calls := 0
	sysOpenat2 = func(int, string, *unix.OpenHow) (int, error) {
		if calls++; calls <= 60 {
			return -1, unix.EAGAIN
		}
		return 7, nil
	}
	if fd, err := openat2(0, "x", &unix.OpenHow{}); err != nil || fd != 7 {
		t.Fatalf("after 60 EAGAINs: %d %v (%d calls)", fd, err, calls)
	}
	calls = 0
	sysOpenat2 = func(int, string, *unix.OpenHow) (int, error) { calls++; return -1, unix.EAGAIN }
	start := time.Now()
	if _, err := openat2(0, "x", &unix.OpenHow{}); !errors.Is(err, unix.EAGAIN) {
		t.Fatalf("EAGAIN for ever: %v", err)
	}
	if took := time.Since(start); calls != openat2Tries || took > 500*time.Millisecond {
		t.Errorf("EAGAIN for ever gave up after %d calls, %v (want %d, tens of ms)", calls, took, openat2Tries)
	}
}
