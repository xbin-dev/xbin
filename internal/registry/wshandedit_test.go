package registry

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// saveByHand saves root's xbin.json as a person's editor or git does: in place,
// or as a new file renamed over it.
func saveByHand(t *testing.T, root, text string, inPlace bool) {
	t.Helper()
	p := manifestPath(root)
	if !inPlace {
		p += "~"
	}
	err := os.WriteFile(p, []byte(text), 0o644)
	if err == nil && !inPlace {
		err = os.Rename(p, manifestPath(root))
	}
	if err != nil {
		t.Error(err)
	}
}

// hook sets one of the manifest's test hooks to run do once.
func hook(t *testing.T, at *func(), do func()) {
	*at = func() { *at = nil; do() }
	t.Cleanup(func() { *at = nil })
}

// approve is xbind's change of the manifest: a grant.
func approve(r *Registry, n *int) error {
	return r.MutateWorkspace(func(ws *WorkspaceManifest) {
		*n++
		ws.Grants = append(ws.Grants, Grant{From: "apps/a", Target: "apps/b", Role: "reader"})
	})
}

// A person saves the workspace's xbin.json (an import, a resource), and before
// the scan that reads it is over, or in the middle of xbind's own write, a
// grant is approved: the file holds both afterwards, and so does the registry.
func TestWorkspaceManifestTakesAHandEditIn(t *testing.T) {
	const was = `{"schema":1,"importMap":{"old":"/c/apps/a/old.js"}}`
	const byHand = "{\"schema\":1,\n  // a library of ours\n  \"importMap\":{\"old\":\"/c/apps/a/old.js\",\"hand\":\"/c/apps/a/hand.js\"}}\n"
	for _, c := range []struct {
		name  string
		save  func(t *testing.T, root string, save func())
		calls int
	}{
		{"before the change", func(t *testing.T, root string, save func()) { save() }, 1},
		{"while the change is journaled", func(t *testing.T, root string, save func()) { hook(t, &afterManifestJournal, save) }, 2},
		{"right after the write", func(t *testing.T, root string, save func()) { hook(t, &afterManifestWrite, save) }, 2},
		{"cut short, and gone on with", func(t *testing.T, root string, save func()) {
			saveByHand(t, root, byHand[:40], true)
			hook(t, &manifestWait, save)
		}, 1},
		{"taken away first", func(t *testing.T, root string, save func()) {
			if err := os.Remove(manifestPath(root)); err != nil {
				t.Fatal(err)
			}
			hook(t, &manifestWait, save)
		}, 1},
	} {
		for _, inPlace := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, in place %v", c.name, inPlace), func(t *testing.T) {
				root, r := wsRoot(t, was)
				c.save(t, root, func() { saveByHand(t, root, byHand, inPlace) })
				calls := 0
				if err := approve(r, &calls); err != nil {
					t.Fatal(err)
				}
				if calls != c.calls {
					t.Errorf("the change was made %d times, want %d", calls, c.calls)
				}
				both := func(what string) {
					t.Helper()
					ws := r.Workspace()
					if ws.ImportMap["hand"] == "" || ws.ImportMap["old"] == "" || len(ws.Grants) != 1 {
						t.Errorf("%s: imports %v, grants %v: want the person's import and one grant", what, ws.ImportMap, ws.Grants)
					}
				}
				both("the registry")
				if err := r.Rescan(); err != nil {
					t.Fatal(err)
				}
				both("the file, read again")
				if _, err := os.Lstat(ManifestJournal(root)); !os.IsNotExist(err) {
					t.Errorf("a journal is left: %v", err)
				}
			})
		}
	}
}

// A file a person broke is theirs to mend: a change says what is wrong with it
// and leaves it, and the manifest in effect stays. Mended, it is taken in.
func TestWorkspaceManifestBrokenByHand(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1,"importMap":{"old":"/o"}}`)
	const broken = `{"schema":1,"importMap":{"old":"/o","hand":"/h"}`
	saveByHand(t, root, broken, true)
	calls := 0
	err := approve(r, &calls)
	if err == nil || !strings.Contains(err.Error(), "xbin.json doesn't parse") || calls != 0 {
		t.Errorf("%v (%d calls), want it refused for what the file holds", err, calls)
	}
	if got := readFile(t, manifestPath(root)); got != broken {
		t.Errorf("what the person wrote is gone: %q", got)
	}
	if ws := r.Workspace(); ws.ImportMap["old"] != "/o" || len(ws.Grants) != 0 {
		t.Errorf("the manifest in effect: %+v", ws)
	}
	saveByHand(t, root, broken+"}", true)
	if err := approve(r, &calls); err != nil {
		t.Fatal(err)
	}
	if ws := r.Workspace(); ws.ImportMap["hand"] != "/h" || len(ws.Grants) != 1 {
		t.Errorf("mended: %+v", ws)
	}
}

// A file that is gone (and stays so) is written anew from the manifest in
// effect, with nothing of it lost. A change that is refused changes nothing.
func TestWorkspaceManifestGone(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1,"importMap":{"old":"/o"}}`)
	if err := os.Remove(manifestPath(root)); err != nil {
		t.Fatal(err)
	}
	calls := 0
	if err := approve(r, &calls); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if ws := r.Workspace(); ws.ImportMap["old"] != "/o" || len(ws.Grants) != 1 {
		t.Errorf("written anew: %+v", ws)
	}
	before, sealed := readFile(t, manifestPath(root)), (*SealedRowError)(nil)
	err := r.MutateWorkspace(func(ws *WorkspaceManifest) {
		ws.ImportMap["more"] = "/m"
		ws.Grants = append(ws.Grants, Grant{From: "xbin/agent", Target: "apps/b", Role: "reader"})
	})
	if !errors.As(err, &sealed) || readFile(t, manifestPath(root)) != before || r.Workspace().ImportMap["more"] != "" {
		t.Errorf("a refused change: %v, imports %v", err, r.Workspace().ImportMap)
	}
}

// Something that saves the file each time xbind has written it ends in an
// error, not in a change nobody is told is gone.
func TestWorkspaceManifestSavedAgainAndAgain(t *testing.T) {
	root, r := wsRoot(t, `{"schema":1}`)
	n := 0
	afterManifestWrite = func() { n++; saveByHand(t, root, fmt.Sprintf(`{"schema":1,"importMap":{"n":"/%d"}}`, n), false) }
	t.Cleanup(func() { afterManifestWrite = nil })
	calls := 0
	if err := approve(r, &calls); err == nil || calls != manifestTries || len(r.Workspace().Grants) != 0 {
		t.Errorf("%v after %d tries, grants %v", err, calls, r.Workspace().Grants)
	}
	if got := readFile(t, manifestPath(root)); !strings.Contains(got, fmt.Sprintf(`"/%d"`, n)) {
		t.Errorf("the last save isn't there: %q", got)
	}
}

// A person saves the file at any moment of a change of xbind's: what they saved
// stands, with xbind's change in it when it came after. XBIN_STRESS_SAVES=20000
// makes it a measurement, of saves made in place too: a program that has the
// file open and takes longer than it is waited for isn't held to anything.
func TestWorkspaceManifestLosesNoHandEdit(t *testing.T) {
	saves, measure := 200, false
	if n, err := strconv.Atoi(os.Getenv("XBIN_STRESS_SAVES")); err == nil && n > 0 {
		saves, measure = n, true
	}
	for _, inPlace := range []bool{false, true} {
		if inPlace && !measure {
			continue
		}
		t.Run(fmt.Sprintf("in place %v", inPlace), func(t *testing.T) {
			t.Parallel()
			root, r := wsRoot(t, `{"schema":1}`)
			lost, first := 0, ""
			took := time.Millisecond // xbind's change, the last one
			for i := range saves {
				start, wait, done := time.Now(), rand.N(took), make(chan struct{})
				go func() {
					defer close(done)
					for time.Since(start) < wait { // (a sleep is far too coarse)
					}
					saveByHand(t, root, fmt.Sprintf(`{"schema":1,"importMap":{"hand":"/%d"}}`, i), inPlace)
				}()
				if err := r.MutateWorkspace(func(ws *WorkspaceManifest) { ws.LifecycleAt = map[string]string{"apps/a": strconv.Itoa(i)} }); err != nil {
					t.Fatal(err)
				}
				took = time.Since(start)
				<-done
				if got := readFile(t, manifestPath(root)); !strings.Contains(got, fmt.Sprintf(`"/%d"`, i)) {
					if lost++; first == "" {
						first = fmt.Sprintf("%d: %q", i, got)
					}
				}
			}
			t.Logf("%d saves by hand, %d of them lost", saves, lost)
			if lost > 0 && !inPlace {
				t.Errorf("%d of %d lost, the first %s", lost, saves, first)
			}
		})
	}
}
