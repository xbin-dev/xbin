//go:build linux && integration

package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A home is never unmounted: its hold ends, and until v0.3.111 its gocryptfs was
// killed each time. One that keeps an undo log for SQLite's files (hack/
// gocryptfs-patches/0010) is asked to finish that first and ends by itself; the
// gocryptfs of an older release could do nothing with what a kill leaves. One
// that doesn't answer is killed as before, and the next hold puts right what
// that left: every commit is there each time.
func TestHoldStackFinishes(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	if help, _ := exec.Command(gocryptfs, "-hh").CombinedOutput(); !strings.Contains(string(help), "xbin-no-undo") {
		stackSkip(t, gocryptfs+" keeps no undo log (hack/gocryptfs-patches/0010) — make helpers, or GOCRYPTFS_LOCAL=1 make gocryptfs")
	}
	defer func(was time.Duration) { finishWait = was }(finishWait)
	for _, c := range []struct {
		what   string
		volume HoldVolume
		stuck  bool // the gocryptfs doesn't answer at the end
		undo   bool // there is an undo log while the home is used
		left   bool // and when it has ended
	}{
		{what: "it is asked", volume: HoldVolume{Finishes: true}, undo: true},
		{what: "it isn't asked", undo: true, left: true},
		{what: "it doesn't answer", volume: HoldVolume{Finishes: true}, stuck: true, undo: true, left: true},
		{what: "it is to keep none", volume: HoldVolume{Finishes: true, NoUndo: true}},
	} {
		cipher := stackVolume(t, gocryptfs)
		undo := filepath.Join(cipher, "gocryptfs.xbin-undo")
		is := func(when string, want bool) {
			t.Helper()
			if _, err := os.Lstat(undo); (err == nil) != want {
				t.Errorf("%s, %s: the undo log: %v; want one: %v", c.what, when, err, want)
			}
		}
		start := func() *Hold {
			t.Helper()
			v := c.volume
			v.Cipher, v.Bin, v.Key = cipher, gocryptfs, stackKey(t, stackPassword)
			hd, err := StartHoldWith(HoldSpec{Volume: &v, Overlays: []HoldOverlay{ownOverlay}}, stackOpts())
			if err != nil {
				t.Fatalf("%s: %v", c.what, err)
			}
			t.Cleanup(hd.Close)
			return hd
		}
		hd := start()
		sb, _ := stackLaunchSaid(t, rootfs, stackClone(t, hd, "own"), stackPy(`
import os, sqlite3, time
c = sqlite3.connect(os.path.expanduser("~/notes.db"), isolation_level=None)
c.execute("PRAGMA journal_mode=WAL")
c.execute("PRAGMA synchronous=NORMAL")
c.execute("CREATE TABLE n(v)")
for i in range(20):
    c.execute("INSERT INTO n VALUES(?)", ("note %d" % i,))
print("WROTE", flush=True)
time.sleep(600)
`), "WROTE")
		is("in use", c.undo)
		sb.stop(t)
		finishWait = time.Minute // it ends at once
		if c.stuck {
			finishWait = 50 * time.Millisecond
			stopProcess(t, stackGocryptfsPid(t, hd))
		}
		if err := hd.End(); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		is("after its end", c.left)

		hd = start()
		out := stackRun(t, rootfs, hd, "own", stackPy(`
import os, sqlite3
c = sqlite3.connect(os.path.expanduser("~/notes.db"), isolation_level=None)
print("notes", c.execute("SELECT count(*) FROM n").fetchone()[0], c.execute("PRAGMA integrity_check").fetchone()[0])
c.execute("INSERT INTO n VALUES('one more')")
c.close()
`))
		wantAll(t, c.what+", the next hold", out, "notes 20 ok")
		finishWait = time.Minute
		if err := hd.End(); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
	}
}

// A home whose undo log is there and can't be used isn't mounted: databases in it
// would stay half written. The error names the file as it is on the host, and the
// next hold tries again.
func TestHoldStackUndoLogThatCantBeUsed(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	if help, _ := exec.Command(gocryptfs, "-hh").CombinedOutput(); !strings.Contains(string(help), "xbin-no-undo") {
		stackSkip(t, gocryptfs+" keeps no undo log (hack/gocryptfs-patches/0010) — make helpers, or GOCRYPTFS_LOCAL=1 make gocryptfs")
	}
	cipher := stackVolume(t, gocryptfs)
	undo := filepath.Join(cipher, "gocryptfs.xbin-undo")
	if err := os.Symlink("elsewhere", undo); err != nil { // (nobody opens that, root neither)
		t.Fatal(err)
	}
	hd, err := StartHoldWith(HoldSpec{Volume: &HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)},
		Overlays: []HoldOverlay{ownOverlay}}, stackOpts())
	if err == nil {
		hd.Close()
		t.Fatal("it is mounted without its undo log")
	}
	if !strings.Contains(err.Error(), "the volume isn't mounted, because its undo log "+undo+" can't be used") {
		t.Errorf("it says %v", err)
	}
	if err := os.Remove(undo); err != nil {
		t.Fatal(err)
	}
	if err := stackStart(t, gocryptfs, cipher, ownOverlay).End(); err != nil {
		t.Error(err)
	}
}
