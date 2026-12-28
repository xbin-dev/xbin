package picture

import (
	"bytes"
	"context"
	"image"
	"image/gif"
	"strings"
	"testing"
	"time"
)

// Small: always xbind's own encoding, fitted in the square, turned as EXIF
// says, never enlarged.
func TestSmall(t *testing.T) {
	for name, c := range map[string]struct {
		src     []byte
		mime    string
		w, h    int
		corners string
	}{
		"a photo":               {jpegOf(t, quarters(400, 300, 255, 20), 0), JPEG, 128, 96, "rgbw"},
		"a tall one":            {jpegOf(t, quarters(300, 600, 255, 20), 0), JPEG, 64, 128, "rgbw"},
		"one turned by EXIF":    {jpegOf(t, quarters(400, 200, 255, 0), 6), JPEG, 64, 128, "brwg"},
		"a small one":           {pngOf(t, quarters(40, 40, 255, 0)), JPEG, 40, 40, "rgbw"},
		"a transparent one":     {pngOf(t, quarters(256, 256, 120, 0)), PNG, 128, 128, ""},
		"a narrow one, in full": {pngOf(t, quarters(64, 1024, 255, 0)), JPEG, 8, 128, ""},
	} {
		out, mime, err := Small(ctx, c.src, 128)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got, ok := Sniff(out)
		if !ok || got.Mime != c.mime || mime != c.mime || got.W != c.w || got.H != c.h || bytes.Equal(out, c.src) || len(out) > 128<<10 {
			t.Errorf("%s: %+v, %s, %d bytes; want %s %d × %d", name, got, mime, len(out), c.mime, c.w, c.h)
		}
		if c.corners != "" && corners(t, out) != c.corners {
			t.Errorf("%s: corners %s, want %s", name, corners(t, out), c.corners)
		}
		if bytes.Contains(out, []byte("Exif")) {
			t.Errorf("%s: carries the sender's metadata", name)
		}
	}
}

// What isn't taken, each with a reason and before anything decodes it.
func TestSmallRefuses(t *testing.T) {
	var g bytes.Buffer
	if err := gif.Encode(&g, quarters(20, 20, 255, 0), nil); err != nil {
		t.Fatal(err)
	}
	whole := pngOf(t, quarters(200, 200, 255, 60))
	for name, c := range map[string]struct {
		src []byte
		why string
	}{
		"nothing":              {nil, "neither a PNG nor a JPEG"},
		"words":                {[]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), "neither a PNG nor a JPEG"},
		"a GIF":                {g.Bytes(), "neither a PNG nor a JPEG"},
		"a WebP":               {[]byte("RIFF\x00\x00\x00\x00WEBPVP8L" + strings.Repeat("\x00", 40)), "WebP"},
		"too heavy":            {append(bytes.Clone(whole), make([]byte, SmallBytes)...), "over 256 KB"},
		"too large":            {[]byte(padTo(pngHead(SmallSide+1, 10), 64)), "at most 2048 a side"},
		"a bomb":               {[]byte(padTo(pngHead(1<<20, 1<<20), 64)), "at most 2048 a side"},
		"too narrow":           {pngOf(t, quarters(1000, 10, 255, 0)), "too narrow"},
		"cut short":            {whole[:len(whole)/2], "can't be decoded"},
		"a header, no picture": {[]byte("\x89PNG\r\n\x1a\nxxxxxxxxxxxxxxxxxxxx"), "header"},
	} {
		out, _, err := Small(ctx, c.src, 128)
		if err == nil || out != nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %d bytes, %v; want %q", name, len(out), err, c.why)
		}
	}
}

// One that would take too long is given up, and so is one whose request ends.
func TestSmallGivesUp(t *testing.T) {
	src := jpegOf(t, quarters(1200, 900, 255, 0), 0)
	was := decodeTime
	defer func() { decodeTime = was }()
	decodeTime = time.Nanosecond
	if _, _, err := Small(ctx, src, 128); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("too long: %v", err)
	}
	decodeTime = was
	over, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := Small(over, src, 128); err != context.Canceled {
		t.Fatalf("its request ended: %v", err)
	}
}

func FuzzSmall(f *testing.F) {
	f.Add([]byte(pngHead(4, 4)))
	f.Add([]byte("\xff\xd8\xff" + sof(4, 4)))
	f.Fuzz(func(t *testing.T, b []byte) {
		out, mime, err := Small(ctx, b, 128)
		if err != nil {
			return
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width > 128 || cfg.Height > 128 || mime != PNG && mime != JPEG {
			t.Fatalf("%d × %d %s: %v", cfg.Width, cfg.Height, mime, err)
		}
	})
}
