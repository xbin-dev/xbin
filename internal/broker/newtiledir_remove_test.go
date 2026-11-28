package broker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// A failed creation removes what it made, never what is at the name now
// (fix round of the 2026-11-27 sweep, F3): a writer of the parent tree can
// rename something else into the name — a directory holding a nested
// tile's source — right after the mkdir or before the removal.

// keepDir makes apps/former/keep holding a file of someone else's (a nested
// tile's source, readable) and returns its path.
func keepDir(t *testing.T, fx *cloneFx) string {
	t.Helper()
	nsWrite(t, fx.root, map[string]string{"apps/former/keep/src/main.go": "package main // someone's\n"})
	return filepath.Join(fx.root, "apps", "former", "keep")
}

func keptIntact(t *testing.T, dir string) {
	t.Helper()
	if b, err := os.ReadFile(filepath.Join(dir, "src", "main.go")); err != nil || string(b) != "package main // someone's\n" {
		t.Errorf("a failed creation removed someone's files at %s: %q %v", dir, b, err)
	}
}

// covers F3 (sweep 2026-11-27 fix round) — the new tile's directory swapped,
// right after its mkdir, for a directory renamed in with someone's files:
// the creation is refused and that directory is left as it is.
func TestMakeTileDirRemovesOnlyWhatItMade(t *testing.T) {
	fx := newCloneFx(t)
	keep := keepDir(t, fx)
	walkHook = func(stage, dir, name string) {
		if stage != "made" {
			return
		}
		p := filepath.Join(dir, name)
		if err := os.Remove(p); err != nil {
			t.Error(err)
		}
		if err := os.Rename(keep, p); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { walkHook = nil })
	code, body := fx.clone(t, "apps/calendar", "apps/former/new")
	walkHook = nil
	if code == 200 {
		t.Errorf("clone with someone's directory renamed in: 200 %s", body)
	}
	keptIntact(t, filepath.Join(fx.root, "apps", "former", "new"))
}

// covers F3 (sweep 2026-11-27 fix round) — a clone that fails after it began
// to copy removes its own directory through the descriptor it holds: the
// directory moved away meanwhile and someone's renamed in at the name, it is
// the moved copy that is emptied, and someone's files stay.
func TestRemoveTileDirRemovesOnlyWhatItMade(t *testing.T) {
	fx := newCloneFx(t)
	keep := keepDir(t, fx)
	nsWrite(t, fx.src, map[string]string{"zz/victim": "IN"})
	if err := os.Symlink(fx.outside, filepath.Join(fx.src, "zz.l")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(fx.root, "apps", "former", "new")
	moved := filepath.Join(fx.root, "apps", "former", "moved")
	walkHook = func(stage, dir, name string) {
		if stage != "open" || name != "zz" || dir != fx.src {
			return
		}
		// a session moves the copy away and renames someone's directory in…
		if err := os.Rename(dst, moved); err != nil {
			t.Error(err)
		}
		if err := os.Rename(keep, dst); err != nil {
			t.Error(err)
		}
		// …and the source's writer makes the copy fail
		if err := unix.Renameat2(unix.AT_FDCWD, filepath.Join(dir, "zz"), unix.AT_FDCWD, filepath.Join(dir, "zz.l"), unix.RENAME_EXCHANGE); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { walkHook = nil })
	code, body := fx.clone(t, "apps/calendar", "apps/former/new")
	walkHook = nil
	if code == 200 {
		t.Fatalf("the clone didn't fail: %s", body)
	}
	keptIntact(t, dst)
	if ents, err := os.ReadDir(moved); err != nil || len(ents) != 0 {
		t.Errorf("the failed copy (moved away) wasn't emptied: %v %v", ents, err)
	}
}

// covers F3 (sweep 2026-11-27 fix round) — creations racing at one path:
// /create against /create, clone against clone, clone against /create. One
// wins, the other is refused, and nothing of the winner's is removed.
func TestConcurrentCreatorsOneWins(t *testing.T) {
	fx := newCloneFx(t)
	create := func(p string) (int, string) {
		return (&createFx{b: fx.b, root: fx.root}).post(t, fx.b.apiCreate, ownerP, fmt.Sprintf(`{"path":%q,"runtime":"go"}`, p))
	}
	clone := func(p string) (int, string) { return fx.clone(t, "apps/calendar", p) }
	pairs := map[string][2]func(string) (int, string){
		"create+create": {create, create},
		"clone+clone":   {clone, clone},
		"clone+create":  {clone, create},
	}
	for name, pair := range pairs {
		for i := 0; i < 25; i++ {
			p := fmt.Sprintf("apps/race-%s-%d", strings.ReplaceAll(name, "+", "-"), i)
			var wg sync.WaitGroup
			var codes [2]int
			var bodies [2]string
			start := make(chan struct{})
			for j := range 2 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					codes[j], bodies[j] = pair[j](p)
				}()
			}
			close(start)
			wg.Wait()
			won := 0
			for _, c := range codes {
				if c == 200 {
					won++
				}
			}
			if won != 1 {
				t.Errorf("%s at %s: answers %v (%s | %s), want exactly one 200", name, p, codes, bodies[0], bodies[1])
				continue
			}
			if _, err := os.Lstat(filepath.Join(fx.root, filepath.FromSlash(p), "xbin.json")); err != nil {
				t.Errorf("%s at %s: the winner's xbin.json is gone: %v", name, p, err)
			}
		}
	}
}
