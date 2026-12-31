//go:build linux && integration

// Run with: go test -tags=integration ./internal/runner/ -run AnotherGo
// Needs what sharedcache_linux_test.go does.
package runner

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// anotherGoMade writes the program at from to where the last build of tile
// left its own, as if another Go had made it: with the version of one in place
// of this machine's.
func (s *goSpace) anotherGoMade(from, tile string) (path, version string) {
	s.t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		s.t.Fatal(err)
	}
	is := goRelease(tcVal.version)
	version = "go1." + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '1'
		}
		return r
	}, strings.TrimPrefix(is, "go1."))
	path = filepath.Join(s.root, ".xbin", "build", util.CompKey(tile), "bin")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	clockOn(s.t) // (it was made some time after the last change of the code)
	_ = os.Remove(path)
	if err := os.WriteFile(path, bytes.ReplaceAll(b, []byte(is), []byte(version)), 0o755); err != nil {
		s.t.Fatal(err)
	}
	return path, version
}

// What an xbind that wrote nothing down had compiled is of no use once another
// Go builds, which its program tells: the tile takes what all share, as a new
// one does. (With the same Go it stays as it was: TestSharedGoKeepsAnOldTilesCache.)
func TestAnotherGoMadeAnOldTilesCache(t *testing.T) {
	s := newGoSpace(t)
	files := map[string]string{
		"go.mod":          "module old\n\ngo 1.24\n",
		"backend/main.go": "package main\n\nfunc main() { println(\"old\") }\n",
	}
	for _, name := range []string{"apps/old", "apps/same"} {
		s.tile(name, files)
	}
	s.start("")
	bins := map[string]string{}
	for _, name := range []string{"apps/old", "apps/same"} {
		bins[name], _ = s.build(name, true)
	}
	s.anotherGoMade(bins["apps/old"], "apps/old")

	s.start(s.bx)
	s.makeLibrary("runtime")
	for name, at := range map[string]string{"apps/old": modulesPath, "apps/same": ""} {
		c, _ := s.r.Reg.Component(name)
		bin, err := s.r.build(c)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		mustRun(t, bin, "old")
		gocache, _ := goCaches(s.root, name)
		if p, known := placeOf(gocache, s.id()); !known || p.At != at || p.Full != (at != "") {
			t.Errorf("%s: what is written down of its caches: %+v (%v), want its modules at %q", name, p, known, at)
		}
		if u := s.uses(name); (u.library != "") != (at != "") {
			t.Errorf("%s: it uses %+v of what is shared", name, u)
		}
	}
}

// A tile whose code this Go doesn't build, while nothing of it has changed since
// another Go did, goes on with the program that it has, and its log says so.
// Whoever changes its code hears what the compiler says, and which Go says it.
func TestAnotherGoDoesNotBuildATile(t *testing.T) {
	s := newGoSpace(t)
	files := map[string]string{"go.mod": "module x\n\ngo 1.24\n", "backend/main.go": "package main\n\nfunc main() { println(\"as it was\") }\n"}
	s.tile("apps/ok", files)
	files["backend/new.go"] = "//go:build go1.21\n\npackage main\n\nvar _ = gone\n"
	s.tile("apps/x", files)
	s.start(s.bx)
	s.makeLibrary("runtime")
	good, _ := s.build("apps/ok")
	x, _ := s.r.Reg.Component("apps/x")
	log := filepath.Join(s.root, ".xbin", "log", util.CompKey("apps/x")+".log")
	putIn(t, s.root, ".xbin/log/README", "")

	made, version := s.anotherGoMade(good, "apps/x")
	was, err := os.ReadFile(made)
	if err != nil {
		t.Fatal(err)
	}
	for _, start := range []string{"the first start", "the next", "one after its title was changed"} {
		if strings.Contains(start, "title") {
			clockOn(t)
			putIn(t, s.root, "apps/x/xbin.json", `{"runtime":"go","title":"X"}`)
		}
		bin, err := s.r.build(x)
		if err != nil || bin != made {
			t.Fatalf("%s: %q %v", start, bin, err)
		}
		mustRun(t, bin, "as it was")
		if is, err := os.ReadFile(made); err != nil || !bytes.Equal(is, was) {
			t.Errorf("%s: its program isn't the one it had (%v)", start, err)
		}
	}
	if b, err := os.ReadFile(log); err != nil || strings.Count(string(b), "goes on as "+version+" built it") != 3 || !strings.Contains(string(b), "undefined: gone") {
		t.Errorf("its log: %q %v", b, err)
	}

	// …nor where it is the workspace's own go.work that this Go doesn't load
	if goAtLeast(tcVal.version, 27) {
		putIn(t, s.root, "go.work", "go 1.24\n\ngodebug tls10server=1\n\nuse ./apps/x\n")
		if bin, err := s.r.build(x); err != nil || bin != made {
			t.Errorf("with a setting in go.work that is gone: %q %v", bin, err)
		}
		if b, err := os.ReadFile(log); err != nil || !strings.Contains(string(b), "tls10server") {
			t.Errorf("its log: %q %v", b, err)
		}
		if err := os.Remove(filepath.Join(s.root, "go.work")); err != nil {
			t.Fatal(err)
		}
	}

	fails := func(when string, told bool) {
		t.Helper()
		_, err := s.r.build(x)
		var be *BuildError
		if !errors.As(err, &be) || !strings.Contains(be.Output, "undefined: gone") || strings.Contains(be.Output, "made with "+version) != told {
			t.Errorf("%s: %v", when, err)
		}
	}
	putIn(t, s.root, "apps/x/server/main.go", "package main\n\nfunc main() { gone() }\n")
	s.anotherGoMade(good, "apps/x")
	x.Manifest.Entry = "./server" // what it was made of is another package
	fails("with another entry", true)
	x.Manifest.Entry = ""
	putIn(t, s.root, "apps/x/backend/main.go", "package main\n\nfunc main() { println(\"changed\") }\n")
	fails("after a change of its code", true)
	s.anotherGoMade(good, "apps/x")
	putIn(t, s.root, "apps/x/backend/more.go", "package main\n")
	fails("after another file came", true)
	made, _ = s.anotherGoMade(good, "apps/x")
	b, err := os.ReadFile(good)
	if err == nil {
		clockOn(t)
		err = os.WriteFile(made, b, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	fails("with a program of this Go", false)
}
