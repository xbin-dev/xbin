package tileicon

// png.go — an icon.png is read twice over before Go's decoder sees it:
// its chunks are walked (every length inside the file, every checksum
// right, the header first, an image, an end) and its header is held to
// what an icon is — square, 256 to 1024 pixels a side, 8-bit RGB or RGBA
// or a palette, still — so the decoder is only ever asked for at most
// 1024×1024 pixels whatever the compressed data claims (Go's decoder
// stops at that and refuses "too much pixel data"). Nothing after the
// end chunk is read: a PNG that is also a ZIP or an HTML page is a PNG
// here, and what is served is xbind's own encoding of its pixels.

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/draw"
	"image/png"
)

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// pngInfo is what the chunk walk learned.
type pngInfo struct {
	Side       int
	Interlaced bool
	end        int // the offset just past the IEND chunk
}

// checkPNG walks b's chunks and holds its header to the icon rules. It
// reads no pixel data.
func checkPNG(b []byte) (pngInfo, *Problem) {
	var info pngInfo
	bad := func(format string, a ...any) (pngInfo, *Problem) { return info, problem(PNGName, format, a...) }
	if len(b) > MaxPNGBytes {
		return info, tooBig(PNGName, int64(len(b)))
	}
	if !bytes.HasPrefix(b, pngSignature) {
		return bad("icon.png is not a PNG (it doesn't start with a PNG's signature)")
	}
	off, n := len(pngSignature), 0
	var sawIHDR, sawIDAT, sawPLTE bool
	var colorType byte
	for {
		if len(b)-off < 12 {
			return bad("icon.png is cut short: it ends before its end chunk (IEND)")
		}
		length := binary.BigEndian.Uint32(b[off:])
		typ := string(b[off+4 : off+8])
		if length > uint32(len(b)-off-12) {
			return bad("icon.png is cut short: its %q chunk runs past the end of the file", typ)
		}
		data := b[off+8 : off+8+int(length)]
		crc := binary.BigEndian.Uint32(b[off+8+int(length):])
		if crc32.ChecksumIEEE(b[off+4:off+8+int(length)]) != crc {
			return bad("icon.png is damaged: its %q chunk's checksum is wrong", typ)
		}
		for _, c := range []byte(typ) {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
				return bad("icon.png is damaged: a chunk's name isn't letters")
			}
		}
		n++
		off += 12 + int(length)
		if n == 1 && typ != "IHDR" {
			return bad("icon.png is damaged: it doesn't start with its header chunk (IHDR)")
		}
		switch typ {
		case "IHDR":
			if sawIHDR || length != 13 {
				return bad("icon.png is damaged: its header chunk (IHDR) is malformed")
			}
			sawIHDR = true
			w, h := binary.BigEndian.Uint32(data[0:]), binary.BigEndian.Uint32(data[4:])
			depth, ct := data[8], data[9]
			colorType = ct
			if data[10] != 0 || data[11] != 0 || data[12] > 1 {
				return bad("icon.png is damaged: its header names an unknown compression, filter or interlace method")
			}
			info.Interlaced = data[12] == 1
			if w != h {
				return bad("icon.png is %d×%d: an icon is square (%d×%d is the size to make)", w, h, RecommendedPNGSide, RecommendedPNGSide)
			}
			if w < MinPNGSide {
				return bad("icon.png is %d×%d: an icon PNG is at least %d×%d (%d×%d is the size to make)", w, h, MinPNGSide, MinPNGSide, RecommendedPNGSide, RecommendedPNGSide)
			}
			if w > MaxPNGSide {
				return bad("icon.png is %d×%d: an icon PNG is at most %d×%d (%d×%d is the size to make)", w, h, MaxPNGSide, MaxPNGSide, RecommendedPNGSide, RecommendedPNGSide)
			}
			info.Side = int(w)
			switch {
			case (ct == 2 || ct == 6) && depth == 8: // RGB, RGBA
			case ct == 3 && (depth == 1 || depth == 2 || depth == 4 || depth == 8): // a palette
			case (ct == 2 || ct == 6) && depth == 16:
				return bad("icon.png has 16 bits per channel: save it with 8 (RGB or RGBA)")
			case ct == 0 || ct == 4:
				return bad("icon.png is greyscale: save it as 8-bit RGB or RGBA")
			default:
				return bad("icon.png's header is invalid (colour type %d with bit depth %d)", ct, depth)
			}
		case "acTL", "fcTL", "fdAT":
			return bad("icon.png is animated (an APNG): an icon is a still picture")
		case "PLTE":
			sawPLTE = true
		case "IDAT":
			sawIDAT = true
		case "IEND":
			if !sawIDAT {
				return bad("icon.png has no image data (no IDAT chunk)")
			}
			if colorType == 3 && !sawPLTE {
				return bad("icon.png is damaged: it uses a palette but has none (no PLTE chunk)")
			}
			info.end = off
			return info, nil
		default:
			if typ[0] >= 'A' && typ[0] <= 'Z' { // a critical chunk this reader doesn't know
				return bad("icon.png has a chunk %q a PNG reader must understand and none does", typ)
			}
		}
	}
}

// decodePNG checks b (checkPNG), decodes it with Go's decoder and answers
// its pixels, premultiplied.
func decodePNG(b []byte) (*image.RGBA, *Problem) {
	info, p := checkPNG(b)
	if p != nil {
		return nil, p
	}
	img, err := png.Decode(bytes.NewReader(b[:info.end]))
	if err != nil {
		return nil, problem(PNGName, "icon.png is damaged: %v", err)
	}
	if r := img.Bounds(); r.Dx() != info.Side || r.Dy() != info.Side {
		return nil, problem(PNGName, "icon.png is damaged: it decodes to %d×%d", r.Dx(), r.Dy())
	}
	out := image.NewRGBA(image.Rect(0, 0, info.Side, info.Side))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out, nil
}

// tooBig is the problem of an icon file of size bytes over its name's limit.
func tooBig(name string, size int64) *Problem {
	limit, words := MaxPNGBytes, "1 MiB"
	if name == SVGName {
		limit, words = MaxSVGBytes, "64 KiB"
	}
	return problem(name, "%s is %d bytes: an icon's %s is at most %s (%d bytes)", name, size, name, words, limit)
}

// maxBytes is the size limit of an icon file called name.
func maxBytes(name string) int {
	if name == SVGName {
		return MaxSVGBytes
	}
	return MaxPNGBytes
}
