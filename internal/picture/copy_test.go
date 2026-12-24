package picture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

// quarters is a picture of four colours, one a quarter: red, green over
// blue, white. noise adds grain, so that it weighs something.
func quarters(w, h int, alpha uint8, noise int) *image.NRGBA {
	r := rand.New(rand.NewSource(1))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	c := [4][3]int{{220, 20, 20}, {20, 200, 20}, {20, 20, 220}, {225, 225, 225}}
	for y := range h {
		for x := range w {
			q := c[x*2/w+y*2/h*2]
			n := 0
			if noise > 0 {
				n = r.Intn(noise)
			}
			m.SetNRGBA(x, y, color.NRGBA{uint8(q[0] + n), uint8(q[1] + n), uint8(q[2] + n), alpha})
		}
	}
	return m
}

func pngOf(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegOf(t *testing.T, m image.Image, orient byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	if orient == 0 {
		return b.Bytes()
	}
	return append([]byte("\xff\xd8"+exif(orient)), b.Bytes()[2:]...)
}

// corners is what a picture shows in its four quarters: r, g, b, w or - for
// each, by row.
func corners(t *testing.T, b []byte) string {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	out := ""
	for _, at := range [][2]int{{w / 4, h / 4}, {w * 3 / 4, h / 4}, {w / 4, h * 3 / 4}, {w * 3 / 4, h * 3 / 4}} {
		r, g, b, a := m.At(at[0], at[1]).RGBA()
		switch hi := func(c uint32) bool { return c > a/2 }; {
		case a < 0x1000:
			out += "-"
		case hi(r) && hi(g) && hi(b):
			out += "w"
		case hi(r):
			out += "r"
		case hi(g):
			out += "g"
		case hi(b):
			out += "b"
		default:
			out += "?"
		}
	}
	return out
}

func TestWidth(t *testing.T) {
	for w, want := range map[int]int{1: 64, 64: 64, 65: 128, 200: 256, 512: 512, 720: 1024, 1025: 2048, 2048: 2048, 99999: 2048} {
		if got := Width(w); got != want {
			t.Errorf("Width(%d) = %d, want %d", w, got, want)
		}
	}
}

// What a copy is: at most as wide as asked and never enlarged, in
// proportion, JPEG where it is opaque and PNG where it isn't, turned as its
// EXIF says; and when it is the picture itself.
func TestCopy(t *testing.T) {
	hole := quarters(1000, 600, 255, 30)
	hole.SetNRGBA(999, 599, color.NRGBA{9, 9, 9, 254}) // one pixel that isn't opaque
	faint := quarters(1000, 600, 120, 30)
	part := image.NewPaletted(image.Rect(0, 0, 400, 300), color.Palette{color.NRGBA{220, 20, 20, 255}, color.NRGBA{}})
	canvas := func(frames ...*image.Paletted) []byte { // of 800 × 600
		var b bytes.Buffer
		g := &gif.GIF{Image: frames, Delay: make([]int, len(frames)), Config: image.Config{Width: 800, Height: 600, ColorModel: frames[0].Palette}}
		if err := gif.EncodeAll(&b, g); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	small := pngOf(t, quarters(200, 100, 255, 0))
	heavy := pngOf(t, quarters(200, 300, 255, 30)) // (twice the limit: Go releases compress a little differently)
	if len(small) > smallAsIs || len(heavy) < smallAsIs {
		t.Fatalf("the cases weigh %d and %d", len(small), len(heavy))
	}
	flat := pngOf(t, quarters(250, 60000, 255, 0)) // heavier than 32 KiB, and as JPEG heavier still
	for name, c := range map[string]struct {
		src  []byte
		w    int
		want Info // the zero Info: src itself
		show string
	}{
		"a screenshot":                           {pngOf(t, quarters(1000, 600, 255, 30)), 200, Info{Mime: JPEG, W: 256, H: 154}, "rgbw"},
		"one pixel not opaque":                   {pngOf(t, hole), 200, Info{Mime: PNG, W: 256, H: 154}, "rgbw"},
		"see-through":                            {pngOf(t, faint), 512, Info{Mime: PNG, W: 512, H: 307}, "rgbw"},
		"tall":                                   {pngOf(t, quarters(300, 3000, 255, 30)), 64, Info{Mime: JPEG, W: 64, H: 640}, "rgbw"},
		"a sliver: at least a pixel high":        {pngOf(t, quarters(6000, 2, 255, 30)), 64, Info{Mime: JPEG, W: 64, H: 1}, ""},
		"narrow enough, but heavy":               {heavy, 256, Info{Mime: JPEG, W: 200, H: 300}, "rgbw"},
		"narrow enough and light":                {small, 256, Info{}, "rgbw"},
		"narrow enough, its copy heavier":        {flat, 256, Info{}, "rgbw"},
		"light, and wider than asked":            {small, 128, Info{Mime: JPEG, W: 128, H: 64}, "rgbw"},
		"a photo as it is stored":                {jpegOf(t, quarters(800, 600, 255, 30), 0), 128, Info{Mime: JPEG, W: 128, H: 96}, "rgbw"},
		"a photo upside down":                    {jpegOf(t, quarters(800, 600, 255, 30), 3), 128, Info{Mime: JPEG, W: 128, H: 96}, "wbgr"},
		"a photo mirrored":                       {jpegOf(t, quarters(800, 600, 255, 30), 2), 128, Info{Mime: JPEG, W: 128, H: 96}, "grwb"},
		"a photo mirrored upside down":           {jpegOf(t, quarters(800, 600, 255, 30), 4), 128, Info{Mime: JPEG, W: 128, H: 96}, "bwrg"},
		"a photo transposed":                     {jpegOf(t, quarters(800, 600, 255, 30), 5), 128, Info{Mime: JPEG, W: 128, H: 171}, "rbgw"},
		"a photo turned right":                   {jpegOf(t, quarters(800, 600, 255, 30), 6), 128, Info{Mime: JPEG, W: 128, H: 171}, "brwg"},
		"a photo transversed":                    {jpegOf(t, quarters(800, 600, 255, 30), 7), 128, Info{Mime: JPEG, W: 128, H: 171}, "wgbr"},
		"a photo turned left":                    {jpegOf(t, quarters(800, 600, 255, 30), 8), 128, Info{Mime: JPEG, W: 128, H: 171}, "gwrb"},
		"a photo narrow as shown":                {jpegOf(t, quarters(800, 250, 255, 30), 6), 256, Info{Mime: JPEG, W: 250, H: 800}, "brwg"},
		"a GIF's first frame, on its canvas":     {canvas(part, part), 128, Info{Mime: PNG, W: 128, H: 96}, "r---"},
		"a WebP, which isn't decoded here":       {[]byte(padTo("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x3f\x06\x00\x83\x03\x00", 90<<10)), 64, Info{}, ""},
		"a PNG cut short":                        {pngOf(t, quarters(1000, 600, 255, 30))[:100<<10], 64, Info{}, ""},
		"a PNG of a header that says too much":   {[]byte(pngHead(60000, 60000)), 64, Info{}, ""},
		"a JPEG cut short":                       {jpegOf(t, quarters(800, 600, 255, 30), 0)[:20<<10], 64, Info{}, ""},
		"a GIF that says it is wider than it is": {canvas(part)[:200], 64, Info{}, ""},
	} {
		in, _ := Sniff(c.src)
		out, err := Copy(ctx, c.src, c.w)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if c.want == (Info{}) {
			if !bytes.Equal(out, c.src) {
				t.Errorf("%s: %d bytes, want the picture itself (%d)", name, len(out), len(c.src))
			}
			continue
		}
		got, _ := Sniff(out)
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
		if c.show != "" {
			if s := corners(t, out); s != c.show {
				t.Errorf("%s: shows %s, want %s", name, s, c.show)
			}
		}
		if in.W >= in.H != (got.W >= got.H) || got.W > in.W {
			t.Errorf("%s: %d × %d of a picture said to be %d × %d", name, got.W, got.H, in.W, in.H)
		}
	}
}

// A picture no copy can be made of is refused where it is too heavy to be
// sent itself, and what it is refused for says so; none of it costs what its
// header asks for.
func TestCopyRefused(t *testing.T) {
	heavy := strings.Repeat("\x00", unscaled)
	chunk := func(kind string, data string) string {
		return be32s(uint32(len(data))) + kind + data + be32s(crc32.ChecksumIEEE([]byte(kind+data)))
	}
	pngSays := func(w, h uint32, depth, colour, lace byte) string {
		return "\x89PNG\r\n\x1a\n" + chunk("IHDR", be32s(w)+be32s(h)+string([]byte{depth, colour, 0, 0, lace})) + chunk("IDAT", "x")
	}
	jpegSays := func(w, h int, kind byte, more, comps string) string {
		s := []byte{0xff, kind, 0, byte(8 + len(comps)), 8, 0, 0, 0, 0, byte(len(comps) / 3)}
		binary.BigEndian.PutUint16(s[5:], uint16(h))
		binary.BigEndian.PutUint16(s[7:], uint16(w))
		return "\xff\xd8" + more + string(s) + comps + "\xff\xda\x00\x02"
	}
	const c420, c444 = "\x01\x22\x00\x02\x11\x00\x03\x11\x00", "\x01\x11\x00\x02\x11\x00\x03\x11\x00"
	for name, c := range map[string]struct {
		src  string
		says string
	}{
		"WebP":                                   {padTo("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x3f\x06\x00\x83\x03\x00", 64), "WebP"},
		"3.6 billion pixels":                     {pngSays(60000, 60000, 8, 6, 0), "60000 × 60000"},
		"one row of 50 million":                  {pngSays(49_000_000, 1, 1, 0, 0), "49000000 × 1"},
		"under the pixels, 16 bits a colour":     {pngSays(5000, 5000, 16, 6, 0), "5000 × 5000"},
		"under the pixels, interlaced":           {pngSays(5000, 5000, 8, 6, 1), "5000 × 5000"},
		"few bytes a pixel, but a copy as large": {pngSays(1024, 48000, 8, 0, 0), "1024 × 48000"},
		"a palette it does not have":             {pngSays(900, 900, 8, 3, 0), "broken"},
		"a photo, progressive":                   {jpegSays(6000, 6000, 0xc2, "", c420), "6000 × 6000"},
		"a photo, RGB by its Adobe segment":      {jpegSays(7000, 7000, 0xc0, "\xff\xee\x00\x0eAdobe\x00\x64\x00\x00\x00\x00\x00", c444), "7000 × 7000"},
		"a photo that hides its frame":           {jpegSays(6000, 6000, 0xc2, "\xff\x00", c420), "6000 × 6000"},
		"a PNG broken in its pixels":             {pngSays(900, 900, 8, 6, 0), "broken"},
		"a GIF with no frame":                    {"GIF89a\xff\xff\xff\xff\x00\x00\x00;", "65535 × 65535"},
		"a JPEG of nothing but its first bytes":  {"\xff\xd8\xff\xe0", "broken"},
	} {
		src := []byte(c.src + heavy)
		var was, is runtime.MemStats
		runtime.ReadMemStats(&was)
		_, err := Copy(ctx, src, 1024)
		runtime.ReadMemStats(&is)
		if !errors.Is(err, ErrNoCopy) || errors.Is(err, ErrTooLong) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want it refused for %q", name, err, c.says)
		}
		if took := is.TotalAlloc - was.TotalAlloc; took > 8<<20 {
			t.Errorf("%s: refusing it took %d MB", name, took>>20)
		}
	}
	if _, err := Copy(ctx, []byte(svg), 64); !errors.Is(err, ErrNotPicture) {
		t.Errorf("an SVG: %v", err)
	}
}

// What people do have is under the limits, at every width: an 8K screen, a
// 48 megapixel photo held upright.
func TestAffordable(t *testing.T) {
	for name, c := range map[string]struct {
		w, h, orient int
		perPixel     float64
	}{"8K": {7680, 4320, 1, 4}, "a photo": {8064, 6048, 6, 1.5}} {
		for _, w := range Widths {
			dw, dh := fit(c.w, c.h, c.orient, w)
			if !affordable(image.Config{Width: c.w, Height: c.h}, c.perPixel, c.orient, dw, dh) {
				t.Errorf("%s: no copy %d wide", name, w)
			}
		}
	}
}

// What a decoder is let take is at least what it takes: for each kind of
// header, the memory decoding asked for is within what was reckoned.
func TestBytesPerPixel(t *testing.T) {
	const w, h = 1200, 900
	gray := image.NewGray(image.Rect(0, 0, w, h))
	deep := image.NewNRGBA64(image.Rect(0, 0, w, h))
	pal := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White})
	var g bytes.Buffer
	if err := gif.Encode(&g, pal, nil); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string][]byte{
		"PNG, RGBA": pngOf(t, quarters(w, h, 100, 0)), "PNG, RGB": pngOf(t, quarters(w, h, 255, 0)), "PNG, gray": pngOf(t, gray), "PNG, 16 bits": pngOf(t, deep), "PNG, a palette": pngOf(t, pal),
		"JPEG": jpegOf(t, quarters(w, h, 255, 0), 0), "JPEG, gray": jpegOf(t, gray, 0), "GIF": g.Bytes(),
	} {
		i, _ := Sniff(src)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		var was, is runtime.MemStats
		runtime.ReadMemStats(&was)
		if _, _, err := image.Decode(bytes.NewReader(src)); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&is)
		took, reckoned := float64(is.TotalAlloc-was.TotalAlloc), w*h*bytesPerPixel(src, i.Mime, cfg)
		if took > reckoned+1<<20 || took < reckoned/3 {
			t.Errorf("%s: decoding took %.1f MB, reckoned %.1f", name, took/1e6, reckoned/1e6)
		}
	}
}

// A copy ends with its request, in the middle of a picture whose bytes ask
// for hours of work within its pixels: a progressive JPEG of empty scans.
func TestCopyEndsWithItsRequest(t *testing.T) {
	var scans strings.Builder
	scans.WriteString("\xff\xd8\xff\xc2\x00\x0b\x08\x0f\xa0\x0f\xa0\x01\x01\x11\x00")   // 4000 × 4000, gray
	scans.WriteString("\xff\xc4\x00\x14\x10\x01" + strings.Repeat("\x00", 15) + "\xe0") // one code: end of a band of 2¹⁴ blocks
	scans.WriteString("\xff\xc4\x00\x14\x00\x01" + strings.Repeat("\x00", 15) + "\x00") // DC: no difference
	scans.WriteString("\xff\xda\x00\x08\x01\x01\x00\x00\x00\x00" + strings.Repeat("\x00", 4000*4000/64/8+2))
	for range 60000 {
		scans.WriteString("\xff\xda\x00\x08\x01\x01\x00\x01\x3f\x00" + strings.Repeat("\x00", 32))
	}
	src := []byte(scans.String())
	c, cancel := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, cancel)
	began := time.Now()
	_, err := Copy(c, src, 64)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v after %s, want it cancelled", err, time.Since(began))
	}
	if d := time.Since(began); d < 90*time.Millisecond || d > 5*time.Second {
		t.Fatalf("it ended after %s", d)
	}
	// nobody cancels it: it is given up, and said to be for its time
	defer func(d time.Duration) { decodeTime = d }(decodeTime)
	decodeTime = 100 * time.Millisecond
	if _, err := Copy(ctx, src, 64); !errors.Is(err, ErrNoCopy) || !errors.Is(err, ErrTooLong) {
		t.Fatalf("a picture that takes too long: %v", err)
	}
}

func FuzzCopy(f *testing.F) {
	small := quarters(40, 30, 255, 30)
	var g bytes.Buffer
	_ = gif.Encode(&g, small, nil)
	var p, j bytes.Buffer
	_ = png.Encode(&p, quarters(40, 30, 90, 30))
	_ = jpeg.Encode(&j, small, nil)
	for _, b := range [][]byte{p.Bytes(), j.Bytes(), g.Bytes(), append([]byte("\xff\xd8"+exif(6)), j.Bytes()[2:]...)} {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		src := append(b, make([]byte, smallAsIs)...) // so that a copy is made
		out, err := Copy(ctx, src, 64)
		if err != nil {
			if !errors.Is(err, ErrNotPicture) {
				t.Fatal(err)
			}
			return
		}
		if i, ok := Sniff(out); !ok || i.W > 64 && !bytes.Equal(out, src) {
			t.Fatalf("a copy of %d × %d", i.W, i.H)
		}
	})
}

func BenchmarkCopy(b *testing.B) {
	var src bytes.Buffer
	_ = png.Encode(&src, quarters(2880, 1800, 255, 6))
	for _, w := range []int{64, 512, 2048} {
		b.Run(fmt.Sprint(w), func(b *testing.B) {
			for b.Loop() {
				if _, err := Copy(ctx, src.Bytes(), w); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
