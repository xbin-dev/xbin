// tiff_read.go — a scan (TIFF), page by page, to look at: GET /runs/{id}/pages
// and /page (files_pages.go), and its first page for /thumb and in documents
// (thumb.go). An office scanner or a fax service puts all the pages of a
// document in one such file, each with a directory of its own that says what
// it is and where its strips (or tiles) are.
//
// golang.org/x/image/tiff reads the first page alone, and holds all of its
// pixels beside the file and a copy of its strip: more than 400 MB for a page
// in colour at 600 dots an inch. Here a page is unpacked row by row
// (tiff_unpack.go; a fax: tiff_fax.go) and made smaller as it comes
// (tiff_scale.go), so that no more of it is held than a row, or a strip
// that is a JPEG.
//
// Nothing here trusts the file: every place it names is looked for within it,
// a directory that is named twice ends the pages, and what is missing of a
// page is grey. It is read by a process of its own (docproc.go).
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
)

const (
	scanMaxPages   = 10_000
	scanMaxSide    = 1 << 20
	scanMaxPixels  = 250_000_000 // of a page: a drawing in A0 at 400 dots an inch. They are unpacked one after the other: it is time they take
	scanMaxSamples = 16
)

// What the samples of a pixel are (tag 262).
const (
	inkIsMore  = 0 // grey, 0 is white
	inkIsLess  = 1 // grey, 0 is black
	inkRGB     = 2
	inkPalette = 3
	inkCMYK    = 5
	inkYCbCr   = 6
)

var (
	errScanNot   = &docError{"not a TIFF", http.StatusUnsupportedMediaType}
	errScanKind  = &docError{"this kind of TIFF can't be shown", http.StatusUnsupportedMediaType}
	errScanLarge = &docError{"too large to show", http.StatusUnprocessableEntity}
)

type scan struct {
	data  []byte
	order binary.ByteOrder
	pages []*scanPage
}

// scanTag is an entry of a directory: how many values of which type, and
// where in the file they are.
type scanTag struct{ kind, n, at int }

type scanPage struct {
	s    *scan
	tags map[int]scanTag
	err  error // why it can't be shown

	w, h    int
	bits    int // of a sample
	samples int // of a pixel
	packed  int
	ink     int
	apart   bool // each sample of a pixel has strips of its own
	differs bool // a sample is how far it is from the one before it
	turned  int  // as an EXIF orientation
	tw, th  int  // a strip's size, or a tile's
	from, n []int
}

// openScan finds the pages of a TIFF. Of one that was cut off the page whose
// directory is missing counts too, as damaged, so that nobody takes those
// before it for all there were.
func openScan(data []byte) (*scan, error) {
	s := &scan{data: data, order: binary.LittleEndian}
	switch {
	case len(data) == 0:
		return nil, errDocEmpty
	case bytes.HasPrefix(data, []byte("II+\x00")), bytes.HasPrefix(data, []byte("MM\x00+")): // (BigTIFF, for more than 4 GB)
		return nil, errScanKind
	case !isTIFF(data) || len(data) < 8:
		return nil, errScanNot
	case data[0] == 'M':
		s.order = binary.BigEndian
	}
	seen := map[int]bool{}
	var small []*scanPage // copies of another page, to have a look at
	for at := s.long(4); at != 0 && !seen[at] && len(seen) < scanMaxPages; {
		seen[at] = true
		tags, next := s.directory(at)
		if tags == nil {
			if at < 64*len(data) { // (a place as far away as that was never one: some programs don't say that a page is the last, but leave there what they had)
				s.pages = append(s.pages, &scanPage{err: errDocBroken})
			}
			break
		}
		p := s.page(tags)
		switch {
		case p.w == 0 && len(s.pages) > 0: // (nor is one that says nothing of a picture)
			next = 0
		case p.one(254, 0)&5 != 0, p.one(255, 0) == 2: // made smaller, or a mask
			small = append(small, p)
		default:
			s.pages = append(s.pages, p)
		}
		at = next
	}
	if len(s.pages) == 0 {
		s.pages = small
	}
	if len(s.pages) == 0 {
		return nil, errDocBroken
	}
	return s, nil
}

func (s *scan) short(at int) int { return int(s.order.Uint16(s.data[at:])) }
func (s *scan) long(at int) int  { return int(s.order.Uint32(s.data[at:])) }

// scanSizes are how many bytes a value has, by its type.
var scanSizes = [...]int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4}

// directory reads the entries of the one at at (nil: it isn't in the file),
// and where the next one is (0: there is none).
func (s *scan) directory(at int) (tags map[int]scanTag, next int) {
	if at < 8 || at+2 > len(s.data) {
		return nil, 0
	}
	n := s.short(at)
	if at += 2; at+12*n > len(s.data) {
		return nil, 0
	}
	tags = make(map[int]scanTag, n)
	for range n {
		t := scanTag{kind: s.short(at + 2), n: s.long(at + 4), at: at + 8}
		if t.kind < len(scanSizes) {
			if t.n*scanSizes[t.kind] > 4 {
				t.at = s.long(at + 8)
			}
			tags[s.short(at)] = t
		}
		at += 12
	}
	if at+4 <= len(s.data) {
		next = s.long(at)
	}
	return tags, next
}

// bytes are a tag's, as many of them as there are, at most so many values.
func (p *scanPage) bytes(tag, most int) []byte {
	t := p.tags[tag]
	if t.at >= len(p.s.data) {
		return nil
	}
	b := p.s.data[t.at:]
	return b[:min(len(b), min(t.n, most)*scanSizes[t.kind])]
}

// ints are a tag's whole numbers.
func (p *scanPage) ints(tag, most int) []int {
	b, size := p.bytes(tag, most), 0
	switch p.tags[tag].kind {
	case 1:
		size = 1
	case 3:
		size = 2
	case 4, 13:
		size = 4
	default:
		return nil
	}
	out := make([]int, len(b)/size)
	for i := range out {
		switch size {
		case 1:
			out[i] = int(b[i])
		case 2:
			out[i] = int(p.s.order.Uint16(b[2*i:]))
		default:
			out[i] = int(p.s.order.Uint32(b[4*i:]))
		}
	}
	return out
}

func (p *scanPage) one(tag, def int) int {
	if v := p.ints(tag, 1); len(v) > 0 {
		return v[0]
	}
	return def
}

// ratio is a tag's, or 0.
func (p *scanPage) ratio(tag int) float64 {
	if b := p.bytes(tag, 1); p.tags[tag].kind == 5 && len(b) == 8 && p.s.order.Uint32(b[4:]) != 0 {
		return float64(p.s.order.Uint32(b)) / float64(p.s.order.Uint32(b[4:]))
	}
	return 0
}

// page is what a directory says of its picture. err says already where that
// can't be shown.
func (s *scan) page(tags map[int]scanTag) *scanPage {
	p := &scanPage{s: s, tags: tags}
	p.w, p.h, p.packed, p.turned = p.one(256, 0), p.one(257, 0), p.one(259, packedNot), p.one(274, 1)
	depths := p.ints(258, scanMaxSamples)
	if len(depths) == 0 {
		depths = []int{1}
	}
	p.bits, p.samples = depths[0], p.one(277, len(depths))
	fax := p.packed == packedRLE || p.packed == packedG3 || p.packed == packedG4
	usual := inkIsLess
	if p.samples >= 3 {
		usual = inkRGB
	} else if fax {
		usual = inkIsMore
	}
	p.ink = p.one(262, usual)
	p.apart = p.samples > 1 && p.one(284, 1) == 2
	p.tw, p.th = p.w, min(p.one(278, p.h), p.h)
	where, long := 273, 279
	if p.tags[322].n > 0 {
		p.tw, p.th, where, long = p.one(322, 0), p.one(323, 0), 324, 325
	}
	switch {
	case p.w <= 0 || p.h <= 0 || p.tw <= 0 || p.th <= 0 || where == 324 && min(p.tw, p.th) < 8:
		p.err = errDocBroken
		return p
	case max(p.w, p.h, p.tw, p.th) > scanMaxSide || p.w*p.h > scanMaxPixels:
		p.err = errScanLarge
		return p
	}
	p.err = p.kind(depths, fax)
	parts := p.across() * p.down()
	if p.apart {
		parts *= p.samples
	}
	p.from, p.n = p.ints(where, parts), p.ints(long, parts)
	return p
}

func (p *scanPage) grey() bool { return p.ink == inkIsMore || p.ink == inkIsLess }

func (p *scanPage) across() int { return (p.w + p.tw - 1) / p.tw }
func (p *scanPage) down() int   { return (p.h + p.th - 1) / p.th }

// kind is errScanKind for a picture of a kind that isn't read here.
func (p *scanPage) kind(depths []int, fax bool) error {
	least := 1 // samples
	switch p.ink {
	case inkIsMore, inkIsLess:
	case inkPalette:
		if p.bits > 8 || len(p.palette()) == 0 || p.packed == packedJPEG {
			return errScanKind
		}
	case inkRGB:
		least = 3
	case inkCMYK:
		least = 4
	case inkYCbCr:
		if least = 3; p.packed != packedJPEG || p.apart {
			return errScanKind
		}
	default:
		return errScanKind
	}
	for _, d := range depths {
		if d != p.bits {
			return errScanKind
		}
	}
	for _, f := range p.ints(339, scanMaxSamples) {
		if f != 1 && f != 4 { // (numbers below zero, or with a point: a map's heights)
			return errScanKind
		}
	}
	before := 1 // (what a sample is written by: with these alone, the others have none, whatever they say)
	if p.packed == packedLZW || p.packed == packedZip || p.packed == packedZip2 {
		before = p.one(317, 1)
	}
	p.differs = before == 2
	switch {
	case p.samples < least || p.samples > scanMaxSamples || least > 1 && p.bits < 8,
		p.bits != 1 && p.bits != 2 && p.bits != 4 && p.bits != 8 && p.bits != 16,
		fax && (p.bits != 1 || p.samples != 1), p.packed == packedJPEG && p.bits != 8,
		before > 2 || p.differs && p.bits < 8,
		p.across() > 1 && p.tw*p.bits%8 != 0:
		return errScanKind
	}
	switch p.packed {
	case packedNot, packedRLE, packedG3, packedG4, packedLZW, packedJPEG, packedZip, packedZip2, packedBits:
		return nil
	}
	return errScanKind
}

// size is how large a page is as it is shown, in points, or in pixels where
// the file doesn't say how many of them are an inch.
func (p *scanPage) size() (w, h float64) {
	w, h = float64(p.w), float64(p.h)
	if x, y := p.ratio(282), p.ratio(283); x > 0 && y > 0 && x < 8*y && y < 8*x {
		points := map[int]float64{2: 72, 3: 72 / 2.54}[p.one(296, 2)] // (none: it says only which shape a pixel has)
		if pw, ph := w*points/x, h*points/y; min(pw, ph) >= 5 {
			w, h = pw, ph
		} else { // (nor is a page as small as that: what a microscope saw, or a number nobody meant)
			h *= x / y
		}
	}
	if p.turned >= 5 && p.turned <= 8 {
		return h, w
	}
	return w, h
}

// wide is how many pixels it has from side to side as it is shown.
func (p *scanPage) wide() int {
	if p.turned >= 5 && p.turned <= 8 {
		return p.h
	}
	return p.w
}

// shape is how large it is in pixels as wide as its own, all of them square.
func (p *scanPage) shape() (w, h int) {
	pw, ph := p.size()
	w = p.wide()
	return w, int(float64(w)*ph/max(pw, 1e-9) + 0.5)
}

// --- what is asked of it --------------------------------------------------------------

type scanAsk struct {
	N    int `json:"n"`              // which page, 1-based; 0: the sizes of all
	W    int `json:"w"`              // how wide, at most
	Most int `json:"most,omitempty"` // how long its longer side is at most (0: as it comes)
}

// scanSaid comes with a page's picture.
type scanSaid struct {
	Pages int `json:"pages"`
}

// docOpScan answers GET /pages and GET /page for a TIFF, and doc_view.
func docOpScan(ctx context.Context, d *docHand, raw json.RawMessage) (any, []byte, error) {
	var q scanAsk
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, nil, err
	}
	s, err := openScan(d.data)
	if err != nil {
		return nil, nil, err
	}
	if q.N == 0 {
		l, err := s.sizes()
		return l, nil, err
	}
	if q.N > len(s.pages) {
		return nil, nil, &docError{errPageNone(len(s.pages)).Error(), http.StatusNotFound}
	}
	p := s.pages[q.N-1]
	if p.err != nil {
		return nil, nil, p.err
	}
	w, h := p.size()
	w, h = pageSide(w, h), pageSide(h, w)
	if q.Most > 0 {
		q.W = min(q.W, max(1, int(float64(q.Most)*w/max(w, h))))
	}
	dw, dh := pagePixels(w, h, min(q.W, p.wide())) // (never wider than it is)
	m, err := p.draw(ctx, dw, dh)
	if err != nil {
		return nil, nil, err
	}
	flattenOnWhite(m)
	out, err := encodePage(m)
	return scanSaid{len(s.pages)}, out, err
}

// sizes is GET /pages. A page that can't be read is as large as the one
// before it. Where none can, that is the answer.
func (s *scan) sizes() (*pageList, error) {
	l := &pageList{Pages: len(s.pages)}
	size, some := [2]float64{612, 792}, false
	for _, p := range s.pages[:min(len(s.pages), pdfMaxPages)] {
		if p.w > 0 && p.h > 0 {
			w, h := p.size()
			size = [2]float64{pageSide(w, h), pageSide(h, w)}
		}
		some = some || p.err == nil
		l.Sizes = append(l.Sizes, size)
	}
	first := s.pages[0]
	if first.err == nil && first.packed == packedJPEG { // (only the JPEG itself says of which kind it is)
		_, _, first.err = first.jpegOf(first.strip(0))
		some = first.err == nil || len(s.pages) > 1
	}
	if !some {
		return nil, first.err
	}
	return l, nil
}
