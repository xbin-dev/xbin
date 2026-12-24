package picture

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// The vectors are hack/chat-media.test.mjs's (web/chat/media-model.js
// `sniff`): what a client reads from a picture's bytes is what xbind says of
// them.

func be32s(n uint32) string {
	return string([]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
}
func padTo(s string, n int) string { return s + strings.Repeat("\x00", max(0, n-len(s))) }
func pngHead(w, h uint32) string {
	return padTo("\x89PNG\r\n\x1a\n"+be32s(13)+"IHDR"+be32s(w)+be32s(h)+"\x08\x06\x00\x00\x00", 64)
}
func sof(w, h int) string {
	return string([]byte{0xff, 0xc0, 0, 17, 8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), 3})
}
func exif(o byte) string {
	seg := "Exif\x00\x00" + "II" + string([]byte{42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, o, 0, 0, 0})
	return "\xff\xe1\x00" + string([]byte{byte(len(seg) + 2)}) + seg
}

const svg = `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`

func TestSniff(t *testing.T) {
	for name, c := range map[string]struct {
		b    string
		want Info // the zero Info: no picture
	}{
		"PNG":         {pngHead(1600, 900), Info{Mime: PNG, W: 1600, H: 900}},
		"GIF":         {padTo("GIF89a\x40\x01\xf0\x00", 64), Info{Mime: GIF, W: 320, H: 240}},
		"JPEG":        {padTo("\xff\xd8\xff\xe0\x00\x04\x00\x00"+sof(1280, 800), 64), Info{Mime: JPEG, W: 1280, H: 800}},
		"JPEG turned": {padTo("\xff\xd8"+exif(6)+sof(1280, 800), 96), Info{Mime: JPEG, W: 800, H: 1280}},
		"JPEG upside down: as wide as it is stored": {padTo("\xff\xd8"+exif(3)+sof(1280, 800), 96), Info{Mime: JPEG, W: 1280, H: 800}},
		"JPEG with no such orientation":             {padTo("\xff\xd8"+exif(9)+sof(1280, 800), 96), Info{Mime: JPEG, W: 1280, H: 800}},
		"WebP VP8X":                                 {padTo("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x3f\x06\x00\x83\x03\x00", 64), Info{Mime: WebP, W: 1600, H: 900}},
		"WebP VP8":                                  {padTo("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00\x00\x00\x00\x9d\x01\x2a\x40\x01\xf0\x00", 64), Info{Mime: WebP, W: 320, H: 240}},
		"WebP VP8L":                                 {padTo("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f"+string([]byte{319 & 0xff, 319>>8 | (239&3)<<6, 239 >> 2 & 0xff, 239 >> 10}), 64), Info{Mime: WebP, W: 320, H: 240}},

		// cut short or hostile: a type at most, never a size that isn't said, a panic or a loop
		"JPEG of fill bytes":        {"\xff\xd8\xff\xe1\x00\x00" + strings.Repeat("\xff", 40), Info{Mime: JPEG}},
		"JPEG cut in its EXIF":      {"\xff\xd8" + exif(6)[:14], Info{Mime: JPEG}},
		"JPEG without a frame":      {padTo("\xff\xd8\xff\xda", 64), Info{Mime: JPEG}},
		"JPEG no pixels high":       {padTo("\xff\xd8\xff\xe0\x00\x04\x00\x00"+sof(1280, 0), 64), Info{Mime: JPEG}},
		"JPEG segments of length 0": {"\xff\xd8" + strings.Repeat("\xff\xe2\x00\x00", 5000), Info{Mime: JPEG}},
		"PNG cut short":             {"\x89PNG\r\n\x1a\nshort", Info{Mime: PNG}},
		"PNG wider than a PNG is":   {pngHead(1<<31, 5), Info{Mime: PNG}},
		"WebP cut short":            {"RIFF\x00\x00\x00\x00WEBPVP8X", Info{Mime: WebP}},

		"SVG": {svg, Info{}}, "SVG as XML": {`<?xml version="1.0"?>` + svg, Info{}}, "PDF": {"%PDF-1.7 and more of it", Info{}},
		"BMP": {"BM and a bitmap header here", Info{}}, "nothing": {"", Info{}}, "a byte": {"\x89", Info{}},
	} {
		if got, ok := Sniff([]byte(c.b)); got != c.want || ok != (c.want.Mime != "") {
			t.Errorf("%s: %+v %v, want %+v", name, got, ok, c.want)
		}
	}
}

func TestOfBase64(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString
	b64 := func(s string) string { return enc([]byte(s)) }
	icc := strings.Repeat("\x07", 60000)
	long := "\xff\xd8\xff\xe2" + string([]byte{byte((len(icc) + 2) >> 8), byte((len(icc) + 2) & 255)}) + icc + sof(640, 480) + strings.Repeat("\x00", 64)
	wrap := func(s string) string { // as `base64` writes it, 76 to a line
		var b strings.Builder
		for len(s) > 76 {
			b.WriteString(s[:76] + "\r\n")
			s = s[76:]
		}
		return b.String() + s + "\n"
	}
	big := pngHead(10, 20) + strings.Repeat("\x01", 40001)
	for name, c := range map[string]struct {
		text string
		want Info
	}{
		"a small one":                         {b64(pngHead(10, 20)), Info{Mime: PNG, W: 10, H: 20, Bytes: 64}},
		"no padding":                          {strings.TrimRight(b64(pngHead(10, 20)), "="), Info{Mime: PNG, W: 10, H: 20, Bytes: 64}},
		"in lines":                            {wrap(b64(big)), Info{Mime: PNG, W: 10, H: 20, Bytes: len(big)}},
		"a size past a long preamble":         {b64(long), Info{Mime: JPEG, W: 640, H: 480, Bytes: len(long)}},
		"an SVG said to be a PNG":             {b64(svg + strings.Repeat(" ", 40)), Info{}},
		"not base64":                          {"not base64 at all, really!", Info{}},
		"nothing":                             {"", Info{}},
		"padding alone":                       {strings.Repeat("=", 40), Info{}},
		"a picture whose end is broken still": {b64(big) + "!", Info{Mime: PNG, W: 10, H: 20, Bytes: len(big)}},
	} {
		got, ok := OfBase64([]byte(c.text))
		if name == "a picture whose end is broken still" { // its size in bytes is a guess
			got.Bytes = c.want.Bytes
		}
		if got != c.want || ok != (c.want.Mime != "") {
			t.Errorf("%s: %+v %v, want %+v", name, got, ok, c.want)
		}
	}
	for _, text := range []string{b64(big), strings.TrimRight(b64(big), "="), wrap(b64(big))} {
		if b, err := Decode([]byte(text)); err != nil || !bytes.Equal(b, []byte(big)) {
			t.Errorf("Decode: %d bytes, %v; want %d", len(b), err, len(big))
		}
	}
	if _, err := Decode([]byte(b64(big) + "!")); err != ErrBase64 {
		t.Errorf("broken base64: %v", err)
	}
}

// Whatever the bytes, reading them ends, and says a size that is one.
func FuzzSniff(f *testing.F) {
	for _, s := range []string{pngHead(9, 9), "\xff\xd8" + exif(6) + sof(5, 7), "GIF89a\x40\x01\xf0\x00abcd", "RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f\x00\x00\x00\x00\x00\x00\x00"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if i, ok := Sniff(b); ok && (i.W < 0 || i.H < 0 || (i.W == 0) != (i.H == 0)) || !ok && i != (Info{}) {
			t.Fatalf("%q: %+v %v", b, i, ok)
		}
		OfBase64(b)
		readJPEG(append([]byte("\xff\xd8\xff"), b...))
	})
}
