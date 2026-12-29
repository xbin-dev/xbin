// docs_pptx_media.go — the fonts and the pictures of a deck's page (D442).
//
// A picture is made again no wider than it is drawn and stands in the page's
// style sheet once, however many slides show it; all of them together take
// at most pvMaxPictures, and one that doesn't fit, or that a browser can't
// show, is a box that says so. A font's name goes into the page only with
// letters, digits, spaces, dots and hyphens in it.
package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	pvMaxPictures = 10 << 20  // data: characters of all pictures
	pvMaxInflated = 256 << 20 // bytes of pictures read out of the package
	pvPictureSide = 1024      // px: how wide a picture is drawn again at most, uncropped
)

// --- fonts ------------------------------------------------------------------

var (
	pvFontRE  = regexp.MustCompile(`[^\p{L}\p{N} .-]`)
	pvSerifRE = regexp.MustCompile(`(?i)times|georgia|cambria|garamond|palatino|antiqua|bookman|century sch|baskerville|didot|bodoni|serif|caladea|constantia|rockwell|minion|playfair|merriweather|lora`)
	pvMonoRE  = regexp.MustCompile(`(?i)courier|consol|mono|menlo|code`)
)

// pvSame are the fonts with the letters' widths of Office's own.
var pvSame = map[string]string{"cambria": "Caladea", "arial": "Liberation Sans", "times new roman": "Liberation Serif", "courier new": "Liberation Mono"}

// pvNearCalibri is Arial in Calibri's widths. Most decks are in Calibri, few
// phones and computers without Office have it, and Arial takes a twelfth
// more room: titles would break and lists run out of their boxes.
const pvNearCalibri = `@font-face{font-family:nearcalibri;src:local("Arial"),local("ArialMT"),local("Helvetica"),local("Liberation Sans"),local("Roboto");size-adjust:92.5%}
@font-face{font-family:nearcalibri;font-weight:700;src:local("Arial Bold"),local("Arial-BoldMT"),local("Helvetica Bold"),local("Liberation Sans Bold"),local("Roboto Bold");size-adjust:92.5%}
`

// font is the class of a font by its name; one the reader's computer hasn't
// got is drawn with another of its kind.
func (d *pvDeck) font(l *pvLook, name string) string {
	switch {
	case strings.HasPrefix(name, "+mj"):
		name = l.major
	case strings.HasPrefix(name, "+mn"):
		name = l.minor
	}
	if c, ok := d.fonts[name]; ok {
		return c
	}
	if name = strings.TrimSpace(name); len(name) <= 80 {
		name = strings.TrimSpace(pvFontRE.ReplaceAllString(name, ""))
	} else {
		name = ""
	}
	if name == "" {
		name = "Arial"
	}
	if c, ok := d.fonts[name]; ok {
		return c
	}
	if len(d.fonts) >= 200 {
		return d.fonts["Arial"] // (there from the start)
	}
	kind := "Arial,Helvetica,sans-serif"
	if strings.HasPrefix(name, "Calibri") {
		kind = `Carlito,nearcalibri,` + kind
		if !d.nearCalibri {
			d.nearCalibri = true
			d.css.WriteString(pvNearCalibri)
		}
	}
	if pvMonoRE.MatchString(name) {
		kind = `"Courier New",monospace`
	} else if pvSerifRE.MatchString(name) && !strings.Contains(strings.ToLower(name), "sans") {
		kind = `"Times New Roman",Times,serif`
	}
	if same := pvSame[strings.ToLower(name)]; same != "" {
		kind = `"` + same + `",` + kind
	}
	c := "f" + strconv.Itoa(len(d.fonts))
	d.fonts[name] = c
	fmt.Fprintf(&d.css, ".%s{font-family:\"%s\",%s}\n", c, name, kind)
	return c
}

// --- pictures ---------------------------------------------------------------

// pvPicture is a picture of the package as the page has it. class: "" where
// it isn't shown, and why says it in a few words.
type pvPicture struct {
	class, why string
	w, h       int
}

// picture puts a picture part into the page's style sheet, as wide as it is
// drawn (share: of the slide's width).
func (d *pvDeck) picture(part string, share float64) pvPicture {
	wide := thumbWidths[0]
	for _, w := range thumbWidths {
		if wide = w; float64(w) >= share*pvWidth || w >= pvPictureSide && share <= 1 {
			break
		}
	}
	key := fmt.Sprintf("%s|%d", part, wide)
	if p, ok := d.pictures[key]; ok {
		return p
	}
	if d.pictureRoom < pvMaxPictures/2 { // a deck of photos: smaller ones from here on, for more of them to fit
		wide = min(wide, pvPictureSide/2)
	}
	p := d.makePicture(part, wide)
	d.pictures[key] = p
	return p
}

func (d *pvDeck) makePicture(part string, wide int) (p pvPicture) {
	f := d.pkg.find(part)
	if f == nil {
		return pvPicture{why: "Picture missing"}
	}
	switch ext := strings.ToLower(part[strings.LastIndexByte(part, '.')+1:]); ext {
	case "emf", "wmf", "wdp", "svg", "pict", "pct":
		return pvPicture{why: "Picture (" + strings.ToUpper(ext) + ")"}
	}
	// Pictures have a count of their own: a deck of photos must not use up
	// what its slides' text is read with.
	if d.inflated > pvMaxInflated || d.pictureRoom <= 0 || !d.pictureUntil.IsZero() && time.Now().After(d.pictureUntil) {
		return pvPicture{why: "Picture not shown"}
	}
	used := d.pkg.used
	d.pkg.used = 0
	src, err := d.pkg.read(part)
	d.inflated += d.pkg.used
	d.pkg.used = used
	if err != nil {
		return pvPicture{why: "Picture not shown"}
	}
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-d.ctx.Done():
		return pvPicture{why: "Picture not shown"}
	}
	defer func() {
		if recover() != nil { // (a decoder's: this picture is broken, not the slide)
			p = pvPicture{why: "Picture not shown"}
		}
	}()
	_, w, h := sniffPicture(src)
	if otherPicture(src) {
		if c, _, err := image.DecodeConfig(bytes.NewReader(src)); err == nil {
			w, h = c.Width, c.Height
		}
	}
	out, _, err := makeThumb(src, thumbReq{w: wide, h: thumbMaxSide, fmt: "auto"})
	if err != nil {
		out, _, err = plainPicture(src, err)
	}
	mime, _, _ := sniffPicture(out)
	if err != nil || mime == "" {
		return pvPicture{why: "Picture not shown"}
	}
	size := base64.StdEncoding.EncodedLen(len(out))
	if size > d.pictureRoom {
		return pvPicture{why: "Picture not shown"}
	}
	d.pictureRoom -= size
	d.shown++
	class := "p" + strconv.Itoa(d.shown)
	d.pictureCSS.WriteString("." + class + "{background-image:url(data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(out) + ")}\n")
	return pvPicture{class: class, w: w, h: h}
}

// blip is a <blipFill> as a class and the style that puts the picture where
// it belongs in a box as wide as share of the slide.
func (d *pvDeck) blip(p pvPaint, share float64) (pic pvPicture, style string) {
	b := p.blip.k("blip")
	rel, ok := d.rels(p.part)[b.rid("embed")]
	if !ok || rel.External {
		return pvPicture{why: "Picture not in the file"}, ""
	}
	src, fill := p.blip.k("srcRect"), p.blip.k("stretch", "fillRect")
	side := func(n *pvNode, name string) float64 { return min(max(n.f(name, 0)/1e5, -20), .99) }
	// how large the whole picture is in the box, and where it begins
	place := func(lo, hi string) (size, at float64) {
		size = max(1-side(fill, lo)-side(fill, hi), .01) / max(1-side(src, lo)-side(src, hi), .01)
		if off := side(fill, lo) - side(src, lo)*size; math.Abs(1-size) > 1e-4 {
			at = off / (1 - size)
		}
		return size, at
	}
	sx, ax := place("l", "r")
	sy, ay := place("t", "b")
	if pic = d.picture(rel.Target, share*sx); pic.class == "" {
		return pic, ""
	}
	if t := p.blip.k("tile"); t != nil {
		// a pixel is a 96th of an inch
		style = fmt.Sprintf("background-repeat:repeat;background-size:%s %s", d.cq(float64(pic.w)*9525*t.f("sx", 1e5)/1e5), d.cq(float64(pic.h)*9525*t.f("sy", 1e5)/1e5))
	} else if sx != 1 || sy != 1 {
		style = fmt.Sprintf("background-size:%s%% %s%%;background-position:%s%% %s%%", pvNum(sx*100), pvNum(sy*100), pvNum(ax*100), pvNum(ay*100))
	}
	if amt := b.k("alphaModFix").f("amt", 1e5) / 1e5; amt < 1 {
		style += ";opacity:" + pvNum(max(amt, 0))
	}
	if b.k("grayscl") != nil {
		style += ";filter:grayscale(1)"
	}
	return pic, strings.TrimPrefix(style, ";")
}
