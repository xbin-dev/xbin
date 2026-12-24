// Package picture reads the pictures an agent's calls answered with (D398,
// D416): what one is and how large by its first bytes (Sniff), and a small
// copy of it (Copy).
//
// The bytes are an agent's, so hostile. Nothing here believes what they
// were declared to be, and nothing is decoded before the header was held to
// a limit on pixels and on the memory their decoder takes.
package picture

import (
	"bytes"
	"encoding/base64"
	"errors"
)

// The types a picture may be: the ones every client draws. Nothing else is
// one, an SVG first of all (it is a document).
const (
	PNG  = "image/png"
	JPEG = "image/jpeg"
	GIF  = "image/gif"
	WebP = "image/webp"
)

// Info is what a picture's first bytes say.
type Info struct {
	Mime  string
	W, H  int // as it is shown: an EXIF turn applied; 0 not known
	Bytes int // of the picture itself (OfBase64)
}

// Sniff is what b's first bytes say; ok false: none of the four types. The
// rules are web/chat/media-model.js `sniff`'s, field by field: a client
// that gets a picture's bytes reads the same from them.
func Sniff(b []byte) (t Info, ok bool) {
	if len(b) < 12 {
		return Info{}, false
	}
	switch {
	case has(b, 0, "\x89PNG\r\n\x1a\n"):
		t.Mime = PNG
		if len(b) >= 24 && has(b, 12, "IHDR") {
			t.W, t.H = side(be32(b, 16)), side(be32(b, 20))
		}
	case has(b, 0, "GIF87a"), has(b, 0, "GIF89a"):
		t.Mime, t.W, t.H = GIF, le16(b, 6), le16(b, 8)
	case b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff:
		j := readJPEG(b)
		t.Mime, t.W, t.H = JPEG, j.w, j.h
		if j.orient >= 5 {
			t.W, t.H = j.h, j.w
		}
	case has(b, 0, "RIFF") && has(b, 8, "WEBP"):
		t.Mime = WebP
		t.W, t.H = webpSize(b)
	default:
		return Info{}, false
	}
	if t.W == 0 || t.H == 0 { // half a size is none
		t.W, t.H = 0, 0
	}
	return t, true
}

func has(b []byte, at int, s string) bool {
	return at >= 0 && len(b) >= at+len(s) && string(b[at:at+len(s)]) == s
}
func be16(b []byte, i int) int    { return int(b[i])<<8 | int(b[i+1]) }
func be32(b []byte, i int) uint32 { return uint32(be16(b, i))<<16 | uint32(be16(b, i+2)) }
func le16(b []byte, i int) int    { return int(b[i]) | int(b[i+1])<<8 }
func le32(b []byte, i int) uint32 { return uint32(le16(b, i)) | uint32(le16(b, i+2))<<16 }

// side is a PNG's width or height: at most 2³¹-1 by its rules.
func side(n uint32) int {
	if n > 1<<31-1 {
		return 0
	}
	return int(n)
}

// jpegHead is what a JPEG says before its first scan.
type jpegHead struct {
	w, h        int // as stored, 0 not known
	orient      int // EXIF, 1 to 8
	progressive bool
	planes      float64 // bytes a pixel takes in its decoded planes; 0 not known
	twice       bool    // CMYK, or RGB by its components' names: decoded, then copied to such pixels
}

// readJPEG walks a JPEG's segments up to its frame header (SOF).
func readJPEG(b []byte) jpegHead {
	j, odd := jpegHead{orient: 1}, false
	for i := 2; i+9 < len(b); {
		if b[i] != 0xff {
			return j
		}
		m := b[i+1]
		switch {
		case m == 0xff: // fill
			i++
			continue
		case m == 0x01 || (m >= 0xd0 && m <= 0xd8):
			i += 2
			continue
		case m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc:
			j.h, j.w, j.progressive = be16(b, i+5), be16(b, i+7), m == 0xc2
			if !odd {
				j.planes, j.twice = planes(b[i+9:]), b[i+9] == 4 || has(b, i+10, "R") && has(b, i+13, "G") && has(b, i+16, "B")
			}
			return j
		case m == 0xe1 && has(b, i+4, "Exif\x00\x00"):
			j.orient = orientation(b[i+10:])
		case m == 0: // a decoder may go on otherwise from here, to another header
			odd = true
		}
		i += 2 + be16(b, i+2)
	}
	return j
}

// planes is how many bytes a pixel takes in the planes image/jpeg decodes a
// frame of these components to (its makeImg); 0: not a frame it decodes.
func planes(b []byte) float64 {
	n := int(b[0])
	if len(b) < 1+3*n || (n != 1 && n != 3 && n != 4) {
		return 0
	}
	if n == 1 {
		return 1
	}
	h, v := func(k int) int { return int(b[2+3*k] >> 4) }, func(k int) int { return int(b[2+3*k] & 15) }
	if h(1)*v(1) == 0 {
		return 0
	}
	sum := 3.0 // sampled otherwise than below, it is spread to this
	if h(1) == h(2) && v(1) == v(2) && h(0)%h(1) == 0 && v(0)%v(1) == 0 {
		switch [2]int{h(0) / h(1), v(0) / v(1)} {
		case [2]int{1, 2}, [2]int{2, 1}:
			sum = 2
		case [2]int{2, 2}, [2]int{4, 1}:
			sum = 1.5
		}
	}
	if n == 4 {
		sum++
	}
	return sum
}

// orientation is the EXIF orientation a TIFF header holds: 1 to 8, 1 when
// it says none.
func orientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	u16, u32 := be16, be32
	if has(b, 0, "II") {
		u16, u32 = le16, le32
	}
	dir := int64(u32(b, 4))
	if dir+2 >= int64(len(b)) {
		return 1
	}
	at := int(dir)
	for k := range min(u16(b, at), 64) {
		e := at + 2 + k*12
		if e+10 > len(b) {
			break
		}
		if u16(b, e) == 0x0112 {
			if o := u16(b, e+8); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

func webpSize(b []byte) (w, h int) {
	if len(b) < 30 {
		return 0, 0
	}
	switch string(b[12:16]) {
	case "VP8X":
		return 1 + (int(b[24]) | int(b[25])<<8 | int(b[26])<<16), 1 + (int(b[27]) | int(b[28])<<8 | int(b[29])<<16)
	case "VP8L":
		return 1 + (int(b[22]&0x3f)<<8 | int(b[21])), 1 + (int(b[24]&0x0f)<<10 | int(b[23])<<2 | int(b[22]>>6))
	case "VP8 ":
		return le16(b, 26) & 0x3fff, le16(b, 28) & 0x3fff
	}
	return 0, 0
}

// How much of a picture's base64 is decoded to read its head: enough for
// all but a JPEG with a long preamble (an ICC profile, a thumbnail), and
// then for that one too.
const (
	headShort = 4096
	headLong  = 256 << 10
	minBase64 = 16 // shorter text is no picture
)

// OfBase64 is Sniff of base64 text, of which it decodes the head alone.
func OfBase64(text []byte) (Info, bool) {
	text = clean(text)
	if len(text) < minBase64 {
		return Info{}, false
	}
	t, ok := sniffHead(text, headShort)
	if ok && t.W == 0 && len(text) > headShort*4/3 {
		t, ok = sniffHead(text, headLong)
	}
	if !ok {
		return Info{}, false
	}
	t.Bytes = base64.RawStdEncoding.DecodedLen(len(unpad(text)))
	return t, true
}

func sniffHead(text []byte, n int) (Info, bool) {
	text = unpad(text[:min(len(text), (n+2)/3*4)])
	b := make([]byte, base64.RawStdEncoding.DecodedLen(len(text)))
	if _, err := base64.RawStdEncoding.Decode(b, text); err != nil {
		return Info{}, false
	}
	return Sniff(b)
}

// ErrBase64 is a picture whose text is not base64 all the way.
var ErrBase64 = errors.New("the picture's data is broken: it is not base64 all the way")

// Decode is base64 text's bytes: padded or not, spaces and line ends
// between skipped, as a browser reads a data: URL.
func Decode(text []byte) ([]byte, error) {
	text = unpad(clean(text))
	b := make([]byte, base64.RawStdEncoding.DecodedLen(len(text)))
	if _, err := base64.RawStdEncoding.Decode(b, text); err != nil {
		return nil, ErrBase64
	}
	return b, nil
}

// clean is text less the white space a browser skips in it.
func clean(text []byte) []byte {
	const space = " \t\r\n\f"
	for i := range len(space) {
		if bytes.IndexByte(text, space[i]) >= 0 {
			out := make([]byte, 0, len(text))
			for _, c := range text {
				if bytes.IndexByte([]byte(space), c) < 0 {
					out = append(out, c)
				}
			}
			return out
		}
	}
	return text
}

func unpad(text []byte) []byte {
	for range 2 {
		text = bytes.TrimSuffix(text, []byte("="))
	}
	return text
}
