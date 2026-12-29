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

// A document drawn as a page (D442) is a page whatever it is made of: its
// markup closed, nothing in it that runs or loads, no longer than it may be.
func fuzzDrawn(t *testing.T, data []byte) {
	page, err := drawDocx(fuzzCtx(t), data, "f.docx")
	if err != nil {
		return
	}
	if fault := drawnFault(page); fault != "" {
		t.Fatalf("the page has %s:\n%s", fault, wdCut(page, 9000))
	}
}

func FuzzDocxDrawn(f *testing.F) {
	f.Add(docxSeed(f))
	f.Add([]byte("PK\x03\x04"))
	f.Add(docxStored(`<w:p><w:r><w:t>x</w:t></w:r></w:p>`))
	f.Fuzz(fuzzDrawn)
}

// The same by the XML of its parts, which a change to a zip's bytes hardly
// ever reaches.
func FuzzDocxDrawnXML(f *testing.F) {
	styles := `<w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="22"/></w:rPr></w:rPrDefault></w:docDefaults><w:style w:type="paragraph" w:styleId="A"><w:name w:val="heading 1"/><w:basedOn w:val="B"/><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr><w:tabs><w:tab w:val="right" w:leader="dot" w:pos="900"/></w:tabs></w:pPr></w:style><w:style w:type="table" w:default="1" w:styleId="T"><w:tblPr><w:tblBorders><w:insideH w:val="single"/></w:tblBorders></w:tblPr><w:tblStylePr w:type="firstRow"><w:tcPr><w:shd w:fill="000000"/></w:tcPr></w:tblStylePr></w:style>`
	numbering := `<w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="3"/><w:numFmt w:val="upperRoman"/><w:lvlText w:val="%1.%2"/><w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`
	for _, body := range []string{
		`<w:p><w:pPr><w:pStyle w:val="A"/><w:ind w:left="720" w:hanging="360"/><w:pBdr><w:top w:val="single" w:sz="4"/></w:pBdr></w:pPr><w:r><w:rPr><w:b/><w:u w:val="single"/></w:rPr><w:t>a</w:t><w:tab/><w:t>b</w:t><w:br w:type="page"/><w:br/><w:sym w:font="Wingdings" w:char="F0FC"/><w:footnoteReference w:id="1"/></w:r></w:p>`,
		`<w:tbl><w:tblPr><w:tblW w:w="50%" w:type="pct"/></w:tblPr><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid><w:tr><w:trPr><w:gridBefore w:val="2"/></w:trPr><w:tc><w:tcPr><w:gridSpan w:val="2"/><w:vMerge w:val="restart"/></w:tcPr><w:p/></w:tc></w:tr><w:tr><w:tc><w:tcPr><w:vMerge/></w:tcPr><w:tbl><w:tr><w:tc/></w:tr></w:tbl></w:tc></w:tr></w:tbl><w:sectPr><w:cols w:num="3"/></w:sectPr>`,
		`<w:p><w:r><w:drawing><wp:anchor behindDoc="1"><wp:positionH relativeFrom="page"><wp:align>right</wp:align></wp:positionH><wp:positionV relativeFrom="page"><wp:posOffset>9525</wp:posOffset></wp:positionV><wp:extent cx="952500" cy="952500"/><a:graphic><a:graphicData><wps:wsp><wps:spPr><a:prstGeom prst="ellipse"/><a:gradFill><a:gsLst><a:gs pos="0"><a:srgbClr val="FF0000"/></a:gs><a:gs pos="9"><a:srgbClr val="00FF00"><a:alpha val="5"/></a:srgbClr></a:gs></a:gsLst></a:gradFill></wps:spPr><wps:txbx><w:txbxContent><w:p><w:r><w:t>x</w:t></w:r></w:p></w:txbxContent></wps:txbx></wps:wsp></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r></w:p>`,
		`<w:p><w:r><w:pict><v:group style="width:9pt;height:9pt" coordsize="9,9"><v:rect style="left:1;top:1;width:5;height:5" fillcolor="red"><v:textbox inset="1,,2"><w:txbxContent><w:p/></w:txbxContent></v:textbox></v:rect><v:line from="1,1" to="5,0"/></v:group></w:pict><w:pict><v:shape style="position:absolute;width:99pt;height:9pt"><v:textpath string="W"/></v:shape></w:pict></w:r></w:p>`,
		`<w:p><w:r><w:drawing><wp:inline><wp:extent cx="99" cy="9"/><a:graphic><a:graphicData><wps:wsp><wps:spPr><a:ln w="9"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:ln><a:custGeom><a:pathLst><a:path w="9" h="9"><a:moveTo><a:pt x="0" y="1"/></a:moveTo><a:arcTo wR="4" hR="5" stAng="6" swAng="7"/><a:close/></a:path></a:pathLst></a:custGeom></wps:spPr></wps:wsp></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p><w:sectPr><w:pgSz w:w="9999"/><w:pgBorders><w:left w:val="dotted" w:space="9"/></w:pgBorders></w:sectPr>`,
		`<w:p><m:oMathPara><m:oMath><m:nary><m:e><m:r><m:t>1.5a</m:t></m:r></m:e></m:nary><m:d><m:e/><m:e/></m:d><m:m><m:mr><m:e/></m:mr></m:m></m:oMath></m:oMathPara><w:r><w:fldChar w:fldCharType="begin"/><w:instrText>HYPERLINK "http://x"</w:instrText><w:fldChar w:fldCharType="separate"/><w:t>y</w:t></w:r></w:p>`,
	} {
		f.Add(body, styles, numbering)
	}
	f.Fuzz(func(t *testing.T, body, styles, numbering string) {
		fuzzDrawn(t, docxOf(body, [2]string{"styles", styles}, [2]string{"numbering", numbering},
			[2]string{"footnotes", `<w:footnote w:id="1">` + body + `</w:footnote>`}))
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

func FuzzXlsxRead(f *testing.F) {
	var ops []sheetOp
	ops = append(ops, sheetOp{Op: "set", Cell: "A1", Values: [][]any{{"a", 1.0}, {"b", "=B1*2"}}})
	x, _, err := writeSheet(context.Background(), nil, ops)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(x)
	f.Add([]byte("PK\x03\x04garbage"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = readXlsx(fuzzCtx(t), data, "", "")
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
