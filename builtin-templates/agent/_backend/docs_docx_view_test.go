package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"time"
)

// D442: a Word document drawn as a page. The documents are small ones made
// here, shaped as Word writes them.

const wdNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
	`xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ` +
	`xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" ` +
	`xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office" ` +
	`xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"`

// docxOf packs a body with other parts, each a name below word/ and what is
// in it ("rels" for the relationships of the document).
func docxOf(body string, parts ...[2]string) []byte {
	all := [][2]string{
		{"_rels/.rels", `<Relationships><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<w:document ` + wdNS + `><w:body>` + body + `</w:body></w:document>`},
	}
	for _, p := range parts {
		switch p[0] {
		case "rels":
			all = append(all, [2]string{"word/_rels/document.xml.rels", "<Relationships>" + p[1] + "</Relationships>"})
		case "styles", "numbering", "footnotes", "endnotes":
			all = append(all, [2]string{"word/" + p[0] + ".xml", "<w:" + p[0] + " " + wdNS + ">" + p[1] + "</w:" + p[0] + ">"})
		default:
			all = append(all, [2]string{"word/" + p[0], p[1]})
		}
	}
	var t zipTB
	return zipOf(&t, all...)
}

// zipTB: zipOf asks for a test to fail; one that only makes a document has none.
type zipTB struct{ testing.TB }

func (*zipTB) Fatal(a ...any) { panic(fmt.Sprint(a...)) }

func drawnRel(id, kind, target string) string {
	return fmt.Sprintf(`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"/>`, id, kind, target)
}

func drawnRelOut(id, kind, target string) string {
	return strings.Replace(drawnRel(id, kind, target), "/>", ` TargetMode="External"/>`, 1)
}

func wdParaXML(pPr, text string) string {
	return `<w:p><w:pPr>` + pPr + `</w:pPr><w:r><w:t xml:space="preserve">` + text + `</w:t></w:r></w:p>`
}

func wdRunXML(rPr, text string) string {
	return `<w:r><w:rPr>` + rPr + `</w:rPr><w:t xml:space="preserve">` + text + `</w:t></w:r>`
}

// drawn draws a document, and holds the page to what every one must be.
func drawnDocx(t testing.TB, data []byte) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	page, err := drawDocx(ctx, data, "a <b> & c.docx")
	if err != nil {
		t.Fatal(err)
	}
	if f := drawnFault(page); f != "" {
		t.Fatalf("the page has %s:\n%s", f, wdCut(page[max(strings.Index(page, "<body>"), 0):], 3000))
	}
	return page
}

var drawnClassRE = regexp.MustCompile(`class="([^"]*)"`)

// drawnLooks is the CSS of the element whose text begins with s: its own rules,
// then those of what is around it, the nearest first.
func drawnLooks(t testing.TB, page, s string) []string {
	t.Helper()
	at := strings.Index(page, ">"+s)
	if at < 0 {
		t.Fatalf("no %q in:\n%s", s, wdCut(page[max(strings.Index(page, "<body>"), 0):], 3000))
	}
	rules := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^\.(s\d+)\{(.*)\}$`).FindAllStringSubmatch(page, -1) {
		rules[m[1]] = m[2]
	}
	var out []string
	depth := 0
	for i := at; i > strings.Index(page, "<body>"); i-- {
		if page[i] != '<' {
			continue
		}
		tag := page[i : i+strings.IndexByte(page[i:], '>')+1]
		switch {
		case strings.HasPrefix(tag, "</"):
			depth++
		case strings.HasPrefix(tag, "<br") || strings.HasPrefix(tag, "<img") || strings.HasPrefix(tag, "<col "):
		case depth > 0:
			depth--
		default:
			css := ""
			if m := drawnClassRE.FindStringSubmatch(tag); m != nil {
				for _, c := range strings.Fields(m[1]) {
					css += rules[c] + ";"
				}
			}
			out = append(out, css)
		}
	}
	return out
}

func wantDrawnLook(t *testing.T, page, s string, up int, wants ...string) {
	t.Helper()
	ls := drawnLooks(t, page, s)
	if up >= len(ls) {
		t.Fatalf("%q has no %d around it", s, up)
	}
	for _, w := range wants {
		not := strings.HasPrefix(w, "!")
		if strings.Contains(ls[up], strings.TrimPrefix(w, "!")) == not {
			t.Errorf("%q: %q, want %q", s, ls[up], w)
		}
	}
}

func TestDocsDrawnText(t *testing.T) {
	styles := `<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri"/><w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="N"><w:name w:val="Normal"/></w:style>
<w:style w:type="paragraph" w:styleId="Base"><w:name w:val="Base"/><w:basedOn w:val="N"/><w:pPr><w:jc w:val="center"/></w:pPr><w:rPr><w:b/><w:color w:val="112233"/><w:sz w:val="30"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Child"><w:name w:val="heading 2"/><w:basedOn w:val="Base"/><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:i/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Loop"><w:name w:val="Loop"/><w:basedOn w:val="Pool"/><w:rPr><w:u w:val="single"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Pool"><w:name w:val="Pool"/><w:basedOn w:val="Loop"/></w:style>
<w:style w:type="character" w:styleId="Em"><w:name w:val="Em"/><w:rPr><w:b/><w:color w:val="00AA00"/></w:rPr></w:style>`
	page := drawnDocx(t, docxOf(
		wdParaXML(`<w:pStyle w:val="Child"/>`, "A heading")+
			`<w:p><w:pPr><w:pStyle w:val="Child"/></w:pPr>`+wdRunXML(`<w:rStyle w:val="Em"/>`, "not bold in bold")+wdRunXML(`<w:b w:val="0"/><w:i w:val="false"/>`, "plain here")+`</w:p>`+
			`<w:p>`+wdRunXML(``, "Usual ")+wdRunXML(`<w:rStyle w:val="Em"/>`, "strong")+wdRunXML(`<w:u w:val="wave" w:color="FF0000"/><w:strike/>`, "marked")+wdRunXML(`<w:vertAlign w:val="superscript"/>`, "up")+
			wdRunXML(`<w:highlight w:val="yellow"/>`, "lit")+wdRunXML(`<w:shd w:val="clear" w:fill="000080"/>`, "on dark")+wdRunXML(`<w:rFonts w:ascii="Courier New"/>`, "typed")+wdRunXML(`<w:rFonts w:ascii="Some Serif"/><w:caps/>`, "odd")+wdRunXML(`<w:vanish/>`, "HIDDEN")+`</w:p>`+
			wdParaXML(`<w:pStyle w:val="Loop"/><w:jc w:val="right"/><w:ind w:left="1440" w:hanging="720"/><w:spacing w:before="240" w:after="0" w:line="480" w:lineRule="exact"/>`, "Placed")+
			wdParaXML(`<w:shd w:val="clear" w:fill="101010"/>`, "White on black")+
			`<w:p><w:r><w:t>  trimmed  </w:t></w:r><w:r><w:t xml:space="preserve"> a&lt;b&gt;&amp;"c" </w:t></w:r><w:r><w:br/></w:r><w:r><w:noBreakHyphen/><w:t>x</w:t></w:r></w:p>`,
		[2]string{"styles", styles}))
	mustContain(t, "the page", page, `<title>a &lt;b&gt; &amp; c.docx</title>`, "<h2 ", ">A heading</h2>", "a&lt;b&gt;&amp;&#34;c&#34; <br>\u2011x")
	wantDrawnLook(t, page, "A heading", 0, "text-align:center", "font-weight:700", "font-style:italic", "font-size:15pt", "color:#112233", "'Calibri',Carlito")
	wantDrawnLook(t, page, "not bold in bold", 0, "font-weight:400", "color:#00AA00") // (two of the same switch it off again)
	wantDrawnLook(t, page, "plain here", 0, "font-weight:400", "font-style:normal", "!color")
	wantDrawnLook(t, page, "strong", 0, "font-weight:700", "color:#00AA00")
	wantDrawnLook(t, page, "marked", 0, "text-decoration:underline line-through wavy #FF0000")
	wantDrawnLook(t, page, "up", 0, "vertical-align:super", "font-size:7.2pt")
	wantDrawnLook(t, page, "lit", 0, "background:#FFFF00", "color:#000")
	wantDrawnLook(t, page, "on dark", 0, "background:#000080", "color:#fff")
	wantDrawnLook(t, page, "typed", 0, "'Courier New','Liberation Mono'")
	wantDrawnLook(t, page, "odd", 0, "'Some Serif',", "text-transform:uppercase")
	wantDrawnLook(t, page, "Usual", 0, "font-size:11pt", "margin:0px 0 10.7px", "line-height:1.26")
	wantDrawnLook(t, page, "White on black", 0, "background:#101010", "color:#fff")
	placed := drawnLooks(t, page, "Placed")
	mustContain(t, "the placed one", placed[0]+placed[1], "text-decoration:underline", "text-align:end", "text-indent:max(-48px,-30px - ", "margin-inline-start:calc(min(48px,", "line-height:32px", "margin:26.7px 0 0px")
	if strings.Contains(page, "HIDDEN") || !strings.Contains(page, ">trimmed a&lt;b") {
		t.Fatalf("what isn't shown, and spaces nobody keeps:\n%s", drawnText(t, page))
	}
}

func TestDocsDrawnLists(t *testing.T) {
	lvl := func(i int, form, text, more string) string {
		return fmt.Sprintf(`<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/>%s<w:lvlText w:val="%s"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, i, form, more, text, 720*(i+1))
	}
	numbering := `<w:abstractNum w:abstractNumId="0">` + lvl(0, "decimal", "%1.", "") + lvl(1, "lowerLetter", "%2)", "") + lvl(2, "lowerRoman", "%1.%2.%3", "") + `</w:abstractNum>
<w:abstractNum w:abstractNumId="1">` + lvl(0, "decimal", "%1", `<w:pStyle w:val="H1"/>`) + lvl(1, "decimal", "%1.%2", `<w:pStyle w:val="H2"/>`) + `</w:abstractNum>
<w:abstractNum w:abstractNumId="2">` + strings.Replace(lvl(0, "bullet", "\uF0A7", ""), "</w:lvl>", `<w:rPr><w:rFonts w:ascii="Wingdings"/></w:rPr></w:lvl>`, 1) + lvl(1, "bullet", "\uF0B7", "") + `</w:abstractNum>
<w:abstractNum w:abstractNumId="3">` + lvl(0, "upperRoman", "Article %1", "") + lvl(1, "decimalZero", "Section %1.%2", `<w:isLgl/>`) + `</w:abstractNum>
<w:abstractNum w:abstractNumId="4"><w:numStyleLink w:val="Linked"/></w:abstractNum>
<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="0"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="7"/></w:lvlOverride></w:num>
<w:num w:numId="3"><w:abstractNumId w:val="1"/></w:num><w:num w:numId="4"><w:abstractNumId w:val="2"/></w:num><w:num w:numId="5"><w:abstractNumId w:val="3"/></w:num><w:num w:numId="6"><w:abstractNumId w:val="4"/></w:num>`
	styles := `<w:style w:type="paragraph" w:styleId="H1"><w:name w:val="heading 1"/><w:pPr><w:numPr><w:numId w:val="3"/></w:numPr></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="H2"><w:name w:val="heading 2"/><w:pPr><w:numPr><w:numId w:val="3"/></w:numPr></w:pPr></w:style>
<w:style w:type="numbering" w:styleId="Linked"><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr></w:style>`
	item := func(num, at int, s string) string {
		return wdParaXML(fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, at, num), s)
	}
	head := func(style, s string) string { return wdParaXML(`<w:pStyle w:val="`+style+`"/>`, s) }
	page := drawnDocx(t, docxOf(head("H1", "One")+head("H2", "One one")+item(1, 0, "a")+item(1, 0, "b")+item(1, 1, "ba")+item(1, 1, "bb")+item(1, 2, "deep")+
		item(1, 0, "c")+item(1, 1, "ca")+head("H2", "One two")+item(2, 0, "again")+item(2, 0, "and on")+item(1, 0, "goes on")+head("H1", "Two")+head("H2", "Two one")+
		item(4, 0, "square")+item(4, 1, "dot")+item(5, 0, "first")+item(5, 1, "part")+item(6, 0, "linked")+item(99, 0, "no such list")+
		wdParaXML(`<w:pStyle w:val="H1"/><w:numPr><w:numId w:val="0"/></w:numPr>`, "Unnumbered"),
		[2]string{"numbering", numbering}, [2]string{"styles", styles}))
	want := "1One\n1.1One one\n1.a\n2.b\na)ba\nb)bb\n2.b.ideep\n3.c\na)ca\n1.2One two\n7.again\n8.and on\n9.goes on\n2Two\n2.1Two one\n▪square\n•dot\nArticle Ifirst\nSection 1.01part\n10.linked\nno such list\nUnnumbered"
	if got := drawnText(t, page); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	wantDrawnLook(t, page, "2.", 0, "min-width:24px")
	mustContain(t, "headings by their style", page, "<h1 ", "<h2 ")
	for n, w := range map[[2]any]string{{27, "lowerLetter"}: "aa", {28, "upperLetter"}: "BB", {1994, "upperRoman"}: "MCMXCIV", {112, "ordinal"}: "112th", {22, "ordinal"}: "22nd", {0, "lowerRoman"}: "0", {5, "chicago"}: "5"} {
		if got := wdNumber(n[0].(int), n[1].(string)); got != w {
			t.Errorf("%v: %q, want %q", n, got, w)
		}
	}
}

func TestDocsDrawnTables(t *testing.T) {
	cell := func(pr, text string) string {
		return `<w:tc><w:tcPr>` + pr + `</w:tcPr><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:tc>`
	}
	table := func(pr, grid string, rows ...string) string {
		return `<w:tbl><w:tblPr>` + pr + `</w:tblPr><w:tblGrid>` + grid + `</w:tblGrid><w:tr>` + strings.Join(rows, "</w:tr><w:tr>") + `</w:tr></w:tbl>`
	}
	grid := strings.Repeat(`<w:gridCol w:w="1500"/>`, 3)
	styles := `<w:style w:type="table" w:styleId="G"><w:name w:val="Grid"/><w:pPr><w:spacing w:after="40"/></w:pPr><w:tblPr><w:tblBorders><w:top w:val="single" w:sz="8" w:color="FF0000"/><w:insideH w:val="dashed" w:sz="4"/></w:tblBorders></w:tblPr>
<w:tblStylePr w:type="firstRow"><w:rPr><w:b/><w:color w:val="FFFFFF"/></w:rPr><w:tcPr><w:shd w:val="clear" w:fill="4472C4"/></w:tcPr></w:tblStylePr>
<w:tblStylePr w:type="band1Horz"><w:tcPr><w:shd w:val="clear" w:fill="EEEEEE"/></w:tcPr></w:tblStylePr></w:style>`
	page := drawnDocx(t, docxOf(
		table(`<w:tblStyle w:val="G"/><w:tblLook w:val="0420"/>`, grid,
			cell(`<w:gridSpan w:val="2"/>`, "wide")+cell(``, "head"),
			cell(`<w:vMerge w:val="restart"/><w:vAlign w:val="center"/>`, "tall")+cell(``, "b1")+cell(``, "c1"),
			cell(`<w:vMerge/>`, "")+cell(``, "b2")+cell(`<w:shd w:val="clear" w:fill="000000"/>`, "night"),
			cell(``, "end")+`<w:tc><w:p/>`+table(``, `<w:gridCol w:w="700"/>`, cell(``, "inner"))+`<w:p><w:r><w:t>below it</w:t></w:r></w:p></w:tc>`+cell(`<w:tcBorders><w:left w:val="double" w:sz="4" w:color="00FF00"/></w:tcBorders>`, "edge"))+
			`<w:p/>`+table(``, ``, cell(``, "no grid")+cell(``, "at all"))+
			`<w:p/>`+table(`<w:tblW w:w="2500" w:type="pct"/>`, `<w:gridCol w:w="100"/><w:gridCol w:w="100"/>`, cell(`<w:tcW w:w="1250" w:type="pct"/>`, "a quarter")+cell(`<w:tcW w:w="75%" w:type="pct"/>`, "the rest")),
		[2]string{"styles", styles}))
	mustContain(t, "merged cells", page, `<td colspan="2" class=`, `<td rowspan="2" class=`, `<col style="width:33.3%">`, `width:min(300px,max(100%,156px))`,
		`{width:50%}`, `<colgroup><col style="width:25%"><col style="width:75%"></colgroup>`) // (the cells' widths, where the grid is a stub)
	if got := drawnText(t, page); got != "wide\nhead\ntall\nb1\nc1\nb2\nnight\nend\ninner\nbelow it\nedge\nno grid\nat all\na quarter\nthe rest" {
		t.Fatalf("the cells:\n%s", got)
	}
	wantDrawnLook(t, page, "wide", 0, "font-weight:700", "color:#FFFFFF", "margin:0px 0 2.7px") // (the paragraph, by the table's style)
	wantDrawnLook(t, page, "wide", 1, "background:#4472C4", "border-top:1.3px solid #FF0000", "border-bottom:1px dashed")
	wantDrawnLook(t, page, "b1", 1, "background:#EEEEEE")
	wantDrawnLook(t, page, "b2", 1, "!background")
	wantDrawnLook(t, page, "tall", 1, "vertical-align:middle")
	wantDrawnLook(t, page, "night", 0, "color:#fff")
	wantDrawnLook(t, page, "edge", 1, "border-inline-start:3px double #00FF00", "background:#EEEEEE")
}

func drawnNoise(t testing.TB, w, h int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	x := uint32(1)
	for i := range m.Pix {
		x = x*1664525 + 1013904223
		m.Pix[i] = uint8(x >> 24)
	}
	for i := 3; i < len(m.Pix); i += 4 {
		m.Pix[i] = 255
	}
	m.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func wdPicXML(id string, w, h int, more string) string {
	return fmt.Sprintf(`<w:r><w:drawing><wp:inline><wp:extent cx="%d" cy="%d"/><wp:docPr id="1" name="n" descr="what &quot;it&quot; is"/><a:graphic><a:graphicData><pic:pic><pic:blipFill><a:blip %s/>%s</pic:blipFill></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`, w*9525, h*9525, id, more)
}

func TestDocsDrawnPictures(t *testing.T) {
	big := drawnNoise(t, 1500, 900)
	rels := drawnRel("rId5", "image", "media/big.png") + drawnRel("rId6", "image", "media/x.emf") + drawnRelOut("rId7", "image", "https://tracker.example/p.png") + drawnRel("rId8", "image", "../../../etc/passwd")
	page := drawnDocx(t, docxOf(`<w:p>`+wdPicXML(`r:embed="rId5"`, 300, 180, "")+wdPicXML(`r:embed="rId5"`, 100, 100, `<a:srcRect l="25000" r="25000" b="50000"/>`)+
		wdPicXML(`r:embed="rId6"`, 200, 60, "")+wdPicXML(`r:link="rId7"`, 200, 60, "")+wdPicXML(`r:embed="rId8"`, 200, 60, "")+wdPicXML(`r:embed="gone"`, 200, 60, "")+`</w:p>`,
		[2]string{"rels", rels}, [2]string{"media/big.png", string(big)}, [2]string{"media/x.emf", "\x01\x00\x00\x00"}))
	uris := regexp.MustCompile(`src="data:image/(\w+);base64,([^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(uris) != 2 || len(page) > len(big)/2 || strings.Contains(page, "tracker") {
		t.Fatalf("%d pictures in %d bytes, from one of %d", len(uris), len(page), len(big))
	}
	b, _ := base64.StdEncoding.DecodeString(uris[0][2])
	if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width != 512 {
		t.Fatalf("the copy for a place of 300: %+v %v", c, err)
	}
	mustContain(t, "the page", page, `alt="what &#34;it&#34; is"`, "width:300px;aspect-ratio:300/180", "left:-50.00%;top:-0.00%;width:200.00%;height:200.00%")
	if n := strings.Count(page, `<span class="no `); n != 4 {
		t.Fatalf("%d plates for the four that can't be shown", n)
	}

	// all of them together have their room, and what comes after it is left out
	noisy := string(drawnNoise(t, 1000, 700))
	parts, body, rels := [][2]string{}, "<w:p>", ""
	for i := range 40 {
		body += wdPicXML(fmt.Sprintf(`r:embed="p%d"`, i), 640, 440, "")
		rels += drawnRel(fmt.Sprintf("p%d", i), "image", fmt.Sprintf("media/%d.png", i))
		parts = append(parts, [2]string{fmt.Sprintf("media/%d.png", i), noisy})
	}
	page = drawnDocx(t, docxOf(body+"</w:p>", append(parts, [2]string{"rels", rels})...))
	if n, left := strings.Count(page, `<img `), strings.Count(page, `<span class="no `); n < 5 || left < 5 || n+left != 40 {
		t.Fatalf("%d pictures, %d left out", n, left)
	}
}

func TestDocsDrawnParts(t *testing.T) {
	sect := func(refs, more string) string {
		return `<w:sectPr>` + refs + `<w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720"/>` + more + `</w:sectPr>`
	}
	field := func(code, result string) string {
		return `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> ` + code + ` </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>` + result + `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	}
	hdr := `<w:hdr ` + wdNS + `><w:p><w:pPr><w:tabs><w:tab w:val="center" w:pos="4680"/><w:tab w:val="right" w:pos="9360"/></w:tabs></w:pPr>` + wdRunXML("", "Left") + `<w:r><w:tab/></w:r>` + wdRunXML("", "Middle") + `<w:r><w:tab/></w:r>` + wdRunXML("", "Right") + `</w:p></w:hdr>`
	ftr := `<w:ftr ` + wdNS + `><w:p>` + wdRunXML("", "Page ") + field("PAGE", wdRunXML("", "3")) + `</w:p></w:ftr>`
	notes := `<w:footnote w:type="separator" w:id="-1"><w:p/></w:footnote><w:footnote w:id="4"><w:p><w:r><w:footnoteRef/></w:r>` + wdRunXML("", " the second") + `</w:p></w:footnote><w:footnote w:id="9"><w:p><w:r><w:footnoteRef/></w:r>` + wdRunXML("", " the first") + `</w:p></w:footnote><w:footnote w:id="10"><w:p>` + wdRunXML("", "never asked for") + `</w:p></w:footnote>`
	page := drawnDocx(t, docxOf(
		`<w:p><w:pPr><w:tabs><w:tab w:val="right" w:leader="dot" w:pos="9000"/></w:tabs></w:pPr>`+wdRunXML("", "A chapter")+`<w:r><w:tab/></w:r>`+field(`PAGEREF _Toc1 \h`, wdRunXML("", "12"))+`</w:p>`+
			`<w:p>`+wdRunXML("", "Noted")+`<w:r><w:footnoteReference w:id="9"/></w:r><w:r><w:footnoteReference w:id="4"/></w:r><w:hyperlink r:id="L1">`+wdRunXML("", "a link")+`</w:hyperlink><w:hyperlink r:id="L2">`+wdRunXML("", "a script")+`</w:hyperlink><w:hyperlink w:anchor="x">`+wdRunXML("", "inside")+`</w:hyperlink>`+field(`HYPERLINK "https://field.example/"`, wdRunXML("", "by a field"))+`</w:p>`+
			`<w:p>`+wdRunXML("", "kept ")+`<w:ins w:id="1">`+wdRunXML("", "added")+`</w:ins><w:del w:id="2"><w:r><w:delText>DELETED</w:delText></w:r></w:del><w:moveFrom w:id="3">`+wdRunXML("", "MOVED")+`</w:moveFrom></w:p>`+
			`<w:p><w:pPr><w:rPr><w:del w:id="5"/></w:rPr></w:pPr>`+wdRunXML("", "joined ")+`</w:p><w:p>`+wdRunXML("", "to this")+`</w:p>`+
			`<w:p><w:r><w:sym w:font="Wingdings" w:char="F0FE"/></w:r><w:r><w:sym w:font="Symbol" w:char="F061"/></w:r>`+wdRunXML(`<w:rFonts w:ascii="Wingdings"/>`, "\uF0FC")+`<w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wp:anchor behindDoc="0"><wp:positionH relativeFrom="column"><wp:posOffset>0</wp:posOffset></wp:positionH><wp:positionV relativeFrom="paragraph"><wp:posOffset>0</wp:posOffset></wp:positionV><wp:extent cx="1905000" cy="952500"/><wp:wrapSquare/><wp:docPr id="4" name="b"/><a:graphic><a:graphicData><wps:wsp><wps:spPr><a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="00FFFF"/></a:solidFill></wps:spPr><wps:txbx><w:txbxContent>`+wdParaXML("", "in a box")+`</w:txbxContent></wps:txbx><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic></wp:anchor></w:drawing></mc:Choice><mc:Fallback><w:pict><v:shape><v:textbox><w:txbxContent>`+wdParaXML("", "FALLBACK")+`</w:txbxContent></v:textbox></v:shape></w:pict></mc:Fallback></mc:AlternateContent></w:r></w:p>`+
			`<w:p>`+wdRunXML("", "before")+`<w:r><w:br w:type="page"/></w:r>`+wdRunXML("", "after a break")+`</w:p>`+
			wdParaXML(`<w:bidi/>`, "\u05E9\u05DC\u05D5\u05DD")+wdParaXML(sect(`<w:headerReference w:type="default" r:id="H"/><w:footerReference w:type="default" r:id="F"/>`, ""), "ends the section")+
			wdParaXML("", "in columns")+sect("", `<w:type w:val="continuous"/><w:cols w:num="2" w:space="400"/>`),
		[2]string{"rels", drawnRel("H", "header", "header1.xml") + drawnRel("F", "footer", "footer1.xml") + drawnRelOut("L1", "hyperlink", "https://example.com/?a=1&amp;b=%22") + drawnRelOut("L2", "hyperlink", "javascript:alert(1)")},
		[2]string{"header1.xml", hdr}, [2]string{"footer1.xml", ftr}, [2]string{"footnotes", notes}))
	want := "LeftMiddleRight\nA chapter12\nNoted12a linka scriptinsideby a field\nkept added\njoined to this\nin a box\n☑α✓\nbefore\nafter a break\nשלום\nends the section\nin columns\n1 the first\n2 the second\nPage 3"
	if got := drawnText(t, page); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	mustContain(t, "the page", page, `title="https://example.com/?a=1&amp;b=%22">a link`, `title="https://field.example/">by a field`, `border-bottom:1px dotted`, `dir="rtl"`, `column-count:2`, `background:#00FFFF`, "max-width:816px")
	if strings.Contains(page, "javascript") || strings.Contains(page, "_Toc1") || strings.Count(page, `<div class="page `) != 2 {
		t.Fatalf("%d sheets; or a script's address, a field's code", strings.Count(page, `<div class="page `))
	}
}

// A cover without a header, then a section with one for its first page and
// one for the others; and a section that says no more than that it goes on.
func TestDocsDrawnSections(t *testing.T) {
	hdr := func(s string) string { return `<w:hdr ` + wdNS + `>` + wdParaXML("", s) + `</w:hdr>` }
	ends := func(s, sect string) string { return wdParaXML(`<w:sectPr>`+sect+`</w:sectPr>`, s) }
	next := `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`
	page := drawnDocx(t, docxOf(
		ends("cover", `<w:pgSz w:w="9000" w:h="9000"/><w:pgMar w:left="600" w:right="600"/>`)+
			wdParaXML("", "one")+next+wdParaXML("", "two")+next+
			ends("three", `<w:headerReference w:type="first" r:id="A"/><w:headerReference w:type="default" r:id="B"/><w:footerReference w:type="default" r:id="C"/><w:titlePg/>`)+
			ends("goes on", `<w:type w:val="continuous"/>`)+wdParaXML("", "")+`<w:sectPr><w:pgSz w:w="15840" w:h="12240"/></w:sectPr>`,
		[2]string{"rels", drawnRel("A", "header", "h1.xml") + drawnRel("B", "header", "h2.xml") + drawnRel("C", "footer", "f.xml")},
		[2]string{"h1.xml", hdr("first header")}, [2]string{"h2.xml", hdr("header")}, [2]string{"f.xml", strings.ReplaceAll(hdr("footer"), "w:hdr", "w:ftr")}))
	if got := drawnText(t, page); got != "cover\nfirst header\none\nheader\ntwo\nthree\ngoes on\nfooter" {
		t.Fatalf("got:\n%s", got)
	}
	if n, narrow := strings.Count(page, `<div class="page `), strings.Count(page, ` h600">`); n != 5 || narrow != 4 {
		t.Fatalf("%d sheets, %d of the first's paper", n, narrow)
	}
	mustContain(t, "the papers", page, "{max-width:600px;", "{max-width:1056px;")
}

func TestDocsDrawnEquation(t *testing.T) {
	mr := func(s string) string { return `<m:r><m:t>` + s + `</m:t></m:r>` }
	page := drawnDocx(t, docxOf(`<w:p><m:oMathPara><m:oMath>`+mr("x=")+`<m:f><m:num>`+mr("a+12.5")+`</m:num><m:den>`+mr("b")+`</m:den></m:f><m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e><m:sSup><m:e>`+mr("c")+`</m:e><m:sup>`+mr("2")+`</m:sup></m:sSup></m:e></m:rad>`+
		`<m:nary><m:naryPr><m:chr m:val="∑"/></m:naryPr><m:sub>`+mr("i")+`</m:sub><m:sup>`+mr("n")+`</m:sup><m:e><m:d><m:e>`+mr("k&lt;0")+`</m:e></m:d></m:e></m:nary></m:oMath></m:oMathPara></w:p>`))
	mustContain(t, "MathML", page, `<math display="block">`, "<mfrac><mrow><mi>a</mi><mo>+</mo><mn>12.5</mn></mrow><mrow><mi>b</mi></mrow></mfrac>",
		"<msqrt><mrow><msup><mrow><mi>c</mi></mrow><mrow><mn>2</mn></mrow></msup></mrow></msqrt>", `<munderover><mo largeop="true">∑</mo><mrow><mi>i</mi></mrow><mrow><mi>n</mi></mrow></munderover>`, "<mo>&lt;</mo>")
}

func TestDocsDrawnShapes(t *testing.T) {
	shape := func(x, y int, form, fill, text string) string {
		s := fmt.Sprintf(`<wps:wsp><wps:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="100" cy="50"/></a:xfrm>%s%s</wps:spPr>`, x, y, form, fill)
		if text != "" {
			s += `<wps:txbx><w:txbxContent>` + wdParaXML("", text) + `</w:txbxContent></wps:txbx>`
		}
		return s + `<wps:bodyPr anchor="ctr"/></wps:wsp>`
	}
	pt := func(x, y int) string { return fmt.Sprintf(`<a:pt x="%d" y="%d"/>`, x, y) }
	theme := `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:themeElements><a:clrScheme name="x"><a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1><a:accent1><a:srgbClr val="4472C4"/></a:accent1></a:clrScheme></a:themeElements></a:theme>`
	group := `<wpg:wgp xmlns:wpg="http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"><wpg:grpSpPr><a:xfrm><a:chOff x="0" y="0"/><a:chExt cx="200" cy="100"/></a:xfrm></wpg:grpSpPr>` +
		shape(0, 0, `<a:prstGeom prst="ellipse"/>`, `<a:solidFill><a:schemeClr val="accent1"><a:alpha val="50000"/></a:schemeClr></a:solidFill>`, "round") +
		shape(100, 50, `<a:custGeom><a:pathLst><a:path w="100" h="50"><a:moveTo>`+pt(0, 0)+`</a:moveTo><a:lnTo>`+pt(100, 25)+`</a:lnTo><a:cubicBezTo>`+pt(1, 2)+pt(3, 4)+pt(50, 50)+`</a:cubicBezTo><a:arcTo wR="50" hR="25" stAng="0" swAng="21600000"/><a:close/></a:path></a:pathLst></a:custGeom>`, `<a:solidFill><a:srgbClr val="FF8800"/></a:solidFill>`, "") + `</wpg:wgp>`
	page := drawnDocx(t, docxOf(
		`<w:p><w:r><w:drawing><wp:inline><wp:extent cx="1905000" cy="952500"/><a:graphic><a:graphicData>`+group+`</a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`+
			`<w:p><w:r><w:pict><v:rect style="position:absolute;margin-left:300pt;margin-top:3pt;width:90pt;height:30pt" fillcolor="#fc0 [9]" strokeweight="2pt"><v:textbox><w:txbxContent>`+wdParaXML("", "older")+`</w:txbxContent></v:textbox><w10:wrap xmlns:w10="urn:schemas-microsoft-com:office:word" type="square"/></v:rect></w:pict></w:r>`+wdRunXML("", "beside it")+`</w:p>`+
			`<w:p><w:r><w:pict><v:shape style="position:absolute;width:400pt;height:200pt;rotation:315"><v:textpath string="DRAFT"/></v:shape></w:pict></w:r></w:p>`+
			`<w:sectPr><w:pgBorders w:offsetFrom="page"><w:top w:val="double" w:sz="12" w:space="24" w:color="7030A0"/></w:pgBorders></w:sectPr>`,
		[2]string{"rels", drawnRel("T", "theme", "theme/theme1.xml")}, [2]string{"theme/theme1.xml", theme}))
	mustContain(t, "the page", page, "left:0%;top:0%;width:50%;min-height:50%;background:#4472C47F;border-radius:50%", "left:50%;top:50%;width:50%;height:50%",
		`<path d="M0 0 L1000 500 C10 40 30 80 500 1000 A500 500 0 0 1 -500 1000 A500 500 0 0 1 500 1000 Z" fill="#FF8800"/>`,
		"float:right", "background:#FFCC00;border:2.7px solid #000000", "opacity:.5;transform:rotate(315deg)", "top:32px;border-top:6px double #7030A0")
	if got := drawnText(t, page); got != "round\nolder\nbeside it\nDRAFT" {
		t.Fatalf("the text:\n%s", got)
	}
	if way := wdWay(&wdNode{kids: []*wdNode{{name: "a:moveTo", kids: []*wdNode{{attrs: []wdAttr{{"x", "connsiteX0"}, {"y", "0"}}}}}}}, wdBox{w: 1, h: 1}); way != "" {
		t.Fatalf("a path by names: %q", way)
	}
}

// What a stranger writes into a document stays text, or is dropped.
func TestDocsDrawnHostile(t *testing.T) {
	bad := `&quot;&gt;&lt;/style&gt;&lt;script&gt;alert(1)&lt;/script&gt;&lt;img src=x onerror=alert(1)&gt;`
	css := `red;background:url(https://evil.example/x)}`
	page := drawnDocx(t, docxOf(
		`<w:p><w:pPr><w:pStyle w:val="`+bad+`"/><w:jc w:val="`+css+`"/><w:shd w:val="clear" w:fill="`+css+`"/><w:ind w:left="`+css+`"/><w:pBdr><w:top w:val="`+css+`" w:sz="1e309" w:color="`+css+`"/></w:pBdr></w:pPr>`+
			wdRunXML(`<w:rFonts w:ascii="`+bad+`"/><w:color w:val="`+css+`"/><w:sz w:val="NaN"/><w:highlight w:val="`+css+`"/><w:u w:val="`+css+`" w:color="`+css+`"/>`, bad)+
			`<w:hyperlink r:id="L">`+wdRunXML("", "link")+`</w:hyperlink><w:r><w:sym w:font="`+bad+`" w:char="F0B7"/><w:sym w:font="x" w:char="-1"/></w:r>`+
			`<w:r><w:pict><v:shape style="width:100pt;height:50pt;background:url(x)" fillcolor="`+css+`" strokecolor="`+css+`"><v:textbox inset="`+css+`"><w:txbxContent>`+wdParaXML("", "boxed")+`</w:txbxContent></v:textbox></v:shape></w:pict></w:r></w:p>`,
		[2]string{"rels", drawnRelOut("L", "hyperlink", "https://example.com/"+bad)}, [2]string{"styles", `<w:style w:type="paragraph" w:styleId="` + bad + `"><w:name w:val="` + bad + `"/></w:style>`}))
	if strings.Contains(page, "<script") || strings.Contains(page, "evil") || strings.Contains(page, "<img") {
		t.Fatalf("it got through:\n%s", page)
	}
	mustContain(t, "as text", drawnText(t, page), `"></style><script>alert(1)</script><img src=x onerror=alert(1)>link`, "boxed")
}

func TestDocsDrawnLimits(t *testing.T) {
	ctx := context.Background()
	line := wdParaXML("", strings.Repeat("many words ", 20))
	page := drawnDocx(t, docxOf(strings.Repeat(line, 40_000)))
	mustContain(t, "a very long one", page, "The rest of this document isn&#39;t shown: it is too large.")
	if len(page) < drawnMaxHTML || len(page) > drawnMaxHTML+128<<10 {
		t.Fatalf("%d bytes", len(page))
	}
	page = drawnDocx(t, docxOf(wdParaXML("", strings.Repeat("&lt;", 6<<20)))) // one paragraph alone, five times its size once escaped
	if len(page) < drawnMaxHTML || len(page) > drawnMaxHTML+128<<10 {
		t.Fatalf("%d bytes", len(page))
	}
	row := `<w:tr>` + strings.Repeat(`<w:tc><w:p><w:r><w:t>x</w:t></w:r></w:p></w:tc>`, 20) + `</w:tr>`
	mustContain(t, "a table larger than is held", drawnDocx(t, docxOf(`<w:tbl>`+strings.Repeat(row, 6000)+`</w:tbl>`+wdParaXML("", "after it"))), "isn&#39;t shown: it is too large")

	// a table in a table in a table…, further than anybody's
	deep := strings.Repeat(`<w:tbl><w:tr><w:tc>`, 100) + `<w:p/>` + strings.Repeat(`</w:tc></w:tr></w:tbl>`, 100)
	mustContain(t, "nested too deep", drawnDocx(t, docxOf(wdParaXML("", "first")+deep+wdParaXML("", "after"))), ">first</p>", "isn&#39;t shown: it is too large")
	mustContain(t, "cut off", drawnDocx(t, bytes.Replace(docxStored(wdParaXML("", "here")+"<w:p>"), []byte("</w:body></w:document>"), []byte("<w:p w:x=<<<<<<<<<<<<<"), 1)), ">here</p>", "the file is damaged")

	// an element with more to say of itself than anybody has: some of it is heard
	flood := `<w:p><w:pPr><w:ind` + strings.Repeat(` w:firstLine="1440"`, 300_000) + `/></w:pPr>` + wdRunXML("", "here") + `</w:p>`
	began := time.Now()
	wantDrawnLook(t, drawnDocx(t, docxOf(flood)), "here", 0, "text-indent:min(96px,")
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("%v for one paragraph", took)
	}

	// a bomb: a part that inflates past its limit is not read to its end
	bomb := docxOf(strings.Repeat(" ", docMaxPart+1))
	if len(bomb) > 1<<20 {
		t.Fatalf("a bomb of %d bytes", len(bomb))
	}
	if _, err := drawDocx(ctx, bomb, "b"); err != errDocTooBig {
		t.Fatalf("the bomb: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := drawDocx(gone, docxOf(line), "g"); err == nil {
		t.Fatal("drawn for nobody")
	}
	if got := drawnText(t, drawnDocx(t, docxOf(""))); got != "" {
		t.Fatalf("an empty one says %q", got)
	}
}

// docxStored is docxOf without compression or sums, for a test to damage.
func docxStored(body string) []byte {
	return zipStored([2]string{"word/document.xml", `<w:document ` + wdNS + `><w:body>` + body + `</w:body></w:document>`})
}

func zipStored(parts ...[2]string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, p := range parts {
		w, err := zw.CreateRaw(&zip.FileHeader{Name: p[0], Method: zip.Store, CompressedSize64: uint64(len(p[1])), UncompressedSize64: uint64(len(p[1]))})
		if err != nil {
			panic(err)
		}
		_, _ = w.Write([]byte(p[1]))
	}
	zw.Close()
	return b.Bytes()
}
