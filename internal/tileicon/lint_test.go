package tileicon

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
)

func rules(fs []Finding, level string) []string {
	var out []string
	for _, f := range fs {
		if f.Level == level {
			out = append(out, f.Rule)
		}
	}
	return out
}

// TestSafetyProfile: what the profile every icon.svg is held to refuses,
// and that it holds nothing else (no design rule).
func TestSafetyProfile(t *testing.T) {
	ok := []string{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="#123456"/></svg>`,
		`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0,0,48,48"><!-- x --><circle r="4" fill="rebeccapurple"/></svg>`,
		"\xef\xbb\xbf" + `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-12 -12 24 24"><g><g><rect width="1" height="1" stroke="red" style="fill: #abc; stroke-width: 2"/></g></g></svg>`,
	}
	for _, s := range ok {
		if fs := Lint([]byte(s), Safety); len(rules(fs, LevelError)) != 0 {
			t.Fatalf("%.50s: %v", s, fs)
		}
	}
	for in, want := range map[string]string{
		`<svg xmlns="http://www.w3.org/2000/svg"/>`:                                                                                      "viewbox",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 20"/>`:                                                                  "viewbox",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24"/>`:                                                                     "viewbox",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0 0"/>`:                                                                    "viewbox",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 NaN NaN"/>`:                                                                "viewbox",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="10" height="20"/>`:                                           "viewbox",
		`<!DOCTYPE svg [<!ENTITY x "y">]><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">&x;</svg>`:                            "entities",
		`<!ENTITY x "y"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`:                                                     "entities",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">&nbsp;</svg>`:                                                         "xml",
		`<?xml version="1.0" encoding="ISO-8859-1"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`:                         "xml",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">` + strings.Repeat("<g/>", 4097) + `</svg>`:                           "elements",
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">` + strings.Repeat("<g>", 64) + strings.Repeat("</g>", 64) + `</svg>`: "depth",
	} {
		if got := rules(Lint([]byte(in), Safety), LevelError); !slices.Contains(got, want) {
			t.Fatalf("%.70s: errors %v, want %s", in, got, want)
		}
	}
	// depth 64 in all (the root and 63 groups) is fine
	in := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">` + strings.Repeat("<g>", 63) + strings.Repeat("</g>", 63) + `</svg>`
	if got := rules(Lint([]byte(in), Safety), LevelError); len(got) != 0 {
		t.Fatalf("depth 64: %v", got)
	}
	// the safety profile has no colour or element rule
	in = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect fill="#010203"/><rect fill="#040506"/><rect fill="#070809"/><rect fill="lime"/><script/><foreignObject/></svg>`
	if got := rules(Lint([]byte(in), Safety), LevelError); len(got) != 0 {
		t.Fatalf("safety held a design rule: %v", got)
	}
}

// TestDesignProfileHook: a profile's colour and element rules, the hook
// the design system fills.
func TestDesignProfileHook(t *testing.T) {
	p := Safety
	p.Name = "test-design"
	p.Colours = []string{"#112233", "#ffffff"}
	p.MaxColours = 2
	p.BannedElements = []string{"filter", "image"}
	in := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
<rect fill="#123" stroke="#FFFFFF"/>
<circle style="fill:#112233;stroke:red"/>
<path fill="url(#g) #00ff00"/>
<linearGradient id="g"><stop stop-color="#ffffff"/></linearGradient>
<filter id="f"/><g fill="none" stroke="currentColor"/>
</svg>`)
	fs := Lint(in, p)
	var unknown []string
	for _, f := range fs {
		if f.Rule == "colour-unknown" {
			unknown = append(unknown, f.Msg)
		}
	}
	if len(unknown) != 2 || !strings.Contains(strings.Join(unknown, ";"), "#00ff00") || !strings.Contains(strings.Join(unknown, ";"), "red") {
		t.Fatalf("unknown colours: %v", unknown)
	}
	errs := rules(fs, LevelError)
	if !slices.Contains(errs, "colour-count") || !slices.Contains(errs, "element-banned") {
		t.Fatalf("errors %v", errs)
	}
	for _, f := range fs {
		if f.Rule == "colour-unknown" && f.Line == 0 {
			t.Fatalf("a finding without its line: %+v", f)
		}
	}
	// #123 is #112233: within the profile
	if strings.Contains(strings.Join(unknown, ";"), "#112233") {
		t.Fatal("#123 wasn't normalised")
	}
}

// TestCheckSVGNotes: notes never refuse an icon.
func TestCheckSVGNotes(t *testing.T) {
	p, fs := CheckSVG(svgDoc(`<text>Hi</text><image href="x.png"/><script/><rect onclick="x()"/><use href="a.svg#b"/><style>@import "x.css";</style><foreignObject/>`))
	if p != nil {
		t.Fatal(p)
	}
	for _, r := range []string{"text", "image", "script", "external", "import", "foreign"} {
		if !hasFinding(fs, r) {
			t.Fatalf("no %s note: %v", r, fs)
		}
	}
	if got := rules(fs, LevelError); len(got) != 0 {
		t.Fatal(got)
	}
	p, _ = CheckSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	if p == nil || !strings.Contains(p.Msg, "icon.svg, line 1: the root <svg> has no viewBox") {
		t.Fatalf("%v", p)
	}
}

// TestResize: area averaging down, bilinear up, premultiplied — a red
// half and a transparent half average to half-transparent red, never to
// a darker red.
func TestResize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			if (x/8+y/8)%2 == 0 {
				src.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
			}
		}
	}
	for _, n := range Sizes {
		out := resize(src, n)
		if out.Bounds().Dx() != n {
			t.Fatal(n)
		}
		if (512/n)%16 == 0 && 512%n == 0 { // each output pixel covers whole 16 px periods of the 8 px checks: both colours equally
			c := color.NRGBAModel.Convert(out.At(n/2, n/2)).(color.NRGBA)
			if c.R < 250 || c.G != 0 || c.A < 125 || c.A > 130 {
				t.Fatalf("%d: %v", n, c)
			}
		}
	}
	up := resize(resize(src, 256), 512)
	if up.Bounds().Dx() != 512 {
		t.Fatal("up")
	}
	for i := 0; i < len(up.Pix); i += 4 {
		if up.Pix[i] > up.Pix[i+3] || up.Pix[i+1] != 0 {
			t.Fatalf("a pixel beyond its alpha: %v", up.Pix[i:i+4])
		}
	}
}

func TestSizes(t *testing.T) {
	if !slices.IsSorted(Sizes) || Sizes[0] != 16 || Sizes[len(Sizes)-1] != 512 || !SizeOK(180) || SizeOK(17) {
		t.Fatal(Sizes)
	}
}
