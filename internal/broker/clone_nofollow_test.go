package broker

import (
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
)

// Clone and what the source's writers can do (the sweep of 2026-11-27, C3):
// the source is a tile its writers change while xbind, on the host with its
// own rights, copies it. Nothing outside the source may land in the copy,
// whatever is swapped in mid-walk; a link in the source is copied as a
// link, never followed.

// cloneFx is testBroker with a secret where a link out of the source
// reaches (.xbin/token, data/outside/victim) and a clone call as the owner.
type cloneFx struct {
	b       *Broker
	root    string
	src     string // apps/calendar's directory
	token   string
	outside string
}

func newCloneFx(t *testing.T) *cloneFx {
	t.Helper()
	b := testBroker(t)
	fx := &cloneFx{b: b, root: b.Reg.Root}
	fx.src = filepath.Join(fx.root, "apps", "calendar")
	fx.token = filepath.Join(fx.root, ".xbin", "token")
	fx.outside = filepath.Join(fx.root, "data", "outside")
	nsWrite(t, fx.root, map[string]string{".xbin/token": "OWNER-TOKEN", "data/outside/victim": "VICTIM"})
	return fx
}

// clone POSTs /clone as the owner, giving up after 20 s (a FIFO opened
// would block it).
func (fx *cloneFx) clone(t *testing.T, from, to string) (int, string) {
	t.Helper()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		r := httptest.NewRequest("POST", "/clone", strings.NewReader(fmt.Sprintf(`{"from":%q,"to":%q}`, from, to)))
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true}))
		w := httptest.NewRecorder()
		fx.b.apiClone(w, r)
		done <- w
	}()
	select {
	case w := <-done:
		return w.Code, w.Body.String()
	case <-time.After(20 * time.Second):
		t.Fatalf("clone %s → %s blocked", from, to)
		return 0, ""
	}
}

// leaked reports a regular file under dir holding what is outside the
// source (the token, the victim).
func leaked(t *testing.T, dir string) string {
	t.Helper()
	var found string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "OWNER-TOKEN") || strings.Contains(string(b), "VICTIM") {
			found = p
		}
		return nil
	})
	return found
}

func (fx *cloneFx) untouched(t *testing.T) {
	t.Helper()
	if b, err := os.ReadFile(fx.token); err != nil || string(b) != "OWNER-TOKEN" {
		t.Errorf(".xbin/token changed: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(fx.outside, "victim")); err != nil || string(b) != "VICTIM" {
		t.Errorf("data/outside/victim changed: %q %v", b, err)
	}
	if ents, _ := os.ReadDir(fx.outside); len(ents) != 1 {
		t.Errorf("data/outside holds %v: something was made outside the new tile", ents)
	}
}

// covers C3 (sweep 2026-11-27) — clone copies a link as a link, whatever it
// names (a file outside, absolute or relative, nothing, a directory outside,
// a file or a directory inside), never what it names; a FIFO is left out
// and doesn't block the copy; the in-tile files and directories are copied.
func TestCloneCopiesLinksAsLinks(t *testing.T) {
	fx := newCloneFx(t)
	nsWrite(t, fx.src, map[string]string{"dist/app.js": "console.log(1)\n"})
	links := map[string]string{
		"abs":      fx.token,
		"rel":      "../../.xbin/token",
		"dangling": filepath.Join(fx.root, "data", "created"),
		"dirlink":  fx.outside,
		"inside":   "index.html",
		"assets":   "dist",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(fx.src, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(fx.src, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body := fx.clone(t, "apps/calendar", "apps/planner"); code != 200 {
		t.Fatalf("clone: %d %s", code, body)
	}
	dst := filepath.Join(fx.root, "apps", "planner")
	for name, target := range links {
		if got, err := os.Readlink(filepath.Join(dst, name)); err != nil || got != target {
			t.Errorf("the copy's %s: %q %v, want a link to %q", name, got, err, target)
		}
	}
	if _, err := os.Lstat(filepath.Join(dst, "fifo")); err == nil {
		t.Error("the FIFO was copied")
	}
	if b, err := os.ReadFile(filepath.Join(dst, "dist", "app.js")); err != nil || string(b) != "console.log(1)\n" {
		t.Errorf("dist/app.js: %q %v", b, err)
	}
	if p := leaked(t, dst); p != "" {
		t.Errorf("%s in the copy holds what a link names", p)
	}
	fx.untouched(t)
}

// covers C3 (sweep 2026-11-27) — the race: a writer of the source swaps one
// of its directories for a link to a directory outside, back and forth
// (RENAME_EXCHANGE), while it is cloned again and again. No copy ever holds
// the outside file.
func TestCloneSourceSwapRace(t *testing.T) {
	fx := newCloneFx(t)
	nsWrite(t, fx.src, map[string]string{"zz/victim": "IN"})
	if err := os.Symlink(fx.outside, filepath.Join(fx.src, "zz.l")); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, filepath.Join(fx.src, "zz"), unix.AT_FDCWD, filepath.Join(fx.src, "zz.l"), unix.RENAME_EXCHANGE)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	for i := 0; i < 60; i++ {
		to := fmt.Sprintf("apps/c%d", i)
		fx.clone(t, "apps/calendar", to)
		if p := leaked(t, filepath.Join(fx.root, filepath.FromSlash(to))); p != "" {
			t.Errorf("attempt %d: %s holds the file outside the source", i, p)
			break
		}
	}
	stop.Store(true)
	<-done
	fx.untouched(t)
}

// covers C3, H2 (sweep 2026-11-27) — the copy's path rewrite reads and
// writes the new tile's files, and the new tile can sit in a tree a session
// still writes (a former tile's): a writer there flipping a copied file
// with a link to a file outside that holds the source's path, while the
// rewrite runs, never gets that file rewritten — xbind on the host would
// otherwise rewrite any file it can write that names the source (the
// workspace's grants).
func TestCloneRewriteSwapRace(t *testing.T) {
	fx := newCloneFx(t)
	nsWrite(t, fx.root, map[string]string{"data/outside/victim": "VICTIM grant apps/calendar\n"})
	for i := 0; i < 40; i++ {
		nsWrite(t, fx.src, map[string]string{fmt.Sprintf("f%02d.js", i): "fetch('/api/apps/calendar/x')\n"})
		if err := os.Symlink(filepath.Join(fx.outside, "victim"), filepath.Join(fx.src, fmt.Sprintf("f%02d.js.l", i))); err != nil && !os.IsExist(err) {
			t.Fatal(err)
		}
	}
	for i := 0; i < 15; i++ {
		to := fmt.Sprintf("apps/r%d", i)
		dst := filepath.Join(fx.root, filepath.FromSlash(to))
		var stop atomic.Bool
		done := make(chan struct{})
		go func() { // the session's writer in the new tile's tree
			defer close(done)
			for !stop.Load() {
				for j := 0; j < 40; j++ {
					a := filepath.Join(dst, fmt.Sprintf("f%02d.js", j))
					_ = unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, a+".l", unix.RENAME_EXCHANGE)
				}
			}
		}()
		fx.clone(t, "apps/calendar", to)
		stop.Store(true)
		<-done
		if b, _ := os.ReadFile(filepath.Join(fx.outside, "victim")); string(b) != "VICTIM grant apps/calendar\n" {
			t.Fatalf("attempt %d: the rewrite wrote through a link: data/outside/victim is %q", i, b)
		}
	}
}

// covers H2 (sweep 2026-11-27) — clone's target is made beneath the
// workspace following no link: with a link on the way to it (a former
// tile's directory swapped for a link to data/), the clone is refused and
// nothing is made or written where the link points.
func TestCloneTargetBeneathALink(t *testing.T) {
	fx := newCloneFx(t)
	if err := os.Symlink(fx.outside, filepath.Join(fx.root, "apps", "gone")); err != nil {
		t.Fatal(err)
	}
	code, body := fx.clone(t, "apps/calendar", "apps/gone/sub")
	if code == 200 {
		t.Errorf("clone beneath a link: 200 %s", body)
	}
	if _, err := os.Lstat(filepath.Join(fx.outside, "sub")); err == nil {
		t.Error("the clone was written where the link points")
	}
	if fi, err := os.Lstat(filepath.Join(fx.root, "apps", "gone")); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("apps/gone is no longer the link: %v %v", fi, err)
	}
	fx.untouched(t)
}

// covers C3 (sweep 2026-11-27) — the swap at the worst moment, by the walk's
// hook: a directory of the source listed as one and swapped for a link to a
// directory outside just before it is opened is never entered — the clone
// fails, its directory goes, nothing of the outside is copied; a copied
// file swapped for a link (or for another file) between the rewrite's read
// and its write is not written through.
func TestCloneSwapAtTheHook(t *testing.T) {
	fx := newCloneFx(t)
	nsWrite(t, fx.src, map[string]string{"zz/victim": "IN"})
	swap := func(dir, a string) {
		if err := unix.Renameat2(unix.AT_FDCWD, filepath.Join(dir, a), unix.AT_FDCWD, filepath.Join(dir, a+".l"), unix.RENAME_EXCHANGE); err != nil {
			t.Error(err)
		}
	}
	// zz listed as a directory, then — just before it is opened — moved out of
	// the source and a link to the outside directory renamed in from
	// elsewhere: nothing at any later name of the source trips the copy, so
	// only an open that refuses the link keeps the outside file out (an
	// exchange would leave the directory at zz.l, failing the copy later).
	link := filepath.Join(fx.root, "apps", "zz.l")
	if err := os.Symlink(fx.outside, link); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(fx.root, "apps", "zz.saved")
	walkHook = func(stage, dir, name string) {
		if stage == "open" && name == "zz" && dir == fx.src {
			if err := os.Rename(filepath.Join(dir, "zz"), saved); err != nil {
				t.Error(err)
			}
			if err := os.Rename(link, filepath.Join(dir, "zz")); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(func() { walkHook = nil })
	code, body := fx.clone(t, "apps/calendar", "apps/hooked")
	walkHook = nil
	if p := leaked(t, filepath.Join(fx.root, "apps", "hooked")); p != "" {
		t.Errorf("%s holds the file outside the source: the directory link was entered", p)
	}
	if code == 200 || !strings.Contains(body, "changed while it was read") {
		t.Errorf("clone with zz swapped for a link before it is opened: %d %s", code, body)
	}
	if _, err := os.Lstat(filepath.Join(fx.root, "apps", "hooked")); err == nil {
		t.Error("the failed clone's directory is still there")
	}
	if err := os.Remove(filepath.Join(fx.src, "zz")); err != nil { // back
		t.Fatal(err)
	}
	if err := os.Rename(saved, filepath.Join(fx.src, "zz")); err != nil {
		t.Fatal(err)
	}

	// the rewrite: app.js names the source; between its read and its write a
	// session swaps it for a link to a file outside that names the source too
	nsWrite(t, fx.root, map[string]string{"data/outside/victim": "VICTIM apps/calendar\n"})
	nsWrite(t, fx.src, map[string]string{"app.js": "fetch('/api/apps/calendar/x')\n", "other.js": "x\n"})
	if err := os.Symlink(filepath.Join(fx.outside, "victim"), filepath.Join(fx.src, "app.js.l")); err != nil {
		t.Fatal(err)
	}
	for i, how := range []string{"link", "file"} {
		walkHook = func(stage, dir, name string) {
			if stage != "write" || name != "app.js" {
				return
			}
			if how == "link" {
				swap(dir, "app.js")
				return
			}
			if err := os.Rename(filepath.Join(dir, "other.js"), filepath.Join(dir, "app.js")); err != nil {
				t.Error(err)
			}
		}
		code, body := fx.clone(t, "apps/calendar", fmt.Sprintf("apps/rw%d", i))
		if code == 200 || !strings.Contains(body, "changed while it was read") {
			t.Errorf("%s swapped in between the rewrite's read and write: %d %s", how, code, body)
		}
		if b, _ := os.ReadFile(filepath.Join(fx.outside, "victim")); string(b) != "VICTIM apps/calendar\n" {
			t.Errorf("%s: the rewrite wrote through it: %q", how, b)
		}
	}
	walkHook = nil
	if code, body := fx.clone(t, "apps/calendar", "apps/plain"); code != 200 {
		t.Fatalf("clone without a swap: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(fx.root, "apps", "plain", "app.js")); string(b) != "fetch('/api/apps/plain/x')\n" {
		t.Errorf("the rewrite of app.js: %q", b)
	}
	if got, _ := os.Readlink(filepath.Join(fx.root, "apps", "plain", "app.js.l")); got != filepath.Join(fx.outside, "victim") {
		t.Errorf("app.js.l in the copy: %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(fx.outside, "victim")); string(b) != "VICTIM apps/calendar\n" {
		t.Errorf("the rewrite followed app.js.l: %q", b)
	}
}

// covers C3, H2 (sweep 2026-11-27) — the same on a kernel without openat2.
func TestCloneFollowsNoLinkFallback(t *testing.T) {
	defer fsutil.SetFallbackForTests(true)()
	t.Run("links", TestCloneCopiesLinksAsLinks)
	t.Run("hook", TestCloneSwapAtTheHook)
	t.Run("target", TestCloneTargetBeneathALink)
	t.Run("race", TestCloneSourceSwapRace)
}

// covers H2, F3 (sweep 2026-11-27) — the new tile's directory swapped right
// after its mkdir, for a link to a directory outside or for a directory with
// files: the creation is refused; the link is removed (itself, never what it
// names), the directory with files is someone's and stays; nothing outside
// is written or removed.
func TestMakeTileDirSwappedAfterMkdir(t *testing.T) {
	fx := newCloneFx(t)
	for _, how := range []string{"link", "full dir"} {
		walkHook = func(stage, dir, name string) {
			if stage != "made" {
				return
			}
			p := filepath.Join(dir, name)
			if err := os.Remove(p); err != nil {
				t.Error(err)
			}
			if how == "link" {
				if err := os.Symlink(fx.outside, p); err != nil {
					t.Error(err)
				}
				return
			}
			nsWrite(t, p, map[string]string{"planted": "x"})
		}
		code, body := fx.clone(t, "apps/calendar", "apps/swapped")
		walkHook = nil
		if code != 409 {
			t.Errorf("%s swapped in after the mkdir: %d %s, want 409", how, code, body)
		}
		_, err := os.Lstat(filepath.Join(fx.root, "apps", "swapped"))
		switch {
		case how == "link" && err == nil:
			t.Error("the link swapped in is still there")
		case how != "link":
			if b, err := os.ReadFile(filepath.Join(fx.root, "apps", "swapped", "planted")); err != nil || string(b) != "x" {
				t.Errorf("the directory swapped in was removed: %q %v", b, err)
			}
			if err := os.RemoveAll(filepath.Join(fx.root, "apps", "swapped")); err != nil {
				t.Fatal(err)
			}
		}
		fx.untouched(t)
	}
}
