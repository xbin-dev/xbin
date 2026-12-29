package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// What decks of other programs, and files made to break the drawing, have
// in them that the decks of docs_pptx_view_test.go don't.

func pvOneSlide(t testing.TB, shapes string, rels [][3]string, more ...[2]string) string {
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", shapes)}, rels, more...))
	_, page, _ = strings.Cut(page, "<section")
	return page
}

func pvLacks(t testing.TB, what, page string, not ...string) {
	t.Helper()
	for _, n := range not {
		if strings.Contains(page, n) {
			t.Errorf("%s has %q in it:\n%.3000s", what, n, page)
		}
	}
}

// A SmartArt's drawing that holds the same SmartArt again: drawn without
// end, it took the whole program down (a stack overflow can't be recovered
// from).
func TestDocsPptxDrawnArtInItself(t *testing.T) {
	art := pvFrame("diagram", `<dgm:relIds xmlns:dgm="d" r:dm="rId3"/>`)
	drawing := `<dsp:drawing xmlns:dsp="d" ` + pvNS + `><dsp:spTree>` + art + pvShape("rect", pvAt(0, 0, 99, 99), "", "once") + `</dsp:spTree></dsp:drawing>`
	rels := func(data, draw string) string {
		return pvRels([3]string{"rId3", "diagramData", data}, [3]string{"rId5", "diagramDrawing", draw})
	}
	page := pvOneSlide(t, art, [][3]string{{"rId3", "diagramData", "../diagrams/data1.xml"}, {"rId5", "diagramDrawing", "../diagrams/drawing1.xml"}},
		[2]string{"ppt/diagrams/data1.xml", `<dgm:dataModel xmlns:dgm="d"><dgm:extLst><a:ext xmlns:a="a"><dsp:dataModelExt xmlns:dsp="s" relId="rId5"/></a:ext></dgm:extLst></dgm:dataModel>`},
		[2]string{"ppt/diagrams/drawing1.xml", drawing}, [2]string{"ppt/diagrams/_rels/drawing1.xml.rels", rels("data1.xml", "drawing1.xml")})
	mustContain(t, "art in itself", page, `<div class="g x">SmartArt</div>`)
	if n := strings.Count(page, "once"); n != 1 {
		t.Fatalf("drawn %d times", n)
	}
}

// A browser lays out every place of a table, also those a cell says it
// covers: twenty kilobytes of file made one crash.
func TestDocsPptxDrawnTableGrid(t *testing.T) {
	table := func(cols, rows int, span string) string {
		return pvFrame("table", `<a:tbl><a:tblGrid>`+strings.Repeat(`<a:gridCol w="9"/>`, cols)+`</a:tblGrid>`+strings.Repeat(`<a:tr h="9"><a:tc`+span+`/></a:tr>`, rows)+`</a:tbl>`)
	}
	page := pvOneSlide(t, table(3, 2, ` gridSpan="1000" rowSpan="5000"`), nil)
	mustContain(t, "cells wider than their table", page, `colspan="3" rowspan="2"`)
	page = pvOneSlide(t, table(1000, 20_000, ` gridSpan="1000"`), nil)
	if n := strings.Count(page, "<tr"); n*1000 > pvMaxGrid || !strings.Contains(page, "The rest is not shown") {
		t.Fatalf("a table of 1000 columns has %d rows", n)
	}
	wide := strings.Replace(table(1, 1, ""), "<a:tc/>", strings.Repeat("<a:tc/>", 20_000), 1)
	page = pvOneSlide(t, strings.Replace(wide, "</a:tbl>", strings.Repeat(`<a:tr h="9"><a:tc/></a:tr>`, 20_000)+"</a:tbl>", 1), nil)
	if n := strings.Count(page, "<tr"); n*20_000 > pvMaxGrid+20_000 {
		t.Fatalf("a table whose first row has 20000 cells has %d rows", n)
	}
}

// Attributes take more memory than elements do; half a megabyte of file made
// 700 MB of them.
func TestDocsPptxDrawnManyAttributes(t *testing.T) {
	el := "<a" + strings.Repeat(` a=""`, pvMaxAttrs) + "/>"
	budget := pvMaxNodes
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := pvParse(context.Background(), []byte("<x>"+strings.Repeat(el, 90_000)+"</x>"), &budget); err != errDocTooBig {
		t.Fatalf("nearly six million attributes: %v", err)
	}
	if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 300<<20 {
		t.Fatalf("they took %d MB until then", (after.TotalAlloc-before.TotalAlloc)>>20)
	}
	budget = pvMaxNodes
	if _, err := pvParse(context.Background(), []byte("<x>"+strings.Repeat(`<pt x="1" y="2"/>`, pvMaxNodes-2)+"</x>"), &budget); err != nil {
		t.Fatalf("a drawing of points: %v", err)
	}
	var rels strings.Builder
	for i := range docMaxRels + 10 {
		fmt.Fprintf(&rels, `<Relationship Id="r%d" Target="t"/>`, i)
	}
	pkg, err := openOOX(context.Background(), zipOf(t, [2]string{"_rels/a.xml.rels", "<Relationships>" + rels.String() + "</Relationships>"}))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(pkg.rels("a.xml")); n != docMaxRels {
		t.Fatalf("%d relationships of one part", n)
	}
}

func TestDocsPptxDrawnTurnedCells(t *testing.T) {
	cell := func(pr, text string) string {
		return `<a:tc><a:txBody><a:bodyPr/><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></a:txBody><a:tcPr` + pr + `/></a:tc>`
	}
	page := pvOneSlide(t, pvFrame("table", `<a:tbl><a:tblPr rtl="1"/><a:tblGrid><a:gridCol w="1219200"/><a:gridCol w="1219200"/></a:tblGrid><a:tr h="1310640">`+
		cell(` vert="vert270" anchor="ctr"`, "January")+cell(` vert="vert"`, "Down")+`</a:tr></a:tbl>`), nil)
	mustContain(t, "headings on their side", page,
		`<div style="writing-mode:vertical-rl;height:10cqw;margin:0 auto;transform:rotate(180deg)"><p`, // 1310640 less the margins above and below
		`<div style="writing-mode:vertical-rl;height:10cqw;margin:0 0 0 auto"><p`,
		`<table style="width:20cqw;direction:rtl">`, ";direction:ltr") // its first column at the right, the text in it as it says itself
}

func TestDocsPptxDrawnLineEnds(t *testing.T) {
	line := func(attrs, more string) string {
		return `<p:cxnSp><p:spPr>` + pvAt(0, 0, 2540000, 0) + `<a:prstGeom prst="line"/><a:ln w="25400"` + attrs + `><a:solidFill><a:srgbClr val="112233"/></a:solidFill>` + more + `</a:ln></p:spPr></p:cxnSp>`
	}
	mustContain(t, "round dots", pvOneSlide(t, line(` cap="rnd"`, `<a:prstDash val="sysDot"/><a:round/>`), nil),
		`stroke-dasharray="0 4" stroke-linecap="round" stroke-linejoin="round"`) // (dots as wide as the line: 0 long, with their round ends)
	mustContain(t, "square ends", pvOneSlide(t, line(` cap="sq"`, `<a:bevel/>`), nil), `stroke-linecap="square" stroke-linejoin="bevel"`)
	pvLacks(t, "a plain line", pvOneSlide(t, line(` cap="flat"`, `<a:miter lim="800000"/>`), nil), "stroke-line")
}

func TestDocsPptxDrawnTabStops(t *testing.T) {
	run := func(s string) string { return `<a:r><a:t>` + s + `</a:t></a:r>` }
	stops := `<a:tabLst><a:tab pos="7315200" algn="r"/><a:tab pos="2438400" algn="l"/></a:tabLst>`
	page := pvOneSlide(t, pvPh(`type="title"`, `<a:p><a:pPr marL="0" indent="0">`+stops+`</a:pPr>`+run("Plan\tby Ann\t1")+run("2")+`</a:p>`), nil)
	mustContain(t, "columns by tabs", page, `<span class="j" style="min-width:20cqw">Plan</span><span class="j w" style="min-width:40cqw"><span>by Ann</span><span>12</span></span></p>`)
	page = pvOneSlide(t, pvPh(`type="title"`, `<a:p><a:pPr marL="0" indent="0">`+stops+`</a:pPr>`+run("Longer than it\tx")+`<a:br/>`+run("b\tc")+`</a:p>`), nil)
	mustContain(t, "a text beyond the first stop goes to the next", page, `<span class="j w" style="min-width:60cqw">`, `</span></span><br><span class="j" style="min-width:20cqw">b</span>c`)
	mustContain(t, "tabs without stops", pvOneSlide(t, pvPh(`type="title"`, `<a:p>`+run("a\tb")+`</a:p>`), nil), ">a\tb</p>")
	// many pieces of one line: in time, and no longer than a page may be
	long := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", pvPh(`type="title"`, `<a:p><a:pPr>`+stops+`</a:pPr>`+strings.Repeat(run("\t"+strings.Repeat("x", 300)), 60_000)+`</a:p>`))}, nil))
	if len(long) > pvMaxHTML+pvSlack+1<<20 || !strings.Contains(long, "The rest is not shown") || strings.Count(long, "xxx") < 1000 {
		t.Fatalf("a page of %d bytes", len(long))
	}
}

func TestDocsPptxDrawnFormulas(t *testing.T) {
	r := func(s string) string { return `<m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>` + s + `</m:t></m:r>` }
	for want, in := range map[string]string{
		"E=mc²":            r("E=m") + `<m:sSup><m:e>` + r("c") + `</m:e><m:sup>` + r("2") + `</m:sup></m:sSup>`,
		"(a+b)/2":          `<m:f><m:num>` + r("a+b") + `</m:num><m:den>` + r("2") + `</m:den></m:f>`,
		"√(x+1)":           `<m:rad><m:deg/><m:e>` + r("x+1") + `</m:e></m:rad>`,
		"∑_(i=1)ⁿ xᵢ":      `<m:nary><m:naryPr><m:chr m:val="∑"/></m:naryPr><m:sub>` + r("i=1") + `</m:sub><m:sup>` + r("n") + `</m:sup><m:e><m:sSub><m:e>` + r("x") + `</m:e><m:sub>` + r("i") + `</m:sub></m:sSub></m:e></m:nary>`,
		"∫₀^T f(t)":        `<m:nary><m:sub>` + r("0") + `</m:sub><m:sup>` + r("T") + `</m:sup><m:e>` + r("f") + `<m:d><m:e>` + r("t") + `</m:e></m:d></m:e></m:nary>`,
		"[1 0; 0 1]":       `<m:d><m:dPr><m:begChr m:val="["/><m:endChr m:val="]"/></m:dPr><m:e><m:m><m:mr><m:e>` + r("1") + `</m:e><m:e>` + r("0") + `</m:e></m:mr><m:mr><m:e>` + r("0") + `</m:e><m:e>` + r("1") + `</m:e></m:mr></m:m></m:e></m:d>`,
		"&lt;b&gt; sin 2x": r("&lt;b&gt; ") + `<m:func><m:fName>` + r("sin") + `</m:fName><m:e>` + r("2x") + `</m:e></m:func>`,
	} {
		page := pvOneSlide(t, pvPh(`type="title"`, `<a:p><a:r><a:t>so </a:t></a:r><a14:m><m:oMathPara><m:oMath>`+in+`</m:oMath></m:oMathPara></a14:m><a:r><a:t>, then</a:t></a:r></a:p>`), nil)
		mustContain(t, "a formula", page, ">so <span", ">"+want+"</span>, then</p>")
	}
	deep := strings.Repeat(`<m:e>`, 230) + r("x") + strings.Repeat(`</m:e>`, 230)
	pvOneSlide(t, pvPh(`type="title"`, `<a:p><m:oMath>`+deep+`</m:oMath></a:p>`), nil)
}

func TestDocsPptxDrawnListsAndLines(t *testing.T) {
	for in, want := range map[string]string{"circleNumDbPlain 1": "①", "circleNumWdWhitePlain 20": "⑳", "circleNumDbPlain 21": "21", "ea1ChsPeriod 3": "三.", "ea1JpnKorPlain 10": "十", "ea1ChtPlain 12": "十二", "ea1ChsPlain 45": "四十五", "ea1ChsPlain 100": "100"} {
		style, at, _ := strings.Cut(in, " ")
		var n int
		fmt.Sscan(at, &n)
		if got := pvNumber(style, n); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", pvPh(`type="title"`, `<a:p><a:r><a:t>one line</a:t></a:r><a:br/></a:p>`))}, nil))
	mustContain(t, "a break at the end is a line more", page, "one line<br>&#8203;</p>")
	mustContain(t, "a bullet's gap is on the side of its text", page, "padding-inline-end:.2em")
}

func TestDocsPptxDrawnChartLabels(t *testing.T) {
	pt := func(i int, v string) string { return fmt.Sprintf(`<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, i, v) }
	title := func(s string) string {
		return `<c:title><c:tx><c:rich><a:p><a:pPr><a:defRPr b="0"/></a:pPr><a:r><a:t>` + s + `</a:t></a:r></a:p></c:rich></c:tx></c:title>`
	}
	draw := func(kind, ser, axes string) string {
		return pvOneSlide(t, pvFrame("chart", `<c:chart xmlns:c="c" r:id="rId2"/>`), [][3]string{{"rId2", "chart", "../charts/chart1.xml"}},
			[2]string{"ppt/charts/chart1.xml", `<c:chartSpace xmlns:c="c" ` + pvNS + `><c:chart><c:plotArea><c:` + kind + `><c:ser><c:tx><c:v>Visits</c:v></c:tx>` + ser + `<c:cat><c:strRef><c:strCache>` + pt(0, "Mon") + pt(1, "Tue") + pt(2, "Wed") +
				`</c:strCache></c:strRef></c:cat><c:val><c:numRef><c:numCache>` + pt(0, "51") + pt(1, "73") + pt(2, "41") + `</c:numCache></c:numRef></c:val></c:ser><c:axId val="1"/><c:axId val="2"/></c:` + kind + `>` + axes + `</c:plotArea></c:chart></c:chartSpace>`})
	}
	own := func(i int, more string) string { return fmt.Sprintf(`<c:dLbl><c:idx val="%d"/>%s</c:dLbl>`, i, more) }
	axes := `<c:catAx><c:axId val="1"/>` + title("Day of the week") + `</c:catAx><c:valAx><c:axId val="2"/>` + title("Visits, thousands") + `</c:valAx>`
	line := draw("lineChart", `<c:spPr><a:ln w="25400"><a:solidFill><a:srgbClr val="C00000"/></a:solidFill><a:prstDash val="dash"/></a:ln></c:spPr><c:smooth val="0"/><c:dLbls>`+
		own(1, `<c:tx><c:rich><a:p><a:r><a:t>best &amp; last</a:t></a:r></a:p></c:rich></c:tx><c:showVal val="1"/>`)+own(2, `<c:showVal val="1"/><c:showSerName val="1"/>`)+`<c:showVal val="0"/></c:dLbls>`, axes)
	mustContain(t, "labels of single points, dashes, the axes' titles", line, ">best &amp; last</text>", ">Visits, 41</text>", `stroke="#c00000" stroke-width="2" stroke-dasharray="8 6"`,
		">Day of the week</text>", `transform="rotate(-90 `, ">Visits, thousands</text>")
	pvLacks(t, "a chart without other labels", line, ">Visits, 51<", ">73</text>", "font-weight", `d="M0 0C`)
	if curve := draw("lineChart", "", axes); !strings.Contains(curve, "C") || !strings.Contains(curve, `fill="none" stroke="#4472c4"`) {
		t.Errorf("a line that says nothing of being smooth isn't a curve:\n%s", curve)
	}
	pie := draw("pieChart", `<c:dLbls>`+own(2, `<c:delete val="1"/>`)+`<c:dLblPos val="outEnd"/><c:showCatName val="1"/><c:showPercent val="1"/></c:dLbls>`, "")
	mustContain(t, "labels around a pie", pie, `text-anchor="start">Mon</text>`, ">31%</text>", ">Tue</text>")
	pvLacks(t, "a label that was deleted", pie, ">Wed</text>")
	// few values far apart are a box, not a drawing of all the places between them
	far := strings.Repeat(`<c:ser><c:val><c:numRef><c:numCache>`+pt(0, "1")+`</c:numCache></c:numRef></c:val></c:ser>`, 90) + `<c:ser><c:val><c:numRef><c:numCache>` + pt(3000, "1") + `</c:numCache></c:numRef></c:val></c:ser>`
	page := pvOneSlide(t, pvFrame("chart", `<c:chart xmlns:c="c" r:id="rId2"/>`)+pvShape("rect", pvAt(0, 0, 99, 99), "", "after"), [][3]string{{"rId2", "chart", "../charts/chart1.xml"}},
		[2]string{"ppt/charts/chart1.xml", `<c:chartSpace xmlns:c="c"><c:chart><c:plotArea><c:areaChart><c:grouping val="stacked"/>` + far + `</c:areaChart></c:plotArea></c:chart></c:chartSpace>`})
	mustContain(t, "a chart of gaps", page, `<div class="g x">Chart</div>`, "after")
}

// A picture's own words may be anything: they are only read out.
func TestDocsPptxDrawnPictureWords(t *testing.T) {
	pic := `<p:pic><p:nvPicPr><p:cNvPr id="4" name="p" descr="url(//evil.example/x) &lt;b&gt;"/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rId2"/></p:blipFill><p:spPr>` + pvAt(0, 0, 999999, 999999) + `</p:spPr></p:pic>`
	page := pvOneSlide(t, pic, [][3]string{{"rId2", "image", "../media/image1.png"}}, [2]string{"ppt/media/image1.png", string(tinyPNG(t, 4, 4))})
	mustContain(t, "a picture", page, `aria-label="url(//evil.example/x) &lt;b&gt;"`)
}

// A blurred shadow costs a browser what many shapes do: a slide of 12000
// (forty kilobytes of file) froze the page for over a minute.
func TestDocsPptxDrawnShadows(t *testing.T) {
	shadow := `<a:effectLst><a:outerShdw blurRad="99999999" dist="1270000" dir="5400000"><a:srgbClr val="000000"><a:alpha val="40000"/></a:srgbClr></a:outerShdw></a:effectLst>`
	fill := `<a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill>`
	many := strings.Repeat(pvShape("rect", pvAt(0, 0, 999999, 999999), fill+shadow, ""), pvMaxShadows+50)
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", many), pvSlideXML("", pvShape("rect", pvAt(0, 0, 999999, 999999), fill+shadow, ""))}, nil))
	first, second, _ := strings.Cut(page, `aria-label="Slide 2"`)
	if n, all := strings.Count(first, "drop-shadow"), strings.Count(first, "background:#ffffff"); n != pvMaxShadows || all != pvMaxShadows+50 {
		t.Fatalf("%d shadows of %d shapes", n, all)
	}
	mustContain(t, "a shadow on the next slide, no more blurred than one can be", second, "filter:drop-shadow(0 10.417cqw 5.208cqw #00000066)")
	pic := `<p:pic><p:blipFill><a:blip r:embed="rId2"/></p:blipFill><p:spPr>` + pvAt(0, 0, 999999, 999999) + shadow + `</p:spPr></p:pic>`
	mustContain(t, "a picture's shadow", pvOneSlide(t, pic, [][3]string{{"rId2", "image", "../media/image1.png"}}, [2]string{"ppt/media/image1.png", string(tinyPNG(t, 4, 4))}), "filter:drop-shadow(")
}
