package tileicon

// render.go — the SVG renderer: resvg compiled to WebAssembly
// (sidecar/xbin-icon, built by hack/build-xbin-icon.sh, committed as
// xbin-icon.wasm.gz) run inside xbind by wazero, a WebAssembly runtime in
// pure Go.
//
// The sandbox is the module's own: it imports nothing (TestModuleImports
// proves it), so it has no filesystem, network, clock, randomness or
// environment to reach — whatever an SVG makes the parser do, it can only
// touch the module's linear memory. That memory is capped (MemoryLimit);
// the run is bound in time (Timeout: wazero checks the context at every
// function entry and loop and closes the module when it ends); and every
// render gets a fresh instance that is closed when it returns, so nothing
// one tile's SVG leaves in the module's memory is there for the next.
// Instantiating the compiled module is a copy of its ~1 MiB of initial
// memory — small beside a render — which is why there is no pool.

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

//go:embed xbin-icon.wasm.gz
var moduleGz []byte

//go:embed xbin-icon.wasm.sha256
var moduleSum string

const (
	// MemoryLimit is the most linear memory one render may use: 64 MiB.
	// A 512-pixel picture is 1 MiB; resvg's filters keep a few layers of
	// the filter region beside it. Past it the module's allocator fails,
	// the module traps, and the icon is refused (ErrTooMuchMemory).
	MemoryLimit = 64 << 20
	// Timeout is how long one render may run. Icons draw in milliseconds;
	// what takes longer was made to (a filter chain, a path of a million
	// segments) and is cut off (ErrTooSlow).
	Timeout = 2 * time.Second
	// Concurrency is how many renders run at once; the rest wait. With
	// MemoryLimit it bounds what drawing icons can hold at any moment.
	Concurrency = 2
	// maxRenderSide is the largest square the module draws (its MAX_SIZE).
	maxRenderSide = 1024
)

var (
	// errUnavailable wraps a renderer that can't run at all (its module
	// doesn't load): xbind's fault, never remembered against an icon.
	errUnavailable = errors.New("the icon renderer is unavailable")
	// ErrTooSlow: the render ran past its bound and was cut off.
	ErrTooSlow = errors.New("its SVG took too long to draw")
	// ErrTooMuchMemory: the render needed more memory than MemoryLimit.
	ErrTooMuchMemory = errors.New("its SVG needs more memory to draw than an icon may use")
)

// Renderer draws SVGs with the embedded module. The zero value is not
// usable: NewRenderer.
type Renderer struct {
	timeout time.Duration
	sem     chan struct{}

	once     sync.Once
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	initErr  error

	// bound makes a render's context (tests inject one: a CPU bound that
	// ends when the test says, so "cut off" is proven without a clock).
	bound func(context.Context) (context.Context, context.CancelFunc)
	// started is called once a render's module runs (tests).
	started func()
	// compileCtx is the context the module is compiled under (tests: one
	// carrying a function listener). nil: context.Background().
	compileCtx context.Context
	live       atomic.Int64 // module instances not yet closed
	peak       atomic.Int64 // the most instances open at once
	renders    atomic.Int64 // renders that reached the module
}

// NewRenderer is a renderer with the package's bounds. Nothing is compiled
// until the first render, or Warm.
func NewRenderer() *Renderer {
	return &Renderer{timeout: Timeout, sem: make(chan struct{}, Concurrency)}
}

// Warm compiles the module now, so that the first render doesn't wait for
// it; a render meanwhile waits for this one. A module that doesn't compile
// is the first render's to say.
func (r *Renderer) Warm() { _ = r.init() }

// init decompresses and compiles the module, once.
func (r *Renderer) init() error {
	r.once.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(moduleGz))
		if err != nil {
			r.initErr = fmt.Errorf("%w: its module is unreadable: %v", errUnavailable, err)
			return
		}
		bin, err := io.ReadAll(io.LimitReader(zr, 16<<20))
		if err != nil {
			r.initErr = fmt.Errorf("%w: its module is unreadable: %v", errUnavailable, err)
			return
		}
		ctx := context.Background()
		if r.compileCtx != nil {
			ctx = r.compileCtx
		}
		cfg := wazero.NewRuntimeConfig().
			WithMemoryLimitPages(MemoryLimit / 65536).
			WithCloseOnContextDone(true).
			WithDebugInfoEnabled(false)
		r.rt = wazero.NewRuntimeWithConfig(ctx, cfg)
		r.compiled, err = r.rt.CompileModule(ctx, bin)
		if err != nil {
			r.initErr = fmt.Errorf("%w: its module does not compile: %v", errUnavailable, err)
		}
	})
	return r.initErr
}

// Render draws svg fitted into a side×side square (the SVG's aspect kept,
// centred) and answers its pixels, premultiplied. Errors: ErrTooSlow,
// ErrTooMuchMemory, ctx's own error when the caller gave up, or the
// renderer's words for an SVG it cannot read (a *RenderError).
func (r *Renderer) Render(ctx context.Context, svg []byte, side int) (*image.RGBA, error) {
	if side < 1 || side > maxRenderSide {
		return nil, fmt.Errorf("tileicon: size %d is outside 1-%d", side, maxRenderSide)
	}
	if err := r.init(); err != nil {
		return nil, err
	}
	select {
	case r.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-r.sem }()

	var rctx context.Context
	var cancel context.CancelFunc
	if r.bound != nil {
		rctx, cancel = r.bound(ctx)
	} else {
		rctx, cancel = context.WithTimeoutCause(ctx, r.timeout, ErrTooSlow)
	}
	defer cancel()
	px, err := r.run(rctx, svg, side)
	if err != nil {
		if ctx.Err() != nil { // the caller gave up: say nothing about the SVG
			return nil, ctx.Err()
		}
		if errors.Is(context.Cause(rctx), ErrTooSlow) {
			return nil, ErrTooSlow
		}
		return nil, err
	}
	return px, nil
}

// RenderError is what the module said about an SVG it could not draw.
type RenderError struct{ Msg string }

func (e *RenderError) Error() string { return "its SVG can't be drawn: " + e.Msg }

func (r *Renderer) run(ctx context.Context, svg []byte, side int) (*image.RGBA, error) {
	mod, err := r.rt.InstantiateModule(ctx, r.compiled,
		wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, err
	}
	n := r.live.Add(1)
	for p := r.peak.Load(); n > p && !r.peak.CompareAndSwap(p, n); p = r.peak.Load() {
	}
	defer func() {
		_ = mod.Close(context.Background())
		r.live.Add(-1)
	}()
	r.renders.Add(1)
	if r.started != nil {
		r.started()
	}
	alloc, render, mem := mod.ExportedFunction("xbin_icon_alloc"), mod.ExportedFunction("xbin_icon_render"), mod.Memory()
	if alloc == nil || render == nil || mem == nil {
		return nil, errors.New("tileicon: the renderer module lacks its exports")
	}
	res, err := alloc.Call(ctx, uint64(len(svg)))
	if err != nil {
		return nil, trapped(ctx, mod, err)
	}
	ptr := uint32(res[0])
	if !mem.Write(ptr, svg) {
		return nil, errors.New("tileicon: the renderer's buffer is out of its memory")
	}
	res, err = render.Call(ctx, uint64(ptr), uint64(len(svg)), uint64(side))
	if err != nil {
		return nil, trapped(ctx, mod, err)
	}
	outPtr, outLen := uint32(res[0]>>32), uint32(res[0])
	out, ok := mem.Read(outPtr, outLen)
	if !ok || outLen == 0 {
		return nil, errors.New("tileicon: the renderer's answer is out of its memory")
	}
	if out[0] != 0 {
		msg := strings.ToValidUTF8(string(out[1:min(len(out), 1+512)]), "?") // (cut at a byte count: maybe inside a character)
		return nil, &RenderError{Msg: msg}
	}
	want := side * side * 4
	if len(out)-1 != want {
		return nil, fmt.Errorf("tileicon: the renderer answered %d bytes of pixels, want %d", len(out)-1, want)
	}
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	copy(img.Pix, out[1:])
	premultipliedClamp(img.Pix)
	return img, nil
}

// trapped turns a call that trapped into the reason people read: the
// memory cap (an allocation failed: xbin_icon_oom), else the panic's own
// words (xbin_icon_panic). A call cut off by its context is answered by
// Render, from the context.
func trapped(ctx context.Context, mod api.Module, err error) error {
	if ctx.Err() != nil || mod.IsClosed() {
		return err
	}
	if f := mod.ExportedFunction("xbin_icon_oom"); f != nil {
		if res, e := f.Call(ctx); e == nil && res[0] == 1 {
			return ErrTooMuchMemory
		}
	}
	why := "it stopped inside (a WebAssembly trap)"
	if f := mod.ExportedFunction("xbin_icon_panic"); f != nil {
		if res, e := f.Call(ctx); e == nil && uint32(res[0]) > 0 {
			if b, ok := mod.Memory().Read(uint32(res[0]>>32), min(uint32(res[0]), 300)); ok {
				why = "it panicked: " + strings.ToValidUTF8(string(b), "?")
			}
		}
	}
	return &RenderError{Msg: "the renderer failed (" + why + ")"}
}

// premultipliedClamp keeps every colour channel at or below its alpha, as
// premultiplied pixels must be, whatever the module wrote.
func premultipliedClamp(pix []byte) {
	for i := 0; i+3 < len(pix); i += 4 {
		a := pix[i+3]
		pix[i] = min(pix[i], a)
		pix[i+1] = min(pix[i+1], a)
		pix[i+2] = min(pix[i+2], a)
	}
}
