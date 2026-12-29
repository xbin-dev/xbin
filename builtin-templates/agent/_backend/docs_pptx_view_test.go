package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// The decks here are written out as PowerPoint writes them: a slide that
// names a placeholder and leaves the rest to its layout and master.

const (
	pvNS     = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	pvTheme  = `<a:theme ` + pvNS + `><a:themeElements><a:clrScheme name="T"><a:dk1><a:sysClr val="windowText" lastClr="101010"/></a:dk1><a:lt1><a:sysClr val="window" lastClr="FEFEFE"/></a:lt1><a:dk2><a:srgbClr val="202020"/></a:dk2><a:lt2><a:srgbClr val="EEEEEE"/></a:lt2><a:accent1><a:srgbClr val="4472C4"/></a:accent1><a:accent2><a:srgbClr val="ED7D31"/></a:accent2><a:hlink><a:srgbClr val="0563C1"/></a:hlink></a:clrScheme><a:fontScheme name="T"><a:majorFont><a:latin typeface="Georgia"/></a:majorFont><a:minorFont><a:latin typeface="Verdana"/></a:minorFont></a:fontScheme><a:fmtScheme name="T"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst><a:lnStyleLst><a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst><a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
	pvMap    = `<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" hlink="hlink"/>`
	pvMaster = `<p:sldMaster ` + pvNS + `><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="9" name="line"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="0" y="6400000"/><a:ext cx="12192000" cy="100000"/></a:xfrm><a:prstGeom prst="rect"/><a:solidFill><a:schemeClr val="accent2"/></a:solidFill></p:spPr></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="t"/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="1219200" y="609600"/><a:ext cx="6096000" cy="1219200"/></a:xfrm></p:spPr><p:txBody><a:bodyPr anchor="ctr"/><a:p><a:r><a:t>MASTER PROMPT</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="b"/><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="1219200" y="2438400"/><a:ext cx="9753600" cy="3657600"/></a:xfrm></p:spPr><p:txBody><a:bodyPr/><a:p/></p:txBody></p:sp>` +
		`</p:spTree></p:cSld>` + pvMap + `<p:txStyles><p:titleStyle><a:lvl1pPr><a:defRPr sz="4800"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill><a:latin typeface="+mj-lt"/></a:defRPr></a:lvl1pPr></p:titleStyle><p:bodyStyle><a:lvl1pPr marL="228600" indent="-228600"><a:buChar char="•"/><a:defRPr sz="2400"/></a:lvl1pPr><a:lvl2pPr marL="685800" indent="-228600"><a:buChar char="–"/><a:defRPr sz="1920"/></a:lvl2pPr></p:bodyStyle></p:txStyles></p:sldMaster>`
	pvLayout = `<p:sldLayout ` + pvNS + `><p:cSld><p:spTree>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="t"/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:p><a:r><a:t>LAYOUT PROMPT</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="c"/><p:nvPr><p:ph idx="7"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="2438400" y="2438400"/><a:ext cx="4876800" cy="2438400"/></a:xfrm></p:spPr><p:txBody><a:bodyPr anchor="b"/><a:lstStyle><a:lvl1pPr algn="r"/></a:lstStyle><a:p/></p:txBody></p:sp></p:spTree></p:cSld></p:sldLayout>`
	pvRel = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
)

func pvRels(l ...[3]string) string {
	var b strings.Builder
	b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, r := range l {
		mode := ""
		if strings.HasPrefix(r[2], "http") {
			mode = ` TargetMode="External"`
		}
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s%s" Target="%s"%s/>`, r[0], pvRel, r[1], r[2], mode)
	}
	return b.String() + `</Relationships>`
}

// pvSlideXML is a slide with these shapes; attrs go on its element.
func pvSlideXML(attrs, shapes string) string {
	return `<p:sld ` + pvNS + attrs + `><p:cSld><p:spTree>` + shapes + `</p:spTree></p:cSld></p:sld>`
}

// pvDeckOf is a deck of slides on the test's one layout; more replaces parts
// or adds some, rels are the slides' relationships beside their layout.
func pvDeckOf(t testing.TB, slides []string, rels [][3]string, more ...[2]string) []byte {
	parts := [][2]string{{"_rels/.rels", pvRels([3]string{"rId1", "officeDocument", "ppt/presentation.xml"})}}
	var ids strings.Builder
	pr := [][3]string{{"rId1", "slideMaster", "slideMasters/slideMaster1.xml"}}
	for i := range slides {
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="rId%d"/>`, 256+i, 10+i)
		pr = append(pr, [3]string{fmt.Sprintf("rId%d", 10+i), "slide", fmt.Sprintf("slides/slide%d.xml", i+1)})
	}
	parts = append(parts, [2]string{"ppt/presentation.xml", `<p:presentation ` + pvNS + `><p:sldIdLst>` + ids.String() + `</p:sldIdLst><p:sldSz cx="12192000" cy="6858000"/></p:presentation>`},
		[2]string{"ppt/_rels/presentation.xml.rels", pvRels(pr...)}, [2]string{"ppt/theme/theme1.xml", pvTheme},
		[2]string{"ppt/slideMasters/slideMaster1.xml", pvMaster}, [2]string{"ppt/slideMasters/_rels/slideMaster1.xml.rels", pvRels([3]string{"rId1", "theme", "../theme/theme1.xml"})},
		[2]string{"ppt/slideLayouts/slideLayout1.xml", pvLayout}, [2]string{"ppt/slideLayouts/_rels/slideLayout1.xml.rels", pvRels([3]string{"rId1", "slideMaster", "../slideMasters/slideMaster1.xml"})})
	for i, s := range slides {
		parts = append(parts, [2]string{fmt.Sprintf("ppt/slides/slide%d.xml", i+1), s},
			[2]string{fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", i+1), pvRels(append([][3]string{{"rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"}}, rels...)...)})
	}
	for _, m := range more {
		at := -1
		for i := range parts {
			if parts[i][0] == m[0] {
				at = i
			}
		}
		if at >= 0 {
			parts[at] = m
		} else {
			parts = append(parts, m)
		}
	}
	return zipOf(t, parts...)
}

func pvPh(attrs, text string) string {
	return `<p:sp><p:nvSpPr><p:cNvPr id="5" name="x"/><p:nvPr><p:ph ` + attrs + `/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>` + text + `</p:txBody></p:sp>`
}

func pvShape(prst, xfrm, more, text string) string {
	if text != "" {
		text = `<p:txBody><a:bodyPr/><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></p:txBody>`
	}
	return `<p:sp><p:nvSpPr><p:cNvPr id="6" name="x"/><p:nvPr/></p:nvSpPr><p:spPr>` + xfrm + `<a:prstGeom prst="` + prst + `"><a:avLst/></a:prstGeom>` + more + `</p:spPr>` + text + `</p:sp>`
}

func pvAt(x, y, w, h int) string {
	return fmt.Sprintf(`<a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, x, y, w, h)
}

func pvDraw(t testing.TB, data []byte) string {
	t.Helper()
	was := pvBroke
	pvBroke = func(why any) { t.Fatalf("a slide's drawing failed: %v", why) }
	defer func() { pvBroke = was }()
	page, _, err := pptxDrawn(context.Background(), data, "deck.pptx")
	if err != nil {
		t.Fatal(err)
	}
	pvHarmless(t, page)
	return page
}

var (
	pvTags = map[string]bool{"html": true, "head": true, "meta": true, "title": true, "style": true, "body": true, "section": true, "div": true, "p": true, "span": true, "b": true, "br": true,
		"table": true, "colgroup": true, "col": true, "tbody": true, "tr": true, "td": true,
		"svg": true, "defs": true, "path": true, "use": true, "circle": true, "text": true, "marker": true, "linearGradient": true, "radialGradient": true, "stop": true, "clipPath": true}
	pvURLs   = regexp.MustCompile(`url\(([^)]{0,40})`)
	pvStyles = regexp.MustCompile(`^([a-z-]+:[A-Za-z0-9#.,%() -]*(;|$))*$`)
	pvData   = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,`)
)

// pvHarmless fails where a page has an element, an attribute or an address
// that the drawing has no use for: whatever a file says, it is text there.
func pvHarmless(t testing.TB, page string) {
	t.Helper()
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	css := func(s string) {
		if strings.Contains(s, "@import") || strings.ContainsAny(s, "<") {
			t.Fatalf("a style with more in it: %.300s", s)
		}
		for _, m := range pvURLs.FindAllStringSubmatch(s, -1) {
			if !strings.HasPrefix(m[1], "#") && !pvData.MatchString(m[1]) {
				t.Fatalf("a style names %q", m[1])
			}
		}
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if !pvTags[n.Data] {
				t.Fatalf("a <%s> in the page", n.Data)
			}
			for _, a := range n.Attr {
				switch {
				case a.Key == "aria-label": // (a picture's own words)
				case strings.HasPrefix(strings.ToLower(a.Key), "on"), a.Key == "src", a.Key == "srcdoc", a.Key == "href" && !strings.HasPrefix(a.Val, "#"):
					t.Fatalf("%s=%q on a <%s>", a.Key, a.Val, n.Data)
				case a.Key == "style":
					if !pvStyles.MatchString(a.Val) {
						t.Fatalf("a style of more than names, words, numbers and colours: %q", a.Val)
					}
					css(a.Val)
				case strings.Contains(a.Val, "url("):
					css(a.Val)
				}
			}
			if n.Data == "style" {
				css(n.FirstChild.Data)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
}

func TestDocsPptxDrawnFromLayoutAndMaster(t *testing.T) {
	page := pvDraw(t, pvDeckOf(t, []string{
		pvSlideXML("", pvPh(`type="title"`, `<a:p><a:r><a:t>The title</a:t></a:r></a:p>`)+
			pvPh(`idx="7"`, `<a:p><a:r><a:t>first &lt;b&gt; &amp; more</a:t></a:r></a:p><a:p><a:pPr lvl="1"/><a:r><a:rPr b="1"/><a:t>second</a:t></a:r></a:p>`)),
		pvSlideXML(` showMasterSp="0"`, pvPh(`type="title"`, `<a:p/>`)),
	}, nil))
	first, second, _ := strings.Cut(page, `aria-label="Slide 2"`)
	mustContain(t, "a slide from its layout and master", first,
		"left:10cqw;top:5cqw;width:50cqw;height:10cqw", // the title's place is the master's
		`class="t m"`, "font-size:5cqw", "color:#101010", // and its middle anchor, size and colour
		`font-family:"Georgia"`,
		"left:20cqw;top:20cqw;width:40cqw;height:20cqw", // the other's is the layout's, found by its idx
		`class="t e"`, "text-align:right", "font-size:2.5cqw", "font-size:2cqw", "font-weight:700",
		"first &lt;b&gt; &amp; more", ">•</span>", ">–</span>",
		"left:0;top:52.493cqw;width:100cqw;height:0.82cqw;background:#ed7d31", // the master's own shape
		"background:#fefefe")
	for _, not := range []string{"PROMPT", "MASTER"} {
		if strings.Contains(page, not) {
			t.Fatalf("a placeholder's prompt is on the slide: %s", not)
		}
	}
	if strings.Contains(second, "ed7d31") || strings.Contains(second, `class="o"`) {
		t.Fatalf("a slide that hides the master's shapes, with an unused title, has some:\n%s", second)
	}
}

func TestDocsPptxDrawnColours(t *testing.T) {
	look := pvReadTheme(nil, "")
	look.colors["accent1"] = pvHex("4472C4")
	for in, want := range map[string]string{
		`<a:srgbClr val="ff0000"/>`:                                 "#ff0000",
		`<a:srgbClr val="red;}"/>`:                                  "",
		`<a:schemeClr val="accent1"/>`:                              "#4472c4",
		`<a:schemeClr val="nothing"/>`:                              "",
		`<a:sysClr val="window"/>`:                                  "#ffffff",
		`<a:prstClr val="black"><a:alpha val="50000"/></a:prstClr>`: "#00000080",
		// as PowerPoint shows "Accent 1, Lighter 60%" and "Darker 25%"
		`<a:schemeClr val="accent1"><a:lumMod val="40000"/><a:lumOff val="60000"/></a:schemeClr>`: "#b4c7e7",
		`<a:schemeClr val="accent1"><a:lumMod val="75000"/></a:schemeClr>`:                        "#2f5597",
		`<a:hslClr hue="7200000" sat="100000" lum="50000"/>`:                                      "#00ff00",
	} {
		budget := 100
		n, err := pvParse(context.Background(), []byte("<x>"+in+"</x>"), &budget)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if c := look.color(n, pvColor{}); c.ok {
			got = c.css()
		}
		if got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// A shape in a group stands where the group's own turning, mirroring and
// stretching put it.
func TestDocsPptxDrawnGroups(t *testing.T) {
	budget := 1000
	x := func(s string) *pvNode {
		n, err := pvParse(context.Background(), []byte(s), &budget)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	in := func(attrs string) pvPlaced {
		return pvPlaced{a: 1, d: 1, sx: 1, sy: 1}.group(x(`<x ` + attrs + `><off x="1000" y="1000"/><ext cx="400" cy="200"/><chOff x="0" y="0"/><chExt cx="800" cy="400"/></x>`))
	}
	child := x(`<x rot="1800000"><off x="0" y="0"/><ext cx="200" cy="100"/></x>`)
	for name, c := range map[string]struct {
		g    pvPlaced
		want pvBox
	}{
		"halved":        {in(""), pvBox{x: 1000, y: 1000, w: 100, h: 50, turn: 30}},
		"mirrored":      {in(`flipH="1"`), pvBox{x: 1300, y: 1000, w: 100, h: 50, turn: -30, fh: true}},
		"turned by 90":  {in(`rot="5400000"`), pvBox{x: 1225, y: 925, w: 100, h: 50, turn: 120}},
		"upside down":   {in(`rot="10800000"`), pvBox{x: 1300, y: 1150, w: 100, h: 50, turn: 210}},
		"mirrored both": {in(`flipH="1" flipV="1"`), pvBox{x: 1300, y: 1150, w: 100, h: 50, turn: 30, fh: true, fv: true}},
	} {
		b, ok := c.g.box(child)
		if near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }; !ok || !near(b.x, c.want.x) || !near(b.y, c.want.y) || !near(b.w, c.want.w) || !near(b.h, c.want.h) || !near(b.turn, c.want.turn) || b.fh != c.want.fh || b.fv != c.want.fv {
			t.Errorf("%s: %+v, want %+v", name, b, c.want)
		}
	}
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", `<p:grpSp><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="1219200" y="1219200"/><a:ext cx="2438400" cy="1219200"/><a:chOff x="0" y="0"/><a:chExt cx="4876800" cy="2438400"/></a:xfrm><a:solidFill><a:srgbClr val="ABCDEF"/></a:solidFill></p:grpSpPr>`+
		pvShape("rect", pvAt(2438400, 0, 2438400, 2438400), `<a:grpFill/>`, "")+`</p:grpSp>`)}, nil))
	mustContain(t, "a group's shape", page, "left:20cqw;top:10cqw;width:10cqw;height:10cqw;background:#abcdef")
}

func TestDocsPptxDrawnShapes(t *testing.T) {
	line := `<a:ln w="25400"><a:solidFill><a:srgbClr val="112233"/></a:solidFill><a:prstDash val="dash"/><a:tailEnd type="triangle"/></a:ln>`
	free := `<p:sp><p:nvSpPr><p:cNvPr id="7" name="f"/><p:nvPr/></p:nvSpPr><p:spPr>` + pvAt(0, 0, 1270000, 1270000) + `<a:custGeom><a:gdLst><a:gd name="mid" fmla="*/ w 1 2"/></a:gdLst><a:pathLst><a:path><a:moveTo><a:pt x="0" y="0"/></a:moveTo><a:lnTo><a:pt x="mid" y="h"/></a:lnTo><a:close/></a:path></a:pathLst></a:custGeom><a:solidFill><a:srgbClr val="00AA00"/></a:solidFill></p:spPr></p:sp>`
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("",
		pvShape("triangle", pvAt(0, 0, 1270000, 1270000), `<a:solidFill><a:srgbClr val="FF8800"/></a:solidFill>`, "up")+
			pvShape("noSuchShape", pvAt(0, 0, 1270000, 1270000), `<a:solidFill><a:srgbClr val="0088FF"/></a:solidFill>`, "")+
			`<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="8" name="c"/><p:nvPr/></p:nvCxnSpPr><p:spPr>`+pvAt(0, 0, 2540000, 0)+`<a:prstGeom prst="straightConnector1"/>`+line+`</p:spPr></p:cxnSp>`+
			free+pvShape("ellipse", pvAt(0, 0, 1270000, 1270000), `<a:gradFill><a:gsLst><a:gs pos="0"><a:srgbClr val="FF0000"/></a:gs><a:gs pos="100000"><a:srgbClr val="0000FF"/></a:gs></a:gsLst><a:lin ang="5400000"/></a:gradFill>`, ""))}, nil))
	mustContain(t, "shapes", page, `d="M0 100L50 0L100 100Z" fill="#ff8800"`, ">up</p>",
		"height:10.417cqw;background:#0088ff", // a rectangle in its place
		`viewBox="0 0 200 1"`, `d="M0 0L200 0" fill="none" stroke="#112233" stroke-width="2" stroke-dasharray="8 6" marker-end="url(#`,
		`<marker id="`, `d="M0 0L50 100Z" fill="#00aa00"`,
		`<linearGradient id="`, `x1="0.5" y1="0" x2="0.5" y2="1"`)
	hidden := strings.Replace(pvShape("rect", pvAt(0, 0, 9, 9), "", "unseen"), `name="x"`, `name="x" hidden="1"`, 1)
	if page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", hidden)}, nil)); strings.Contains(page, "unseen") {
		t.Fatal("a hidden shape is drawn")
	}
}

// What a file says in place of a colour, a number, a font or an address
// never gets past the drawing (pvDraw looks at every page for it).
func TestDocsPptxDrawnHostile(t *testing.T) {
	bad := `&quot;/&gt;&lt;/style&gt;&lt;script&gt;alert(1)&lt;/script&gt;&lt;img src=x onerror=alert(1)&gt;`
	run := `<a:p><a:pPr algn="` + bad + `" marL="` + bad + `"><a:buFont typeface="` + bad + `"/><a:buChar char="` + bad + `"/></a:pPr><a:r><a:rPr sz="` + bad + `" cap="` + bad + `"><a:solidFill><a:srgbClr val="` + bad + `"/></a:solidFill><a:latin typeface="` + bad + `"/><a:hlinkClick r:id="rId8"/></a:rPr><a:t>` + bad + `</a:t></a:r></a:p>`
	pic := `<p:pic><p:nvPicPr><p:cNvPr id="4" name="p" descr="` + bad + `"/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rId9"/></p:blipFill><p:spPr>` + pvAt(0, 0, 9, 9) + `</p:spPr></p:pic>`
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", pvPh(`type="title"`, run)+
		pvShape(bad, pvAt(0, 0, 99, 99), `<a:ln w="`+bad+`"><a:solidFill><a:srgbClr val="000000"/></a:solidFill><a:prstDash val="`+bad+`"/><a:headEnd type="`+bad+`"/></a:ln>`, bad)+pic)},
		[][3]string{{"rId8", "hyperlink", "https://evil.example/"}, {"rId9", "image", "https://evil.example/x.png"}},
		[2]string{"ppt/theme/theme1.xml", strings.Replace(pvTheme, "Georgia", bad, 1)}))
	mustContain(t, "a hostile deck", page, "&lt;script&gt;alert(1)&lt;/script&gt;", "Picture not in the file")
	if strings.Contains(page, "evil.example") {
		t.Fatal("an address from the file is in the page")
	}
}

func TestDocsPptxDrawnPictures(t *testing.T) {
	big := pvNoisyPNG(t, 1600, 900)
	pic := func(crop string) string {
		return `<p:pic><p:nvPicPr><p:cNvPr id="4" name="p" descr="A &quot;chart&quot;"/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rId2"/>` + crop + `<a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>` + pvAt(0, 0, 6096000, 3429000) + `<a:prstGeom prst="rect"/></p:spPr></p:pic>`
	}
	data := pvDeckOf(t, []string{pvSlideXML("", pic("")), pvSlideXML("", pic("")+pic(`<a:srcRect l="25000" r="25000"/>`))},
		[][3]string{{"rId2", "image", "../media/image1.png"}}, [2]string{"ppt/media/image1.png", string(big)})
	page := pvDraw(t, data)
	mustContain(t, "pictures", page, `role="img" aria-label="A &#34;chart&#34;"`, "background-size:200% 100%;background-position:50% 0%")
	if n := strings.Count(page, "data:image/"); n != 1 {
		t.Fatalf("%d pictures in the page for one, shown three times", n)
	}
	if len(page) > len(big) {
		t.Fatalf("the page is %d bytes for a picture of %d", len(page), len(big))
	}
	missing := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", pic(""))}, [][3]string{{"rId2", "image", "../media/image1.emf"}}, [2]string{"ppt/media/image1.emf", "x"}))
	mustContain(t, "a picture no browser shows", missing, "Picture (EMF)")
}

func pvNoisyPNG(t testing.TB, w, h int) []byte {
	r := rand.New(rand.NewSource(1))
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.RGBA{uint8(r.Intn(256)), uint8(x), uint8(y), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pvFrame(uri, inner string) string {
	return `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="4" name="f"/><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="0" y="0"/><a:ext cx="6096000" cy="3429000"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/` + uri + `">` + inner + `</a:graphicData></a:graphic></p:graphicFrame>`
}

func TestDocsPptxDrawnTables(t *testing.T) {
	cell := func(attrs, text, pr string) string {
		return `<a:tc` + attrs + `><a:txBody><a:bodyPr/><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></a:txBody><a:tcPr>` + pr + `</a:tcPr></a:tc>`
	}
	table := func(style string) string {
		return pvFrame("table", `<a:tbl><a:tblPr firstRow="1" bandRow="1"><a:tableStyleId>`+style+`</a:tableStyleId></a:tblPr><a:tblGrid><a:gridCol w="1219200"/><a:gridCol w="2438400"/></a:tblGrid>`+
			`<a:tr h="609600">`+cell(` gridSpan="2"`, "wide", "")+cell(` hMerge="1"`, "GONE", "")+`</a:tr>`+
			`<a:tr h="609600">`+cell(` rowSpan="2"`, "tall", "")+cell("", "own", `<a:solidFill><a:srgbClr val="123456"/></a:solidFill>`)+`</a:tr>`+
			`<a:tr h="609600">`+cell(` vMerge="1"`, "GONE", "")+cell("", "last", "")+`</a:tr></a:tbl>`)
	}
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", table("{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}"))}, nil))
	mustContain(t, "a table in PowerPoint's own style", page, `<col style="width:10cqw"><col style="width:20cqw">`, `<td colspan="2"`, `<td rowspan="2"`,
		"background:#4472c4", "background:#123456", "font-weight:700", "border-bottom:0.104cqw solid #fefefe")
	if strings.Contains(page, "GONE") {
		t.Fatal("a cell another one covers is drawn")
	}
	own := `<a:tblStyleLst ` + pvNS + `><a:tblStyle styleId="{MINE}"><a:wholeTbl><a:tcStyle><a:fill><a:solidFill><a:srgbClr val="0A0B0C"/></a:solidFill></a:fill></a:tcStyle></a:wholeTbl></a:tblStyle></a:tblStyleLst>`
	page = pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", table("{MINE}"))}, nil, [2]string{"ppt/tableStyles.xml", own},
		[2]string{"ppt/_rels/presentation.xml.rels", pvRels([3]string{"rId10", "slide", "slides/slide1.xml"}, [3]string{"rId3", "tableStyles", "tableStyles.xml"})}))
	mustContain(t, "a table in the file's style", page, "background:#0a0b0c")
}

func pvChartXML(kind, more string) string {
	ser := func(i int, name string, vals ...string) string {
		var b strings.Builder
		for j, v := range vals {
			fmt.Fprintf(&b, `<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, j, v)
		}
		return fmt.Sprintf(`<c:ser><c:idx val="%d"/><c:tx><c:strRef><c:strCache><c:pt idx="0"><c:v>%s</c:v></c:pt></c:strCache></c:strRef></c:tx><c:cat><c:strRef><c:strCache><c:pt idx="0"><c:v>North &amp; East</c:v></c:pt><c:pt idx="1"><c:v>South</c:v></c:pt></c:strCache></c:strRef></c:cat><c:val><c:numRef><c:numCache><c:formatCode>0.0%%</c:formatCode>%s</c:numCache></c:numRef></c:val></c:ser>`, i, name, b.String())
	}
	return `<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" ` + pvNS + `><c:chart><c:title><c:tx><c:rich><a:p><a:r><a:t>Shares</a:t></a:r></a:p></c:rich></c:tx></c:title><c:plotArea><c:` + kind + `>` + more +
		ser(0, "Plan", "0.5", "0.25") + ser(1, "Real", "0.4", "0.35") + `<c:axId val="1"/><c:axId val="2"/></c:` + kind + `><c:catAx><c:axId val="1"/></c:catAx><c:valAx><c:axId val="2"/><c:majorGridlines/></c:valAx></c:plotArea><c:legend><c:legendPos val="b"/></c:legend></c:chart></c:chartSpace>`
}

func TestDocsPptxDrawnCharts(t *testing.T) {
	frame := pvFrame("chart", `<c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId2"/>`)
	draw := func(kind, more string) string {
		page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", frame)}, [][3]string{{"rId2", "chart", "../charts/chart1.xml"}}, [2]string{"ppt/charts/chart1.xml", pvChartXML(kind, more)}))
		_, page, _ = strings.Cut(page, `<section`)
		return page
	}
	bars := draw("barChart", `<c:barDir val="col"/><c:grouping val="clustered"/>`)
	mustContain(t, "a bar chart", bars, ">Shares</text>", ">North &amp; East</text>", ">South</text>", ">Plan</text>", ">Real</text>", ">60.0%</text>", `fill="#4472c4"`, `fill="#ed7d31"`)
	if n := strings.Count(bars, `Z" fill="#4472c4"`); n != 3 { // two bars and the legend's key
		t.Fatalf("%d boxes in the first series' colour:\n%s", n, bars)
	}
	mustContain(t, "a line chart", draw("lineChart", `<c:grouping val="standard"/>`), `fill="none" stroke="#4472c4"`, ">South</text>")
	pie := draw("pieChart", `<c:varyColors val="1"/>`)
	mustContain(t, "a pie", pie, ">North &amp; East</text>", `fill="#4472c4" stroke="#fefefe"`, `fill="#ed7d31" stroke="#fefefe"`)
	mustContain(t, "a kind that isn't drawn", draw("radarChart", ""), `<div class="g x">Chart</div>`)
	labelled := draw("barChart", `<c:barDir val="bar"/><c:dLbls><c:numFmt formatCode="0.00" sourceLinked="0"/><c:showVal val="1"/></c:dLbls>`)
	mustContain(t, "values beside the bars", labelled, ">0.50</text>", ">0.35</text>")
	empty := strings.Replace(pvChartXML("barChart", ""), "<c:plotArea>", `<c:plotArea><c:pieChart/>`, 1)
	page := pvDraw(t, pvDeckOf(t, []string{pvSlideXML("", frame)}, [][3]string{{"rId2", "chart", "../charts/chart1.xml"}}, [2]string{"ppt/charts/chart1.xml", empty}))
	mustContain(t, "a group with nothing in it beside one with bars", page, ">South</text>")
}

func TestDocsPptxNumbers(t *testing.T) {
	for _, c := range []struct {
		v    float64
		code string
		want string
	}{{1234.5, "General", "1234.5"}, {1234.5, "#,##0", "1,234"}, {1234567, "#,##0.00", "1,234,567.00"}, {.256, "0%", "26%"}, {.256, "0.0%", "25.6%"}, {-5, "0", "-5"}, {-1500, `"$"#,##0`, "-$1,500"},
		{12, `0" kg"`, "12 kg"}, {9, `[$€-407]0.0`, "€9.0"}, {2500000, `0.0,,"M"`, "2.5M"}, {46023, "mmm yy", "Jan 26"}, {46023, `mmm\ yy`, "Jan 26"}, {46023.5, "yyyy-mm-dd hh:mm", "2026-01-01 12:00"}, {2958465, "yyyy", "9999"},
		{-3, "yyyy", "-3"}, {7, "0;-0", "7"}, {1, "", "1"}, {1, `"0`, "1"}} {
		if got := pvFormat(c.v, c.code); got != c.want {
			t.Errorf("%v as %q: %q, want %q", c.v, c.code, got, c.want)
		}
	}
	for style, want := range map[string]string{"arabicPeriod": "4.", "alphaLcParenR": "d)", "romanUcPeriod": "IV.", "arabicParenBoth": "(4)", "arabicPlain": "4", "alphaUcPeriod": "D."} {
		if got := pvNumber(style, 4); got != want {
			t.Errorf("4 in %s: %q, want %q", style, got, want)
		}
	}
	if got := pvNumber("alphaLcPeriod", 28); got != "bb." {
		t.Errorf("the 28th letter: %q", got)
	}
}

// Notes, hidden slides, list numbers, one of an alternative's two forms, and
// SmartArt by the drawing that is kept of it.
func TestDocsPptxDrawnRest(t *testing.T) {
	num := func(text string) string {
		return `<a:p><a:pPr><a:buAutoNum type="arabicPeriod"/></a:pPr><a:r><a:t>` + text + `</a:t></a:r></a:p>`
	}
	either := func(req, a, b string) string {
		return `<mc:AlternateContent xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><mc:Choice Requires="` + req + `">` + a + `</mc:Choice><mc:Fallback>` + b + `</mc:Fallback></mc:AlternateContent>`
	}
	box := func(text string) string { return pvShape("rect", pvAt(0, 0, 999999, 999999), "", text) }
	math := strings.Replace(box("MATHS"), "<a:t>MATHS</a:t>", "<a:t>MATHS</a:t><m:oMath/>", 1)
	art := pvFrame("diagram", `<dgm:relIds xmlns:dgm="d" r:dm="rId3"/>`)
	drawing := `<dsp:drawing xmlns:dsp="d" ` + pvNS + `><dsp:spTree>` + strings.NewReplacer("<p:", "<dsp:", "</p:", "</dsp:").Replace(pvShape("ellipse", pvAt(1219200, 0, 1219200, 1219200), "", "Step one")) + `</dsp:spTree></dsp:drawing>`
	data := pvDeckOf(t, []string{
		pvSlideXML(` show="0"`, pvPh(`idx="7"`, num("a")+num("b")+`<a:p/>`+num("c"))+either("p14", box("NEWER"), box("OLDER"))+either("a14", math, box("picture of it"))+art),
	}, [][3]string{{"rId3", "diagramData", "../diagrams/data1.xml"}, {"rId4", "notesSlide", "../notesSlides/notesSlide1.xml"}, {"rId5", "diagramDrawing", "../diagrams/drawing1.xml"}},
		[2]string{"ppt/diagrams/data1.xml", `<dgm:dataModel xmlns:dgm="d"><dgm:extLst><a:ext xmlns:a="a"><dsp:dataModelExt xmlns:dsp="s" relId="rId5"/></a:ext></dgm:extLst></dgm:dataModel>`},
		[2]string{"ppt/diagrams/drawing1.xml", drawing},
		[2]string{"ppt/notesSlides/notesSlide1.xml", `<p:notes ` + pvNS + `><p:cSld><p:spTree>` + pvPh(`type="body" idx="1"`, `<a:p><a:r><a:t>Say &lt;hello&gt;</a:t></a:r></a:p>`) + pvPh(`type="sldNum"`, `<a:p><a:r><a:t>77</a:t></a:r></a:p>`) + `</p:spTree></p:cSld></p:notes>`})
	page := pvDraw(t, data)
	mustContain(t, "the rest", page, `<section class="h" aria-label="Slide 1">`, "<span>Hidden</span>", `<div class="n">Say &lt;hello&gt;</div>`, ">1.</span>a", ">2.</span>b", ">3.</span>c",
		"NEWER", "picture of it", "left:10cqw;top:0;width:10cqw;height:10cqw", "Step one")
	for _, not := range []string{"OLDER", "MATHS", "77"} {
		if strings.Contains(page, not) {
			t.Errorf("%s is in the page", not)
		}
	}
}

// Our own writer's deck, whole.
func TestDocsPptxDrawnOwnDeck(t *testing.T) {
	data, _, err := writePptx(deckSpec{Title: "Q3", Slides: []slideSpec{{Layout: "title", Title: "Q3 review", Subtitle: "Numbers & next"}, {Title: "Points", Bullets: []any{"one **two**", []any{"three"}}, Notes: "say it"},
		{Title: "Table", Table: &slideTbl{Header: []string{"Region"}, Rows: [][]string{{"EU"}}}}, {Layout: "image", Title: "Chart", Image: "c.png"}}}, map[string]docImage{"c.png": {data: tinyPNG(t, 40, 20), mime: "image/png"}}, docEpoch)
	if err != nil {
		t.Fatal(err)
	}
	page, said, err := pptxDrawn(context.Background(), data, "q3.pptx")
	if err != nil || said.Count != 4 {
		t.Fatalf("%d slides, %v", said.Count, err)
	}
	pvHarmless(t, page)
	mustContain(t, "our own deck", page, "<title>q3.pptx</title>", "Q3 review", "Numbers &amp; next", "font-weight:700", "three", "say it", "Region", "EU", "data:image/png;base64,", `aria-label="Slide 4"`)
}

func TestDocsPptxDrawnBounds(t *testing.T) {
	draw := func(data []byte) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		page, _, err := pptxDrawn(ctx, data, "x.pptx")
		if err == nil {
			pvHarmless(t, page)
		}
		return page, err
	}
	rest := func(what string, page string, err error) {
		t.Helper()
		if err != nil || !strings.HasSuffix(page, `<p class="r">The rest is not shown.</p></body></html>`) {
			t.Fatalf("%s: %v, ends %q", what, err, page[max(0, len(page)-200):])
		}
		if len(page) > pvMaxHTML+pvMaxPictures+1<<20 {
			t.Fatalf("%s: a page of %d bytes", what, len(page))
		}
	}
	// more slides than are drawn
	slides := make([]string, pvMaxSlides+5)
	for i := range slides {
		slides[i] = pvSlideXML("", "")
	}
	page, err := draw(pvDeckOf(t, slides, nil))
	rest("too many slides", page, err)
	if n := strings.Count(page, "<section"); n != pvMaxSlides {
		t.Fatalf("%d slides drawn", n)
	}
	// more text than a page holds, in one run, in many shapes, in a table
	long := strings.Repeat("&lt;", 1<<19)
	page, err = draw(pvDeckOf(t, []string{pvSlideXML("", strings.Repeat(pvShape("rect", pvAt(0, 0, 9, 9), "", long), 3)), slides[0]}, nil))
	rest("long text", page, err)
	if n := strings.Count(page, "&lt;"); n < 1<<19 {
		t.Fatalf("what fits of a long text isn't there: %d signs", n)
	}
	page, err = draw(pvDeckOf(t, []string{pvSlideXML("", pvPh(`type="title"`, strings.Repeat(`<a:p><a:r><a:t>`+strings.Repeat("words ", 5000)+`</a:t></a:r></a:p>`, 400)))}, nil))
	rest("many paragraphs", page, err)
	if n := strings.Count(page, "words"); n < 500_000 {
		t.Fatalf("what fits of many paragraphs isn't there: %d words", n)
	}
	page, err = draw(pvDeckOf(t, []string{pvSlideXML("", strings.Repeat(pvShape("cube", pvAt(0, 0, 9999999, 9999999), `<a:solidFill><a:srgbClr val="112233"/></a:solidFill>`, ""), 15000)), slides[0]}, nil))
	rest("many shapes", page, err)
	cell := `<a:tc><a:txBody><a:p><a:r><a:t>` + strings.Repeat("x", 300) + `</a:t></a:r></a:p></a:txBody></a:tc>`
	page, err = draw(pvDeckOf(t, []string{pvSlideXML("", pvFrame("table", `<a:tbl><a:tr>`+strings.Repeat(cell, 25000)+`</a:tr></a:tbl>`)), slides[0]}, nil))
	rest("a large table", page, err)
	// a slide that inflates past what is read, one too deep, one with too many elements or attributes: that slide alone can't be read
	bomb := func(s string) {
		t.Helper()
		page, err := draw(pvDeckOf(t, []string{s, pvSlideXML("", pvShape("rect", pvAt(0, 0, 9, 9), "", "after"))}, nil))
		if err != nil || !strings.Contains(page, "can't be read") || !strings.Contains(page, "after") {
			t.Fatalf("%v, %d bytes", err, len(page))
		}
	}
	bomb(strings.Repeat(" ", docMaxPart+1))
	bomb(strings.Repeat("<a>", docMaxDepth+5))
	bomb(`<p:sld>` + strings.Repeat("<a/>", pvMaxNodes+1))
	bomb(`<p:sld` + strings.Repeat(` a=""`, pvMaxGap/5+2) + `/>`)
	// pictures past their budget are left out, the slides stay
	var pics strings.Builder
	var rels [][3]string
	parts := [][2]string{}
	for i := range 14 {
		id := fmt.Sprintf("rId%d", 20+i)
		pics.WriteString(`<p:pic><p:nvPicPr><p:cNvPr id="4" name="p"/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="` + id + `"/></p:blipFill><p:spPr>` + pvAt(0, 0, 12192000, 6858000) + `</p:spPr></p:pic>`)
		rels = append(rels, [3]string{id, "image", "../media/" + id + ".png"})
		m := image.NewNRGBA(image.Rect(0, 0, 1024, 576))
		r := rand.New(rand.NewSource(int64(i)))
		r.Read(m.Pix)
		var b bytes.Buffer
		_ = (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, m)
		parts = append(parts, [2]string{"ppt/media/" + id + ".png", b.String()})
	}
	page, err = draw(pvDeckOf(t, []string{pvSlideXML("", pics.String()+pvShape("rect", pvAt(0, 0, 9, 9), "", "after"))}, rels, parts...))
	if n := strings.Count(page, "data:image/"); err != nil || n == 0 || n == 14 || !strings.Contains(page, "Picture not shown") || !strings.Contains(page, "after") || len(page) > pvMaxPictures+1<<20 {
		t.Fatalf("pictures: %v, %d of them in %d bytes", err, n, len(page))
	}
	// out of time: no more is drawn, and the page says so; called off: an error
	if d := (&pvDeck{ctx: context.Background(), until: time.Now().Add(-time.Second)}); !d.full(0) || !d.over {
		t.Fatal("a drawing out of time goes on")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := pptxDrawn(ctx, pvDeckOf(t, slides[:2], nil), "x"); err == nil {
		t.Fatal("a cancelled drawing should stop")
	}
}

// A slide whose drawing fails is one that can't be read; the others stay.
func TestDocsPptxDrawnBrokenSlide(t *testing.T) {
	d := &pvDeck{ctx: context.Background(), relsOf: map[string]map[string]ooxRel{}, kept: map[string]*pvNode{"a": {name: "sld", kids: []*pvNode{nil}}}}
	var why any
	was := pvBroke
	pvBroke = func(v any) { why = v }
	defer func() { pvBroke = was }()
	if out := d.section("a", 3); why == nil || !strings.Contains(out, "This slide can't be read") || !strings.Contains(out, "<b>3</b>") {
		t.Fatalf("%v: %s", why, out)
	}
}

func TestDocsPptxDrawnRefused(t *testing.T) {
	old := []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1" + strings.Repeat("\x00", 600))
	docx, _, err := writeDocx(parseMarkdown("# x"), "x", nil, docEpoch)
	if err != nil {
		t.Fatal(err)
	}
	var many bytes.Buffer
	zw := zip.NewWriter(&many)
	for i := range docMaxEntries + 1 {
		_, _ = zw.Create(fmt.Sprint(i))
	}
	zw.Close()
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"nothing":            {nil, errDeckNot},
		"junk":               {[]byte("PK\x03\x04junk"), errDeckNot},
		"encrypted":          {append(old, utf16le("EncryptedPackage")...), errDrawnLocked},
		"an old .ppt":        {append(old, utf16le("PowerPoint Document")...), errDeckOld},
		"another old file":   {old, errDeckNot},
		"a Word document":    {docx, errDeckNot},
		"no slides":          {pvDeckOf(t, nil, nil), errDeckEmpty},
		"too many entries":   {many.Bytes(), errDrawnBig},
		"a deep first part":  {pvDeckOf(t, nil, nil, [2]string{"ppt/presentation.xml", strings.Repeat("<a>", docMaxDepth+5)}), errDrawnBig},
		"a broken main part": {pvDeckOf(t, nil, nil, [2]string{"ppt/presentation.xml", "<p:presentation <"}), errDeckNot},
	} {
		if _, _, err := pptxDrawn(context.Background(), c.data, name); err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
