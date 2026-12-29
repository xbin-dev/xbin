// pages_draw.go — what GET /runs/{id}/pages and /page answer (files_pages.go):
// the size of every page of a PDF, and a page as a picture, drawn by PDFium on
// white paper, with its annotations and its form's fields, and written the
// lightest way that keeps text sharp.
//
// A page of text has few colours: the ink, a link's blue, and the shades
// between them and the paper. As a PNG of at most 256 colours it is a third
// of the full-colour PNG, lighter than a JPEG, and has none of a JPEG's grey
// specks around the letters. A page with a soft shade over some area keeps
// its colours, for the steps of a palette show in one; a page with a photo,
// or a scan, is a JPEG.
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
)

const (
	pageSizing      = 8 * time.Second // to measure pages; those after it are taken to be as the last one
	pageMaxPixels   = 12 << 20        // of one picture: 48 MiB while it is drawn
	pageMaxSide     = 16384           // a JPEG's side ends at 65535, a browser's canvas before that
	pageJPEGQuality = 82
	pageMaxColours  = 4096 // a page with more than this is no page of text
	pageNear        = 8    // steps of 255 a colour may move to be one of few
)

var errPageDraw = errors.New("this page can't be drawn")

// pageList is GET /pages.
type pageList struct {
	Version int          `json:"version"`
	Pages   int          `json:"pages"`
	Sizes   [][2]float64 `json:"sizes"` // width and height in points, turned as the page is shown; at most pdfMaxPages
}

// measurePages is the size of every page as it is shown, as a pageList.
func measurePages(ctx context.Context, inst pdfium.Pdfium, ref references.FPDF_DOCUMENT, pages int) ([]byte, error) {
	l := pageList{Pages: pages, Sizes: make([][2]float64, 0, min(pages, pdfMaxPages))}
	size := [2]float64{612, 792} // of a page that doesn't say, or can't be read: as the one before it, or US Letter as PDFium has it
	begun := time.Now()
	for i := range min(pages, pdfMaxPages) {
		if ctx.Err() != nil {
			return nil, errPageSlow
		}
		if i == 0 || time.Since(begun) < pageSizing {
			r, err := inst.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{Document: ref, Index: i})
			if err == nil && r.Width > 0 && r.Height > 0 && !math.IsInf(r.Width+r.Height, 0) {
				size = [2]float64{pageSide(r.Width, r.Height), pageSide(r.Height, r.Width)}
			}
		}
		l.Sizes = append(l.Sizes, size)
	}
	return json.Marshal(l)
}

// pageSide is a page's side for its reader's layout, which divides by it: at
// least a thousandth of the other, and never 0.
func pageSide(side, other float64) float64 {
	return max(math.Round(max(side, other/1000)*100)/100, 0.01)
}

// pagePixels is how large a page of pw × ph points is drawn to be w pixels
// wide: smaller, in the page's proportions, where its height would make the
// picture too large.
func pagePixels(pw, ph float64, w int) (int, int) {
	scale := float64(w) / pw
	scale = min(scale, pageMaxSide/ph, math.Sqrt(pageMaxPixels/(pw*ph)))
	px := func(v float64) int { return min(max(1, int(math.Round(v*scale))), pageMaxSide) }
	return px(pw), px(ph)
}

// drawPage draws page i (from 0) as wide as w allows. The pixels are a copy:
// the instance may go before they are written as a file.
func drawPage(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, i, w int) (*image.RGBA, error) {
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: i}}
	size, err := inst.GetPageSize(&requests.GetPageSize{Page: page})
	if err != nil {
		return nil, err
	}
	if !(size.Width > 0 && size.Height > 0) || math.IsInf(size.Width*size.Height, 0) {
		return nil, errPageDraw
	}
	pw, ph := pagePixels(size.Width, size.Height, w)
	// Not RenderPageInPixels: a page PDFium says has transparency (one that
	// blends its colours: few do) is drawn on nothing there, not on paper, and
	// what it blends with is then missing.
	bm, err := inst.FPDFBitmap_Create(&requests.FPDFBitmap_Create{Width: pw, Height: ph})
	if err != nil {
		return nil, err
	}
	defer inst.FPDFBitmap_Destroy(&requests.FPDFBitmap_Destroy{Bitmap: bm.Bitmap})
	if _, err := inst.FPDFBitmap_FillRect(&requests.FPDFBitmap_FillRect{Bitmap: bm.Bitmap, Width: pw, Height: ph, Color: 0xFFFFFFFF}); err != nil {
		return nil, err
	}
	flags := enums.FPDF_RENDER_FLAG_ANNOT | enums.FPDF_RENDER_FLAG_REVERSE_BYTE_ORDER // (reversed: red first, as Go has it)
	if _, err := inst.FPDF_RenderPageBitmap(&requests.FPDF_RenderPageBitmap{Bitmap: bm.Bitmap, Page: page, SizeX: pw, SizeY: ph, Flags: flags}); err != nil {
		return nil, err
	}
	if t, err := inst.FPDF_GetFormType(&requests.FPDF_GetFormType{Document: doc}); err == nil && t.FormType != enums.FPDF_FORMTYPE_NONE {
		drawFields(inst, doc, page, bm.Bitmap, pw, ph, flags)
	}
	stride, err := inst.FPDFBitmap_GetStride(&requests.FPDFBitmap_GetStride{Bitmap: bm.Bitmap})
	if err != nil {
		return nil, err
	}
	buf, err := inst.FPDFBitmap_GetBuffer(&requests.FPDFBitmap_GetBuffer{Bitmap: bm.Bitmap})
	if err != nil {
		return nil, err
	}
	if stride.Stride < 4*pw || len(buf.Buffer) < stride.Stride*ph { // (there was no memory for it)
		return nil, errPageDraw
	}
	m := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for y := range ph {
		copy(m.Pix[y*m.Stride:][:4*pw], buf.Buffer[y*stride.Stride:])
	}
	return m, nil
}

// drawFields draws what a form's fields hold; the page without them is still
// worth showing, so what goes wrong here is let go. The callbacks are those
// PDFium asks for before it does anything: a page that is only drawn has no
// cursor, no timer and nothing to run.
func drawFields(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, page requests.Page, bm references.FPDF_BITMAP, pw, ph int, flags enums.FPDF_RENDER_FLAG) {
	form, err := inst.FPDFDOC_InitFormFillEnvironment(&requests.FPDFDOC_InitFormFillEnvironment{Document: doc, FormFillInfo: structs.FPDF_FORMFILLINFO{
		FFI_Invalidate:         func(references.FPDF_PAGE, float64, float64, float64, float64) {},
		FFI_SetCursor:          func(enums.FXCT) {},
		FFI_SetTimer:           func(int, func(int)) int { return 0 },
		FFI_KillTimer:          func(int) {},
		FFI_GetLocalTime:       func() structs.FPDF_SYSTEMTIME { return structs.FPDF_SYSTEMTIME{} },
		FFI_GetPage:            func(references.FPDF_DOCUMENT, int) *references.FPDF_PAGE { return nil },
		FFI_GetRotation:        func(references.FPDF_PAGE) enums.FPDF_PAGE_ROTATION { return 0 },
		FFI_ExecuteNamedAction: func(string) {},
	}})
	if err != nil {
		return
	}
	_, _ = inst.FPDF_FFLDraw(&requests.FPDF_FFLDraw{FormHandle: form.FormHandle, Bitmap: bm, Page: page, SizeX: pw, SizeY: ph, Flags: flags})
	_, _ = inst.FPDFDOC_ExitFormFillEnvironment(&requests.FPDFDOC_ExitFormFillEnvironment{FormHandle: form.FormHandle})
}

// encodePage writes a drawn page as a PNG or a JPEG, whichever is lighter.
// Every pixel of m is opaque from here on.
func encodePage(m *image.RGBA) ([]byte, error) {
	var out bytes.Buffer
	if few := fewColours(m); few != nil {
		if err := png.Encode(&out, few); err != nil {
			return nil, err
		}
		if out.Len() <= len(m.Pix)/64 { // half a bit a pixel: no JPEG of text is less
			return out.Bytes(), nil
		}
	}
	var asJPEG bytes.Buffer
	if err := jpeg.Encode(&asJPEG, m, &jpeg.Options{Quality: pageJPEGQuality}); err != nil {
		return nil, err
	}
	if out.Len() > 0 && out.Len() <= asJPEG.Len() {
		return out.Bytes(), nil
	}
	return asJPEG.Bytes(), nil
}

// colourCount counts a picture's colours: a table with room for twice
// pageMaxColours, looked up from the colour's hash on.
type colourCount struct {
	colour [2 * pageMaxColours]uint32 // as the pixel's bytes are; 0: free (every pixel has its fourth byte set)
	n      [2 * pageMaxColours]int32
	as     [2 * pageMaxColours]uint8 // its place in the palette…
	moved  [2 * pageMaxColours]bool  // …which holds another colour, near to it
	used   int
}

func (t *colourCount) slot(c uint32) int {
	i := int(c*2654435761>>19) % len(t.colour)
	for t.colour[i] != c && t.colour[i] != 0 {
		i = (i + 1) % len(t.colour)
	}
	return i
}

// apart is how far two colours are from each other: the most any of red,
// green and blue differs.
func apart(a, b uint32) int {
	d := 0
	for s := 0; s < 24; s += 8 {
		x := int(a>>s&0xFF) - int(b>>s&0xFF)
		d = max(d, x, -x)
	}
	return d
}

// fewColours is m with at most 256 colours: each colour is its own where
// there are no more; else what a page has much of stays as it is, and the
// shades at the letters' edges may move by a few steps of 255, which nobody
// sees. Where it would be seen it is m as it is, and nil where m has too many
// colours for a PNG. It sets m's fourth bytes (PDFium leaves them open).
func fewColours(m *image.RGBA) image.Image {
	t := &colourCount{}
	last, at := uint32(0), 0
	full := false
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i+3] = 0xFF
		if full {
			continue
		}
		c := binary.LittleEndian.Uint32(m.Pix[i:])
		if c != last {
			if at = t.slot(c); t.colour[at] == 0 {
				t.colour[at] = c
				t.used++
				full = t.used > pageMaxColours
			}
			last = c
		}
		t.n[at]++
	}
	if full {
		return nil
	}
	palette := t.palette(len(m.Pix) / 4)
	if palette == nil {
		return m
	}
	out := image.NewPaletted(m.Rect, palette)
	pixel := func(i int) uint32 { return binary.LittleEndian.Uint32(m.Pix[4*i:]) }
	last = 0
	row := m.Rect.Dx()
	soft := 0 // pixels moved amid others that are moved and nearly the same: there the eye sees each step
	for i := range out.Pix {
		c := pixel(i)
		if c != last {
			last, at = c, t.slot(c)
		}
		out.Pix[i] = t.as[at]
		if t.moved[at] && i >= 2*row {
			left, above := pixel(i-2), pixel(i-2*row) // (not those beside it: that near to each other are a letter's shades too)
			if apart(c, left) <= pageNear && apart(c, above) <= pageNear && t.moved[t.slot(left)] && t.moved[t.slot(above)] {
				soft++
			}
		}
	}
	if soft > len(out.Pix)/1000 {
		return m
	}
	return out
}

// palette chooses at most 256 of the counted colours of a picture of all
// pixels, and gives every colour its place in it.
func (t *colourCount) palette(all int) color.Palette {
	order := make([]int, 0, t.used)
	for i, c := range t.colour {
		if c != 0 {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int {
		if t.n[a] != t.n[b] {
			return int(t.n[b]) - int(t.n[a])
		}
		return int(int64(t.colour[a]) - int64(t.colour[b]))
	})
	try := func(within int) []uint32 {
		var chosen []uint32
		for _, i := range order {
			c := t.colour[i]
			best, near := -1, within+1
			// (much of the page: a faint stripe behind a table is only a few steps from white)
			if within > 0 && int(t.n[i]) < all/1000 {
				for k, p := range chosen {
					if d := apart(c, p); d < near {
						best, near = k, d
					}
				}
			}
			t.moved[i] = best >= 0
			if best < 0 {
				if len(chosen) == 256 {
					return nil
				}
				chosen = append(chosen, c)
				best = len(chosen) - 1
			}
			t.as[i] = uint8(best)
		}
		return chosen
	}
	for _, within := range []int{0, 4, pageNear} {
		if within == 0 && t.used > 256 {
			continue
		}
		if chosen := try(within); chosen != nil {
			p := make(color.Palette, len(chosen))
			for i, c := range chosen {
				p[i] = color.RGBA{uint8(c), uint8(c >> 8), uint8(c >> 16), 0xFF}
			}
			return p
		}
	}
	return nil
}
