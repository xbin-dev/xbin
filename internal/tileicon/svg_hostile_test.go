package tileicon

// Hostile icon.svg files (D368). Each case asserts what a tile with that
// file gets — an icon, or "no icon" and why — and that xbind stayed within
// bounds while it was decided (bounded: memory, goroutines, instances).
// The cases a size limit refuses in the pipeline are also handed to the
// renderer directly, past every check, to show the sandbox holds them by
// itself.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/color"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// raw hands svg to the renderer past every check: it must come back,
// drawn or refused, within bounds. Too slow is a fine answer here; a hang
// fails by the test's timeout.
func raw(t *testing.T, svg []byte) error {
	t.Helper()
	var err error
	bounded(t, renderBound+uint64(len(svg))*8, func() {
		_, err = shared.Render(context.Background(), svg, 512)
	})
	return err
}

// counter listens on a port of this stream's range and counts connections:
// a fetch from the renderer would land here.
func counter(t *testing.T) (string, *atomic.Int64) {
	t.Helper()
	var ln net.Listener
	var err error
	for port := 21001; port < 21020 && ln == nil; port++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	}
	if ln == nil {
		t.Fatalf("no port to listen on: %v", err)
	}
	var n atomic.Int64
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			c.Close()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String(), &n
}

func TestHostileSVG(t *testing.T) {
	s := NewService(shared)
	red := svgDoc(`<rect width="16" height="16" fill="#ff0000"/>`)

	t.Run("billion laughs", func(t *testing.T) {
		bomb := []byte(`<?xml version="1.0"?>
<!DOCTYPE svg [
 <!ENTITY a "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa">
 <!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;"><!ENTITY c "&b;&b;&b;&b;&b;&b;&b;&b;&b;&b;">
 <!ENTITY d "&c;&c;&c;&c;&c;&c;&c;&c;&c;&c;"><!ENTITY e "&d;&d;&d;&d;&d;&d;&d;&d;&d;&d;">
 <!ENTITY f "&e;&e;&e;&e;&e;&e;&e;&e;&e;&e;"><!ENTITY g "&f;&f;&f;&f;&f;&f;&f;&f;&f;&f;">
 <!ENTITY h "&g;&g;&g;&g;&g;&g;&g;&g;&g;&g;"><!ENTITY i "&h;&h;&h;&h;&h;&h;&h;&h;&h;&h;">
]>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><text>&i;</text></svg>`)
		bounded(t, 8<<20, func() {
			_, st := make1(t, s, SVGName, bomb)
			wantProblem(t, st, "declares entities")
		})
		if err := raw(t, bomb); err == nil {
			t.Log("the renderer alone: drawn (roxmltree's entity limits)")
		} else {
			t.Logf("the renderer alone: %v", err)
		}
	})

	t.Run("100,000 elements", func(t *testing.T) {
		svg := svgDoc(strings.Repeat(`<g/>`, 100000))
		bounded(t, 8<<20, func() {
			_, st := make1(t, s, SVGName, svg)
			wantProblem(t, st, "at most 64 KiB")
		})
		// and the element count alone, without the size limit
		if fs := Lint(svg, Profile{MaxElements: Safety.MaxElements}); !hasFinding(fs, "elements") {
			t.Fatalf("lint without the size limit: %v", fs)
		}
		_ = raw(t, svg)
	})

	t.Run("nesting 10,000 deep", func(t *testing.T) {
		svg := svgDoc(strings.Repeat(`<g>`, 10000) + strings.Repeat(`</g>`, 10000))
		bounded(t, 8<<20, func() {
			_, st := make1(t, s, SVGName, svg)
			wantProblem(t, st, "at most 64 KiB")
		})
		if fs := Lint(svg, Profile{MaxDepth: Safety.MaxDepth}); !hasFinding(fs, "depth") {
			t.Fatalf("lint without the size limit: %v", fs)
		}
		// 7,000 deep fits in 64 KiB: the depth refuses it
		svg = svgDoc(strings.Repeat(`<g>`, 7000) + strings.Repeat(`</g>`, 7000))
		if len(svg) > MaxSVGBytes {
			t.Fatalf("%d bytes", len(svg))
		}
		bounded(t, 8<<20, func() {
			_, st := make1(t, s, SVGName, svg)
			wantProblem(t, st, "nest more than 64 deep")
		})
		if err := raw(t, svg); err == nil {
			t.Fatal("the renderer drew 7,000 levels: its own depth limit is 256")
		}
	})

	t.Run("a path of a million segments", func(t *testing.T) {
		d := "M0 0" + strings.Repeat("l1 1l-1 0", 500000)
		svg := svgDoc(`<path d="` + d + `" stroke="#000" fill="none"/>`)
		bounded(t, 8<<20, func() {
			_, st := make1(t, s, SVGName, svg)
			wantProblem(t, st, "at most 64 KiB")
		})
		// The renderer alone runs out of its memory (the stroke of a
		// million segments) or of its time: both are bounded refusals.
		err := raw(t, svg)
		if err != nil && !errors.Is(err, ErrTooSlow) && !errors.Is(err, ErrTooMuchMemory) {
			t.Fatalf("the renderer alone: %v", err)
		}
		t.Logf("the renderer alone: %v", err)
	})

	t.Run("a viewBox of a billion", func(t *testing.T) {
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1e9 1e9"><rect width="1e9" height="1e9" fill="#00ff00"/></svg>`)
		var icon *Icon
		bounded(t, renderBound, func() { icon, _ = make1(t, s, SVGName, svg) })
		if icon == nil {
			t.Fatal("no icon")
		}
		if c := at(decode(t, icon.PNG[64]), 32, 32); c != (color.NRGBA{0, 255, 0, 255}) {
			t.Fatalf("centre %v", c)
		}
	})

	t.Run("a size of a billion", func(t *testing.T) {
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1000000000" height="1000000000" viewBox="0 0 16 16"><rect width="16" height="16" fill="#0000ff"/><circle r="1e9" fill="#0000ff" filter="blur(1e9px)"/></svg>`)
		var icon *Icon
		bounded(t, renderBound, func() { icon, _ = make1(t, s, SVGName, svg) })
		if icon == nil {
			t.Fatal("no icon")
		}
	})

	t.Run("images load nothing", func(t *testing.T) {
		addr, hits := counter(t)
		dir := t.TempDir()
		redPNG := encode(t, solid(4, color.NRGBA{255, 0, 0, 255}))
		local := filepath.Join(dir, "red.png")
		if err := os.WriteFile(local, redPNG, 0o644); err != nil {
			t.Fatal(err)
		}
		// a 100-megapixel PNG: its header says 10000×10000, its data is
		// the first rows only — it would have to be decoded to be drawn
		huge := pngOf(ihdr(10000, 10000, 8, 6, 0), chunk("IDAT", zlibZeros(t, 10001*8)), chunk("IEND", nil))
		for _, href := range []string{
			"file:///etc/passwd", "/etc/passwd", local, "file://" + local, "red.png",
			"http://" + addr + "/x.png", "https://" + addr + "/x.png",
			"data:image/png;base64," + base64.StdEncoding.EncodeToString(redPNG),
			"data:image/png;base64," + base64.StdEncoding.EncodeToString(huge),
			"data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(red),
		} {
			svg := svgDoc(`<image width="16" height="16" href="` + href + `"/><image width="16" height="16" xlink:href="` + href + `"/>`)
			var icon *Icon
			var st State
			bounded(t, renderBound, func() { icon, st = make1(t, s, SVGName, svg) })
			if icon == nil {
				t.Fatalf("%.60s: %s", href, st.Problem)
			}
			if !allClear(decode(t, icon.PNG[512])) {
				t.Fatalf("%.60s was drawn", href)
			}
			if !hasFinding(st.Findings, "image") {
				t.Fatalf("%.60s: no note says images draw nothing: %v", href, st.Findings)
			}
		}
		if n := hits.Load(); n != 0 {
			t.Fatalf("%d connections reached the listener", n)
		}
	})

	t.Run("another file's shapes", func(t *testing.T) {
		svg := svgDoc(`<use href="other.svg#x"/><use xlink:href="/etc/passwd#x"/><use href="` + "file:///proc/self/environ#a" + `"/>`)
		var icon *Icon
		var st State
		bounded(t, renderBound, func() { icon, st = make1(t, s, SVGName, svg) })
		if icon == nil || !allClear(decode(t, icon.PNG[512])) || !hasFinding(st.Findings, "external") {
			t.Fatalf("icon %v, findings %v", icon != nil, st.Findings)
		}
	})

	t.Run("scripts, handlers, foreignObject", func(t *testing.T) {
		svg := svgDoc(`<script>document.body.innerHTML = "x"</script>
<rect width="16" height="16" fill="#ff0000" onload="alert(1)" onclick="fetch('/x')"/>
<foreignObject width="16" height="16"><div xmlns="http://www.w3.org/1999/xhtml" style="background:#00f;width:100px;height:100px">x</div></foreignObject>`)
		icon, st := make1(t, s, SVGName, svg)
		plain, _ := make1(t, s, SVGName, red)
		if icon == nil || plain == nil {
			t.Fatalf("no icon: %s", st.Problem)
		}
		if !bytes.Equal(icon.PNG[64], plain.PNG[64]) {
			t.Fatal("the script, the handlers or the foreignObject changed the picture")
		}
		if !hasFinding(st.Findings, "script") || !hasFinding(st.Findings, "foreign") {
			t.Fatalf("findings %v", st.Findings)
		}
	})

	t.Run("@import loads nothing", func(t *testing.T) {
		addr, hits := counter(t)
		svg := svgDoc(`<style>@import url(http://` + addr + `/x.css); @import "file:///etc/passwd"; rect { fill: #ff0000 }</style><rect width="16" height="16"/>`)
		icon, st := make1(t, s, SVGName, svg)
		if icon == nil {
			t.Fatalf("no icon: %s", st.Problem)
		}
		if c := at(decode(t, icon.PNG[16]), 8, 8); c != (color.NRGBA{255, 0, 0, 255}) {
			t.Fatalf("the sheet's own rule wasn't applied: %v", c)
		}
		if hits.Load() != 0 || !hasFinding(st.Findings, "import") {
			t.Fatalf("%d hits, findings %v", hits.Load(), st.Findings)
		}
	})

	t.Run("a filter chain built to be slow", func(t *testing.T) {
		svg := svgDoc(`<filter id="f" x="-10" y="-10" width="20" height="20" filterUnits="userSpaceOnUse">
<feTurbulence baseFrequency="0.9" numOctaves="1000000" seed="7"/>
<feGaussianBlur stdDeviation="1000"/><feGaussianBlur stdDeviation="1000"/>
<feMorphology radius="1000"/><feConvolveMatrix order="99" kernelMatrix="` + strings.TrimSpace(strings.Repeat("1 ", 99*99)) + `"/>
</filter><rect width="16" height="16" filter="url(#f)"/>`)
		var icon *Icon
		var st State
		bounded(t, renderBound, func() { icon, st = make1(t, s, SVGName, svg) })
		switch {
		case icon != nil:
			t.Logf("drawn in %v", icon.Took)
		case strings.Contains(st.Problem, ErrTooSlow.Error()), strings.Contains(st.Problem, ErrTooMuchMemory.Error()):
			t.Logf("refused: %s", st.Problem)
		default:
			t.Fatalf("problem %q", st.Problem)
		}
	})

	t.Run("an infinite use cycle", func(t *testing.T) {
		svg := svgDoc(`<defs><g id="a"><use href="#b"/></g><g id="b"><use href="#a"/><rect width="4" height="4"/></g></defs><use href="#a"/><use id="self" href="#self"/>`)
		var st State
		bounded(t, renderBound, func() { _, st = make1(t, s, SVGName, svg) })
		t.Logf("state: tag %q problem %q", st.Tag, st.Problem)
	})

	t.Run("invalid UTF-8", func(t *testing.T) {
		svg := svgDoc(`<title>` + "\xff\xfe\xc3\x28" + `</title>`)
		_, st := make1(t, s, SVGName, svg)
		wantProblem(t, st, "not UTF-8")
		if err := raw(t, svg); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Fatalf("the renderer alone: %v", err)
		}
	})

	t.Run("gzip", func(t *testing.T) {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		zw.Write(red)
		zw.Close()
		_, st := make1(t, s, SVGName, b.Bytes())
		wantProblem(t, st, "gzip")
		if err := raw(t, b.Bytes()); err == nil || !strings.Contains(err.Error(), "gzip") {
			t.Fatalf("the renderer alone: %v", err)
		}
	})

	t.Run("not SVG", func(t *testing.T) {
		for in, want := range map[string]string{
			"hello, world":                 "isn't SVG",
			"":                             "no elements",
			`<html><body>hi</body></html>`: "not <svg>",
			string(encode(t, solid(256, color.NRGBA{A: 255}))):                         "UTF-8",
			`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect></svg>`: "well-formed",
		} {
			_, st := make1(t, s, SVGName, []byte(in))
			wantProblem(t, st, want)
		}
	})

	t.Run("64 KiB and one byte", func(t *testing.T) {
		pad := func(n int) []byte {
			head := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16"/><!--`)
			tail := []byte(`--></svg>`)
			out := append(head, bytes.Repeat([]byte("x"), n-len(head)-len(tail))...)
			return append(out, tail...)
		}
		if icon, st := make1(t, s, SVGName, pad(MaxSVGBytes)); icon == nil {
			t.Fatalf("exactly 64 KiB: %s", st.Problem)
		}
		_, st := make1(t, s, SVGName, pad(MaxSVGBytes+1))
		wantProblem(t, st, "65537 bytes")
	})
}

// TestSVGBothNames: with icon.svg and icon.png both there, the SVG is the
// icon — a bad SVG is no icon, whatever the PNG.
func TestSVGBothNames(t *testing.T) {
	s := NewService(shared)
	good := encode(t, solid(256, color.NRGBA{0, 0, 255, 255}))
	icon, st := s.Make(Key{Tile: "a"}, mem(map[string][]byte{SVGName: svgDoc(`<rect width="16" height="16" fill="#ff0000"/>`), PNGName: good}), Day)
	if icon == nil || st.File != SVGName {
		t.Fatalf("file %q, problem %q", st.File, st.Problem)
	}
	_, st = s.Make(Key{Tile: "b"}, mem(map[string][]byte{SVGName: []byte("nope"), PNGName: good}), Day)
	if st.File != SVGName || st.Has() {
		t.Fatalf("a broken SVG beside a good PNG: file %q tag %q", st.File, st.Tag)
	}
	icon, st = s.Make(Key{Tile: "c"}, mem(map[string][]byte{PNGName: good}), Day)
	if icon == nil || st.File != PNGName {
		t.Fatalf("the PNG alone: %q", st.Problem)
	}
}
