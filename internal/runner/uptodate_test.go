package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// upSpace is a workspace whose tile apps/x is built from all that a build can
// read: files of its own of every kind, embedded ones, another tile's module,
// one that its go.mod replaces with a directory, and the SDK. Its builds are
// real, without a sandbox: confine runs the go command directly where nobody
// gave it a rootfs.
type upSpace struct {
	t    *testing.T
	root string
	r    *Runner
	c    *registry.Component
	out  string
}

const upMain = `package main

import (
	"embed"

	_ "example.com/dep/more"
	_ "example.com/dep/sub"
	_ "x/backend/far/off"

	"example.com/dep"
	"lib/greet"
	"github.com/xbin-dev/xbin/sdk"
	"x/backend/part"
)

//go:embed one.txt
//go:embed deep/down/two.txt
//go:embed glob/*/n*.txt
//go:embed whole
var files embed.FS

func main() { println(greet.Hi, dep.Name, xbin.Name, part.Name()) }
`

// upSDK is an SDK for the tests, in XBIN_SDK_PATH.
func upSDK(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go")
	}
	sdk := t.TempDir()
	putIn(t, sdk, "go.mod", "module github.com/xbin-dev/xbin/sdk\n\ngo 1.24\n")
	putIn(t, sdk, "xbin.go", "package xbin\n\nconst Name = \"sdk\"\n")
	t.Setenv("XBIN_SDK_PATH", sdk)
	for _, k := range []string{"GOFLAGS", "GOTOOLCHAIN", "XBIN_GO_BUILD"} {
		t.Setenv(k, "")
	}
	return sdk
}

func newUpSpace(t *testing.T) *upSpace {
	t.Helper()
	w := &upSpace{t: t, root: t.TempDir()}
	for rel, text := range map[string]string{
		"xbin.json":        `{"schema":1}`,
		"apps/x/xbin.json": `{"runtime":"go"}`,
		"apps/x/go.mod": "module x\n\ngo 1.24\n\nrequire (\n\texample.com/dep v1.0.0\n\texample.com/dep/more v1.0.0\n\texample.com/dep/sub v1.0.0\n\tgithub.com/xbin-dev/xbin/sdk v0.0.0\n)\n\n" +
			"replace (\n\texample.com/dep => ./dep\n\texample.com/dep/more => ./depmore\n\texample.com/dep/sub => ./depsub\n)\n",
		"apps/x/backend/main.go":            upMain,
		"apps/x/backend/off.go":             "//go:build never\n\npackage main\n\nfunc init() { println(\"never\") }\n",
		"apps/x/backend/main_test.go":       "package main\n",
		"apps/x/backend/one.txt":            "1",
		"apps/x/backend/deep/down/two.txt":  "2",
		"apps/x/backend/glob/a/n1.txt":      "a",
		"apps/x/backend/glob/b/other.md":    "b",
		"apps/x/backend/whole/in/file.txt":  "whole",
		"apps/x/backend/whole/empty/.keep":  "",
		"apps/x/backend/part/part.go":       "package part\n\nfunc Name() string\n",
		"apps/x/backend/part/part_amd64.s":  "#include \"textflag.h\"\n#include \"part.h\"\n\nTEXT ·Name(SB), NOSPLIT, $0-16\n\tMOVQ $0, ret+0(FP)\n\tMOVQ $LEN, ret+8(FP)\n\tRET\n",
		"apps/x/backend/part/part.h":        "#define LEN 0\n",
		"apps/x/dep/go.mod":                 "module example.com/dep\n",
		"apps/x/dep/dep.go":                 "package dep\n\nconst Name = \"dep\"\n",
		"apps/x/dep/more/more.go":           "package more\n",
		"apps/x/dep/sub/README":             "no package, so far\n",
		"apps/x/depmore/go.mod":             "module example.com/dep/more\n", // (and no package, so far)
		"apps/x/depsub/go.mod":              "module example.com/dep/sub\n",
		"apps/x/depsub/sub.go":              "package sub\n",
		"apps/x/backend/far/off/off.go":     "package off\n",
		"apps/x/index.html":                 "<p>x",
		"apps/lib/xbin.json":                `{}`,
		"apps/lib/go.mod":                   "module lib\n\ngo 1.24\n",
		"apps/lib/greet/greet.go":           "package greet\n\nconst Hi = \"hi\"\n",
		"apps/lib/unused/unused.go":         "package unused\n",
		".xbin/cache/tile/README":           "",
		"apps/x/backend/part/part_other.go": "//go:build !amd64\n\npackage part\n\nfunc init() {}\n",
	} {
		w.put(rel, text)
	}
	if strings.Contains(upGoarch(), "arm64") { // the assembly above is amd64's
		w.put("apps/x/backend/part/part.go", "package part\n\nfunc Name() string { return \"\" }\n")
	}
	// the machine's build cache for the tile's own: these are no tests of a
	// cold one
	b, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Skip("no build cache:", err)
	}
	gocache, _ := goCaches(w.root, "apps/x")
	if err := os.MkdirAll(filepath.Dir(gocache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(strings.TrimSpace(string(b)), gocache); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Open(w.root)
	if err != nil {
		t.Fatal(err)
	}
	w.start(reg)
	return w
}

func upGoarch() string {
	b, _ := exec.Command("go", "env", "GOARCH").Output()
	return string(b)
}

// start is an xbind's start on the workspace: another runner.
func (w *upSpace) start(reg *registry.Registry) {
	w.t.Helper()
	w.r = &Runner{Root: w.root, Isolate: true, Reg: reg, states: map[string]*state{}}
	c, ok := reg.Component("apps/x")
	if !ok {
		w.t.Fatal("no apps/x")
	}
	w.c = c
	w.out = filepath.Join(w.root, ".xbin", "build", util.CompKey("apps/x"), "bin")
}

func (w *upSpace) put(rel, text string) { w.t.Helper(); putIn(w.t, w.root, rel, text) }

// builds is how many go builds of the tile have run.
func (w *upSpace) builds() int {
	w.r.gobuild.onto.mu.Lock()
	defer w.r.gobuild.onto.mu.Unlock()
	return w.r.gobuild.onto.all[w.out]
}

// build builds the tile as a start does, and reports whether a go build ran.
func (w *upSpace) build() bool {
	w.t.Helper()
	was := w.builds()
	if bin, err := w.r.build(w.c); err != nil || bin != w.out {
		w.t.Fatalf("build: %q %v", bin, err)
	}
	return w.builds() > was
}

// clockOn waits until the file system's clock is past what a build takes for
// the last moment before it.
func clockOn(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	now := func() int64 {
		var st unix.Stat_t
		p := filepath.Join(d, "clock")
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := unix.Stat(p, &st); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(p)
		return max(st.Mtim.Nano(), st.Ctim.Nano())
	}
	// (and a tick of it more: a time that a program gave a file is ahead of it)
	for from := now(); now() <= from+int64(fineClock+20*time.Millisecond); {
		time.Sleep(time.Millisecond)
	}
}

// A tile that nothing has changed for isn't built again, by another xbind
// either; and whatever a build reads, one thing in each case, leads to a build
// when it changes. A case that is left out of what is looked at is a tile that
// goes on with its old code.
func TestNoBuildWhereNothingChanged(t *testing.T) {
	sdk := upSDK(t)
	type change struct {
		name string
		make func(w *upSpace)
	}
	// where the go command looks for something that isn't there: with it, the
	// build fails
	looked := map[string][2]string{
		"a go.mod between a package and its module":     {"apps/x/backend/far/go.mod", "module far\n"},
		"a package that two modules hold":               {"apps/x/dep/sub/sub.go", "package sub\n"},
		"…one of them at its root":                      {"apps/x/depmore/more.go", "package more\n"},
		"a go.mod in the directory of a package of it":  {"apps/x/backend/part/go.mod", "module part\n"},
		"a go.mod between a package and what it embeds": {"apps/x/backend/deep/go.mod", "module deep\n"},
	}
	put := func(rel, text string) func(w *upSpace) { return func(w *upSpace) { w.put(rel, text) } }
	more := func(rel, text string) func(w *upSpace) { return func(w *upSpace) { w.append(rel, text) } }
	changes := []change{
		{"its code", more("apps/x/backend/main.go", "\n")},
		{"its code, as long and as old as it was", func(w *upSpace) { keepLook(w, "apps/x/backend/main.go", "println", "print  ") }},
		{"a new file", put("apps/x/backend/new.go", "package main\n")},
		{"a file gone", func(w *upSpace) { w.remove("apps/x/backend/new.go") }},
		{"a file that its constraints left out", put("apps/x/backend/off.go", "package main\n")},
		{"a test", more("apps/x/backend/main_test.go", "// more\n")},
		{"another package of its own", more("apps/x/backend/part/part_other.go", "// more\n")},
		{"assembly", more("apps/x/backend/part/part_amd64.s", "\n")},
		{"a header", more("apps/x/backend/part/part.h", "\n")},
		{"a profile that is new", put("apps/x/backend/default.pgo", "")},
		{"a profile that is another", put("apps/x/backend/default.pgo", "")}, // (its times are)
		{"an embedded file", put("apps/x/backend/one.txt", "2")},
		{"a new file that a pattern matches", put("apps/x/backend/glob/b/n2.txt", "")},
		{"a new directory that a pattern matches in", put("apps/x/backend/glob/c/n3.txt", "")},
		{"a new file in an embedded directory", put("apps/x/backend/whole/empty/new.txt", "")},
		{"its go.mod", more("apps/x/go.mod", "\n// more\n")},
		{"a go.sum that is new", put("apps/x/go.sum", "")},
		{"the go.mod of a directory that stands for a module", put("apps/x/dep/go.mod", "module example.com/dep\n\ngo 1.24\n")},
		{"the code there", more("apps/x/dep/dep.go", "\n")},
		{"another tile's code", more("apps/lib/greet/greet.go", "\n")},
		{"another tile's go.mod", more("apps/lib/go.mod", "\n")},
		{"another tile that comes to stand for a package", func(w *upSpace) {
			w.put("apps/lib/greet/more/go.mod", "module lib/greet/more\n")
			w.put("apps/lib/greet/more/xbin.json", `{}`)
			w.put("apps/lib/greet/more/more.go", "package more\n")
			w.append("apps/lib/unused/unused.go", "\nimport _ \"lib/greet/more\"\n") // in no package of the build, but in a module of it
		}},
		{"the binary, deleted", func(w *upSpace) { w.remove(strings.TrimPrefix(w.out, w.root)) }},
		{"the binary, all zeros after a crash", func(w *upSpace) {
			b, err := os.ReadFile(w.out)
			if err == nil {
				err = os.WriteFile(w.out, make([]byte, len(b)), 0o755)
			}
			if err != nil {
				w.t.Fatal(err)
			}
		}},
		{"the go.work.sum of its builds", func(w *upSpace) {
			g, _ := w.asked()
			putIn(w.t, filepath.Dir(g.gowork), "go.work.sum", "example.com/m v1.0.0/go.mod h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n")
		}},
		{"nothing, but what was written down is cut short", func(w *upSpace) {
			g, _ := w.asked()
			if err := os.Truncate(g.record, 100); err != nil {
				w.t.Fatal(err)
			}
		}},
		{"nothing, but what was written down is gone", func(w *upSpace) {
			g, _ := w.asked()
			if err := os.Remove(g.record); err != nil {
				w.t.Fatal(err)
			}
		}},
	}
	// one after the other in a few workspaces side by side: a build of the
	// same tile, with nothing to be done before it and one thing after
	const spaces = 4
	needs := map[string]bool{"a new file": true, "a profile that is new": true} // …for another case
	t.Run("in the workspace", func(t *testing.T) {
		for i := range spaces {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				w := newUpSpace(t)
				clockOn(t)
				w.build()
				w.restart()
				w.none("after a restart of xbind")
				for j, c := range changes {
					if j%spaces != i && !needs[c.name] {
						continue
					}
					c.make(w)
					w.rescan()
					clockOn(t) // what is too young isn't written down (TestTooYoungToTell)
					if !w.build() {
						t.Errorf("%s: no build", c.name)
					}
					w.none(c.name + ", and nothing since")
				}
				for rel, text := range map[string]string{ // what no build reads
					"apps/x/index.html": "<p>y", "apps/x/notes/new.txt": "", "apps/x/backend/glob/b/other.md": "c",
					"apps/new/xbin.json": `{}`, "apps/new/go.mod": "module new\n",
				} {
					w.put(rel, text)
				}
				w.rescan()
				w.none("a change that no build reads")
				if i > 0 {
					return
				}
				for name, f := range looked {
					w.put(f[0], f[1])
					if _, err := w.r.build(w.c); err == nil {
						t.Errorf("%s: no build, or one that went well", name)
					}
					w.remove(f[0])
					clockOn(t)
					if !w.build() {
						t.Errorf("%s: no build after one that failed", name)
					}
					w.none(name + " is gone again")
				}
			})
		}
	})
	w := newUpSpace(t)
	clockOn(t)
	w.build()
	w.none("before the SDK changes")
	putIn(t, sdk, "more.go", "package xbin\n")
	if !w.build() {
		t.Error("the SDK: no build")
	}
}

func (w *upSpace) rescan() {
	w.t.Helper()
	if err := w.r.Reg.Rescan(); err != nil {
		w.t.Fatal(err)
	}
	w.c, _ = w.r.Reg.Component("apps/x")
}

func (w *upSpace) restart() {
	w.t.Helper()
	reg, err := registry.Open(w.root)
	if err != nil {
		w.t.Fatal(err)
	}
	w.start(reg)
}

// none checks that a start builds nothing.
func (w *upSpace) none(when string) {
	w.t.Helper()
	g, cmd := w.asked()
	why, _ := w.r.changedSince(w.c, cmd, g)
	if w.build() {
		w.t.Errorf("%s: a build, for %s", when, why)
	}
}

// asked is the build that a start would run.
func (w *upSpace) asked() (goBuild, confine.Cmd) {
	w.t.Helper()
	work, ok := w.r.buildWork(w.c, "./backend", "", nil)
	if !ok {
		w.t.Fatal("no module")
	}
	gocache, modcache := goCaches(w.root, "apps/x")
	g := goBuild{out: w.out, outDir: filepath.Dir(w.out), gocache: gocache, modcache: modcache, work: &work, record: lastBuildFile(gocache)}
	g.gowork = filepath.Join(filepath.Dir(gocache), "work", buildWorkName(work.GoWork), "go.work")
	cmd, _, err := w.r.goBuildCmd(w.c, "./backend", g)
	if err != nil {
		w.t.Fatal(err)
	}
	return g, cmd
}

func (w *upSpace) remove(rel string) {
	w.t.Helper()
	if err := os.Remove(filepath.Join(w.root, rel)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *upSpace) append(rel, text string) {
	w.t.Helper()
	b, err := os.ReadFile(filepath.Join(w.root, rel))
	if err != nil {
		w.t.Fatal(err)
	}
	w.put(rel, string(b)+text)
}

// keepLook changes a file's content and gives it back its size and its time.
func keepLook(w *upSpace, rel, was, is string) {
	w.t.Helper()
	p := filepath.Join(w.root, rel)
	fi, err := os.Stat(p)
	if err != nil {
		w.t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		w.t.Fatal(err)
	}
	w.put(rel, strings.Replace(string(b), was, is, 1))
	if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
		w.t.Fatal(err)
	}
	if now, err := os.Stat(p); err != nil || now.Size() != fi.Size() || !now.ModTime().Equal(fi.ModTime()) {
		w.t.Fatalf("the file looks another: %v %v", now, err)
	}
}

// upGo is a Go toolchain of the test's own: this machine's, but for its
// program, which is a script here, and its version. after is run after each
// build.
func upGo(t *testing.T) (root, after string) {
	t.Helper()
	b, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip("no go:", err)
	}
	real := strings.TrimSpace(string(b))
	root, after = t.TempDir(), filepath.Join(t.TempDir(), "after")
	ents, err := os.ReadDir(real)
	if err != nil {
		t.Skip("no GOROOT:", err)
	}
	for _, e := range ents {
		from, to := filepath.Join(real, e.Name()), filepath.Join(root, e.Name())
		switch e.Name() {
		case "VERSION", "go.env":
			b, err := os.ReadFile(from)
			if err != nil {
				t.Skip(err)
			}
			putIn(t, root, e.Name(), string(b))
		case "bin":
		default:
			if err := os.Symlink(from, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	putIn(t, root, "bin/go", "#!/bin/sh\nexport GOROOT='"+root+"'\n'"+real+"/bin/go' \"$@\" || exit $?\n"+
		"if [ \"$1\" = build ] && [ -e '"+after+"' ]; then . '"+after+"'; fi\n")
	if err := os.Chmod(filepath.Join(root, "bin/go"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	anotherGo(t)
	return root, after
}

// anotherGo has the runner find its toolchain anew, now and after the test.
func anotherGo(t *testing.T) {
	forget := func() { tcOnce, tcVal, tcErr = sync.Once{}, toolchain{}, nil }
	forget()
	t.Cleanup(forget)
}

// The toolchain and the operator's settings are part of what a build is made
// from; a setting that has it read what isn't looked at has it run each time.
func TestBuildAfterSettings(t *testing.T) {
	upSDK(t)
	root, _ := upGo(t)
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("XBIN_CONFINE_TRACE", trace)
	runs := func() (tools []string) { // sh: a build with the list of what it read, go: one without
		b, _ := os.ReadFile(trace)
		_ = os.Remove(trace)
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			tools = append(tools, l[strings.LastIndex(l, " ")+1:])
		}
		return tools
	}
	w := newUpSpace(t)
	clockOn(t)
	w.build()
	w.none("at first")
	runs()
	again := func(what string) {
		t.Helper()
		if w.build(); !slices.Equal(runs(), []string{"sh"}) {
			t.Errorf("%s: no build", what)
		}
		w.none(what + ", and nothing since")
		if ran := runs(); !slices.Equal(ran, []string{""}) {
			t.Errorf("%s: %q ran for a start that builds nothing", what, ran)
		}
	}
	t.Setenv("GOPRIVATE", "example.com/*")
	again("a setting of the operator's")
	touch(t, filepath.Join(root, "bin/go"))
	clockOn(t)
	again("another go program")
	touch(t, filepath.Join(root, "VERSION"))
	clockOn(t)
	again("another version of Go")
	t.Setenv("GOPROXY", "off") // where modules come from is no part of the binary
	anotherGo(t)
	w.none("another GOPROXY")

	runs()
	each := func(what string) {
		t.Helper()
		for range 2 {
			w.build()
			if ran := runs(); !slices.Equal(ran, []string{"go"}) {
				t.Errorf("%s: %q ran for a start, want one build and no list", what, ran)
			}
		}
	}
	t.Setenv("GOFLAGS", "-tags=mine")
	each("the operator's own flags")
	t.Setenv("GOFLAGS", "")
	again("without them again")
	t.Setenv("XBIN_GO_BUILD", "always")
	each("XBIN_GO_BUILD=always")
}

func touch(t *testing.T, p string) {
	t.Helper()
	now := time.Now()
	if err := os.Chtimes(p, now, now); err != nil {
		t.Fatal(err)
	}
}

// A file that changes while the build runs, after the build has read it, is
// built at the next start: here the go command itself changes it as it ends,
// the first time.
func TestChangedWhileItBuilt(t *testing.T) {
	upSDK(t)
	_, after := upGo(t)
	w := newUpSpace(t)
	clockOn(t)
	for name, change := range map[string]string{
		"a file":                    "echo >> '" + filepath.Join(w.root, "apps/x/backend/part/part.go") + "'",
		"a file more":               "echo package main > '" + filepath.Join(w.root, "apps/x/backend/late.go") + "'",
		"an embedded file":          "echo >> '" + filepath.Join(w.root, "apps/x/backend/one.txt") + "'",
		"another tile's code":       "echo >> '" + filepath.Join(w.root, "apps/lib/greet/greet.go") + "'",
		"the go command's settings": "echo >> \"$GOROOT/go.env\"",
	} {
		putIn(t, filepath.Dir(after), "after", "rm '"+after+"'\n"+change+"\n")
		w.put("apps/x/backend/main.go", upMain+"// "+name+"\n")
		clockOn(t)
		if !w.build() {
			t.Fatalf("%s: no build", name)
		}
		clockOn(t)
		if !w.build() {
			t.Errorf("%s changed after the build had read it, and the next start doesn't build", name)
		}
		w.none(name + ", and nothing since")
	}
}

// …and one that changed in the last moment before it is too: the clock that
// gives a file its times stands still for some of them.
func TestTooYoungToTell(t *testing.T) {
	upSDK(t)
	w := newUpSpace(t)
	defer func(d time.Duration) { fineClock = d }(fineClock)
	fineClock = time.Hour
	w.build()
	if !w.build() {
		t.Error("a build of files that are all too young was taken to be good")
	}
	fineClock = 0
	clockOn(t)
	w.build()
	w.none("files that are old enough")

	start := time.Unix(1000, 5)
	fineClock = 50 * time.Millisecond
	for ago, want := range map[time.Duration]bool{
		-time.Second: false, 0: false, 49 * time.Millisecond: false, 51 * time.Millisecond: true,
		2*time.Second + 5: false, 4*time.Second + 5: true, // whole seconds: a clock that may not count in less
	} {
		at := start.Add(-ago).UnixNano()
		for _, s := range []stamp{{1, 0, at, 1}, {1, at, 0, 1}} {
			if got := s.before(start.UnixNano()); got != want {
				t.Errorf("changed %v before the build, %v: %v, want %v", ago, s, got, want)
			}
		}
	}
	for off, want := range map[time.Duration]bool{0: false, time.Millisecond: false, time.Second: true, -time.Second: true} {
		if got := clockSet(time.Minute+off, time.Minute); got != want {
			t.Errorf("a clock that is %v off after a minute: set %v", off, got)
		}
	}
}

// The workspace can be another machine's, whose clock is behind xbind's: the
// time that it gave the build's go.work tells when that began there.
func TestTooYoungByAnotherClock(t *testing.T) {
	upSDK(t)
	w := newUpSpace(t)
	clockOn(t)
	w.build()
	g, cmd := w.asked()
	res, err := confine.Run(t.Context(), listed(cmd, "./backend"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.r.writtenDown(w.c, cmd, g, res.Stdout, time.Now()); err != nil {
		t.Fatalf("files that are older than the build: %v", err)
	}
	fi, err := os.Stat(filepath.Join(w.root, "apps/lib/greet/greet.go"))
	if err == nil {
		err = os.Chtimes(g.gowork, fi.ModTime(), fi.ModTime())
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.r.writtenDown(w.c, cmd, g, res.Stdout, time.Now()); err == nil || !strings.Contains(err.Error(), "changed as it was built") {
		t.Errorf("files that are as old as the build's go.work, by the clock that they have in common: %v", err)
	}
}

// The tile's files can be another machine's, whose clock is behind, so that
// one that changes as it is built looks older than the build: it isn't what it
// was when the last build's files were looked at, before this one.
func TestChangedByAClockThatIsBehind(t *testing.T) {
	upSDK(t)
	w := newUpSpace(t)
	clockOn(t)
	w.build()
	g, cmd := w.asked()
	_, g.seen = w.r.changedSince(w.c, cmd, g)
	res, err := confine.Run(t.Context(), listed(cmd, "./backend"))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now().Add(time.Hour) // all that happens now is an hour older than the build
	if err := os.Chtimes(g.gowork, began, began); err != nil {
		t.Fatal(err)
	}
	if _, err := w.r.writtenDown(w.c, cmd, g, res.Stdout, began); err != nil {
		t.Errorf("nothing changed: %v", err)
	}
	w.append("apps/lib/greet/greet.go", "\n")
	if _, err := w.r.writtenDown(w.c, cmd, g, res.Stdout, began); err == nil || !strings.Contains(err.Error(), "greet.go changed as it was built") {
		t.Errorf("another tile's file changed: %v", err)
	}
}

// A list of what a build read counts only when it is whole: one that failed on
// its way names files that all are as they were, and lacks others.
func TestAListThatFailed(t *testing.T) {
	upSDK(t)
	root, _ := upGo(t)
	p := filepath.Join(root, "bin", "go")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	putIn(t, root, "bin/go", strings.Replace(string(b), "|| exit $?\n", "|| exit $?\n[ \"$1\" = list ] && exit 1\n", 1))
	w := newUpSpace(t)
	clockOn(t)
	for range 2 {
		if !w.build() {
			t.Error("no build, by a list that failed")
		}
	}
}

// A file that is new in a directory counts whatever the directory's times say:
// where they come from another machine they can be behind.
func TestADirectoryIsItsNames(t *testing.T) {
	root := t.TempDir()
	names := func() int64 {
		t.Helper()
		s, err := (&Runner{Root: root}).look(filepath.Join(root, "backend"))
		if err != nil || s[1] == 0 || s[2] == 0 {
			t.Fatal(s, err)
		}
		return s[0]
	}
	putIn(t, root, "backend/main.go", "")
	was := names()
	putIn(t, root, "backend/new.go", "")
	if names() == was {
		t.Error("a new file: the directory's stamp has the same names")
	}
	if err := os.Remove(filepath.Join(root, "backend/new.go")); err != nil {
		t.Fatal(err)
	}
	if names() != was {
		t.Error("the file is gone again: the directory's stamp has other names")
	}
}

// A build that failed leaves nothing that says it was good, and neither does
// a version that didn't start.
func TestNothingIsGoodAfterAFailure(t *testing.T) {
	upSDK(t)
	w := newUpSpace(t)
	clockOn(t)
	w.build()
	w.none("at first")
	good, err := os.ReadFile(filepath.Join(w.root, "apps/x/backend/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	w.put("apps/x/backend/main.go", "package main\n\nfunc main() { broken() }\n")
	for range 2 {
		if _, err := w.r.build(w.c); err == nil || !strings.Contains(err.Error(), "undefined: broken") {
			t.Fatalf("broken code: %v", err)
		}
	}
	w.put("apps/x/backend/main.go", string(good))
	clockOn(t)
	if !w.build() {
		t.Error("the code from before the failure: no build")
	}
	w.none("after it")
	s := w.r.stateOf("apps/x", util.MainDeployment)
	w.r.Hub = events.NewHub()
	if err := w.r.notStarted(s, errors.New("it ended by itself")); err == nil {
		t.Fatal("notStarted answered nothing")
	}
	if !w.build() {
		t.Error("the version didn't start, and the next start doesn't build")
	}
}

// Two builds with one output: which wrote it last is nobody's to say.
func TestTwoBuildsAtOnce(t *testing.T) {
	d := t.TempDir()
	record := filepath.Join(d, "built.json")
	var b buildsUnder
	there := func() bool { return pathExists(record) }
	first := b.begin("bin", record)
	second := b.begin("bin", record)
	other := b.begin("another bin", filepath.Join(d, "other.json"))
	if first([]byte("1")) == nil || there() {
		t.Error("the first was written down")
	}
	if second([]byte("2")) == nil || there() {
		t.Error("the second was written down")
	}
	if err := other([]byte("3")); err != nil {
		t.Error("a build onto another output wasn't written down:", err)
	}
	third := b.begin("bin", record)
	if err := third([]byte("4")); err != nil || !there() {
		t.Errorf("one by itself wasn't written down: %v", err)
	}
	if b.begin("bin", record); there() {
		t.Error("what was written down of the last build outlives the beginning of the next")
	}
}

// Another tile's record under the same key (a CompKey can collide), one of
// another format, and one that names nothing say nothing.
func TestWhatIsWrittenDownIsForThisTile(t *testing.T) {
	upSDK(t)
	w := newUpSpace(t)
	clockOn(t)
	w.build()
	g, cmd := w.asked()
	if why, _ := w.r.changedSince(w.c, cmd, g); why != "" {
		t.Fatalf("at first: %s", why)
	}
	b, err := os.ReadFile(g.record)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(l *lastBuild){
		"another tile's": func(l *lastBuild) { l.Tile = "apps/y" },
		"another format": func(l *lastBuild) { l.Format++ },
		"nothing read":   func(l *lastBuild) { l.Read = nil },
		"nothing built":  func(l *lastBuild) { l.Bin = stamp{} },
		"zeros where a crash left the binary its size and its times": func(l *lastBuild) { l.Head = hashOf([]byte("another beginning")) },
		"another's files": func(l *lastBuild) { l.Read = map[string]stamp{"/etc/passwd": {1, 2, 3, 4}} },
	} {
		var l lastBuild
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		edit(&l)
		text, err := json.Marshal(l)
		if err == nil {
			err = os.WriteFile(g.record, text, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if why, _ := w.r.changedSince(w.c, cmd, g); why == "" {
			t.Errorf("%s: taken to be good", name)
		}
	}
}
