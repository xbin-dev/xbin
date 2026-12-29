package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// GET /pages and /page of a TIFF (files_pages.go), read by its process, and
// how much memory that takes.

func TestScanRoutes(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	small := dots(10, 10, 2)
	small[254] = 1
	contract := tiffOf(binary.LittleEndian, greyPage(827, 1169, 250, dots(100, 100, 2)), greyPage(83, 117, 90, small), greyPage(827, 1169, 200, dots(100, 100, 2)), greyPage(864, 550, 150, dots(204, 98, 2)))
	upload(t, ag, id, "contract.tif", "image/tiff", contract)
	upload(t, ag, id, "SCAN.TIFF", "application/octet-stream", contract)
	upload(t, ag, id, "map.tif", "image/tiff", tiffOf(binary.BigEndian, greyPage(40, 30, 9, map[int]any{339: 3})))
	upload(t, ag, id, "some.tif", "image/tiff", tiffOf(binary.BigEndian, greyPage(40, 30, 9, map[int]any{339: 3}), greyPage(40, 30, 9, nil)))
	upload(t, ag, id, "broken.tif", "image/tiff", append([]byte("II*\x00"), make([]byte, 400)...))
	upload(t, ag, id, "empty.tif", "image/tiff", nil)
	upload(t, ag, id, "empty.pdf", "application/pdf", nil)
	upload(t, ag, id, "shot.tif", "image/tiff", tinyPNG(t, 4, 4))
	upload(t, ag, id, "cut.tif", "image/tiff", contract[:827*1169+5000])
	get := func(c caller, route string) *httptest.ResponseRecorder {
		return callAs(t, mux, c, "GET", fmt.Sprintf("/runs/%d/%s", id, route), nil)
	}
	for who, c := range map[string]caller{"the owner": asAlice, "a viewer": asDave} {
		w := get(c, "pages?path=contract.tif")
		var l pageList
		if err := json.Unmarshal(w.Body.Bytes(), &l); w.Code != 200 || err != nil || l.Version != 1 || l.Pages != 3 || !slices.Equal(l.Sizes, [][2]float64{{595.44, 841.68}, {595.44, 841.68}, {304.94, 404.08}}) {
			t.Fatalf("%s: %d %s", who, w.Code, w.Body.String())
		}
	}
	for route, want := range map[string]struct{ w, h, grey int }{
		"page?path=contract.tif&n=2&w=300":  {512, 724, 200},
		"page?path=SCAN.TIFF&n=2&w=300":     {512, 724, 200},
		"page?path=contract.tif&w=2000":     {827, 1169, 250}, // never wider than it is
		"page?path=contract.tif&n=3&w=2000": {864, 1145, 150}, // in the shape it has on paper
		"page?path=contract.tif&n=3&w=500":  {512, 678, 150},
	} {
		m, _ := pageOf(t, get(asAlice, route))
		if b := m.Bounds(); b.Dx() != want.w || b.Dy() != want.h || !nearColour(m, 9, b.Dy()/20, color.RGBA{0, 0, 0, 255}) || !nearColour(m, 9, b.Dy()/2, grey8(want.grey)) {
			t.Errorf("%s: %v, %v", route, b, m.At(9, b.Dy()/2))
		}
	}
	for route, want := range map[string]struct {
		code int
		says string
	}{
		"page?path=contract.tif&n=4": {404, "it has 3 pages"},
		"pages?path=map.tif":         {415, "this kind of TIFF can't be shown"},
		"page?path=map.tif":          {415, "this kind of TIFF can't be shown"},
		"pages?path=some.tif":        {200, ""},
		"page?path=some.tif&n=2":     {200, ""},
		"pages?path=broken.tif":      {422, "damaged: it can't be read"},
		"pages?path=empty.tif":       {422, "empty"},
		"page?path=empty.tif":        {422, "empty"},
		"pages?path=empty.pdf":       {422, "empty"},
		"thumb?path=empty.tif":       {422, "empty"},
		"pages?path=shot.tif":        {415, "not a TIFF"},
		"pages?path=cut.tif":         {200, ""},
		"page?path=cut.tif":          {200, ""},
		"page?path=cut.tif&n=2":      {422, "damaged: it can't be read"},
	} {
		w := get(asAlice, route)
		var e struct{ Error string }
		if w.Code != 200 {
			_ = json.Unmarshal(w.Body.Bytes(), &e)
		}
		if w.Code != want.code || e.Error != want.says || (w.Code == 200) != (w.Header().Get("ETag") != "") {
			t.Errorf("%s: %d %q %v, want %d %q", route, w.Code, e.Error, w.Header(), want.code, want.says)
		}
	}
	if w := get(asBob, "page?path=contract.tif"); w.Code != 404 {
		t.Errorf("a stranger: %d", w.Code)
	}
	// what was drawn is there when it is asked for again, and isn't sent twice
	instead(t, []string{"/no/such/program"})
	w := get(asAlice, "page?path=contract.tif&n=2&w=300")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("asked again: %d %v", w.Code, w.Header())
	}
	r := httptest.NewRequest("GET", "/x?path=contract.tif&n=2&w=300", nil)
	r.SetPathValue("id", fmt.Sprint(id))
	r.Header.Set("If-None-Match", w.Header().Get("ETag"))
	again := httptest.NewRecorder()
	if handlePage(again, r); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("with its tag: %d", again.Code)
	}
	if w := get(asAlice, "page?path=contract.tif&n=2&w=1000"); w.Code != 502 || !strings.Contains(w.Body.String(), "what reads them doesn't start") {
		t.Errorf("nothing to read it with: %d %s", w.Code, w.Body.String())
	}
}

func grey8(v int) color.RGBA { return color.RGBA{uint8(v), uint8(v), uint8(v), 255} }

// A page in colour at 600 dots an inch, in one strip of 104 MB. It was read by
// chance, in 640 MiB, while its reader held it three times; now it holds it
// once, and has 512.
func TestScanLargeFits(t *testing.T) {
	if docRace {
		t.Skip("the race detector needs more memory than a reader has")
	}
	const w, h = 4960, 7016
	data := tiffOf(binary.LittleEndian, tiffDir{map[int]any{256: w, 257: h, 258: []int{8, 8, 8}, 277: 3, 262: inkRGB, 278: h}, [][]byte{bytes.Repeat([]byte{200, 100, 50}, w*h)}})
	if doc := (&Agent{}).asScan(&ReplFile{Path: "s.tif", Bytes: len(data)}); doc.mem != 512<<20 {
		t.Errorf("its reader has %d MiB", doc.mem>>20)
	}
	p, err := startDoc(context.Background(), docFile{Name: "s.tif", data: data, mem: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for op, args := range map[string]any{"scan": scanAsk{N: 1, W: 2048}, "picture": pictureArgs{2048, 2048, "auto"}} {
		var said any
		out, err := p.ask(context.Background(), op, args, &said)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		m, _, err := image.Decode(bytes.NewReader(out))
		if err != nil || m.Bounds().Dy() < 2000 || !nearColour(m, 700, 1000, color.RGBA{200, 100, 50, 255}) {
			t.Errorf("%s: %v %v", op, err, m.Bounds())
		}
	}
}

// The agent looks at a scan's pages with the tool it has for a PDF's: small
// enough to be sent, and told how many there are.
func TestScanIsSeenByTheAgent(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	page := func(w, h, samples int, px ...byte) tiffDir {
		bits, ink := make([]int, samples), inkIsLess
		for i := range bits {
			bits[i] = 8
		}
		if samples == 3 {
			ink = inkRGB
		}
		return tiffDir{map[int]any{256: w, 257: h, 258: bits, 277: samples, 262: ink, 278: h}, [][]byte{bytes.Repeat(px, w*h)}}
	}
	f := upload(t, ag, id, "contract.tif", "image/tiff", tiffOf(binary.LittleEndian, page(300, 200, 1, 255), page(2000, 3000, 1, 10), page(400, 300, 3, 200, 100, 50)))
	see := func(n int) (string, error) {
		return ag.runDocTool(context.Background(), run, Config{}, "doc_view", map[string]any{"path": "contract.tif", "page": float64(n)})
	}
	out, err := see(2)
	if err != nil || !strings.HasPrefix(out, fileViewOK+"contract.p2.png (image/png") || !strings.Contains(out, "page 2 of 3 of contract.tif") {
		t.Fatalf("%v %s", err, out)
	}
	pf, err := ag.db.replFile(id, "contract.p2.png")
	if err != nil || pf.W != 1200 || pf.H != 1800 {
		t.Fatalf("%v: %+v", err, pf)
	}
	if out, err = see(3); err != nil {
		t.Fatal(err)
	}
	call := toolCall{}
	call.Function.Name = "doc_view"
	if got := shownImages(call, out); len(got) != 1 || !strings.HasPrefix(got[0], "contract.p3.") {
		t.Errorf("shown: %v of %s", got, out)
	}
	if _, err = see(4); err == nil || !strings.Contains(err.Error(), "3") {
		t.Errorf("a page that isn't there: %v", err)
	}
	upload(t, ag, id, "torn.tif", "image/tiff", []byte("II*\x00\x08\x00\x00\x00"))
	if _, err = ag.runDocTool(context.Background(), run, Config{}, "doc_view", map[string]any{"path": "torn.tif", "page": 1.0}); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("a damaged one: %v", err)
	}
	note := attachmentNote([]*ReplFile{f, {Path: "a.txt", Bytes: 3}})
	if !strings.Contains(note, "doc_view shows its pages") {
		t.Error(note)
	}
	if got := attachedNames(strings.TrimSuffix(strings.TrimPrefix(note, "\n\n[attached: "), "]")); got != "contract.tif, a.txt" {
		t.Errorf("the names in it: %q", got)
	}
}
