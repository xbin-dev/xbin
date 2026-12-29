package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/image/tiff"
	"golang.org/x/net/html"
)

// D442: GET /runs/{id}/drawn, and what every page it answers with holds to.

// drawnTags are the elements a drawn page may have, drawnAttrs their
// attributes.
var (
	drawnTags = strings.Fields(`html head meta title style body div p span h1 h2 h3 h4 h5 h6 br img table colgroup col tbody tr td ruby rt svg line path
		math mrow mi mn mo mtext mfrac msup msub msubsup msqrt mroot munder mover munderover mmultiscripts mprescripts mtable mtr mtd`)
	drawnAttrs = strings.Fields(`class style title alt src colspan rowspan dir charset name content aria-hidden viewBox preserveAspectRatio
		x1 y1 x2 y2 d fill stroke stroke-width stroke-dasharray vector-effect display linethickness largeop stretchy accent mathvariant`)
)

func oneOf(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// drawnFault is what is wrong with a drawn page ("" nothing): something it
// may not have, or markup that isn't closed where it was opened.
func drawnFault(page string) string {
	if !strings.HasPrefix(page, "<!doctype html>") || !strings.HasSuffix(page, "</html>\n") {
		return "not a whole page"
	}
	z := html.NewTokenizer(strings.NewReader(page))
	var open []string
	pictures := 0
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			if len(open) > 0 {
				return fmt.Sprintf("never closed: %v", open)
			}
			if n := len(page) - pictures; n > drawnMaxHTML+256<<10 {
				return fmt.Sprintf("%d bytes without its pictures", n)
			}
			if pictures > drawnMaxPictures {
				return fmt.Sprintf("%d bytes of pictures", pictures)
			}
			return ""
		case html.CommentToken:
			return "a comment"
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if !oneOf(drawnTags, t.Data) {
				return "the element " + t.Data
			}
			for _, a := range t.Attr {
				v := strings.ToLower(a.Val)
				switch {
				case !oneOf(drawnAttrs, a.Key):
					return "the attribute " + a.Key
				case a.Key == "src":
					if !strings.HasPrefix(v, "data:image/") {
						return "a picture from " + wdCut(a.Val, 60)
					}
					pictures += len(a.Val)
				case a.Key == "style" && strings.ContainsAny(v, "(\\@"):
					if v != "writing-mode:vertical-rl;transform:rotate(180deg)" {
						return "the style " + a.Val
					}
				}
			}
			if tt == html.StartTagToken && !oneOf([]string{"meta", "br", "img", "col"}, t.Data) {
				open = append(open, t.Data)
			}
			if t.Data == "style" {
				z.Next()
				if css := strings.ToLower(z.Token().Data); strings.Contains(css, "url(") || strings.Contains(css, "@import") || strings.Contains(css, "\\") || strings.Contains(css, "expression") {
					return "a style that loads something"
				} else if strings.Count(css, "{") != strings.Count(css, "}") {
					return "a style that isn't closed"
				}
			}
		case html.EndTagToken:
			t := z.Token()
			if len(open) == 0 || open[len(open)-1] != t.Data {
				return fmt.Sprintf("</%s> within %v", t.Data, open)
			}
			open = open[:len(open)-1]
		}
	}
}

// drawnText is what a drawn page says: a line for each paragraph, cell and
// break, without the styles.
func drawnText(t testing.TB, page string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		block := false
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head":
				return
			case "br", "p", "div", "td", "h1", "h2", "h3", "h4", "h5", "h6":
				block = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			b.WriteString("\n")
		}
	}
	walk(doc)
	var out []string
	for _, l := range strings.Split(b.String(), "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// drawnHere draws a document the way its process does, in this one.
func drawnHere(ctx context.Context, name string, data []byte) (string, error) {
	q := docQuestion{Op: "drawn"}
	if end, ok := ctx.Deadline(); ok {
		q.Left = time.Until(end)
	}
	a, page := (&docHand{docFile: docFile{Name: name, data: data}}).answer(q)
	if a.Error != "" {
		return "", &docError{a.Error, a.Code}
	}
	return string(page), nil
}

// closeBooks lets go of all the workbooks that are held, and says how many
// there were.
func closeBooks(t *testing.T) int {
	t.Helper()
	books.mu.Lock()
	defer books.mu.Unlock()
	held, idle := len(books.books), books.idleLocked("")
	for _, k := range idle {
		books.endLocked(k)
	}
	for k := range books.books {
		t.Errorf("%s is still being asked", k)
	}
	return held
}

// readers counts the processes this one has started for documents, those
// that ended and were never waited for too.
func readers(t *testing.T) (n int) {
	t.Helper()
	if _, err := os.ReadDir("/proc"); err != nil {
		t.Skip("no /proc")
	}
	return len(procsOf(""))
}

// procsOf are this process's own, of the program named ("" any).
func procsOf(name string) (pids []int) {
	all, _ := os.ReadDir("/proc")
	for _, d := range all {
		pid, no := strconv.Atoi(d.Name())
		b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if no != nil || err != nil {
			continue
		}
		head, rest, _ := strings.Cut(string(b), ") ")
		if f := strings.Fields(rest); len(f) > 1 && f[1] == strconv.Itoa(os.Getpid()) && (name == "" || strings.HasSuffix(head, "("+name)) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func TestDrawnRoute(t *testing.T) {
	ag, mux := accessFixture(t)
	ctx := context.Background()
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	put := func(path, mime string, data []byte) {
		t.Helper()
		if _, _, _, err := ag.putFileData(ctx, id, path, data, mime, nil); err != nil {
			t.Fatal(err)
		}
	}
	get := func(c caller, q string, match string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", fmt.Sprintf("/runs/%d/drawn?path=%s", id, q), nil)
		r.Header.Set("X-XBin-From", c.from)
		r.Header.Set("X-XBin-Role", "admin")
		r.Header.Set("X-XBin-User", c.user)
		r.Header.Set("X-XBin-User-Level", c.level)
		if match != "" {
			r.Header.Set("If-None-Match", match)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	// what an encrypted .docx and an old .doc are kept in: the names of their streams
	older := func(stream string) []byte {
		b := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 600)...)
		for _, u := range utf16.Encode([]rune(stream)) {
			b = binary.LittleEndian.AppendUint16(b, u)
		}
		return b
	}
	put("out/r.docx", mimeDocx, docxOf("<w:p><w:r><w:t>the first form</w:t></w:r></w:p>"))
	put("out/r.docx", mimeDocx, docxOf("<w:p><w:r><w:t>the second form</w:t></w:r></w:p>"))
	put("t.dotm", "application/octet-stream", docxOf("<w:p><w:r><w:t>a template</w:t></w:r></w:p>"))
	slide := func(text string) string {
		return pvSlideXML("", pvPh(`type="title"`, `<a:p><a:r><a:t>`+text+`</a:t></a:r></a:p>`))
	}
	put("out/deck.pptx", mimePptx, pvDeckOf(t, []string{slide("As it was")}, nil))
	put("out/deck.pptx", mimePptx, pvDeckOf(t, []string{slide("As it is"), slide("Two")}, nil))
	put("show.ppsx", "application/octet-stream", pvDeckOf(t, []string{slide("A show")}, nil))
	put("junk.pptx", mimePptx, []byte("PK\x03\x04 no deck"))
	put("none.pptx", mimePptx, pvDeckOf(t, nil, nil))
	put("shot.png", "image/png", tinyPNG(t, 4, 4))
	var scan bytes.Buffer
	if err := tiff.Encode(&scan, image.NewGray(image.Rect(0, 0, 300, 200)), nil); err != nil {
		t.Fatal(err)
	}
	put("scan.docx", mimeDocx, docxOf(`<w:p>`+wdPicXML(`r:embed="P"`, 300, 200, "")+`</w:p>`, [2]string{"rels", drawnRel("P", "image", "p.tif")}, [2]string{"p.tif", scan.String()}))
	put("junk.docx", mimeDocx, []byte("\x01\x02 no document"))
	put("zip.docx", mimeDocx, zipOf(t, [2]string{"other.txt", "x"}))
	put("sheet.docx", mimeDocx, zipOf(t, [2]string{"_rels/.rels", `<Relationships><Relationship Id="a" Type="x/officeDocument" Target="xl/workbook.xml"/></Relationships>`}, [2]string{"xl/workbook.xml", "<workbook/>"}))
	put("locked.docx", mimeDocx, older("EncryptedPackage"))
	put("old.docx", mimeDocx, older("WordDocument"))
	put("minutes.doc", "application/octet-stream", older("WordDocument"))
	put("minutes", "application/msword", older("WordDocument"))
	put("show.pps", "application/vnd.ms-powerpoint", older("PowerPoint Document"))
	put("letter.doc", "application/msword", []byte("{\\rtf1 a letter}")) // (as many programs name what isn't one)
	whole := docxOf("<w:p><w:r><w:t>a letter that comes in part</w:t></w:r></w:p>")
	put("cut.docx", mimeDocx, whole[:len(whole)*2/3])
	put("none.docx", mimeDocx, nil)
	if _, err := ag.db.replPutFile(id, "text.docx", "written as text", 0); err != nil {
		t.Fatal(err)
	}

	w := get(asAlice, "out/r.docx", "")
	var got drawnPage
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Version != 2 || got.Kind != "docx" {
		t.Fatalf("drawn: %d %v %+v", w.Code, err, got)
	}
	if s := drawnText(t, got.HTML); s != "the second form" || drawnFault(got.HTML) != "" {
		t.Fatalf("what it says: %q %s", s, drawnFault(got.HTML))
	}
	etag := w.Header().Get("ETag")
	if etag == "" || w.Header().Get("Cache-Control") != "private, no-cache" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("headers: %v", w.Header())
	}
	if w := get(asAlice, "out/r.docx", etag); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != etag {
		t.Fatalf("asked again: %d %q", w.Code, w.Body.String())
	}
	w = get(asAlice, "out/r.docx&v=1", etag) // (another version is another page)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Version != 1 || drawnText(t, got.HTML) != "the first form" {
		t.Fatalf("v1: %d %v %+v", w.Code, err, got)
	}
	if w := get(asAlice, "t.dotm", ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("a template")) {
		t.Fatalf("a template: %d %s", w.Code, w.Body.String())
	}
	deck := func(q string, version, count int, says string) string {
		t.Helper()
		var got drawnPage
		w := get(asAlice, q, "")
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Version != version || got.Kind != "pptx" || got.Count != count || !strings.Contains(got.HTML, says) {
			t.Fatalf("%s: %d %v %+v", q, w.Code, err, got)
		}
		return w.Header().Get("ETag")
	}
	if now, was := deck("out/deck.pptx", 2, 2, "As it is"), deck("out/deck.pptx&v=1", 1, 1, "As it was"); now == was {
		t.Fatal("a deck and the one before it are the same page")
	}
	deck("show.ppsx", 1, 1, "A show")
	if w := get(asAlice, "scan.docx", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "data:image/jpeg;base64,") {
		t.Fatalf("a scan in a document: %d %s", w.Code, clip(w.Body.String(), 300))
	}
	if w := get(asBob, "out/r.docx", ""); w.Code != 404 {
		t.Fatalf("bob looks at alice's private document: %d", w.Code)
	}
	for q, want := range map[string]struct {
		code int
		says string
	}{
		"nope.docx":        {404, ""},
		"..%2Fx.docx":      {400, ""},
		"out/r.docx&v=x":   {400, "v must be a version"},
		"out/r.docx&v=9":   {410, "not kept"},
		"shot.png":         {415, "not a document that can be shown here"},
		"text.docx":        {415, "not a document that can be shown here"},
		"junk.docx":        {422, "not a Word document"},
		"zip.docx":         {422, "not a Word document"},
		"sheet.docx":       {422, "not a Word document"},
		"locked.docx":      {422, "protected by a password"},
		"junk.pptx":        {422, "damaged: it can't be read"},
		"cut.docx":         {422, "damaged: it can't be read"},
		"none.docx":        {422, "empty"},
		"minutes.doc":      {422, "an older .doc document: save it as .docx to see it here"},
		"minutes":          {422, "an older .doc document: save it as .docx to see it here"},
		"show.pps":         {422, "an older .ppt deck: save it as .pptx to see it here"},
		"letter.doc":       {422, "not a .docx: save it as one to see it here"},
		"none.pptx":        {422, "it has no slides"},
		"old.docx":         {422, "an older .doc document: save it as .docx to see it here"},
		"out/r.docx&sha=0": {200, ""}, // (a sum is asked about with a version)
	} {
		w := get(asAlice, q, "")
		var e struct{ Error string }
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		if w.Code != want.code || !strings.Contains(e.Error, want.says) {
			t.Errorf("%s: %d %q, want %d %q", q, w.Code, e.Error, want.code, want.says)
		}
		if w.Code == 422 && (w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "no-store") {
			t.Errorf("%s: a refusal that is kept: %v", q, w.Header())
		}
	}
}

// The desk around the paper, and what is written on it, take the colours that
// whoever shows the page has for them; the paper is white, and what is on it
// has its own.
func TestDrawnDesk(t *testing.T) {
	kept := `<w:altChunk r:id="A"/>` // (says in the document that a part of it isn't shown)
	page := drawnDocx(t, docxOf(wdParaXML("", "text")+kept))
	deck, _, err := pptxDrawn(context.Background(), pvDeckOf(t, []string{pvSlideXML("", "")}, nil), "d.pptx")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		page string
		has  []string
	}{
		"a document": {page, []string{"html{color-scheme:light}", "background:var(--desk,#E8E9EE);color:#000", ".end{margin:20px auto;text-align:center;color:var(--desk-ink,#4B4D5C)", ".page .end{color:#4B4D5C}", ".page{color-scheme:light;", "background:#fff"}},
		"a deck":     {deck, []string{"background:var(--desk,#E8E9EE);color:var(--desk-ink,#0B0C12)", ".c{display:flex;gap:10px;padding:6px 2px 0;color:var(--desk-ink,#4B4D5C)}.c b{color:var(--desk-ink,#0B0C12)}", ".r{text-align:center;color:var(--desk-ink,#4B4D5C)}", ".s{color-scheme:light;", "background:#fff;color:#000"}},
	} {
		mustContain(t, name, c.page, c.has...)
		if strings.Contains(c.page, ":root") { // (the one who shows it says it there)
			t.Errorf("%s has a :root of its own", name)
		}
	}
}

// Many ask at once and half of them go away: everybody who waits is answered,
// and no turn, no memory and no process is kept.
func TestDrawnMany(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	doc := docxOf(strings.Repeat(wdParaXML("", "some words"), 2000)+`<w:p>`+wdPicXML(`r:embed="P"`, 300, 200, "")+`</w:p>`,
		[2]string{"rels", drawnRel("P", "image", "p.png")}, [2]string{"p.png", string(drawnNoise(t, 500, 400))})
	if _, _, _, err := ag.putFileData(context.Background(), id, "d.docx", doc, mimeDocx, nil); err != nil {
		t.Fatal(err)
	}
	closeBooks(t) // (of the tests before: they make way in the middle of this one)
	before, room := readers(t), docRoom.taken
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			leaves := i%2 == 0
			if leaves {
				time.AfterFunc(time.Duration(i)*2*time.Millisecond, cancel)
			}
			r := httptest.NewRequest("GET", fmt.Sprintf("/runs/%d/drawn?path=d.docx", id), nil).WithContext(ctx)
			r.Header.Set("X-XBin-From", asAlice.from)
			r.Header.Set("X-XBin-Role", "admin")
			r.Header.Set("X-XBin-User", asAlice.user)
			r.Header.Set("X-XBin-User-Level", asAlice.level)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != 200 && !leaves {
				t.Errorf("one who waits: %d %s", w.Code, w.Body.String())
			}
		}()
	}
	wg.Wait()
	if docRoom.taken != room || len(docRoom.line) != 0 || readers(t) != before {
		t.Fatalf("%d bytes are still taken, %d wait, %d processes are left", docRoom.taken-room, len(docRoom.line), readers(t)-before)
	}
}
