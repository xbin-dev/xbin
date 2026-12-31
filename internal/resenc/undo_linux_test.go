//go:build linux

package resenc

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The undo log that a volume's gocryptfs keeps for SQLite's files
// (hack/gocryptfs-patches/0010), as xbind sees it.

// killable is a volume with a database that is used, and whose gocryptfs is
// killed in the middle of a write.
type killable struct {
	*testing.T
	m            *Manager
	heard        chan Event
	cipher, undo string // the ciphertext folder, and the undo log in it
	log          []byte // of SQLite's (databaseLog)
	last         int64  // the block it goes on in
}

func newKillable(t *testing.T) *killable {
	t.Helper()
	m, heard := eventManager(t)
	if !real(m).undo {
		t.Skipf("%s keeps no undo log (hack/gocryptfs-patches/0010) — skipping", real(m).bin)
	}
	real(m).keeps = true
	v := &killable{T: t, m: m, heard: heard, cipher: absPath(m.CipherDir("apps~x", "db")), log: databaseLog()}
	v.undo = filepath.Join(v.cipher, undoFile)
	v.last = int64(len(v.log)) / 4096
	return v
}

func (v *killable) mount() (mnt string, pid int) {
	v.Helper()
	mnt, err := had(v.m, "apps~x", "db")
	if err != nil {
		v.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
	}
	e := next(v.T, v.heard)
	if e.Kind != "up" {
		v.Fatalf("the first event is %+v", e)
	}
	return mnt, e.Pid
}

func (v *killable) unmount() {
	v.Helper()
	if err := down(v.m, "apps~x", "db"); err != nil {
		v.Fatal(err)
	}
}

func (v *killable) use(mnt string) { useDatabase(v.T, mnt, v.log) }

// useDatabase leaves what SQLite does in the view at mnt: a database, and beside
// it log, which is on the disk.
func useDatabase(t *testing.T, mnt string, log []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(mnt, "x.db"), []byte("a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(mnt, "x.db-wal"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, p := range [][2]int{{0, 32}, {32, 56}, {56, 32 + 4120}, {32 + 4120, 56 + 4120}, {56 + 4120, len(log)}} {
		if _, err := f.WriteAt(log[p[0]:p[1]], int64(p[0])); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
}

// databaseLog is a log of SQLite's with two commits, as far as anybody looks.
func databaseLog() []byte {
	log := append(binary.BigEndian.AppendUint32(nil, 0x377f0682), make([]byte, 28)...)
	binary.BigEndian.PutUint32(log[8:], 4096)
	for range 2 {
		head := make([]byte, 24)
		head[7] = 2 // it ends a commit
		log = append(append(log, head...), bytes.Repeat([]byte("p"), 4096)...)
	}
	return log
}

// killAndTear is a kill in the middle of a write to the last block.
func (v *killable) killAndTear(pid int) {
	v.Helper()
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		v.Fatal(err)
	}
	v.unmount()
	files, err := os.ReadDir(v.cipher)
	if err != nil {
		v.Fatal(err)
	}
	torn := 0
	for _, e := range files {
		fi, err := e.Info()
		if err != nil {
			v.Fatal(err)
		}
		if OwnFile(e.Name()) || fi.Size() < 18+v.last*4128 {
			continue
		}
		f, err := os.OpenFile(filepath.Join(v.cipher, e.Name()), os.O_WRONLY, 0)
		if err != nil {
			v.Fatal(err)
		}
		if _, err := f.WriteAt([]byte("new"), 18+v.last*4128+5); err != nil {
			v.Fatal(err)
		}
		f.Close()
		torn++
	}
	if torn != 1 {
		v.Fatalf("%d files were hurt, want the log", torn)
	}
}

func (v *killable) there() bool { _, err := os.Lstat(v.undo); return err == nil }

// isMended: xbind is told of the block, and the log is as it was synced.
func (v *killable) isMended(what, mnt string) {
	v.Helper()
	if got, want := next(v.T, v.heard), (Event{ScopeKey: "apps~x", Name: "db", Kind: "mended", Path: "x.db-wal", Block: v.last}); got != want {
		v.Errorf("%s: told %+v, want %+v", what, got, want)
	}
	if got, err := os.ReadFile(filepath.Join(mnt, "x.db-wal")); err != nil || !bytes.Equal(got, v.log) {
		v.Errorf("%s: the log has %d bytes now, %v; %d were synced", what, len(got), err, len(v.log))
	}
}

// A gocryptfs that is killed leaves its undo log for SQLite's files. The next
// mount of the volume puts back a block that was being written then, and xbind is
// told; a proper unmount leaves no such log. Where it isn't switched on none is
// kept, and one that is there is still used.
func TestKilledVolumeIsMended(t *testing.T) {
	v := newKillable(t)
	mnt, pid := v.mount()
	for _, keeps := range []bool{true, false} {
		v.use(mnt)
		if !v.there() {
			t.Fatal("no undo log while a database is used")
		}
		v.killAndTear(pid)
		real(v.m).keeps = keeps
		mnt, pid = v.mount()
		v.isMended(fmt.Sprintf("the next one keeps one: %v", keeps), mnt)
	}
	v.use(mnt)
	if v.there() {
		t.Error("switched off, and there is an undo log")
	}
	v.unmount()

	real(v.m).keeps = true
	mnt, _ = v.mount()
	v.use(mnt)
	v.unmount()
	if v.there() {
		t.Error("an undo log is there after a proper unmount")
	}
}

// xbind is gone while a program in its own namespace has a file of the view open: a
// backup was reading it. The kernel isn't done with the view then, and whoever has
// the file may keep it. The gocryptfs ends all the same, and takes its undo log
// away before: an older release that comes next can't use that.
func TestHeldViewEndsCleanly(t *testing.T) {
	t.Parallel()
	m, root := stopFDManager(t)
	real(m).keeps = true
	if !real(m).undo {
		t.Skipf("%s keeps no undo log (hack/gocryptfs-patches/0010) — skipping", real(m).bin)
	}
	cipher, mnt, starter, _, ended := ownView(t, m, root)
	useDatabase(t, mnt, databaseLog())
	undo := filepath.Join(cipher, undoFile)
	if _, err := os.Lstat(undo); err != nil {
		t.Fatal("no undo log while a database is used")
	}
	held, err := os.Open(filepath.Join(mnt, "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	starter.Close()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("it still runs 20 s after its starter is gone, with the key in its memory")
	}
	if _, err := os.Lstat(undo); !os.IsNotExist(err) {
		t.Errorf("it ended before all was done: the undo log is still there (%v)", err)
	}
}

// An undo log that is there and can't be opened now is still needed. The volume
// isn't mounted, xbind says why in words that name the file, and when it can be
// opened again the next try has everything back.
func TestUndoLogThatCantBeOpened(t *testing.T) {
	t.Parallel()
	v := newKillable(t)
	mnt, pid := v.mount()
	v.use(mnt)
	v.killAndTear(pid)
	away := filepath.Join(t.TempDir(), "log")
	if err := os.Rename(v.undo, away); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, v.undo); err != nil { // (nobody opens that, root neither)
		t.Fatal(err)
	}
	_, err := had(v.m, "apps~x", "db")
	if err == nil || !strings.Contains(err.Error(), v.undo) || !strings.Contains(err.Error(), "the volume isn't mounted, because its undo log") {
		t.Errorf("mounted without its undo log, or without a word about it: %v", err)
	}
	if isMounted(v.m.MountDir("apps~x", "db")) {
		t.Error("the volume is mounted")
	}
	if err := os.Rename(away, v.undo); err != nil {
		t.Fatal(err)
	}
	mnt, _ = v.mount()
	v.isMended("the next try", mnt)
	if v.there() {
		t.Error("the undo log is still there")
	}
}

// Another has the lock on the volume's folder and keeps it. The volume is mounted
// all the same, after a while, and xbind is told that what was half written stays
// so. The undo log isn't touched, so that the first mount that has the lock uses it.
func TestFolderLockedByAnother(t *testing.T) {
	t.Parallel()
	v := newKillable(t)
	mnt, pid := v.mount()
	v.use(mnt)
	v.killAndTear(pid)
	was, err := os.ReadFile(v.undo)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Open(v.cipher)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	mnt, _ = v.mount()
	for _, kind := range []string{"unprotected", "left"} {
		if got, want := next(t, v.heard), (Event{ScopeKey: "apps~x", Name: "db", Kind: kind}); got != want {
			t.Errorf("told %+v, want %+v", got, want)
		}
	}
	if err := os.WriteFile(filepath.Join(mnt, "notes"), []byte("used"), 0o600); err != nil {
		t.Error(err)
	}
	v.unmount()
	if now, err := os.ReadFile(v.undo); err != nil || !bytes.Equal(now, was) {
		t.Errorf("the undo log was changed (%v)", err)
	}
	other.Close()
	mnt, _ = v.mount()
	v.isMended("with the lock", mnt)
}
