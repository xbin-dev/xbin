// sheet_write_kept.go — what excelize would lose of a workbook (sheet_write).
// It holds a part as what it knows of it and writes that: a protected sheet
// lets people insert rows then, a filter isn't sorted any more, a drawing is
// without the shapes that stand on no cell. So of what went through it only
// that is taken which an op has changed, an element of a sheet or a part of
// the workbook; the rest is put back as it was, byte for byte.
package main

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// opChanges: which elements of its sheet's part an op changes.
var opChanges = map[string][]string{
	"set": {"sheetData"}, "formula": {"sheetData"}, "clear": {"sheetData"}, "style": {"sheetData"}, "height": {"sheetData"},
	"merge": {"sheetData", "mergeCells"}, "width": {"cols"}, "freeze": {"sheetViews"}, "filter": {"sheetData", "autoFilter"}, "chart": {"drawing"},
}

// The order that the elements of a sheet, a workbook and its styles have to
// stand in. (AlternateContent has a sheet's controls, or its objects.)
var (
	sheetOrder = strings.Fields(`sheetPr dimension sheetViews sheetFormatPr cols sheetData sheetCalcPr sheetProtection protectedRanges scenarios autoFilter sortState dataConsolidate customSheetViews
		mergeCells phoneticPr conditionalFormatting dataValidations hyperlinks printOptions pageMargins pageSetup headerFooter rowBreaks colBreaks customProperties cellWatches ignoredErrors smartTags
		drawing legacyDrawing legacyDrawingHF drawingHF picture oleObjects AlternateContent controls webPublishItems tableParts extLst`)
	bookOrder = strings.Fields(`fileVersion fileSharing workbookPr workbookProtection bookViews sheets functionGroups externalReferences definedNames calcPr oleSize customWorkbookViews pivotCaches
		smartTagPr smartTagTypes webPublishing fileRecoveryPr webPublishObjects extLst`)
	styleOrder = strings.Fields(`numFmts fonts fills borders cellStyleXfs cellXfs cellStyles dxfs tableStyles colors extLst`)
)

// excelizeDid is what the ops have changed since the workbook was opened in
// excelize.
type excelizeDid struct {
	sheets map[string][]string // by a sheet's name: the elements of its part
	charts map[string]int      // charts that were put on it
	book   []string            // the elements of the workbook's own part
	styles bool
}

// done notes what op has changed of a sheet.
func (e *excelizeDid) done(kind, sheet string) {
	if e.sheets == nil {
		e.sheets, e.charts = map[string][]string{}, map[string]int{}
	}
	e.sheets[sheet] = append(e.sheets[sheet], opChanges[kind]...)
	switch kind {
	case "chart":
		e.charts[sheet]++
	case "filter":
		e.book = append(e.book, "definedNames")
	case "style":
		e.styles = true
	}
}

// keep puts back into b, which excelize wrote, what it had no reason to change
// of was, which it was given.
func (b *bookParts) keep(ctx context.Context, was []byte, did *excelizeDid) error {
	old, err := openParts(ctx, was)
	if err != nil {
		return err
	}
	mend := map[string]func(old, now []byte) []byte{old.main: func(old, now []byte) []byte { return grafted(old, now, did.book, bookOrder) }}
	for _, s := range old.sheets {
		if !s.cells {
			continue
		}
		mend[old.key(s.part)] = func(old, now []byte) []byte { return grafted(old, now, did.sheets[s.name], sheetOrder) }
		if n := did.charts[s.name]; n > 0 {
			for _, r := range old.rels(s.part) {
				if strings.HasSuffix(r.Type, "/drawing") && !r.External {
					mend[old.key(r.Target)] = func(old, now []byte) []byte { return withAnchors(old, now, n) }
				}
			}
		}
	}
	for _, name := range docKeys(old.p.files) {
		f, g := old.p.files[name], b.p.find(name)
		if g == nil || g.CRC32 == f.CRC32 && g.UncompressedSize64 == f.UncompressedSize64 {
			continue
		}
		change := mend[name]
		switch low := strings.ToLower(name); {
		case change != nil:
		case low == "[content_types].xml", strings.HasSuffix(low, ".rels"), strings.HasSuffix(low, "/sharedstrings.xml"):
			continue // (these it may have added to)
		case did.styles && strings.HasSuffix(low, "/styles.xml"):
			change = func(old, now []byte) []byte { return grafted(old, now, styleOrder[:6], styleOrder) }
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		v, err := old.read(name)
		if err != nil {
			return err
		}
		if change != nil {
			now, err := b.read(name)
			if err != nil {
				return err
			}
			v = change(v, now)
		}
		b.put(b.key(name), v)
	}
	return nil
}

// xmlChild is an element right below the root of a part: all of it is
// b[at:end].
type xmlChild struct {
	name    string
	at, end int
}

// childrenOf are the elements right below a part's root, the root's own tag,
// and where the root ends (0: it has none in it).
func childrenOf(b []byte) (root tagScan, in []xmlChild, end int) {
	s := &tagScan{b: b}
	if !s.next() || s.closes || s.alone {
		return *s, nil, 0
	}
	root = *s
	for s.next() && !s.closes {
		at, name := s.at, string(s.name)
		s.content()
		in = append(in, xmlChild{name, at, s.end})
	}
	return root, in, s.at
}

// grafted is was with the elements of these names as they are in now.
func grafted(was, now []byte, names, order []string) []byte {
	root, had, end := childrenOf(was)
	from, has, _ := childrenOf(now)
	if end == 0 { // (a sheet of nothing at all)
		return now
	}
	place := func(name string) int { return slices.Index(order, name) }
	names = slices.Clone(names)
	slices.SortFunc(names, func(a, b string) int { return place(a) - place(b) })
	names = slices.Compact(names)
	p := &partPatch{b: was}
	put := func(at, to int, name string) {
		p.put(at, to, "")
		for _, c := range has {
			if c.name == name {
				p.graft(now[c.at:c.end], &from, &root)
			}
		}
	}
	for _, c := range had {
		for len(names) > 0 && place(c.name) > place(names[0]) { // (one it didn't have)
			put(c.at, c.at, names[0])
			names = names[1:]
		}
		if len(names) > 0 && c.name == names[0] {
			put(c.at, c.end, c.name)
			names = names[1:]
		}
	}
	for _, name := range names {
		put(end, end, name)
	}
	return p.bytes()
}

// graft adds an element that was in a part with the root from to one with the
// root to: with what the prefixes in it stand for, where that isn't what they
// stand for there. (It may be all of a sheet's cells: it isn't copied twice.)
func (p *partPatch) graft(el []byte, from, to *tagScan) {
	at := 1
	for at < len(el) && !isFormulaSpace(el[at]) && el[at] != '>' && el[at] != '/' {
		at++
	}
	p.out = append(p.out, el[:at]...)
	for i := from.at + 1 + len(from.prefix) + len(from.name); ; {
		name, a, z := nextAttr(from.b[:from.end], i)
		if z == 0 {
			break
		}
		i = z + 1
		prefix, own := bytes.CutPrefix(name, []byte("xmlns:"))
		if !own && string(name) != "xmlns" || own && !bytes.Contains(el, append(slices.Clone(prefix), ':')) {
			continue
		}
		if v := xmlPlain(from.b[a:z]); to.value(string(name)) != v {
			p.out = append(p.out, " "+string(name)+`="`+xmlAttrMarks.Replace(v)+`"`...)
		}
	}
	p.out = append(p.out, el[at:]...)
}

// withAnchors is a drawing as it was with the last n of what stands on cells
// in now, the charts that were put there, after all it had.
func withAnchors(was, now []byte, n int) []byte {
	root, had, end := childrenOf(was)
	from, has, _ := childrenOf(now)
	has = slices.DeleteFunc(has, func(c xmlChild) bool { return c.name != "twoCellAnchor" })
	if had == nil || len(has) < n {
		return now
	}
	id := 0
	for s := (&tagScan{b: was}); s.next(); {
		if s.is("cNvPr") {
			k, _ := strconv.Atoi(s.value("id"))
			id = max(id, k)
		}
	}
	p := &partPatch{b: was}
	p.put(end, end, "")
	for _, c := range has[len(has)-n:] {
		el := now[c.at:c.end]
		q := &partPatch{b: el}
		for s := (&tagScan{b: el}); s.next(); {
			if s.is("cNvPr") { // (one that no other has)
				id++
				s.set(q, "id", strconv.Itoa(id))
			}
		}
		p.graft(q.bytes(), &from, &root)
	}
	return p.bytes()
}

// plainStyle is the number of a style that looks as the first one does (0:
// there is none). excelize takes a cell with the first for one that has no
// style, and gives it that of its column: an amount in a column of dates that
// was given no date's format would be a date.
func (b *bookParts) plainStyle() (int, error) {
	if b.plain != 0 {
		return max(b.plain, 0), nil
	}
	b.plain = -1
	for _, r := range b.rels(b.main) {
		if r.External || !strings.HasSuffix(r.Type, "/styles") {
			continue
		}
		src, err := b.read(r.Target)
		if err != nil {
			return 0, err
		}
		n, first, last, end, tag, in := 0, "", "", 0, tagScan{}, false
		for s := (&tagScan{b: src}); s.next() && end == 0; {
			switch at := s.at; {
			case s.is("cellXfs"):
				tag, in = *s, true
			case in && s.is("xf"):
				s.content()
				if last = string(src[at:s.end]); n == 0 {
					first = last
				}
				n++
			case s.ends("cellXfs"):
				end = at
			}
		}
		switch {
		case n == 0 || end == 0 || n >= excelize.MaxCellStyles:
		case n > 1 && last == first: // (from the last time)
			b.plain = n - 1
		default:
			p := &partPatch{b: src}
			tag.set(p, "count", strconv.Itoa(n+1))
			p.put(end, end, first)
			b.put(b.key(r.Target), p.bytes())
			b.plain = n
		}
	}
	return max(b.plain, 0), nil
}
