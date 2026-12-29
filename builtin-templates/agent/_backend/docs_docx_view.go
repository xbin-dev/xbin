// docs_docx_view.go — a Word document as one static page to look at, for GET
// /runs/{id}/drawn (drawn_http.go, D442). readDocx (docs_docx.go) makes
// Markdown of one for the model, and leaves out how it looks; here the XML
// becomes HTML directly, with what a reader would miss: how paragraphs and
// characters look (docs_docx_look.go), the numbers of lists
// (docs_docx_list.go), tables (docs_docx_table.go), pictures and text boxes
// (docs_docx_draw.go), equations (docs_docx_math.go), headers, footers and
// notes.
//
// It is the document as it reads, not as it prints: white paper as wide as
// the section's page with its margins, one sheet for each page break
// somebody put in, never broken by itself. A header stands on the first of
// the sheets that have it, a footer on the last, without the numbers of pages
// that aren't there (docs_docx_foot.go). Tracked changes are shown as
// accepted, fields by the result Word left in them, comments not at all.
//
// The document is a stranger's. All of its text is escaped; a style gets
// only colours and numbers that were parsed, and font names of plain
// letters; a link is its look and its address in a title, never an href; a
// picture is in the page or isn't shown. The document is read a block at a
// time and written until the page is drawnMaxHTML long: then it ends, and
// says so.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	errWdNot = errors.New("not a Word document")
	errWdOld = errors.New("an older .doc document: save it as .docx to see it here")
)

// wdView is one document being drawn.
type wdView struct {
	ctx context.Context
	pkg *ooxPkg

	theme     wdTheme
	byDefault wdLayer
	styles    map[string]*wdStyle
	usual     map[string]string // the default style of each kind
	chains    map[string][]*wdStyle
	families  map[string]string // a font's name → roman, swiss…
	adds      bool              // the spaces below one paragraph and above the next add up
	every     float64           // pixels from one tab stop to the next, where none is set
	lists     map[string]*wdList
	nums      map[string]*wdListUse
	counts    map[string]*wdCount
	looked    [2]wdLooked

	classes map[string]string // declarations → the class that has them
	rules   strings.Builder
	used    int // bytes of HTML so far
	images  wdPictures

	rels   map[string]ooxRel // of the part being read
	fields []wdField         // the fields open where the reader is
	notes  wdNotes

	page     wdPage // of the section being read
	sections []wdPage
	at       int             // which of them it is
	body     strings.Builder // of the sheet being filled
	turns    []int           // where in it a column was ended
	sheets   []wdSheet       // of this section, filled before it
	since    int             // those of them that were put out
	broken   bool            // Word had more than one page of this section
	out      strings.Builder // the sections that are finished
	open     bool            // out ends within a sheet, not yet closed
	paper    wdPage          // of that one
	foot     string          // the part that is its footer
	head     string          // the part that was the last header
	drawn    int             // the sheets so far
	y        float64         // about how far down its sheet the text is
	marks    int             // the things drawn that can be seen
	ended    string          // why the document ends early
}

// wdSheet is one, filled.
type wdSheet struct {
	html  string
	turns []int
}

// wdPage is the paper of a section, in pixels.
type wdPage struct {
	w, h                     float64
	top, right, bottom, left float64
	head, foot               float64 // where the header and the footer are, from its edge
	cols                     int
	gap                      float64
	uneven                   []float64    // the columns' widths, where they differ
	ruled                    bool         // a line stands between them
	edges                    [4]wdEdge    // around the page
	byText                   bool         // those are measured from the text, not from the paper's edge
	joins                    bool         // it goes on on the sheet of the one before
	first                    bool         // its first page has a header and a footer of its own
	parts                    [2][2]string // the headers and the footers: the usual one, the first page's
}

func (p wdPage) wide() float64 {
	w := p.w - p.left - p.right
	if p.cols > 1 {
		w = (w - float64(p.cols-1)*p.gap) / float64(p.cols)
	}
	return max(w, 60)
}

// wdCtx is where blocks stand.
type wdCtx struct {
	layers []wdLayer // what the table around them says
	dark   bool      // their ground
	wide   float64   // the room there is
	body   bool      // the document's own text: a page may break here
	inBox  bool      // in a cell, a text box, a note
}

func drawDocx(ctx context.Context, data []byte, name string) (page string, said drawnSaid, err error) {
	if !bytes.HasPrefix(data, []byte("PK")) {
		return "", said, wdNotDocx(data)
	}
	p, err := openOOX(ctx, data)
	if errors.Is(err, errDocTooBig) {
		return "", said, err
	}
	if err != nil {
		return "", said, errWdNot
	}
	main := "word/document.xml"
	for _, r := range p.rels("") {
		if strings.HasSuffix(r.Type, "/officeDocument") && !r.External {
			main = r.Target
		}
	}
	src, err := p.read(main)
	if errors.Is(err, errDocTooBig) || ctx.Err() != nil {
		return "", said, err
	}
	if err != nil {
		return "", said, errWdNot
	}
	d := &wdView{ctx: ctx, pkg: p, chains: map[string][]*wdStyle{}, counts: map[string]*wdCount{}, classes: map[string]string{},
		rels: p.rels(main)}
	d.images.until = time.Now().Add(wdPictureTime)
	part := func(kind, usual string) []byte {
		for _, r := range d.rels {
			if strings.HasSuffix(r.Type, "/"+kind) && !r.External {
				usual = r.Target
			}
		}
		b, _ := p.read(usual)
		return b
	}
	d.readSettings(part("settings", "word/settings.xml"))
	d.readTheme(part("theme", "word/theme/theme1.xml"))
	d.readFonts(part("fontTable", "word/fontTable.xml"))
	d.readStyles(part("styles", "word/styles.xml"))
	d.readLists(part("numbering", "word/numbering.xml"))
	d.notes.parts = map[string][]byte{"foot": part("footnotes", "word/footnotes.xml"), "end": part("endnotes", "word/endnotes.xml")}
	if err := d.readSections(src); err != nil {
		return "", said, err
	}
	if err := d.drawBody(src); err != nil {
		return "", said, err
	}
	return d.finish(name), drawnSaid{Late: d.images.late}, nil
}

// wdNotDocx says what bytes that are no zip package are.
func wdNotDocx(data []byte) error {
	if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) { // the older container: an encrypted .docx is kept in one, and so is a .doc
		if bytes.Contains(data, utf16le("EncryptedPackage")) {
			return errDrawnLocked
		}
		if bytes.Contains(data, utf16le("WordDocument")) {
			return errWdOld
		}
	}
	return errWdNot
}

// --- sections and sheets ---------------------------------------------------

// readSections finds the sections' papers: a section's is written at its end,
// and its text is to be drawn on it.
func (d *wdView) readSections(src []byte) error {
	r := newWdReader(d.ctx, src)
	if err := r.enter("document"); err != nil {
		if errors.Is(err, errDocTooBig) || d.ctx.Err() != nil {
			return err
		}
		return errWdNot
	}
	for len(d.sections) < 1000 {
		if r.enter("sectPr") != nil { // (its end, or where it is broken: drawBody says so)
			break
		}
		n := &wdNode{}
		for len(n.kids) < wdMaxProps {
			k, err := r.block()
			if err != nil || k == nil {
				break
			}
			n.kids = append(n.kids, k)
		}
		p := wdPageOf(n)
		for _, k := range n.kids {
			i, name := 0, k.name
			if name == "footerReference" {
				i, name = 1, "headerReference"
			}
			if r, ok := d.rels[k.attr("r:id")]; ok && !r.External && name == "headerReference" && k.attr("type") != "even" {
				p.parts[i][wdBit(k.attr("type") == "first")] = r.Target
			}
		}
		if i := len(d.sections) - 1; i >= 0 { // what one doesn't say of its paper is as before it
			was := d.sections[i]
			for i := range p.parts {
				for k := range p.parts[i] {
					p.parts[i][k] = orStr(p.parts[i][k], was.parts[i][k])
				}
			}
			if n.kid("pgSz") == nil {
				p.w, p.h = was.w, was.h
			}
			if n.kid("pgMar") == nil {
				p.top, p.right, p.bottom, p.left, p.head, p.foot = was.top, was.right, was.bottom, was.left, was.head, was.foot
			}
		}
		d.sections = append(d.sections, p)
	}
	if len(d.sections) == 0 {
		d.sections = []wdPage{wdPageOf(nil)}
	}
	return d.ctx.Err()
}

func wdPageOf(n *wdNode) wdPage {
	in := func(el *wdNode, k string, def, least, most float64) float64 {
		if px, ok := wdTwips(el.attr(k)); ok {
			return min(max(px, least), most)
		}
		return def
	}
	size, mar, cols := n.kid("pgSz"), n.kid("pgMar"), n.kid("cols")
	p := wdPage{w: in(size, "w", 816, 280, 1700), h: in(size, "h", 1056, 280, 2400)}
	most := p.w * 0.4
	p.left = in(mar, "left", 96, 0, most) + in(mar, "gutter", 0, 0, 100)
	p.right = in(mar, "right", 96, 0, most)
	p.top = math.Abs(in(mar, "top", 96, -400, 400)) // (below nothing: exactly that far, whatever the header)
	p.bottom = math.Abs(in(mar, "bottom", 96, -400, 400))
	p.head, p.foot = in(mar, "header", 48, 0, 400), in(mar, "footer", 48, 0, 400)
	p.cols = wdInt(cols.attr("num"), 1, 1, 6)
	p.gap = in(cols, "space", 48, 0, 200)
	p.ruled = xmlTrue(cols.attr("sep"))
	if v := cols.attr("equalWidth"); v != "" && !xmlTrue(v) && p.cols > 1 {
		for _, k := range cols.all() {
			if w, _ := wdTwips(k.attr("w")); k.name == "col" && w > 0 {
				if len(p.uneven) == 0 {
					p.gap = in(k, "space", 48, 0, 200)
				}
				p.uneven = append(p.uneven, w)
			}
		}
		if len(p.uneven) != p.cols {
			p.uneven = nil
		}
	}
	p.joins = n.kid("type").val() == "continuous"
	p.first = n.kid("titlePg").on()
	var edges [6]wdEdge
	wdEdges(&edges, n.kid("pgBorders"))
	copy(p.edges[:], edges[:4])
	p.byText = n.kid("pgBorders").attr("offsetFrom") != "page"
	return p
}

func wdBit(on bool) int {
	if on {
		return 1
	}
	return 0
}

func (d *wdView) drawBody(src []byte) error {
	d.page = d.sections[0]
	r := newWdReader(d.ctx, src)
	if r.enter("body") != nil {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		return errWdNot
	}
	var held []*wdNode // what an mc:AlternateContent between blocks stands for
	next := func() *wdNode {
		for {
			if len(held) > 0 {
				n := held[0]
				held = held[1:]
				return n
			}
			if r.cut {
				d.ended = "The rest of this document isn't shown: it is too large."
				return nil
			}
			r.left = wdMaxNodes
			n, err := r.block()
			if err != nil && d.ended == "" {
				d.ended = "The rest of this document isn't shown: the file is damaged."
				if errors.Is(err, errDocTooBig) {
					d.ended = "The rest of this document isn't shown: it is too large."
				}
			}
			if n != nil && n.name == "mc:AlternateContent" {
				wdEach(wdForm(n), func(k *wdNode) { held = append(held, k) })
				continue
			}
			return n
		}
	}
	d.blocks(next, &wdCtx{wide: d.page.wide(), body: true}, &d.body)
	if err := d.ctx.Err(); err != nil {
		return err
	}
	d.endSection()
	return nil
}

// newSheet: a page break.
func (d *wdView) newSheet() {
	d.sheets = append(d.sheets, wdSheet{d.body.String(), d.turns})
	d.body.Reset()
	d.turns, d.y = nil, 0
	d.used += 80 // (what is around it)
}

// endSection puts what was drawn of a section on its paper.
func (d *wdView) endSection() {
	d.newSheet()
	for i, s := range d.sheets {
		if s.html == "" && d.drawn > 0 {
			continue // (an empty page tells nothing)
		}
		if i > 0 || !d.page.joins || !d.open {
			d.openSheet()
		}
		if d.page.cols > 1 && s.html != "" {
			d.columns(s)
			continue
		}
		d.out.WriteString(s.html)
	}
	d.sheets, d.since, d.broken = nil, 0, false
	if d.at++; d.at < len(d.sections) {
		d.page = d.sections[d.at]
	}
}

// columns puts a sheet out whose text is in several: as many as there are
// side by side, and where it was broken more often, again below them. CSS
// makes them equal; uneven ones it can't fill, only have beside each other
// where the text says itself what is in each.
func (d *wdView) columns(s wdSheet) {
	p := d.page
	css := "column-count:" + strconv.Itoa(p.cols) + ";column-gap:" + wdPx(p.gap) + "px"
	if p.ruled {
		css += ";column-rule:1px solid #000"
	}
	var parts []string
	from := 0
	for _, to := range append(s.turns, len(s.html)) {
		parts, from = append(parts, s.html[from:to]), to
	}
	for len(parts) > 0 {
		row := parts[:min(p.cols, len(parts))]
		parts = parts[len(row):]
		if len(p.uneven) == 0 || len(row) == 1 {
			d.out.WriteString(`<div class="cols ` + d.class(css) + `">` + strings.Join(row, `<div class="tn"></div>`) + `</div>`)
			continue
		}
		d.out.WriteString(`<div class="beside ` + d.class("gap:"+wdPx(p.gap)+"px") + `">`)
		for i, x := range row {
			d.out.WriteString(`<div class="` + d.class("flex:"+wdPx(p.uneven[i])+" 1 0") + `">` + x + `</div>`)
		}
		d.out.WriteString(`</div>`)
	}
}

func (d *wdView) openSheet() {
	p, head, first := d.page, "", wdBit(d.page.first && d.since == 0)
	foot := p.parts[1][first]
	if d.broken && len(d.sheets) == 1 { // the end of it was on a later page than its first
		foot = p.parts[1][0]
	}
	d.closeSheet(foot)
	if part := p.parts[0][first]; part != "" && part != d.head {
		head, d.head = d.story(part, p.head-p.top), part
	}
	d.since++
	top := p.top
	if head != "" {
		top = min(p.head, p.top)
	}
	css := "max-width:" + wdPx(p.w) + "px;padding:" + d.fluid(top) + " " + d.fluid(p.right) + " " + d.fluid(p.bottom) + " " + d.fluid(p.left)
	d.out.WriteString(`<div class="page ` + d.class(css) + ` h` + wdPx(float64(int(p.h))) + `">`)
	d.tall(int(p.h), int(p.w))
	border, inset := "", ""
	for i, side := range [...]string{"top", "left", "bottom", "right"} {
		e := p.edges[i]
		if !e.seen() {
			continue
		}
		at := e.space
		if p.byText {
			at = max([...]float64{p.top, p.left, p.bottom, p.right}[i]-e.space, 0)
		}
		border += ";border-" + side + ":" + e.css()
		inset += side + ":" + wdPx(at) + "px;"
	}
	if border != "" {
		d.out.WriteString(`<div class="pb ` + d.class(inset+border[1:]) + `"></div>`)
	}
	if head != "" {
		d.out.WriteString(`<div class="hd ` + d.class("min-height:"+wdPx(p.top-top)+"px") + `">` + head + `</div>`)
	}
	d.out.WriteString(`<div class="bd">`)
	d.open, d.paper, d.foot = true, p, foot
	d.drawn++
}

// tall gives a sheet the height of its paper, where the frame has the width.
func (d *wdView) tall(h, w int) {
	rule := fmt.Sprintf("@media(min-width:%dpx){.h%d{min-height:%dpx}}\n", w, h, h)
	if _, ok := d.classes[rule]; !ok {
		d.classes[rule] = ""
		d.rules.WriteString(rule)
	}
}

// closeSheet ends the sheet that is open; next is the footer of the one after it.
func (d *wdView) closeSheet(next string) {
	if !d.open {
		return
	}
	d.out.WriteString(`</div>`)
	if d.foot != "" && d.foot != next {
		now := d.page
		d.page = d.paper
		if foot := d.story(d.foot, d.page.h-d.page.bottom-d.page.top); foot != "" {
			pull := d.page.bottom - min(d.page.foot, d.page.bottom)
			d.out.WriteString(`<div class="ft ` + d.class("margin-bottom:"+wdPx(-pull)+"px;padding-top:12px") + `">` + foot + `</div>`)
		}
		d.page = now
	}
	d.out.WriteString(`</div>`)
	d.open = false
}

// wdPageCSS is what every page has. The desk around the paper, and what is
// written on that, have the colours whoever shows the page gives them (--desk,
// --desk-ink: a dark one in a dark theme), else those of the previews of
// written documents (previewHead, docs_preview.go). The paper is white.
const wdPageCSS = `html{color-scheme:light}
*{box-sizing:border-box}
html{-webkit-text-size-adjust:100%;text-size-adjust:100%}
body{margin:0;padding:20px 16px;background:var(--desk,#E8E9EE);color:#000;font:10pt/1.17 'Times New Roman','Liberation Serif',Tinos,serif;overflow-wrap:anywhere;tab-size:48px}
.page{color-scheme:light;position:relative;isolation:isolate;display:flex;flex-direction:column;margin:0 auto 20px;background:#fff;box-shadow:0 1px 3px rgba(0,0,0,.25);overflow:hidden}
.pb{position:absolute;inset:0;z-index:-1}
.bd{flex:1 0 auto;max-width:100%}
.bd::after{content:"";display:block;clear:both}
.hd,.ft{max-width:100%;flex:none}
p,h1,h2,h3,h4,h5,h6,.p{margin:0;font-size:inherit;font-weight:400;white-space:pre-wrap;min-height:1em}
.rel{position:relative}
.lk{cursor:help}
.m{display:inline-block;text-indent:0;white-space:pre}
.t{display:inline-block;text-indent:0;white-space:pre-wrap;vertical-align:bottom;padding-inline-end:.3em}
.ln{display:flex;align-items:flex-end;text-indent:0}
.ln>*{min-width:0}
.ul{display:inline-block;border-bottom:1px solid;vertical-align:-2px}
.ld{flex:1;align-self:stretch;min-width:12px;margin:0 2px .28em}
.tn{break-before:column}
.beside{display:flex}
.beside>*{min-width:0}
.tw{overflow-x:auto;max-width:100%}
table{border-collapse:collapse;border-spacing:0;font-size:inherit}
td{text-align:start;overflow-wrap:break-word}
.in,.bk,.fl,.ab{max-width:100%;text-indent:0}
.in{display:inline-block;vertical-align:bottom}
.bk{display:block;clear:both}
.fl{display:block}
.ab,.at{display:block;position:absolute}
.gr{position:relative}
.gr.ab,.gr.at{position:absolute}
.sp{display:block;clear:both}
.no{display:flex;align-items:center;justify-content:center;padding:4px;border:1px dashed #9A9CA8;background:#F6F6F8;color:#4B4D5C;font:12px/1.3 Arial,Helvetica,sans-serif;text-align:center;white-space:normal;overflow:hidden}
.no.in{display:inline-flex}
.cr{position:relative;overflow:hidden}
.cr.ab,.cr.at{position:absolute}
.cr img{position:absolute;max-width:none}
.bx{color:#000;font-weight:400;font-style:normal;text-align:start;text-indent:0;letter-spacing:0;white-space:normal;overflow:hidden}
.bx.fx{display:flex}.bx.fx.in{display:inline-flex}
.nt{margin-top:24px;padding-top:6px;clear:both}
.nt::before{content:"";display:block;width:30%;border-top:1px solid #000;margin-bottom:6px}
.end{margin:20px auto;text-align:center;color:var(--desk-ink,#4B4D5C);font:13px/1.4 Arial,Helvetica,sans-serif}
.page .end{color:#4B4D5C}
math{font-family:'Cambria Math','STIX Two Math','Latin Modern Math','TeX Gyre Termes Math','DejaVu Math TeX Gyre','Noto Sans Math',math,serif}
.mw{display:block;padding:.3em 0;max-width:100%;overflow-x:auto;overflow-y:hidden;text-indent:0;white-space:normal}
@media(max-width:600px){
body{padding:0}
.page{padding:18px 14px!important;margin-bottom:10px;box-shadow:none}
.hd{min-height:0!important}
.ft{margin-bottom:0!important}
.cols{columns:auto!important}
.beside{display:block}
.fl{float:none!important;margin:8px auto!important}
.ab{position:static;margin:8px auto;transform:none!important;max-width:100%!important;max-height:none!important}
.sp{display:none}
.ab.gr,.ab.cr{position:relative;inset:auto!important}
.wm,.pb{display:none}
}
`

// finish is the whole page.
func (d *wdView) finish(name string) string {
	if d.used > drawnMaxHTML && d.ended == "" {
		d.ended = "The rest of this document isn't shown: it is too large."
	}
	if !d.open {
		d.openSheet()
	}
	d.out.WriteString(d.drawNotes())
	d.closeSheet("")
	if d.ended != "" {
		d.out.WriteString(`<p class="end">` + html.EscapeString(d.ended) + `</p>`)
	}
	return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` +
		html.EscapeString(wdCut(name, 200)) + "</title><style>\n" + wdPageCSS + d.rules.String() + "</style></head><body>\n" + d.out.String() + "\n</body></html>\n"
}

// story draws a part that stands beside the text: a header, a footer; y is
// how far down from where the text begins. "" where there is nothing to see in it.
func (d *wdView) story(part string, y float64) string {
	b, err := d.pkg.read(part)
	if err != nil {
		return ""
	}
	r := newWdReader(d.ctx, b)
	root := "hdr"
	if r.enter(root) != nil {
		r = newWdReader(d.ctx, b)
		if r.enter("ftr") != nil {
			return ""
		}
	}
	var kids []*wdNode
	for {
		n, err := r.block()
		if n == nil || err != nil {
			break
		}
		kids = append(kids, n)
	}
	var out strings.Builder
	done, marks := d.within(part), d.marks
	d.y = y
	d.list(wdUnpaged(kids), &wdCtx{wide: d.page.w - d.page.left - d.page.right}, &out)
	done()
	if d.marks == marks {
		return ""
	}
	return out.String()
}

// within reads another part for a while: its relationships, fields of its own.
func (d *wdView) within(part string) (back func()) {
	rels, fields, y := d.rels, d.fields, d.y
	d.rels, d.fields = d.pkg.rels(part), nil
	return func() { d.rels, d.fields, d.y = rels, fields, y }
}

// --- notes -----------------------------------------------------------------

// wdNotes are the footnotes and endnotes the text calls for, in its order.
type wdNotes struct {
	parts map[string][]byte
	asked map[string]int // "foot 3" → its number
	order [2][]string    // the ids: footnotes, endnotes
	label string         // of the note being drawn
}

// note is the number of a note the text calls for.
func (d *wdView) note(kind, id string) string {
	at := map[string]int{"foot": 0, "end": 1}[kind]
	n := d.notes.asked[kind+" "+id]
	if n == 0 && len(d.notes.order[at]) < 5000 {
		if d.notes.asked == nil {
			d.notes.asked = map[string]int{}
		}
		d.notes.order[at] = append(d.notes.order[at], id)
		n = len(d.notes.order[at])
		d.notes.asked[kind+" "+id] = n
	}
	if at == 1 {
		return wdNumber(n, "lowerRoman")
	}
	return strconv.Itoa(n)
}

// drawNotes draws the notes, at the end of the document.
func (d *wdView) drawNotes() string {
	var out strings.Builder
	if d.full() {
		return ""
	}
	for at, kind := range [...]string{"foot", "end"} {
		ids := d.notes.order[at]
		if len(ids) == 0 {
			continue
		}
		var part string
		for _, r := range d.rels {
			if strings.HasSuffix(r.Type, "/"+kind+"notes") {
				part = r.Target
			}
		}
		done := d.within(orStr(part, "word/"+kind+"notes.xml"))
		texts := map[string]string{}
		r := newWdReader(d.ctx, d.notes.parts[kind])
		if r.enter(kind+"notes") == nil {
			for len(texts) < len(ids) && !d.full() {
				r.left = wdMaxNodes
				n, err := r.block()
				if n == nil || err != nil {
					break
				}
				id := n.attr("id")
				if d.notes.asked[kind+" "+id] == 0 || n.name != kind+"note" {
					continue
				}
				var b strings.Builder
				d.notes.label = d.note(kind, id)
				d.list(n.kids, &wdCtx{wide: d.page.wide(), inBox: true}, &b)
				texts[id] = b.String()
			}
		}
		done()
		out.WriteString(`<div class="nt">`)
		for _, id := range ids {
			out.WriteString(texts[id])
		}
		out.WriteString(`</div>`)
	}
	return out.String()
}

// full: the page has all it may have.
func (d *wdView) full() bool { return d.used > drawnMaxHTML || d.ctx.Err() != nil }

// put writes markup, and counts it.
func (d *wdView) put(b *strings.Builder, s ...string) {
	for _, x := range s {
		b.WriteString(x)
		d.used += len(x)
	}
}

// text writes text of the file's, escaped, as far as the page has room.
func (d *wdView) text(b *strings.Builder, s string) {
	for s != "" && d.used <= drawnMaxHTML {
		n := min(len(s), 4096)
		for n < len(s) && n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		if n == 0 {
			n = min(len(s), 4096)
		}
		d.put(b, html.EscapeString(cleanXMLText(s[:n])))
		s = s[n:]
	}
}

// attrText is text of the file's for an attribute.
func (d *wdView) attrText(s string) string {
	s = html.EscapeString(cleanXMLText(wdCut(strings.Join(strings.Fields(wdCut(s, 4000)), " "), 400)))
	d.used += len(s)
	return s
}
