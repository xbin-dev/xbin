package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// putIn writes text into the file rel below root.
func putIn(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// SQLite is compiled once for all tiles in one version, with the modules that
// come with it. What people are told to take, and what the agent template
// takes, is that version, or the tiles that follow them compile their own.
func TestOneSQLite(t *testing.T) {
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	version, modules := "", deps.RequireLines([]byte(sqliteMod))
	for _, m := range modules {
		if v, ok := strings.CutPrefix(m, "modernc.org/sqlite "); ok {
			version = v
		}
	}
	if version == "" {
		t.Fatal("sqlite/go.mod.txt requires no modernc.org/sqlite")
	}
	for p, words := range map[string][]string{
		"docs/resources.md":            {"**`modernc.org/sqlite` " + version + "**", "-require=modernc.org/sqlite@" + version},
		"workspace-template/AGENTS.md": {"modernc.org/sqlite " + version, "-require=modernc.org/sqlite@" + version},
	} {
		for _, w := range words {
			if !strings.Contains(read(p), w) {
				t.Errorf("%s doesn't say %q", p, w)
			}
		}
	}
	agent := deps.RequireLines([]byte(read("builtin-templates/agent/go.mod.tile")))
	for _, m := range modules {
		if !slices.Contains(agent, m) {
			t.Errorf("sqlite/go.mod.txt has %s, builtin-templates/agent/go.mod.tile hasn't", m)
		}
	}
	sums := strings.Split(read("builtin-templates/agent/go.sum"), "\n")
	for _, l := range strings.Split(strings.TrimSpace(sqliteSum), "\n") {
		f := strings.Fields(l)
		if len(f) != 3 {
			t.Fatalf("sqlite/go.sum.txt: %q", l)
		}
		for _, a := range sums {
			if g := strings.Fields(a); len(g) == 3 && g[0] == f[0] && g[1] == f[1] && g[2] != f[2] {
				t.Errorf("%s %s has two sums: %s, and the agent template's %s", f[0], f[1], f[2], g[2])
			}
		}
	}
	if !strings.Contains(sqliteMod, "\ngo 1."+strconv.Itoa(sharedGoMin)+".") {
		t.Errorf("sharedGoMin is %d, sqlite/go.mod.txt says another", sharedGoMin)
	}
}

// Where a build sees its modules, which is part of what they are compiled to:
// a new tile's at the path that all share; one that an xbind before this one
// built, where they were, for as long as its cache is of use.
func TestModulesPlace(t *testing.T) {
	const now = "1a2b"
	for name, c := range map[string]struct {
		cache bool   // the tile has a build cache
		file  string // modules.json
		want  modulesPlace
		known bool
	}{
		"a new tile":                         {want: modulesPlace{Go: now, At: modulesPath}},
		"a tile of an xbind before":          {cache: true, want: modulesPlace{Go: now}},
		"…built by this one since":           {cache: true, file: `{"go":"1a2b","at":""}`, want: modulesPlace{Go: now}, known: true},
		"…and by another Go now":             {cache: true, file: `{"go":"3c4d","at":""}`, want: modulesPlace{Go: now, At: modulesPath}},
		"a tile of this one":                 {cache: true, file: `{"go":"1a2b","at":"/run/gomod"}`, want: modulesPlace{Go: now, At: modulesPath}, known: true},
		"…with modules of its own":           {cache: true, file: `{"go":"1a2b","at":"/run/gomod","own":true}`, want: modulesPlace{Go: now, At: modulesPath, Own: true}, known: true},
		"…and by another Go now, once more":  {cache: true, file: `{"go":"3c4d","at":"/run/gomod","own":true}`, want: modulesPlace{Go: now, At: modulesPath}},
		"its cache was deleted":              {file: `{"go":"1a2b","at":""}`, want: modulesPlace{Go: now, At: modulesPath}},
		"what is written down is cut short":  {cache: true, file: `{"go":"1a`, want: modulesPlace{Go: now}},
		"what is written down is of a later": {cache: true, file: `{"go":"1a2b","at":"/elsewhere"}`, want: modulesPlace{Go: now}},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			gocache := filepath.Join(home, "go-build")
			if c.cache {
				if err := os.Mkdir(gocache, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if c.file != "" {
				putIn(t, home, modulesPlaceFile, c.file)
			}
			got, known := placeOf(gocache, now)
			if got != c.want || known != c.known {
				t.Fatalf("%+v %v, want %+v %v", got, known, c.want, c.known)
			}
			if err := os.MkdirAll(gocache, 0o755); err != nil { // the build makes it
				t.Fatal(err)
			}
			if err := got.write(gocache); err != nil {
				t.Fatal(err)
			}
			if again, known := placeOf(gocache, now); again != got || !known {
				t.Errorf("the next build: %+v %v", again, known)
			}
		})
	}
}

// What a build is given of the caches: each shared one read-only, the tile's
// own to write, and with nothing shared, as for a tile from before, exactly
// what builds were always given.
func TestCachesOfABuild(t *testing.T) {
	q := sharedSQLite{name: "sqlite-1", modules: "/s/q/mod", packages: "/s/q/go-build-1"}
	uncompiled := sharedSQLite{name: "sqlite-1", modules: "/s/q/mod"}
	library := []sandbox.Bind{confine.At("/i/bx", "/run/go-cache/bx", true), confine.At("/s/library", "/run/go-cache/library", true)}
	packages, downloads := confine.At("/s/q/go-build-1", "/run/go-cache/sqlite", true), confine.RO("/s/q/mod/cache/download")
	own, shared := confine.At("/t/mod", "/run/gomod", false), confine.At("/s/q/mod", "/run/gomod", true)
	const helper = "GOCACHEPROG=/run/go-cache/bx __go-cache /run/go-cache/library"
	if _, err := hostToolchain(); err != nil {
		t.Skip("no go:", err)
	}
	t.Setenv("XBIN_SDK_PATH", "/nowhere")
	x := &registry.Component{Path: "apps/x", Dir: "/w/apps/x"}
	r := &Runner{Root: "/w", Isolate: true}
	was := tcVal.download
	defer func() { tcVal.download = was }()
	tcVal.download = ""
	for name, c := range map[string]struct {
		u     cacheUse
		binds []sandbox.Bind
		env   []string // after GOCACHE
	}{
		"a tile from before": {cacheUse{}, []sandbox.Bind{confine.RW("/t/mod")},
			[]string{"GOMODCACHE=/t/mod", "GOPROXY=https://p"}},
		"a new tile, nothing shared": {cacheUse{constant: true}, []sandbox.Bind{own},
			[]string{"GOMODCACHE=/run/gomod", "GOPROXY=https://p"}},
		"a new tile": {cacheUse{constant: true, library: "/s/library", helper: "/i/bx"}, slices.Concat([]sandbox.Bind{own}, library),
			[]string{"GOMODCACHE=/run/gomod", "GOPROXY=https://p", helper}},
		"…with SQLite among others": {cacheUse{constant: true, library: "/s/library", helper: "/i/bx", sqlite: q}, slices.Concat([]sandbox.Bind{own}, library, []sandbox.Bind{packages, downloads}),
			[]string{"GOMODCACHE=/run/gomod", "GOPROXY=file:///s/q/mod/cache/download,https://p", helper + " /run/go-cache/sqlite"}},
		"…with SQLite alone": {cacheUse{constant: true, library: "/s/library", helper: "/i/bx", sqlite: q, sources: true}, slices.Concat([]sandbox.Bind{shared}, library, []sandbox.Bind{packages, downloads}),
			[]string{"GOMODCACHE=/run/gomod", "GOPROXY=file:///s/q/mod/cache/download,https://p", helper + " /run/go-cache/sqlite"}},
		"…which this Go hasn't compiled": {cacheUse{constant: true, library: "/s/library", helper: "/i/bx", sqlite: uncompiled, sources: true}, slices.Concat([]sandbox.Bind{shared}, library, []sandbox.Bind{downloads}),
			[]string{"GOMODCACHE=/run/gomod", "GOPROXY=file:///s/q/mod/cache/download,https://p", helper}},
		"…whose helper failed": {cacheUse{constant: true, sqlite: q, sources: true}, []sandbox.Bind{shared, downloads},
			[]string{"GOMODCACHE=/run/gomod", "GOPROXY=file:///s/q/mod/cache/download,https://p"}},
	} {
		cmd, _, err := r.goBuildCmd(x, "./backend", goBuild{outDir: "/w/.xbin/build/x", gocache: "/t/go-build", modcache: "/t/mod", caches: c.u})
		if err != nil {
			t.Fatal(err)
		}
		// after what every build sees and before what is this one's alone
		if at := slices.Index(cmd.Binds, confine.RW("/t/go-build")); at < 0 || !slices.Equal(cmd.Binds[at+1:], c.binds) {
			t.Errorf("%s: binds\n got %+v\nwant at the end %+v", name, cmd.Binds, c.binds)
		}
		if got := c.u.env("/t/go-build", "/t/mod", "https://p"); !slices.Equal(got, append([]string{"GOCACHE=/t/go-build"}, c.env...)) {
			t.Errorf("%s: env\n got %q\nwant %q", name, got, c.env)
		}
	}
}

// plainGo is an isolated xbind whose Go is new enough for shared caches and
// whose operator has no settings for it. There is no rootfs: a confined run
// fails.
func plainGo(t *testing.T) {
	t.Helper()
	if tc, err := hostToolchain(); err != nil || !goAtLeast(tc.version, sharedGoMin) {
		t.Skipf("no go 1.%d or later: %v", sharedGoMin, err)
	}
	for _, k := range []string{"XBIN_GO_CACHE", "GOFLAGS", "GOTOOLCHAIN", "GOAMD64", "GOARM64", "GOEXPERIMENT"} {
		t.Setenv(k, "")
	}
	confine.Configure(t.TempDir())
	t.Cleanup(func() { confine.Configure("") })
}

// tilesThatRequire is a workspace of Go tiles, each with these lines in its
// go.mod.
func tilesThatRequire(t *testing.T, requires map[string]string) *Runner {
	t.Helper()
	t.Setenv("XBIN_SDK_PATH", "/nowhere")
	root := t.TempDir()
	for name, lines := range requires {
		putIn(t, root, "apps/"+name+"/xbin.json", `{"runtime":"go"}`)
		putIn(t, root, "apps/"+name+"/go.mod", "module "+name+"\n\ngo 1.24\n"+lines)
		putIn(t, root, "apps/"+name+"/backend/main.go", "package main\n\nfunc main() {}\n")
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{Root: root, Isolate: true, Reg: reg}
}

func (r *Runner) tile(t *testing.T, name string) *registry.Component {
	t.Helper()
	c, ok := r.Reg.Component("apps/" + name)
	if !ok {
		t.Fatalf("no apps/%s", name)
	}
	return c
}

// sqliteLines are sqliteMod's require lines.
func sqliteLines() string { return sqliteMod[strings.Index(sqliteMod, "\nrequire"):] }

// What a tile's build takes of what is there: Go's library as a new tile;
// SQLite in the version that its go.mod files name, that of an xbind before or
// after this one too; that version's sources in place of a module cache of its
// own where they require nothing else. A tile from before takes nothing.
func TestSharedForATile(t *testing.T) {
	plainGo(t)
	older := func(s string) string {
		return strings.Replace(s, "modernc.org/sqlite v1.", "modernc.org/sqlite v1.0", 1)
	}
	r := tilesThatRequire(t, map[string]string{
		"now": sqliteLines(), "before": older(sqliteLines()), "more": sqliteLines() + "\nrequire example.com/more v1.0.0\n", "nothing": "",
		"other": "\nrequire modernc.org/sqlite v1.2.3\n", "uuid": "\nrequire github.com/google/uuid v1.6.0\n",
	})
	id, err := goID()
	if err != nil {
		t.Fatal(err)
	}
	putIn(t, r.Root, "bx", "")
	r.SetSharedGo(SharedGo{Bx: filepath.Join(r.Root, "bx")})
	putIn(t, r.sharedDir(), "library-"+id+"/trim.txt", "")
	put := func(name, mod string) {
		putIn(t, r.sharedDir(), name+"/go.mod", mod)
		putIn(t, r.sharedDir(), name+"/mod/cache/download/x", "")
	}
	put("sqlite-1", older(sqliteMod))
	put(sqliteName(), sqliteMod)
	putIn(t, r.sharedDir(), sqliteName()+"/"+sharedBuilt+id+"/x", "")
	putIn(t, r.sharedDir(), "sqlite-1/"+sharedBuilt+"another/x", "")
	putIn(t, r.sharedDir(), "sqlite-3/go.mod", sqliteMod) // its sources are gone
	putIn(t, r.sharedDir(), sharedNew+"1/go.mod", sqliteMod)
	new := modulesPlace{Go: id, At: modulesPath}
	needsOf := func(name string) []string {
		w, ok := r.buildWork(r.tile(t, name), "./backend", "", nil)
		if !ok {
			t.Fatalf("apps/%s: no module", name)
		}
		_, needs := w.Reads()
		return needs
	}
	for name, want := range map[string]struct {
		sqlite            string
		packages, sources bool
	}{
		"now": {sqliteName(), true, true}, "before": {"sqlite-1", false, true}, "more": {sqliteName(), true, false},
		"nothing": {}, "other": {}, "uuid": {},
	} {
		u := r.sharedFor(new, needsOf(name))
		if !u.constant || u.library == "" || u.helper == "" || u.sqlite.name != want.sqlite || u.sqlite.packages != "" != want.packages || u.sources != want.sources {
			t.Errorf("a tile that requires %s: %+v, want %+v", name, u, want)
		}
	}
	if u := r.sharedFor(modulesPlace{Go: id, At: modulesPath, Own: true}, needsOf("now")); u.sources || u.sqlite.packages == "" {
		t.Errorf("a tile that the shared modules weren't all for: %+v", u)
	}
	if u := r.sharedFor(modulesPlace{Go: id}, needsOf("now")); !reflect.DeepEqual(u, cacheUse{}) {
		t.Errorf("a tile from before: %+v, want nothing", u)
	}
	t.Setenv("GOAMD64", "v3") // nothing is compiled for the operator's own settings; the sources are the same
	if u := r.sharedFor(new, needsOf("now")); u.library != "" || u.sqlite.packages != "" || !u.sources {
		t.Errorf("with the operator's own settings for Go: %+v, want SQLite's sources alone", u)
	}
}

// SQLite's part is made once a tile that was built names its version, and not
// before: many servers have no such tile.
func TestSQLiteIsMadeWhenATileNamesIt(t *testing.T) {
	plainGo(t)
	r := tilesThatRequire(t, map[string]string{"nothing": "", "other": "\nrequire modernc.org/sqlite v1.2.3\n", "now": sqliteLines()})
	putIn(t, r.Root, ".xbin/cache/tile", "") // no build gets as far as its sandbox: here is none
	r.SetSharedGo(SharedGo{Bx: "/i/bx"})
	var tried []string
	r.builds.shared.fill = func(name, _ string) error { tried = append(tried, name); return errors.New("not here") }
	id, err := goID()
	if err != nil {
		t.Fatal(err)
	}
	putIn(t, r.sharedLibrary(id), "trim.txt", "") // Go's library is there
	for _, name := range []string{"nothing", "other"} {
		_, _ = r.build(r.tile(t, name))
		if err := r.makeShared(t.Context()); err != nil || len(tried) != 0 {
			t.Errorf("after a build of a tile that requires %s: %d parts tried, %v", name, len(tried), err)
		}
	}
	putIn(t, r.sharedDir(), sqliteName()+"/go.mod", sqliteMod) // …and what is left of a part whose sources somebody deleted
	_, _ = r.build(r.tile(t, "now"))
	if err := r.makeShared(t.Context()); err == nil || !slices.Equal(tried, []string{sqliteName()}) {
		t.Errorf("after a build of a tile that names SQLite: %q tried, %v", tried, err)
	}

	// a tile that begins with an empty cache has it made before its own build
	r.StartSharedGo(time.Hour)
	defer r.StopBuilds()
	tried, r.builds.shared.failed = nil, nil
	_, _ = r.build(r.tile(t, "now"))
	if !slices.Equal(tried, []string{sqliteName()}) {
		t.Errorf("before the build of a tile that names SQLite: %q tried", tried)
	}
}

// The host's Go can become another one under a running xbind: the library is
// made for it after the next build, not only at the next start.
func TestTheLibraryIsMadeForAnotherGo(t *testing.T) {
	root, _ := upGo(t)
	plainGo(t)
	r := &Runner{Root: t.TempDir(), Isolate: true}
	tried := make(chan bool, 8)
	r.SetSharedGo(SharedGo{Bx: "/i/bx", MemFree: func() int64 { tried <- true; return 1 }})
	id, err := goID()
	if err != nil {
		t.Fatal(err)
	}
	putIn(t, r.sharedLibrary(id), "trim.txt", "")
	if err := r.makeShared(t.Context()); err != nil || len(tried) != 0 {
		t.Fatalf("the library of this Go is there: %v, %d parts tried", err, len(tried))
	}
	r.StartSharedGo(0)
	defer r.StopBuilds()
	touch(t, filepath.Join(root, "bin", "go"))
	r.askShared(nil)
	select {
	case <-tried:
	case <-time.After(time.Minute):
		t.Error("a build by another Go has ended, and nothing makes its library")
	}
	if !realDir(r.sharedLibrary(id)) {
		t.Error("the library of the Go before is gone before there is another")
	}
}

// Of two xbinds on one workspace the second leaves alone what the first is
// making, which looks to it like something that a stop left half made.
func TestOneXbindMakesTheSharedCaches(t *testing.T) {
	plainGo(t)
	root := t.TempDir()
	first, second := &Runner{Root: root, Isolate: true}, &Runner{Root: root, Isolate: true}
	second.SetSharedGo(SharedGo{Bx: "/i/bx", MemFree: func() int64 { t.Error("the second makes them too"); return 1 }})
	half := filepath.Join(first.sharedDir(), sharedNew+"1")
	first.SetSharedGo(SharedGo{Bx: "/i/bx", MemFree: func() int64 {
		putIn(t, half, "x", "")
		if err := second.makeShared(t.Context()); err == nil || !pathExists(filepath.Join(half, "x")) {
			t.Errorf("the second: %v, and what the first is making is there: %v", err, pathExists(half))
		}
		return 1 // too little for anything
	}})
	if err := first.makeShared(t.Context()); err == nil || !strings.Contains(err.Error(), "it waits for") {
		t.Errorf("the first: %v", err)
	}
	second.SetSharedGo(SharedGo{Bx: "/i/bx", MemFree: func() int64 { return 1 }})
	if err := second.makeShared(t.Context()); err == nil || pathExists(half) {
		t.Errorf("once the first is over: %v, and what it left is there: %v", err, pathExists(half))
	}
}

// Another Go is one of another version or with other programs: a distribution
// mends its Go without a new version, and nothing compiled before is of use to
// it. A copy of the same Go is the same.
func TestAnotherGo(t *testing.T) {
	root, _ := upGo(t)
	id := func() string {
		t.Helper()
		id, err := goID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	was, p := id(), filepath.Join(root, "bin", "go")
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(p, p+".was"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p + ".was")
	if err == nil {
		err = os.WriteFile(p, b, 0o755)
	}
	if err == nil {
		err = os.Chtimes(p, fi.ModTime(), fi.ModTime())
	}
	if err != nil {
		t.Fatal(err)
	}
	if id() != was {
		t.Error("a copy of the same Go is taken for another")
	}
	touch(t, p)
	if id() == was {
		t.Error("the same version with another program is taken for the same Go")
	}
}

func TestGoAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"go1.24": true, "go1.24.5": true, "go1.23.9": false, "go1.27.5-X:nodwarf5": true, "go1.100": true,
		"go1.9": false, "devel go1.28-0123abc": false, "": false, "go2.0": false, "go1.25rc1": true} {
		if got := goAtLeast(v, 24); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

// The room that has to be there before a shared cache is made, and what a
// failed one leaves: nothing, but for an xbind that is stopping.
func TestSharedCacheNeedsRoom(t *testing.T) {
	r := &Runner{Root: t.TempDir()}
	if err := os.MkdirAll(r.sharedDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	free := int64(100 << 20)
	r.SetSharedGo(SharedGo{MemFree: func() int64 { return free }})
	made := func(string) error { return os.ErrExist }
	for _, c := range []struct {
		free           int64 // MB
		hurry, program bool  // a build waits for it, whose tile has one to go on with
		want           string
	}{
		{100, false, false, "100 MB of memory are free, it waits for 600"},
		{500, false, false, "500 MB of memory are free, it waits for 600"},
		{600, false, false, ""},
		{100, true, false, ""}, // it would take as much for itself
		{100, true, true, "100 MB of memory are free, it waits for 400"},
		{500, true, true, ""},
	} {
		free = c.free << 20
		r.builds.shared.hurry.Store(c.hurry)
		r.builds.shared.spare = func() bool { return c.program }
		if err := r.makeOne(t.Context(), "library-1", 400<<20, made); c.want == "" && err != os.ErrExist || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			if err != nil && strings.Contains(err.Error(), "free on the drive") {
				t.Skip(err)
			}
			t.Errorf("%+v: %v", c, err)
		}
		r.builds.shared.failed = nil
	}
	r.builds.shared.hurry.Store(false)
	free = 0 // unknown
	fails := func(temp string) error {
		putIn(t, filepath.Join(r.sharedDir(), temp), "x", "")
		return os.ErrInvalid
	}
	if err := r.makeOne(t.Context(), "library-1", 600<<20, fails); err != os.ErrInvalid {
		if err != nil && strings.Contains(err.Error(), "free on the drive") {
			t.Skip(err)
		}
		t.Errorf("one that fails: %v", err)
	}
	if ents, _ := os.ReadDir(r.sharedDir()); len(ents) != 0 {
		t.Errorf("it left %v", ents)
	}
	ctx, end := context.WithCancel(t.Context())
	defer end()
	for _, c := range []struct {
		ctx    context.Context
		failed int
	}{{t.Context(), 1}, {ctx, 0}} { // one that was ended didn't fail: who wants it next makes it
		r.builds.shared.failed = nil
		if err := r.makeOne(c.ctx, "library-1", 0, func(string) error { end(); return os.ErrInvalid }); err == nil || len(r.builds.shared.failed) != c.failed {
			t.Errorf("%v, and %d are said to have failed, want %d", err, len(r.builds.shared.failed), c.failed)
		}
	}
	r.sweepShared("", func(string) bool { return false })
	if err := r.makeOne(t.Context(), "library-1", 0, func(temp string) error {
		putIn(t, filepath.Join(r.sharedDir(), temp), "00/x-a", "")
		putIn(t, filepath.Join(r.sharedDir(), temp), "tmp/what it was made with", "")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	putIn(t, r.sharedDir(), sharedNew+"1/x", "")
	putIn(t, r.sharedDir(), "library-0/x", "")
	r.sweepShared("", func(n string) bool { return n == "library-1" })
	ents, _ := os.ReadDir(r.sharedDir())
	if len(ents) != 1 || ents[0].Name() != "library-1" || pathExists(filepath.Join(r.sharedDir(), "library-1", "tmp")) || !pathExists(filepath.Join(r.sharedDir(), "library-1", "00", "x-a")) {
		t.Errorf("after the next one was made: %v", ents)
	}
	// one that somebody deleted a part of is made again, in its place
	if err := r.makeOne(t.Context(), "library-1", 0, func(temp string) error {
		putIn(t, filepath.Join(r.sharedDir(), temp), "00/y-a", "")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if at := filepath.Join(r.sharedDir(), "library-1", "00"); pathExists(filepath.Join(at, "x-a")) || !pathExists(filepath.Join(at, "y-a")) {
		t.Error("what was left of one is mixed with the new one")
	}
}
