package tileicon

// small.go — a tile's icon as a phone's notification carries it (D438,
// native/spec/push.md §2.4): 64 px, a palette, small enough to travel inside
// a sealed push beside its text. It is made from the PNG xbind encoded
// itself (scale.go), never from the tile's file.

import (
	"bytes"
	"cmp"
	"image"
	"image/color"
	"image/png"
	"slices"
)

const (
	// SmallSide is its side, in pixels.
	SmallSide = 64
	// SmallMax is the most bytes it may have. A drawn icon takes 0.3 to
	// 0.9 KB; a photograph finds no palette that small and has none.
	SmallMax = 900
)

// smallPalettes are the palettes tried, the most colours first.
var smallPalettes = []int{64, 32, 16, 8}

// Small is the icon at SmallSide in a palette, at most SmallMax bytes; nil:
// it can't be made that small. Made once, when first asked for.
func (i *Icon) Small() []byte {
	i.smallOnce.Do(func() { i.small = smallPNG(i.PNG[SmallSide]) })
	return i.small
}

// smallPNG is one of xbind's own PNGs in the largest palette that keeps it
// within SmallMax; nil: none does.
func smallPNG(own []byte) []byte {
	img, err := png.Decode(bytes.NewReader(own))
	if err != nil {
		return nil
	}
	px := make([]color.NRGBA, 0, SmallSide*SmallSide)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A == 0 {
				c = color.NRGBA{}
			}
			px = append(px, c)
		}
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	for _, n := range smallPalettes {
		pal, of := quantize(px, n)
		out := image.NewPaletted(image.Rect(0, 0, b.Dx(), b.Dy()), pal)
		for i, c := range px {
			out.Pix[i] = of[c]
		}
		var buf bytes.Buffer
		if err := enc.Encode(&buf, out); err != nil {
			return nil
		}
		if buf.Len() <= SmallMax {
			return buf.Bytes()
		}
	}
	return nil
}

// tone is a colour and how many pixels have it.
type tone struct {
	c color.NRGBA
	n int
}

func channel(c color.NRGBA, k int) int { return int([4]uint8{c.R, c.G, c.B, c.A}[k]) }

// quantize is a palette of at most n colours for px and each colour's place
// in it: the median cut — the box of colours with the most spread times
// pixels is cut at its middle until there are n, each the average of its
// own. The same pixels give the same palette.
func quantize(px []color.NRGBA, n int) (color.Palette, map[color.NRGBA]uint8) {
	count := map[color.NRGBA]int{}
	for _, c := range px {
		count[c]++
	}
	all := make([]tone, 0, len(count))
	for c, k := range count {
		all = append(all, tone{c, k})
	}
	slices.SortFunc(all, func(a, b tone) int { return cmpColor(a.c, b.c) })
	boxes := [][]tone{all}
	for len(boxes) < n {
		at, by, most := -1, 0, 0
		for i, box := range boxes {
			if k, spread, weight := widest(box); spread*weight > most {
				at, by, most = i, k, spread*weight
			}
		}
		if at < 0 {
			break // every box is one colour
		}
		box := boxes[at]
		slices.SortStableFunc(box, func(a, b tone) int { return channel(a.c, by) - channel(b.c, by) })
		half, sum, cut := 0, 0, 1
		for _, t := range box {
			half += t.n
		}
		for i, t := range box[:len(box)-1] {
			if sum += t.n; 2*sum >= half {
				cut = i + 1
				break
			}
			cut = i + 1
		}
		boxes[at] = box[:cut:cut]
		boxes = append(boxes, box[cut:])
	}
	pal, of := make(color.Palette, len(boxes)), make(map[color.NRGBA]uint8, len(all))
	for i, box := range boxes {
		pal[i] = average(box)
		for _, t := range box {
			of[t.c] = uint8(i)
		}
	}
	return pal, of
}

func cmpColor(a, b color.NRGBA) int {
	return cmp.Or(cmp.Compare(a.A, b.A), cmp.Compare(a.R, b.R), cmp.Compare(a.G, b.G), cmp.Compare(a.B, b.B))
}

// widest is the channel box's colours are spread over most, how far, and
// how many pixels it has.
func widest(box []tone) (k, spread, pixels int) {
	lo, hi := [4]int{255, 255, 255, 255}, [4]int{}
	for _, t := range box {
		pixels += t.n
		for j := range 4 {
			lo[j], hi[j] = min(lo[j], channel(t.c, j)), max(hi[j], channel(t.c, j))
		}
	}
	for j := range 4 {
		if hi[j]-lo[j] > spread {
			k, spread = j, hi[j]-lo[j]
		}
	}
	return k, spread, pixels
}

// average is a box's colour: each colour by its pixels and, so that what is
// nearly transparent lends little of its own, by its alpha.
func average(box []tone) color.NRGBA {
	var r, g, b, a, solid, n int
	for _, t := range box {
		w := t.n * int(t.c.A)
		r, g, b = r+w*int(t.c.R), g+w*int(t.c.G), b+w*int(t.c.B)
		solid, a, n = solid+w, a+w, n+t.n
	}
	if solid == 0 {
		return color.NRGBA{}
	}
	at := func(v, of int) uint8 { return uint8((v + of/2) / of) }
	return color.NRGBA{at(r, solid), at(g, solid), at(b, solid), at(a, n)}
}
