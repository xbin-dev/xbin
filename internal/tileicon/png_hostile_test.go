package tileicon

// Hostile icon.png files (D368): each case asserts what the tile gets and
// that deciding it stayed within bounds. A PNG's pixels are never served
// as the file has them: what a client gets is Go's encoding of the
// decoded pixels (TestPNGServedBytesAreXbinds).

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestHostilePNG(t *testing.T) {
	s := NewService(shared)
	const small = 16 << 20 // what refusing at the header may allocate: nothing like the pixels

	t.Run("wrong dimensions", func(t *testing.T) {
		for _, c := range []struct {
			w, h int
			want string
		}{
			{255, 255, "at least 256×256"},
			{1025, 1025, "at most 1024×1024"},
			{512, 256, "is 512×256: an icon is square"},
			{256, 512, "is 256×512: an icon is square"},
		} {
			img := image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
			_, st := make1(t, s, PNGName, encode(t, img))
			wantProblem(t, st, c.want)
		}
		for _, side := range []int{256, 512, 1024} {
			if icon, st := make1(t, s, PNGName, encode(t, gradient(side))); icon == nil {
				t.Fatalf("%d: %s", side, st.Problem)
			}
		}
	})

	t.Run("a 1×1 header over a huge IDAT", func(t *testing.T) {
		b := pngOf(ihdr(1, 1, 8, 6, 0), chunk("IDAT", zlibZeros(t, 64<<20)), chunk("IEND", nil))
		bounded(t, small, func() {
			_, st := make1(t, s, PNGName, b)
			wantProblem(t, st, "is 1×1")
		})
		// a header that is fine, over pixel data far past what it declares
		b = pngOf(ihdr(512, 512, 8, 6, 0), chunk("IDAT", zlibZeros(t, 64<<20)), chunk("IEND", nil))
		if len(b) > MaxPNGBytes {
			t.Fatalf("%d bytes", len(b))
		}
		bounded(t, 64<<20, func() {
			_, st := make1(t, s, PNGName, b)
			wantProblem(t, st, "too much pixel data")
		})
	})

	t.Run("a decompression bomb", func(t *testing.T) {
		// 30,000×30,000 RGBA is 3.6 GB of pixels, in a few kilobytes
		b := pngOf(ihdr(30000, 30000, 8, 6, 0), chunk("IDAT", zlibZeros(t, 30001*16)), chunk("IEND", nil))
		bounded(t, small, func() {
			_, st := make1(t, s, PNGName, b)
			wantProblem(t, st, "is 30000×30000")
		})
	})

	t.Run("interlaced", func(t *testing.T) {
		src := gradient(256)
		b := pngOf(ihdr(256, 256, 8, 6, 1), chunk("IDAT", zlibOf(t, adam7(src))), chunk("IEND", nil))
		icon, st := make1(t, s, PNGName, b)
		if icon == nil {
			t.Fatalf("interlaced: %s", st.Problem)
		}
		plain, _ := make1(t, s, PNGName, encode(t, src))
		for _, n := range Sizes {
			if !bytes.Equal(icon.PNG[n], plain.PNG[n]) {
				t.Fatalf("size %d: the interlaced file's icon differs from the plain one's", n)
			}
		}
		if decode(t, icon.PNG[256]).Bounds().Dx() != 256 {
			t.Fatal("size")
		}
	})

	t.Run("16-bit", func(t *testing.T) {
		img := image.NewRGBA64(image.Rect(0, 0, 256, 256))
		img.Set(3, 3, color.RGBA64{1, 2, 3, 0xffff})
		_, st := make1(t, s, PNGName, encode(t, img))
		wantProblem(t, st, "16 bits per channel")
	})

	t.Run("greyscale", func(t *testing.T) {
		_, st := make1(t, s, PNGName, encode(t, image.NewGray(image.Rect(0, 0, 256, 256))))
		wantProblem(t, st, "greyscale")
	})

	t.Run("a palette", func(t *testing.T) {
		img := image.NewPaletted(image.Rect(0, 0, 256, 256), color.Palette{color.NRGBA{0, 0, 0, 0}, color.NRGBA{255, 0, 0, 255}})
		for i := range img.Pix {
			img.Pix[i] = uint8(i % 2)
		}
		if icon, st := make1(t, s, PNGName, encode(t, img)); icon == nil {
			t.Fatal(st.Problem)
		}
	})

	t.Run("APNG", func(t *testing.T) {
		b := encode(t, gradient(256))
		actl := chunk("acTL", []byte{0, 0, 0, 2, 0, 0, 0, 0})
		apng := append(append(append([]byte{}, b[:33]...), actl...), b[33:]...) // after IHDR
		_, st := make1(t, s, PNGName, apng)
		wantProblem(t, st, "animated")
	})

	t.Run("a ZIP and HTML polyglot", func(t *testing.T) {
		b := encode(t, gradient(256))
		poly := append(append([]byte{}, b...), []byte("PK\x03\x04\x14\x00\x00\x00\x08\x00<html><script>alert(document.cookie)</script></html>")...)
		icon, st := make1(t, s, PNGName, poly)
		if icon == nil {
			t.Fatalf("polyglot: %s", st.Problem)
		}
		plain, _ := make1(t, s, PNGName, b)
		for _, n := range Sizes {
			out := icon.PNG[n]
			if !bytes.Equal(out, plain.PNG[n]) {
				t.Fatalf("size %d: the polyglot's icon differs from the plain PNG's", n)
			}
			if bytes.Contains(out, []byte("PK\x03\x04")) || bytes.Contains(out, []byte("<html")) || bytes.Contains(out, []byte("<script")) {
				t.Fatalf("size %d carries the polyglot", n)
			}
			if !bytes.HasSuffix(out, chunk("IEND", nil)) {
				t.Fatalf("size %d has bytes after its end", n)
			}
		}
	})

	t.Run("truncated", func(t *testing.T) {
		b := encode(t, gradient(256))
		for _, cut := range []int{4, 20, 40, len(b) / 2, len(b) - 1} {
			_, st := make1(t, s, PNGName, b[:cut])
			if st.Has() {
				t.Fatalf("cut at %d: an icon", cut)
			}
		}
		_, st := make1(t, s, PNGName, b[:len(b)/2])
		wantProblem(t, st, "cut short")
	})

	t.Run("damaged", func(t *testing.T) {
		b := encode(t, gradient(256))
		bad := append([]byte{}, b...)
		bad[40] ^= 0xff // inside the first IDAT: its checksum no longer matches
		_, st := make1(t, s, PNGName, bad)
		wantProblem(t, st, "checksum")
		unknown := pngOf(ihdr(256, 256, 8, 6, 0), chunk("XXXX", []byte("x")), chunk("IDAT", zlibZeros(t, 257*256*4)), chunk("IEND", nil))
		_, st = make1(t, s, PNGName, unknown)
		wantProblem(t, st, `"XXXX"`)
	})

	t.Run("1 MiB and one byte", func(t *testing.T) {
		pad := func(n int) []byte {
			b := encode(t, gradient(256))
			body := b[:len(b)-12] // before IEND
			room := n - len(b) - 12
			return append(append(append([]byte{}, body...), chunk("zzZz", make([]byte, room))...), b[len(b)-12:]...)
		}
		exact := pad(MaxPNGBytes)
		if len(exact) != MaxPNGBytes {
			t.Fatalf("%d", len(exact))
		}
		if icon, st := make1(t, s, PNGName, exact); icon == nil {
			t.Fatalf("exactly 1 MiB: %s", st.Problem)
		}
		_, st := make1(t, s, PNGName, pad(MaxPNGBytes+1))
		wantProblem(t, st, "1048577 bytes")
	})
}

// TestPNGServedBytesAreXbinds: whatever the file holds besides its pixels
// (text chunks, a colour profile, private chunks), the served PNG is Go's
// encoding of the pixels alone.
func TestPNGServedBytesAreXbinds(t *testing.T) {
	src := gradient(512)
	b := encode(t, src)
	text := chunk("tEXt", []byte("Comment\x00<script>alert(1)</script>"))
	priv := chunk("prVt", bytes.Repeat([]byte{0xAA}, 1000))
	rich := append(append(append(append([]byte{}, b[:33]...), text...), priv...), b[33:]...)
	icon, st := make1(t, NewService(shared), PNGName, rich)
	if icon == nil {
		t.Fatal(st.Problem)
	}
	out := icon.PNG[512]
	if bytes.Contains(out, []byte("tEXt")) || bytes.Contains(out, []byte("prVt")) || bytes.Contains(out, []byte("script")) {
		t.Fatal("a chunk of the file reached the served PNG")
	}
	// the served pixels are the file's
	got := decode(t, out)
	for _, p := range []image.Point{{0, 0}, {100, 7}, {511, 511}, {300, 200}} {
		if g, w := at(got, p.X, p.Y), src.NRGBAAt(p.X, p.Y); !near(g, w, 2) { // premultiplied and back: rounding
			t.Fatalf("%v: %v, want %v", p, g, w)
		}
	}
	// and the chunks of the served file are Go's: IHDR, IDAT…, IEND
	off := 8
	for off < len(out) {
		n := int(binary.BigEndian.Uint32(out[off:]))
		typ := string(out[off+4 : off+8])
		if typ != "IHDR" && typ != "IDAT" && typ != "IEND" {
			t.Fatalf("the served PNG has a %q chunk", typ)
		}
		off += 12 + n
	}
	// a 512 source is served at 512 as is; smaller sizes are scaled
	if cfg, err := png.DecodeConfig(bytes.NewReader(icon.PNG[16])); err != nil || cfg.Width != 16 {
		t.Fatalf("16: %v %v", cfg, err)
	}
}

func near(a, b color.NRGBA, d int) bool {
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return abs(int(a.R)-int(b.R)) <= d && abs(int(a.G)-int(b.G)) <= d && abs(int(a.B)-int(b.B)) <= d && abs(int(a.A)-int(b.A)) <= d
}
