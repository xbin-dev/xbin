package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"maps"
	"slices"
	"testing"
)

// A TIFF as its pages (tiff_read.go, tiff_fax.go), and GET /pages and /page
// for one.

// tiffDir is a directory to be written: tags with whole numbers (an int,
// []int), a ratio ([2]int) or bytes, and its strips (tiles, where it has the
// size of one).
type tiffDir struct {
	tags   map[int]any
	strips [][]byte
}

type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

func tiffOf(o byteOrder, dirs ...tiffDir) []byte {
	b := []byte("II*\x00\x00\x00\x00\x00")
	if o == byteOrder(binary.BigEndian) {
		copy(b, "MM\x00*")
	}
	link := 4 // where the next directory's place is to be written
	for _, d := range dirs {
		tags, where, how := maps.Clone(d.tags), 273, 279
		if tags[322] != nil {
			where, how = 324, 325
		}
		var from, long []int
		for _, s := range d.strips {
			from, long = append(from, len(b)), append(long, len(s))
			b = append(b, s...)
		}
		tags[where], tags[how] = from, long
		dir := o.AppendUint16(nil, uint16(len(tags)))
		for _, tag := range slices.Sorted(maps.Keys(tags)) {
			kind, n := 4, 1
			var v []byte
			switch x := tags[tag].(type) {
			case int:
				v = o.AppendUint32(nil, uint32(x))
			case []int:
				n = len(x)
				for _, i := range x {
					v = o.AppendUint32(v, uint32(i))
				}
			case [2]int:
				kind, v = 5, o.AppendUint32(o.AppendUint32(nil, uint32(x[0])), uint32(x[1]))
			case []byte:
				kind, n, v = 7, len(x), x
			}
			dir = o.AppendUint32(o.AppendUint16(o.AppendUint16(dir, uint16(tag)), uint16(kind)), uint32(n))
			if len(v) > 4 {
				dir, b = o.AppendUint32(dir, uint32(len(b))), append(b, v...)
			} else {
				dir = append(dir, append(v, 0, 0, 0, 0)[:4]...)
			}
		}
		o.PutUint32(b[link:], uint32(len(b)))
		b = append(b, dir...)
		link, b = len(b), append(b, 0, 0, 0, 0)
	}
	return b
}

// drawnWhole is a page of a TIFF as large as it is stored.
func drawnWhole(t *testing.T, data []byte, n int) *image.RGBA {
	t.Helper()
	s, err := openScan(data)
	if err != nil {
		t.Fatal(err)
	}
	p := s.pages[n-1]
	m, err := p.draw(context.Background(), p.w, p.h)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func unbase64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// One picture as libtiff and ImageMagick pack it for a fax, in each of its
// ways, with black as 0 and as 1: rows with every length of run, and slanted
// stripes that come and go.
func TestScanFaxes(t *testing.T) {
	const w, h = 1900, 24
	lengths := []int{0, 1, 2, 3, 5, 8, 60, 63, 64, 65, 127, 128, 700, 1728, 1792}
	var black [h][w]bool
	for y := range h {
		for x := range w {
			stripe := (x*3 + y*5) / 160
			black[y][x] = y >= 12 && stripe%3 == 0 && (stripe*7+y)%11 != 0
		}
		for x, k := 0, 0; x < w && y < 12; k++ {
			for range lengths[(y*7+k*k*3+k)%len(lengths)] {
				if x < w {
					black[y][x] = (k%2 == 0) == (y%3 == 0)
				}
				x++
			}
		}
	}
	wrong := func(m *image.RGBA) (rows []int) {
		for y := range h {
			for x := range w {
				if (m.RGBAAt(x, y).R == 0) != black[y][x] {
					rows = append(rows, y)
					break
				}
			}
		}
		return rows
	}
	marked := "SUkqAKQCAAAAATUwEGgo2AABNQZ5GoFhoBaBSAABNQEBvAHg2gABSwPBnmBYmgQAATUDKG7hkBtAATUXY5zAlAWbNAOYZYABZ0tSNQJQFmaWnA9GgZAbggABNT2a2BkBvscC2DQAATUMkGeRrDibNQLNmgqWB2BrAAGAZ3tmgHhuzpYM7SLAATUDwZ02CAABNdLTgejQMgN0sGdthYABEwWwhKB4bRKB4bRKB4bRKB4bRKB4bRKB4bRKB4bRKB4bRKB4bRKB4bQAARsDw2yQFsKSAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2OAABAwPDbJAPDbJAWwpIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bcAAQIDw2iUDw2iUDw2iUFsISgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG1gAFIB4bZIB4bZIB4bZIB4bZIC2FJAPDbJAPDbJAPDbJAPDbJAPDbJAPDb4ABVgeG2SAeG2SAeG2SAeG2SAeG2SAthSQDw2yQDw2yQDw2yQDw2yQDw25gAVAHhtEoHhtEoHhtEoHhtEoHhtEoHhtEoLYQlA8NolA8NolA8NolA8No4AEGB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIC2FJAPDbJAPDbJAPDbQABEAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAthSQDw2yQDw2wwARgHhtEoHhtEoHhtEoHhtEoHhtEoHhtEoHhtEoHhtEoHhtEoLYQlA8NrUAE1A8CwkA8NskA8NskA8NskA8NskA8NskA8NskA8NskA8NskA8NskBbC1AAAdQWwpIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4LQAA0AAAEDAAEAAABsBwAAAQEDAAEAAAAYAAAAAwEDAAEAAAADAAAABgEDAAEAAAABAAAAEQEEAAEAAAAIAAAAEgEDAAEAAAABAAAAFgEDAAEAAABjAAAAFwEEAAEAAACbAgAAGgEFAAEAAABGAwAAGwEFAAEAAABOAwAAHAEDAAEAAAABAAAAJAEEAAEAAAAEAAAAKAEDAAEAAAACAAAAAAAAAMwAAAABAAAAYgAAAAEAAAA="
	for name, file := range map[string]string{
		"Group 4, black is 0":                                  "SUkqAIABAAAmpkBBoLkGeRqQLDQgWgUjWIkCqUSlgeDOZgWFNAgbk1AyhuXDIDakXY5OZAlAWbNBiJaAVGRqBKAsOZS0XA9E0DIDeTUzs1jgZAbnY4FsGiIkMgFKRqYcibNSBZs0IqXBkGdzbNCB4bs6WQZ2kWAhIFabBJ0spwZNAyA3KWDPEjYLYQkoHhtElA8NokoHhtElA8NokoHhtElA8NokoHhtElA8NokoHhtElA8NoIgeG2SCgkEgkEgkEgkEglCCCIHhtkghBBBBBBBBBBBBBBBBUEgkQPDaJRCQSCQSCQSCQUJBIJBEDw2yQUEgkEgkEglCCCCCCCCCIHhtkghBBBBBBBBBBUEgkEgkEiB4bRKISCQSCQUJBIJBIJBIIgeG2SCgkEglCCCCCCCCCCCCCCCIHhtkghBBBBUEgkEgkEgkEgkQPDaJRCQUmoHgWBIJBIJBIJBIJBEDw2yQVOoLYUIIIIIIIIIIIIIIIIIgeG2SEDwWjUAEAEAADAAAAQMAAQAAAGwHAAABAQMAAQAAABgAAAADAQMAAQAAAAQAAAAGAQMAAQAAAAEAAAARAQQAAQAAAAgAAAASAQMAAQAAAAEAAAAWAQMAAQAAAGMAAAAXAQQAAQAAAHcBAAAaAQUAAQAAABYCAAAbAQUAAQAAAB4CAAAcAQMAAQAAAAEAAAAoAQMAAQAAAAIAAAAAAAAAzAAAAAEAAABiAAAAAQAAAA==",
		"Group 4, white is 0":                                  "SUkqAHIBAAA4AgGczBqJoGQG5SwZymVMNxEpjqTUCw7NBSlgWwVREpgy5mB6OClnSwPBnGTUCUBYRwyA3LOlmXAsI+djgzmRqCqcA8NzBmRqB6ERETIEDcRMlMMgNzCNAPDcpYHgzmYFkmsTTMAeDOdmoEoCwmgE0NsRKUBlBVLgWEfBkGeRqQLDSEQ0m5yBxsrIHGysgcbKyBxsrIHGysgcbKyBxsrIHGysgcbKyBxsrhHZYBuKCQSCQSCQSCQSCWEEEdlgG4hBBBBBBBBBBBBBBBBaCQSOysDgQkEgkEgkEgkFhIJBII7LANxQSCQSCQSCWEEEEEEEEEdlgG4hBBBBBBBBBBaCQSCQSCR2VgcCEgkEgkFhIJBIJBIJBHZYBuKCQSCWEEEEEEEEEEEEEEEdlgG4hBBBBaCQSCQSCQSCQSOysDgQkFFBIJBIJBIJBIJBHZYBuKk1DAhBBBBBBBBBBBBBBBBBHZYBudmQbgAgAhIAAAEDAAEAAABsBwAAAQEDAAEAAAAYAAAAAgEDAAEAAAABAAAAAwEDAAEAAAAEAAAABgEDAAEAAAAAAAAACgEDAAEAAAABAAAAEQEEAAEAAAAIAAAAEgEDAAEAAAABAAAAFQEDAAEAAAABAAAAFgEDAAEAAAAYAAAAFwEEAAEAAABqAQAAGgEFAAEAAABQAgAAGwEFAAEAAABYAgAAHAEDAAEAAAABAAAAHgEFAAEAAABgAgAAHwEFAAEAAABoAgAAKAEDAAEAAAACAAAAKQEDAAIAAAAAAAEAAAAAAMwAAAABAAAAYgAAAAEAAAAAAAAAAQAAAAAAAAABAAAA",
		"Group 3, rows filled up":                              marked,
		"Group 3, by differences, the bits from the other end": "SUkqABQCAAAAmJUBwYJiA6AE88RKoGEh0AIlVgDMCgjYA3iwBUCUBh7MmYGGskBgB8CswBR2hwnYAkCJbpycCaSAZrNgAGwurcQKpIBmlpYDLxaYgB0EAJGVuVnjwATs3DjQBgsAzAqTYJ5Yw5HNCjSbBZUGbmANgMAEc2ebhcDDbi5NMLdEA4BZgQdz2SAAKJemHEwWmICd0mAeACODNoQUeNgiBR62SIGHLVLgYYsUeNgiBR62SIGHLVLgYYsUeNgiBR62ABBE4GGbBAUJEiRIkCBBggQpAAYGHrZJgIdtEtCGkgAP2yTAwzYJ8LBNAjxskwAP2yTAwzYJ8LBNAjxsBwASJEgEHrZIERIkSJAgQYIEBcAS4GGbBHjYJgEetkmAh20S0IaSAA/bJMDDNgnwsE0CPGyTAA/bJMDD9gEgCIIgCIIgiMDDNglCEARBEARBEBQAK4CHLVLgYYsUeNgiBR62SIGHLVLgYYsUtCGkwMMWKfCwRQo8bJECD1scAEGCBAkSJEgQgYdtEhQkSJACYATwsE0CPGyTAA/bJMDDNgnwsE0CPGyTAA/bJMDDNgloQ0mAh20S4GEbBkCCBAkSJEiQIEEi8LBFipCgAJgVeKAhAR62SYCHbRLgYZsEeNgmAR62SYCHbRLgYZsEeNgmAR62SUAbWgEgrqANhSAIgiAIgiAIgiAIggg8bJMQeNBiBQ4AAAEDAAEAAABsBwAAAQEDAAEAAAAYAAAAAwEDAAEAAAADAAAABgEDAAEAAAABAAAACgEDAAEAAAACAAAAEQEEAAEAAAAIAAAAEgEDAAEAAAABAAAAFgEDAAEAAABjAAAAFwEEAAEAAAAMAgAAGgEFAAEAAADCAgAAGwEFAAEAAADKAgAAHAEDAAEAAAABAAAAJAEEAAEAAAABAAAAKAEDAAEAAAACAAAAAAAAAMwAAAABAAAAYgAAAAEAAAA=",
		"each row from a byte's start":                         "SUkqAIICAAA1MBBoKNg1BnkagWGgFoFINQEBvAHg2ksDwZ5gWJoENQMobuGQG0A1F2OcwJQFmzQDmGWAZ0tSNQJQFmaWnA9GgZAbggA1PZrYGQG+xwLYNAA1DJBnkaw4mzUCzZoKlgdga4Bne2aAeG7OlgztIsA1A8GdNgg10tOB6NAyA3SwZ22FgBMFsISgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0GwPDbJAWwpIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bY4AwPDbJAPDbJAWwpIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bZIB4bcAAgPDaJQPDaJQPDaJQWwhKB4bRKB4bRKB4bRKB4bRKB4bRKB4bRKB4bWASAeG2SAeG2SAeG2SAeG2SAthSQDw2yQDw2yQDw2yQDw2yQDw2yQDw2+AVgeG2SAeG2SAeG2SAeG2SAeG2SAthSQDw2yQDw2yQDw2yQDw2yQDw25gUAeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgthCUDw2iUDw2iUDw2iUDw2jgBgeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAthSQDw2yQDw2yQDw20AEAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAeG2SAthSQDw2yQDw2wwGAeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgeG0SgthCUDw2tQNQPAsJAPDbJAPDbJAPDbJAPDbJAPDbJAPDbJAPDbJAPDbJAPDbJAWwtQ1BbCkgHhtkgHhtkgHhtkgHhtkgHhtkgHhtkgHhtkgHhtkgHhtkgHgtAADAAAAQMAAQAAAGwHAAABAQMAAQAAABgAAAACAQMAAQAAAAEAAAADAQMAAQAAAAIAAAAGAQMAAQAAAAEAAAARAQQAAQAAAAgAAAAWAQMAAQAAABgAAAAXAQQAAQAAAHkCAAAaAQUAAQAAABgDAAAbAQUAAQAAACADAAAcAQMAAQAAAAEAAAAoAQMAAQAAAAIAAAAAAAAAzAAAAAEAAABiAAAAAQAAAA==",
	} {
		m := drawnWhole(t, unbase64(t, file), 1)
		if rows := wrong(m); m.Rect.Dx() != w || m.Rect.Dy() != h || len(rows) > 0 {
			t.Errorf("%s: %v, the rows %v are wrong", name, m.Rect, rows)
		}
	}
	// one that was spoilt on the line: the row is as the one before it, and those after it are whole
	data := unbase64(t, marked)
	copy(data[208:], "\xFF\xFF\xFF") // (within its row 13)
	m := drawnWhole(t, data, 1)
	if rows := wrong(m); !slices.Equal(rows, []int{13}) || !bytes.Equal(m.Pix[13*m.Stride:14*m.Stride], m.Pix[12*m.Stride:13*m.Stride]) {
		t.Errorf("after a spoilt row the rows %v are wrong", rows)
	}
	// …also where what it says now is over sooner: the rest of its codes are no other row
	data = unbase64(t, marked)
	copy(data[202:], "\x01\x85\xA0") // (its row 13 begins there: 1856 white dots, and 44)
	if rows := wrong(drawnWhole(t, data, 1)); !slices.Equal(rows, []int{13}) {
		t.Errorf("after a row that ends too soon the rows %v are wrong", rows)
	}
	// …and where nothing of it is left between two marks
	data = unbase64(t, marked)
	clear(data[202:244])
	if rows := wrong(drawnWhole(t, data, 1)); !slices.Equal(rows, []int{13}) {
		t.Errorf("after a row that was lost the rows %v are wrong", rows)
	}
}

// What the samples of a pixel are, how many bits they have and how they are
// laid out and packed.
func TestScanKinds(t *testing.T) {
	const w, h = 37, 23
	sample := func(x, y, k int) int { return x*7 + y*13 + k*29 }
	plain := func(b []byte) []byte { return b }
	zipped := func(b []byte) []byte {
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		_, _ = zw.Write(b)
		zw.Close()
		return z.Bytes()
	}
	inBits := func(b []byte) (out []byte) { // PackBits: three alike as a run, others as they are
		for len(b) > 0 {
			if len(b) >= 3 && b[0] == b[1] && b[1] == b[2] {
				out, b = append(out, 0xFE, b[0]), b[3:]
				continue
			}
			n := min(len(b), 4)
			out, b = append(append(out, byte(n-1)), b[:n]...), b[n:]
		}
		return append(out, 0x80)
	}
	palette := make([]int, 3*4)
	for i := range palette {
		palette[i] = i * 5000
	}
	grey := func(v int) color.RGBA { return color.RGBA{uint8(v), uint8(v), uint8(v), 255} }
	rgb := func(v []int) color.RGBA { return color.RGBA{uint8(v[0]), uint8(v[1]), uint8(v[2]), 255} }
	le, be := byteOrder(binary.LittleEndian), byteOrder(binary.BigEndian)
	for _, c := range []struct {
		name          string
		order         byteOrder
		bits, samples int
		rows          int // of a strip; 0: tiles of 16 by 16
		tags          map[int]any
		pack          func([]byte) []byte
		want          func(v []int) color.RGBA // for a pixel's samples
	}{
		{"a bit, white is 1", le, 1, 1, 5, map[int]any{262: 1}, plain, func(v []int) color.RGBA { return grey(255 * v[0]) }},
		{"a bit, white is 0, in tiles", be, 1, 1, 0, map[int]any{262: 0, 259: packedBits}, inBits, func(v []int) color.RGBA { return grey(255 - 255*v[0]) }},
		{"a bit, the lowest first", le, 1, 1, 5, map[int]any{262: 1, 266: 2}, reversed, func(v []int) color.RGBA { return grey(255 * v[0]) }},
		{"16 greys", le, 4, 1, 7, map[int]any{262: 1}, plain, func(v []int) color.RGBA { return grey(17 * v[0]) }},
		{"65536 greys", le, 16, 1, 7, map[int]any{262: 1}, plain, func(v []int) color.RGBA { return grey(v[0] >> 8) }},
		{"a grey, and how much is seen", be, 8, 2, 7, map[int]any{262: 0, 338: 2}, plain, func(v []int) color.RGBA {
			c := uint8((255 - v[0]) * v[1] / 255)
			return color.RGBA{c, c, c, uint8(v[1])}
		}},
		{"a grey, and something else", be, 16, 2, 7, map[int]any{262: 1, 338: 0}, plain, func(v []int) color.RGBA { return grey(v[0] >> 8) }},
		{"colours", le, 8, 3, 5, map[int]any{262: 2, 259: packedBits}, inBits, rgb},
		{"colours by differences", be, 8, 3, 5, map[int]any{262: 2, 259: packedZip, 317: 2}, zipped, rgb},
		{"colours of 16 bits by differences, in tiles", be, 16, 3, 0, map[int]any{262: 2, 259: packedZip2, 317: 2}, zipped, func(v []int) color.RGBA { return rgb([]int{v[0] >> 8, v[1] >> 8, v[2] >> 8}) }},
		{"each colour apart, in tiles", le, 8, 3, 0, map[int]any{262: 2, 284: 2}, plain, rgb},
		{"colours and two more", le, 8, 5, 7, map[int]any{262: 2, 338: []int{0, 0}}, plain, rgb},
		{"seen through", le, 8, 4, 7, map[int]any{262: 2, 338: 2}, plain, func(v []int) color.RGBA {
			return color.RGBA{uint8(v[0] * v[3] / 255), uint8(v[1] * v[3] / 255), uint8(v[2] * v[3] / 255), uint8(v[3])}
		}},
		{"four inks", le, 8, 4, 7, map[int]any{262: 5}, plain, func(v []int) color.RGBA {
			return rgb([]int{(255 - v[0]) * (255 - v[3]) / 255, (255 - v[1]) * (255 - v[3]) / 255, (255 - v[2]) * (255 - v[3]) / 255})
		}},
		{"a palette", be, 2, 1, 7, map[int]any{262: 3, 320: palette}, plain, func(v []int) color.RGBA {
			return rgb([]int{palette[v[0]] >> 8, palette[4+v[0]] >> 8, palette[8+v[0]] >> 8})
		}},
	} {
		tags := map[int]any{256: w, 257: h, 258: slices.Repeat([]int{c.bits}, c.samples), 277: c.samples, 278: c.rows}
		maps.Copy(tags, c.tags)
		most := 1<<c.bits - 1
		at := func(x, y, k int) int { return sample(min(x, w-1), min(y, h-1), k) * max(1, most/200) & most }
		tw, th, planes, per := w, c.rows, 1, c.samples
		if c.rows == 0 {
			tw, th = 16, 16
			tags[322], tags[323] = tw, th
		}
		if tags[284] == 2 {
			planes, per = c.samples, 1
		}
		var strips [][]byte
		for k := range planes {
			for i := range (h + th - 1) / th * ((w + tw - 1) / tw) {
				x0, y0 := i%((w+tw-1)/tw)*tw, i/((w+tw-1)/tw)*th
				var b []byte
				for y := y0; y < y0+th && (y < h || c.rows == 0); y++ {
					for i := range tw * per {
						v := at(x0+i/per, y, k+i%per)
						if tags[317] != nil && i >= per {
							v = (v - at(x0+i/per-1, y, k+i%per)) & most
						}
						if c.bits == 16 {
							b = c.order.AppendUint16(b, uint16(v))
							continue
						}
						if i*c.bits%8 == 0 {
							b = append(b, 0)
						}
						b[len(b)-1] |= byte(v << (8 - c.bits - i*c.bits%8))
					}
				}
				strips = append(strips, c.pack(b))
			}
		}
		m := drawnWhole(t, tiffOf(c.order, tiffDir{tags, strips}), 1)
	pixels:
		for y := range h {
			for x := range w {
				v := make([]int, c.samples)
				for k := range v {
					v[k] = at(x, y, k)
				}
				if got, want := m.RGBAAt(x, y), c.want(v); got != want {
					t.Errorf("%s: at %d, %d it is %v, not %v", c.name, x, y, got, want)
					break pixels
				}
			}
		}
	}
	m := drawnWhole(t, unbase64(t, "TU0AKgAAAsyAAAOjoDwWDQeEQmFQuGA0VEeGRGJRODBoblSKRmNQYTkQwxuQRMaFE3SGTQsgl49yeWQcnGtES2ZFs8JWZS00IVRTeWHVJK+eSdBJ9eUGTI9WMmjSFOLlrUuQKljOOoRtbNN4VWNMNwP2tRmAgIAcEaqgPBYNB4RCYVC4YfU0t4ZEYlE4MilOxIpGY1BkutGjG5BE1IwW9IZNC1iznXJ5ZB1823xLZky3QBZlLWw9QlN5Y5QEH55J3kDxZQZM/w4OaNIQYKSNS5AGRsU6hGxMQzBVY0Mygba1GYCAgDgfoaA8Fg0HgqXhUIhkNh0HdoKE8Pg0KS8UjEPfQXGkZi0ZkEMEhBj0LkMnCgxJ0li8nkIhHxblkukIuJZomc0jI7LB1nM6ihIMqCn9AhxVOSPotGhhiP6cpdMg5vRipqNSgp8TK2q9YRKmYddqSWWbQsVMUbAbtno0BIA0HaCgPBYNB4RCYVC4Y3X0F4ZEYlE4M6gOJIpGY1BnuFBjG5BEwIIR9IZNCwiLiXJ5ZBw8OyxLZlMDrE0vN5lCiQZUFNpxOYQVTkj58l6BCDEf05RaPBzejFTTKbBT4mVtUqmiVMw6xTUss2hXaOo2A3bFQICAgBALp6A8Fg0HhEJhULhhNNSHhkRiUTgxaO6UikZjUGM6EUMbkETOiRV0hk0LQKeXcnlkHRyrZEtmQ7LB1iaXnEyhRIMqCm85nUIKpyR8/S9BhBiP6co1Ig5vRipptOgp8TK2qdURKmYdZpyWWbQr1IUbAbtjoMBAgCwZrqA8Fg0HgqXhUIhkNh0HXrae8Pg0KS8UjEPZTnAkZi0ZkEIa70CMehchlDkAIek0XlEheIOFctl8hfwbHE0msZHZYOs6ncUJBlQVAoMOKpyR9Go8MMR/TlMpsHN6MVNSqcFPiZW1YrKJUzDr1TSyzaFjpqjYDdtFHgIADQEAAAMAAAABACUAAAEBAAMAAAABABcAAAECAAMAAAADAAADbgEDAAMAAAABAAUAAAEGAAMAAAABAAIAAAESAAMAAAABAAEAAAEVAAMAAAABAAMAAAEcAAMAAAABAAEAAAE9AAMAAAABAAIAAAFCAAMAAAABABAAAAFDAAMAAAABABAAAAFEAAQAAAAGAAADgAFFAAMAAAAGAAADdAAAAAAACAAIAAgAbgBuAHwAdwB4AH0AAAAIAAAAdgAAAOQAAAFgAAAB1wAAAk8="), 1) // (libtiff's: in tiles, by differences)
	for y := range h {
		for x := range w {
			if got, want := m.RGBAAt(x, y), rgb([]int{sample(x, y, 0), sample(x, y, 1), sample(x, y, 2)}); got != want {
				t.Fatalf("LZW: at %d, %d it is %v, not %v", x, y, got, want)
			}
		}
	}
}

// What some programs write beside the picture: that a sample is how far it is
// from the one before, where only LZW and deflate have that; a length its one
// strip hasn't.
func TestScanSaysOtherwise(t *testing.T) {
	d := greyPage(40, 30, 200, map[int]any{317: 2})
	d.strips[0][1000] = 90
	data := tiffOf(binary.LittleEndian, d)
	at := bytes.Index(data, []byte{0x17, 1, 4, 0, 1, 0, 0, 0}) // (tag 279)
	binary.LittleEndian.PutUint32(data[at+8:], 100)
	m := drawnWhole(t, data, 1)
	for p, want := range map[image.Point]uint8{{0, 25}: 90, {1, 25}: 200, {39, 29}: 200, {39, 2}: 0} {
		if got := m.RGBAAt(p.X, p.Y); got.R != want {
			t.Errorf("at %v it is %v, not %d", p, got, want)
		}
	}
}

// jpegParts are a picture as a JPEG, as a TIFF keeps one: what all of its
// strips have in common, and the rest.
func jpegParts(t *testing.T, m image.Image) (tables, rest []byte) {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tables, rest = []byte{0xFF, 0xD8}, []byte{0xFF, 0xD8}
	for in := b.Bytes()[2:]; ; {
		n := 2 + int(in[2])<<8 + int(in[3])
		switch in[1] {
		case 0xDB, 0xC4: // what it is made with
			tables = append(tables, in[:n]...)
		case 0xDA:
			return append(tables, 0xFF, 0xD9), append(rest, in...)
		default:
			rest = append(rest, in[:n]...)
		}
		in = in[n:]
	}
}

// Strips and tiles that are JPEGs, with what they have in common in the
// directory: in the colours a photo is kept in, in plain ones, in grey.
func TestScanJPEG(t *testing.T) {
	const w, h = 100, 90
	photo := func(x, y int) color.RGBA {
		return color.RGBA{uint8(40 + x), uint8(200 - 2*y), uint8(60 + x/2 + y), 255}
	}
	as := map[string]func(at image.Rectangle) image.Image{
		"YCbCr": func(at image.Rectangle) image.Image {
			m := image.NewRGBA(at)
			for i := range m.Pix {
				c := photo(at.Min.X+i/4%at.Dx(), at.Min.Y+i/4/at.Dx())
				m.Pix[i] = [4]uint8{c.R, c.G, c.B, c.A}[i%4]
			}
			return m
		},
		"RGB": func(at image.Rectangle) image.Image { // (its three parts are the colours themselves)
			m := image.NewYCbCr(at, image.YCbCrSubsampleRatio444)
			for i := range m.Y {
				c := photo(at.Min.X+i%m.YStride, at.Min.Y+i/m.YStride)
				m.Y[i], m.Cb[i], m.Cr[i] = c.R, c.G, c.B
			}
			return m
		},
		"grey": func(at image.Rectangle) image.Image {
			m := image.NewGray(at)
			for i := range m.Pix {
				m.Pix[i] = photo(at.Min.X+i%m.Stride, at.Min.Y+i/m.Stride).R
			}
			return m
		},
	}
	for kind, make := range as {
		for _, tiles := range []bool{false, true} {
			tags := map[int]any{256: w, 257: h, 258: []int{8, 8, 8}, 277: 3, 259: packedJPEG, 262: inkRGB, 278: 32}
			tw, th := w, 32
			if tiles {
				tw = 48
				tags[322], tags[323] = tw, th
			}
			switch kind {
			case "YCbCr":
				tags[262] = inkYCbCr
			case "grey":
				tags[258], tags[277], tags[262] = 8, 1, inkIsLess
			}
			var strips [][]byte
			for y := 0; y < h; y += th {
				for x := 0; x < w; x += tw {
					at := image.Rect(x, y, x+tw, y+th)
					if !tiles {
						at.Max.Y = min(at.Max.Y, h)
					}
					tables, rest := jpegParts(t, make(at))
					tags[347], strips = tables, append(strips, rest)
				}
			}
			m := drawnWhole(t, tiffOf(binary.LittleEndian, tiffDir{tags, strips}), 1)
			for _, p := range []image.Point{{3, 3}, {50, 40}, {97, 88}, {97, 3}, {3, 88}} {
				want := photo(p.X, p.Y)
				if kind == "grey" {
					want = color.RGBA{want.R, want.R, want.R, 255}
				}
				if !nearColour(m, p.X, p.Y, want) {
					t.Errorf("%s, tiles %v: at %v it is %v, not %v", kind, tiles, p, m.At(p.X, p.Y), want)
				}
			}
		}
	}
}

// One too large to be held is told as that, and one that isn't as large as the
// directory says is damaged.
func TestScanJPEGSizes(t *testing.T) {
	tables, rest := jpegParts(t, image.NewGray(image.Rect(0, 0, 16, 16)))
	size := bytes.Index(rest, []byte{0xFF, 0xC0}) + 5 // (its height, then its width)
	for _, c := range []struct {
		w, h, inW, inH int
		want           error
	}{{16, 16, 16, 16, nil}, {12000, 9000, 12000, 9000, errScanLarge}, {40, 16, 16, 16, errDocBroken}, {16, 16, 16, 200, errDocBroken}} {
		one := bytes.Clone(rest)
		binary.BigEndian.PutUint16(one[size:], uint16(c.inH))
		binary.BigEndian.PutUint16(one[size+2:], uint16(c.inW))
		s, err := openScan(tiffOf(binary.LittleEndian, tiffDir{map[int]any{256: c.w, 257: c.h, 258: 8, 259: packedJPEG, 262: inkIsLess, 278: c.h, 347: tables}, [][]byte{one}}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.pages[0].draw(context.Background(), 16, 16); err != c.want {
			t.Errorf("%d by %d in a page of %d by %d: %v, want %v", c.inW, c.inH, c.w, c.h, err, c.want)
		}
	}
}

// A pixel that two others cover is shared between them, and a row may make
// more than one.
func TestScanScale(t *testing.T) {
	grey, colour := newShrinker(3, 2, 2, 3, 1), newShrinker(3, 2, 2, 3, 4)
	for _, row := range [][]byte{{0, 90, 255}, {60, 60, 60}} {
		grey.take(row)
		var four []byte
		for _, v := range row {
			four = append(four, v, 0, 255-v, 255)
		}
		colour.take(four)
	}
	var got []uint8
	for i := 0; i < len(grey.out.Pix); i += 4 {
		got = append(got, grey.out.Pix[i])
		if c := colour.out.Pix[i:][:4]; c[0] != grey.out.Pix[i] || c[1] != 0 || c[3] != 255 {
			t.Errorf("in colour %v, not %d", c, grey.out.Pix[i])
		}
	}
	if want := []uint8{30, 200, 45, 130, 60, 60}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// greyPage is a page in one grey, with a black bar over its upper tenth.
func greyPage(w, h, grey int, tags map[int]any) tiffDir {
	b := bytes.Repeat([]byte{byte(grey)}, w*h)
	clear(b[:w*(h/10)])
	all := map[int]any{256: w, 257: h, 258: 8, 262: inkIsLess, 278: h}
	maps.Copy(all, tags)
	return tiffDir{all, [][]byte{b}}
}

func dots(x, y, unit int) map[int]any {
	return map[int]any{282: [2]int{x, 1}, 283: [2]int{y, 1}, 296: unit}
}

// Which directories are pages, and how large they are.
func TestScanSizes(t *testing.T) {
	small := dots(10, 10, 2)
	small[254] = 1
	turned := dots(100, 50, 2)
	turned[274] = 6
	s, err := openScan(tiffOf(binary.LittleEndian,
		greyPage(83, 117, 90, small), // a look at the page after it
		greyPage(827, 1169, 200, dots(100, 100, 2)),
		greyPage(864, 550, 200, dots(204, 98, 2)), // a fax: its rows are twice as far apart
		greyPage(200, 100, 200, dots(40, 40, 3)),  // (a centimetre)
		greyPage(300, 200, 200, nil),
		greyPage(300, 200, 200, dots(1, 2, 1)), // only the shape of a pixel
		greyPage(300, 200, 200, dots(0, 0, 2)),
		greyPage(300, 200, 200, turned),
		greyPage(300, 200, 200, dots(90_000, 180_000, 3)), // what a microscope saw: a tenth of a point
	))
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.sizes()
	want := [][2]float64{{595.44, 841.68}, {304.94, 404.08}, {141.73, 70.87}, {300, 200}, {300, 100}, {300, 200}, {288, 216}, {300, 100}}
	if err != nil || l.Pages != len(want) || !slices.Equal(l.Sizes, want) {
		t.Fatalf("%v %+v, want %v", err, l, want)
	}
	if w, h := s.pages[1].shape(); w != 864 || h != 1145 {
		t.Errorf("the fax as a picture is %d by %d", w, h)
	}
	// one that has nothing but a small picture has that one, and a chain that comes back to where it was ends there
	only := tiffOf(binary.BigEndian, greyPage(20, 10, 90, small), greyPage(20, 10, 90, small))
	binary.BigEndian.PutUint32(only[len(only)-4:], binary.BigEndian.Uint32(only[4:]))
	if s, err := openScan(only); err != nil || len(s.pages) != 2 {
		t.Errorf("%v, %+v", err, s)
	}
}

// What is missing of a page is grey, not paper; one of which nothing is there
// is damaged, and so is one whose directory isn't there: it counts.
func TestScanCutOff(t *testing.T) {
	d := greyPage(40, 30, 200, map[int]any{278: 10})
	d.strips = [][]byte{d.strips[0][:400], d.strips[0][400:600]} // (the second of three breaks off)
	m := drawnWhole(t, tiffOf(binary.LittleEndian, d), 1)
	for y, want := range map[int]uint8{0: 0, 5: 200, 14: 200, 15: scanGone, 29: scanGone} {
		if got := m.RGBAAt(7, y); got.R != want || got.A != 255 {
			t.Errorf("row %d is %v, not %d", y, got, want)
		}
	}
	two := tiffOf(binary.LittleEndian, greyPage(40, 30, 200, nil), greyPage(40, 30, 200, nil))
	s, err := openScan(two[:len(two)-400])
	if err != nil || len(s.pages) != 2 || s.pages[0].err != nil || s.pages[1].err != errDocBroken {
		t.Fatalf("cut within the second page: %v %+v", err, s)
	}
	for _, at := range []uint32{8, 0xCDCDCDCD} { // (what the last page has for the next one: where no directory is, and nowhere)
		binary.LittleEndian.PutUint32(two[len(two)-4:], at)
		if s, err := openScan(two); err != nil || len(s.pages) != 2 {
			t.Errorf("a last page that names another at %#x: %v %+v", at, err, s)
		}
	}
	none := greyPage(40, 30, 200, map[int]any{259: packedZip})
	for what, data := range map[string][]byte{
		"a strip that is no such thing": tiffOf(binary.LittleEndian, none),
		"no strip":                      tiffOf(binary.LittleEndian, tiffDir{tags: none.tags}),
	} {
		s, err := openScan(data)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.pages[0].draw(context.Background(), 40, 30); err != errDocBroken {
			t.Errorf("%s: %v", what, err)
		}
	}
	// numbers that lie: nothing is taken for them
	for _, tags := range []map[int]any{{256: 1 << 30, 257: 1 << 30}, {257: 900_000_000}, {322: 1 << 30, 323: 1 << 30}, {322: 1, 323: 1}, {258: 7}, {277: 0}, {277: 70000}, {262: 3}, {259: 34712}, {339: 3}, {278: 0}, {256: 0}} {
		s, err := openScan(tiffOf(binary.LittleEndian, greyPage(40, 30, 200, tags)))
		if err != nil {
			continue
		}
		if _, err := s.pages[0].draw(context.Background(), 40, 30); err == nil && tags[278] == nil {
			t.Errorf("%v is drawn", tags)
		}
	}
}

func FuzzScan(f *testing.F) {
	o := byteOrder(binary.LittleEndian)
	f.Add(tiffOf(o, greyPage(40, 30, 200, nil), greyPage(40, 30, 200, map[int]any{259: packedG3, 258: 1, 262: 0, 292: 1})))
	f.Add(tiffOf(o, greyPage(40, 30, 200, map[int]any{259: packedG4, 258: 1}), greyPage(40, 30, 200, map[int]any{259: packedLZW, 317: 2}), greyPage(40, 30, 200, map[int]any{259: packedBits})))
	f.Add(tiffOf(byteOrder(binary.BigEndian), greyPage(40, 30, 200, map[int]any{277: 3, 284: 2, 262: 2, 322: 16, 323: 16}), greyPage(40, 30, 3, map[int]any{258: 2, 262: 3, 320: make([]int, 12)})))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := openScan(data)
		if err != nil {
			return
		}
		for _, p := range s.pages[:min(3, len(s.pages))] {
			if p.w*p.h < 1<<20 && p.tw*p.th < 1<<20 && p.samples <= 4 {
				_, _ = p.draw(context.Background(), max(1, min(p.w, 100)), max(1, min(p.h, 100)))
			}
		}
		_, _ = s.sizes()
	})
}
