package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// TestStockBuild: a tile whose files are the release's runs the release's
// build only where compiling it would compile what the release did — every
// other part of the workspace, the operator's Go settings and the SDK
// included. The answer about the tile's own files is StockBuild's (sealed's
// tests); here it always says yes.
func TestStockBuild(t *testing.T) {
	const theSDK = "module github.com/xbin-dev/xbin/sdk\n\ngo 1.24\n"
	files := map[string]string{
		"xbin.json":               `{"schema":1}`,
		"apps/gw/xbin.json":       `{"runtime":"go"}`,
		"apps/gw/go.mod":          "module apps/gw\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"apps/gw/backend/main.go": "package main\n\nimport _ \"github.com/xbin-dev/xbin/sdk\"\n\nfunc main() {}\n",
		// a tile beside it, with a module of its own: no part of gw's build
		"apps/lib/xbin.json": `{}`,
		"apps/lib/go.mod":    "module lib\n\ngo 1.24\n",
		"apps/lib/lib.go":    "package lib\n",
	}
	const bin = "/install/bin/sealed/tile-gw"
	type asked struct{ tile, entry, root, rel, sdk string }
	run := func(t *testing.T, more map[string]string, before func(r *Runner, c *registry.Component)) (string, bool, []asked) {
		t.Helper()
		for _, k := range []string{"GOFLAGS", "GOAMD64", "GOARM64", "GOEXPERIMENT", "GOTOOLCHAIN"} {
			if _, ok := more[k]; !ok {
				t.Setenv(k, "")
			}
		}
		root, sdk := t.TempDir(), t.TempDir()
		put := func(p, s string) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		put(filepath.Join(sdk, "go.mod"), theSDK)
		t.Setenv("XBIN_SDK_PATH", sdk)
		for rel, s := range files {
			put(filepath.Join(root, rel), s)
		}
		for k, s := range more {
			if filepath.Ext(k) == "" && filepath.Dir(k) == "." && k != "go.work" {
				t.Setenv(k, s)
			} else {
				put(filepath.Join(root, k), s)
			}
		}
		reg, err := registry.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		c, ok := reg.Component("apps/gw")
		if !ok {
			t.Fatal("no apps/gw")
		}
		var got []asked
		r := &Runner{Root: root, Reg: reg}
		r.StockBuild = func(tile, entry, root, rel, sdk string) (string, string) {
			got = append(got, asked{tile, entry, root, rel, sdk})
			return bin, ""
		}
		v := *c
		if before != nil {
			before(r, &v)
		}
		b, ok := r.stockBuild(&v)
		return b, ok, got
	}

	t.Run("the release's tile", func(t *testing.T) {
		got, ok, how := run(t, nil, nil)
		if !ok || got != bin {
			t.Fatalf("stockBuild = %q, %v", got, ok)
		}
		if len(how) != 1 || how[0].tile != "apps/gw" || how[0].entry != "./backend" || how[0].rel != "apps/gw" || how[0].sdk != os.Getenv("XBIN_SDK_PATH") {
			t.Errorf("asked %+v", how)
		}
	})
	t.Run("a toolchain setting that names none", func(t *testing.T) {
		if _, ok, _ := run(t, map[string]string{"GOTOOLCHAIN": "local"}, nil); !ok {
			t.Error("GOTOOLCHAIN=local: compiled")
		}
	})
	for name, c := range map[string]struct {
		more   map[string]string
		before func(*Runner, *registry.Component)
	}{
		"go flags of the operator's":   {more: map[string]string{"GOFLAGS": "-tags=mine"}},
		"another instruction set":      {more: map[string]string{"GOAMD64": "v3"}},
		"an experiment":                {more: map[string]string{"GOEXPERIMENT": "arenas"}},
		"a toolchain the host names":   {more: map[string]string{"GOTOOLCHAIN": "go1.25.1"}},
		"a go.work line of an admin's": {more: map[string]string{"go.work": "go 1.24\n\nuse ./apps/gw\n\nreplace golang.org/x/net => example.com/net v1.0.0\n"}},
		"a module of the workspace takes part": {more: map[string]string{
			"apps/gw/go.mod": files["apps/gw/go.mod"] + "require lib v0.0.0\n"}},
		"a module of its own under its entry": {more: map[string]string{"apps/gw/backend/go.mod": "module other\n"}},
		"the workspace's own SDK":             {before: func(r *Runner, c *registry.Component) { os.Setenv("XBIN_SDK_PATH", filepath.Join(r.Root, "lib")) }},
		"a checkpoint's code":                 {before: func(r *Runner, c *registry.Component) { c.CodeRoot = "/elsewhere" }},
		"a sealed component":                  {before: func(r *Runner, c *registry.Component) { c.Sealed = true }},
		"an install without builds":           {before: func(r *Runner, c *registry.Component) { r.StockBuild = nil }},
		"a tile that isn't the release's": {before: func(r *Runner, c *registry.Component) {
			r.StockBuild = func(string, string, string, string, string) (string, string) { return "", "it was changed" }
		}},
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok, _ := run(t, c.more, c.before); ok || got != "" {
				t.Errorf("stockBuild = %q, %v; want a compile", got, ok)
			}
		})
	}
}
