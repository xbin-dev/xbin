package tileicon

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image/color"
	"image/png"
	"testing"
)

// The fuzz targets run what a tile's file meets: the checks, then the
// renderer or the decoder, the scaler and the encoder. Whatever the input,
// nothing panics, and an icon made is every size, each a PNG of that size.
// Seeds: below, and testdata/fuzz/<target>/. Run for minutes under the
// heavy lock: go test -run '^$' -fuzz FuzzSVGIcon -fuzztime 3m ./internal/tileicon/

func checkMade(t *testing.T, icon *Icon) {
	for _, n := range Sizes {
		cfg, err := png.DecodeConfig(bytes.NewReader(icon.PNG[n]))
		if err != nil || cfg.Width != n || cfg.Height != n {
			t.Fatalf("size %d: %v %v", n, cfg, err)
		}
	}
}

func FuzzSVGIcon(f *testing.F) {
	for _, s := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="8" height="8" fill="#f00"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M2 2h20v20H2z" stroke="#000" stroke-width="2" fill="none"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><defs><linearGradient id="g"><stop offset="0" stop-color="#fff"/><stop offset="1" stop-color="#000"/></linearGradient></defs><circle cx="8" cy="8" r="7" fill="url(#g)"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><filter id="f"><feGaussianBlur stdDeviation="2"/></filter><rect width="16" height="16" filter="url(#f)"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 16 16"><g id="a"><use xlink:href="#a"/></g><image href="file:///etc/passwd"/></svg>`,
		`<!DOCTYPE svg [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;">]><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">&b;</svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><style>@import url(x.css); rect{fill:red}</style><text>x</text><rect width="4" height="4" transform="rotate(45) scale(1e30)"/></svg>`,
	} {
		f.Add([]byte(s))
	}
	s := NewService(shared)
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = Lint(data, Safety)
		st, _ := examineBytes(SVGName, data)
		if !st.Has() {
			return
		}
		icon, p, _ := s.make(SVGName, data, Day)
		if p != nil {
			return
		}
		checkMade(t, icon)
	})
}

// fixCRCs recomputes every chunk's checksum, so the fuzzer's mutations
// inside chunks reach the header checks and the decoder instead of all
// stopping at the first checksum.
func fixCRCs(b []byte) []byte {
	b = bytes.Clone(b)
	off := len(pngSignature)
	for off+12 <= len(b) {
		n := int(binary.BigEndian.Uint32(b[off:]))
		if n < 0 || n > len(b)-off-12 {
			break
		}
		binary.BigEndian.PutUint32(b[off+8+n:], crc32.ChecksumIEEE(b[off+4:off+8+n]))
		off += 12 + n
	}
	return b
}

func FuzzPNGIcon(f *testing.F) {
	f.Add(encode(f, solid(256, color.NRGBA{255, 0, 0, 255})))
	f.Add(encode(f, gradient(256)))
	pal := pngOf(ihdr(256, 256, 1, 3, 0), chunk("PLTE", []byte{0, 0, 0, 255, 255, 255}), chunk("IDAT", zlibZeros(f, 257*32)), chunk("IEND", nil))
	f.Add(pal)
	f.Add(pngOf(ihdr(256, 256, 8, 6, 1), chunk("IDAT", zlibOf(f, adam7(gradient(256)))), chunk("IEND", nil)))
	f.Add(append(encode(f, gradient(256)), "PK\x03\x04<html>"...))
	f.Add(pngOf(ihdr(30000, 30000, 8, 6, 0), chunk("IDAT", zlibZeros(f, 1000)), chunk("IEND", nil)))
	s := NewService(shared)
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, b := range [][]byte{data, fixCRCs(data)} {
			st, _ := examineBytes(PNGName, b)
			if !st.Has() {
				continue
			}
			icon, p, _ := s.make(PNGName, b, Day)
			if p != nil {
				continue
			}
			checkMade(t, icon)
		}
	})
}
