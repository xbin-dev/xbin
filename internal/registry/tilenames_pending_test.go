package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
	"golang.org/x/sys/unix"
)

// failOpen makes the scan's open of each of dirs fail with errno until the
// returned func is called (or the test ends).
func failOpen(t *testing.T, errno syscall.Errno, dirs ...string) (heal func()) {
	t.Helper()
	old := openDir
	openDir = func(d *fsutil.Dir, rel string) (*fsutil.Dir, error) {
		if slices.Contains(dirs, rel) {
			return nil, &os.PathError{Op: "openat", Path: rel, Err: errno}
		}
		return old(d, rel)
	}
	heal = func() { openDir = old }
	t.Cleanup(heal)
	return heal
}

// failList makes the walk's listing, and the scan's open, of each of dirs
// fail with errno (a directory the disk can't read).
func failList(t *testing.T, errno syscall.Errno, dirs ...string) (heal func()) {
	t.Helper()
	healOpen := failOpen(t, errno, dirs...)
	listFails = func(rel string) error {
		if slices.Contains(dirs, rel) {
			return &os.PathError{Op: "readdirent", Path: rel, Err: errno}
		}
		return nil
	}
	heal = func() { healOpen(); listFails = nil }
	t.Cleanup(heal)
	return heal
}

func tableOf(t *testing.T, root string) namesFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if err != nil {
		t.Fatalf("the table: %v", err)
	}
	var f namesFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func pendingPaths(f namesFile) []string {
	var out []string
	for _, m := range f.Pending {
		out = append(out, m.Path)
	}
	return out
}

func mustRegistered(t *testing.T, r *Registry, p string) {
	t.Helper()
	if _, ok := r.Component(p); !ok {
		nr, _ := r.NameRefusalOf(p)
		t.Fatalf("%s is not registered: %s", p, nr.Message(nil))
	}
}

func mustInert(t *testing.T, r *Registry, p string) NameRefusal {
	t.Helper()
	nr, ok := r.NameRefusalOf(p)
	if !ok {
		_, reg := r.Component(p)
		t.Fatalf("%s is not inert (registered %v)", p, reg)
	}
	return nr
}

// The first boot is one scan, and it writes the table: a directory it could
// not open is pending, the mark survives restarts, and the scan that reads
// it admits the tile there as the first boot would — its own state is not
// "unexplained" (fifth review F2; the fourth's B4).
func TestFirstBootPendingTileIsAdmittedWhenRead(t *testing.T) {
	root := t.TempDir()
	const tile = "apps/handmade" // no owner entry, no record
	writeWS(t, root, map[string]string{
		tile + "/xbin.json":                        `{"runtime":"go"}`,
		"apps/other/xbin.json":                     `{}`,
		".xbin/build/" + util.CompKey(tile) + "/x": "build",
		".xbin/log/" + util.CompKey(tile) + ".log": "log",
	})
	heal := failOpen(t, syscall.EIO, tile)
	r, err := Open(root)
	if err != nil {
		t.Fatalf("first boot: %v", err)
	}
	f := tableOf(t, root)
	if !slices.Equal(pendingPaths(f), []string{tile}) || !f.Pending[0].Unread || !strings.Contains(f.Pending[0].Why, "input/output error") {
		t.Fatalf("the first scan's table: %+v", f)
	}
	if !slices.Contains(f.Tiles, "apps/other") || slices.Contains(f.Tiles, tile) {
		t.Fatalf("claims: %v", f.Tiles)
	}
	since := f.Pending[0].Since
	if err := r.Rescan(); err != nil { // the same error again
		t.Fatal(err)
	}
	if r, err = Open(root); err != nil { // a restart while it is pending
		t.Fatal(err)
	}
	if f := tableOf(t, root); !slices.Equal(pendingPaths(f), []string{tile}) || f.Pending[0].Since != since {
		t.Fatalf("the mark after a restart: %+v", f.Pending)
	}
	if p := r.PendingDirs(); len(p) != 1 || p[0].Path != tile || !p[0].Unread {
		t.Fatalf("PendingDirs: %+v", p)
	}
	heal() // the disk is fine again
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, tile)
	if nr := r.NameRefusals(); len(nr) != 0 {
		t.Fatalf("inert: %+v", nr)
	}
	f = tableOf(t, root)
	if len(f.Pending) != 0 || !slices.Contains(f.Tiles, tile) {
		t.Fatalf("the table once read: %+v", f)
	}
	r.RefreshUnexplained()
	for _, s := range r.UnexplainedState() {
		if strings.Contains(s, util.CompKey(tile)) {
			t.Errorf("the tile's own state is unexplained: %s", s)
		}
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if r, err = Open(root); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, tile)
	if b2, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile)); string(b2) != string(b) {
		t.Errorf("a scan and a restart that changed nothing rewrote the table:\n%s\n→\n%s", b, b2)
	}
}

// Fifth review F2 (the reviewer's probe): a route's claim — and its undo —
// during a degraded first boot writes a table that keeps the pending mark;
// the tile whose directory failed is registered at the next start.
func TestACreateDuringADegradedFirstBootStrandsNothing(t *testing.T) {
	for _, act := range []string{"claim", "claim+unclaim"} {
		t.Run(act, func(t *testing.T) {
			root := t.TempDir()
			const tile = "apps/handmade"
			writeWS(t, root, map[string]string{
				tile + "/xbin.json":                        `{"runtime":"go"}`,
				"apps/other/xbin.json":                     `{}`,
				".xbin/build/" + util.CompKey(tile) + "/x": "build",
				".xbin/log/" + util.CompKey(tile) + ".log": "log",
			})
			heal := failOpen(t, syscall.EIO, tile)
			r, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.ClaimNew("apps/brand-new"); err != nil {
				t.Fatal(err)
			}
			if act == "claim+unclaim" {
				if err := r.Unclaim("apps/brand-new"); err != nil {
					t.Fatal(err)
				}
			}
			if f := tableOf(t, root); !slices.Equal(pendingPaths(f), []string{tile}) {
				t.Fatalf("the route's save lost the mark: %+v", f)
			}
			heal()
			if r, err = Open(root); err != nil {
				t.Fatal(err)
			}
			mustRegistered(t, r, tile)
		})
	}
}

// Fifth review F3 (the reviewer's probe): a chain of directories in a
// member's tile past PATH_MAX is an answer, not pending — the first boot
// ends with its scan, and from then on a new '~' directory and a new one
// taking a name with unexplained state are refused.
func TestALongPathDoesNotKeepTheFirstBootOpen(t *testing.T) {
	root := t.TempDir()
	const gone = "apps/removed-before"
	writeWS(t, root, map[string]string{
		"apps/mine/xbin.json":                        `{}`,
		"data/vault/" + util.CompKey(gone) + ".json": `{"K":"secret"}`,
	})
	seg := strings.Repeat("d", 200)
	deepChain(t, filepath.Join(root, "apps", "mine"), seg, 4300)
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	f := tableOf(t, root)
	if len(f.Pending) != 0 {
		t.Fatalf("a path past PATH_MAX is pending: %+v", f.Pending)
	}
	writeWS(t, root, map[string]string{
		"apps/new~tilde/xbin.json": `{}`,
		gone + "/xbin.json":        `{}`,
	})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr := mustInert(t, r, "apps/new~tilde"); !nr.Tilde {
		t.Errorf("the '~' newcomer: %+v", nr)
	}
	if nr := mustInert(t, r, gone); len(nr.Unexplained) == 0 {
		t.Errorf("the newcomer on the removed tile's name: %+v", nr)
	}
	mustRegistered(t, r, "apps/mine")
}

// A pending directory keeps nothing else on first-boot rules: a ground
// newcomer outside it is refused at once (its unexplained state), while the
// tiles beneath the pending directory are admitted as known when it is read.
func TestPendingDirectoryIsItsOwnSubtreeOnly(t *testing.T) {
	root := t.TempDir()
	const (
		pend    = "apps/vault"
		inside1 = "apps/vault/one"
		inside2 = "apps/vault/two~old" // a '~' known from before: admitted
		removed = "apps/removed-tile"
	)
	writeWS(t, root, map[string]string{
		inside1 + "/xbin.json":                          `{}`,
		inside2 + "/xbin.json":                          `{}`,
		".xbin/term/" + util.CompKey(inside1) + "/up":   "its own layer",
		"data/vault/" + util.CompKey(removed) + ".json": "{}",
		"apps/x/xbin.json":                              `{}`,
	})
	heal := failList(t, syscall.EIO, pend)
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if p := r.PendingDirs(); len(p) != 1 || p[0].Path != pend || !p[0].Unread || !strings.Contains(p[0].Why, "could not be listed") {
		t.Fatalf("pending: %+v", p)
	}
	for _, p := range []string{inside1, inside2} {
		if _, ok := r.Component(p); ok {
			t.Fatalf("%s registered while its directory can't be listed", p)
		}
	}
	// a newcomer outside, ground to the removed tile's name
	writeWS(t, root, map[string]string{removed + "/xbin.json": `{}`, "apps/y~new/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustInert(t, r, removed)
	mustInert(t, r, "apps/y~new")
	if r, err = Open(root); err != nil { // restart while pending
		t.Fatal(err)
	}
	mustInert(t, r, removed)
	heal()
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, inside1)
	mustRegistered(t, r, inside2)
	mustInert(t, r, removed)
	mustInert(t, r, "apps/y~new")
	if p := r.PendingDirs(); len(p) != 0 {
		t.Fatalf("still pending: %+v", p)
	}
	r.RefreshUnexplained()
	for _, s := range r.UnexplainedState() {
		if strings.Contains(s, util.CompKey(inside1)) {
			t.Errorf("a tile admitted from the pending directory has unexplained state: %s", s)
		}
	}
}

// A walked newcomer beneath a directory pending since the first boot is
// held (an inert entry saying so), not decided — then admitted with the
// directory once read. A mark made later, on a directory read before, gives
// nothing beneath it first-boot rules: a newcomer there is under the normal
// ones when it is read.
func TestHeldBeneathUnreadAndNormalBeneathLater(t *testing.T) {
	root := t.TempDir()
	const (
		top     = "apps/top" // a tile whose own directory won't open at the first boot
		nested  = "apps/top/plugins/new~one"
		later   = "apps/later"
		laterIn = "apps/later/x~y"
	)
	writeWS(t, root, map[string]string{top + "/xbin.json": `{}`, later + "/xbin.json": `{}`})
	heal := failOpen(t, syscall.EIO, top)
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{nested + "/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr := mustInert(t, r, nested); nr.Pending != top || !strings.Contains(nr.Message(nil), "not yet") {
		t.Fatalf("the newcomer beneath the unread directory: %+v %s", nr, nr.Message(nil))
	}
	heal()
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, top)
	mustRegistered(t, r, nested) // as the first boot would have: its '~' was there before
	// later: apps/later was read, then its listing fails; a '~' newcomer
	// appears beneath it meanwhile
	heal = failList(t, syscall.EIO, later)
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if p := r.PendingDirs(); len(p) != 1 || p[0].Path != later || p[0].Unread {
		t.Fatalf("the later mark: %+v", p)
	}
	mustRegistered(t, r, later) // kept as the scan before read it
	writeWS(t, root, map[string]string{laterIn + "/xbin.json": `{}`})
	heal()
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr := mustInert(t, r, laterIn); !nr.Tilde {
		t.Errorf("a newcomer beneath a later mark: %+v", nr)
	}
}

// A first scan whose workspace root can't be opened writes nothing and is
// no first boot: the next scan that opens it is.
func TestRootThatWontOpenIsNoFirstBoot(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/a/xbin.json": `{}`, ".xbin/build/" + util.CompKey("apps/a") + "/x": "b"})
	r := &Registry{Root: root}
	old := openRoot
	t.Cleanup(func() { openRoot = old })
	openRoot = func(string) (*fsutil.Dir, error) {
		return nil, &os.PathError{Op: "open", Path: root, Err: syscall.EMFILE}
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if err := r.ClaimNew("apps/b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "data", tileNamesFile)); !os.IsNotExist(err) {
		t.Fatalf("a table before a scan opened the root: %v", err)
	}
	openRoot = old
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, "apps/a")
	if f := tableOf(t, root); !slices.Contains(f.Tiles, "apps/a") || !slices.Contains(f.Tiles, "apps/b") {
		t.Fatalf("the first boot's table: %+v", f)
	}
}

// One classification of what a failed lookup says (fifth review).
func TestLookupClassification(t *testing.T) {
	for errno, want := range map[syscall.Errno]fsutil.Lookup{
		syscall.ENOENT: fsutil.NothingThere, syscall.ENOTDIR: fsutil.NothingThere, syscall.ELOOP: fsutil.NothingThere, syscall.EXDEV: fsutil.NothingThere,
		syscall.EACCES: fsutil.MayNot, syscall.EPERM: fsutil.MayNot,
		syscall.ENAMETOOLONG: fsutil.Unnameable,
		syscall.EIO:          fsutil.SaysNothing, syscall.EMFILE: fsutil.SaysNothing, syscall.ENFILE: fsutil.SaysNothing, syscall.ENOMEM: fsutil.SaysNothing,
		syscall.ENOTCONN: fsutil.SaysNothing, syscall.ESTALE: fsutil.SaysNothing, syscall.EAGAIN: fsutil.SaysNothing, syscall.ENXIO: fsutil.SaysNothing,
	} {
		if got := fsutil.Classify(&os.PathError{Op: "openat", Path: "x", Err: errno}); got != want {
			t.Errorf("%v: %v, want %v", errno, got, want)
		}
	}
	if fsutil.Classify(fsutil.ErrEscapes) != fsutil.NothingThere {
		t.Error("ErrEscapes")
	}
}

// deepChain makes a chain of seg directories beneath top until the absolute
// path is past length (by relative steps, as a sandbox would), removed at
// the end.
func deepChain(t *testing.T, top, seg string, length int) {
	t.Helper()
	if err := os.MkdirAll(top, 0o755); err != nil {
		t.Fatal(err)
	}
	fd, err := syscall.Open(top, syscall.O_DIRECTORY|syscall.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	for total := len(top); total < length; total += 1 + len(seg) {
		if err := syscall.Mkdirat(fd, seg, 0o755); err != nil {
			t.Fatal(err)
		}
		nfd, err := syscall.Openat(fd, seg, syscall.O_DIRECTORY|syscall.O_RDONLY, 0)
		syscall.Close(fd)
		if err != nil {
			t.Fatal(err)
		}
		fd = nfd
	}
	syscall.Close(fd)
	t.Cleanup(func() { rmChain(top, seg) }) // t.TempDir's RemoveAll can't go past PATH_MAX
}

func rmChain(top, seg string) {
	var fds []int
	fd, err := syscall.Open(top, syscall.O_DIRECTORY|syscall.O_RDONLY, 0)
	if err != nil {
		return
	}
	for {
		nfd, err := syscall.Openat(fd, seg, syscall.O_DIRECTORY|syscall.O_RDONLY, 0)
		if err != nil {
			break
		}
		fds = append(fds, fd)
		fd = nfd
	}
	syscall.Close(fd)
	for i := len(fds) - 1; i >= 0; i-- {
		_ = unix.Unlinkat(fds[i], seg, unix.AT_REMOVEDIR)
		syscall.Close(fds[i])
	}
}

// InertWhy: what a terminal asked at or beneath an inert directory is told.
func TestInertWhyNamesTheTileItLiesIn(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/a/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{"apps/a/x~y/index.html": "x", "apps/a/x~y/deep/f": "f"})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"apps/a/x~y", "apps/a/x~y/deep"} {
		if why := r.InertWhy(p); !strings.Contains(why, "'~' isn't allowed") || !strings.Contains(why, "open the terminal at apps/a") {
			t.Errorf("%s: %q", p, why)
		}
	}
	if why := r.InertWhy("apps/a/other"); why != "" {
		t.Errorf("a plain directory: %q", why)
	}
}
