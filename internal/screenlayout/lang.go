package screenlayout

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// The layout language (design D362 §2) — what a workspace agent writes and
// reads back.
//
// A web screen:
//
//	"apps/crm"                              a tile
//	{"tile": "apps/crm", "size": 2}         a tile, sized relative to its siblings (default 1)
//	{"row": [layout, …], "size"?: n}        side by side, left to right
//	{"col": [layout, …], "size"?: n}        stacked, top to bottom
//	[layout, …]                             the same as {"col": […]}: the tiles in reading order
//	[]                                      no tiles
//
// A phone screen: its cards in order,
//
//	["apps/x" | {"tile": "apps/x", "span"?: 1–12, "rows"?: 1–8 | "auto"}, …]
//
// Only a Tiled screen reads the rows, columns and sizes; a Document, Fixed
// width or Canvas screen reads which tiles (the mode places them).

// Limits of what a line writes.
const (
	MaxTiles = 64  // tiles on a screen a line writes, the ones kept included (tiling.js MAX_LEAVES)
	MaxNest  = 16  // rows and columns inside each other
	MaxSize  = 100 // a size relative to its siblings
	SpanMax  = 12  // a card's columns (registry.CardSpanMax, card-grid.js)
	RowsMax  = 8   // a card's rows (registry.CardRowsMax)
)

// Node is one part of a web screen's layout: a tile (Tile set), or a row
// (Row) or column of parts (Kids). Size is relative to its siblings; 0 is 1.
type Node struct {
	Tile string
	Row  bool
	Kids []Node
	Size float64
}

// Card is one card of a phone screen: its tile and size. Span 0: not
// given; Rows 0: not given, RowsAuto: "auto".
type Card struct {
	Tile string
	Span int
	Rows int
}

// RowsAuto is a card's "auto" rows (its height follows its content).
const RowsAuto = -1

// ValidPath is a tile's path as a line may name it: 1–200 bytes of
// letters, digits and the punctuation of paths (the broker's lineNames
// rule — the path is written into xbind's own sentence).
func ValidPath(v string) bool {
	if v == "" || len(v) > 200 {
		return false
	}
	for _, c := range []byte(v) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("._~:@#/*+=,[]-", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func decode(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, errors.New("a layout is needed")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, errors.New("the layout is not JSON")
	}
	if dec.More() {
		return nil, errors.New("the layout is not one JSON value")
	}
	return v, nil
}

// ParseWeb reads a web screen's layout. The tiles are checked as names
// (each once, at most MaxTiles); whether each exists is the caller's.
func ParseWeb(raw json.RawMessage) (Node, error) {
	v, err := decode(raw)
	if err != nil {
		return Node{}, err
	}
	if arr, ok := v.([]any); ok {
		if len(arr) == 0 {
			return Node{}, nil // no tiles
		}
		v = map[string]any{"col": arr}
	}
	seen := map[string]bool{}
	n, err := parseNode(v, 0, seen)
	if err != nil {
		return Node{}, err
	}
	if len(seen) > MaxTiles {
		return Node{}, fmt.Errorf("the layout names %d tiles: a screen holds at most %d", len(seen), MaxTiles)
	}
	return n, nil
}

func parseSize(v any) (float64, error) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, errors.New("a size is a number")
	}
	f, err := n.Float64()
	if err != nil || math.IsNaN(f) || f <= 0 || f > MaxSize {
		return 0, fmt.Errorf("a size is a number above 0, at most %d (relative to its siblings)", MaxSize)
	}
	return f, nil
}

func tileName(v any, seen map[string]bool) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", errors.New("a tile is named by its path, a string")
	}
	if !ValidPath(s) {
		return "", fmt.Errorf("%q is not a tile's path", s)
	}
	if seen[s] {
		return "", fmt.Errorf("%s is named twice: a tile is on a screen once", s)
	}
	seen[s] = true
	return s, nil
}

func parseNode(v any, depth int, seen map[string]bool) (Node, error) {
	if s, ok := v.(string); ok {
		t, err := tileName(s, seen)
		return Node{Tile: t}, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return Node{}, errors.New(`a part of a layout is a tile's path, {"tile", "size"?}, {"row": […]} or {"col": […]}`)
	}
	var n Node
	kinds := 0
	for k, x := range m {
		switch k {
		case "size":
			f, err := parseSize(x)
			if err != nil {
				return Node{}, err
			}
			n.Size = f
		case "tile":
			kinds++
			t, err := tileName(x, seen)
			if err != nil {
				return Node{}, err
			}
			n.Tile = t
		case "row", "col":
			kinds++
			if depth >= MaxNest {
				return Node{}, fmt.Errorf("rows and columns go at most %d deep", MaxNest)
			}
			arr, ok := x.([]any)
			if !ok || len(arr) == 0 {
				return Node{}, fmt.Errorf("a %s is a list of at least one part", k)
			}
			n.Row = k == "row"
			for _, kv := range arr {
				kid, err := parseNode(kv, depth+1, seen)
				if err != nil {
					return Node{}, err
				}
				n.Kids = append(n.Kids, kid)
			}
		default:
			return Node{}, fmt.Errorf("%q is not a part of a layout (tile, row, col, size)", k)
		}
	}
	if kinds != 1 {
		return Node{}, errors.New(`a part of a layout is one of a tile, a row or a col`)
	}
	return n, nil
}

// ParsePhone reads a phone screen's cards.
func ParsePhone(raw json.RawMessage) ([]Card, error) {
	v, err := decode(raw)
	if err != nil {
		return nil, err
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, errors.New(`a phone screen's layout is its cards in order: ["apps/x", {"tile": "apps/y", "span": 4, "rows": 3}, …]`)
	}
	if len(arr) > MaxTiles {
		return nil, fmt.Errorf("the layout names %d tiles: a screen holds at most %d", len(arr), MaxTiles)
	}
	seen := map[string]bool{}
	out := make([]Card, 0, len(arr))
	for _, x := range arr {
		var c Card
		if s, ok := x.(string); ok {
			if c.Tile, err = tileName(s, seen); err != nil {
				return nil, err
			}
			out = append(out, c)
			continue
		}
		m, ok := x.(map[string]any)
		if !ok {
			return nil, errors.New(`a card is a tile's path or {"tile", "span"?, "rows"?}`)
		}
		for k, y := range m {
			switch k {
			case "tile":
				if c.Tile, err = tileName(y, seen); err != nil {
					return nil, err
				}
			case "span":
				n, ok := y.(json.Number)
				i, err := n.Int64()
				if !ok || err != nil || i < 1 || i > SpanMax {
					return nil, fmt.Errorf("a card's span is 1–%d columns", SpanMax)
				}
				c.Span = int(i)
			case "rows":
				if y == "auto" {
					c.Rows = RowsAuto
					break
				}
				n, ok := y.(json.Number)
				i, err := n.Int64()
				if !ok || err != nil || i < 1 || i > RowsMax {
					return nil, fmt.Errorf(`a card's rows are 1–%d or "auto"`, RowsMax)
				}
				c.Rows = int(i)
			default:
				return nil, fmt.Errorf("%q is not a part of a card (tile, span, rows)", k)
			}
		}
		if c.Tile == "" {
			return nil, errors.New("a card names its tile")
		}
		out = append(out, c)
	}
	return out, nil
}

// Tiles are the layout's tiles in its order (a row left to right, a
// column top to bottom).
func (n Node) Tiles() []string {
	if n.Tile != "" {
		return []string{n.Tile}
	}
	var out []string
	for _, k := range n.Kids {
		out = append(out, k.Tiles()...)
	}
	return out
}

func (n Node) weight() float64 {
	if n.Size > 0 {
		return n.Size
	}
	return 1
}

// MarshalJSON writes the layout back in its shortest form: a tile without
// a size is its path.
func (n Node) MarshalJSON() ([]byte, error) {
	if n.Tile != "" {
		if n.Size == 0 || n.Size == 1 {
			return json.Marshal(n.Tile)
		}
		return json.Marshal(struct {
			Tile string  `json:"tile"`
			Size float64 `json:"size"`
		}{n.Tile, n.Size})
	}
	kids := n.Kids
	if len(kids) == 0 {
		return []byte("[]"), nil // no tiles
	}
	key := "col"
	if n.Row {
		key = "row"
	}
	k, err := json.Marshal(kids)
	if err != nil {
		return nil, err
	}
	out := `{"` + key + `":` + string(k)
	if n.Size != 0 && n.Size != 1 {
		s, _ := json.Marshal(n.Size)
		out += `,"size":` + string(s)
	}
	return []byte(out + "}"), nil
}

// MarshalJSON writes a card back: its path when it carries no size.
func (c Card) MarshalJSON() ([]byte, error) {
	if c.Span == 0 && c.Rows == 0 {
		return json.Marshal(c.Tile)
	}
	m := map[string]any{"tile": c.Tile}
	if c.Span != 0 {
		m["span"] = c.Span
	}
	if c.Rows == RowsAuto {
		m["rows"] = "auto"
	} else if c.Rows != 0 {
		m["rows"] = c.Rows
	}
	return json.Marshal(m)
}
