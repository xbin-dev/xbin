package picture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // registers the decoder
	"image/jpeg"
	"image/png"
	"io"
	"slices"
	"time"
)

// Widths are the widths a copy is made at: what is asked for goes up to the
// next of them, so that the boxes of many screens share a few copies.
var Widths = []int{64, 128, 256, 512, 1024, 2048}

// Width is the width a copy is made at for one that asked for w pixels.
func Width(w int) int {
	i, _ := slices.BinarySearch(Widths, w)
	return Widths[min(i, len(Widths)-1)]
}

const (
	// Quality is a copy's as JPEG: half to a third of quality 90's bytes, and
	// words in a screenshot are read at it.
	Quality = 70

	smallAsIs = 32 << 10  // a picture narrow enough already is sent as it is up to this
	unscaled  = 256 << 10 // one that can't be scaled up to this, and no further

	// What a header may ask for: the largest screens (8K at 8 bits a colour)
	// and phones' photos (48 Mpx) are under all three. maxMemory is of the
	// pixels, as they are decoded and as the copy holds them.
	maxSide   = 1<<16 - 1
	maxPixels = 50_000_000
	maxMemory = 144 << 20

	readPiece = 512 // bytes a decoder is given at a time: it is stopped between two
)

// decodeTime is how long one picture may take: its bytes can ask for hours
// within its pixels (a progressive JPEG's scans).
var decodeTime = 10 * time.Second

// ErrNoCopy is a picture no smaller copy is made of, and that is too heavy
// to be sent in its place.
var ErrNoCopy = errors.New("no smaller copy can be made of this picture")

// ErrTooLong, with ErrNoCopy: it was given up after decodeTime, which a busy
// machine can be the reason of.
var ErrTooLong = errors.New("making one takes too long")

// ErrNotPicture: none of the four types.
var ErrNotPicture = errors.New("not a PNG, JPEG, GIF or WebP")

// Copy is a copy of picture src at most Width(w) wide, its height in
// proportion, never enlarged: JPEG where every pixel is opaque, else PNG; a
// GIF's is of its first frame. It is src itself where that is narrow enough
// and light, or lighter than its copy, and where none can be made of it
// (WebP, more pixels than are decoded here, a broken file) and it is no
// heavier than 256 KiB; else the error is ErrNoCopy, or ctx's.
func Copy(ctx context.Context, src []byte, w int) ([]byte, error) {
	t, ok := Sniff(src)
	if !ok {
		return nil, ErrNotPicture
	}
	w = Width(w)
	narrow := t.W > 0 && t.W <= w
	if narrow && len(src) <= smallAsIs {
		return src, nil
	}
	out, err := scaled(ctx, src, t.Mime, w)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil && len(src) <= unscaled:
		return src, nil
	case err != nil:
		return nil, fmt.Errorf("%w (%w), and at %d KB it is too heavy to be sent in its place", ErrNoCopy, err, len(src)>>10)
	case narrow && len(out) >= len(src):
		return src, nil
	}
	return out, nil
}

func scaled(ctx context.Context, src []byte, mime string, w int) ([]byte, error) {
	if mime == WebP {
		return nil, errors.New("WebP isn't decoded here")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("it is broken: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("it is broken: %d × %d pixels", cfg.Width, cfg.Height)
	}
	// what is shown: a GIF's first frame may cover a part of its canvas
	sw, sh, orient := cfg.Width, cfg.Height, 1
	if mime == JPEG {
		orient = readJPEG(src).orient
	}
	dw, dh := fit(sw, sh, orient, w)
	if !affordable(cfg, bytesPerPixel(src, mime, cfg), orient, dw, dh) {
		return nil, fmt.Errorf("%d × %d pixels are more than are decoded here", sw, sh)
	}
	ctx, done := context.WithTimeout(ctx, decodeTime)
	defer done()
	img, _, err := image.Decode(&stoppable{ctx: ctx, r: bytes.NewReader(src)})
	if ctx.Err() != nil {
		return nil, ErrTooLong
	}
	if err != nil {
		return nil, fmt.Errorf("it is broken: %w", err)
	}
	dst, opaque, err := shrink(ctx, img, sw, sh, dw, dh)
	if err != nil {
		return nil, ErrTooLong
	}
	dst = turn(dst, orient)
	var out bytes.Buffer
	if to := (&stoppable{ctx: ctx, w: &out}); opaque {
		err = jpeg.Encode(to, dst, &jpeg.Options{Quality: Quality})
	} else {
		err = png.Encode(to, dst)
	}
	if ctx.Err() != nil {
		return nil, ErrTooLong
	}
	return out.Bytes(), err
}

// affordable holds a picture, from its header alone, to maxSide, maxPixels
// and, with its copy of dw × dh pixels, maxMemory.
func affordable(cfg image.Config, perPixel float64, orient, dw, dh int) bool {
	px, out := float64(cfg.Width)*float64(cfg.Height), 4*float64(dw)*float64(dh)
	if orient > 1 { // turned into a second one
		out *= 2
	}
	return max(cfg.Width, cfg.Height) <= maxSide && px <= maxPixels && px*perPixel+out <= maxMemory
}

// fit is what a stored picture of sw × sh pixels, shown as orient says, is
// scaled to, so that it is shown at most w wide.
func fit(sw, sh, orient, w int) (dw, dh int) {
	if orient >= 5 {
		sw, sh = sh, sw
	}
	dw, dh = sw, sh
	if dw > w {
		dw, dh = w, max(1, int((int64(sh)*int64(w)+int64(sw)/2)/int64(sw)))
	}
	if orient >= 5 {
		dw, dh = dh, dw
	}
	return dw, dh
}

// stoppable is a reader and a writer that end with their context: a decoder
// does most of its work on what it last read, so it is given little at once.
type stoppable struct {
	ctx context.Context
	r   io.Reader
	w   io.Writer
}

func (s *stoppable) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.r.Read(p[:min(len(p), readPiece)])
}

func (s *stoppable) Write(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.w.Write(p)
}

// bytesPerPixel is what decoding takes for each pixel, from the header.
func bytesPerPixel(src []byte, mime string, cfg image.Config) float64 {
	if mime == JPEG {
		j := readJPEG(src)
		n := j.planes
		if n == 0 {
			n, j.progressive, j.twice = 4, true, true
		}
		all := n
		if j.progressive {
			all += 4 * n // the coefficients of all its scans, 4 bytes each
		}
		if j.twice || bytes.Contains(src, []byte("Adobe")) { // (an Adobe segment may say RGB, wherever it is)
			all += 4
		}
		return all
	}
	n := 8.0
	if _, ok := cfg.ColorModel.(color.Palette); ok {
		n = 1
	} else {
		switch cfg.ColorModel {
		case color.GrayModel:
			n = 1
		case color.Gray16Model:
			n = 2
		case color.RGBAModel, color.NRGBAModel:
			n = 4
		}
	}
	if mime == PNG && len(src) > 28 && src[28] != 0 {
		n *= 2 // interlaced: its passes, then the picture
	}
	return n
}

// shrink scales a picture of sw × sh pixels, of which src may cover a part,
// to dw × dh: each pixel is the average of those it stands for,
// premultiplied, so what is transparent lends no colour. One row at a time
// is converted: no second copy at full size. opaque: every pixel of the
// picture is.
func shrink(ctx context.Context, src image.Image, sw, sh, dw, dh int) (dst *image.RGBA, opaque bool, err error) {
	dst = image.NewRGBA(image.Rect(0, 0, dw, dh))
	col := make([]int, sw)   // a column of the picture → 4 × its column in dst
	count := make([]int, dw) // how many columns each of dst's stands for
	for x := range sw {
		c := x * dw / sw
		col[x] = 4 * c
		count[c]++
	}
	sums := make([]uint32, 4*dw) // 255 × maxPixels / 64 is under 2³²
	row := image.NewRGBA(image.Rect(0, 0, sw, 1))
	full := src.Bounds() == image.Rect(0, 0, sw, sh)
	opaque = true
	flush := func(y, rows int) {
		out := dst.Pix[y*dst.Stride:]
		for x, c := range count {
			n := uint32(c * rows)
			opaque = opaque && sums[4*x+3] == 255*n
			for k := 4 * x; k < 4*x+4; k++ {
				out[k] = uint8((sums[k] + n/2) / n)
				sums[k] = 0
			}
		}
	}
	at, rows := 0, 0
	for y := range sh {
		if y%64 == 0 && ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if to := y * dh / sh; to != at {
			flush(at, rows)
			at, rows = to, 0
		}
		if !full {
			clear(row.Pix)
		}
		draw.Draw(row, row.Rect, src, image.Pt(0, y), draw.Src)
		for x, c := range col {
			p, s := row.Pix[4*x:4*x+4:4*x+4], sums[c:c+4:c+4]
			s[0] += uint32(p[0])
			s[1] += uint32(p[1])
			s[2] += uint32(p[2])
			s[3] += uint32(p[3])
		}
		rows++
	}
	flush(at, rows)
	return dst, opaque, nil
}

// turn is a stored picture as EXIF orientation o shows it.
func turn(m *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return m
	}
	mw, mh := m.Rect.Dx(), m.Rect.Dy()
	w, h := mw, mh
	if o >= 5 {
		w, h = mh, mw
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			sx, sy := x, y
			if o >= 5 {
				sx, sy = y, x
			}
			if o == 2 || o == 3 || o == 7 || o == 8 {
				sx = mw - 1 - sx
			}
			if o == 3 || o == 4 || o == 6 || o == 7 {
				sy = mh - 1 - sy
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], m.Pix[m.PixOffset(sx, sy):])
		}
	}
	return out
}
