// sheet_open.go — a workbook (.xlsx) opened to be looked at (D442): its sheets
// by name, the texts they share, its styles, and how a part of the package is
// read. The cells of a sheet are sheet_read.go's.
//
// Nothing here trusts the file: a part is counted while it is inflated, and the
// read stops when its context does.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	viewMaxStrings = 64 << 20  // the shared strings' XML
	viewMaxTexts   = 4_000_000 // of them
	viewMaxStyles  = 1_000_000 // tags in the styles' part: the 64,000 a workbook can have are half a million
	viewMaxNames   = 10_000
)

var (
	errSheetLocked = errors.New("protected by a password")
	errSheetOld    = errors.New("an older .xls workbook: save it as .xlsx to see it here")
	errSheetNot    = errors.New("not an Excel workbook")
	errSheetBig    = errors.New("too large to show")
)

// viewBook is a workbook opened to be looked at. Its methods are not for
// several goroutines at once (sheet_http.go holds its lock).
type viewBook struct {
	calcTook time.Duration // what its calculations took together (sheet_calc.go)
	pastTook time.Duration // and going through sheets past what is kept of them (sheet_past.go)
	sheets   []*viewSheet
	active   int
	d1904    bool     // its dates count from 1904
	recalc   bool     // the results it holds for its formulas are not to be believed
	asShown  bool     // it calculates with its numbers as they are shown, rounded
	forModel bool     // it isn't read for a grid: rows and columns past what a page can show are kept too
	byHand   bool     // Excel calculates it only when it is told to
	scanned  bool     // its sheets were looked through for formulas, and for one that asks for the time (sheet_clock.go)
	clock    bool     // there is one
	strings  []string // the shared strings
	lost     bool     // they break off before their end: some cells' texts aren't there
	textSize int      // what they take together
	looks    *sheetLooks

	room []viewCell // of a large sheet that was let go of (sheet_room.go)

	names   []definedName
	calc    *sheetCalc // the calculation that isn't done yet (sheet_calc.go)
	now     time.Time  // what NOW() is: the same for all of its formulas
	clocked bool       // one of them asked for it
}

// definedName is a name the workbook gives to cells, a value or a formula.
type definedName struct {
	name, text string
	sheet      int // the only one it is known on (-1: all)
}

type viewSheet struct {
	Name   string `json:"name"`
	Hidden bool   `json:"hidden,omitempty"`
	Chart  bool   `json:"chart,omitempty"` // a chart alone, no cells
	part   string
	xml    uint64     // how large that says it is, inflated
	data   *sheetData // nil until it is read

	forms bool        // it has formulas (where the workbook was scanned)
	clock *clockCells // which results count on the clock (nil: not known)
}

// openSheets reads what a workbook is made of: its sheets by name, its
// shared strings and its styles. The cells are readSheet's. (All of it runs in
// a process of its own: docproc.go.)
func openSheets(ctx context.Context, data []byte) (*viewBook, error) {
	if !bytes.HasPrefix(data, []byte("PK")) {
		return nil, notSheets(data)
	}
	p, err := openOOX(ctx, data)
	if errors.Is(err, errDocTooBig) {
		return nil, errSheetBig
	}
	if err != nil {
		return nil, errSheetNot
	}
	main := "xl/workbook.xml"
	for _, r := range p.rels("") {
		if strings.HasSuffix(r.Type, "/officeDocument") && !r.External {
			main = r.Target
		}
	}
	src, err := p.read(main)
	if err != nil {
		if errors.Is(err, errDocTooBig) {
			return nil, errSheetBig
		}
		return nil, errSheetNot
	}
	rels := p.rels(main)
	b := &viewBook{active: -1}
	opens := 0      // the sheet it opens at is counted among all of them, those left out here too
	var order []int // for each sheet the workbook counts, which one it is here (-1: left out)
	var name *definedName
	err = walkXML(ctx, xmlText(src), func(w *xmlWalk, se xml.StartElement) error {
		switch se.Name.Local {
		case "definedName":
			if name = nil; len(b.names) < viewMaxNames {
				b.names = append(b.names, definedName{name: attr(se, "name"), sheet: -1})
				name = &b.names[len(b.names)-1]
				if s := attr(se, "localSheetId"); s != "" {
					if n, err := strconv.Atoi(s); err != nil || n < 0 || n >= len(order) || order[n] < 0 {
						name.name = "" // (of a sheet that isn't shown)
					} else {
						name.sheet = order[n]
					}
				}
			}
		case "workbookPr":
			b.d1904 = xmlTrue(attr(se, "date1904"))
		case "calcPr":
			b.recalc = xmlTrue(attr(se, "fullCalcOnLoad"))
			b.asShown = attr(se, "fullPrecision") != "" && !xmlTrue(attr(se, "fullPrecision"))
			b.byHand = attr(se, "calcMode") == "manual"
		case "workbookView":
			opens, _ = strconv.Atoi(attr(se, "activeTab"))
		case "sheet":
			if !w.in("sheets") || len(b.sheets) == docMaxEntries { // (each has a part of its own: there are no more)
				return nil
			}
			order = append(order, -1)
			r, ok := rels[relID(se)]
			if !ok || r.External {
				return nil
			}
			state := attr(se, "state")
			sh := &viewSheet{Name: clip(attr(se, "name"), 255), Hidden: state == "hidden" || state == "veryHidden", part: r.Target}
			switch {
			case strings.HasSuffix(r.Type, "/worksheet"):
				if f := p.find(r.Target); f != nil {
					sh.xml = f.UncompressedSize64
				}
			case strings.HasSuffix(r.Type, "/chartsheet"):
				sh.Chart = true
			default: // a macro sheet, a dialog
				return nil
			}
			if len(order)-1 == opens {
				b.active = len(b.sheets)
			}
			order[len(order)-1] = len(b.sheets)
			b.sheets = append(b.sheets, sh)
		}
		return nil
	}, nil, func(w *xmlWalk, t []byte) error {
		if name != nil && len(w.stack) > 0 && w.stack[len(w.stack)-1] == "definedName" && len(name.text)+len(t) <= formulaMost {
			name.text += string(t)
		}
		return nil
	})
	if err != nil || len(b.sheets) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errSheetNot
	}
	if b.active < 0 || b.sheets[b.active].Hidden || b.sheets[b.active].Chart {
		b.active = max(0, slices.IndexFunc(b.sheets, func(s *viewSheet) bool { return !s.Hidden && !s.Chart }))
	}
	one := map[string]string{} // (a file can name its strings a thousand times over)
	for _, r := range rels {
		if !r.External {
			one[path.Base(r.Type)] = r.Target
		}
	}
	if name, ok := one["sharedStrings"]; ok {
		if err := b.readStrings(ctx, p, name); err != nil {
			return nil, err
		}
	}
	styles, err := p.small(one["styles"], 8<<20) // (some have the same style sixty thousand times)
	if errors.Is(err, errSheetBig) || bytes.Count(styles, []byte("<")) > viewMaxStyles {
		return nil, errSheetBig // (without its styles a date is a number)
	}
	theme, _ := p.small(one["theme"], 1<<20)
	if len(theme) > 4<<20 {
		theme = nil
	}
	b.looks = newSheetLooks(styles, theme, b.d1904)
	return b, nil
}

// notSheets says what bytes that are no zip package are.
func notSheets(data []byte) error {
	if !bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
		return errSheetNot
	}
	// the older container: an encrypted .xlsx is kept in one, and so is an .xls
	if bytes.Contains(data, utf16le("EncryptedPackage")) {
		return errSheetLocked
	}
	if bytes.Contains(data, utf16le("Workbook")) || bytes.Contains(data, utf16le("Book")) {
		return errSheetOld
	}
	return errSheetNot
}

func utf16le(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// swell is how large a part may get when it is inflated: what a program wrote
// becomes thirty times as large at the most, and only a small one more. 250 KB
// can be made to become 250 MB: that took nine seconds to go through, and held
// nothing.
func swell(f *zip.File, small int64) int64 { return small + 40*int64(min(f.CompressedSize64, 1<<32)) }

// partXML opens a part to be read as it is inflated, at most limit bytes.
func (p *ooxPkg) partXML(name string, limit int64) (*xml.Decoder, func(), error) {
	x, done, err := p.partStream(name, limit)
	if err != nil {
		return nil, nil, err
	}
	return x.decoder(), done, nil
}

func (p *ooxPkg) partStream(name string, limit int64) (*xmlStream, func(), error) {
	f := p.find(name)
	if f == nil {
		return nil, nil, fmt.Errorf("the workbook has no %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, nil, err
	}
	return newXMLStream(&boundReader{r: rc, left: min(limit, swell(f, 16<<20))}), func() { rc.Close() }, nil
}

func (x *xmlStream) decoder() *xml.Decoder {
	d := xml.NewDecoder(x)
	d.Strict = false
	return d
}

// small is the XML of a part that is held whole; size: how large one may be
// however small it is in the file.
func (p *ooxPkg) small(name string, size int64) ([]byte, error) {
	if f := p.find(name); f != nil && int64(min(f.UncompressedSize64, 1<<40)) > swell(f, size) {
		return nil, errSheetBig
	}
	b, err := p.read(name)
	if errors.Is(err, errDocTooBig) {
		err = errSheetBig
	}
	if err != nil {
		return nil, err
	}
	return xmlText(b), nil
}

// boundReader stops a read that inflates past its limit, or into a tag that
// would (tagsFit).
type boundReader struct {
	r    io.Reader
	left int64
	tag  tagGauge
}

func (b *boundReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errSheetBig
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	if !b.tag.fit(p[:n]) {
		return 0, errSheetBig
	}
	return n, err
}

func xmlTrue(s string) bool { return s == "1" || s == "true" || s == "on" }

// _x000D_ is how a workbook writes a character XML can't hold, and _x005F_
// the underscore of a text that looks like one.
var escapedRE = regexp.MustCompile(`_x([0-9A-Fa-f]{4})_`)

func cellString(s string) string {
	if strings.Contains(s, "_x") {
		s = escapedRE.ReplaceAllStringFunc(s, func(m string) string {
			n, _ := strconv.ParseUint(m[2:6], 16, 32)
			return string(rune(n)) // (one that nobody sees is counted by LEN: sheet_look.go leaves it out)
		})
	}
	if len(s) > 4*viewMaxText {
		s = clip(s, 4*viewMaxText)
	}
	return s
}

// readStrings reads the texts the sheets share: each the runs of one entry,
// without the reading a Japanese text may carry (rPh).
func (b *viewBook) readStrings(ctx context.Context, p *ooxPkg, name string) error {
	b.lost = true // until their end is read
	d, done, err := p.partXML(name, viewMaxStrings)
	if err != nil {
		return nil // (named and not there)
	}
	defer done()
	var text strings.Builder
	var inText, inReading bool
	for n := 0; ; n++ {
		if n&0xFFF == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		tk, err := d.RawToken()
		if errors.Is(err, errSheetBig) || len(b.strings) > viewMaxTexts {
			return errSheetBig
		}
		if err != nil {
			return nil // (the end of the part, or a break: what came before it is there)
		}
		switch t := tk.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				text.Reset()
			case "rPh":
				inReading = true
			case "t":
				inText = !inReading
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				s := cellString(text.String())
				b.strings = append(b.strings, s)
				b.textSize += len(s) + 16
			case "rPh":
				inReading = false
			case "t":
				inText = false
			case "sst":
				b.lost = false
			}
		case xml.CharData:
			if inText {
				text.Write(t)
			}
		}
	}
}
