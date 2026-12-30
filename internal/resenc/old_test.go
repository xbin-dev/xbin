package resenc_test

// old_test.go: the calls of before a volume was had by who uses it (old.go)
// do what they did. The tests go with them.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

const partKey = ".partitions/apps~docs/main/u-0123456789abcdef0123456789abcdef/fs"

func derive(label string) ([]byte, error) { return []byte(label + strings.Repeat(" ", 32))[:32], nil }

func newOld(t *testing.T) (*resenc.Manager, *resenctest.Kernel) {
	t.Helper()
	m, k := resenctest.New(t, t.TempDir(), derive)
	t.Cleanup(m.Close)
	return m, k
}

func ensure(t *testing.T, m *resenc.Manager, key, name string) string {
	t.Helper()
	dir, err := m.Ensure(key+"/"+name, key, name, false)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// covers PD-48 — the refcounted idle unmount: a user partition's view is
// unmounted once nobody has held it for the idle period and the caller's
// keep doesn't claim it; a hold keeps it; main's and a deployment's views
// are never unmounted for idleness.
func TestPartitionVolumeIdleUnmount(t *testing.T) {
	m, _ := newOld(t)
	for _, key := range []string{partKey, "apps~docs", ".deployments/apps~docs/dev/fs"} {
		ensure(t, m, key, "db")
	}
	up := func() (keys []string) {
		for _, mt := range m.Mounts() {
			keys = append(keys, mt.ScopeKey)
		}
		return keys
	}
	idle := func(in time.Duration, keep func(string, string) bool) []resenc.Mount {
		return m.UnmountIdle(time.Now().Add(in), time.Hour, keep)
	}
	release := m.Hold(partKey, "db")
	if got := idle(2*time.Hour, nil); len(got) != 0 {
		t.Fatalf("unmounted while held: %+v", got)
	}
	release()
	release() // idempotent
	if got := idle(30*time.Minute, nil); len(got) != 0 {
		t.Fatalf("unmounted before the idle period: %+v", got)
	}
	if got := idle(2*time.Hour, func(scopeKey, _ string) bool { return scopeKey == partKey }); len(got) != 0 {
		t.Fatalf("unmounted what keep claims: %+v", got)
	}
	// keep restarted its clock: idle only an hour after the instance stopped.
	if got := idle(150*time.Minute, nil); len(got) != 0 {
		t.Fatalf("unmounted within an hour of its instance's stop: %+v", got)
	}
	// Every Ensure is a use, a mounted view's too, and so is Touch
	for name, use := range map[string]func(){"Ensure": func() { ensure(t, m, partKey, "db") }, "Touch": func() { m.Touch(partKey, "db") }} {
		m.Expire(partKey, "db")
		use()
		if got := idle(30*time.Minute, nil); len(got) != 0 {
			t.Fatalf("unmounted right after %s: %+v", name, got)
		}
	}
	if got := idle(4*time.Hour, nil); len(got) != 1 || got[0].ScopeKey != partKey {
		t.Fatalf("idle unmount: %+v", got)
	}
	if left := up(); !slices.Equal(left, []string{".deployments/apps~docs/dev/fs", "apps~docs"}) {
		t.Errorf("left mounted: %v", left)
	}
	ensure(t, m, partKey, "db") // it mounts again on its next use
	// Expire (a backup's one pass): nothing while held; released and
	// expired, the view is due at once.
	release = m.Hold(partKey, "db")
	m.Expire(partKey, "db")
	release()
	if got := idle(time.Minute, nil); len(got) != 0 {
		t.Fatalf("expired while held: %+v", got)
	}
	m.Expire(partKey, "db")
	if got := idle(0, nil); len(got) != 1 || slices.Contains(up(), partKey) {
		t.Fatalf("an expired view: %+v (%v)", got, up())
	}
}

// covers PD-48 I2 — a use racing the idle unmount: once a view was judged due
// it is going away, so Touch says no, and the use Ensures it instead, which
// waits for the unmount and mounts it again.
func TestTouchWhileTakingDown(t *testing.T) {
	m, k := newOld(t)
	ensure(t, m, partKey, "db")
	if !m.Touch(partKey, "db") {
		t.Fatal("a mounted view's Touch")
	}
	if m.Touch(partKey, "files") {
		t.Error("Touch of a view that isn't mounted")
	}
	again := make(chan error, 1)
	m.OnStep(func(at string) {
		if at == "close: nobody has it" {
			if m.Touch(partKey, "db") {
				t.Error("Touch of a view that is being taken down")
			}
			go func() { _, err := m.Ensure(partKey+"/db", partKey, "db", false); again <- err }()
		}
	})
	if got := m.UnmountIdle(time.Now().Add(2*time.Hour), time.Hour, nil); len(got) != 1 {
		t.Fatalf("the idle unmount: %v", got)
	}
	if err := <-again; err != nil || !m.Mounted(partKey, "db") || k.Mounts() != 2 {
		t.Errorf("the use that came meanwhile: %v, mounted %v, %d mounts", err, m.Mounted(partKey, "db"), k.Mounts())
	}
}

// A use of the old way counts for Drop: a backup doesn't close what somebody
// has touched since.
func TestTouchIsAUse(t *testing.T) {
	m, _ := newOld(t)
	h, err := m.Use(db, "a backup", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Touch(db.ScopeKey, db.Name) {
		t.Fatal("a mounted view's Touch")
	}
	if h.Drop(); !m.Mounted(db.ScopeKey, db.Name) {
		t.Error("the backup closed it")
	}
}

// Unmount takes a view from whoever has it, and forgets it only once it is
// down: one that was refused, because a download had a file open, was
// forgotten all the same, and no seal knew of it any more.
func TestUnmountRefusedIsRemembered(t *testing.T) {
	defer resenc.SetGraces(0, 0)()
	m, k := newOld(t)
	dir := ensure(t, m, partKey, "db")
	closed, err := k.OpenFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Unmount(partKey, "db"); err == nil {
		t.Fatal("a view with a file open was unmounted")
	}
	closed()
	if err := m.UnmountAll(); err != nil || k.Mounted(dir) || len(m.Mounts()) != 0 {
		t.Errorf("the seal after it: %v, mounted %v, known %v", err, k.Mounted(dir), m.Mounts())
	}
}

// Ensure tries each time, however lately one failed; AtMountLimit says so
// while the last one was refused at the server's limit.
func TestEnsureTriesEachTime(t *testing.T) {
	m, k := newOld(t)
	full := true
	k.Fail = func(resenc.View) error {
		if full {
			return errors.New("fusermount3: too many FUSE filesystems mounted; mount_max=N can be set in /etc/fuse.conf")
		}
		return nil
	}
	if m.AtMountLimit("apps~x", "files") {
		t.Error("the limit is said to be reached before anything was mounted")
	}
	if _, err := m.Ensure("apps~x/files", "apps~x", "files", false); !errors.Is(err, resenc.ErrMountLimit) {
		t.Fatalf("Ensure at the limit: %v", err)
	}
	if !m.AtMountLimit("apps~x", "files") || m.AtMountLimit("apps~x", "other") {
		t.Error("AtMountLimit names the volume it refused, and only that one")
	}
	full = false
	ensure(t, m, "apps~x", "files")
	if m.AtMountLimit("apps~x", "files") {
		t.Error("a mount that worked leaves the limit said to be reached")
	}
}
