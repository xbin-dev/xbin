package screenlayout

import "math"

// Compile is the Tiled tree of a layout: each row or column of n parts is
// split in two where the halves' sizes are nearest even (a balanced tree,
// so no ratio leaves the 0.1–0.9 bounds for parts of like size), each
// node's ratio the first half's share. clamped: a ratio was held to the
// bounds (a part ten times its sibling or more), so the sizes drawn are
// not quite the ones asked for.
func Compile(n Node) (t *Tree, clamped bool) {
	if n.Tile != "" {
		return &Tree{Leaf: n.Tile}, false
	}
	split := "col"
	if n.Row {
		split = "row"
	}
	return compileKids(n.Kids, split)
}

func compileKids(kids []Node, split string) (*Tree, bool) {
	switch len(kids) {
	case 0:
		return nil, false
	case 1:
		return Compile(kids[0])
	}
	total := 0.0
	for _, k := range kids {
		total += k.weight()
	}
	best, bestD, acc, at := 1, math.Inf(1), 0.0, 0.0
	for i := 1; i < len(kids); i++ {
		acc += kids[i-1].weight()
		if d := math.Abs(acc/total - 0.5); d < bestD-1e-12 {
			best, bestD, at = i, d, acc
		}
	}
	a, ca := compileKids(kids[:best], split)
	b, cb := compileKids(kids[best:], split)
	r, cr := clampRatio(at / total)
	return &Tree{Split: split, Ratio: r, A: a, B: b}, ca || cb || cr
}

// Decompile is the layout a Tiled tree draws: a run of nodes split the
// same way is one row (or column) of parts, each sized by its share
// relative to the smallest of them (two places; 1 is left out). nil tree:
// an empty column.
func Decompile(t *Tree) Node {
	if t == nil {
		return Node{Kids: nil}
	}
	if t.IsLeaf() {
		return Node{Tile: t.Leaf}
	}
	type part struct {
		t *Tree
		w float64
	}
	var parts []part
	var flat func(n *Tree, w float64)
	flat = func(n *Tree, w float64) {
		if !n.IsLeaf() && n.Split == t.Split {
			flat(n.A, w*n.Ratio)
			flat(n.B, w*(1-n.Ratio))
			return
		}
		parts = append(parts, part{n, w})
	}
	flat(t, 1)
	least := math.Inf(1)
	for _, p := range parts {
		least = math.Min(least, p.w)
	}
	out := Node{Row: t.Split == "row"}
	for _, p := range parts {
		k := Decompile(p.t)
		if s := math.Round(p.w/least*100) / 100; s != 1 {
			k.Size = s
		}
		out.Kids = append(out.Kids, k)
	}
	return out
}

// Prune is the tree without the tiles keep reports false for (each one's
// space to what shared it), and the tiles taken out, in tree order.
func Prune(t *Tree, keep func(string) bool) (*Tree, []string) {
	var out []string
	for _, p := range Leaves(t) {
		if !keep(p) {
			t = Remove(t, p)
			out = append(out, p)
		}
	}
	return t, out
}

// Beside is the agent's arrangement with the tiles it may not see kept as
// they were arranged among themselves, to its right: each side's share by
// its count of tiles (within the bounds).
func Beside(mine, kept *Tree) *Tree {
	switch {
	case kept == nil:
		return mine
	case mine == nil:
		return kept
	}
	nm, nk := float64(len(Leaves(mine))), float64(len(Leaves(kept)))
	r, _ := clampRatio(nm / (nm + nk))
	return &Tree{Split: "row", Ratio: r, A: mine, B: kept}
}
