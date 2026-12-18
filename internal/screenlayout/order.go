package screenlayout

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
)

// Ports of the shell's reading order (mobile-order.js readingOrder,
// doc-layout.js docRows, fixed-layout.js fixedRects) and of where it puts
// a tile it opens on a screen (bx-shell.js _freeSpot).

const (
	gridPx = 48          // grid-layout.js GRID
	defW   = 12 * gridPx // a new tile's canvas size (DEF_W × DEF_H)
	defH   = 8 * gridPx  //
	fixedW = 48 * gridPx // fixed-layout.js FIXED_W
	viewW  = 2*defW + 1  // the columns _freeSpot scans: two, as in a 1200 px window
)

func sortStable[T any](s []T, less func(a, b T) bool) {
	sort.SliceStable(s, func(i, j int) bool { return less(s[i], s[j]) })
}

// jsRound is JavaScript's Math.round (halves up).
func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

// at is an entry's x and y (?? 0: a missing one is 0).
func (t Tile) at() (x, y float64) {
	x, _ = t.num("x")
	y, _ = t.num("y")
	return
}

func reading(a, b Tile) int {
	ax, ay := a.at()
	bx, by := b.at()
	switch {
	case ay != by:
		return cmpF(ay, by)
	case ax != bx:
		return cmpF(ax, bx)
	case a.Path < b.Path:
		return -1
	case a.Path > b.Path:
		return 1
	}
	return 0
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// tiledPaths is shell-tiled.js tiledPaths: the placed tiles in reading
// order — the order tiles go into a tree that lacks them.
func tiledPaths(ts []Tile) []string {
	var grid []Tile
	for _, t := range ts {
		if t.Path != "" && !t.float() {
			grid = append(grid, t)
		}
	}
	sortStable(grid, func(a, b Tile) bool { return reading(a, b) < 0 })
	out := make([]string, len(grid))
	for i, t := range grid {
		out[i] = t.Path
	}
	return out
}

// rawLeaves is tiling.js leaves() over a stored tree as it is.
func rawLeaves(v any) []string {
	var out []string
	var walk func(any, int)
	walk = func(n any, depth int) {
		m, ok := n.(map[string]any)
		if !ok || depth > 4*MaxDepth {
			return
		}
		if s, ok := m["leaf"].(string); ok {
			out = append(out, s)
			return
		}
		walk(m["a"], depth+1)
		walk(m["b"], depth+1)
	}
	walk(v, 0)
	return out
}

// docRow is one row of Document mode: its width and tiles.
type docRow struct {
	cols  int
	tiles []Tile
}

func docOf(t Tile) map[string]any {
	m, _ := decodeAny(t.Raw["doc"]).(map[string]any)
	return m
}

func colsOf(v any) int {
	switch n := jsNumber(v); n {
	case 1, 2, 4:
		return int(n)
	}
	return 1
}

// docRows is doc-layout.js docRows.
func docRows(tiles []Tile) []docRow {
	var placed []Tile
	for _, t := range tiles {
		if !t.float() {
			placed = append(placed, t)
		}
	}
	groups := map[float64][]Tile{}
	var keys []float64
	grouped := map[int]bool{}
	for i, t := range placed {
		d := docOf(t)
		if d == nil {
			continue
		}
		k := jsNumber(d["row"])
		if math.IsNaN(k) || math.IsInf(k, 0) {
			continue
		}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], t)
		grouped[i] = true
	}
	slices.Sort(keys)
	var rows []docRow
	for _, k := range keys {
		g := groups[k]
		colOf := func(t Tile) float64 {
			c := jsNumber(docOf(t)["col"])
			if math.IsNaN(c) {
				return 0
			}
			return c
		}
		sortStable(g, func(a, b Tile) bool {
			if ca, cb := colOf(a), colOf(b); ca != cb {
				return ca < cb
			}
			return reading(a, b) < 0
		})
		cols := 1
		for _, t := range g {
			cols = max(cols, colsOf(docOf(t)["cols"]))
		}
		for i := 0; i < len(g); i += cols {
			part := g[i:min(i+cols, len(g))]
			c := cols
			if len(part) == 1 {
				c = 1
			}
			rows = append(rows, docRow{c, part})
		}
	}
	var loose []Tile
	for i, t := range placed {
		if !grouped[i] {
			loose = append(loose, t)
		}
	}
	sortStable(loose, func(a, b Tile) bool { return reading(a, b) < 0 })
	for _, t := range loose {
		rows = append(rows, docRow{1, []Tile{t}})
	}
	return rows
}

type box struct{ x, y, w, h float64 }

func overlaps(a, b box) bool {
	return a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y
}

func toG(v float64) float64 { return jsRound(v/gridPx) * gridPx }

func clampFixed(r box) box {
	w := math.Min(fixedW, math.Max(gridPx, toG(r.w)))
	h := math.Max(gridPx, toG(r.h))
	return box{math.Min(fixedW-w, math.Max(0, toG(r.x))), math.Max(0, toG(r.y)), w, h}
}

// fixedRects is fixed-layout.js fixedRects over the grid tiles.
func fixedRects(grid []Tile) map[string]box {
	out := map[string]box{}
	var placed []box
	put := func(p string, r box) { out[p] = r; placed = append(placed, r) }
	type fx struct {
		path string
		r    box
	}
	var withF []fx
	var others []Tile
	for _, t := range grid {
		f, _ := decodeAny(t.Raw["fixed"]).(map[string]any)
		if f != nil {
			v := [4]float64{}
			ok := true
			for i, k := range []string{"x", "y", "w", "h"} {
				if v[i] = jsNumber(f[k]); math.IsNaN(v[i]) || math.IsInf(v[i], 0) {
					ok = false
				}
			}
			if ok {
				withF = append(withF, fx{t.Path, clampFixed(box{v[0], v[1], v[2], v[3]})})
				continue
			}
		}
		others = append(others, t)
	}
	sortStable(withF, func(a, b fx) bool {
		if a.r.y != b.r.y {
			return a.r.y < b.r.y
		}
		if a.r.x != b.r.x {
			return a.r.x < b.r.x
		}
		return a.path < b.path
	})
	for _, f := range withF {
		put(f.path, f.r)
	}
	sortStable(others, func(a, b Tile) bool { return reading(a, b) < 0 })
	type over struct {
		path string
		r    box
	}
	var overs []over
	for _, t := range others {
		x, y := t.at()
		w, okw := t.num("w")
		h, okh := t.num("h")
		if !okw {
			w = gridPx
		}
		if !okh {
			h = gridPx
		}
		r := clampFixed(box{x, y, w, h})
		ww := w
		if !okw {
			ww = 0
		}
		fits := x+ww <= fixedW && r.x == toG(x)
		free := true
		for _, p := range placed {
			if overlaps(r, p) {
				free = false
				break
			}
		}
		if fits && free {
			put(t.Path, r)
		} else {
			overs = append(overs, over{t.Path, r})
		}
	}
	x, y, row := 0.0, 0.0, 0.0
	for _, p := range placed {
		y = math.Max(y, p.y+p.h)
	}
	for _, o := range overs {
		if x > 0 && x+o.r.w > fixedW {
			x, y, row = 0, y+row, 0
		}
		put(o.path, box{x, y, o.r.w, o.r.h})
		x += o.r.w
		row = math.Max(row, o.r.h)
	}
	return out
}

// ReadingOrder is mobile-order.js readingOrder: the screen's tiles in the
// order its mode draws them, the floating windows after; a path once.
func ReadingOrder(s Screen) []string {
	var grid, floats []Tile
	for _, t := range s.Tiles() {
		switch {
		case t.Path == "":
		case t.float():
			floats = append(floats, t)
		default:
			grid = append(grid, t)
		}
	}
	byPlace := func(place func(Tile) (float64, float64)) func(a, b Tile) bool {
		return func(a, b Tile) bool {
			ax, ay := place(a)
			bx, by := place(b)
			if ay != by {
				return ay < by
			}
			return ax < bx
		}
	}
	var order []string
	switch s.Mode() {
	case ModeDoc:
		for _, r := range docRows(grid) {
			for _, t := range r.tiles {
				order = append(order, t.Path)
			}
		}
	case ModeTiled:
		onGrid := map[string]bool{}
		for _, t := range grid {
			onGrid[t.Path] = true
		}
		in := map[string]bool{}
		for _, p := range rawLeaves(decodeAny(s.Arrange()["tiling"])) {
			if onGrid[p] {
				order = append(order, p)
				in[p] = true
			}
		}
		var rest []Tile
		for _, t := range grid {
			if !in[t.Path] {
				rest = append(rest, t)
			}
		}
		sortStable(rest, byPlace(func(t Tile) (float64, float64) { return t.at() }))
		for _, t := range rest {
			order = append(order, t.Path)
		}
	case ModeFixed:
		at := fixedRects(grid)
		g := slices.Clone(grid)
		sortStable(g, byPlace(func(t Tile) (float64, float64) {
			if r, ok := at[t.Path]; ok {
				return r.x, r.y
			}
			return t.at()
		}))
		for _, t := range g {
			order = append(order, t.Path)
		}
	default:
		g := slices.Clone(grid)
		sortStable(g, byPlace(func(t Tile) (float64, float64) { return t.at() }))
		for _, t := range g {
			order = append(order, t.Path)
		}
	}
	for _, t := range floats {
		order = append(order, t.Path)
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range order {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// gridBoxes are the screen's placed items — tiles and blocks, not the
// floating windows (blocks.js gridItems) — as canvas boxes.
func gridBoxes(s Screen, tiles []Tile) []box {
	var out []box
	add := func(raw map[string]json.RawMessage) {
		t := Tile{Raw: raw}
		if t.float() {
			return
		}
		x, y := t.at()
		w, _ := t.num("w")
		h, _ := t.num("h")
		out = append(out, box{x, y, w, h})
	}
	for _, t := range tiles {
		if t.Raw != nil {
			add(t.Raw)
		}
	}
	var blocks []map[string]json.RawMessage
	_ = json.Unmarshal(s.Get("blocks"), &blocks)
	for _, b := range blocks {
		if b != nil {
			add(b)
		}
	}
	return out
}

// freeSpot is bx-shell.js _freeSpot: the first default-sized gap in the
// top rows, left to right across two columns, else a new row below
// everything.
func freeSpot(placed []box) (x, y float64) {
	cols := max(1, int(math.Floor(viewW/defW)))
	for row := 0; row < 100; row++ {
		for c := 0; c < cols; c++ {
			b := box{float64(c * defW), float64(row * defH), defW, defH}
			free := true
			for _, p := range placed {
				if overlaps(b, p) {
					free = false
					break
				}
			}
			if free {
				return b.x, b.y
			}
		}
	}
	maxY := 0.0
	for _, p := range placed {
		maxY = math.Max(maxY, p.y+p.h)
	}
	return 0, math.Max(0, jsRound(maxY/gridPx)*gridPx)
}

// newTile is an entry the shell writes for a tile it opens: its canvas
// place and nothing else (Document's row, Fixed width's place: the mode's
// own rule places it).
func newTile(path string, x, y float64) Tile {
	return Tile{Path: path, Raw: map[string]json.RawMessage{
		"path": mustRaw(path), "x": mustRaw(x), "y": mustRaw(y), "w": mustRaw(defW), "h": mustRaw(defH)}}
}
