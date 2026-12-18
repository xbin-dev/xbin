package tileicon

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
)

// shared is one renderer for the package's tests: compiling the module is
// the slow part, and sharing it is what xbind does too.
var shared = NewRenderer()

// TestModuleIsPinned: the embedded module is the one xbin-icon.wasm.sha256
// names — the hash hack/build-xbin-icon.sh --verify rebuilds to.
func TestModuleIsPinned(t *testing.T) {
	zr, err := gzip.NewReader(bytes.NewReader(moduleGz))
	if err != nil {
		t.Fatal(err)
	}
	bin, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(bin)
	want, _, _ := strings.Cut(moduleSum, " ")
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("embedded module %s, xbin-icon.wasm.sha256 pins %s: rebuild with hack/build-xbin-icon.sh", got, want)
	}
}

// TestModuleImports: the module imports nothing — no WASI, no host
// function, no memory — so an SVG has nothing outside the module to reach.
// It exports its memory and the four functions xbind calls, nothing else
// callable.
func TestModuleImports(t *testing.T) {
	if err := shared.init(); err != nil {
		t.Fatal(err)
	}
	cm := shared.compiled
	if imp := cm.ImportedFunctions(); len(imp) != 0 {
		var names []string
		for _, f := range imp {
			m, n, _ := f.Import()
			names = append(names, m+"."+n)
		}
		t.Fatalf("the module imports %v", names)
	}
	if imp := cm.ImportedMemories(); len(imp) != 0 {
		t.Fatalf("the module imports a memory")
	}
	if got := slices.Sorted(maps.Keys(cm.ExportedFunctions())); !slices.Equal(got, []string{"xbin_icon_alloc", "xbin_icon_oom", "xbin_icon_panic", "xbin_icon_render"}) {
		t.Fatalf("the module exports functions %v", got)
	}
	if got := slices.Sorted(maps.Keys(cm.ExportedMemories())); !slices.Equal(got, []string{"memory"}) {
		t.Fatalf("the module exports memories %v", got)
	}
	// and it can't be linked to anything: instantiating it in a runtime
	// that has no host modules at all works.
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	bin := mustGunzip(t, moduleGz)
	m, err := rt.Instantiate(ctx, bin)
	if err != nil {
		t.Fatalf("instantiating in a bare runtime: %v", err)
	}
	_ = m.Close(ctx)
}

func mustGunzip(t testing.TB, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRenderDraws(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="5" height="10" fill="#f00"/><rect x="5" width="5" height="10" fill="#00f" opacity="0.5"/></svg>`)
	img, err := shared.Render(context.Background(), svg, 64)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(10, 30); c.R != 255 || c.G != 0 || c.B != 0 || c.A != 255 {
		t.Fatalf("left half: %v", c)
	}
	if c := img.RGBAAt(50, 30); c.B < 120 || c.B > 135 || c.A < 120 || c.A > 135 || c.R != 0 {
		t.Fatalf("right half (premultiplied half blue): %v", c)
	}
	if n := shared.live.Load(); n != 0 {
		t.Fatalf("%d module instances still open", n)
	}
}

func TestRenderRefusesSizes(t *testing.T) {
	for _, n := range []int{0, -1, 1025} {
		if _, err := shared.Render(context.Background(), []byte("<svg/>"), n); err == nil {
			t.Fatalf("size %d drew", n)
		}
	}
	var re *RenderError
	if _, err := shared.Render(context.Background(), []byte("not svg"), 16); !errors.As(err, &re) {
		t.Fatalf("not svg: %v", err)
	}
}
