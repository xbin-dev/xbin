package main

// GET /runs/{id}/pages and /page (files_pages.go, pages_draw.go): a PDF's
// sizes and its pages as pictures, through the real routes; and who gets the
// one PDF reader when several want it.

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
)

// rawPDF puts objects (numbered from 1; the first is the catalog) in a PDF,
// trailer beside /Size and /Root.
func rawPDF(trailer string, objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, trailer, xref)
	return b.Bytes()
}

func pdfStream(dict, s string) string {
	return fmt.Sprintf("<< /Length %d %s >>\nstream\n%s\nendstream", len(s), dict, s)
}

// sealedPDF is protected by a certificate: there is no password to it.
func sealedPDF() []byte {
	return rawPDF("/Encrypt << /Filter /Adobe.PubSec /SubFilter /adbe.pkcs7.s4 /V 1 /R 2 /Recipients [<00>] >> /ID [<00> <00>]",
		"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>")
}

// lockedPDF asks for a password: no one's opens it.
func lockedPDF() []byte {
	junk := strings.Repeat("5A", 32)
	return rawPDF(fmt.Sprintf("/Encrypt << /Filter /Standard /V 1 /R 2 /O <%s> /U <%s> /P -4 >> /ID [<00> <00>]", junk, junk),
		"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>")
}

func pageOf(t *testing.T, w *httptest.ResponseRecorder) (image.Image, string) {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("page: %d %s", w.Code, w.Body.String())
	}
	m, kind, err := image.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := w.Header().Get("Content-Type"); got != "image/"+kind {
		t.Fatalf("Content-Type %q of a %s", got, kind)
	}
	return m, kind
}

func nearColour(m image.Image, x, y int, want color.RGBA) bool {
	r, g, b, _ := m.At(x, y).RGBA()
	got := uint32(r>>8) | uint32(g>>8)<<8 | uint32(b>>8)<<16
	return apart(got, uint32(want.R)|uint32(want.G)<<8|uint32(want.B)<<16) <= 6
}

func TestPagesRoutes(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	for _, data := range [][]byte{tinyPDF("One"), tinyPDF("One", "Two", "Three")} {
		if _, _, _, err := ag.putFileData(context.Background(), id, "r.pdf", data, mimePDF, nil); err != nil {
			t.Fatal(err)
		}
	}
	upload(t, ag, id, "locked.pdf", "application/pdf", lockedPDF())
	upload(t, ag, id, "sealed.pdf", "application/pdf", sealedPDF())
	upload(t, ag, id, "broken.pdf", "application/pdf", append([]byte("%PDF-1.4\n"), 0, 1, 2, 3))
	upload(t, ag, id, "shot.png", "image/png", tinyPNG(t, 4, 4))
	get := func(c caller, route string) *httptest.ResponseRecorder {
		return callAs(t, mux, c, "GET", fmt.Sprintf("/runs/%d/%s", id, route), nil)
	}

	for who, c := range map[string]caller{"the owner": asAlice, "a viewer": asDave} {
		w := get(c, "pages?path=r.pdf")
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil {
			t.Fatalf("%s: %d %s", who, w.Code, w.Body.String())
		}
		size := []any{300.0, 200.0}
		if want := map[string]any{"version": 2.0, "pages": 3.0, "sizes": []any{size, size, size}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v, want %v", who, got, want)
		}
		if m, _ := pageOf(t, get(c, "page?path=r.pdf&n=2&w=300")); m.Bounds() != image.Rect(0, 0, 512, 341) {
			t.Fatalf("%s: a page of 300×200 at w=300 is %v", who, m.Bounds())
		}
	}
	for _, route := range []string{"pages?path=r.pdf", "page?path=r.pdf"} {
		if w := get(asBob, route); w.Code != 404 {
			t.Fatalf("a stranger asks %s: %d", route, w.Code)
		}
	}
	for route, want := range map[string]struct {
		code int
		text string
	}{
		"pages?path=locked.pdf":          {422, "protected by a password"},
		"page?path=locked.pdf":           {422, "protected by a password"},
		"pages?path=sealed.pdf":          {422, "protected: it can't be opened here"},
		"page?path=sealed.pdf":           {422, "protected: it can't be opened here"},
		"pages?path=broken.pdf":          {422, "damaged, or not a PDF"},
		"page?path=broken.pdf&n=3":       {422, "damaged, or not a PDF"},
		"pages?path=shot.png":            {415, "not a PDF or a TIFF"},
		"page?path=shot.png":             {415, "not a PDF or a TIFF"},
		"page?path=r.pdf&n=4":            {404, "it has 3 pages"},
		"page?path=r.pdf&n=0":            {400, "n must be a number, 1 or more"},
		"page?path=r.pdf&w=wide":         {400, "w must be a number, 1 or more"},
		"pages?path=gone.pdf":            {404, ""},
		"pages?path=r.pdf&v=9":           {410, ""},
		"page?path=r.pdf&v=9":            {410, ""},
		"page?path=r.pdf&v=1&sha=000000": {410, ""},
	} {
		w := get(asAlice, route)
		var e struct{ Error string }
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		if w.Code != want.code || want.text != "" && e.Error != want.text || w.Header().Get("ETag") != "" {
			t.Errorf("%s: %d %s (%v), want %d %q", route, w.Code, w.Body.String(), w.Header(), want.code, want.text)
		}
	}
	// the earlier version is another document
	var l pageList
	if w := get(asAlice, "pages?path=r.pdf&v=1"); json.Unmarshal(w.Body.Bytes(), &l) != nil || l.Version != 1 || l.Pages != 1 {
		t.Fatalf("v1: %s", w.Body.String())
	}
	if w := get(asAlice, "page?path=r.pdf&v=1&n=2"); w.Code != 404 {
		t.Fatalf("v1 has one page: %d", w.Code)
	}
	// asked again with what it was tagged with, an answer is not sent again
	for _, route := range []string{"pages?path=r.pdf", "page?path=r.pdf&w=400"} {
		w := get(asAlice, route)
		tag := w.Header().Get("ETag")
		if tag == "" || w.Header().Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("%s: %v", route, w.Header())
		}
		r := httptest.NewRequest("GET", fmt.Sprintf("/runs/%d/%s", id, route), nil)
		r.Header.Set("X-XBin-From", asAlice.from)
		r.Header.Set("X-XBin-User", asAlice.user)
		r.Header.Set("X-XBin-Role", "admin")
		r.Header.Set("If-None-Match", tag)
		again := httptest.NewRecorder()
		mux.ServeHTTP(again, r)
		if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Fatalf("%s again: %d, %d bytes", route, again.Code, again.Body.Len())
		}
		if other := get(asAlice, route+"&v=1").Header().Get("ETag"); other == tag {
			t.Fatalf("%s: v1 has v2's tag", route)
		}
	}
	if w := get(asAlice, "page?path=r.pdf"); w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("page: %v", w.Header())
	}
}

// What a page shows: turned as it says, on white paper where it is
// see-through, with its annotations and its form's fields.
func TestPagesDrawn(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	box := func(c string) string {
		return pdfStream("/Type /XObject /Subtype /Form /BBox [0 0 40 40]", c+" rg 0 0 40 40 re f")
	}
	data := rawPDF("",
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [8 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 10 0 R 11 0 R 14 0 R] /Count 5 >>",
		// half red over nothing, an annotation (blue) and a field (green)
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Contents 5 0 R /Resources << /ExtGState << /G 6 0 R >> >> /Annots [7 0 R 8 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Rotate 90 /Contents 9 0 R >>",
		pdfStream("", "/G gs 1 0 0 rg 0 0 40 40 re f"),
		"<< /Type /ExtGState /ca 0.5 >>",
		"<< /Type /Annot /Subtype /Stamp /Rect [60 0 100 40] /F 4 /AP << /N 12 0 R >> >>",
		"<< /Type /Annot /Subtype /Widget /FT /Tx /T (a) /V (b) /Rect [120 0 160 40] /F 4 /P 3 0 R /AP << /N 13 0 R >> >>",
		pdfStream("", "0 0 0 rg 0 0 40 40 re f"),
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 14000] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 14000 1] >>",
		box("0 0 1"), box("0 1 0"),
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 0.001] >>",
	)
	ctx := context.Background()
	ag := newTestAgent(t, newTestDB(t))
	if err := ag.blobs.Put(ctx, "drawn", data, mimePDF); err != nil {
		t.Fatal(err)
	}
	draw := func(n, w int) image.Image {
		t.Helper()
		out, err := pageDesks.ask(ctx, ag, "drawn", n, w)
		if err != nil {
			t.Fatalf("page %d: %v", n, err)
		}
		m, _, err := image.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	white := color.RGBA{255, 255, 255, 255}
	at := func(m image.Image, what string, x, y int, want color.RGBA) {
		t.Helper()
		if !nearColour(m, x, y, want) {
			t.Errorf("%s: %v at %d,%d, want %v", what, m.At(x, y), x, y, want)
		}
	}
	m := draw(1, 1024) // 5.12 pixels a point, 512 high
	at(m, "half red on paper", 100, 412, color.RGBA{255, 128, 128, 255})
	at(m, "an annotation", 400, 412, color.RGBA{0, 0, 255, 255})
	at(m, "a form's field", 720, 412, color.RGBA{0, 255, 0, 255})
	at(m, "the paper", 100, 100, white)
	m = draw(2, 256) // turned clockwise: what was at the bottom left is at the top left
	if m.Bounds() != image.Rect(0, 0, 256, 512) {
		t.Fatalf("a turned page: %v", m.Bounds())
	}
	at(m, "a turned page's box", 40, 40, color.RGBA{0, 0, 0, 255})
	at(m, "a turned page's paper", 40, 400, white)
	if b := draw(3, 2048).Bounds(); b.Dy() > pageMaxSide || b.Dx()*b.Dy() > pageMaxPixels {
		t.Fatalf("a long page: %v", b)
	}
	if b := draw(4, 256).Bounds(); b != image.Rect(0, 0, 256, 1) {
		t.Fatalf("a wide page: %v", b)
	}
	// the agent (doc_view) sees what a person does
	seen, _, err := renderPDFPage(ctx, &docFile{data: data}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if m, err = png.Decode(bytes.NewReader(seen)); err != nil || m.Bounds() != image.Rect(0, 0, 305, 153) { // 110 dots an inch
		t.Fatalf("the agent's page: %v %v", m.Bounds(), err)
	}
	at(m, "half red on paper, seen by the agent", 30, 123, color.RGBA{255, 128, 128, 255})
	at(m, "a form's field, seen by the agent", 214, 123, color.RGBA{0, 255, 0, 255})
	if seen, _, err = renderPDFPage(ctx, &docFile{data: data}, 3); err != nil {
		t.Fatal(err)
	}
	if m, err = png.Decode(bytes.NewReader(seen)); err != nil || m.Bounds() != image.Rect(0, 0, 12, 1680) {
		t.Fatalf("a long page for the agent: %v %v", m.Bounds(), err)
	}
	// a page is laid out by its sides, so none is 0 or too short to divide by
	out, err := pageDesks.ask(ctx, ag, "drawn", 0, 0)
	if want := `{"version":0,"pages":5,"sizes":[[200,100],[100,200],[100,14000],[14000,14],[300,0.3]]}`; err != nil || string(out) != want {
		t.Fatalf("sizes: %s %v, want %s", out, err, want)
	}
}

func TestPagePixels(t *testing.T) {
	for _, c := range []struct {
		pw, ph float64
		w      int
		x, y   int
	}{
		{595.28, 841.89, 1024, 1024, 1448}, {612, 792, 256, 256, 331}, {10, 10, 2048, 2048, 2048},
		{100, 1e6, 2048, 2, 16384}, {1e6, 0.001, 2048, 2048, 1}, {1e-9, 1e9, 2048, 1, 16384},
	} {
		if x, y := pagePixels(c.pw, c.ph, c.w); x != c.x || y != c.y {
			t.Errorf("%v×%v at %d: %d×%d, want %d×%d", c.pw, c.ph, c.w, x, y, c.x, c.y)
		}
	}
	if x, y := pagePixels(600, 6000, 2048); x*y > pageMaxPixels*101/100 || x < 1000 {
		t.Errorf("a page ten times as long as it is wide: %d×%d", x, y)
	}
}

// A page of text is a small PNG that is right in every colour it has much
// of; a photo is a JPEG.
func TestPageEncoding(t *testing.T) {
	page := func() *image.RGBA {
		m := image.NewRGBA(image.Rect(0, 0, 600, 800))
		draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
		return m
	}
	kind := func(m *image.RGBA) (image.Image, string) {
		out, err := encodePage(m)
		if err != nil {
			t.Fatal(err)
		}
		got, k, err := image.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		return got, k
	}
	// ink in three hues with every shade between them and the paper, over a stripe a few steps from white
	m := page()
	stripe := color.RGBA{250, 250, 250, 255}
	draw.Draw(m, image.Rect(0, 300, 600, 340), image.NewUniform(stripe), image.Point{}, draw.Src)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 20000 {
		v := uint8(rng.IntN(256))
		m.SetRGBA(rng.IntN(600), rng.IntN(280), [3]color.RGBA{{v, v, v, 255}, {v, v, 255, 255}, {255, v, v, 255}}[i%3])
	}
	got, k := kind(m)
	if k != "png" {
		t.Fatalf("a page of text is a %s", k)
	}
	if !nearColour(got, 300, 320, stripe) || got.At(300, 320) != color.Color(stripe) || got.At(300, 500) != color.Color(color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("the stripe is %v, the paper %v", got.At(300, 320), got.At(300, 500))
	}
	for y := range 800 {
		for x := range 600 {
			if !nearColour(got, x, y, m.RGBAAt(x, y)) && apart(pixelOf(got, x, y), pixelOf(m, x, y)) > 8 {
				t.Fatalf("%d,%d is %v, was %v", x, y, got.At(x, y), m.At(x, y))
			}
		}
	}
	// the same with a soft shade, a tenth of the page: in a palette it would go in steps
	for x := range 240 {
		draw.Draw(m, image.Rect(x, 500, x+1, 700), image.NewUniform(color.RGBA{uint8(255 - x/4), uint8(x), uint8(x * 255 / 240), 255}), image.Point{}, draw.Src)
	}
	got, _ = kind(m)
	for x := 10; x < 230; x++ {
		if was, is := apart(pixelOf(m, x, 600), pixelOf(m, x-1, 600)), apart(pixelOf(got, x, 600), pixelOf(got, x-1, 600)); is > was+3 {
			t.Fatalf("a soft shade goes on by %d of 255 at %d, was %d", is, x, was)
		}
	}
	for y := range 800 { // a photo, as good as
		for x := range 600 {
			m.SetRGBA(x, y, color.RGBA{uint8(x / 3), uint8(y / 4), uint8(rng.IntN(60)), 0})
		}
	}
	if _, k := kind(m); k != "jpeg" {
		t.Fatalf("a photo is a %s", k)
	}
	if _, k := kind(page()); k != "png" {
		t.Fatalf("an empty page is a %s", k)
	}
}

func pixelOf(m image.Image, x, y int) uint32 {
	r, g, b, _ := m.At(x, y).RGBA()
	return r>>8 | g>>8<<8 | b>>8<<16
}

// deskFixture is a desk of its own with a document of six pages on it.
func deskFixture(t *testing.T) (*pageDesk, *Agent) {
	t.Helper()
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	ag := newTestAgent(t, newTestDB(t))
	if err := ag.blobs.Put(context.Background(), "b", tinyPDF("1", "2", "3", "4", "5", "6"), mimePDF); err != nil {
		t.Fatal(err)
	}
	return &pageDesk{docs: map[string]*pageDoc{}, kept: newBlobCache(1 << 20), turn: make(chan struct{}, 1), hands: make(chan struct{}, 2)}, ag
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 2000 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}

func (d *pageDesk) idle() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.docs) == 0
}

func (d *pageDesk) keeps(n int) bool {
	_, ok := d.kept.get(pageKey("b", n, 256))
	return ok
}

// A document read from its first page on has the next two drawn already; a
// page jumped to has none.
func TestPagesReadOn(t *testing.T) {
	d, ag := deskFixture(t)
	ctx := context.Background()
	if _, err := d.ask(ctx, ag, "b", 5, 256); err != nil {
		t.Fatal(err)
	}
	until(t, "done", d.idle)
	if d.keeps(6) {
		t.Fatal("a page jumped to is no reading on")
	}
	if _, err := d.ask(ctx, ag, "b", 1, 256); err != nil {
		t.Fatal(err)
	}
	until(t, "done", d.idle)
	if !d.keeps(2) || !d.keeps(3) || d.keeps(4) {
		t.Fatalf("after page 1: 2 %v, 3 %v, 4 %v", d.keeps(2), d.keeps(3), d.keeps(4))
	}
	for n := 2; n <= 6; n++ { // each is there when its turn comes
		if !d.keeps(n) {
			t.Fatalf("page %d was not drawn ahead", n)
		}
		if _, err := d.ask(ctx, ag, "b", n, 256); err != nil {
			t.Fatal(err)
		}
		until(t, "done", d.idle)
	}
	if _, err := d.ask(ctx, ag, "b", 6, 256); err != nil || !d.idle() {
		t.Fatalf("the last page has none after it: %v", err)
	}
}

// Somebody who waits for the reader gets it after the page in hand, however
// many are asked for; and a request that is gone waits no longer.
func TestPagesGiveWay(t *testing.T) {
	d, ag := deskFixture(t)
	if _, err := pdfiumPool(); err != nil { // (compiled before anybody is in line)
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := takePDF(ctx); err != nil {
		t.Fatal(err)
	}
	held := true
	defer func() {
		if held {
			leavePDF()
		}
	}()

	// gone before its turn: nothing is left of it, and nobody in line
	gone, cancel := context.WithCancel(ctx)
	answered := make(chan error, 8)
	go func() { _, err := d.ask(gone, ag, "b", 1, 256); answered <- err }()
	until(t, "in line", func() bool { return pdfInLine.Load() == 1 })
	cancel()
	if err := <-answered; !errors.Is(err, context.Canceled) {
		t.Fatalf("a request that is gone: %v", err)
	}
	until(t, "out of the line", func() bool { return pdfInLine.Load() == 0 && d.idle() })
	if _, _, err := renderPDFPage(gone, &docFile{data: tinyPDF("x")}, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("the agent's own, cancelled: %v", err)
	}

	// six pages asked for, then somebody else
	for n := 1; n <= 6; n++ {
		go func() { _, err := d.ask(ctx, ag, "b", n, 256); answered <- err }()
	}
	until(t, "all asked", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return pdfInLine.Load() == 1 && d.docs["b"] != nil && len(d.docs["b"].queue) == 6
	})
	mine := make(chan struct{})
	go func() {
		if err := takePDF(ctx); err != nil {
			t.Error(err)
		}
		close(mine)
	}()
	until(t, "behind them", func() bool { return pdfInLine.Load() == 2 })
	leavePDF()
	<-mine
	d.mu.Lock()
	left := len(d.docs["b"].queue)
	d.mu.Unlock()
	if left != 5 {
		t.Errorf("%d of 6 pages were still to be drawn when the next one had the reader, want 5", left)
	}
	leavePDF()
	held = false
	for range 6 {
		if err := <-answered; err != nil {
			t.Fatal(err)
		}
	}
	until(t, "done", d.idle)
}

// A call that doesn't come back in time costs its page, and neither the
// pages after it nor the reader.
func TestPagesTooSlow(t *testing.T) {
	d, ag := deskFixture(t)
	ctx := context.Background()
	was := pageTime
	pageTime = time.Nanosecond
	_, err := d.ask(ctx, ag, "b", 1, 2048)
	until(t, "done", d.idle)
	pageTime = was
	if err != nil && !errors.Is(err, errPageSlow) { // (drawn before the clock was looked at: fine too)
		t.Fatalf("no time to draw it: %v", err)
	}
	if _, err := d.ask(ctx, ag, "b", 1, 256); err != nil {
		t.Fatalf("with time: %v", err)
	}
	if _, n, err := renderPDFPage(ctx, &docFile{data: tinyPDF("x")}, 1); err != nil || n != 1 {
		t.Fatalf("the agent's own after it: %v", err)
	}
	until(t, "done", d.idle)
}

// The answer to a broken document reaches everybody who asked.
func TestPagesBrokenForAll(t *testing.T) {
	d, ag := deskFixture(t)
	if err := ag.blobs.Put(context.Background(), "bad", []byte("%PDF-1.4 no more"), mimePDF); err != nil {
		t.Fatal(err)
	}
	answered := make(chan error, 8)
	for n := range 8 {
		go func() { _, err := d.ask(context.Background(), ag, "bad", n/2, 256); answered <- err }()
	}
	for range 8 {
		if err := <-answered; err == nil {
			t.Fatal("a broken document was drawn")
		}
	}
	until(t, "done", d.idle)
	if _, err := d.ask(context.Background(), ag, "nowhere", 1, 256); err != errNotLoaded {
		t.Fatalf("no such blob: %v", err)
	}
}

// inflates is a stream of about mib MiB of boxes, in a few hundred KiB: the
// second of two pieces that are flushed one by one repeats as often as one
// likes, for all it refers to is the piece before it.
func inflates(mib int) string {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	piece := bytes.Repeat([]byte("0 0 1 1 re f\n"), 1<<20/13)
	var ends [2]int
	for i := range ends {
		_, _ = zw.Write(piece)
		_ = zw.Flush()
		ends[i] = z.Len()
	}
	return z.String() + strings.Repeat(string(z.Bytes()[ends[0]:]), mib-2)
}

// A page that takes all of the reader's memory costs itself alone, and not
// those that were asked for with it.
func TestPagesAfterABadOne(t *testing.T) {
	d, ag := deskFixture(t)
	ctx := context.Background()
	page := "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents %d 0 R >>"
	data := rawPDF("", "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>", fmt.Sprintf(page, 5), fmt.Sprintf(page, 6),
		pdfStream("/Filter /FlateDecode", inflates(500)), pdfStream("", "1 0 0 rg 0 0 200 200 re f"))
	if err := ag.blobs.Put(ctx, "bad", data, mimePDF); err != nil {
		t.Fatal(err)
	}
	if err := takePDF(ctx); err != nil { // (so that both are asked for before the first is begun)
		t.Fatal(err)
	}
	type answer struct {
		out []byte
		err error
	}
	var got [2]chan answer
	for i := range got {
		got[i] = make(chan answer, 1)
		go func() { out, err := d.ask(ctx, ag, "bad", i+1, 2048); got[i] <- answer{out, err} }()
		until(t, "asked", func() bool {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.docs["bad"] != nil && len(d.docs["bad"].queue) == i+1
		})
	}
	leavePDF()
	if a := <-got[0]; !errors.Is(a.err, errPageDraw) {
		t.Errorf("500 MiB of boxes: %v", a.err)
	}
	if a := <-got[1]; a.err != nil {
		t.Errorf("the page after it: %v", a.err)
	} else if m, _, err := image.Decode(bytes.NewReader(a.out)); err != nil || !nearColour(m, 1000, 1000, color.RGBA{255, 0, 0, 255}) {
		t.Errorf("the page after it: %v", err)
	}
	until(t, "done", d.idle)
}

// lentBlobs gives everybody a copy, and knows how many are still held.
type lentBlobs struct {
	*memBlobs
	held  atomic.Int32
	asked func(path string)
}

func (l *lentBlobs) Get(ctx context.Context, path string) ([]byte, error) {
	l.asked(path)
	b, err := l.memBlobs.Get(ctx, path)
	if err != nil {
		return nil, err
	}
	b = bytes.Clone(b)
	l.held.Add(1)
	runtime.AddCleanup(&b[0], func(int32) { l.held.Add(-1) }, 0)
	return b, nil
}

// Of all the documents that are looked at, the file of one is in memory: the
// one whose turn it is, not those that wait for their next.
func TestPagesOneFile(t *testing.T) {
	d, ag := deskFixture(t)
	if _, err := pdfiumPool(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	left := int32(-1)
	blobs := &lentBlobs{memBlobs: newMemBlobs()}
	blobs.asked = func(path string) {
		for i := 0; path == "c" && i < 100 && left != 0; i++ { // (a copy counts as held until it was collected)
			runtime.GC()
			time.Sleep(5 * time.Millisecond)
			left = blobs.held.Load()
		}
	}
	ag.blobs, ag.blobCache = blobs, newBlobCache(0) // (without the few small ones that are kept beside)
	if err := takePDF(ctx); err != nil {
		t.Fatal(err)
	}
	answered := make(chan error, 9)
	for _, blob := range []string{"a", "b", "c"} {
		if err := blobs.Put(ctx, blob, tinyPDF("1", "2", "3"), mimePDF); err != nil {
			t.Fatal(err)
		}
		for n := 1; n <= 3; n++ {
			go func() { _, err := d.ask(ctx, ag, blob, n, 256); answered <- err }()
		}
		until(t, "asked", func() bool {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.docs[blob] != nil && len(d.docs[blob].queue) == 3
		})
	}
	until(t, "in line", func() bool { return d.inLine.Load() == 2 })
	leavePDF()
	for range 9 {
		if err := <-answered; err != nil {
			t.Fatal(err)
		}
	}
	if left != 0 { // a and b have had a page drawn, and wait for the next
		t.Fatalf("%d other files were in memory when the third was read", left)
	}
	until(t, "done", d.idle)
}

// While a PDF is open the process's memory is held down, and not after.
func TestPDFMemoryHeld(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the PDFium module (seconds)")
	}
	was, open := debug.SetMemoryLimit(-1), int64(0)
	if err := withPDF(context.Background(), &docFile{data: tinyPDF("x")}, func(pdfium.Pdfium, references.FPDF_DOCUMENT, int) error {
		open = debug.SetMemoryLimit(-1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if after := debug.SetMemoryLimit(-1); open > pdfHeap || after != was {
		t.Fatalf("held to %d MiB while it was open, %d before and %d after", open>>20, was>>20, after>>20)
	}
}

// A call that is stopped in time says so whichever of the two that know of it
// answers first; and what it had in memory is let go of, a form's too.
func TestPagesStopped(t *testing.T) {
	d, ag := deskFixture(t)
	ctx := context.Background()
	was := pageTime
	defer func() { pageTime = was }()
	put := func(blob string, data []byte) {
		t.Helper()
		if err := ag.blobs.Put(ctx, blob, data, mimePDF); err != nil {
			t.Fatal(err)
		}
	}

	// each form is drawn ten times by the next: 10^9 boxes
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Contents 4 0 R /Resources << /XObject << /X 5 0 R >> >> >>", pdfStream("", "/X Do")}
	for n := 6; n < 14; n++ {
		objs = append(objs, pdfStream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 200 100] /Resources << /XObject << /X %d 0 R >> >>", n), strings.Repeat("/X Do ", 10)))
	}
	put("slow", rawPDF("", append(objs, pdfStream("/Type /XObject /Subtype /Form /BBox [0 0 200 100]", strings.Repeat("0 0 1 1 re f ", 10)))...))
	for i := range 30 {
		pageTime = time.Duration(20+i) * time.Millisecond
		if _, err := d.ask(ctx, ag, "slow", 1, 256); !errors.Is(err, errPageSlow) {
			t.Fatalf("stopped after %v: %v", pageTime, err)
		}
	}
	until(t, "done", d.idle)

	// a form of so many fields that PDFium reads them for minutes, one of them without a look
	const fields = 40000
	objs = []string{"", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Annots [4 0 R] >>"}
	refs := make([]string, fields)
	for i := range refs {
		refs[i] = fmt.Sprintf("%d 0 R", 4+i)
		objs = append(objs, fmt.Sprintf("<< /Type /Annot /Subtype /Widget /FT /Tx /T (f%d) /Rect [0 0 40 40] /F 4 >>", i))
	}
	objs[0] = "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [" + strings.Join(refs, " ") + "] >> >>"
	put("form", rawPDF("", objs...))
	heap := func() int {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc >> 20)
	}
	before := heap()
	pageTime = time.Second
	if _, err := d.ask(ctx, ag, "form", 1, 256); !errors.Is(err, errPageSlow) {
		t.Fatalf("a form that takes minutes: %v", err)
	}
	until(t, "done", d.idle)
	left := 0
	for range 50 {
		if left = heap() - before; left < 12 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%d MiB are left of a document that was closed", left)
}

// However long it takes to open a document and to do what was begun last, an
// opening ends before withPDF's own time is over: that has no word for whose
// fault it was.
func TestPageTimes(t *testing.T) {
	if all := pageTime + pageStint + pageTime; all > pdfCallTimeout {
		t.Fatalf("an opening may take %v, and has %v", all, pdfCallTimeout)
	}
}
