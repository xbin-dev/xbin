package sealed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin"
	"github.com/xbin-dev/xbin/internal/builtins"
)

const gw = "apps/llm-gw"

// stockInstall is an install with a (stand-in) build of llm-gw and of its
// SDK's digest, and a workspace llm-gw was imported into, as an admin does.
type stockInstall struct {
	bin, ws, sdk string
	c            *Component // llm-gw as the release builds it
	t            *TileBuilds
}

func newStock(t *testing.T) *stockInstall {
	t.Helper()
	was := racyFor
	racyFor = 0
	t.Cleanup(func() { racyFor = was })
	in := &stockInstall{bin: t.TempDir(), ws: t.TempDir(), sdk: t.TempDir()}
	src, err := tileSources()
	if err != nil {
		t.Fatal(err)
	}
	if in.c, err = src[gw].buildOf(); err != nil || in.c == nil {
		t.Fatalf("llm-gw as a build: %v %v", in.c, err)
	}
	write(t, filepath.Join(in.bin, BuildName(in.c)), "the release's binary", 0o755)
	write(t, filepath.Join(in.sdk, "go.mod"), "module github.com/xbin-dev/xbin/sdk\n", 0o644)
	in.list(t, func(*BuildEntry) {})
	set, err := builtins.Load(xbin.BuiltinTilesFS())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := set.Import(in.ws, "llm-gw", ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond) // past the grain of the files' times
	return in
}

func write(t *testing.T, p, s string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
}

// list writes the install's manifest, its entry of llm-gw as edit leaves it.
func (in *stockInstall) list(t *testing.T, edit func(*BuildEntry)) {
	t.Helper()
	sum, size, err := FileSum(filepath.Join(in.bin, BuildName(in.c)))
	if err != nil {
		t.Fatal(err)
	}
	sdk, err := TreeDigest(in.sdk)
	if err != nil {
		t.Fatal(err)
	}
	e := BuildEntry{Component: in.c.Path, Source: in.c.Digest, SDK: sdk, Go: "go1.99", OS: runtime.GOOS, Arch: runtime.GOARCH, SHA256: sum, Size: size}
	edit(&e)
	b, _ := json.Marshal(BuildManifest{Schema: 1, Builds: map[string]BuildEntry{BuildName(in.c): e}})
	write(t, filepath.Join(in.bin, ManifestName), string(b), 0o644)
	in.t = NewTileBuilds(in.bin)
}

func (in *stockInstall) of() (bin, why string) { return in.t.Of(gw, "./backend", in.ws, gw, in.sdk) }

func (in *stockInstall) file(rel string) string { return filepath.Join(in.ws, gw, rel) }

// TestUnchangedTileRunsTheReleasesBuild: llm-gw as it was imported is the
// release's binary, by its path in the install — and stays it whatever a
// build doesn't read: its page, its manifest's other keys, files beside its
// backend.
func TestUnchangedTileRunsTheReleasesBuild(t *testing.T) {
	in := newStock(t)
	want := filepath.Join(in.bin, BuildName(in.c))
	if bin, why := in.of(); bin != want || why != "" {
		t.Fatalf("Of = %q, %q; want %q", bin, why, want)
	}
	write(t, in.file("index.html"), "<p>mine", 0o644)
	write(t, in.file("xbin.json"), `{"runtime": "go", "title": "Mine"}`, 0o644)
	write(t, in.file("notes.md"), "mine", 0o644)
	if err := os.MkdirAll(in.file("tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if bin, why := in.of(); bin != want || why != "" {
		t.Errorf("after its page and manifest were edited: %q, %q", bin, why)
	}
}

// TestChangedTileIsCompiled: whatever would make a compile of the tile read
// something the release's build didn't answers no build, and nothing a tile
// can leave there is followed, waited for or read through.
func TestChangedTileIsCompiled(t *testing.T) {
	main := "backend/main.go"
	edit := func(rel string, f func(string) string) func(*testing.T, *stockInstall) {
		return func(t *testing.T, in *stockInstall) {
			b, err := os.ReadFile(in.file(rel))
			if err != nil {
				t.Fatal(err)
			}
			write(t, in.file(rel), f(string(b)), 0o644)
		}
	}
	add := func(rel, s string) func(*testing.T, *stockInstall) {
		return func(t *testing.T, in *stockInstall) {
			if err := os.MkdirAll(filepath.Dir(in.file(rel)), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, in.file(rel), s, 0o644)
		}
	}
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(*testing.T, *stockInstall){
		"one byte of its code":            edit(main, func(s string) string { return strings.Replace(s, "package main", "package  main", 1) }),
		"a file cut short":                edit(main, func(s string) string { return s[:len(s)-1] }),
		"a file with more at its end":     edit(main, func(s string) string { return s + "\nfunc init() {}\n" }),
		"a go.mod that replaces a module": edit("go.mod", func(s string) string { return s + "\nreplace github.com/xbin-dev/xbin/sdk => ../evil\n" }),
		"a go.sum it never had":           add("go.sum", "x v1 h1:x=\n"),
		"another Go file":                 add("backend/zz.go", "package main\nfunc init() { println(1) }\n"),
		"assembly go links in":            add("backend/zz_amd64.s", "TEXT ·x(SB),0,$0\n"),
		"an object go links in":           add("backend/zz_linux.syso", "\x7fELF"),
		"a file with an odd name":         add("backend/.hidden", "x"),
		"another package under it":        add("backend/more/x.go", "package more\n"),
		"a module under it":               add("backend/sub/go.mod", "module sub\n"),
		"a file gone":                     func(t *testing.T, in *stockInstall) { must(t, os.Remove(in.file(main))) },
		"its backend gone":                func(t *testing.T, in *stockInstall) { must(t, os.RemoveAll(in.file("backend"))) },
		// the same bytes, but by a link: where it points can change between the look and the use, and it may name what xbind alone reads
		"a file that is a link to its own copy": func(t *testing.T, in *stockInstall) {
			must(t, os.Rename(in.file(main), in.file("main.copy")))
			must(t, os.Symlink("../main.copy", in.file(main)))
		},
		"a backend that is a link": func(t *testing.T, in *stockInstall) {
			must(t, os.Rename(in.file("backend"), in.file("real")))
			must(t, os.Symlink("real", in.file("backend")))
		},
		"a tile that is a link": func(t *testing.T, in *stockInstall) {
			must(t, os.Rename(in.file(""), filepath.Join(in.ws, "apps/real")))
			must(t, os.Symlink("real", filepath.Join(in.ws, gw)))
		},
		"a FIFO nobody writes to": func(t *testing.T, in *stockInstall) {
			must(t, os.Remove(in.file(main)))
			must(t, syscall.Mkfifo(in.file(main), 0o644))
		},
		"a directory in a file's place": func(t *testing.T, in *stockInstall) {
			must(t, os.Remove(in.file(main)))
			must(t, os.Mkdir(in.file(main), 0o755))
		},
		"a go.sum that is a link to nothing": func(t *testing.T, in *stockInstall) {
			must(t, os.Symlink("nowhere", in.file("go.sum")))
		},
		"an SDK of its own": func(t *testing.T, in *stockInstall) {
			write(t, filepath.Join(in.sdk, "more.go"), "package xbin\n", 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := newStock(t)
			if _, why := in.of(); why != "" { // (what was read before must not answer for what is there now)
				t.Fatalf("before the change: %s", why)
			}
			change(t, in)
			done := make(chan string, 1)
			go func() { bin, why := in.of(); done <- bin + "|" + why }()
			select {
			case got := <-done:
				if !strings.HasPrefix(got, "|") || got == "|" {
					t.Errorf("Of = %s; want no build, and why", got)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("it waits on what the tile left there")
			}
		})
	}
}

// TestNoOtherTileGetsTheBuild: the same files at another path (its go.mod
// names another module), or built from another entry, are a compile's.
func TestNoOtherTileGetsTheBuild(t *testing.T) {
	in := newStock(t)
	if bin, why := in.t.Of("apps/other", "./backend", in.ws, gw, in.sdk); bin != "" || why == "" {
		t.Errorf("another tile: %q, %q", bin, why)
	}
	for _, entry := range []string{"backend", "./", ".", "./backend/", "./backend/../backend", "./other", "../llm-gw/backend", ""} {
		if bin, why := in.t.Of(gw, entry, in.ws, gw, in.sdk); bin != "" || why == "" {
			t.Errorf("entry %q: %q, %q", entry, bin, why)
		}
	}
	for _, sdk := range []string{"", filepath.Join(in.sdk, "none")} {
		if bin, why := in.t.Of(gw, "./backend", in.ws, gw, sdk); bin != "" || why == "" {
			t.Errorf("sdk %q: %q, %q", sdk, bin, why)
		}
	}
}

// TestOnlyTheInstallsListedBuildRuns: the file must be the one the install
// lists for this very source, target and hash; an install without one
// compiles.
func TestOnlyTheInstallsListedBuildRuns(t *testing.T) {
	refused := func(t *testing.T, in *stockInstall) {
		t.Helper()
		if bin, why := in.of(); bin != "" || why == "" {
			t.Errorf("Of = %q, %q; want no build", bin, why)
		}
	}
	for name, edit := range map[string]func(*BuildEntry){
		"another source":  func(e *BuildEntry) { e.Source = strings.Repeat("0", 64) },
		"another builtin": func(e *BuildEntry) { e.Component = "builtin:webhooks" },
		"another hash":    func(e *BuildEntry) { e.SHA256 = strings.Repeat("0", 64) },
		"another size":    func(e *BuildEntry) { e.Size++ },
		"another SDK":     func(e *BuildEntry) { e.SDK = strings.Repeat("0", 64) },
		"another machine": func(e *BuildEntry) { e.Arch = "mips" },
		"another system":  func(e *BuildEntry) { e.OS = "plan9" },
	} {
		t.Run(name, func(t *testing.T) { in := newStock(t); in.list(t, edit); refused(t, in) })
	}
	t.Run("the file replaced after it ran", func(t *testing.T) {
		in := newStock(t)
		if _, why := in.of(); why != "" {
			t.Fatal(why)
		}
		p := filepath.Join(in.bin, BuildName(in.c))
		fi, _ := os.Stat(p)
		write(t, p, strings.ToUpper("the release's binary"), 0o755) // the same size
		if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
			t.Fatal(err)
		}
		refused(t, in)
	})
	t.Run("no file", func(t *testing.T) {
		in := newStock(t)
		if err := os.Remove(filepath.Join(in.bin, BuildName(in.c))); err != nil {
			t.Fatal(err)
		}
		refused(t, in)
	})
	t.Run("not executable", func(t *testing.T) {
		in := newStock(t)
		if err := os.Chmod(filepath.Join(in.bin, BuildName(in.c)), 0o644); err != nil {
			t.Fatal(err)
		}
		refused(t, in)
	})
	t.Run("no install", func(t *testing.T) {
		in := newStock(t)
		in.t = NewTileBuilds(filepath.Join(t.TempDir(), "none"))
		refused(t, in)
	})
}

// TestABigTileIsNotRead: what a tile holds costs xbind no more than the
// release's own files do — a directory of many entries or a file of many
// bytes is refused at its first one too many.
func TestABigTileIsNotRead(t *testing.T) {
	in := newStock(t)
	big, err := os.OpenFile(in.file("backend/main.go"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(1 << 40); err != nil { // a hole of a TiB
		t.Skipf("no sparse files here: %v", err)
	}
	big.Close()
	start := time.Now()
	if _, why := in.of(); why == "" || time.Since(start) > 5*time.Second {
		t.Errorf("a TiB of main.go: %q after %s", why, time.Since(start))
	}
}

// TestReleaseBuildsItsTiles: the release's set covers every builtin with a
// Go backend, each from files that are, byte for byte, those of a copy an
// admin makes of it.
func TestReleaseBuildsItsTiles(t *testing.T) {
	s, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTiles(); err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	tiles, err := builtins.Load(xbin.BuiltinTilesFS())
	if err != nil {
		t.Fatal(err)
	}
	templates, err := builtins.LoadTemplates(xbin.BuiltinTemplatesFS())
	if err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	for _, c := range s.tiles {
		have[c.Path] = true
		if c.Files["go.mod"] == nil || c.entry == "" {
			t.Errorf("%s: no go.mod, or no entry", c.Path)
		}
		name := strings.TrimPrefix(c.Path, "builtin:")
		var at string
		if _, ok := tiles.Get(name); ok {
			at, _, err = tiles.Import(ws, name, "")
		} else {
			at, _, err = templates.Instantiate(ws, name, "", builtins.InstanceOpts{Partition: true})
		}
		if err != nil {
			t.Fatalf("%s: %v", c.Path, err)
		}
		if err := sameFiles(ws, at, strings.TrimPrefix(c.entry, "./"), c.Files); err != nil {
			t.Errorf("%s, just installed at %s: %v", c.Path, at, err)
		}
	}
	for _, want := range []string{"builtin:llm-gw", "builtin:webhooks", "builtin:agent", "builtin:coding-sandbox"} {
		if !have[want] {
			t.Errorf("no build of %s among %v", want, have)
		}
	}
	if len(s.Components()) != 0 {
		t.Error("a tile's build is no component of the set")
	}
	if n := s.BuildNames(); len(n) != len(s.tiles) {
		t.Errorf("BuildNames: %v", n)
	}
}
