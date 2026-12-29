// tiff_unpack.go — the pixels of a scan's page (tiff_read.go): its strips, or
// tiles, unpacked row by row, and their samples made colours to look at. What
// unpacks are the libraries, but for faxes (tiff_fax.go).
package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"strings"

	"golang.org/x/image/tiff/lzw"
)

const (
	scanMaxJPEG = 100_000_000 // pixels of a strip that is a JPEG: those are held
	scanGone    = 0xD4        // what is missing of a page: grey, for it isn't paper
)

// How a strip is packed (tag 259).
const (
	packedNot  = 1
	packedRLE  = 2 // a fax's rows, each from the start of a byte
	packedG3   = 3
	packedG4   = 4
	packedLZW  = 5
	packedJPEG = 7
	packedZip  = 8
	packedZip2 = 32946 // (as it was called first)
	packedBits = 32773
)

// draw is the page as it is shown, as a picture of dw by dh.
func (p *scanPage) draw(ctx context.Context, dw, dh int) (*image.RGBA, error) {
	if p.err != nil {
		return nil, p.err
	}
	if p.turned >= 5 && p.turned <= 8 {
		dw, dh = dh, dw // made smaller as it is stored, then turned
	}
	n := 4
	if p.grey() && p.seen() == 0 {
		n = 1
	}
	s := newShrinker(p.w, p.h, dw, dh, n)
	if err := p.rows(ctx, n, s.take); err != nil {
		return nil, err
	}
	return orientRGBA(s.out, p.turned), nil
}

// rows gives the page's rows to put, n bytes a pixel: 1 of a grey one, else 4
// (premultiplied).
func (p *scanPage) rows(ctx context.Context, n int, put func(row []byte)) error {
	samples := p.samples // of a pixel, in what is unpacked
	if p.packed == packedJPEG && n == 4 && !p.apart {
		samples = 3 // (its colours are red, green and blue by then)
	}
	per, planes := samples, 1
	if p.apart {
		per, planes = 1, samples
	}
	across, down := p.across(), p.down()
	long := (p.tw*per*p.bits + 7) / 8 // a strip's row
	packed := make([]byte, planes*across*long)
	pixels := make([]byte, across*p.tw*samples) // the samples, a byte each
	if p.bits == 8 && planes == 1 {
		pixels = packed
	}
	row := make([]byte, p.w*n)
	paint := p.painter(n, samples)
	parts := make([]io.Reader, planes*across)
	some := false
	for y := range p.h {
		if y%p.th == 0 {
			for i := range parts {
				var err error
				if parts[i], err = p.part((i/across*down+y/p.th)*across+i%across, min(p.th, p.h-y)); err != nil {
					return err
				}
			}
		}
		if y&63 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		for i, r := range parts {
			b := packed[i*long:][:long]
			if r == nil {
				continue
			}
			if _, err := io.ReadFull(r, b); err != nil {
				parts[i] = nil
				continue
			}
			if some = true; p.differs {
				p.addUp(b, per)
			}
		}
		for k := range planes {
			if p.bits != 8 || planes > 1 {
				p.spread(pixels[k:], planes, packed[k*across*long:][:across*long])
			}
		}
		paint(row, pixels)
		for i, r := range parts {
			if at := i % across * p.tw * n; r == nil {
				for k := at; k < min(at+p.tw*n, len(row)); k++ {
					if row[k] = scanGone; k%4 == 3 && n == 4 {
						row[k] = 0xFF
					}
				}
			}
		}
		put(row)
	}
	if !some {
		return errDocBroken
	}
	return nil
}

// strip is a strip's or a tile's bytes (nil: it isn't in the file).
func (p *scanPage) strip(i int) []byte {
	if i >= len(p.from) || p.from[i] < 8 || p.from[i] >= len(p.s.data) {
		return nil
	}
	b := p.s.data[p.from[i]:]
	if len(p.from) == 1 && p.packed == packedNot { // (as long as its rows are: some say less)
		return b
	}
	if i < len(p.n) && p.n[i] > 0 && p.n[i] < len(b) { // (some don't say how long one is)
		b = b[:p.n[i]]
	}
	return b
}

// part unpacks a strip or a tile: it gives a row with each Read. nil: there
// is nothing to unpack.
func (p *scanPage) part(i, rows int) (io.Reader, error) {
	b := p.strip(i)
	if b == nil {
		return nil, nil
	}
	if p.packed != packedJPEG && p.one(266, 1) == 2 {
		b = reversed(b)
	}
	switch p.packed {
	case packedRLE, packedG3, packedG4:
		return &faxRows{in: b, wide: p.tw, kind: p.packed, mixed: p.one(292, 0)&1 != 0}, nil
	case packedLZW:
		return lzw.NewReader(bytes.NewReader(b), lzw.MSB, 8), nil
	case packedZip, packedZip2:
		if r, err := zlib.NewReader(bytes.NewReader(b)); err == nil {
			return r, nil
		}
		return nil, nil
	case packedBits:
		return &packBits{in: b}, nil
	case packedJPEG:
		return p.jpeg(b, rows)
	}
	return bytes.NewReader(b), nil
}

// packBits unpacks what Apple's PackBits packed.
type packBits struct {
	in   []byte
	n    int // bytes that are still to come of a run
	same bool
}

func (z *packBits) Read(b []byte) (n int, err error) {
	for n < len(b) && len(z.in) > 0 {
		if z.n == 0 {
			c := int8(z.in[0])
			z.in = z.in[1:]
			if z.n, z.same = int(c)+1, false; c < 0 {
				z.n, z.same = 1-int(c), true
			}
			if c == -128 {
				z.n = 0
			}
			continue
		}
		k := min(z.n, len(b)-n)
		if z.same {
			for i := range k {
				b[n+i] = z.in[0]
			}
			if k == z.n {
				z.in = z.in[1:]
			}
		} else {
			k = copy(b[n:n+k], z.in)
			z.in = z.in[k:]
		}
		n, z.n = n+k, z.n-k
	}
	if n < len(b) {
		err = io.EOF
	}
	return n, err
}

// jpegOf is a strip that is a JPEG, to be opened, and what it is. What all of
// them have in common stands in the directory (tag 347).
func (p *scanPage) jpegOf(b []byte) (open func() io.Reader, c image.Config, err error) {
	soi, mark := []byte{0xFF, 0xD8}, ""
	if !bytes.HasPrefix(b, soi) {
		return nil, c, errDocBroken
	}
	switch {
	case p.apart:
	case p.ink == inkRGB: // (as JFIF's, or the decoder makes another picture of the three colours, of 140 MB)
		mark = "\xFF\xE0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"
	case p.ink == inkCMYK: // (as Adobe's, or it knows no four)
		mark = "\xFF\xEE\x00\x0EAdobe\x00\x64\x00\x00\x00\x00\x00"
	}
	tables := bytes.TrimPrefix(p.bytes(347, 1<<20), soi)
	if end := bytes.LastIndex(tables, []byte{0xFF, 0xD9}); end >= 0 {
		tables = tables[:end]
	}
	open = func() io.Reader {
		return io.MultiReader(bytes.NewReader(soi), strings.NewReader(mark), bytes.NewReader(tables), bytes.NewReader(b[2:]))
	}
	c, err = jpeg.DecodeConfig(open())
	return open, c, jpegFault(err)
}

// jpegFault is what is wrong with a JPEG: it is of a kind that isn't decoded
// here, or broken.
func jpegFault(err error) error {
	if kind := jpeg.UnsupportedError(""); errors.As(err, &kind) {
		return errScanKind
	} else if err != nil {
		return errDocBroken
	}
	return nil
}

func (p *scanPage) jpeg(b []byte, rows int) (io.Reader, error) {
	open, c, err := p.jpegOf(b)
	switch {
	case err != nil:
	case c.Width < p.tw || c.Height > max(rows, p.th)+64:
		err = errDocBroken
	case c.Width*c.Height > scanMaxJPEG:
		err = errScanLarge
	}
	var m image.Image
	if err == nil {
		m, err = jpeg.Decode(open())
		err = jpegFault(err)
	}
	if err == errDocBroken {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if k, ok := m.(*image.CMYK); ok { // (which has Adobe's ink the other way round)
		for i, v := range k.Pix {
			k.Pix[i] = ^v
		}
	}
	return &jpegRows{m: m, row: image.NewRGBA(image.Rect(0, 0, p.tw, 1)), rgb: p.ink == inkRGB && !bytes.HasPrefix(b[2:], []byte("\xFF\xE0"))}, nil
}

// jpegRows gives a decoded strip's rows: a byte a pixel of a grey one, else
// red, green and blue.
type jpegRows struct {
	m   image.Image
	y   int
	row *image.RGBA
	rgb bool // its three parts are those, whatever the decoder takes them for (not so in one that is a whole JPEG file, which says itself what it has)
}

func (j *jpegRows) Read(b []byte) (int, error) {
	at := j.m.Bounds()
	if j.y >= at.Dy() {
		return 0, io.EOF
	}
	x, y := at.Min.X, at.Min.Y+j.y
	j.y++
	if m, ok := j.m.(*image.YCbCr); ok && j.rgb && len(b) == 3*j.row.Rect.Dx() {
		for i := 0; i < len(b); i += 3 {
			c := m.COffset(x+i/3, y)
			b[i], b[i+1], b[i+2] = m.Y[m.YOffset(x+i/3, y)], m.Cb[c], m.Cr[c]
		}
		return len(b), nil
	}
	draw.Draw(j.row, j.row.Rect, j.m, image.Pt(x, y), draw.Src)
	n := len(b) / j.row.Rect.Dx()
	for i, k := 0, 0; i < len(b); i, k = i+n, k+4 {
		copy(b[i:i+n], j.row.Pix[k:])
	}
	return len(b), nil
}

// addUp turns the differences in a strip's row into samples. per: how many
// there are from one pixel's to the next one's.
func (p *scanPage) addUp(b []byte, per int) {
	if p.bits == 8 {
		for i := per; i < len(b); i++ {
			b[i] += b[i-per]
		}
		return
	}
	for i := 2 * per; i+1 < len(b); i += 2 {
		p.s.order.PutUint16(b[i:], p.s.order.Uint16(b[i:])+p.s.order.Uint16(b[i-2*per:]))
	}
}

// spread gives each sample of a row a byte, every step-th of to: one of 16
// bits its upper half, one of fewer than 8 as it is.
func (p *scanPage) spread(to []byte, step int, b []byte) {
	switch n := 8 / p.bits; p.bits {
	case 8:
		for i, v := range b {
			to[i*step] = v
		}
	case 16:
		upper := 0
		if p.s.order == binary.LittleEndian {
			upper = 1
		}
		for i := range len(b) / 2 {
			to[i*step] = b[2*i+upper]
		}
	default:
		mask := byte(1)<<p.bits - 1
		for i := 0; i*step < len(to); i++ {
			to[i*step] = b[i/n] >> (8 - p.bits - i%n*p.bits) & mask
		}
	}
}

// palette are the colours a sample stands for: all reds, all greens, all
// blues. (Some programs write them as bytes.)
func (p *scanPage) palette() []int {
	c := p.ints(320, 3<<p.bits)
	if len(c) < 3<<p.bits {
		return nil
	}
	high := 0
	for _, v := range c {
		high = max(high, v)
	}
	if high > 0xFF {
		for i := range c {
			c[i] >>= 8
		}
	}
	return c
}

// seen is what the sample after a pixel's colours says: how much is seen of
// it, which they are multiplied by already (1) or not (2), or nothing of that
// (0).
func (p *scanPage) seen() int {
	if p.grey() && p.samples > 1 || p.samples > 3 && (p.packed != packedJPEG || p.apart) {
		return p.one(338, 0)
	}
	return 0
}

// painter makes a row to look at (n bytes a pixel) of a row of samples.
func (p *scanPage) painter(n, samples int) func(row, px []byte) {
	var shade [256]byte // of a grey one
	for i, most := 0, 1<<min(p.bits, 8)-1; i <= most; i++ {
		if shade[i] = byte(i * 0xFF / most); p.ink == inkIsMore {
			shade[i] = ^shade[i]
		}
	}
	if n == 1 {
		return func(row, px []byte) {
			for i := range row {
				row[i] = shade[px[i*samples]]
			}
		}
	}
	switch {
	case p.ink == inkPalette:
		c, all := p.palette(), 1<<p.bits
		return func(row, px []byte) {
			for i := range len(row) / 4 {
				v := int(px[i*samples])
				copy(row[4*i:], []byte{byte(c[v]), byte(c[all+v]), byte(c[2*all+v]), 0xFF})
			}
		}
	case p.ink == inkCMYK && samples > 3:
		return func(row, px []byte) {
			for i := range len(row) / 4 {
				q, o := px[i*samples:][:4], row[4*i:][:4]
				for k := range 3 {
					o[k] = byte((255 - int(q[k])) * (255 - int(q[3])) / 255)
				}
				o[3] = 0xFF
			}
		}
	}
	seen, at := p.seen(), 3
	if p.grey() {
		at = 1
	}
	return func(row, px []byte) {
		for i := range len(row) / 4 {
			q, o := px[i*samples:], row[4*i:][:4]
			if o[3] = 0xFF; at == 1 {
				o[0] = shade[q[0]]
				o[1], o[2] = o[0], o[0]
			} else {
				o[0], o[1], o[2] = q[0], q[1], q[2]
			}
			switch seen {
			case 1:
				a := q[at]
				o[0], o[1], o[2], o[3] = min(o[0], a), min(o[1], a), min(o[2], a), a
			case 2:
				a := int(q[at])
				o[0], o[1], o[2], o[3] = byte(int(o[0])*a/255), byte(int(o[1])*a/255), byte(int(o[2])*a/255), q[at]
			}
		}
	}
}
