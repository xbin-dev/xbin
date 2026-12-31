package runner

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/deps"
)

func TestGoRelease(t *testing.T) {
	for v, want := range map[string]string{
		"go1.26.3": "go1.26.3", " go1.27.5\n": "go1.27.5", "go1.27.5-X:nodwarf5": "go1.27.5", "go1.25.4 X:nodwarf5,jsonv2": "go1.25.4", "go1.27rc2": "go1.27rc2", "": "",
	} {
		if got := goRelease(v); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}

// A server whose own Go is older than the one xbind was built with is told so,
// once, at the first build.
func TestTheLogSaysWhichGo(t *testing.T) {
	var said bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&said, nil)))
	defer slog.SetDefault(was)
	own := goRelease(runtime.Version())
	for v, warns := range map[string]bool{"go1.2.3": true, own: false, own + "-X:nodwarf5": false, "go1.999.0": false, "devel go1.28-abc": false} {
		said.Reset()
		sayWhichGo(toolchain{version: v, goroot: "/usr/local/go"})
		if got := said.String(); strings.Contains(got, "level=WARN") != warns || !strings.Contains(got, "at=/usr/local/go") {
			t.Errorf("%s, xbind's %s: %s", v, own, got)
		}
	}
}

// An operator who has named the Go of the release before keeps it: its own
// program builds, not the one that is first on PATH. A name or an experiment that
// this Go can do nothing with is left out, for no tile would be built with it.
func TestTheGoThatTheOperatorNames(t *testing.T) {
	is, other := t.TempDir(), t.TempDir()
	for _, root := range []string{is, other} {
		putIn(t, root, "bin/go", fmt.Sprintf(`#!/bin/sh
root=%s version=go1.27.5
case "$GOTOOLCHAIN$GOEXPERIMENT" in
"" | local | auto) ;;
go1.26.3*) root=%s version=go1.26.3 ;;
*) echo "go: $GOTOOLCHAIN$GOEXPERIMENT isn't to be had" >&2; exit 1 ;;
esac
printf '%%s\n\n\n%%s\n' "$root" "$version"
`, is, other))
		if err := os.Chmod(filepath.Join(root, "bin", "go"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(is, "bin")+":/usr/bin:/bin")
	for _, k := range []string{"GOFLAGS", "GOAMD64", "GOARM64"} {
		t.Setenv(k, "")
	}
	for _, c := range []struct{ toolchain, experiment, root, version, left string }{
		{"", "", is, "go1.27.5", ""},
		{"local", "", is, "go1.27.5", "local"},
		{"go1.26.3", "", other, "go1.26.3", "go1.26.3"},
		{"go1.26.3+auto", "", other, "go1.26.3", "go1.26.3+auto"},
		{"go1.25.1", "", is, "go1.27.5", ""}, // (and no network)
		{"", "gone", is, "go1.27.5", ""},
	} {
		t.Setenv("GOTOOLCHAIN", c.toolchain)
		t.Setenv("GOEXPERIMENT", c.experiment)
		tc, err := findToolchain()
		if err != nil || tc.goroot != c.root || tc.gobin != filepath.Join(c.root, "bin", "go") || tc.version != c.version {
			t.Errorf("%+v: %+v %v", c, tc, err)
		}
		if left := os.Getenv("GOTOOLCHAIN") + os.Getenv("GOEXPERIMENT"); left != c.left {
			t.Errorf("%+v: builds are told %q", c, left)
		}
	}
	if err := os.Remove(filepath.Join(other, "bin", "go")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOTOOLCHAIN", "go1.26.3")
	if tc, err := findToolchain(); err == nil {
		t.Errorf("a GOROOT without a go command: %+v", tc)
	}
}

// A server with an older Go of its own builds tiles with that, and one whose
// go.mod asks for more with the base image's, which comes after it on PATH. What
// neither can build stays with the first: it fetches the Go that it takes.
func TestWhatTheServersGoIsTooOldFor(t *testing.T) {
	var path []string
	goAt := func(version, src string) string {
		root := t.TempDir()
		putIn(t, root, "bin/go", fmt.Sprintf("#!/bin/sh\nprintf '%s\\n\\n\\n%s\\n'\n", root, version))
		if err := os.Chmod(filepath.Join(root, "bin", "go"), 0o755); err != nil {
			t.Fatal(err)
		}
		putIn(t, root, "VERSION", version+"\ntime 2026-12-04T21:51:27Z\n")
		putIn(t, root, src+"/fmt/print.go", "")
		path = append(path, filepath.Join(root, "bin"))
		return root
	}
	own, base := goAt("go1.26.3", "src"), goAt("go1.27.5", "src")
	goAt("go1.28.1", "share/src") // its library isn't where a build would see it
	goAt("go1.25.0", "src")
	t.Setenv("PATH", strings.Join(append(path, "/usr/bin", "/bin"), ":"))
	t.Setenv("GOTOOLCHAIN", "")
	anotherGo(t)
	for line, want := range map[string]string{"": own, "1.21": own, "1.26.3": own, "1.26.4": base, "1.27": base, "1.27.5": base, "1.27.6": own, "1.28": own} {
		g := goBuild{work: &deps.Work{GoWork: []byte("go " + line + "\n")}}
		tc, err := g.toolchain()
		if err != nil || tc.goroot != want || tc.gobin != filepath.Join(want, "bin", "go") {
			t.Errorf("go %s: %+v %v, want the one at %s", line, tc, err, want)
		}
	}
	if tc, err := (goBuild{}).toolchain(); err != nil || tc.goroot != own {
		t.Errorf("a tile without a module: %+v %v", tc, err)
	}
	t.Setenv("GOTOOLCHAIN", "go1.26.3") // the operator's word is what counts
	if tc, err := findToolchain(); err != nil || tc.newer != nil {
		t.Errorf("with GOTOOLCHAIN: %+v %v", tc, err)
	}
	t.Setenv("GOTOOLCHAIN", "")
	if look, err := lookGo(goBuild{work: &deps.Work{GoWork: []byte("go 1.27.5\n")}}); err != nil || look[filepath.Join(base, "VERSION")] == (stamp{}) {
		t.Errorf("a new version of the base image's Go isn't looked for: %v %v", look, err)
	}
}
