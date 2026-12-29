package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

// D442: what a person who knows the document in Word would call wrong with
// its page, and what a stranger's document may cost. Each was so once.

const wdOne = `<w:pPr><w:pStyle w:val="A"/></w:pPr>`

func wdTabXML(text string) string { return wdRunXML("", text) + `<w:r><w:tab/></w:r>` }

func wdSettings(s string) [2]string {
	return [2]string{"settings.xml", `<w:settings ` + wdNS + `>` + s + `</w:settings>`}
}

// Between two paragraphs is the larger of their spaces, as in a browser; for
// a document that says so both. What Word chooses itself isn't there at the
// beginning, nor between the items of a list.
func TestDocsDrawnSpaces(t *testing.T) {
	space := func(before, after int) string {
		return fmt.Sprintf(`<w:spacing w:before="%d" w:after="%d"/>`, before, after)
	}
	body := wdParaXML(space(0, 300), "one") + wdParaXML(space(360, 0), "two") + wdParaXML(space(150, 0)+`<w:shd w:val="clear" w:fill="EEEEEE"/>`, "three") + wdParaXML(space(150, 75)+`<w:shd w:val="clear" w:fill="EEEEEE"/>`, "four") + wdParaXML(space(150, 0)+`<w:shd w:val="clear" w:fill="EEEEEE"/>`, "five")
	page := drawnDocx(t, docxOf(body))
	wantDrawnLook(t, page, "two", 0, "margin:24px 0 0px")
	wantDrawnLook(t, page, "five", 0, "margin:0px 0 0px", "padding-top:5px") // (in one box: what of its space the one above has not)
	page = drawnDocx(t, docxOf(body, drawnRelSettings, wdSettings(`<w:compat><w:doNotUseHTMLParagraphAutoSpacing/></w:compat>`)))
	wantDrawnLook(t, page, "two", 0, "margin:44px 0 0px") // (CSS takes the larger: the one above's is in it)
	wantDrawnLook(t, page, "five", 0, "margin:0px 0 0px", "padding-top:10px")

	auto := `<w:spacing w:before="100" w:beforeAutospacing="1" w:after="100" w:afterAutospacing="1"/>`
	item := `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>` + auto
	page = drawnDocx(t, docxOf(wdParaXML(auto, "first")+wdParaXML(auto, "next")+wdParaXML(item, "a")+wdParaXML(item, "b")+wdParaXML(item, "c")+
		`<w:tbl><w:tr><w:tc>`+wdParaXML(auto, "in a cell")+`</w:tc></w:tr></w:tbl>`,
		[2]string{"numbering", `<w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/><w:lvlText w:val="-"/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`}))
	for s, want := range map[string]string{"first": "margin:0px 0 18.7px", "next": "margin:18.7px 0 18.7px", "in a cell": "margin:0px 0 0px"} {
		wantDrawnLook(t, page, s, 0, want)
	}
	mustContain(t, "the items", page, "margin:18.7px 0 0px", "margin:0px 0 0px", "margin:0px 0 18.7px")
	wantDrawnLook(t, page, "-", 1, "margin:18.7px 0 0px") // (the first of the three)
}

var drawnRelSettings = [2]string{"rels", drawnRel("S", "settings", "settings.xml")}

// A number typed by hand and a tab: the text goes on where the later lines
// begin, or at a stop before that; the page's number stands at the right.
func TestDocsDrawnTabs(t *testing.T) {
	toc := `<w:tabs><w:tab w:val="left" w:pos="864"/><w:tab w:val="right" w:leader="dot" w:pos="9000"/></w:tabs><w:ind w:left="864" w:hanging="504"/>`
	para := func(pr string, runs ...string) string {
		return `<w:p><w:pPr>` + pr + `</w:pPr>` + strings.Join(runs, "") + `</w:p>`
	}
	long := strings.Repeat("a title that goes on ", 7)
	page := drawnDocx(t, docxOf(
		para(toc, wdTabXML("1.1"), wdTabXML("A chapter"), wdRunXML("", "12"))+
			para(`<w:ind w:left="720" w:hanging="720"/>`, wdTabXML("(a)"), wdRunXML("", "typed"))+
			para(`<w:tabs><w:tab w:val="right" w:leader="dot" w:pos="9000"/></w:tabs>`, wdTabXML(long), wdRunXML("", "345"))+
			para(``, wdTabXML("x"), wdRunXML("", "y")),
		drawnRelSettings, wdSettings(`<w:defaultTabStop w:val="1304"/>`)))
	wantDrawnLook(t, page, "1.1", 0, "min-width:min(33.6px,") // (what hangs out of the text, and no dots after it)
	if n := strings.Count(page, `<span class="ld `); n != 2 {
		t.Fatalf("%d leaders", n)
	}
	wantDrawnLook(t, page, "(a)", 0, "min-width:min(48px,")
	wantDrawnLook(t, page, "345", 0, "flex:none")
	mustContain(t, "the stops nobody set", page, "body{tab-size:86.9px}")

	lvl := func(i int, form, text, jc, pr string) string {
		return fmt.Sprintf(`<w:lvl w:ilvl="%d"><w:start w:val="3"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="%s"/><w:pPr>%s</w:pPr></w:lvl>`, i, form, text, jc, pr)
	}
	item := func(at int, s string) string {
		return wdParaXML(fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="1"/></w:numPr>`, at), s)
	}
	page = drawnDocx(t, docxOf(item(0, "early")+item(1, "roman")+item(2, "plain"), [2]string{"numbering", `<w:abstractNum w:abstractNumId="0">` +
		lvl(0, "decimal", "%1.", "left", `<w:tabs><w:tab w:val="num" w:pos="720"/></w:tabs><w:ind w:left="2160" w:hanging="2160"/>`) +
		lvl(1, "lowerRoman", "%2.", "right", `<w:ind w:left="2160" w:hanging="180"/>`) + lvl(2, "decimal", "%3", "left", ``) +
		`</w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`}))
	wantDrawnLook(t, page, "3.", 0, "min-width:min(48px,")                                                             // the stop, not the indent further in
	wantDrawnLook(t, page, "iii.", 0, "margin-inline-start:-", "text-align:end", "padding-inline-end:12px", "+ 12px)") // it ends where the others begin
	wantDrawnLook(t, page, "3<", 0, "min-width:min(48px,")                                                             // no indent at all: half an inch
}

// What hangs out of the text is within its box, and larger text in a line
// that is to be so high at least has room.
func TestDocsDrawnHanging(t *testing.T) {
	page := drawnDocx(t, docxOf(
		wdParaXML(`<w:shd w:val="clear" w:fill="EEEEEE"/><w:ind w:left="360" w:hanging="360"/>`, "shaded")+
			`<w:p><w:pPr><w:spacing w:line="225" w:lineRule="atLeast"/></w:pPr>`+wdRunXML(``, "small ")+wdRunXML(`<w:sz w:val="56"/>`, "large")+`</w:p>`+
			`<w:p>`+wdRunXML(`<w:bdr w:val="dashed" w:sz="12" w:color="FF0000"/>`, "bordered")+`</w:p>`))
	wantDrawnLook(t, page, "shaded", 0, "padding-inline-start:calc(24px + 0px)", "text-indent:-24px", "!margin-inline-start")
	wantDrawnLook(t, page, "large", 0, "line-height:max(15px,1.17em)")
	wantDrawnLook(t, page, "bordered", 0, "border:2px dashed #FF0000")
}

// Each section has its own header and footer, and its columns.
func TestDocsDrawnSectionParts(t *testing.T) {
	part := func(s string) string { return `<w:hdr ` + wdNS + `>` + wdParaXML("", s) + `</w:hdr>` }
	ends := func(s, sect string) string { return wdParaXML(`<w:sectPr>`+sect+`</w:sectPr>`, s) }
	refs := func(h, f string) string {
		return `<w:headerReference w:type="default" r:id="` + h + `"/><w:footerReference w:type="default" r:id="` + f + `"/>`
	}
	column := `<w:p><w:r><w:br w:type="column"/></w:r></w:p>`
	page := drawnDocx(t, docxOf(
		ends("cover", refs("E", "F1"))+ends("text", refs("H1", "F1"))+ends("more of it", ``)+ends("annex", refs("H2", "F2"))+
			wdParaXML("", "left")+column+wdParaXML("", "right")+`<w:sectPr><w:type w:val="continuous"/><w:cols w:num="2" w:equalWidth="0"><w:col w:w="2400" w:space="480"/><w:col w:w="6480"/></w:cols></w:sectPr>`,
		[2]string{"rels", drawnRel("E", "header", "e.xml") + drawnRel("H1", "header", "h1.xml") + drawnRel("H2", "header", "h2.xml") + drawnRel("F1", "footer", "f1.xml") + drawnRel("F2", "footer", "f2.xml")},
		[2]string{"e.xml", part("")}, [2]string{"h1.xml", part("findings")}, [2]string{"h2.xml", part("tables")},
		[2]string{"f1.xml", strings.ReplaceAll(part("page 1"), "w:hdr", "w:ftr")}, [2]string{"f2.xml", strings.ReplaceAll(part("annex 1"), "w:hdr", "w:ftr")}))
	if got := drawnText(t, page); got != "cover\nfindings\ntext\nmore of it\npage 1\ntables\nannex\nleft\nright\nannex 1" {
		t.Fatalf("got:\n%s", got)
	}
	mustContain(t, "uneven columns", page, "flex:160 1 0", "flex:432 1 0", "gap:32px")
	page = drawnDocx(t, docxOf(wdParaXML("", "left")+column+wdParaXML("", "right")+column+wdParaXML("", "below")+`<w:sectPr><w:cols w:num="2" w:sep="1"/></w:sectPr>`))
	mustContain(t, "even ones", page, "column-count:2;column-gap:48px;column-rule:1px solid", ">left</p>\n<div class=\"tn\"></div><p", ">right</p>\n</div><div class=\"cols ")
	if page = drawnDocx(t, docxOf(wdParaXML("", "one")+column+wdParaXML("", "two"))); strings.Count(page, `<div class="page `) != 2 {
		t.Error("where there is one column, the next is on the next page")
	}
	// (one column is a place with columns still: what a break puts into the next is outside of the page)
	mustContain(t, "none in a narrow frame", page[strings.Index(page, "@media(max-width:600px)"):], ".cols{columns:auto!important}")
}

func wdAnchorXML(h, v, extent, wrap, what string) string {
	return `<w:r><w:drawing><wp:anchor behindDoc="0"><wp:positionH relativeFrom="` + h + `</wp:positionH><wp:positionV relativeFrom="` + v + `</wp:positionV><wp:extent ` + extent + `/><wp:` + wrap + `/><a:graphic><a:graphicData>` + what + `</a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`
}

func TestDocsDrawnPlaces(t *testing.T) {
	box := func(text, fit string) string {
		return `<wps:wsp><wps:spPr><a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="156082"/></a:solidFill></wps:spPr><wps:txbx><w:txbxContent>` + wdParaXML("", text) + `</w:txbxContent></wps:txbx><wps:bodyPr>` + fit + `</wps:bodyPr></wps:wsp>`
	}
	at := func(n int) string { return fmt.Sprintf(`"><wp:posOffset>%d</wp:posOffset>`, n*9525) }
	picture := `<pic:pic><pic:blipFill><a:blip r:embed="P"/></pic:blipFill><pic:spPr><a:xfrm rot="5400000"/></pic:spPr></pic:pic>`
	page := drawnDocx(t, docxOf(
		`<w:p>`+wdAnchorXML(`page`+at(0), `page`+at(0), `cx="7772400" cy="952500"`, "wrapTopAndBottom", box("a band", ``))+wdRunXML("", "below it")+`</w:p>`+
			`<w:p>`+wdAnchorXML(`page`+at(80), `page`+at(500), `cx="952500" cy="190500"`, "wrapNone", box("fixed", `<a:noAutofit/>`))+
			wdAnchorXML(`page`+at(80), `page`+at(600), `cx="952500" cy="190500"`, "wrapNone", box("grows", `<a:spAutoFit/>`))+wdRunXML("", "x")+`</w:p>`+
			`<w:p>`+wdAnchorXML(`column`+at(0), `paragraph`+at(150), `cx="952500" cy="952500"`, "wrapSquare", box("lower", ``))+wdRunXML("", "beside")+`</w:p>`+
			`<w:p><w:r><w:drawing><wp:inline><wp:extent cx="1905000" cy="952500"/><a:graphic><a:graphicData>`+picture+`</a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
		[2]string{"rels", drawnRel("P", "image", "p.png")}, [2]string{"p.png", string(drawnNoise(t, 40, 20))}))
	wantDrawnLook(t, page, "a band", 1, "width:816px", "left:0%;top:0px", "max-width:100%")
	mustContain(t, "the room below a band", page, `<span class="sp `, "{height:4px}") // (100 less the margin of 96)
	wantDrawnLook(t, page, "fixed", 1, "min-height:20px;max-height:20px;overflow:visible")
	wantDrawnLook(t, page, "grows", 1, "min-height:20px", "!max-height")
	wantDrawnLook(t, page, "lower", 1, "margin:150px ", "shape-outside:margin-box inset(150px 0 0 0)")
	// a picture on its side: 200 by 100 takes 100 by 200
	mustContain(t, "a turned one", page, "width:100px;aspect-ratio:100/200", "left:-50%;top:25%;width:200%;transform:rotate(90deg);height:50%")
}

// A field within a field, as in the footer of many a letter: growing the list
// of open ones was once the end of the page. And page numbers whose writer
// leaves them to Word.
func TestDocsDrawnFields(t *testing.T) {
	mark := func(kind string) string { return `<w:r><w:fldChar w:fldCharType="` + kind + `"/></w:r>` }
	code := func(s string) string { return `<w:r><w:instrText xml:space="preserve">` + s + `</w:instrText></w:r>` }
	inner := func(s string) string {
		return mark("begin") + code(s) + mark("separate") + wdRunXML("", "1") + mark("end")
	}
	page := drawnDocx(t, docxOf(
		`<w:p>`+wdRunXML("", "so ")+mark("begin")+code(" IF ")+inner(" PAGE ")+code(" = ")+mark("begin")+code("NUMPAGES")+mark("end")+code(` "last" "on" `)+mark("separate")+wdRunXML("", "last")+mark("end")+wdRunXML("", " it is")+`</w:p>`+
			`<w:p>`+wdRunXML("", "Page ")+mark("begin")+code("PAGE")+mark("end")+wdRunXML("", " of ")+`<w:fldSimple w:instr=" NUMPAGES "/>`+`</w:p>`))
	if got := drawnText(t, page); got != "so last it is\nPage # of #" {
		t.Fatalf("got:\n%s", got)
	}
}

// The document isn't cut into pages, so the numbers Word stored for some page
// aren't in its headers and footers, where they say nothing else.
func TestDocsDrawnPageNumbers(t *testing.T) {
	mark := func(kind string) string { return `<w:r><w:fldChar w:fldCharType="` + kind + `"/></w:r>` }
	field := func(code, result string) string {
		s := mark("begin") + `<w:r><w:instrText xml:space="preserve"> ` + code + ` \* MERGEFORMAT </w:instrText></w:r>`
		if result != "" {
			s += mark("separate") + wdRunXML("", result)
		}
		return s + mark("end")
	}
	n, of := field("PAGE", "1"), field("NUMPAGES", "3")
	tab := `<w:r><w:tab/></w:r>`
	para := func(runs ...string) string {
		return `<w:p><w:pPr><w:tabs><w:tab w:val="center" w:pos="4680"/><w:tab w:val="right" w:pos="9360"/></w:tabs></w:pPr>` + strings.Join(runs, "") + `</w:p>`
	}
	say := func(s string) string { return wdRunXML("", s) }
	shape := func(in string) string { // as Word has one, and once more for those that don't know its form
		return `<w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wp:inline><wp:extent cx="952500" cy="476250"/><wp:docPr id="1" name="s"/><a:graphic><a:graphicData><wps:wsp><wps:spPr><a:prstGeom prst="ellipse"/><a:solidFill><a:srgbClr val="1F3864"/></a:solidFill></wps:spPr><wps:txbx><w:txbxContent>` + in +
			`</w:txbxContent></wps:txbx><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic></wp:inline></w:drawing></mc:Choice></mc:AlternateContent><w:pict><v:oval style="width:60pt;height:30pt" fillcolor="#1F3864"><v:textbox><w:txbxContent>` + in + `</w:txbxContent></v:textbox></v:oval></w:pict></w:r>`
	}
	for name, c := range map[string]struct{ foot, want string }{
		"Page 1 of 3":                {para(say("Page "), n, say(" of "), of), ""},
		"in other languages":         {para(say("Strona "), n, say(" z "), of) + para(say("Seite "), n, say(" von "), of) + para(say("第"), n, say("页 共"), of, say("页")), ""},
		"a number and signs":         {para(say("- "), n, say(" -")) + para(n, say("/"), of) + para(tab, tab, n), ""},
		"one of Word's own":          {para(n, say(" | "), say("P a g e")), ""},
		"a field in one piece":       {para(say("p. "), `<w:fldSimple w:instr=" PAGE ">`+say("7")+`</w:fldSimple>`), ""},
		"numbers left to Word":       {para(say("Page "), field("PAGE", ""), say(" of "), `<w:fldSimple w:instr="NUMPAGES"/>`), ""},
		"in a table":                 {`<w:tbl><w:tr><w:tc>` + para(say("ACME")) + `</w:tc><w:tc>` + para(say("Page "), n) + `</w:tc></w:tr></w:tbl>`, "ACME"},
		"a line by itself":           {para(say("ACME Ltd")) + para(say("Page "), n), "ACME Ltd"},
		"beside a name, at a stop":   {para(say("ACME Ltd"), tab, say("Page "), n, say(" of "), of, tab, say("2026")), "ACME Ltd2026"},
		"within a sentence":          {para(say("Contract 17, page "), n), "Contract 17, page 1"},
		"beside a year":              {para(say("2026 "), n), "2026 1"},
		"another field":              {para(field("DATE", "5 May")), "5 May"},
		"a word that isn't a page's": {para(say("Annex "), n), "Annex 1"},
		"a total that was typed":     {para(say("Page "), n, say(" of 12")), ""},
		"a number that is no total":  {para(say("3 | "), n), "3 | 1"},
		"as Word 95 had it":          {para(say("- "), `<w:r><w:pgNum/></w:r>`, say(" -")), ""},
		"in a shape of its own":      {para(shape(para(say("Page "), n) + para())), ""},
		"in a shape with a name":     {para(shape(para(say("ACME")) + para(n))), "ACME\nACME"},
		"a shape without a word":     {para(shape(para())) + para(n), ""},
	} {
		page := drawnDocx(t, docxOf(wdParaXML("", "text, page 1")+`<w:sectPr><w:footerReference w:type="default" r:id="F"/><w:headerReference w:type="default" r:id="H"/></w:sectPr>`,
			[2]string{"rels", drawnRel("F", "footer", "f.xml") + drawnRel("H", "header", "h.xml")}, [2]string{"f.xml", `<w:ftr ` + wdNS + `>` + c.foot + `</w:ftr>`}, [2]string{"h.xml", `<w:hdr ` + wdNS + `>` + para(n) + `</w:hdr>`}))
		if got, _ := strings.CutPrefix(drawnText(t, page), "text, page 1"); strings.TrimSpace(got) != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if foot := strings.Contains(page, `<div class="ft `); foot != (c.want != "" || strings.HasPrefix(name, "a shape")) || strings.Contains(page, `<div class="hd `) {
			t.Errorf("%s: a footer %v, or a header", name, foot)
		}
	}
}

// Word has every line of a table of contents in the look of a link, and
// doesn't show it.
func TestDocsDrawnContents(t *testing.T) {
	link := `<w:hyperlink w:anchor="_Toc1">` + wdRunXML(`<w:rStyle w:val="L"/>`, "%s") + `</w:hyperlink>`
	page := drawnDocx(t, docxOf(`<w:p><w:pPr><w:pStyle w:val="C"/></w:pPr>`+fmt.Sprintf(link, "a chapter")+`</w:p><w:p>`+fmt.Sprintf(link, "a link")+`</w:p>`,
		[2]string{"styles", `<w:style w:type="paragraph" w:styleId="C"><w:name w:val="toc 1"/></w:style><w:style w:type="character" w:styleId="L"><w:name w:val="Hyperlink"/><w:rPr><w:color w:val="0563C1"/><w:u w:val="single"/></w:rPr></w:style>`}))
	wantDrawnLook(t, page, "a chapter", 0, "!underline", "!0563C1")
	wantDrawnLook(t, page, "a link", 0, "underline", "color:#0563C1")
}

// A table beside something the text goes around keeps its width (it goes
// below where there is too little room), and one set in keeps its last edge.
func TestDocsDrawnTableRoom(t *testing.T) {
	page := drawnDocx(t, docxOf(`<w:tbl><w:tblPr><w:tblInd w:w="150" w:type="dxa"/></w:tblPr><w:tblGrid><w:gridCol w:w="6000"/><w:gridCol w:w="3600"/></w:tblGrid><w:tr><w:tc>`+wdParaXML("", "a")+`</w:tc><w:tc>`+wdParaXML("", "b")+`</w:tc></w:tr></w:tbl>`))
	wantDrawnLook(t, page, "a<", 4, "width:min(640px,100% - 10px);margin-inline-start:10px")
	wantDrawnLook(t, page, "a<", 3, "width:max(100%,104px)")
}

// What a small file can cost: a tag of nothing but names, a style with more
// to say than anybody's, styles based on each other in a circle, elements in
// each other where nobody looks. (Those that were slow took all of the time
// there is for a page.)
func TestDocsDrawnCost(t *testing.T) {
	within := func(name string, data []byte, want error) {
		t.Helper()
		if len(data) > 256<<10 {
			t.Fatalf("%s: a file of %d KB", name, len(data)>>10)
		}
		var was, is runtime.MemStats
		runtime.ReadMemStats(&was)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			page, err := drawnHere(ctx, "x.docx", data)
			if fault := drawnFault(page); err == nil && fault != "" {
				err = errors.New(fault)
			}
			done <- err
		}()
		select {
		case err := <-done:
			if fmt.Sprint(err) != fmt.Sprint(want) {
				t.Errorf("%s: %v, want %v", name, err, want)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: it never ends", name)
		}
		runtime.ReadMemStats(&is)
		if mb := (is.TotalAlloc - was.TotalAlloc) >> 20; mb > 1500 && !docRace { // (the race detector's pools let go of what they are given)
			t.Errorf("%s: %d MB", name, mb)
		}
	}
	para := `<w:p>` + wdOne + `<w:r><w:t>x</w:t></w:r></w:p>`
	style := func(kind, s string) [2]string {
		return [2]string{"styles", `<w:style w:type="` + kind + `" w:styleId="A"><w:name w:val="A"/>` + s + `</w:style>`}
	}
	within("names in one tag", docxOf(`<w:p `+strings.Repeat("a ", 10_000_000)+`/>`), errDrawnBig)
	within("names in a relationship", docxOf(para, [2]string{"rels", `<Relationship ` + strings.Repeat("a ", 10_000_000) + `/>`}), nil)
	within("the stops of a style", docxOf(strings.Repeat(para, 10_000), style("paragraph", `<w:pPr><w:tabs>`+strings.Repeat(`<w:tab w:val="left" w:pos="1"/>`, 300_000)+`</w:tabs></w:pPr>`)), nil)
	within("the cells of a style", docxOf(strings.Repeat(`<w:tbl><w:tblPr><w:tblStyle w:val="A"/></w:tblPr><w:tr>`+strings.Repeat(`<w:tc><w:p/></w:tc>`, 20)+`</w:tr></w:tbl>`, 500),
		style("table", `<w:tcPr>`+strings.Repeat(`<w:shd w:val="pct20" w:fill="123456"/>`, 300_000)+`</w:tcPr>`)), nil)
	within("a circle of styles", docxOf(para, [2]string{"styles", `<w:style w:type="paragraph" w:styleId="A"><w:basedOn w:val="B"/></w:style><w:style w:type="character" w:styleId="B"><w:basedOn w:val="C"/></w:style><w:style w:type="character" w:styleId="C"><w:basedOn w:val="B"/></w:style>`}), nil)
	within("a page for each letter", docxOf(strings.Repeat(`<w:p><w:r><w:t>x</w:t><w:br w:type="page"/></w:r></w:p>`, 300_000)), nil)
	within("columns of nothing", docxOf(strings.Repeat(`<w:p><w:r><w:br w:type="column"/></w:r></w:p>`, 300_000)+`<w:sectPr><w:cols w:num="2"/></w:sectPr>`), nil)
	within("elements in what is passed over", docxOf(`<w:p><w:proofErr>`+strings.Repeat("<a>", 5_000_000)), nil)
}

func TestDocsTagsFit(t *testing.T) {
	names := strings.Repeat("a ", docMaxNames/2)
	for s, want := range map[string]bool{
		`<a b="` + names + names + `"/>`: true, `<a>` + names + names + `</a>`: true, `<a ` + names[4:] + `/>`: true,
		`<a ` + names + names + `/>`: false, `<!-- it's <"-->` + `<a ` + names + names + `/>`: false, `<a b='>' ` + names + names: false,
	} {
		if tagsFit([]byte(s)) != want {
			t.Errorf("%s: %v", wdCut(s, 30), !want)
		}
	}
	if _, err := readDocx(context.Background(), docxOf(`<w:p `+names+names+`/>`)); !errors.Is(err, errDocTooBig) {
		t.Errorf("read for the model: %v", err)
	}
}

// A picture that makes the decoder fail altogether gives its turn back: the
// pictures of every conversation wait for one.
func TestDocsDrawnTurns(t *testing.T) {
	image.RegisterFormat("failing", "FAILING!", func(io.Reader) (image.Image, error) { panic("index out of range") },
		func(io.Reader) (image.Config, error) { return image.Config{Width: 900, Height: 900}, nil })
	doc := docxOf(`<w:p>`+wdPicXML(`r:embed="P"`, 100, 100, "")+`</w:p>`, [2]string{"rels", drawnRel("P", "image", "p.png")}, [2]string{"p.png", "FAILING!"})
	for range cap(thumbSem) + 1 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if _, err := drawnHere(ctx, "x.docx", doc); err == nil || err.Error() != errDocBroken.Msg {
			t.Errorf("%v", err)
		}
		cancel()
	}
	if len(thumbSem) != 0 {
		t.Fatalf("%d turns are never given back", len(thumbSem))
	}
}
