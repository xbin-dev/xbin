// docs_docx_foot.go — the page numbers in the headers and footers of a Word
// document (docs_docx_view.go). The document isn't cut into pages here, and
// the number the file has is one that Word stored for some page of its own:
// at the end of a whole contract stood "Page 1 of 3", and who read it looked
// for two more. So what is nothing but such numbers is left out.
package main

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// wdPageWords are what stands beside a page's number and says no more than
// that it is one, or that so many follow.
var wdPageWords = func() map[string]bool {
	all := map[string]bool{}
	for _, w := range strings.Fields(`page pages pg p pag pagina pagine página páginas pàgina páxina seite seiten s blatt bl
		strona strony stron str strana strany stran stránka stránky stranica sida sidan sidor side sider sivu sivua oldal lk lpp psl sayfa
		страница страницы страниц стр с сторінка сторінок σελίδα σελ 第 页 頁 ページ 쪽 페이지 trang halaman
		of von van de di do du sur z ze iz od af av från fra из з от από / 共 全 총 trên dari`) {
		all[w] = true
	}
	return all
}()

// wdUnpaged is blocks of a header or a footer without the paragraphs that
// have nothing but page numbers, and without the shapes that had nothing else
// on them (Word offers a page's number in a circle, or on a ribbon). In the
// other paragraphs what stands between two tabs or breaks goes where it is
// nothing else.
func wdUnpaged(kids []*wdNode) []*wdNode {
	out := kids[:0]
	for _, k := range kids {
		written := wdWritten(k.onShape())
		k.kids = wdUnpaged(k.kids) // (a cell's, a shape's)
		if k.name == "p" && k.unpage() || written && !wdWritten(k.onShape()) {
			continue
		}
		out = append(out, k)
	}
	return out
}

// onShape is what is written on a shape (nil: it is none, or has nothing).
func (n *wdNode) onShape() *wdNode {
	if box := n.kid("wps:txbx"); box != nil {
		return box.kid("txbxContent")
	}
	return n.kid("v:textbox").kid("txbxContent")
}

// wdWritten: there is something to see in n.
func wdWritten(n *wdNode) bool {
	switch {
	case n == nil, n.name == "":
		return false
	case n.name == "t":
		return strings.TrimSpace(n.text) != ""
	case n.name == "drawing", n.name == "pict", n.name == "object", n.name == "sym":
		return true
	}
	return slices.ContainsFunc(n.kids, wdWritten)
}

// wdStrip is what stands between two tabs or breaks of a paragraph.
type wdStrip struct {
	nodes []*wdNode // its texts
	words string    // of them, what isn't a page's number
	paged bool      // some of them are
	other bool      // there is something in it that is no text
}

// unpage takes a paragraph's page numbers out. true: there was nothing else
// in it.
func (n *wdNode) unpage() (gone bool) {
	strips := []*wdStrip{{}}
	var fields []wdField
	var codes [][]*wdNode // where each of them has its code
	var walk func(kids []*wdNode, paged bool)
	walk = func(kids []*wdNode, paged bool) {
		wdEach(kids, func(k *wdNode) {
			at, i := strips[len(strips)-1], len(fields)-1
			inCode, number := false, paged
			for _, f := range fields {
				inCode = inCode || !f.result
				number = number || f.result && wdPageCode.MatchString(f.code)
			}
			switch k.name {
			case "pPr", "rPr", "lastRenderedPageBreak":
			case "r", "hyperlink":
				walk(k.kids, number)
			case "fldSimple":
				if wdPageCode.MatchString(k.attr("instr")) {
					at.paged, at.nodes = true, append(at.nodes, k)
				} else {
					walk(k.kids, number)
				}
			case "fldChar":
				switch k.attr("fldCharType") {
				case "begin":
					fields, codes = append(fields, wdField{}), append(codes, nil)
				case "separate":
					if i >= 0 {
						fields[i].result = true
					}
				case "end":
					if i < 0 {
						return
					}
					if !fields[i].result && wdPageCode.MatchString(fields[i].code) { // (its number is left to Word)
						at.paged, at.nodes = true, append(at.nodes, codes[i]...)
					}
					fields, codes = fields[:i], codes[:i]
				}
			case "instrText":
				if i >= 0 && !fields[i].result && len(fields[i].code) < 4000 {
					fields[i].code += k.text
					codes[i] = append(codes[i], k)
				}
			case "pgNum": // (as Word 95 had it)
				at.paged = true
			case "tab", "ptab", "br", "cr":
				if !inCode {
					strips = append(strips, &wdStrip{})
				}
			case "t":
				if inCode {
					return
				}
				if at.nodes = append(at.nodes, k); number {
					at.paged, at.words = true, at.words+" "
				} else {
					at.words += k.text
				}
			default:
				at.other = at.other || !inCode
			}
		})
	}
	walk(n.kids, false)
	left := false
	for _, s := range strips {
		if s.paged && !s.other && wdOnlyPage(s.words) {
			gone = true
			for _, k := range s.nodes {
				k.name = "" // (which nothing is drawn for)
			}
		} else {
			left = left || s.paged || s.other || strings.TrimSpace(s.words) != ""
		}
	}
	return gone && !left
}

// wdOnlyPage: the words beside a page's number say nothing else. How many
// pages there are may be typed: "of 12".
func wdOnlyPage(s string) bool {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if wdPageWords[strings.Join(words, "")] { // (P a g e, as one of Word's own footers has it)
		return true
	}
	typed, named := false, false
	for _, w := range words {
		if n, err := strconv.Atoi(w); err == nil && n < 1000 {
			typed = true
		} else if named = true; !wdPageWords[w] {
			return false
		}
	}
	return len(words) <= 4 && (named || !typed)
}
