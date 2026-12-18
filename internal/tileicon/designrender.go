package tileicon

// designrender.go — the profile's render checks (renderChecks): coverage,
// distinct and notALetter, read from xbind's own drawing of the icon —
// the 16 and 32 px pictures it serves, made from its 512 px master — not
// from another renderer's. A pixel is the tone when its colour is nearer
// the plate's tone than the plate (squared RGB distance).
//
// They apply to an icon.svg that passes every static rule (as in the
// designer's reference: an icon that breaks one is fixed first), and to an
// icon.png, whose shapes xbind can't read: its plate is taken to be the
// plate colour nearest its corner pixel, which is always the plate's
// margin.

import (
	"image"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Mask is a 16 px silhouette: bit y*16+x is set where the pixel is the
// tone.
type Mask [4]uint64

func (m *Mask) set(x, y int) { i := y*maskSide + x; m[i/64] |= 1 << (i % 64) }

// Diff is how many of the 256 pixels differ.
func (m Mask) Diff(o Mask) int {
	n := 0
	for i := range m {
		n += bits.OnesCount64(m[i] ^ o[i])
	}
	return n
}

// Look is what the render checks read from an icon's drawing.
type Look struct {
	Plate string // the plate's hex, upper case
	Mask  Mask   // at 16 px
	Tone  int    // tone pixels at 32 px, of 1024
}

func rgbOf(s string) [3]int {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

func dist2(a, b [3]int) int {
	d0, d1, d2 := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return d0*d0 + d1*d1 + d2*d2
}

// straight is pixel (x, y) of a premultiplied picture as straight RGB.
func straight(img *image.RGBA, x, y int) [3]int {
	o := img.PixOffset(x, y)
	p := img.Pix[o : o+4]
	a := int(p[3])
	if a == 0 {
		return [3]int{}
	}
	if a == 255 {
		return [3]int{int(p[0]), int(p[1]), int(p[2])}
	}
	return [3]int{int(p[0]) * 255 / a, int(p[1]) * 255 / a, int(p[2]) * 255 / a}
}

// lookSide is the drawing the render checks read: the 512 px picture
// xbind makes every size from.
const lookSide = 512

// lookOf reads an icon's 512 px drawing on plate in tone (one of the
// plate's): its 16 px mask and its tone pixels at 32 px. Each pixel is the drawing's average over the
// square it covers, read one drawing pixel (1/512 of the plate) higher —
// the tie rule: a pixel a 45 degree edge on the even grid halves is
// exactly as near the tone as the plate, which the profile's words leave
// to the renderer (the reference's renderer settles each its own way, and
// a pair of the designer's icons sits at its bound by them); read so, the
// half under a shape's lower edge is the tone and the half under its
// upper edge the plate, every time, and the designer's set keeps every
// verdict of the reference (TestDesignGoodIcons, TestDesignBadCases).
func lookOf(img *image.RGBA, plate, tone string) *Look {
	pl := Design.PlateOf(plate)
	if pl == nil || !pl.Allows(tone) || img.Bounds().Dx() != lookSide || img.Bounds().Dy() != lookSide {
		return nil
	}
	pc, tc := rgbOf(pl.Hex), rgbOf(tone)
	l := &Look{Plate: strings.ToUpper(pl.Hex)}
	read(img, maskSide, pc, tc, func(x, y int) { l.Mask.set(x, y) })
	read(img, coverageSide, pc, tc, func(int, int) { l.Tone++ })
	return l
}

// read classifies the side x side cells of a lookSide picture, calling
// tone for each that is the tone.
func read(img *image.RGBA, side int, pc, tc [3]int, tone func(x, y int)) {
	k := lookSide / side
	for y := range side {
		for x := range side {
			var sum [3]int
			for yy := y*k - 1; yy < y*k+k-1; yy++ { // read one drawing pixel higher: the tie rule (lookOf)
				for xx := x * k; xx < x*k+k; xx++ {
					c := straight(img, xx, max(yy, 0))
					sum[0], sum[1], sum[2] = sum[0]+c[0], sum[1]+c[1], sum[2]+c[2]
				}
			}
			c := [3]int{sum[0] / (k * k), sum[1] / (k * k), sum[2] / (k * k)}
			if dist2(c, tc) < dist2(c, pc) {
				tone(x, y)
			}
		}
	}
}

// nearestPlate is an icon.png's plate and tone: the plate whose colour is
// nearest its corner pixel (the plate's margin), and of that plate's
// tones the one most of its pixels are nearer to than to the plate.
func nearestPlate(img *image.RGBA) (string, string) {
	c := straight(img, 0, 0)
	var best *Plate
	bd := -1
	for i := range Design.Plates {
		if d := dist2(c, rgbOf(Design.Plates[i].Hex)); bd < 0 || d < bd {
			best, bd = &Design.Plates[i], d
		}
	}
	if best == nil || len(best.Tones) == 0 {
		return "", ""
	}
	tone, most := best.Tones[0].Hex, -1
	pc := rgbOf(best.Hex)
	for _, t := range best.Tones {
		tc, n := rgbOf(t.Hex), 0
		read(img, coverageSide, pc, tc, func(int, int) { n++ })
		if n > most {
			tone, most = t.Hex, n
		}
	}
	return strings.ToUpper(best.Hex), strings.ToUpper(tone)
}

var glyphMasks = sync.OnceValue(func() map[string]Mask {
	out := make(map[string]Mask, len(DesignAlphabet.Glyphs))
	for c, d := range DesignAlphabet.Glyphs {
		out[c] = glyphMask(d)
	}
	return out
})

// glyphMask is a fallback glyph's 16 px mask, read from its path data:
// every glyph is cells of 4 units on even numbers, so every edge is on a
// whole pixel at 16 px and a pixel is the tone exactly when a cell covers
// it (TestGlyphMasksAreTheDrawing holds this to the drawing).
func glyphMask(d string) Mask {
	var m Mask
	subs, _ := pathSubpaths(d)
	for _, s := range subs {
		b := bboxOf(s)
		for y := b.y0 / 2; y < b.y1/2; y++ {
			for x := b.x0 / 2; x < b.x1/2; x++ {
				m.set(x, y)
			}
		}
	}
	return m
}

// renderFindings are the checks one icon's drawing answers alone:
// coverage and notALetter.
func renderFindings(l *Look) []DesignFinding {
	var out []DesignFinding
	all := coverageSide * coverageSide
	if l.Tone*100 < coverageMinPct*all || l.Tone*100 > coverageMaxPct*all {
		out = append(out, designFinding("coverage", 0, "the pictogram covers %.0f%% of the plate", float64(l.Tone)*100/float64(all)))
	}
	gm := glyphMasks()
	keys := make([]string, 0, len(gm))
	for k := range gm {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	bestN, bestK := -1, ""
	for _, k := range keys {
		if n := l.Mask.Diff(gm[k]); bestN < 0 || n < bestN {
			bestN, bestK = n, k
		}
	}
	if bestN < letterAtLeast {
		out = append(out, designFinding("notALetter", 0, "%d pixels from the fallback's %s", bestN, bestK))
	}
	return out
}

// Neighbour is another tile's icon, as distinct compares it.
type Neighbour struct {
	Tile string
	Tag  string // its icon's tag
	Look *Look
}

// Near is how far an icon is from a neighbour at 16 px, and how far it
// must be.
type Near struct {
	Tile   string `json:"tile"`
	Tag    string `json:"tag"`
	Pixels int    `json:"pixels"`
	Need   int    `json:"need"`
	Plate  string `json:"plate"`
}

// Distinct compares me with its neighbours (and nothing else: a check is
// about the icon being checked): the neighbours nearest first, and the
// finding when the one nearest its bound is inside it.
func Distinct(me *Look, others []Neighbour) ([]Near, *DesignFinding) {
	var out []Near
	for _, o := range others {
		if o.Look == nil {
			continue
		}
		need := distinctAny
		if o.Look.Plate == me.Plate {
			need = distinctSame
		}
		out = append(out, Near{Tile: o.Tile, Tag: o.Tag, Pixels: me.Mask.Diff(o.Look.Mask), Need: need, Plate: o.Look.Plate})
	}
	var f *DesignFinding
	if len(out) > 0 {
		best := out[0]
		for _, n := range out[1:] {
			if n.Pixels-n.Need < best.Pixels-best.Need {
				best = n
			}
		}
		if best.Pixels < best.Need {
			x := designFinding("distinct", 0, "%d pixels from %s, needs %d", best.Pixels, best.Tile, best.Need)
			f = &x
		}
	}
	slices.SortStableFunc(out, func(a, b Near) int { return a.Pixels - b.Pixels })
	return out, f
}

// String is the mask as 16 lines of # and . (tests, and a person
// debugging one).
func (m Mask) String() string {
	var b strings.Builder
	for y := range maskSide {
		for x := range maskSide {
			i := y*maskSide + x
			if m[i/64]>>(i%64)&1 == 1 {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// DesignFindings are what the design profile says of a tile's icon from
// its file and its drawing alone (no neighbour): an icon.svg's static
// findings, and when it has none — or for an icon.png — the render checks
// coverage and notALetter. icon is the icon made (nil: not drawn).
func DesignFindings(st State, icon *Icon) []DesignFinding {
	out := slices.Clone(st.Design)
	if len(out) == 0 && icon != nil && icon.Look != nil {
		out = append(out, renderFindings(icon.Look)...)
	}
	return out
}
