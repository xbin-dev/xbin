package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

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
		"docs/resources.md":            {"**`modernc.org/sqlite` " + version + "**", "go get modernc.org/sqlite@" + version},
		"workspace-template/AGENTS.md": {"modernc.org/sqlite " + version, "go get modernc.org/sqlite@" + version},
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
	if !strings.Contains(sqliteMod, "\ngo 1."+strconv.Itoa(sqliteGo)+".") {
		t.Errorf("sqliteGo is %d, sqlite/go.mod.txt says another", sqliteGo)
	}
}

// Where a build sees its modules, which is part of what they are compiled to:
// a new tile's at the path that all share; one that an xbind before this one
// built, where they were, for as long as its cache is of use.
func TestModulesPlace(t *testing.T) {
	const now = "go1.26.3"
	for name, c := range map[string]struct {
		cache bool   // the tile has a build cache
		file  string // modules.json
		want  modulesPlace
		known bool
	}{
		"a new tile":                         {want: modulesPlace{Go: now, At: modulesPath}},
		"a tile of an xbind before":          {cache: true, want: modulesPlace{Go: now}},
		"…built by this one since":           {cache: true, file: `{"go":"go1.26.3","at":""}`, want: modulesPlace{Go: now}, known: true},
		"…and by another Go now":             {cache: true, file: `{"go":"go1.26.1","at":""}`, want: modulesPlace{Go: now, At: modulesPath}},
		"a tile of this one":                 {cache: true, file: `{"go":"go1.26.3","at":"/gomod"}`, want: modulesPlace{Go: now, At: modulesPath}, known: true},
		"…with modules of its own":           {cache: true, file: `{"go":"go1.26.3","at":"/gomod","own":true}`, want: modulesPlace{Go: now, At: modulesPath, Own: true}, known: true},
		"…and by another Go now, once more":  {cache: true, file: `{"go":"go1.25.9","at":"/gomod","own":true}`, want: modulesPlace{Go: now, At: modulesPath}},
		"its cache was deleted":              {file: `{"go":"go1.26.3","at":""}`, want: modulesPlace{Go: now, At: modulesPath}},
		"what is written down is cut short":  {cache: true, file: `{"go":"go1.2`, want: modulesPlace{Go: now}},
		"what is written down is of a later": {cache: true, file: `{"go":"go1.26.3","at":"/elsewhere"}`, want: modulesPlace{Go: now}},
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
// own to write, SQLite's compiled packages only where their keys can fit, and
// with nothing shared exactly what builds were always given.
func TestCachesOfABuild(t *testing.T) {
	// SQLite in the version of now, and in the one of an xbind before
	all := sharedPaths{helper: "/i/bx", library: "/s/library", sqlite: []sharedSQLite{{modules: "/s/q/mod", packages: "/s/q/go-build-1"}, {modules: "/s/p/mod", packages: "/s/p/go-build-1"}}}
	library := sharedPaths{helper: "/i/bx", library: "/s/library"}
	helper := []sandbox.Bind{confine.At("/i/bx", "/run/go-cache/bx", true), confine.At("/s/library", "/run/go-cache/library", true)}
	both := []sandbox.Bind{confine.At("/s/q/go-build-1", "/run/go-cache/sqlite0", true), confine.RO("/s/q/mod/cache/download"),
		confine.At("/s/p/go-build-1", "/run/go-cache/sqlite1", true), confine.RO("/s/p/mod/cache/download")}
	const proxies = "GOPROXY=file:///s/q/mod/cache/download,file:///s/p/mod/cache/download,https://p"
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
		env   []string
	}{
		"nothing": {cacheUse{}, []sandbox.Bind{confine.RW("/t/go-build"), confine.RW("/t/mod")},
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/t/mod", "GOPROXY=https://p"}},
		"a new tile without shared caches": {cacheUse{constant: true}, []sandbox.Bind{confine.RW("/t/go-build"), confine.At("/t/mod", "/gomod", false)},
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/gomod", "GOPROXY=https://p"}},
		"an old tile": {cacheUse{shared: all}, slices.Concat([]sandbox.Bind{confine.RW("/t/go-build"), confine.RW("/t/mod")}, helper,
			[]sandbox.Bind{confine.RO("/s/q/mod/cache/download"), confine.RO("/s/p/mod/cache/download")}),
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/t/mod", proxies,
				"GOCACHEPROG=/run/go-cache/bx __go-cache -keep /run/go-cache/library"}},
		"a new tile": {cacheUse{constant: true, shared: all}, slices.Concat([]sandbox.Bind{confine.RW("/t/go-build"), confine.At("/t/mod", "/gomod", false)}, helper, both),
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/gomod", proxies,
				"GOCACHEPROG=/run/go-cache/bx __go-cache /run/go-cache/library /run/go-cache/sqlite0 /run/go-cache/sqlite1"}},
		"a new tile with the older SQLite alone": {cacheUse{constant: true, shared: all, sources: "/s/p/mod"}, slices.Concat([]sandbox.Bind{confine.RW("/t/go-build"), confine.At("/s/p/mod", "/gomod", true)}, helper, both),
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/gomod", proxies,
				"GOCACHEPROG=/run/go-cache/bx __go-cache /run/go-cache/library /run/go-cache/sqlite0 /run/go-cache/sqlite1"}},
		"a new tile before SQLite is there": {cacheUse{constant: true, shared: library}, slices.Concat([]sandbox.Bind{confine.RW("/t/go-build"), confine.At("/t/mod", "/gomod", false)}, helper),
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/gomod", "GOPROXY=https://p", "GOCACHEPROG=/run/go-cache/bx __go-cache /run/go-cache/library"}},
		"…while another Go's are made, or its helper fails": {cacheUse{constant: true, shared: all.uncompiled(), sources: "/s/q/mod"}, []sandbox.Bind{confine.RW("/t/go-build"), confine.At("/s/q/mod", "/gomod", true),
			confine.RO("/s/q/mod/cache/download"), confine.RO("/s/p/mod/cache/download")},
			[]string{"GOCACHE=/t/go-build", "GOMODCACHE=/gomod", proxies}},
	} {
		cmd, _, err := r.goBuildCmd(x, "./backend", goBuild{outDir: "/w/.xbin/build/x", gocache: "/t/go-build", modcache: "/t/mod", caches: c.u})
		if err != nil {
			t.Fatal(err)
		}
		// after what every build sees and before what is this one's alone
		if at := slices.Index(cmd.Binds, confine.RW("/t/go-build")); at < 0 || !slices.Equal(cmd.Binds[at:], c.binds) {
			t.Errorf("%s: binds\n got %+v\nwant at the end %+v", name, cmd.Binds, c.binds)
		}
		if got := c.u.env("/t/go-build", "/t/mod", "https://p"); !slices.Equal(got, c.env) {
			t.Errorf("%s: env\n got %q\nwant %q", name, got, c.env)
		}
	}
}

// Which version's sources stand in for a tile's own module cache: of all that
// are there the one that has what its go.mod files require, that of an xbind
// before or after this one too, whatever Go builds; none, where it needs more.
func TestSourcesOfATile(t *testing.T) {
	if _, err := hostToolchain(); err != nil {
		t.Skip("no go:", err)
	}
	t.Setenv("XBIN_GO_CACHE", "")
	t.Setenv("XBIN_SDK_PATH", "/nowhere")
	confine.Configure(t.TempDir())
	defer confine.Configure("")
	root := t.TempDir()
	tile := func(name, requires string) {
		putIn(t, root, "apps/"+name+"/xbin.json", `{"runtime":"go"}`)
		putIn(t, root, "apps/"+name+"/go.mod", "module "+name+"\n\ngo 1.24\n"+requires)
		putIn(t, root, "apps/"+name+"/backend/main.go", "package main\n\nfunc main() {}\n")
	}
	i := strings.Index(sqliteMod, "\nrequire")
	older := strings.Replace(sqliteMod, "modernc.org/sqlite v1.", "modernc.org/sqlite v1.0", 1)
	tile("now", sqliteMod[i:])
	tile("before", older[i:])
	tile("more", sqliteMod[i:]+"\nrequire example.com/more v1.0.0\n")
	tile("nothing", "")
	r := &Runner{Root: root, Isolate: true}
	put := func(name, mod string) {
		putIn(t, r.sharedDir(), name+"/go.mod", mod)
		putIn(t, r.sharedDir(), name+"/mod/cache/download/x", "")
	}
	put("sqlite-1", older)
	put(sqliteName(), sqliteMod)
	put("sqlite-2/no/version/of/it", sqliteMod)
	putIn(t, r.sharedDir(), "sqlite-3/go.mod", sqliteMod) // its sources are gone
	putIn(t, r.sharedDir(), sharedNew+"1/go.mod", sqliteMod)
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	r.Reg = reg
	for name, want := range map[string]string{"now": sqliteName(), "before": "sqlite-1", "more": "", "nothing": sqliteName()} {
		c, ok := reg.Component("apps/" + name)
		if !ok {
			t.Fatalf("no apps/%s", name)
		}
		w, ok := r.buildWork(c, "./backend", "", nil)
		if !ok {
			t.Fatalf("apps/%s: no module", name)
		}
		gocache, _ := goCaches(root, c.Path)
		u, _ := r.cachesFor(gocache, &w)
		if want != "" {
			want = filepath.Join(r.sharedDir(), want, "mod")
		}
		if u.sources != want || len(u.shared.sqlite) != 2 || u.shared.library != "" {
			t.Errorf("a tile that requires %s: %+v, want its sources in %q", name, u, want)
		}
	}
}

// A workspace that is itself where builds see their modules: they would hide
// it, so its tiles have them at their caches' own path.
func TestModulesAreNotOverTheWorkspace(t *testing.T) {
	if _, err := hostToolchain(); err != nil {
		t.Skip("no go:", err)
	}
	confine.Configure(t.TempDir())
	defer confine.Configure("")
	for root, constant := range map[string]bool{t.TempDir(): true, modulesPath: false, modulesPath + "/ws": false} {
		r := &Runner{Root: root, Isolate: true}
		gocache, _ := goCaches(root, "apps/x")
		if u, put := r.cachesFor(gocache, nil); u.constant != constant || put == nil || put.At == modulesPath != constant {
			t.Errorf("a workspace at %s: %+v, written down %+v", root, u, put)
		}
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
	made := func(string) error { t.Error("it was made"); return nil }
	if err := r.makeOne(t.Context(), "library-1", 600<<20, made); err == nil || !strings.Contains(err.Error(), "100 MB of memory are free, it waits for 600") {
		t.Errorf("short of memory: %v", err)
	}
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
