package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"net/http"
	"strings"
	"testing"
)

// grainy is an opaque screenshot-like picture: panes, and a photograph with
// grain, which is most of its weight.
func grainy(w, h int) *image.NRGBA {
	r := rand.New(rand.NewSource(1))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{38, 40, 50, 255}
			if x > w/4 && x < w*3/4 && y > h/4 && y < h*3/4 {
				g := uint8(r.Intn(14))
				c = color.NRGBA{uint8(60+x*150/w) + g, uint8(80+y*90/h) + g/2, uint8(140-x*80/w) + g, 255}
			} else if y%34 < 14 && (x/60)%3 > 0 {
				c = color.NRGBA{170, 174, 190, 255}
			}
			m.SetNRGBA(x, y, c)
		}
	}
	return m
}

// fmt=auto: the lightest form a picture has at a width of the ladder.
func TestThumbAuto(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	id, _ := db.createRun("t", "", 0)
	shot := encPNG(t, grainy(2880, 1800))
	upload(t, ag, id, "shot.png", "image/png", shot)
	upload(t, ag, id, "clear.png", "image/png", encPNG(t, halfClear(800, 400)))
	small := encPNG(t, halfClear(60, 40))
	upload(t, ag, id, "small.png", "image/png", small)
	var heavy bytes.Buffer
	_ = jpeg.Encode(&heavy, grainy(500, 400), &jpeg.Options{Quality: 100})
	upload(t, ag, id, "heavy.jpg", "image/jpeg", heavy.Bytes())

	// an opaque screenshot: a JPEG, at the next width of the ladder, small
	for q, want := range map[string]struct{ w, most int }{"&w=36": {64, 4 << 10}, "&w=64": {64, 4 << 10}, "&w=200": {256, 14 << 10}, "&w=512": {512, 40 << 10}, "&w=9000": {2048, 1 << 20}} {
		w := thumbGet(t, id, "?path=shot.png&fmt=auto"+q, nil)
		if b := decodeAs(t, w, "image/jpeg").Bounds(); b.Dx() != want.w || b.Dy() != want.w*1800/2880 {
			t.Errorf("%s: %v", q, b)
		}
		if n := w.Body.Len(); n > want.most {
			t.Errorf("%s: %d bytes, more than %d", q, n, want.most)
		}
	}
	// one with something to see through stays a PNG
	if _, _, _, a := decodeAs(t, thumbGet(t, id, "?path=clear.png&fmt=auto&w=128", nil), "image/png").At(100, 10).RGBA(); a != 0 {
		t.Errorf("transparency: alpha %d", a)
	}
	// already that narrow and light: as it is; that narrow and heavy: lighter
	if w := thumbGet(t, id, "?path=small.png&fmt=auto&w=64", nil); !bytes.Equal(w.Body.Bytes(), small) {
		t.Errorf("small.png: %d bytes of %d", w.Body.Len(), len(small))
	}
	w := thumbGet(t, id, "?path=heavy.jpg&fmt=auto&w=512", nil)
	if b := decodeAs(t, w, "image/jpeg").Bounds(); b.Dx() != 500 || w.Body.Len() >= heavy.Len() || heavy.Len() <= thumbAutoAsIs {
		t.Errorf("heavy.jpg: %v, %d bytes of %d", b, w.Body.Len(), heavy.Len())
	}
}

// One this backend can't scale: as it is while it is light, else refused —
// never the megabytes nobody asked for. An SVG is a document, whatever its
// weight.
func TestThumbAutoWithoutACopy(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	id, _ := db.createRun("t", "", 0)
	webp := func(n int) []byte { return append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, n)...) }
	light := webp(9000)
	upload(t, ag, id, "light.webp", "image/webp", light)
	upload(t, ag, id, "heavy.webp", "image/webp", webp(300<<10))
	upload(t, ag, id, "wide.png", "image/png", pngHeaderOnly(20000, 20000, 8))
	upload(t, ag, id, "wide-heavy.png", "image/png", append(pngHeaderOnly(20000, 20000, 8), make([]byte, 300<<10)...))
	w := thumbGet(t, id, "?path=light.webp&fmt=auto&w=512", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/webp" || !bytes.Equal(w.Body.Bytes(), light) {
		t.Errorf("light.webp: %d %s, %d bytes", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	if w := thumbGet(t, id, "?path=wide.png&fmt=auto&w=512", nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("wide.png: %d", w.Code)
	}
	for _, p := range []string{"heavy.webp", "wide-heavy.png"} {
		if w := thumbGet(t, id, "?path="+p+"&fmt=auto&w=512", nil); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if w := thumbGet(t, id, "?path=light.webp&w=512", nil); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("without fmt=auto a WebP is what it was: %d", w.Code)
	}
	if _, err := ag.db.replPutBinary(id, "x.svg", "image/svg+xml", 60, "runs/x/svg"); err != nil {
		t.Fatal(err)
	}
	_ = ag.blobs.Put(t.Context(), "runs/x/svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`), "image/svg+xml")
	if w := thumbGet(t, id, "?path=x.svg&fmt=auto&w=64", nil); w.Code == 200 {
		t.Error("an SVG was served as a picture")
	}
}

// A document's preview carries copies of its pictures, as wide as its page;
// a light one as it is.
func TestDocPreviewPicturesAreCopies(t *testing.T) {
	shot, small := encPNG(t, grainy(2880, 1800)), encPNG(t, halfClear(60, 40))
	p := &previewImages{images: map[string]docImage{"a": {data: shot, mime: "image/png"}, "b": {data: small, mime: "image/png"}}, left: previewImageBudget}
	if u := p.uri("a"); !strings.HasPrefix(u, "data:image/jpeg;base64,") || len(u)*4 > len(shot) {
		t.Errorf("a: %.40s…, %d bytes for a picture of %d", u, len(u), len(shot))
	}
	if u := p.uri("b"); u != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(small) {
		t.Errorf("b: %.60s", u)
	}
}
