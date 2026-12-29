// tiff_scale.go — a scan's page made as large as it is asked for, row by row as
// it is unpacked (tiff_unpack.go), so that no more of it need be in memory.
package main

import "image"

// shrinker makes a picture from the rows of another one, given from the top
// down. A pixel is the mean of all it covers, each by how much of it is
// covered: the letters of a page that is made a fifth smaller keep even
// strokes, which they don't where a pixel is one of the page's or two
// (boxDownscale, which is faster: photos are larger than they are shown). It
// also makes a page longer: a fax may have half as many rows an inch as
// columns.
type shrinker struct {
	sw, sh, dw, dh int
	n              int // bytes of a pixel: 4, or 1 of a grey one
	out            *image.RGBA
	cols           []covered
	sum            []uint32 // the row at hand, made narrower
	acc            []uint64 // what the row being made has so far
	at             int      // how far down it is, in dh-ths of a row
	each           float64  // one part of all a pixel covers
}

// covered is what a pixel covers of a row: from a to b, in full between them,
// and so many dw-ths of the first and the last.
type covered struct {
	a, whole, b int
	first, last uint32
}

func newShrinker(sw, sh, dw, dh, n int) *shrinker {
	s := &shrinker{sw: sw, sh: sh, dw: dw, dh: dh, n: n, out: image.NewRGBA(image.Rect(0, 0, dw, dh)),
		cols: make([]covered, dw), sum: make([]uint32, dw*n), acc: make([]uint64, dw*n), each: 1 / (float64(sw) * float64(sh))}
	for i := range s.cols {
		from, to := i*sw, (i+1)*sw
		c := covered{a: from / dw, b: (to - 1) / dw}
		if c.whole = c.b; c.a == c.b {
			c.whole, c.first = c.a+1, uint32(sw)
		} else {
			c.first, c.last = uint32((c.a+1)*dw-from), uint32(to-c.b*dw)
		}
		s.cols[i] = c
	}
	return s
}

// take is given the next row.
func (s *shrinker) take(row []byte) {
	if s.at >= s.sh*s.dh {
		return
	}
	full := uint32(s.dw)
	if s.n == 1 {
		for i := range s.cols {
			c, v := &s.cols[i], uint32(0)
			for _, p := range row[c.a+1 : c.whole] {
				v += uint32(p)
			}
			s.sum[i] = v*full + uint32(row[c.a])*c.first + uint32(row[c.b])*c.last
		}
	} else {
		for i := range s.cols {
			c := &s.cols[i]
			var r, g, b, a uint32
			for p := row[4*c.a+4 : 4*c.whole]; len(p) >= 4; p = p[4:] {
				r, g, b, a = r+uint32(p[0]), g+uint32(p[1]), b+uint32(p[2]), a+uint32(p[3])
			}
			p, q, to := row[4*c.a:][:4], row[4*c.b:][:4], s.sum[4*i:][:4]
			to[0] = r*full + uint32(p[0])*c.first + uint32(q[0])*c.last
			to[1] = g*full + uint32(p[1])*c.first + uint32(q[1])*c.last
			to[2] = b*full + uint32(p[2])*c.first + uint32(q[2])*c.last
			to[3] = a*full + uint32(p[3])*c.first + uint32(q[3])*c.last
		}
	}
	for end := s.at + s.dh; s.at < end; {
		y := s.at / s.sh
		to := min(end, (y+1)*s.sh)
		k := uint64(to - s.at)
		for i, v := range s.sum {
			s.acc[i] += uint64(v) * k
		}
		if s.at = to; to == (y+1)*s.sh {
			s.put(s.out.Pix[y*s.out.Stride:][:4*s.dw])
		}
	}
}

func (s *shrinker) put(row []byte) {
	for i, v := range s.acc {
		p := uint8(float64(v)*s.each + 0.5)
		if s.n == 1 {
			o := row[4*i:][:4]
			o[0], o[1], o[2], o[3] = p, p, p, 0xFF
		} else {
			row[i] = p
		}
	}
	clear(s.acc)
}
