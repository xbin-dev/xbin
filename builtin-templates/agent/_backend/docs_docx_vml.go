// docs_docx_vml.go — the older drawings of Word documents (VML), which Word
// still writes for watermarks, embedded objects and what was converted from a
// .doc: pictures, text boxes, rules and groups of them, put where
// docs_docx_draw.go puts the present ones.
package main

import (
	"strings"
)

// wdStyleOf reads a VML style attribute. Its values are only ever compared
// and measured, never written anywhere.
func wdStyleOf(s string) map[string]string {
	out := map[string]string{}
	for _, p := range strings.SplitN(wdCut(s, 4000), ";", 60) {
		if k, v, ok := strings.Cut(p, ":"); ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return out
}

func wdVMLPx(s string) float64 {
	pt, _ := wdMeasure(s, 0.75) // (a plain number is pixels)
	return pt * 4 / 3
}

// wdVMLColour reads "#4472c4 [3204]", "red", "#fff".
func wdVMLColour(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), " ")
	if len(s) == 4 && s[0] == '#' {
		s = "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
	}
	return orStr(wdNamed[s], hexColour(s))
}

func wdVMLOff(s string) bool { return s == "f" || s == "false" }

// vml draws what a w:pict or a w:object has.
func (w *wdLine) vml(n *wdNode) {
	d := w.d
	wdEach(n.kids, func(k *wdNode) {
		if !strings.HasPrefix(k.name, "v:") || k.name == "v:shapetype" {
			return
		}
		st := wdStyleOf(k.attr("style"))
		if st["visibility"] == "hidden" {
			return
		}
		width, height := wdVMLPx(st["width"]), wdVMLPx(st["height"])
		if tp := k.kid("v:textpath"); tp != nil {
			w.watermark(k, tp.attr("string"), width, height)
			return
		}
		if xmlTrue(k.attr("hr")) || k.attr("hr") == "t" { // a rule across the page
			d.marks++
			ink := orStr(wdVMLColour(k.attr("fillcolor")), "#A0A0A0")
			w.raw(`<span class="`+d.class("display:block;width:100%;border-top:"+wdPx(min(max(height, 1), 10))+"px solid "+ink)+`"></span>`, 0)
			return
		}
		if k.name == "v:line" {
			from, to := wdPair(k.attr("from")), wdPair(k.attr("to"))
			width, height = to[0]-from[0], to[1]-from[1]
			st["margin-left"], st["margin-top"] = wdPx(from[0])+"px", wdPx(from[1])+"px"
		}
		draw := func(box wdBox) (string, bool) { return d.vmlShape(k, box, w.cx) }
		if st["position"] != "absolute" {
			w.inLine(max(width, -width), max(height, -height), draw)
			return
		}
		s := wdSpot{x: wdVMLPx(st["margin-left"]), y: wdVMLPx(st["margin-top"]), behind: strings.HasPrefix(st["z-index"], "-"),
			xFrom: st["mso-position-horizontal-relative"], yFrom: st["mso-position-vertical-relative"],
			xAlign: st["mso-position-horizontal"], yAlign: st["mso-position-vertical"], dist: [4]float64{0, 12, 0, 12}}
		if s.xAlign == "absolute" {
			s.xAlign = ""
		}
		if s.yAlign == "absolute" {
			s.yAlign = ""
		}
		switch k.kid("w10:wrap").attr("type") {
		case "square", "tight", "through":
			s.wrap = "side"
		case "topAndBottom":
			s.wrap = "block"
		}
		w.place(s, max(width, -width), max(height, -height), draw)
	})
}

func wdPair(s string) (out [2]float64) {
	x, y, _ := strings.Cut(s, ",")
	return [2]float64{wdVMLPx(x), wdVMLPx(y)}
}

func (d *wdView) vmlShape(k *wdNode, box wdBox, cx *wdCtx) (string, bool) {
	if k.name == "v:group" {
		return d.vmlGroup(k, box, cx)
	}
	st := wdStyleOf(k.attr("style"))
	if r, ok := wdNum(st["rotation"], 360); ok && r != 0 {
		box.css += ";transform:rotate(" + wdPx(r) + "deg)"
	}
	if img := k.kid("v:imagedata"); img != nil {
		var crop [4]float64
		for i, side := range [...]string{"croptop", "cropright", "cropbottom", "cropleft"} { // of 65536, with an f
			v := img.attr(side)
			f, _ := wdNum(strings.TrimSuffix(v, "f"), 65536)
			if strings.HasSuffix(v, "f") {
				f /= 65536
			}
			crop[i] = min(max(f, 0), 0.98)
		}
		return d.picture(orStr(img.attr("r:id"), img.attr("r:pict")), box, crop, d.attrText(orStr(k.attr("alt"), img.attr("title")))), false
	}
	look := wdLook{dash: "solid"}
	if !wdVMLOff(k.attr("filled")) && k.kid("v:fill").attr("on") != "f" {
		look.fill = orStr(wdVMLColour(k.attr("fillcolor")), "#FFFFFF")
	}
	if !wdVMLOff(k.attr("stroked")) && k.kid("v:stroke").attr("on") != "f" {
		look.ink = orStr(wdVMLColour(k.attr("strokecolor")), "#000000")
		look.line = min(max(wdVMLPx(orStr(k.attr("strokeweight"), "0.75pt")), 1), 30)
	}
	if k.name == "v:line" {
		return d.stroke(box, look, false)
	}
	text := k.kid("v:textbox")
	switch k.name {
	case "v:oval":
		look.form = wdForms["ellipse"]
	case "v:roundrect":
		look.form = wdForms["roundRect"]
	case "v:shape", "v:polyline", "v:arc", "v:curve":
		if text == nil && k.attr("type") != "#_x0000_t202" { // a form of its own: its outline isn't drawn
			return "", false
		}
	}
	look.pads = [4]float64{4.8, 9.6, 4.8, 9.6}
	if in := strings.Split(text.attr("inset"), ","); len(in) <= 4 {
		for i, v := range in { // left, top, right, bottom
			if strings.TrimSpace(v) != "" {
				look.pads[[...]int{3, 0, 1, 2}[i]] = min(max(wdVMLPx(v), 0), 100)
			}
		}
	}
	look.place = map[string]string{"middle": "center", "bottom": "flex-end"}[st["v-text-anchor"]]
	look.grows = wdStyleOf(text.attr("style"))["mso-fit-shape-to-text"] == "t"
	return d.boxed(text.kid("txbxContent").all(), box, look, cx)
}

func (d *wdView) vmlGroup(n *wdNode, box wdBox, cx *wdCtx) (string, bool) {
	size, from := wdPair(n.attr("coordsize")), wdPair(n.attr("coordorigin"))
	if size[0] <= 0 || size[1] <= 0 {
		size = [2]float64{1000, 1000}
	}
	var b strings.Builder
	d.put(&b, `<div class="gr `, box.how, ` `, d.class(box.css+";"+box.tall), `">`)
	some := false
	wdEach(n.kids, func(k *wdNode) {
		if !strings.HasPrefix(k.name, "v:") || k.name == "v:shapetype" || d.full() {
			return
		}
		st := wdStyleOf(k.attr("style"))
		x, y, w, h := wdVMLPx(st["left"]), wdVMLPx(st["top"]), wdVMLPx(st["width"]), wdVMLPx(st["height"])
		if k.name == "v:line" {
			p, q := wdPair(k.attr("from")), wdPair(k.attr("to"))
			x, y, w, h = min(p[0], q[0]), min(p[1], q[1]), max(p[0]-q[0], q[0]-p[0]), max(p[1]-q[1], q[1]-p[1])
		}
		s, _ := d.vmlShape(k, wdPartOf(x-from[0], y-from[1], w, h, size[0], size[1], box), cx)
		some = some || s != ""
		b.WriteString(s)
	})
	d.put(&b, `</div>`)
	return b.String(), some
}

// watermark writes a word across the paper, under the text.
func (w *wdLine) watermark(k *wdNode, s string, width, height float64) {
	d := w.d
	if strings.TrimSpace(s) == "" || width < 20 {
		return
	}
	d.marks++
	st := wdStyleOf(k.attr("style"))
	turn, _ := wdNum(st["rotation"], 360)
	size := min(max(height*0.8, 12), 1.9*width/float64(max(runeLen(s), 1)), 300)
	b := &w.before
	d.put(b, `<div aria-hidden="true" class="ab wm `, d.class("z-index:-1;left:0;right:0;top:"+wdPx(d.page.h/2-size/2)+"px;text-align:center;white-space:nowrap;font:"+
		wdPx(size)+"px/1 Arial,Helvetica,sans-serif;color:"+orStr(wdVMLColour(k.attr("fillcolor")), "#C0C0C0")+";opacity:.5;transform:rotate("+wdPx(turn)+"deg)"), `">`)
	d.text(b, wdCut(s, 100))
	d.put(b, `</div>`)
}
