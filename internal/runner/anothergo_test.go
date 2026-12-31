package runner

import (
	"bytes"
	"log/slog"
	"runtime"
	"strings"
	"testing"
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
