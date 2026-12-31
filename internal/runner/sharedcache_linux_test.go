//go:build linux && integration

// Run with: go test -tags=integration ./internal/runner/ -run SharedGo
// Needs user namespaces, an unpacked rootfs (XBIN_TEST_ROOTFS, or the repo's
// .rootfs), a host go of 1.26 or later and SQLite's modules, from its module
// cache or the network; skips otherwise. TestMain is build_linux_test.go's.
package runner

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/test/prebuilt"
)

// goSpace is a workspace for the shared caches: its tiles are built in real
// sandboxes, by this machine's go.
type goSpace struct {
	t        *testing.T
	root, bx string
	r        *Runner
}

func newGoSpace(t *testing.T) *goSpace {
	t.Helper()
	fs := ckRootfs(t)
	tc, err := hostToolchain()
	if err != nil || !goAtLeast(tc.version, sharedGoMin) {
		t.Skipf("no go 1.%d or later (%q, %v)", sharedGoMin, tc.version, err)
	}
	for _, k := range []string{"GOFLAGS", "GOTOOLCHAIN", "GOAMD64", "GOARM64", "GOEXPERIMENT", "XBIN_GO_CACHE", "XBIN_GO_BUILD"} {
		t.Setenv(k, "")
	}
	sdk, err := filepath.Abs("../../sdk")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XBIN_SDK_PATH", sdk)
	s := &goSpace{t: t, root: t.TempDir(), bx: filepath.Join(t.TempDir(), "bx")}
	if err := prebuilt.Build("../..", s.bx, "./cmd/bx", true); err != nil {
		t.Fatal(err)
	}
	confine.Configure(fs)
	was := behind
	behind = `exec "$0" "$@"`
	t.Cleanup(func() { confine.Configure(""); behind = was })
	return s
}

// What makes the shared caches gives way to everything else on the server.
func TestSharedGoIsMadeBehindTheOthers(t *testing.T) {
	confine.Configure(ckRootfs(t))
	defer confine.Configure("")
	res, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"sh", "-c", behind, "sh", "-c", "nice; cat /proc/self/oom_score_adj"}})
	if err != nil || string(res.Stdout) != "19\n1000\n" {
		t.Errorf("its priority and what it is worth when memory runs out: %q %v", res.Stdout, err)
	}
}

// Builds end with xbind, one that waits for a download that never comes as
// well, and nothing of it is left. That one's cache still counts as empty.
func TestSharedGoBuildsEndWithXbind(t *testing.T) {
	s := newGoSpace(t)
	asked, gone := make(chan bool, 64), make(chan bool, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) {
		asked <- true
		<-q.Context().Done() // until whoever asks is gone
		gone <- true
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	was := tcVal.goproxy
	tcVal.goproxy = srv.URL
	defer func() { tcVal.goproxy = was }()
	t.Setenv("XBIN_BUILD_NET", "host")

	s.tile("apps/x", map[string]string{
		"go.mod":          "module x\n\ngo 1.24\n\nrequire example.com/y v1.0.0\n",
		"backend/main.go": "package main\n\nimport _ \"example.com/y\"\n\nfunc main() {}\n",
	})
	s.start(s.bx)
	s.makeLibrary("runtime")
	s.r.StartSharedGo(time.Hour)
	x, _ := s.r.Reg.Component("apps/x")
	ended := make(chan error, 1)
	go func() { _, err := s.r.build(x); ended <- err }()
	select {
	case <-asked:
	case err := <-ended:
		t.Fatal("the premise: the build waits for a module:", err)
	}
	s.r.StopBuilds()
	select {
	case err := <-ended:
		if !errors.Is(err, errStopping) {
			t.Errorf("a build that was under way: %v", err)
		}
		<-gone
	case <-time.After(time.Minute):
		t.Fatal("a build goes on after xbind has stopped")
	}
	gocache, _ := goCaches(s.root, "apps/x")
	if p, known := placeOf(gocache, s.id()); !known || p.Full {
		t.Errorf("what is written down of its caches: %+v (%v)", p, known)
	}
}

// start is an xbind's start on the workspace: another runner; without a bx
// it has no shared caches, as an xbind from before them.
func (s *goSpace) start(bx string) {
	s.t.Helper()
	reg, err := registry.Open(s.root)
	if err != nil {
		s.t.Fatal(err)
	}
	s.r = &Runner{Root: s.root, Isolate: true, Reg: reg, states: map[string]*state{}}
	s.r.SetSharedGo(SharedGo{Bx: bx})
}

func (s *goSpace) tile(path string, files map[string]string) {
	s.t.Helper()
	putIn(s.t, s.root, path+"/xbin.json", `{"runtime":"go"}`)
	for rel, text := range files {
		putIn(s.t, s.root, path+"/"+rel, text)
	}
}

var compileLine = regexp.MustCompile(`(?m)/compile -o .* -p (\S+) `)

// build builds a tile as a start does, and answers the packages that the go
// command compiled: its own word (-x), for which a build that went well has no
// place, so the build is put together here. before: as an xbind without shared
// caches did it, with each cache at its own path and nothing beside them that
// says so.
func (s *goSpace) build(path string, before ...bool) (bin string, packages []string) {
	s.t.Helper()
	c, ok := s.r.Reg.Component(path)
	if !ok {
		s.t.Fatalf("no %s", path)
	}
	check := func(err error) {
		s.t.Helper()
		if err != nil {
			s.t.Fatalf("build %s: %v", path, err)
		}
	}
	g := goBuild{out: filepath.Join(s.root, ".xbin", "build", util.CompKey(path), "bin"), work: workOf(s.t, s.r, c)}
	g.outDir = filepath.Dir(g.out)
	g.gocache, g.modcache = goCaches(s.root, path)
	if len(before) == 0 {
		g.place, _ = placeOf(g.gocache, s.id())
		g.caches = s.uses(path)
		check(os.MkdirAll(filepath.Dir(g.gocache), 0o755))
		check(g.place.write(g.gocache))
	}
	var err error
	g.gowork, err = writeBuildWork(filepath.Join(filepath.Dir(g.gocache), "work"), g.work.GoWork, s.root)
	check(err)
	cmd, dirs, err := s.r.goBuildCmd(c, "./backend", g)
	check(err)
	for _, d := range dirs {
		check(os.MkdirAll(d, 0o755))
	}
	cmd.Argv = slices.Insert(cmd.Argv, 2, "-x")
	res, err := confine.Run(context.Background(), cmd)
	check(err)
	for _, m := range compileLine.FindAllStringSubmatch(string(res.Stderr), -1) {
		packages = append(packages, m[1])
	}
	slices.Sort(packages)
	return g.out, packages
}

// id names this machine's go.
func (s *goSpace) id() string {
	s.t.Helper()
	id, err := goID()
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

// uses is what of the shared caches the next build of a tile has.
func (s *goSpace) uses(path string) cacheUse {
	s.t.Helper()
	c, ok := s.r.Reg.Component(path)
	if !ok {
		s.t.Fatalf("no %s", path)
	}
	gocache, _ := goCaches(s.root, path)
	p, _ := placeOf(gocache, s.id())
	_, needs := workOf(s.t, s.r, c).Reads()
	return s.r.sharedFor(p, needs)
}

// make makes the shared caches, SQLite's part too, as the background does
// after a build of a tile that names it.
func (s *goSpace) make() {
	s.t.Helper()
	s.r.askShared(deps.RequireLines([]byte(sqliteMod)))
	if err := s.r.makeShared(context.Background()); err != nil {
		if strings.Contains(err.Error(), "SQLite") && strings.Contains(err.Error(), "dial tcp") {
			s.t.Skip("SQLite's modules are neither in the module cache nor to be had from the network:", err)
		}
		s.t.Fatal(err)
	}
}

// makeLibrary makes a shared cache of some packages of Go's library alone, as
// the background does while no tile has named SQLite.
func (s *goSpace) makeLibrary(what ...string) {
	s.t.Helper()
	s.r.builds.shared.what = what
	if err := s.r.makeShared(context.Background()); err != nil {
		s.t.Fatal(err)
	}
	if ents, _ := os.ReadDir(s.r.sharedDir()); len(ents) != 1 || ents[0].Name() != "library-"+s.id() {
		s.t.Errorf("shared caches where no tile uses SQLite: %v", ents)
	}
}

func mustRun(t *testing.T, bin, want string) {
	t.Helper()
	if out, err := exec.Command(bin).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != want {
		t.Fatalf("%s: %q %v, want %q", bin, out, err, want)
	}
}

// sqliteFiles is a tile that uses SQLite as docs/resources.md says.
func sqliteFiles(module string) map[string]string {
	mod := strings.Replace(sqliteMod, "module xbin.shared/sqlite", "module "+module, 1)
	return map[string]string{
		"go.mod": strings.Replace(mod, "require modernc.org", "require github.com/xbin-dev/xbin/sdk v0.0.0\n\nrequire modernc.org", 1),
		"go.sum": sqliteSum,
		"backend/main.go": `package main

import (
	"database/sql"
	"fmt"

	_ "github.com/xbin-dev/xbin/sdk"
	_ "modernc.org/sqlite"
)

func main() {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		panic(err)
	}
	var v int
	if err := db.QueryRow("select 40+2").Scan(&v); err != nil {
		panic(err)
	}
	fmt.Println(v)
}
`,
	}
}

// own are the packages of a tile's first build that no cache can have yet:
// its own, and the SDK's.
func own(module string, packages []string) (others []string) {
	for _, p := range packages {
		if p != "main" && p != module && !strings.HasPrefix(p, module+"/") && !strings.HasPrefix(p, "github.com/xbin-dev/xbin/sdk") {
			others = append(others, p)
		}
	}
	return others
}

// A new tile's first build compiles its own code and the SDK's, with SQLite
// and without: Go's library and SQLite's packages come out of the server's
// shared caches, SQLite's sources with them, and the binary is the one that a
// build with nothing but the tile's own cache makes at the same paths. No
// build can write to what all of them read.
func TestSharedGoCaches(t *testing.T) {
	s := newGoSpace(t)
	s.tile("apps/plain", map[string]string{
		"go.mod":          "module plain\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"backend/main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t_ \"github.com/xbin-dev/xbin/sdk\"\n)\n\nfunc main() { fmt.Println(\"plain\") }\n",
	})
	s.tile("apps/sql", sqliteFiles("sql"))
	s.tile("apps/more", map[string]string{ // …and a module of which SQLite needs the go.mod alone
		"go.mod":          sqliteFiles("more")["go.mod"],
		"go.sum":          sqliteSum,
		"backend/main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"github.com/mattn/go-isatty\"\n\t_ \"modernc.org/sqlite\"\n)\n\nfunc main() { fmt.Println(isatty.IsTerminal(0)) }\n",
	})
	s.start(s.bx)
	if u := s.uses("apps/sql"); u.library != "" || u.sqlite.name != "" {
		t.Fatalf("shared caches in a new workspace: %+v", u)
	}
	s.make()

	bin, packages := s.build("apps/plain")
	mustRun(t, bin, "plain")
	if o := own("plain", packages); len(packages) == 0 || len(o) > 0 {
		t.Errorf("a new tile's first build compiled %q", packages)
	}
	bin, packages = s.build("apps/sql")
	mustRun(t, bin, "42")
	if o := own("sql", packages); len(packages) == 0 || len(o) > 0 {
		t.Errorf("a new tile's first build with SQLite compiled %q", packages)
	}
	_, mod := goCaches(s.root, "apps/sql")
	if ents, err := os.ReadDir(mod); err != nil || len(ents) != 0 {
		t.Errorf("a tile that needs SQLite's modules alone has copies of its own: %v %v", ents, err)
	}
	shared, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("no build can write them", func(t *testing.T) {
		c, _ := s.r.Reg.Component("apps/sql")
		u := s.uses("apps/sql")
		q := u.sqlite
		cmd, _, err := s.r.goBuildCmd(c, "./backend", goBuild{outDir: filepath.Join(s.root, ".xbin/build", util.CompKey("apps/sql")), caches: u})
		if err != nil {
			t.Fatal(err)
		}
		was := filesOf(t, s.r.sharedDir())
		cmd.Argv = append([]string{"sh", "-c", `for d; do if ( : > "$d/x" ) 2>/dev/null; then echo "wrote $d"; else echo "read-only $d"; fi; done; ls "$GOCACHE" >/dev/null && : > "$GOCACHE/x" && echo own`, "sh"},
			helperDir+"/library", helperDir+"/sqlite", modulesPath, q.downloads(), modulesPath+"/modernc.org", helperDir+"/library/00")
		res, err := confine.Run(context.Background(), cmd)
		if out := string(res.Stdout); err != nil || strings.Contains(out, "wrote") || strings.Count(out, "read-only") != 6 || !strings.Contains(out, "own") {
			t.Errorf("%v\n%s%s", err, out, res.Stderr)
		}
		// …and by their paths in the workspace, where a build has nothing of them
		cmd.Argv = append(cmd.Argv[:4:4], s.r.sharedDir(), u.library, q.packages, q.modules)
		if _, err := confine.Run(context.Background(), cmd); err != nil {
			t.Error(err)
		}
		if is := filesOf(t, s.r.sharedDir()); !slices.Equal(is, was) {
			t.Errorf("a build changed them: %d files and directories, %d before", len(is), len(was))
		}
	})

	// what the shared caches don't have after all: the tile has its modules
	// itself from then on
	t.Run("a module that is missing", func(t *testing.T) {
		c, _ := s.r.Reg.Component("apps/more")
		_, mod := goCaches(s.root, "apps/more")
		if !s.uses("apps/more").sources {
			t.Fatal("the premise: its go.mod names SQLite's modules alone")
		}
		if _, err := s.r.build(c); err != nil {
			t.Fatalf("build: %v", err)
		}
		if ents, err := os.ReadDir(filepath.Join(mod, "github.com", "mattn")); err != nil || len(ents) != 1 {
			t.Errorf("its own module cache: %v %v", ents, err)
		}
		if u := s.uses("apps/more"); u.sources || !u.constant || u.sqlite.packages == "" {
			t.Errorf("its next build: %+v", u)
		}
		if _, packages := s.build("apps/more"); len(packages) != 0 {
			t.Errorf("its next build compiled %q", packages)
		}
	})

	// another xbind finds them; one that is told to do without, and one from
	// before them, build with the tile's own cache
	s.start(s.bx)
	if u := s.uses("apps/sql"); u.library == "" || u.sqlite.packages == "" || !u.sources {
		t.Errorf("after a restart: %+v", u)
	}
	t.Setenv("XBIN_GO_CACHE", "own")
	s.start(s.bx)
	if u := s.uses("apps/sql"); u.library != "" || u.sqlite.name != "" {
		t.Errorf("XBIN_GO_CACHE=own: %+v", u)
	}
	if err := os.RemoveAll(filepath.Join(s.root, ".xbin", "cache", "tile", util.CompKey("apps/sql"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	bin, packages = s.build("apps/sql")
	if !slices.Contains(packages, "runtime") || !slices.Contains(packages, "modernc.org/sqlite/lib") {
		t.Errorf("the control, with the tile's own cache alone, compiled only %q", packages)
	}
	if alone, err := os.ReadFile(bin); err != nil || !bytes.Equal(alone, shared) {
		t.Errorf("the binary made with the shared caches (%d bytes) isn't the one made without (%d bytes, %v)", len(shared), len(alone), err)
	}
}

// filesOf is every path beneath dir, with its size and times.
func filesOf(t *testing.T, dir string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := e.Info()
		if err == nil {
			out = append(out, fmt.Sprint(p, " ", fi.Size(), " ", fi.ModTime().UnixNano()))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func workOf(t *testing.T, r *Runner, c *registry.Component) *deps.Work {
	t.Helper()
	w, ok := r.buildWork(c, "./backend", "", nil)
	if !ok {
		t.Fatal("no module")
	}
	return &w
}

// A tile that an xbind before this one built goes on using what that one had
// compiled: its modules are seen where they were, or each would be compiled
// again after the upgrade, for every tile of a server at once. With another
// Go nothing of it is of use, and the tile moves.
func TestSharedGoKeepsAnOldTilesCache(t *testing.T) {
	s := newGoSpace(t)
	version, sums := xsysPin(t)
	files := map[string]string{
		"go.mod":          "module old\n\ngo 1.24\n\nrequire golang.org/x/sys " + version + "\n",
		"go.sum":          sums,
		"backend/main.go": "package main\n\nimport \"golang.org/x/sys/unix\"\n\nfunc main() { println(unix.Getpid() > 0) }\n",
	}
	s.tile("apps/old", files)
	s.start("")
	const before = true
	bin, packages := s.build("apps/old", before)
	mustRun(t, bin, "true")
	if !slices.Contains(packages, "golang.org/x/sys/unix") {
		t.Fatalf("the first build compiled %q", packages)
	}

	s.start(s.bx)
	s.makeLibrary("fmt", "bytes", "encoding/binary", "sort", "sync", "syscall", "time") // enough for these tiles
	files["backend/main.go"] = strings.Replace(files["backend/main.go"], "> 0", "> 1", 1)
	s.tile("apps/old", files)
	bin, packages = s.build("apps/old")
	mustRun(t, bin, "true")
	if fmt.Sprint(packages) != "[main]" {
		t.Errorf("after the upgrade a tile's build compiled %q again", packages)
	}
	gocache, _ := goCaches(s.root, "apps/old")
	if p, known := placeOf(gocache, s.id()); !known || p.At != "" {
		t.Errorf("where its modules are: %+v %v", p, known)
	}
	// and back: the xbind before finds its cache as it was
	bin, packages = s.build("apps/old", before)
	mustRun(t, bin, "true")
	if len(packages) != 0 {
		t.Errorf("back on the xbind before, a build compiled %q again", packages)
	}

	// a new tile beside it, and this one once another Go builds
	s.tile("apps/new", files)
	if err := s.r.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	s.build("apps/new")
	newcache, _ := goCaches(s.root, "apps/new")
	if p, known := placeOf(newcache, s.id()); !known || p.At != modulesPath {
		t.Errorf("a new tile's modules: %+v %v", p, known)
	}
	if p, known := placeOf(gocache, "another"); known || p.At != modulesPath {
		t.Errorf("an old tile's modules once another Go builds: %+v %v", p, known)
	}
}

// fakeSQLite adds a version of a module with SQLite's path to the proxy at dir,
// one small package, and answers a go.mod's and a go.sum's lines for it, which
// need that Go.
func fakeSQLite(t *testing.T, dir, version, goLine string) (mod, sum string) {
	t.Helper()
	files := [][2]string{{"go.mod", "module modernc.org/sqlite\n"}, {"sqlite.go", "package sqlite\n\nconst Version = \"" + version + "\"\n"}}
	var zipped bytes.Buffer
	z := zip.NewWriter(&zipped)
	hash := func(names string, files ...[2]string) string { // golang.org/x/mod/sumdb/dirhash
		h := sha256.New()
		for _, f := range files {
			fmt.Fprintf(h, "%x  %s%s\n", sha256.Sum256([]byte(f[1])), names, f[0])
		}
		return "h1:" + base64.StdEncoding.EncodeToString(h.Sum(nil))
	}
	top := "modernc.org/sqlite@" + version + "/"
	for _, f := range files {
		w, err := z.Create(top + f[0])
		if err == nil {
			_, err = w.Write([]byte(f[1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	at := "modernc.org/sqlite/@v/" + version
	putIn(t, dir, at+".info", `{"Version":"`+version+`"}`)
	putIn(t, dir, at+".mod", files[0][1])
	putIn(t, dir, at+".zip", zipped.String())
	return "\ngo " + goLine + "\n\nrequire modernc.org/sqlite " + version + "\n",
		"modernc.org/sqlite " + version + " " + hash(top, files...) + "\nmodernc.org/sqlite " + version + "/go.mod " + hash("", files[0]) + "\n"
}

// A tile that uses SQLite and nothing else has no copies of its modules. It is
// built from the shared ones whatever comes: a later xbind that names another
// version, another Go on the host, and no network meanwhile. What was compiled
// of its version goes on being used, and is compiled again for another Go.
func TestSharedGoOutlivesAVersion(t *testing.T) {
	s := newGoSpace(t)
	mod, sum, was := sqliteMod, sqliteSum, tcVal
	defer func() { sqliteMod, sqliteSum, tcVal = mod, sum, was }()
	proxy := t.TempDir()
	this, _, _ := strings.Cut(strings.TrimPrefix(tcVal.version, "go"), "-") // the newest that there can be here
	mod1, sum1 := fakeSQLite(t, proxy, "v1.1.0", "1.24")
	mod2, sum2 := fakeSQLite(t, proxy, "v1.2.0", this)
	mod3, sum3 := fakeSQLite(t, proxy, "v1.3.0", "1.24")
	for name, v := range map[string][2]string{"one": {mod1, sum1}, "two": {mod2, sum2}} {
		s.tile("apps/"+name, map[string]string{"go.mod": "module " + name + "\n" + v[0], "go.sum": v[1],
			"backend/main.go": "package main\n\nimport \"modernc.org/sqlite\"\n\nfunc main() { println(sqlite.Version) }\n"})
	}
	network := func(there bool) {
		tcVal.goproxy, tcVal.download = "off", ""
		if there {
			tcVal.download = proxy
		}
	}
	xbind := func(m, sum string) error { // that names this version starts, and makes what is missing
		sqliteMod, sqliteSum = "module shared\n"+m, sum
		s.start(s.bx)
		s.r.builds.shared.what = []string{"runtime"}
		s.r.askShared(deps.RequireLines([]byte(sqliteMod)))
		return s.r.makeShared(context.Background())
	}
	n := 0
	builds := func(when, name, version string) (others []string) {
		t.Helper()
		n++
		putIn(t, s.root, "apps/"+name+"/backend/more.go", fmt.Sprintf("package main // %d\n", n))
		bin, packages := s.build("apps/" + name)
		mustRun(t, bin, version)
		if len(packages) == 0 {
			t.Errorf("%s: the build of a change compiled nothing", when)
		}
		return own(name, packages)
	}
	alone := func(when, name, version string) {
		t.Helper()
		if others := builds(when, name, version); len(others) > 0 {
			t.Errorf("%s, a tile with %s compiled %q", when, version, others)
		}
	}
	there := func(when string, want ...string) {
		t.Helper()
		var got []string
		for _, names := range []string{"*", "sqlite-*/go-build-*"} {
			dirs, _ := filepath.Glob(filepath.Join(s.r.sharedDir(), names))
			for _, d := range dirs {
				name, _, _ := strings.Cut(filepath.Base(d), "-")
				got = append(got, name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}

	network(true)
	if err := xbind(mod1, sum1); err != nil {
		t.Fatal(err)
	}
	alone("at first", "one", "v1.1.0")
	there("one version", "library", "sqlite", "go")

	network(false)
	if err := xbind(mod2, sum2); err == nil || !strings.Contains(err.Error(), "having SQLite's sources once") {
		t.Errorf("another version, without a network: %v", err)
	}
	alone("a later xbind names another version", "one", "v1.1.0")
	network(true)
	if err := xbind(mod2, sum2); err != nil {
		t.Fatal(err)
	}
	network(false)
	alone("…and has it", "one", "v1.1.0")
	alone("…and has it", "two", "v1.2.0")
	there("two versions", "library", "sqlite", "sqlite", "go", "go")

	// what is there is of another Go than this one: the host has it no more
	built, err := filepath.Glob(filepath.Join(s.r.sharedDir(), "*", sharedBuilt+s.id()))
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range append(built, s.r.sharedLibrary(s.id())) {
		if err := os.Rename(at, strings.TrimSuffix(at, s.id())+"another"); err != nil {
			t.Fatal(err)
		}
	}
	s.start(s.bx)
	if others := builds("another Go", "one", "v1.1.0"); !slices.Contains(others, "modernc.org/sqlite") {
		t.Errorf("the premise: nothing is compiled for this Go yet, and a build compiled %q", others)
	}
	if err := xbind(mod3, sum3); err == nil || !strings.Contains(err.Error(), "having SQLite's sources once") {
		t.Errorf("another Go and another version, without a network: %v", err)
	}
	alone("another Go has compiled those that are there", "two", "v1.2.0")
	there("another Go", "library", "sqlite", "sqlite", "go", "go")
	if left, _ := filepath.Glob(filepath.Join(s.r.sharedDir(), "*", "*another")); len(left) > 0 {
		t.Errorf("what the other Go compiled is still there: %v", left)
	}
}

// Where a shared cache can't be made, or stops working under a running
// xbind, a tile is built with its own.
func TestSharedGoCacheThatIsNoHelp(t *testing.T) {
	s := newGoSpace(t)
	s.tile("apps/x", map[string]string{
		"go.mod":          "module x\n\ngo 1.24\n",
		"backend/main.go": "package main\n\nfunc main() { println(\"x\") }\n",
	})
	s.start(s.bx)
	s.makeLibrary("runtime")
	c, _ := s.r.Reg.Component("apps/x")
	ok := func(what string) {
		t.Helper()
		putIn(t, s.root, "apps/x/backend/main.go", "package main\n\nfunc main() { println(\"x\") } // "+what+"\n")
		bin, err := s.r.build(c)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		mustRun(t, bin, "x")
	}
	ok("with Go's library alone")

	// a bx that starts and then ends in the middle, and one that isn't there
	bad := filepath.Join(t.TempDir(), "bx")
	putIn(t, filepath.Dir(bad), "bx", "#!/bin/sh\necho '{\"ID\":0,\"KnownCommands\":[\"get\"]}'\nread x\nexit 0\n")
	if err := os.Chmod(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	s.start(bad)
	if s.uses("apps/x").library == "" {
		t.Fatal("the premise: a helper that is there is used")
	}
	ok("a helper that ends in the middle of a build")
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	ok("a helper that is gone")

	putIn(t, filepath.Dir(bad), "bx", "#!/bin/sh\nexit 1\n") // …and one from before there was a helper
	if err := os.Chmod(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	ok("a bx that is no helper")

	s.start(s.bx)
	if err := os.RemoveAll(filepath.Join(s.uses("apps/x").library, "00")); err != nil {
		t.Fatal(err)
	}
	ok("a part of a shared cache that was deleted")
	if err := os.RemoveAll(s.r.sharedDir()); err != nil {
		t.Fatal(err)
	}
	ok("a shared cache that was deleted")
}
