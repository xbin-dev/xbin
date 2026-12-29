package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"testing"
	"time"
)

// The document readers take a stranger's bytes: none may panic, hang or
// grow without bound on any input (D201). Seeds are our own writers' output
// and a few broken shapes; `go test -fuzz FuzzDocx -fuzztime 30s` digs.

func fuzzCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func docxSeed(tb testing.TB) []byte {
	d, _, err := writeDocx(parseMarkdown("# T\n\n- a\n  - b\n\n| x | y |\n|---|---|\n| 1 | 2 |\n\n**b** [l](https://e.x)"), "T", nil, docEpoch)
	if err != nil {
		tb.Fatal(err)
	}
	return d
}

func FuzzDocxRead(f *testing.F) {
	f.Add(docxSeed(f))
	f.Add([]byte("PK\x03\x04"))
	f.Add(zipOf(f, [2]string{"word/document.xml", "<w:document><w:body><w:p><w:r><w:t>x"}))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = readDocx(fuzzCtx(t), data)
	})
}

func FuzzPptxRead(f *testing.F) {
	deck, _, err := writePptx(deckSpec{Slides: []slideSpec{{Title: "a", Bullets: []any{"b", []any{"c"}}, Notes: "n"},
		{Title: "t", Table: &slideTbl{Header: []string{"h"}, Rows: [][]string{{"r"}}}}}}, nil, docEpoch)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(deck)
	f.Add(zipOf(f, [2]string{"ppt/presentation.xml", `<p:presentation xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst><p:sldId r:id="rId1"/></p:sldIdLst></p:presentation>`},
		[2]string{"ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="rId1" Target="../../../../etc/passwd"/></Relationships>`}))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = readPptx(fuzzCtx(t), data, nil)
	})
}

// The page a deck is drawn as: whatever its parts say, nothing in it but what
// the drawing writes, and no more than it may be. The parts are fuzzed, not
// the package around them. (The seeds are long, and making one that finds
// something shorter takes a minute by itself: -fuzzminimizetime 20x.)
func FuzzPptxDrawn(f *testing.F) {
	table := pvFrame("table", `<a:tbl><a:tblPr firstRow="1"><a:tableStyleId>{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}</a:tableStyleId></a:tblPr><a:tblGrid><a:gridCol w="99"/></a:tblGrid><a:tr h="9"><a:tc gridSpan="2"><a:txBody><a:p/></a:txBody></a:tc></a:tr></a:tbl>`)
	chart := pvFrame("chart", `<c:chart xmlns:c="c" r:id="rId2"/>`)
	group := `<p:grpSp><p:grpSpPr><a:xfrm rot="60000" flipH="1"><a:off x="1" y="1"/><a:ext cx="9" cy="9"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="3"/></a:xfrm></p:grpSpPr>` + pvShape("cube", pvAt(1, 1, 9, 9), `<a:ln w="9"><a:solidFill><a:srgbClr val="112233"/></a:solidFill><a:custDash><a:ds d="1" sp="1"/></a:custDash></a:ln>`, "x") + `</p:grpSp>`
	free := `<p:sp><p:spPr>` + pvAt(0, 0, 99, 99) + `<a:custGeom><a:gdLst><a:gd name="g" fmla="at2 w h"/></a:gdLst><a:pathLst><a:path w="0" h="9"><a:arcTo wR="g" hR="9" stAng="5" swAng="-99999999"/><a:close/></a:path></a:pathLst></a:custGeom><a:gradFill><a:gsLst><a:gs pos="0"><a:srgbClr val="112233"/></a:gs><a:gs pos="9"><a:hslClr hue="9" sat="9" lum="9"/></a:gs></a:gsLst><a:path path="circle"/></a:gradFill></p:spPr></p:sp>`
	f.Add(pvSlideXML("", pvPh(`idx="7"`, `<a:p><a:pPr lvl="8"><a:buAutoNum type="romanLcPeriod" startAt="9"/></a:pPr><a:r><a:rPr sz="1" baseline="9"/><a:t>x</a:t></a:r></a:p>`)+table), pvLayout, pvChartXML("barChart", ""))
	f.Add(pvSlideXML("", chart), pvLayout, pvChartXML("pieChart", ""))
	f.Add(pvSlideXML("", chart+group), pvMaster, pvChartXML("areaChart", `<c:grouping val="percentStacked"/>`))
	f.Add(pvSlideXML("", free), pvTheme, pvChartXML("lineChart", ""))
	was := pvBroke
	pvBroke = func(why any) { panic(why) } // (it would only be a slide that can't be read)
	f.Cleanup(func() { pvBroke = was })
	f.Fuzz(func(t *testing.T, slide, layout, chart string) {
		data := pvDeckOf(t, []string{slide}, [][3]string{{"rId2", "chart", "../charts/chart1.xml"}, {"rId3", "image", "../media/image1.gif"}},
			[2]string{"ppt/slideLayouts/slideLayout1.xml", layout}, [2]string{"ppt/charts/chart1.xml", chart}, [2]string{"ppt/media/image1.gif", "GIF89a\x01\x00\x01\x00"})
		page, err := pptxDrawnHTML(fuzzCtx(t), data, "f.pptx")
		if err != nil {
			t.Fatal(err) // (the parts around the slide are whole: at worst it can't be read)
		}
		if len(page) > pvMaxHTML+pvMaxPictures+1<<20 {
			t.Fatalf("a page of %d bytes", len(page))
		}
		pvHarmless(t, page)
	})
}

func FuzzXlsxRead(f *testing.F) {
	var ops []sheetOp
	ops = append(ops, sheetOp{Op: "set", Cell: "A1", Values: [][]any{{"a", 1.0}, {"b", "=B1*2"}}})
	x, _, err := writeSheet(nil, ops)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(x)
	f.Add([]byte("PK\x03\x04garbage"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = readXlsx(data, "", "")
	})
}

func FuzzCSVRead(f *testing.F) {
	f.Add([]byte("a,b\n1,2\n"), 0, 0)
	f.Add([]byte("x;y\n\"q\"\"\";2\n"), 2, 1)
	f.Add([]byte("\"unterminated"), 1, 1)
	f.Fuzz(func(t *testing.T, data []byte, off, lim int) {
		_, _ = readCSV(data, "f.csv", off%1000, lim%1000)
	})
}

// Whatever Markdown a model writes becomes a well-formed .docx that reads back.
func FuzzMarkdownDocx(f *testing.F) {
	for _, s := range []string{"# h\n\ntext **b** *i* `c`", "- a\n  - b\n1. c", "| a |\n|---|\n| b |", "```\ncode\n", "> q\n\n---\n\n![x](y.png)", "[l](javascript:alert(1)) \x00\x01 <w:t>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, md string) {
		data, _, err := writeDocx(parseMarkdown(md), "t", nil, docEpoch)
		if err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, zf := range zr.File {
			if zf.Name != "word/document.xml" {
				continue
			}
			rc, _ := zf.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			dec := xml.NewDecoder(bytes.NewReader(b))
			for {
				if _, err := dec.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("document.xml is not well-formed for %q: %v", md, err)
				}
			}
		}
		if _, err := readDocx(fuzzCtx(t), data); err != nil {
			t.Fatalf("our own .docx doesn't read back: %v", err)
		}
	})
}
