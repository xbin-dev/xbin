package tileicon

// scale.go — xbind's own pixels: a square premultiplied RGBA picture is
// resampled to each served size (area averaging down, bilinear up, in
// premultiplied space so transparent pixels lend no colour to their
// neighbours) and encoded by Go's PNG encoder. What a client receives is
// this encoder's output and nothing of the tile's file.

import (
	"bytes"
	"image"
	"image/png"
	"math"
)

// contrib is one output column's (or row's) source span and weights.
type contrib struct {
	start int
	w     []float32
}

// weights maps n output samples onto src source samples.
func weights(src, n int) []contrib {
	out := make([]contrib, n)
	scale := float64(src) / float64(n)
	if scale >= 1 { // down: each output sample averages the source span it covers
		for i := range out {
			lo, hi := float64(i)*scale, float64(i+1)*scale
			s, e := int(math.Floor(lo)), min(int(math.Ceil(hi)), src)
			w := make([]float32, e-s)
			for j := s; j < e; j++ {
				w[j-s] = float32((math.Min(hi, float64(j+1)) - math.Max(lo, float64(j))) / scale)
			}
			out[i] = contrib{start: s, w: w}
		}
		return out
	}
	for i := range out { // up: bilinear between the two nearest source samples
		c := (float64(i)+0.5)*scale - 0.5
		s := int(math.Floor(c))
		f := float32(c - float64(s))
		switch {
		case s < 0:
			out[i] = contrib{start: 0, w: []float32{1}}
		case s >= src-1:
			out[i] = contrib{start: src - 1, w: []float32{1}}
		default:
			out[i] = contrib{start: s, w: []float32{1 - f, f}}
		}
	}
	return out
}

// resize resamples a square premultiplied picture to n×n.
func resize(src *image.RGBA, n int) *image.RGBA {
	side := src.Bounds().Dx()
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	if side == n {
		copy(dst.Pix, src.Pix)
		return dst
	}
	cw := weights(side, n)
	// horizontal pass: side rows of n samples, in float
	tmp := make([]float32, side*n*4)
	for y := 0; y < side; y++ {
		row := src.Pix[y*src.Stride:]
		for x, c := range cw {
			var r, g, b, a float32
			for k, w := range c.w {
				p := row[(c.start+k)*4:]
				r += w * float32(p[0])
				g += w * float32(p[1])
				b += w * float32(p[2])
				a += w * float32(p[3])
			}
			o := (y*n + x) * 4
			tmp[o], tmp[o+1], tmp[o+2], tmp[o+3] = r, g, b, a
		}
	}
	// vertical pass into bytes
	for y, c := range cw {
		for x := 0; x < n; x++ {
			var r, g, b, a float32
			for k, w := range c.w {
				o := ((c.start+k)*n + x) * 4
				r += w * tmp[o]
				g += w * tmp[o+1]
				b += w * tmp[o+2]
				a += w * tmp[o+3]
			}
			ab := clampByte(a)
			p := dst.Pix[y*dst.Stride+x*4:]
			p[0], p[1], p[2], p[3] = min(clampByte(r), ab), min(clampByte(g), ab), min(clampByte(b), ab), ab
		}
	}
	return dst
}

func clampByte(v float32) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v + 0.5)
}

// encodePNG is Go's encoder (default compression: icons are small, and
// the best level costs five times the time for a few bytes); deterministic for
// the same pixels, so a tag names one set of bytes.
func encodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
