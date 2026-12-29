// docs_docx_draw.go — what is drawn in a Word document (docs_docx_view.go):
// its pictures, and where they and its shapes (docs_docx_shape.go) stand: in
// a line of the text, beside it, over or under it. The older form of all of
// this is docs_docx_vml.go's.
//
// A picture goes into the page itself, a copy no wider than twice what it is
// shown at (makeThumb, thumb.go); together they take drawnMaxPictures at
// most, and wdPictureTime to make. One that can't be there — a format the
// standard library doesn't read, a file elsewhere, no room left — is a plate
// of its size with its description. A chart or a diagram is such a plate too:
// Word keeps no picture of it.
//
// What floats keeps its side; what lies over or under the text is put where
// it was, by its paragraph's corner or its page's; in a narrow frame all of
// it stands between the paragraphs.
package main

import (
	"encoding/base64"
	"encoding/xml"
	"errors"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

const wdPictureTime = 12 * time.Second

// wdPictures are the pictures of one page.
type wdPictures struct {
	until time.Time
	late  bool // some were left out for that
	used  int
	made  map[string]string // part and width → data: URI
}

// uri is a picture of the document as a data: URI, for a place px wide; or
// why there is none.
func (d *wdView) uri(rid string, px float64) (uri, why string) {
	r, ok := d.rels[rid]
	switch {
	case !ok:
		return "", "Picture not in the file"
	case r.External:
		return "", "Picture kept outside of this file"
	}
	wide := 64
	for wide < thumbMaxSide && float64(wide) < px*1.5 {
		wide *= 2
	}
	key := strconv.Itoa(wide) + " " + r.Target
	if uri, ok = d.images.made[key]; !ok {
		late := time.Now().After(d.images.until) || d.ctx.Err() != nil
		if d.images.late = d.images.late || late; late || d.images.used >= drawnMaxPictures {
			return "", "Picture left out: too many for one page"
		}
		b, err := d.pkg.read(r.Target)
		if errors.Is(err, errDocTooBig) {
			return "", "Picture left out: too large"
		}
		if err != nil {
			return "", "Picture can't be read"
		}
		b = d.small(b, wide)
		mime, _, _ := sniffPicture(b)
		if mime == "" {
			return "", "Picture not shown (" + strings.ToUpper(wdKindName(r.Target)) + ")"
		}
		uri = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
		if d.images.made == nil {
			d.images.made = map[string]string{}
		}
		if len(uri) < 1<<20 {
			d.images.made[key] = uri
		}
	}
	if d.images.used+len(uri) > drawnMaxPictures {
		return "", "Picture left out: too large"
	}
	d.images.used += len(uri)
	return uri, ""
}

// small is a picture as a copy at most wide pixels wide, or as it is where
// none can be made. What decodes pictures for the page of a conversation
// takes its turns with this (thumb.go): one that makes the decoder fail
// altogether must not keep its turn.
func (d *wdView) small(b []byte, wide int) []byte {
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-d.ctx.Done():
		return b
	}
	if out, _, err := makeThumb(b, thumbReq{w: wide, h: thumbMaxSide, fmt: "auto"}); err == nil {
		return out
	}
	return b
}

func wdKindName(part string) string {
	e := strings.TrimPrefix(path.Ext(part), ".")
	if e == "" || len(e) > 5 || !wdFontName.MatchString(e) {
		return "unknown kind"
	}
	return e
}

// wdBox is the place a drawing is put into.
type wdBox struct {
	w, h float64 // pixels
	how  string  // the class of how it stands (wdPageCSS): in, bk, fl, ab
	css  string  // where it is and how wide
	tall string  // and how high; of a text at least
}

// wdFlow is a place of its own size, one that gives way with its proportions.
func wdFlow(how string, w, h float64, css string) wdBox {
	return wdBox{w, h, how, "width:" + wdPx(w) + "px" + css, "aspect-ratio:" + wdPx(max(w, 0.1)) + "/" + wdPx(max(h, 0.1))}
}

// picture draws one. crop: what is cut off it, of 1, on each side.
func (d *wdView) picture(rid string, box wdBox, crop [4]float64, alt string) string {
	d.marks++
	var b strings.Builder
	in := [2]float64{max(1-crop[1]-crop[3], 0.02), max(1-crop[0]-crop[2], 0.02)}
	uri, why := d.uri(rid, box.w/in[0])
	if uri == "" {
		return d.plate(box, orStr(alt, why))
	}
	class := d.class(box.css + ";" + box.tall)
	if in[0] > 0.999 && in[1] > 0.999 {
		d.put(&b, `<img class="`, box.how, ` `, class, `" alt="`, alt, `" src="`)
		b.WriteString(uri)
		d.put(&b, `">`)
		return b.String()
	}
	pct := func(v float64) string { return strconv.FormatFloat(v*100, 'f', 2, 64) + "%" }
	d.put(&b, `<span class="cr `, box.how, ` `, class, `"><img class="`, d.class("left:"+pct(-crop[3]/in[0])+";top:"+pct(-crop[0]/in[1])+";width:"+pct(1/in[0])+";height:"+pct(1/in[1])),
		`" alt="`, alt, `" src="`)
	b.WriteString(uri)
	d.put(&b, `"></span>`)
	return b.String()
}

// plate stands for what can't be drawn; say is escaped.
func (d *wdView) plate(box wdBox, say string) string {
	var b strings.Builder
	d.marks++
	d.put(&b, `<span class="no `, box.how, ` `, d.class(box.css+";"+box.tall), `" title="`, say, `">`)
	if box.w >= 60 && box.h >= 24 {
		d.put(&b, say)
	}
	d.put(&b, `</span>`)
	return b.String()
}

// --- DrawingML -------------------------------------------------------------

func (w *wdLine) drawing(n *wdNode) {
	d := w.d
	for _, k := range n.kids {
		if k.name != "wp:inline" && k.name != "wp:anchor" {
			continue
		}
		about := k.kid("wp:docPr")
		if xmlTrue(about.attr("hidden")) {
			continue
		}
		width, height := wdEMU(k.kid("wp:extent").attr("cx")), wdEMU(k.kid("wp:extent").attr("cy"))
		alt := d.attrText(orStr(about.attr("descr"), about.attr("title")))
		data := k.get("a:graphic", "a:graphicData")
		draw := func(box wdBox) (string, bool) { return d.graphic(data.all(), box, alt, w.cx) }
		side := wdOnSide(data)
		if side {
			draw = d.onSide(draw)
			width, height = height, width
		}
		if k.name == "wp:inline" {
			w.inLine(width, height, draw)
			continue
		}
		s := wdSpot{behind: xmlTrue(k.attr("behindDoc"))}
		for i, side := range [...]string{"distT", "distR", "distB", "distL"} {
			s.dist[i] = min(max(wdEMU(k.attr(side)), 0), 60)
		}
		// (a share of the page is written beside the offset it came to: that is the one read)
		spot := func(p *wdNode) (float64, string, string) {
			off := wdEMU(p.words("wp:posOffset", 20))
			return off, strings.TrimSpace(p.words("wp:align", 20)), p.attr("relativeFrom")
		}
		for _, p := range k.kids {
			switch p.name {
			case "wp:positionH":
				s.x, s.xAlign, s.xFrom = spot(p)
			case "wp:positionV":
				s.y, s.yAlign, s.yFrom = spot(p)
			case "wp:wrapSquare", "wp:wrapTight", "wp:wrapThrough":
				s.wrap = "side"
			case "wp:wrapTopAndBottom":
				s.wrap = "block"
			}
		}
		if side { // (it was measured before it was turned about its middle)
			s.x, s.y = s.x+(height-width)/2, s.y+(width-height)/2
		}
		w.place(s, width, height, draw)
	}
}

// wdOnSide: what is drawn was turned by about a quarter, so that it is as
// wide as it was high.
func wdOnSide(data *wdNode) bool {
	x := data.get("pic:pic", "pic:spPr", "a:xfrm")
	if x == nil {
		x = data.get("wps:wsp", "wps:spPr", "a:xfrm")
	}
	if x == nil {
		x = data.get("wpg:wgp", "wpg:grpSpPr", "a:xfrm")
	}
	turn, _ := wdNum(x.attr("rot"), 1e8)
	turn = math.Mod(math.Abs(turn/60000), 180)
	return turn > 45 && turn < 135
}

// onSide draws such a thing in the room it takes: CSS turns what is there
// without making room for it.
func (d *wdView) onSide(draw func(wdBox) (string, bool)) func(wdBox) (string, bool) {
	return func(box wdBox) (string, bool) {
		s, block := draw(wdPartOf((box.w-box.h)/2, (box.h-box.w)/2, box.h, box.w, box.w, box.h, box))
		if s == "" {
			return "", false
		}
		tag := map[bool]string{true: "div", false: "span"}[block]
		var b strings.Builder
		d.put(&b, `<`, tag, ` class="gr `, box.how, ` `, d.class(box.css+";"+box.tall), `">`)
		b.WriteString(s)
		d.put(&b, `</`, tag, `>`)
		return b.String(), block
	}
}

// inLine puts a drawing among the words.
func (w *wdLine) inLine(width, height float64, draw func(wdBox) (string, bool)) {
	s, block := draw(wdFlow("in", width, height, ""))
	if s != "" {
		w.block = w.block || block
		w.raw(s, min(width, w.cx.wide))
	}
}

// wdSpot is where a drawing beside the text is.
type wdSpot struct {
	x, y           float64
	xAlign, yAlign string // left, center, right; top, center, bottom
	xFrom, yFrom   string // page, margin, column; page, margin, paragraph
	wrap           string // side, block; "" over or under the text
	behind         bool
	dist           [4]float64
}

// place puts a drawing where the text goes around it, or over or under it.
func (w *wdLine) place(s wdSpot, width, height float64, draw func(wdBox) (string, bool)) {
	d, wide, pg := w.d, w.cx.wide, w.d.page
	// from where the column begins, whatever it was measured from
	x, room := s.x, wide
	switch {
	case s.xFrom == "page" || strings.HasSuffix(s.xFrom, "Margin") && s.xFrom != "rightMargin":
		x, room = x-pg.left, pg.w
	case s.xFrom == "rightMargin":
		x += wide
	}
	switch s.xAlign {
	case "center":
		x += (room - width) / 2
	case "right", "outside":
		x += room - width
	}
	byPage := s.yFrom == "page" || s.yFrom == "margin" || strings.HasSuffix(s.yFrom, "Margin")
	y := s.y
	if byPage {
		tall := pg.h
		if s.yFrom == "margin" {
			y, tall = y+pg.top, pg.h-pg.top-pg.bottom
		} else if s.yFrom == "bottomMargin" {
			y, tall = y+pg.h-pg.bottom, pg.bottom
		}
		switch s.yAlign {
		case "center":
			y += (tall - height) / 2
		case "bottom":
			y += tall - height
		}
	}
	wrap := s.wrap
	if wrap == "" && byPage && (w.cx.inBox || d.y > pg.h*0.9) { // the page it was on isn't one here
		wrap = "side"
	}
	if wrap == "side" && width > 0.8*wide {
		wrap = "block"
	}
	lower := s.y // how far down from here
	if byPage {
		lower = y - pg.top - d.y
	}
	band := wrap == "block" && byPage && !w.cx.inBox && lower < 60 // it is across the page about here
	if lower = min(max(lower, 0), 1000); byPage && lower > 200 {
		lower = 0 // (where the text is by now is a guess)
	}
	margins := func(t, r, b, l string) string { return "margin:" + t + " " + r + " " + b + " " + l }
	px := func(v float64) string { return wdPx(max(v, 0)) + "px" }
	to, box := &w.boxes, wdBox{}
	beside := "" // the text above it has the room beside it still
	if lower > 24 {
		beside = ";shape-outside:margin-box inset(" + px(lower) + " 0 0 0)"
	}
	switch {
	case wrap == "side" && x+width/2 <= wide/2:
		box = wdFlow("fl", width, height, ";float:left;clear:left;"+margins(px(lower), px(max(s.dist[1], 8)), px(s.dist[2]), px(min(x, wide/3)))+beside)
	case wrap == "side":
		box = wdFlow("fl", width, height, ";float:right;clear:right;"+margins(px(lower), px(min(wide-x-width, wide/3)), px(s.dist[2]), px(max(s.dist[3], 8)))+beside)
	case wrap == "block" && !band:
		left := px(x)
		if math.Abs(x+width/2-wide/2) < 12 || width >= wide {
			left = "auto"
		}
		box = wdFlow("bk", width, height, ";"+margins(px(max(s.dist[0], 4)), "auto", px(max(s.dist[2], 4)), left))
	case byPage:
		left := (x + pg.left) / pg.w * 100
		box = wdFlow("ab", width, height, ";left:"+wdPx(left)+"%;top:"+d.fluid(y)+";max-width:"+wdPx(max(width/pg.w*100, 1))+"%;z-index:"+map[bool]string{true: "-1", false: "1"}[s.behind])
		to = &w.before
		if room := y + height + s.dist[2] - pg.top - d.y; band && room > 0 { // the text goes on below it
			d.put(&w.boxes, `<span class="sp `, d.class("height:"+wdPx(room)+"px"), `"></span>`)
		}
	default:
		if s.yFrom == "" && s.yAlign != "" {
			y = 0
		}
		box = wdFlow("ab", width, height, ";left:"+wdPx(x-w.p.start)+"px;top:"+wdPx(y)+"px;z-index:"+map[bool]string{true: "-1", false: "1"}[s.behind])
		w.rel = true
	}
	html, block := draw(box)
	if html == "" {
		return
	}
	if to == &w.boxes {
		w.block = w.block || block
	}
	to.WriteString(html)
	w.shown = true
}

// graphic draws what one place holds; block: it has paragraphs in it.
func (d *wdView) graphic(kids []*wdNode, box wdBox, alt string, cx *wdCtx) (html string, block bool) {
	wdEach(kids, func(k *wdNode) {
		if html != "" {
			return
		}
		switch k.name {
		case "pic:pic":
			html = d.pic(k, box, alt)
		case "wps:wsp":
			html, block = d.shape(k, box, cx)
		case "wpg:wgp", "wpg:grpSp", "wpc:wpc":
			html, block = d.group(k, box, cx)
		case "c:chart":
			html = d.plate(box, d.chartName(k, alt))
		case "dgm:relIds":
			say := ""
			if r, ok := d.rels[k.attr("r:dm")]; ok && !r.External {
				if b, err := d.pkg.read(r.Target); err == nil {
					say = d.partWords(b, 300)
				}
			}
			html = d.plate(box, "Diagram"+orStr(map[bool]string{true: ": " + d.attrText(say)}[say != ""], ""))
		default:
			html = d.plate(box, orStr(alt, "Drawing not shown"))
		}
	})
	return html, block
}

func (d *wdView) chartName(k *wdNode, alt string) string {
	if r, ok := d.rels[k.attr("r:id")]; ok && !r.External {
		if b, err := d.pkg.read(r.Target); err == nil {
			rd := newWdReader(d.ctx, b)
			if rd.enter("c:title") == nil {
				if n, err := rd.block(); err == nil && n != nil {
					if s := n.words("a:t", 200); s != "" {
						return "Chart: " + d.attrText(s)
					}
				}
			}
		}
	}
	return orStr(alt, "Chart not shown")
}

// partWords is the text of a drawing's part.
func (d *wdView) partWords(b []byte, most int) string {
	r := newWdReader(d.ctx, b)
	var out []string
	n := 0
	for n < most && r.enter("a:t") == nil {
		tok, err := r.token()
		if err != nil {
			break
		}
		if t, ok := tok.(xml.CharData); ok {
			out = append(out, string(t))
			n += len(t)
		}
	}
	return strings.Join(out, ", ")
}

// wdTurned is the CSS of a shape that is turned or mirrored.
func wdTurned(x *wdNode) string {
	t := ""
	if r, ok := wdNum(x.attr("rot"), 1e8); ok && r != 0 {
		t = " rotate(" + wdPx(math.Mod(r/60000, 360)) + "deg)"
	}
	if xmlTrue(x.attr("flipH")) {
		t += " scaleX(-1)"
	}
	if xmlTrue(x.attr("flipV")) {
		t += " scaleY(-1)"
	}
	if t == "" {
		return ""
	}
	return ";transform:" + t[1:]
}

func (d *wdView) pic(n *wdNode, box wdBox, alt string) string {
	var crop [4]float64
	src := n.get("pic:blipFill", "a:srcRect")
	for i, side := range [...]string{"t", "r", "b", "l"} {
		v, _ := wdNum(src.attr(side), 100_000)
		crop[i] = min(max(v/100_000, 0), 0.98)
	}
	if alt == "" {
		alt = d.attrText(n.get("pic:nvPicPr", "pic:cNvPr").attr("descr"))
	}
	blip := n.get("pic:blipFill", "a:blip")
	box.css += wdTurned(n.get("pic:spPr", "a:xfrm"))
	if ln := n.get("pic:spPr", "a:ln"); ln != nil {
		if c, _ := d.theme.drawn(ln.kid("a:solidFill")); c != "" {
			box.css += ";border:" + wdPx(min(max(wdEMU(orStr(ln.attr("w"), "9525")), 1), 20)) + "px solid " + c
		}
	}
	return d.picture(orStr(blip.attr("r:embed"), blip.attr("r:link")), box, crop, alt)
}

// group draws several things in one place, each where it is in it.
func (d *wdView) group(n *wdNode, box wdBox, cx *wdCtx) (string, bool) {
	x := n.get("wpg:grpSpPr", "a:xfrm")
	ox, oy := wdEMU(x.kid("a:chOff").attr("x")), wdEMU(x.kid("a:chOff").attr("y"))
	cw, ch := wdEMU(x.kid("a:chExt").attr("cx")), wdEMU(x.kid("a:chExt").attr("cy"))
	if cw <= 0 || ch <= 0 {
		cw, ch = max(box.w, 1), max(box.h, 1)
	}
	var b strings.Builder
	d.put(&b, `<div class="gr `, box.how, ` `, d.class(box.css+";"+box.tall+wdTurned(x)), `">`)
	some := false
	wdEach(n.kids, func(k *wdNode) {
		at := k.get("wps:spPr", "a:xfrm")
		if k.name == "pic:pic" {
			at = k.get("pic:spPr", "a:xfrm")
		} else if k.name == "wpg:grpSp" {
			at = k.get("wpg:grpSpPr", "a:xfrm")
		}
		if at == nil || d.full() {
			return
		}
		w, h := wdEMU(at.kid("a:ext").attr("cx")), wdEMU(at.kid("a:ext").attr("cy"))
		s, _ := d.graphic([]*wdNode{k}, wdPartOf(wdEMU(at.kid("a:off").attr("x"))-ox, wdEMU(at.kid("a:off").attr("y"))-oy, w, h, cw, ch, box), "", cx)
		some = some || s != ""
		b.WriteString(s)
	})
	d.put(&b, `</div>`)
	if !some {
		return "", false
	}
	return b.String(), true
}

// wdPartOf is the place of one thing in a group's, whose own measure is cw by ch.
func wdPartOf(x, y, w, h, cw, ch float64, in wdBox) wdBox {
	pct := func(v, of float64) string { return wdPx(v/of*100) + "%" }
	return wdBox{w / cw * in.w, h / ch * in.h, "at", "left:" + pct(x, cw) + ";top:" + pct(y, ch) + ";width:" + pct(w, cw), "height:" + pct(h, ch)}
}
