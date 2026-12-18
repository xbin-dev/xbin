// Package tileicon turns a tile's icon file into the PNGs xbind serves
// (D368, docs/elements.md "Tile icon"): `icon.svg` or `icon.png` at the
// tile's root — the SVG when both are there.
//
// A tile's files are written by whoever can write the tile (a terminal, a
// coding agent, a git import), so an icon file is hostile input. Nothing
// of it reaches a client: an SVG is drawn by resvg compiled to
// WebAssembly and run inside xbind under wazero (render.go: no imports, a
// memory cap, a time bound, an instance per render); a PNG is checked
// chunk by chunk and decoded by Go's decoder (png.go); either way the
// pixels are scaled by xbind to each of Sizes and encoded by Go's encoder
// (scale.go). A client gets those PNGs and nothing else.
//
// What a tile has is found when it is asked for — one open of each name
// in a tile the registry already knows — and drawn on first use; the
// results are kept in memory, bounded, under the file's content hash
// (cache.go). Nothing is written into the tile or anywhere on disk.
package tileicon

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

const (
	// SVGName and PNGName are the two files a tile's icon can be, at the
	// tile's root. Both present: the SVG is the icon.
	SVGName = "icon.svg"
	PNGName = "icon.png"

	// MaxSVGBytes is the largest icon.svg: 64 KiB of text is a detailed
	// icon; more is something else.
	MaxSVGBytes = 64 << 10
	// MaxPNGBytes is the largest icon.png: 1 MiB.
	MaxPNGBytes = 1 << 20
	// MinPNGSide and MaxPNGSide bound a PNG's (square) side; 512 is the
	// size to make.
	MinPNGSide = 256
	MaxPNGSide = 1024
	// RecommendedPNGSide is what the docs and bx recommend.
	RecommendedPNGSide = 512
)

// Sizes are the squares xbind serves, in pixels: 16 px at 1x up to the
// 180 px of a 60-point icon at 3x, and 256 and 512 for large tiles. A
// client asks for the smallest that is at least what it draws.
var Sizes = []int{16, 24, 32, 48, 64, 96, 128, 180, 256, 512}

// SizeOK reports whether n is one of Sizes.
func SizeOK(n int) bool { return slices.Contains(Sizes, n) }

// Ground is the theme an icon is drawn for: what is under it. Today every
// ground gets the same pixels; it is part of the contract (the icon
// route's ground=, its cache key, its URL and ETag) so that drawing an SVG
// differently for the dark theme — one design swaps a named ink colour —
// changes nothing for clients when it comes (D368). An icon.png never
// varies by ground.
type Ground string

// The grounds.
const (
	Day   Ground = "day"
	Night Ground = "night"
)

// ParseGround reads a ground= value: "" is Day; anything but "day" or
// "night" is not a ground.
func ParseGround(s string) (Ground, bool) {
	switch s {
	case "", string(Day):
		return Day, true
	case string(Night):
		return Night, true
	}
	return "", false
}

// forGround is the SVG to draw for ground: where a per-theme colour mapping
// will go — the one place an SVG's bytes are changed before the renderer
// sees them. Today it is the identity: every ground is drawn alike.
func forGround(svg []byte, _ Ground) []byte { return svg }

// pipeline is folded into every tag: a change to how icons are made (the
// renderer module, the scaler, the sizes, the encoder's settings) bumps
// it, so a client holding an immutable URL fetches the new pictures.
const pipeline = "xbin-icon/1"

// Tag is an icon's content tag: what /components carries and the icon
// URL names. It covers the file's name and bytes and how xbind makes
// icons, so it changes whenever any of the served pictures could.
func Tag(name string, data []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", pipeline, moduleSum[:min(len(moduleSum), 64)], name)
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// Problem is why a tile has no icon, in words a person can read: what bx
// icon prints and the API answers as "no icon: <Problem>".
type Problem struct {
	File string // the file it is about ("" when no file is)
	Msg  string
}

func (p *Problem) Error() string { return p.Msg }

func problem(file, format string, a ...any) *Problem {
	return &Problem{File: file, Msg: fmt.Sprintf(format, a...)}
}
