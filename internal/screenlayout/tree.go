// Package screenlayout is xbind's own reading and writing of a screen's
// arrangement (D362): the layout language a person's workspace agent reads
// and writes, compiled to and decompiled from the Tiled mode's split tree,
// the phone screen writer (cards), the reading order of the other modes and
// the words xbind says of an arrangement. Pure: no HTTP, no store — the
// broker reads and writes the screens, this package only computes.
//
// It is a port of the shell's and the mobile editor's own rules, held to
// them by a vectors file the JavaScript tests read
// (testdata/vectors.json, hack/screen-layout.test.mjs):
//
//	workspace-template/shell/tiling.js      the Tiled tree (clean, normalise)
//	workspace-template/shell/mobile-order.js reading order (doc-layout.js, fixed-layout.js)
//	web/mobile-screens.js                    the phone writer (withCards, putMobile, writerProblems)
package screenlayout

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// The Tiled tree's bounds (tiling.js).
const (
	MinRatio  = 0.1
	MaxRatio  = 0.9
	MaxDepth  = 64
	MaxLeaves = 64
)

// defRect is tiling.js DEF_RECT: the rect a tree is fitted in when no pane
// is known (which way a tile inserted into it splits).
var defRect = rect{0, 0, 1600, 900}

// Tree is a Tiled screen's arrange.tiling: a leaf {leaf: path}, or a node
// {split: "row"|"col", ratio, a, b} — split "row": a left of b; "col": a
// above b; ratio a's share.
type Tree struct {
	Leaf  string
	Split string
	Ratio float64
	A, B  *Tree
}

// IsLeaf: t is one tile.
func (t *Tree) IsLeaf() bool { return t != nil && t.Leaf != "" }

// MarshalJSON writes the shape clean() writes, in its key order.
func (t *Tree) MarshalJSON() ([]byte, error) {
	if t == nil {
		return []byte("null"), nil
	}
	if t.IsLeaf() {
		l, _ := json.Marshal(t.Leaf)
		return []byte(`{"leaf":` + string(l) + `}`), nil
	}
	a, err := t.A.MarshalJSON()
	if err != nil {
		return nil, err
	}
	b, err := t.B.MarshalJSON()
	if err != nil {
		return nil, err
	}
	r, _ := json.Marshal(t.Ratio)
	return []byte(`{"split":"` + t.Split + `","ratio":` + string(r) + `,"a":` + string(a) + `,"b":` + string(b) + `}`), nil
}

// jsNumber is JavaScript's Number(v) over a decoded JSON value (NaN for
// what it can't read), as tiling.js ratioOf reads a ratio.
func jsNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return math.NaN()
		}
		return f
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || strings.ContainsAny(s, "_xXpP") {
			return math.NaN()
		}
		return f
	case []any:
		switch len(x) {
		case 0:
			return 0
		case 1:
			if _, isArr := x[0].([]any); !isArr {
				if _, isObj := x[0].(map[string]any); !isObj {
					return jsNumber(x[0])
				}
			}
		}
	}
	return math.NaN()
}

// ratioOf is tiling.js ratioOf: a number clamped to 0.1–0.9, else 0.5.
func ratioOf(v any) float64 {
	if v == nil {
		return 0.5
	}
	if s, ok := v.(string); ok && s == "" {
		return 0.5
	}
	n := jsNumber(v)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0.5
	}
	return math.Min(MaxRatio, math.Max(MinRatio, n))
}

// Clean is tiling.js clean(): any decoded JSON value as a valid tree, or
// nil. Leaves are non-empty strings, each path once (the first wins, at
// most MaxLeaves); a node left with one part is that part; ratios are
// clamped; a split is "row" or "col".
func Clean(v any) *Tree {
	seen := map[string]bool{}
	var walk func(n any, depth int) *Tree
	walk = func(n any, depth int) *Tree {
		m, ok := n.(map[string]any)
		if !ok || depth > MaxDepth {
			return nil
		}
		if lv, has := m["leaf"]; has {
			s, ok := lv.(string)
			if !ok || s == "" || seen[s] || len(seen) >= MaxLeaves {
				return nil
			}
			seen[s] = true
			return &Tree{Leaf: s}
		}
		a, b := walk(m["a"], depth+1), walk(m["b"], depth+1)
		if a == nil || b == nil {
			if a != nil {
				return a
			}
			return b
		}
		split := "row"
		if m["split"] == "col" {
			split = "col"
		}
		return &Tree{Split: split, Ratio: ratioOf(m["ratio"]), A: a, B: b}
	}
	return walk(v, 0)
}

// CleanRaw is Clean over raw JSON (nil for what doesn't parse).
func CleanRaw(raw json.RawMessage) *Tree {
	if len(raw) == 0 {
		return nil
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return nil
	}
	return Clean(v)
}

// Leaves are the tree's tiles in tree order (a before b).
func Leaves(t *Tree) []string {
	var out []string
	var walk func(*Tree)
	walk = func(n *Tree) {
		switch {
		case n == nil:
		case n.IsLeaf():
			out = append(out, n.Leaf)
		default:
			walk(n.A)
			walk(n.B)
		}
	}
	walk(t)
	return out
}

// Remove is tiling.js remove(): the tree without the tile, its sibling
// taking the space they shared.
func Remove(t *Tree, path string) *Tree {
	switch {
	case t == nil:
		return nil
	case t.IsLeaf():
		if t.Leaf == path {
			return nil
		}
		return t
	}
	a, b := Remove(t.A, path), Remove(t.B, path)
	if a == nil || b == nil {
		if a != nil {
			return a
		}
		return b
	}
	if a == t.A && b == t.B {
		return t
	}
	return &Tree{Split: t.Split, Ratio: t.Ratio, A: a, B: b}
}

type rect struct{ x, y, w, h float64 }

// rectOf is the tile's share of r (tiling.js layout()'s rects), and whether
// it is in the tree.
func rectOf(t *Tree, path string, r rect) (rect, bool) {
	switch {
	case t == nil:
		return rect{}, false
	case t.IsLeaf():
		return r, t.Leaf == path
	}
	var ra, rb rect
	if t.Split == "col" {
		h := r.h * t.Ratio
		ra, rb = rect{r.x, r.y, r.w, h}, rect{r.x, r.y + h, r.w, r.h - h}
	} else {
		w := r.w * t.Ratio
		ra, rb = rect{r.x, r.y, w, r.h}, rect{r.x + w, r.y, r.w - w, r.h}
	}
	if got, ok := rectOf(t.A, path, ra); ok {
		return got, true
	}
	return rectOf(t.B, path, rb)
}

// depthOf is the node path length of the tile's leaf (-1: not in the tree).
func depthOf(t *Tree, path string) int {
	switch {
	case t == nil:
		return -1
	case t.IsLeaf():
		if t.Leaf == path {
			return 0
		}
		return -1
	}
	for _, k := range []*Tree{t.A, t.B} {
		if d := depthOf(k, path); d >= 0 {
			return d + 1
		}
	}
	return -1
}

// replaceLeaf is the tree with fn(leaf) in place of path's leaf.
func replaceLeaf(t *Tree, path string, fn func(*Tree) *Tree) *Tree {
	switch {
	case t == nil:
		return nil
	case t.IsLeaf():
		if t.Leaf == path {
			return fn(t)
		}
		return t
	}
	return &Tree{Split: t.Split, Ratio: t.Ratio, A: replaceLeaf(t.A, path, fn), B: replaceLeaf(t.B, path, fn)}
}

// insert is tiling.js insert() with no focus: the last tile's space split
// in two along its longer side, half each, the new tile second.
func insert(t *Tree, path string, r rect) *Tree {
	if path == "" {
		return t
	}
	if t == nil {
		return &Tree{Leaf: path}
	}
	all := Leaves(t)
	if depthOf(t, path) >= 0 || len(all) >= MaxLeaves {
		return t
	}
	target := all[len(all)-1]
	if depthOf(t, target) >= MaxDepth {
		return t
	}
	tr, ok := rectOf(t, target, r)
	if !ok {
		tr = r
	}
	split := "col"
	if tr.w >= tr.h {
		split = "row"
	}
	return replaceLeaf(t, target, func(leaf *Tree) *Tree { return &Tree{Split: split, Ratio: 0.5, A: leaf, B: &Tree{Leaf: path}} })
}

// Normalise is tiling.js normalise(): the tree fitted to the tiles on the
// screen — cleaned, every leaf not in paths removed, every path not in it
// inserted after the last tile (in paths order). nil when there are none.
func Normalise(t *Tree, paths []string) *Tree {
	var want []string
	keep := map[string]bool{}
	for _, p := range paths {
		if p != "" && !keep[p] && len(want) < MaxLeaves {
			keep[p] = true
			want = append(want, p)
		}
	}
	n := t
	for _, p := range Leaves(n) {
		if !keep[p] {
			n = Remove(n, p)
		}
	}
	have := map[string]bool{}
	for _, p := range Leaves(n) {
		have[p] = true
	}
	for _, p := range want {
		if !have[p] {
			n = insert(n, p, defRect)
		}
	}
	return n
}

// round4 keeps a ratio to four places: what xbind writes reads the same in
// every JSON encoder.
func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }

func clampRatio(v float64) (float64, bool) {
	r := round4(v)
	switch {
	case r < MinRatio:
		return MinRatio, true
	case r > MaxRatio:
		return MaxRatio, true
	}
	return r, false
}
