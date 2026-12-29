// docs_pptx_view.go — a slide deck to look at (D442): every slide of a
// .pptx as one box of a static page, drawn where the file says things are.
// (readPptx in docs_pptx.go is the deck's text, for the model.)
//
// A slide is a box as wide as the page, at most pvWidth, with the deck's own
// proportions; everything in it is placed in cqw, hundredths of that width,
// so it keeps its shape on a phone. What a slide leaves out it takes from
// its layout and the layout's master: where a placeholder stands and how its
// text looks, the background, the shapes behind everything. Groups are laid
// out here, so that each shape on the page stands for itself.
//
//   - docs_pptx_draw.go: the shapes of a slide, each in its place
//   - docs_pptx_shape.go, docs_pptx_line.go: outlines, lines, arrows
//   - docs_pptx_text.go, docs_pptx_inline.go, docs_pptx_table.go: text, with
//     its formulas and tab stops, and tables
//   - docs_pptx_chart.go, docs_pptx_plot.go: charts
//   - docs_pptx_paint.go, docs_pptx_media.go: the parts as trees, colours,
//     fills, fonts, pictures
//
// The page has no script, no link and nothing from outside: it is shown in
// a sandboxed frame that would refuse them. It ends early, saying so, past
// pvMaxHTML, pvMaxSlides or most of the time the request has.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"path"
	"strings"
	"time"
)

const (
	pvWidth      = 1100    // px: a slide at its widest
	pvMaxHTML    = 6 << 20 // without the pictures
	pvSlack      = 1 << 18 // what a piece cut at its end may be longer
	pvMaxSlides  = 300
	pvMaxShadows = 100     // of one slide
	pvMaxGrid    = 100_000 // places of all tables, columns by rows: a browser lays out each, also one that a wide cell covers
)

var (
	errDeckNot    = errors.New("not a PowerPoint deck")
	errDeckLocked = errors.New("protected by a password")
	errDeckOld    = errors.New("an older .ppt deck: save it as .pptx to see it here")
	errDeckBig    = errors.New("too large to show")
	errDeckEmpty  = errors.New("it has no slides")
)

// isDeck: a session file drawn here: a deck, a template or a show, which are
// made of the same parts.
func isDeck(f *ReplFile) bool {
	switch strings.ToLower(path.Ext(f.Path)) {
	case ".ppsx", ".ppsm", ".potm":
		return f.Binary
	}
	return f.Binary && docKind(f.Path, f.Mime, nil) == "pptx"
}

// pvDeck is a deck being drawn.
type pvDeck struct {
	ctx          context.Context
	until        time.Time // when it stops drawing and ends the page
	pictureUntil time.Time // when it leaves pictures out, for the slides to be there
	pkg          *ooxPkg
	w, h         float64 // a slide, in EMU
	relsOf       map[string]map[string]ooxRel
	kept         map[string]*pvNode    // layouts, masters, by their part
	holders      map[string][]pvHolder // their placeholders
	looks        map[string]*pvLook    // themes
	keptLeft     int
	defaults     *pvNode // the deck's own text style
	tables       map[string]*pvNode

	css, pictureCSS, defs strings.Builder
	defined, fonts        map[string]string
	pictures              map[string]pvPicture
	pictureRoom, shown    int
	inflated              int64
	nearCalibri           bool // the page has pvNearCalibri

	written int // characters of the slides drawn
	around  int // and of what the text being drawn stands in
	grid    int // places in its tables
	over    bool
}

// pptxDrawnHTML is the deck as a page.
func pptxDrawnHTML(ctx context.Context, data []byte, name string) (string, error) {
	page, _, err := pptxDrawn(ctx, data, name)
	return page, err
}

// pptxDrawn is the page and how many slides the deck has.
func pptxDrawn(ctx context.Context, data []byte, name string) (page string, count int, err error) {
	defer func() {
		if why := recover(); why != nil {
			page, count, err = "", 0, errDeckNot
			pvBroke(why)
		}
	}()
	pkg, err := openOOX(ctx, data)
	switch {
	case errors.Is(err, errDocTooBig):
		return "", 0, errDeckBig
	case err != nil:
		return "", 0, pvNotDeck(data)
	}
	d := &pvDeck{ctx: ctx, pkg: pkg, w: 9144000, h: slideH, relsOf: map[string]map[string]ooxRel{}, kept: map[string]*pvNode{}, holders: map[string][]pvHolder{}, looks: map[string]*pvLook{},
		keptLeft: pvMaxKept, tables: map[string]*pvNode{}, defined: map[string]string{}, fonts: map[string]string{}, pictures: map[string]pvPicture{}, pictureRoom: pvMaxPictures}
	d.font(&pvLook{}, "Arial")
	if end, ok := ctx.Deadline(); ok {
		d.until, d.pictureUntil = time.Now().Add(time.Until(end)*3/4), time.Now().Add(time.Until(end)/2)
	}
	order, err := d.open()
	if err != nil {
		if errors.Is(err, errDocTooBig) {
			err = errDeckBig
		}
		return "", 0, err
	}
	if len(order) == 0 {
		return "", 0, errDeckEmpty
	}
	var body strings.Builder
	for i, part := range order {
		if i >= pvMaxSlides || d.full(0) {
			d.over = true
		}
		if d.over {
			break
		}
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		body.WriteString(d.section(part, i+1))
		d.written = body.Len()
	}
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	if d.over {
		body.WriteString(`<p class="r">The rest is not shown.</p>`)
	}
	return d.head(name) + `<svg class="q" aria-hidden="true"><defs>` + d.defs.String() + `</defs></svg>` + body.String() + "</body></html>", len(order), nil
}

// pvNotDeck says what bytes that are no zip package are.
func pvNotDeck(data []byte) error {
	if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) { // the older container: also what an encrypted .pptx is kept in
		if bytes.Contains(data, utf16le("EncryptedPackage")) {
			return errDeckLocked
		}
		if bytes.Contains(data, utf16le("PowerPoint Document")) {
			return errDeckOld
		}
	}
	return errDeckNot
}

// open reads the deck's own part: the slides in their order, their size.
func (d *pvDeck) open() ([]string, error) {
	pres := "ppt/presentation.xml"
	for _, r := range d.pkg.rels("") {
		if strings.HasSuffix(r.Type, "/officeDocument") && !r.External {
			pres = r.Target
		}
	}
	n, err := d.part(pres, false)
	switch {
	case errors.Is(err, errDocTooBig), d.ctx.Err() != nil:
		return nil, err
	case err != nil || n.name != "presentation":
		return nil, errDeckNot
	}
	if sz := n.k("sldSz"); sz != nil {
		// (a deck's own limits: an inch to 56 inches)
		d.w, d.h = min(max(sz.f("cx", d.w), emuIn), 56*emuIn), min(max(sz.f("cy", d.h), emuIn), 56*emuIn)
	}
	d.defaults = n.k("defaultTextStyle")
	rels := d.rels(pres)
	var order []string
	for _, s := range n.k("sldIdLst").all() {
		if r, ok := rels[s.rid("id")]; ok && !r.External {
			order = append(order, r.Target)
		}
	}
	for _, r := range rels {
		if strings.HasSuffix(r.Type, "/tableStyles") && !r.External {
			if t, err := d.part(r.Target, false); err == nil {
				for _, s := range t.kids {
					if s.k("wholeTbl") != nil && len(d.tables) < 100 {
						d.tables[strings.ToUpper(s.a("styleId"))] = s
					}
				}
			}
		}
	}
	return order, nil
}

func (d *pvDeck) rels(part string) map[string]ooxRel {
	r, ok := d.relsOf[part]
	if !ok {
		r = d.pkg.rels(part)
		d.relsOf[part] = r
	}
	return r
}

// related is the part of a kind that another one names ("": none).
func (d *pvDeck) related(part, kind string) string {
	for _, r := range d.rels(part) {
		if strings.HasSuffix(r.Type, "/"+kind) && !r.External {
			return r.Target
		}
	}
	return ""
}

// part reads a part as a tree. keep: it is asked for again.
func (d *pvDeck) part(name string, keep bool) (*pvNode, error) {
	if n, ok := d.kept[name]; ok {
		if n == nil {
			return nil, errDeckBig
		}
		return n, nil
	}
	budget := pvMaxNodes
	left := &budget
	if keep {
		left = &d.keptLeft
	}
	b, err := d.pkg.read(name)
	var n *pvNode
	if err == nil {
		n, err = pvParse(d.ctx, b, left)
	}
	if keep {
		d.kept[name] = n
	}
	return n, err
}

// length is the page's so far, without the pictures; more is what was drawn
// and isn't counted yet.
func (d *pvDeck) length(more int) int {
	return d.written + d.around + more + d.css.Len() + d.defs.Len()
}

// full: the page is as long as it gets, or there is no time for more.
func (d *pvDeck) full(more int) bool {
	if d.length(more) >= pvMaxHTML || d.ctx.Err() != nil || !d.until.IsZero() && time.Now().After(d.until) {
		d.over = true
	}
	return d.over
}

// clip is s as far as the page has room for it, escaped.
func (d *pvDeck) clip(s string, more int) string {
	room := max(pvMaxHTML-d.length(more), 0) / 6
	if len(s) <= room {
		return s
	}
	d.over = true
	return strings.ToValidUTF8(s[:room], "")
}

// cq is a length in EMU as a share of the slide's width.
func (d *pvDeck) cq(emu float64) string {
	v := pvNum(emu / d.w * 100)
	if v == "0" {
		return v
	}
	return v + "cqw"
}

func (d *pvDeck) head(name string) string {
	return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(name) + `</title><style>
body{margin:0;padding:16px;background:#E8E9EE;color:#0B0C12;font:13px/1.45 Arial,Helvetica,sans-serif;-webkit-text-size-adjust:100%;text-size-adjust:100%}
section{max-width:` + pvNum(pvWidth) + `px;margin:0 auto 20px}
.s{position:relative;width:100%;aspect-ratio:` + pvNum(d.w/pvPt) + `/` + pvNum(d.h/pvPt) + `;container-type:inline-size;content-visibility:auto;overflow:hidden;background:#fff;color:#000;line-height:1.2;box-shadow:0 1px 3px rgba(0,0,0,.2)}
.h .s{opacity:.4}
.c{display:flex;gap:10px;padding:6px 2px 0;color:#4B4D5C}.c b{color:#0B0C12}
.n{white-space:pre-wrap;overflow-wrap:anywhere;font-size:12px}
.r{text-align:center;color:#4B4D5C}
.q{position:absolute;width:0;height:0}
.o{position:absolute}
.g{position:absolute;left:0;top:0;width:100%;height:100%;overflow:visible;background-size:100% 100%;background-repeat:no-repeat}
.t{position:absolute;left:0;top:0;width:100%;height:100%;box-sizing:border-box;display:flex;flex-direction:column;white-space:pre-wrap;overflow-wrap:break-word;tab-size:` + d.cq(emuIn) + `}
.t.m{justify-content:center}.t.e{justify-content:flex-end}.t>*{flex:none}
.s p{margin:0}
.k{display:inline-block;box-sizing:border-box;padding-inline-end:.2em;text-indent:0;white-space:pre;line-height:0}
.j{display:inline-block;text-indent:0}.w{display:inline-flex;justify-content:space-between}
.x{display:flex;align-items:center;justify-content:center;overflow:hidden;box-sizing:border-box;background:#E8E9EE;border:1px solid #CDD0D8;color:#4B4D5C;font:1.3cqw Arial,sans-serif}
.s table{border-collapse:collapse;table-layout:fixed;white-space:pre-wrap;overflow-wrap:break-word;tab-size:` + d.cq(emuIn) + `}
.s td{vertical-align:top}
` + d.css.String() + d.pictureCSS.String() + "</style></head><body>"
}

// pvBroke is told why a slide's drawing failed: the page only says that the
// slide can't be read.
var pvBroke = func(why any) { logf("a deck's slide could not be drawn: %v", why) }

// section is one slide with its number and its notes.
func (d *pvDeck) section(part string, number int) (out string) {
	unread := fmt.Sprintf(`<section aria-label="Slide %d"><div class="s"><div class="g x">This slide can't be read</div></div><div class="c"><b>%d</b></div></section>`, number, number)
	defer func() {
		delete(d.relsOf, part) // (its own; a layout's are asked for again)
		d.around = 0
		if why := recover(); why != nil {
			out = unread
			pvBroke(why)
		}
	}()
	n, err := d.part(part, false)
	if err != nil || n.name != "sld" {
		return unread
	}
	s := &pvSlide{d: d, number: number}
	s.draw(n, part)
	hidden, class := "", ""
	if v := n.a("show"); v != "" && !xmlTrue(v) {
		hidden, class = "<span>Hidden</span>", ` class="h"`
	}
	notes := s.notes(part)
	return fmt.Sprintf(`<section%s aria-label="Slide %d"><div class="s">%s</div><div class="c"><b>%d</b>%s%s</div></section>`, class, number, s.b.String(), number, hidden, notes)
}

func (s *pvSlide) notes(part string) string {
	from := s.d.related(part, "notesSlide")
	if from == "" {
		return ""
	}
	n, err := s.d.part(from, false)
	if err != nil {
		return ""
	}
	var lines []string
	for _, sp := range n.k("cSld", "spTree").all() {
		if sp.k("nvSpPr", "nvPr", "ph").a("type") != "body" {
			continue
		}
		for _, p := range sp.k("txBody").all() {
			var line strings.Builder
			for _, r := range p.all() {
				if r.name == "br" {
					line.WriteByte('\n')
				}
				line.Write(r.k("t").textOf())
			}
			if p.name == "p" {
				lines = append(lines, line.String())
			}
		}
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	if text == "" {
		return ""
	}
	return `<div class="n">` + html.EscapeString(s.d.clip(text, s.b.Len())) + `</div>`
}

// --- one slide --------------------------------------------------------------

type pvSlide struct {
	d              *pvDeck
	number         int
	look           *pvLook
	layout, master *pvNode
	layoutPart     string
	masterPart     string
	back           pvPaint // what is behind everything
	inArt          bool    // drawing what SmartArt is made of
	shadows        int
	b              strings.Builder
}

// add puts a whole piece of the page in place, if there is room for it. (One
// that was itself cut where the page is full is a little longer than that:
// it goes in, so that what fits of a long text is there.)
func (s *pvSlide) add(piece string) {
	if s.d.full(s.b.Len()+len(piece)) && s.d.length(s.b.Len()+len(piece)) > pvMaxHTML+pvSlack {
		return
	}
	s.b.WriteString(piece)
}

func (s *pvSlide) draw(n *pvNode, part string) {
	d := s.d
	if s.layoutPart = d.related(part, "slideLayout"); s.layoutPart != "" {
		s.layout, _ = d.part(s.layoutPart, true)
		if s.masterPart = d.related(s.layoutPart, "slideMaster"); s.masterPart != "" {
			s.master, _ = d.part(s.masterPart, true)
		}
	}
	theme := ""
	if s.masterPart != "" {
		theme = d.related(s.masterPart, "theme")
	}
	look := d.looks[theme]
	if look == nil {
		t, _ := d.part(theme, true)
		look = pvReadTheme(t, theme)
		d.looks[theme] = look
	}
	s.look = look.mapped(s.master.k("clrMap")).mapped(s.layout.k("clrMapOvr", "overrideClrMapping")).mapped(n.k("clrMapOvr", "overrideClrMapping"))

	s.background(n, part)
	at := pvPlaced{a: 1, d: 1, sx: 1, sy: 1}
	if v := n.a("showMasterSp"); v == "" || xmlTrue(v) {
		if v := s.layout.a("showMasterSp"); v == "" || xmlTrue(v) {
			s.shapes(s.master.k("cSld", "spTree").all(), s.masterPart, at, pvNoPaint, false)
		}
		s.shapes(s.layout.k("cSld", "spTree").all(), s.layoutPart, at, pvNoPaint, false)
	}
	s.shapes(n.k("cSld", "spTree").all(), part, at, pvNoPaint, true)
}

func (s *pvSlide) background(n *pvNode, part string) {
	for _, from := range []struct {
		n    *pvNode
		part string
	}{{n, part}, {s.layout, s.layoutPart}, {s.master, s.masterPart}} {
		bg := from.n.k("cSld", "bg")
		p := pvPaint{}
		if pr := bg.k("bgPr"); pr != nil {
			p = s.look.paint(pr, from.part, pvPaint{}, pvColor{})
		} else if ref := bg.k("bgRef"); ref != nil {
			if f, ph := s.look.ref(ref); f != nil {
				p = s.look.paintOf(f, s.look.part, pvPaint{}, ph)
			}
		}
		if p.kind != 0 {
			s.back = p
			s.add(s.filled(p, 1, "", ""))
			return
		}
	}
	s.back = pvSolid(s.look.named("bg1"))
}
