//go:build linux

package resenc

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// lookAt opens the view's directory: a reference on its mount, which is what
// a free-space check of it (df, a monitor) holds until its gocryptfs answers.
func lookAt(t *testing.T, mnt string) *os.File {
	t.Helper()
	f, err := os.Open(mnt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// graceOf sets busyGrace for one test.
func graceOf(t *testing.T, d time.Duration) {
	prev := busyGrace
	busyGrace = d
	t.Cleanup(func() { busyGrace = prev })
}

// onRefused calls f at each refused unmount, for one test.
func onRefused(t *testing.T, f func()) {
	prev := refusedUnmount
	refusedUnmount = func(string) { f() }
	t.Cleanup(func() { refusedUnmount = prev })
}

// covers PD-48 — an unmount asked for (a reset, a removal, a restore) that
// something only looking at the view refuses waits for it to be done. It
// failed at the first refusal: twice in full test runs on a busy machine a
// volume nothing used stayed mounted, "stop what uses it and try again".
func TestUnmountWaitsForALook(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	mnt, _, pid := pinnedView(t, m)
	fd := pidfd(t, pid)
	graceOf(t, time.Minute) // the look ends at the second refusal, however long a try takes here
	f, refused := lookAt(t, mnt), 0
	onRefused(t, func() {
		if refused++; refused == 2 {
			f.Close()
		}
	})
	if err := m.Unmount(pinnedKey, "db"); err != nil {
		t.Fatalf("a view looked at for a moment: %v", err)
	}
	if refused != 2 || isMounted(mnt) || !exited(fd, 0) {
		t.Errorf("refused %d times, want 2; mounted %v; its gocryptfs ended %v", refused, isMounted(mnt), exited(fd, 0))
	}
}

// covers PD-48 — a view in use stays as it is, and the unmount says so once
// busyGrace is over; an idle one's unmount doesn't wait (the next call's).
func TestUnmountLeavesAViewInUse(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	mnt, _, _ := pinnedView(t, m)
	graceOf(t, 0) // nothing lets go: how long is no matter (that it tries again: TestUnmountWaitsForALook)
	refused := 0
	onRefused(t, func() { refused++ })
	f := lookAt(t, mnt)

	if out := m.UnmountIdle(time.Now().Add(time.Hour), time.Minute, nil); len(out) != 0 || refused != 1 {
		t.Errorf("the idle unmount: %v after %d tries, want none after 1", out, refused)
	}
	graceOf(t, time.Minute)
	if out := m.UnmountIdle(time.Now().Add(time.Hour), time.Minute, nil); len(out) != 0 || refused != 2 {
		t.Errorf("the idle unmount, with a grace to wait: %v after %d tries, want none after 1 more", out, refused)
	}
	graceOf(t, 0)
	if err := m.Unmount(pinnedKey, "db"); err == nil {
		t.Error("a view in use was unmounted")
	}
	if err := os.WriteFile(filepath.Join(mnt, "still"), []byte("here"), 0o600); err != nil || !isMounted(mnt) {
		t.Errorf("the view in use was touched: mounted %v, %v", isMounted(mnt), err)
	}
	f.Close()
	if err := m.Unmount(pinnedKey, "db"); err != nil || isMounted(mnt) {
		t.Errorf("let go: %v, mounted %v", err, isMounted(mnt))
	}
}
