package screenlayout

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
)

// Screen is one screen as the layout pref (or data/screens.json) keeps it,
// field by field: every field xbind doesn't change is written back as it
// was, a newer client's included.
type Screen struct{ f map[string]json.RawMessage }

// Tile is one entry of a screen's tiles: its path and every field.
type Tile struct {
	Path string
	Raw  map[string]json.RawMessage
	junk json.RawMessage // an entry that isn't an object: kept as it is
}

// Web modes (shell/modes.js MODES); a screen without one is a Canvas.
const (
	ModeCanvas = "canvas"
	ModeFixed  = "fixed"
	ModeDoc    = "doc"
	ModeTiled  = "tiled"
)

// WebModes are the modes a web screen may have.
var WebModes = []string{ModeCanvas, ModeFixed, ModeDoc, ModeTiled}

func mustRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func decodeAny(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil
	}
	return v
}

// NewScreen is an empty screen.
func NewScreen() Screen { return Screen{f: map[string]json.RawMessage{}} }

// ParseScreen reads one screen (an object).
func ParseScreen(raw json.RawMessage) (Screen, error) {
	var f map[string]json.RawMessage
	if err := json.Unmarshal(raw, &f); err != nil || f == nil {
		return Screen{}, errors.New("a screen is an object")
	}
	return Screen{f: f}, nil
}

// MarshalJSON writes the screen's fields.
func (s Screen) MarshalJSON() ([]byte, error) {
	if s.f == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(s.f)
}

// Clone is a copy whose fields can be set without touching s.
func (s Screen) Clone() Screen {
	out := NewScreen()
	for k, v := range s.f {
		out.f[k] = v
	}
	return out
}

// Get is one field as stored (nil: absent).
func (s Screen) Get(k string) json.RawMessage { return s.f[k] }

// Has: the field is there.
func (s Screen) Has(k string) bool { _, ok := s.f[k]; return ok }

// Set sets one field.
func (s Screen) Set(k string, v any) { s.f[k] = mustRaw(v) }

// Del removes one field.
func (s Screen) Del(k string) { delete(s.f, k) }

func (s Screen) str(k string) string {
	var v string
	_ = json.Unmarshal(s.f[k], &v)
	return v
}

// ID is the screen's id; Name its name; Icon its emoji as stored.
func (s Screen) ID() string   { return s.str("id") }
func (s Screen) Name() string { return s.str("name") }
func (s Screen) Icon() string { return s.str("icon") }

// Parked: a web screen filed in the sidebar instead of a tab (or any phone screen).
func (s Screen) Parked() bool {
	var v bool
	_ = json.Unmarshal(s.f["parked"], &v)
	return v
}

// Mode is "mobile" for a phone screen, else the web mode (modes.js
// screenMode: anything unknown is the Canvas).
func (s Screen) Mode() string {
	m := s.str("mode")
	if m == ModeMobile || slices.Contains(WebModes, m) {
		return m
	}
	return ModeCanvas
}

// Phone: a phone screen (D348).
func (s Screen) Phone() bool { return s.Mode() == ModeMobile }

// Tiles are the screen's entries in order.
func (s Screen) Tiles() []Tile {
	var raws []json.RawMessage
	_ = json.Unmarshal(s.f["tiles"], &raws)
	out := make([]Tile, 0, len(raws))
	for _, r := range raws {
		var m map[string]json.RawMessage
		if json.Unmarshal(r, &m) != nil || m == nil {
			out = append(out, Tile{junk: r})
			continue
		}
		var p string
		_ = json.Unmarshal(m["path"], &p)
		out = append(out, Tile{Path: p, Raw: m})
	}
	return out
}

// Paths are the screen's tiles' paths in its order, each once.
func (s Screen) Paths() []string {
	var out []string
	for _, t := range s.Tiles() {
		if t.Path != "" && !slices.Contains(out, t.Path) {
			out = append(out, t.Path)
		}
	}
	return out
}

// SetTiles writes the entries.
func (s Screen) SetTiles(ts []Tile) {
	raws := make([]json.RawMessage, 0, len(ts))
	for _, t := range ts {
		if t.junk != nil {
			raws = append(raws, t.junk)
		} else {
			raws = append(raws, mustRaw(t.Raw))
		}
	}
	s.f["tiles"] = mustRaw(raws)
}

// Arrange is the screen's arrange object ({} when it has none or it is no object).
func (s Screen) Arrange() map[string]json.RawMessage {
	var a map[string]json.RawMessage
	if json.Unmarshal(s.f["arrange"], &a) != nil || a == nil {
		return map[string]json.RawMessage{}
	}
	return a
}

// Tiling is the Tiled tree as the shell draws it: the stored one fitted to
// the screen's placed tiles (shell-tiled.js treeOf, in DEF_RECT).
func (s Screen) Tiling() *Tree {
	return Normalise(CleanRaw(s.Arrange()["tiling"]), tiledPaths(s.Tiles()))
}

// float: the entry is a floating window (not on the grid, not in a tree).
func (t Tile) float() bool {
	v, ok := t.Raw["float"]
	if !ok {
		return false
	}
	return truthy(decodeAny(v))
}

// Float: the entry is a floating window.
func (t Tile) Float() bool { return t.float() }

// truthy is JavaScript's truthiness of a decoded JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, err := x.Float64()
		return err == nil && f != 0
	}
	return true
}

// num is a numeric field of an entry (Number(v); ok false for NaN).
func (t Tile) num(k string) (float64, bool) {
	v, has := t.Raw[k]
	if !has {
		return 0, false
	}
	n := jsNumber(decodeAny(v))
	if n != n {
		return 0, false
	}
	return n, true
}

// Equal: a and b are the same JSON value (object keys in any order,
// numbers by value).
func Equal(a, b json.RawMessage) bool {
	if len(bytes.TrimSpace(a)) == 0 || len(bytes.TrimSpace(b)) == 0 {
		return len(bytes.TrimSpace(a)) == len(bytes.TrimSpace(b))
	}
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}

// SameTiles: a and b have the same mode and the same tiles in the same
// order — what a client that has seen b writes back of it.
func SameTiles(a, b Screen) bool {
	return a.Mode() == b.Mode() && slices.Equal(a.Paths(), b.Paths())
}

// CleanName is a screen's name as a line writes it (mobile-screens.js
// cleanName, and no character that would put words around xbind's own):
// trimmed, at most 80 characters, no control, format (bidi, zero-width) or
// quotation characters. "" with why when it can't be one.
func CleanName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("a screen's name can't be empty")
	}
	if len([]rune(v)) > 80 {
		return "", errors.New("a screen's name is at most 80 characters")
	}
	for _, r := range v {
		switch {
		case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
			return "", errors.New("a screen's name has no control characters")
		case r == '"' || r == '“' || r == '”' || r == '„' || r == '«' || r == '»' || r == '`':
			return "", errors.New("a screen's name has no quotation marks")
		case isFormat(r):
			return "", errors.New("a screen's name has no invisible or direction characters")
		}
	}
	return v, nil
}

// isFormat: a Unicode format character (Cf) — bidi controls, zero-width
// joiners and spaces, the BOM, tags.
func isFormat(r rune) bool {
	switch {
	case r == 0xad, r >= 0x600 && r <= 0x605, r == 0x61c, r == 0x6dd, r == 0x70f,
		r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x2064,
		r >= 0x2066 && r <= 0x206f, r == 0xfeff, r >= 0xfff9 && r <= 0xfffb, r >= 0xe0000 && r <= 0xe007f:
		return true
	}
	return false
}

// ShownName is a stored screen's name as xbind writes it into a sentence:
// control and format characters out, at most 80 characters (a person's
// own words, cleaned like a name a line writes).
func ShownName(v string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(v) {
		if r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 || isFormat(r) || r == '“' || r == '”' {
			continue
		}
		if n++; n > 80 {
			break
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "(no name)"
	}
	return b.String()
}
