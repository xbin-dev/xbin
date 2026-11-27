//go:build linux

package broker

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Tier 2 (--scope-uids, xbind as root) hands a scope's data directory to the
// scope's uid at every provision: whatever that uid can write there it can
// plant, and a chown that follows a link or a hard link out hands any file
// to it (the sweep of 2026-11-27, L1). The test runs unprivileged, so the
// scope's uid is the test's own: a chown then changes no owner, but it
// still marks the file's ctime — what it touched is visible.

func ctimeOf(t *testing.T, p string) unix.Timespec {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		t.Fatal(err)
	}
	return st.Ctim
}

// uidFx is a scope data directory — with links planted out of it, a hard
// link to a file outside and a FIFO when planted — and a uid allocator that
// hands the scope the test's own uid.
type uidFx struct {
	a                     *uidAllocator
	dir, victim, outside  string
	victimC, linkedC, own unix.Timespec
}

func newUIDFx(t *testing.T, planted bool) *uidFx {
	t.Helper()
	root := t.TempDir()
	fx := &uidFx{
		a:       &uidAllocator{path: filepath.Join(root, ".xbin", "uids.json"), next: uidBase, byKey: map[string]int{"apps/calendar": os.Getuid()}},
		dir:     filepath.Join(root, "data", "resources", "apps~calendar"),
		outside: filepath.Join(root, "data", "outside"),
	}
	fx.victim = filepath.Join(fx.outside, "victim")
	nsWrite(t, root, map[string]string{"data/outside/victim": "VICTIM", "data/outside/linked": "LINKED",
		"data/resources/apps~calendar/db.sqlite": "own", "data/resources/apps~calendar/sub/x": "own"})
	for name, target := range map[string]string{"abs": fx.victim, "rel": "../../outside/victim", "dirlink": fx.outside, "dangling": filepath.Join(root, "nothing")} {
		if !planted {
			break
		}
		if err := os.Symlink(target, filepath.Join(fx.dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if planted {
		if err := os.Link(filepath.Join(fx.outside, "linked"), filepath.Join(fx.dir, "hard")); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mkfifo(filepath.Join(fx.dir, "fifo"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fx.victimC = ctimeOf(t, fx.victim)
	fx.linkedC = ctimeOf(t, filepath.Join(fx.outside, "linked"))
	fx.own = ctimeOf(t, filepath.Join(fx.dir, "sub", "x"))
	time.Sleep(20 * time.Millisecond) // past the filesystem's timestamp granularity
	return fx
}

func (fx *uidFx) outsideUntouched(t *testing.T) {
	t.Helper()
	if ctimeOf(t, fx.victim) != fx.victimC {
		t.Error("the chown reached data/outside/victim, outside the scope's directory")
	}
	if ctimeOf(t, filepath.Join(fx.outside, "linked")) != fx.linkedC {
		t.Error("the chown reached data/outside/linked, outside the scope's directory (a hard link of it is inside)")
	}
}

// covers L1 (sweep 2026-11-27) — chownScopeData hands the scope's own
// files and directories to its uid and nothing else: not what a link
// names (absolute, relative, a directory link, a dangling one), not a hard
// link to a file outside, without blocking on a FIFO.
func TestChownScopeDataFollowsNoLink(t *testing.T) {
	fx := newUIDFx(t, true)
	done := make(chan struct{})
	go func() { fx.a.chownScopeData(fx.dir, "apps/calendar"); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("chownScopeData blocked")
	}
	fx.outsideUntouched(t)
	if ctimeOf(t, filepath.Join(fx.dir, "sub", "x")) == fx.own {
		t.Error("the scope's own file wasn't handed to its uid")
	}
	if _, err := os.Lstat(filepath.Join(fx.dir, "dangling")); err != nil {
		t.Errorf("the dangling link: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(fx.outside), "..", "nothing")); err == nil {
		t.Error("a dangling link's target was created")
	}
}

// covers L1 (sweep 2026-11-27) — the race: the scope's uid swaps a
// directory for a link to a directory outside, back and forth, while xbind
// walks; nothing outside is ever chowned.
func TestChownScopeDataSwapRace(t *testing.T) {
	fx := newUIDFx(t, false)
	var stop atomic.Bool
	finished := make(chan struct{})
	sub, lnk := filepath.Join(fx.dir, "sub"), filepath.Join(fx.dir, "sub.l")
	if err := os.Symlink(fx.outside, lnk); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(finished)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, sub, unix.AT_FDCWD, lnk, unix.RENAME_EXCHANGE)
		}
	}()
	for i := 0; i < 300; i++ {
		fx.a.chownScopeData(fx.dir, "apps/calendar")
	}
	stop.Store(true)
	<-finished
	fx.outsideUntouched(t)
}

// covers L1 (sweep 2026-11-27) — the same where xbind calls it: every
// provision (each rescan) of a tier-2 workspace hands each scope's data
// directory, data/resources/<scope key>, to the scope's uid.
func TestProvisionChownsNoLink(t *testing.T) {
	b := testBroker(t)
	root := b.Reg.Root
	nsWrite(t, root, map[string]string{"data/outside/victim": "VICTIM", "data/resources/apps~calendar/own": "own"})
	victim := filepath.Join(root, "data", "outside", "victim")
	if err := os.Symlink(victim, filepath.Join(root, "data", "resources", "apps~calendar", "abs")); err != nil {
		t.Fatal(err)
	}
	b.uids = &uidAllocator{path: filepath.Join(root, ".xbin", "uids.json"), next: uidBase, byKey: map[string]int{"apps/calendar": os.Getuid()}}
	before, own := ctimeOf(t, victim), ctimeOf(t, filepath.Join(root, "data", "resources", "apps~calendar", "own"))
	time.Sleep(20 * time.Millisecond)
	b.Provision()
	if ctimeOf(t, victim) != before {
		t.Error("a provision chowned what a link in the scope's data directory names")
	}
	if ctimeOf(t, filepath.Join(root, "data", "resources", "apps~calendar", "own")) == own {
		t.Error("a provision didn't hand the scope's own file to its uid")
	}
}
