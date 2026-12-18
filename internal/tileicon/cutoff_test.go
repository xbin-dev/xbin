package tileicon

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// slowSVG draws for minutes: turbulence of a million octaves over the
// whole picture.
var slowSVG = svgDoc(`<filter id="f" x="0" y="0" width="16" height="16" filterUnits="userSpaceOnUse"><feTurbulence baseFrequency="0.9" numOctaves="1000000"/></filter><rect width="16" height="16" filter="url(#f)"/>`)

// TestRenderCutOff: a render that crosses its CPU bound is cut off — the
// module instance is gone, the tile says "no icon: its SVG took too long
// to draw" (and keeps saying it without drawing again), and the next
// render works. No clock: the bound is injected and ends when the test
// ends it, once a function listener has seen the module thousands of
// calls deep into the drawing. Were the cut-off broken, the render would
// run on for minutes and the test would fail by its own timeout.
func TestRenderCutOff(t *testing.T) {
	var calls atomic.Int64
	deep := make(chan struct{})
	var once sync.Once
	listen := experimental.FunctionListenerFactoryFunc(func(api.FunctionDefinition) experimental.FunctionListener {
		return experimental.FunctionListenerFunc(func(context.Context, api.Module, api.FunctionDefinition, []uint64, experimental.StackIterator) {
			if calls.Add(1) == 20000 {
				once.Do(func() { close(deep) })
			}
		})
	})
	r := NewRenderer()
	r.compileCtx = experimental.WithFunctionListenerFactory(context.Background(), listen)
	cuts := make(chan context.CancelCauseFunc, 1)
	r.bound = func(parent context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancelCause(parent)
		cuts <- cancel
		return ctx, func() { cancel(context.Canceled) }
	}
	s := NewService(r)
	src := mem(map[string][]byte{SVGName: slowSVG})
	key := Key{Tile: "apps/slow"}

	done := make(chan State, 1)
	go func() {
		_, st := s.Get(key, src, 64, Day)
		done <- st
	}()
	cut := <-cuts
	<-deep // the module is drawing
	if n := r.live.Load(); n != 1 {
		t.Fatalf("%d instances while drawing", n)
	}
	cut(ErrTooSlow) // the bound is crossed
	st := <-done
	wantProblem(t, st, "its SVG took too long to draw")
	if n := r.live.Load(); n != 0 {
		t.Fatalf("%d instances after the cut-off", n)
	}

	// the tile keeps saying why, and nothing is drawn again for it
	renders := r.renders.Load()
	if st := s.Lookup(key, src); st.Has() || !strings.Contains(st.Problem, "took too long") {
		t.Fatalf("lookup after: %+v", st)
	}
	if _, st := s.Get(key, src, 16, Night); !strings.Contains(st.Problem, "took too long") {
		t.Fatalf("get after: %+v", st)
	}
	if r.renders.Load() != renders {
		t.Fatal("the refused SVG was drawn again")
	}

	// the next render, on the same renderer, works
	r.bound = func(parent context.Context) (context.Context, context.CancelFunc) {
		return context.WithCancel(parent)
	}
	icon, st := s.Make(Key{Tile: "apps/ok"}, mem(map[string][]byte{SVGName: svgDoc(`<rect width="16" height="16" fill="#00f"/>`)}), Day)
	if icon == nil {
		t.Fatalf("the next render: %s", st.Problem)
	}
	if r.live.Load() != 0 {
		t.Fatal("an instance is still open")
	}
}

// TestRenderCallerGoesAway: a caller who stops waiting gets its context's
// error, and nothing is remembered against the SVG.
func TestRenderCallerGoesAway(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := shared.Render(ctx, slowSVG, 64); err != context.Canceled {
		t.Fatalf("err %v", err)
	}
}
