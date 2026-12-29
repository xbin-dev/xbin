// thumb.go — GET /runs/{id}/thumb?path=[&v=]&w=[&h=][&fmt=]: a sized copy of an
// image session file, for chat previews that should not pull a 12 MB photo.
//
// Same access as /raw (a viewer of the run). PNG, JPEG and GIF (its first
// frame) are decoded here, by the standard library; TIFF (its first page),
// BMP and WebP by the process that reads documents (docproc.go), where
// golang.org/x/image does it. Anything else — SVG, a text file — is 415 and
// the client falls back to /raw or a file chip. The image is
// fitted inside w × h (never enlarged), box-filtered row by row (no second
// full-size copy), turned as a JPEG's EXIF orientation says (the pixels of a
// phone photo are often stored sideways), and written as the source's format
// — PNG for PNG and GIF, JPEG for JPEG — or as `fmt` asks. A source that
// already fits and is in the wanted format is served as it is (a viewer
// applies its orientation).
//
// fmt=auto (D417) is what a page asks for its previews with: the lightest
// form a picture has at that width, by the rules xbind's own previews of a
// session's pictures have. w goes up to the next of thumbWidths, so what
// several boxes ask for is made once; the copy is a JPEG at quality 70
// where every pixel is opaque (a screenshot's preview is a third of its
// PNG), else a PNG; a picture already that narrow and at most 32 KiB is
// served as it is; and a WebP, or one that can't be scaled here (too many
// pixels, broken), as it is up to 256 KiB: a larger one that can't be is
// 422, and the page keeps its plate until the person opens the picture
// itself (/raw).
//
// Caps: w and h are clamped to [16, 2048] (w defaults to 320, h to 4·w);
// an image whose decoded size would pass thumbMaxDecode (by its header,
// before decoding) is 422; two decodes run at a time. Results are cached in
// memory by the file's blob — blobs are immutable, so a file overwritten at
// the same path is a new blob — and carry an ETag, so a client revalidates
// with If-None-Match and gets 304.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // registers the decoder
	"image/jpeg"
	"image/png"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
	_ "golang.org/x/image/bmp" // …and these: otherPicture
	_ "golang.org/x/image/webp"
)

const (
	thumbMinSide     = 16
	thumbMaxSide     = 2048
	thumbDefaultW    = 320
	thumbMaxDecode   = 100 << 20 // bytes a decoded source may take
	thumbMaxPixels   = 50_000_000
	thumbJPEGQuality = 82
	thumbMaxCached   = 2 << 20 // a bigger result is made again rather than kept

	thumbAutoQuality = 70
	thumbAutoAsIs    = 32 << 10  // a picture that fits already: no larger than this as it is
	thumbAutoPlain   = 256 << 10 // one that can't be scaled: no larger than this
)

// thumbWidths are the widths of fmt=auto.
var thumbWidths = []int{64, 128, 256, 512, 1024, 2048}

var (
	thumbs   = newBlobCache(24 << 20) // key → encoded thumbnail
	thumbSem = make(chan struct{}, 2)

	errThumbFormat = errors.New("not an image this backend can scale (PNG, JPEG, GIF, WebP, TIFF or BMP)")
	errThumbLarge  = errors.New("image too large to scale")
	errThumbBroken = errors.New("undecodable image")
)

// thumbReq is one request, normalized.
type thumbReq struct {
	w, h int
	fmt  string // "", "png", "jpeg", "auto"
}

func parseThumbReq(r *http.Request) (thumbReq, error) {
	q := r.URL.Query()
	side := func(name string, def int) (int, error) {
		s := q.Get(name)
		if s == "" {
			return def, nil
		}
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%s must be a positive integer", name)
		}
		return max(thumbMinSide, min(n, thumbMaxSide)), nil
	}
	w, err := side("w", thumbDefaultW)
	if err != nil {
		return thumbReq{}, err
	}
	f := strings.ToLower(q.Get("fmt"))
	if f == "auto" {
		w = thumbWidths[min(sort.SearchInts(thumbWidths, w), len(thumbWidths)-1)]
	}
	h, err := side("h", min(4*w, thumbMaxSide))
	if err != nil {
		return thumbReq{}, err
	}
	switch f {
	case "", "png", "jpeg", "auto":
	case "jpg":
		f = "jpeg"
	default:
		return thumbReq{}, fmt.Errorf("fmt must be png, jpeg or auto")
	}
	return thumbReq{w: w, h: h, fmt: f}, nil
}

func handleThumb(w http.ResponseWriter, r *http.Request) {
	tr, err := parseThumbReq(r)
	if err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	f := askedFile(w, r) // ?path=, and ?v= an earlier version (files_shown.go)
	if f == nil {
		return
	}
	if !f.Binary || !strings.HasPrefix(f.Mime, "image/") && !otherPictureName.MatchString(f.Path) {
		xbin.WriteError(w, http.StatusUnsupportedMediaType, errThumbFormat.Error())
		return
	}
	if f.Bytes == 0 {
		docRefuse(w, errDocEmpty)
		return
	}
	key := fmt.Sprintf("%s|%d|%d|%s", f.Blob, tr.w, tr.h, tr.fmt)
	sum := sha256.Sum256([]byte(key))
	etag := `"th-` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		h.Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	out, ok := thumbs.get(key)
	if !ok {
		var asIs bool
		out, asIs, err = makeShown(r.Context(), f, tr)
		switch {
		case errors.Is(err, errThumbFormat):
			xbin.WriteError(w, http.StatusUnsupportedMediaType, err.Error())
			return
		case errors.Is(err, errThumbLarge), errors.Is(err, errThumbBroken):
			xbin.WriteError(w, http.StatusUnprocessableEntity, err.Error())
			return
		case err != nil: // (it isn't the picture)
			docRefuse(w, err)
			return
		}
		if !asIs && len(out) <= thumbMaxCached { // the source is in the blob cache already
			thumbs.put(key, out)
		}
	}
	h.Set("Content-Type", http.DetectContentType(out)) // (one of the four: its magic says it)
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(out)
}

// makeShown makes the copy of a picture that tr asks for, here or where
// documents are read. A picture for there is loaded in its turn: a scan is a
// hundred megabytes. What can't be decoded there is what it was before it
// was tried: a browser may show it (a WebP that moves, for one).
func makeShown(ctx context.Context, f *ReplFile, tr thumbReq) (out []byte, asIs bool, err error) {
	webp := f.Mime == "image/webp" || strings.EqualFold(path.Ext(f.Path), ".webp")
	if !(webp && tr.fmt == "auto" && f.Bytes <= thumbAutoPlain) && (otherPictureName.MatchString(f.Path) || otherPictureMime[f.Mime]) {
		doc := agent.asDoc(f)
		if isScan(f) {
			doc = agent.asScan(f)
		}
		var ok bool
		out, err = docOnce(ctx, doc, personsTurn, "picture", pictureArgs{tr.w, tr.h, tr.fmt}, &ok)
		var e *docError
		switch {
		case !errors.As(err, &e), e.Code >= 500: // (it isn't the picture)
			return out, false, err
		case webp && tr.fmt == "auto", e.Code == http.StatusRequestEntityTooLarge, e == errDocMemory, e == errDocSlow:
			return nil, false, errThumbLarge
		case isScan(f) && e.Code != http.StatusUnsupportedMediaType:
			return nil, false, fmt.Errorf("%w: %v", errThumbBroken, err)
		}
		return nil, false, errThumbFormat
	}
	src, err := agent.readBlob(ctx, f.Blob)
	if err != nil {
		return nil, false, err
	}
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-ctx.Done():
		return nil, false, errDocBusy
	}
	if out, asIs, err = makeThumb(src, tr); err != nil && tr.fmt == "auto" {
		out, asIs, err = plainPicture(src, err)
	}
	return out, asIs, err
}

// plainPicture is a picture fmt=auto can't scale (why), as it is where it is
// light enough for a preview. Anything that is none of the four types stays
// refused: an SVG is a document.
func plainPicture(src []byte, why error) ([]byte, bool, error) {
	mime, _, _ := sniffPicture(src)
	switch {
	case mime == "":
		return nil, false, why
	case len(src) <= thumbAutoPlain:
		return src, true, nil
	case errors.Is(why, errThumbFormat): // (a WebP: too large to send unasked, not a type to fall back from)
		return nil, false, errThumbLarge
	}
	return nil, false, why
}

// opaque: every pixel is.
func opaque(m *image.RGBA) bool {
	for i := 3; i < len(m.Pix); i += 4 {
		if m.Pix[i] != 0xFF {
			return false
		}
	}
	return true
}

// otherPicture: one that the standard library doesn't decode and
// golang.org/x/image does: a TIFF (a scan, mostly), a BMP, a WebP. Only the
// process that reads documents has those decoders at work (docProcHere):
// there is no need for them beside everybody's conversations.
func otherPicture(b []byte) bool {
	return isTIFF(b) || bytes.HasPrefix(b, []byte("BM")) ||
		len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
}

var (
	otherPictureName = regexp.MustCompile(`(?i)\.(tiff?|bmp|webp)$`)
	otherPictureMime = map[string]bool{"image/tiff": true, "image/bmp": true, "image/x-ms-bmp": true, "image/webp": true}
)

type pictureArgs struct {
	W   int    `json:"w"`
	H   int    `json:"h"`
	Fmt string `json:"fmt"`
}

// docOpPicture is makeThumb of the document.
func docOpPicture(_ context.Context, d *docHand, raw json.RawMessage) (any, []byte, error) {
	var q pictureArgs
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, nil, err
	}
	out, _, err := makeThumb(d.data, thumbReq{w: q.W, h: q.H, fmt: q.Fmt})
	switch { // (makeShown knows it by that)
	case errors.Is(err, errThumbLarge):
		err = &docError{err.Error(), http.StatusRequestEntityTooLarge}
	case errors.Is(err, errThumbFormat):
		err = &docError{err.Error(), http.StatusUnsupportedMediaType}
	}
	return true, out, err
}

// pictureConfig is image's, but for a TIFF: how large its first page is as it
// is shown.
func pictureConfig(src []byte) (cfg image.Config, format string, err error) {
	if !isTIFF(src) {
		return image.DecodeConfig(bytes.NewReader(src))
	}
	s, err := openScan(src)
	if err == nil {
		cfg.Width, cfg.Height = s.pages[0].shape()
		err = s.pages[0].err
	}
	return cfg, "tiff", err
}

func isTIFF(b []byte) bool {
	return bytes.HasPrefix(b, []byte("II*\x00")) || bytes.HasPrefix(b, []byte("MM\x00*"))
}

// makeThumb scales an encoded image into tr's box. asIs: it already fit, and
// out is src.
func makeThumb(src []byte, tr thumbReq) (out []byte, asIs bool, err error) {
	most := int64(thumbMaxDecode)
	if docProcHere {
		most *= 2 // (it has its own memory: a colour scan of 600 dots an inch)
	} else if otherPicture(src) {
		return nil, false, errThumbFormat
	}
	if isTIFF(src) {
		out, err = thumbOfScan(src, tr)
		return out, false, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, false, errThumbFormat
		}
		return nil, false, fmt.Errorf("%w: %v", errThumbBroken, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, false, fmt.Errorf("%w: %dx%d", errThumbBroken, cfg.Width, cfg.Height)
	}
	px := int64(cfg.Width) * int64(cfg.Height)
	if px > thumbMaxPixels || px*decodedBytesPerPixel(format, cfg) > most {
		return nil, false, fmt.Errorf("%w: %dx%d", errThumbLarge, cfg.Width, cfg.Height)
	}
	unseen := format == "bmp" // (which is heavy: never as it is)
	if unseen && tr.fmt == "" {
		tr.fmt = "auto"
	}
	want := tr.fmt
	if want == "" || want == "auto" {
		want = "png"
		if format == "jpeg" {
			want = "jpeg"
		}
	}
	// A photo's EXIF orientation says how it is shown (a viewer of the
	// original applies it): fit what is shown, and turn the result so.
	orient := 1
	if format == "jpeg" {
		orient = jpegOrientation(src)
	}
	sw, sh := cfg.Width, cfg.Height
	if orient >= 5 {
		sw, sh = sh, sw
	}
	fits := false
	if dw, dh := fitInside(sw, sh, tr.w, tr.h); dw == sw && dh == sh {
		fits = tr.fmt == "auto" && !unseen
		if fits && len(src) <= thumbAutoAsIs || !fits && want == format {
			return src, true, nil // already small enough, and in the wanted format
		}
	}
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", errThumbBroken, err)
	}
	// A GIF's first frame may be smaller than its canvas: scale what decoded.
	b := img.Bounds()
	sw, sh = b.Dx(), b.Dy()
	if orient >= 5 {
		sw, sh = sh, sw
	}
	dw, dh := fitInside(sw, sh, tr.w, tr.h)
	if orient >= 5 {
		dw, dh = dh, dw // scale the stored image, then turn it
	}
	out, err = writePicture(orientRGBA(boxDownscale(img, dw, dh), orient), tr.fmt, want)
	if err == nil && fits && len(out) >= len(src) {
		return src, true, nil // as wide as it was asked for, and lighter as it is
	}
	return out, false, err
}

// thumbOfScan is makeThumb of a TIFF, which no browser but Safari shows as it
// is: of its first page.
func thumbOfScan(src []byte, tr thumbReq) ([]byte, error) {
	var m *image.RGBA
	s, err := openScan(src)
	if err == nil {
		w, h := s.pages[0].shape()
		w, h = fitInside(max(w, 1), max(h, 1), tr.w, tr.h)
		m, err = s.pages[0].draw(context.Background(), w, h)
	}
	switch err {
	case nil:
		return writePicture(m, orStr(tr.fmt, "auto"), tr.fmt)
	case errScanLarge:
		return nil, errThumbLarge
	case errScanKind, errScanNot:
		return nil, errThumbFormat
	}
	return nil, fmt.Errorf("%w: %v", errThumbBroken, err)
}

// writePicture is a scaled picture as a PNG or a JPEG: want, or what how
// "auto" chooses.
func writePicture(m *image.RGBA, how, want string) ([]byte, error) {
	quality, level := thumbJPEGQuality, png.BestSpeed
	if how == "auto" {
		quality, level, want = thumbAutoQuality, png.DefaultCompression, "png"
		if opaque(m) {
			want = "jpeg"
		}
	}
	var buf bytes.Buffer
	if want != "jpeg" {
		err := (&png.Encoder{CompressionLevel: level}).Encode(&buf, m)
		return buf.Bytes(), err
	}
	flattenOnWhite(m)
	err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: quality})
	return buf.Bytes(), err
}

// decodedBytesPerPixel estimates what the decoder will allocate, from the
// header alone.
func decodedBytesPerPixel(format string, cfg image.Config) int64 {
	if format == "jpeg" {
		return 2 // YCbCr, subsampled (4:4:4 is 3; CMYK JPEGs are rare)
	}
	if _, ok := cfg.ColorModel.(color.Palette); ok {
		return 1
	}
	switch cfg.ColorModel {
	case color.GrayModel:
		return 1
	case color.Gray16Model:
		return 2
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel, color.YCbCrModel, color.NYCbCrAModel:
		return 4
	}
	return 8
}

// fitInside scales w×h down (never up) to fit in bw×bh, keeping the aspect.
func fitInside(w, h, bw, bh int) (int, int) {
	if w <= bw && h <= bh {
		return w, h
	}
	// scale = min(bw/w, bh/h), in integers
	if int64(bw)*int64(h) <= int64(bh)*int64(w) {
		return bw, max(1, int(int64(h)*int64(bw)/int64(w)))
	}
	return max(1, int(int64(w)*int64(bh)/int64(h))), bh
}

// boxDownscale averages each destination pixel's source box (premultiplied,
// so transparency averages right). One source row is converted at a time.
func boxDownscale(src image.Image, dw, dh int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	col := make([]int, sw)   // source x → destination x
	width := make([]int, dw) // source columns per destination column
	for x := range sw {
		col[x] = x * dw / sw
		width[col[x]]++
	}
	acc := make([]uint64, dw*4)
	row := image.NewRGBA(image.Rect(0, 0, sw, 1))
	flush := func(dy, rows int) {
		o := dst.PixOffset(0, dy)
		for dx := range dw {
			n := uint64(width[dx] * rows)
			for c := range 4 {
				dst.Pix[o+dx*4+c] = uint8((acc[dx*4+c] + n/2) / n)
				acc[dx*4+c] = 0
			}
		}
	}
	cur, rows := 0, 0
	for sy := range sh {
		if dy := sy * dh / sh; dy != cur {
			flush(cur, rows)
			cur, rows = dy, 0
		}
		draw.Draw(row, row.Bounds(), src, image.Pt(b.Min.X, b.Min.Y+sy), draw.Src)
		p := row.Pix
		for x := range sw {
			i, j := col[x]*4, x*4
			acc[i] += uint64(p[j])
			acc[i+1] += uint64(p[j+1])
			acc[i+2] += uint64(p[j+2])
			acc[i+3] += uint64(p[j+3])
		}
		rows++
	}
	flush(cur, rows)
	return dst
}

// flattenOnWhite composites a premultiplied image over white (JPEG has no
// alpha; left alone, transparent pixels would turn black).
func flattenOnWhite(m *image.RGBA) {
	for i := 0; i+3 < len(m.Pix); i += 4 {
		a := m.Pix[i+3]
		if a == 0xFF {
			continue
		}
		k := 0xFF - a
		m.Pix[i] += k
		m.Pix[i+1] += k
		m.Pix[i+2] += k
		m.Pix[i+3] = 0xFF
	}
}

// jpegOrientation reads the EXIF orientation (1–8) from a JPEG's APP1
// segment; 1 when there is none or it cannot be read.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(b) && b[i] == 0xFF; {
		marker, n := b[i+1], int(b[i+2])<<8|int(b[i+3])
		if marker == 0xDA || n < 2 || i+2+n > len(b) { // start of scan: no more headers
			return 1
		}
		seg := b[i+4 : i+2+n]
		if marker == 0xE1 && len(seg) > 6 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

// tiffOrientation finds tag 0x0112 in IFD0 of a TIFF header.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var u16 func([]byte) int
	var u32 func([]byte) int
	switch string(t[:2]) {
	case "II":
		u16 = func(p []byte) int { return int(p[0]) | int(p[1])<<8 }
		u32 = func(p []byte) int { return u16(p) | u16(p[2:])<<16 }
	case "MM":
		u16 = func(p []byte) int { return int(p[0])<<8 | int(p[1]) }
		u32 = func(p []byte) int { return u16(p)<<16 | u16(p[2:]) }
	default:
		return 1
	}
	off := u32(t[4:])
	if off < 8 || off+2 > len(t) {
		return 1
	}
	count := u16(t[off:])
	for k := range count {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if u16(t[e:]) == 0x0112 && u16(t[e+2:]) == 3 { // orientation, SHORT
			if o := u16(t[e+8:]); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

// orientRGBA turns a stored image into how EXIF orientation o shows it.
func orientRGBA(m *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return m
	}
	rw, rh := m.Rect.Dx(), m.Rect.Dy()
	ow, oh := rw, rh
	if o >= 5 {
		ow, oh = rh, rw
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		for x := range ow {
			var sx, sy int
			switch o {
			case 2: // mirrored
				sx, sy = rw-1-x, y
			case 3: // upside down
				sx, sy = rw-1-x, rh-1-y
			case 4: // mirrored, upside down
				sx, sy = x, rh-1-y
			case 5: // transposed
				sx, sy = y, x
			case 6: // turned 90° clockwise to show
				sx, sy = y, rh-1-x
			case 7: // transversed
				sx, sy = rw-1-y, rh-1-x
			case 8: // turned 90° counter-clockwise to show
				sx, sy = rw-1-y, x
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], m.Pix[m.PixOffset(sx, sy):][:4])
		}
	}
	return out
}
