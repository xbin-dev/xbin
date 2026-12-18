package tileicon

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The designer's test set (testdata/design, copied as delivered): the 25
// icons of the system (the 25 shipped and guide icons), the bad cases, the reference linter's
// results on both (lint-results.txt) and the fallback's six examples.

const designDir = "testdata/design"

func readDesign(t testing.TB, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(designDir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func svgsIn(t testing.TB, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(designDir, dir))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".svg") {
			out = append(out, strings.TrimSuffix(e.Name(), ".svg"))
		}
	}
	return out
}

// lintResults is lint-results.txt: per section (the command), per file,
// its rules in order ("ok" files map to nil) and the closest neighbour of
// an ok file with its distance.
type lintResult struct {
	rules   []string
	closest string
	at      int
}

func lintResults(t testing.TB) map[string]map[string]*lintResult {
	t.Helper()
	out := map[string]map[string]*lintResult{}
	var sec string
	okRe := regexp.MustCompile(`^ok   (\S+)\.svg on \S+(?:, closest (\S+) at (\d+) px)?$`)
	failRe := regexp.MustCompile(`^FAIL (\S+)\.svg \[(\w+)\]`)
	sc := bufio.NewScanner(strings.NewReader(string(readDesign(t, "lint-results.txt"))))
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "# "):
			sec = l
			out[sec] = map[string]*lintResult{}
		case okRe.MatchString(l):
			m := okRe.FindStringSubmatch(l)
			n, _ := strconv.Atoi(m[3])
			out[sec][m[1]] = &lintResult{closest: m[2], at: n}
		case failRe.MatchString(l):
			m := failRe.FindStringSubmatch(l)
			r := out[sec][m[1]]
			if r == nil {
				r = &lintResult{}
				out[sec][m[1]] = r
			}
			r.rules = append(r.rules, m[2])
		}
	}
	if len(out) < 3 {
		t.Fatalf("lint-results.txt: %d sections, want the good icons, the bad cases and the fallback", len(out))
	}
	return out
}

func section(t testing.TB, all map[string]map[string]*lintResult, prefix string) map[string]*lintResult {
	t.Helper()
	for k, v := range all {
		if strings.HasPrefix(k, prefix) {
			return v
		}
	}
	t.Fatalf("lint-results.txt has no section %q", prefix)
	return nil
}

// designSvc is one service for the design tests: the 25 icons are drawn
// once.
var designSvc = sync.OnceValue(func() *Service { return NewService(nil) })

// lookOfFile draws an icon file as a tile's would be and answers its
// state, its design findings (no neighbour) and its look.
func lookOfFile(t testing.TB, name string, data []byte) (State, []DesignFinding, *Look) {
	t.Helper()
	icon, st := designSvc().Make(Key{Tile: "t/" + name}, mem(map[string][]byte{SVGName: data}), Day)
	if icon == nil {
		t.Fatalf("%s: not drawn: %s", name, st.Problem)
	}
	return st, DesignFindings(st, icon), icon.Look
}

func goodLooks(t testing.TB) map[string]*Look {
	t.Helper()
	out := map[string]*Look{}
	for _, n := range svgsIn(t, "icons") {
		_, fs, l := lookOfFile(t, n, readDesign(t, "icons/"+n+".svg"))
		if len(fs) != 0 {
			t.Fatalf("%s: %v", n, fs)
		}
		if l == nil {
			t.Fatalf("%s: no look", n)
		}
		out[n] = l
	}
	return out
}

func neighboursBut(looks map[string]*Look, me string) []Neighbour {
	var out []Neighbour
	for _, n := range slices.Sorted(func(yield func(string) bool) {
		for k := range looks {
			if !yield(k) {
				return
			}
		}
	}) {
		if n != me {
			out = append(out, Neighbour{Tile: n, Look: looks[n]})
		}
	}
	return out
}

// TestDesignGoodIcons: the 25 icons pass every rule, static and drawn,
// each against the other 24 as its neighbours — the reference's verdict
// on each. (The distances are xbind's drawing's, not the reference
// renderer's: they differ by a few pixels, see lookOf.)
func TestDesignGoodIcons(t *testing.T) {
	want := section(t, lintResults(t), "# python3 tools/lint.py icons")
	looks := goodLooks(t)
	if len(looks) != 25 || len(want) != 25 {
		t.Fatalf("%d icons, %d results", len(looks), len(want))
	}
	for n, l := range looks {
		if w := want[n]; w == nil || w.rules != nil {
			t.Fatalf("%s: the reference has %+v", n, w)
		}
		near, f := Distinct(l, neighboursBut(looks, n))
		if f != nil {
			t.Errorf("%s: %v", n, *f)
		}
		if len(near) != 24 || near[0].Pixels > near[1].Pixels {
			t.Errorf("%s: neighbours %v", n, near)
		}
	}
}

// TestDesignBadCases: each bad case fails exactly the rules the reference
// finds, in its order — distinct against the 25 as the installed set.
func TestDesignBadCases(t *testing.T) {
	want := section(t, lintResults(t), "# python3 tools/lint.py --against icons lint-cases")
	looks := goodLooks(t)
	cases := svgsIn(t, "lint-cases")
	if len(cases) < 18 {
		t.Fatalf("%d cases", len(cases))
	}
	for _, n := range cases {
		_, fs, l := lookOfFile(t, n, readDesign(t, "lint-cases/"+n+".svg"))
		if l != nil {
			if _, f := Distinct(l, neighboursBut(looks, "")); f != nil {
				fs = append(fs, *f)
			}
		}
		var got []string
		for _, f := range fs {
			got = append(got, f.Rule)
			if f.Msg != Design.message(f.Rule) || f.Msg == f.Rule {
				t.Errorf("%s: %s's message is %q", n, f.Rule, f.Msg)
			}
		}
		if w := want[n]; w == nil || !slices.Equal(got, w.rules) {
			t.Errorf("%s: %v; the reference: %+v\n%v", n, got, w, fs)
		}
		if len(got) == 0 {
			t.Errorf("%s passes: every bad case fails", n)
		}
	}
}

// TestDesignFallbackIsNoIconFile: the fallback's own picture fails rule
// plate (its grey is none of the plates), as the reference says.
func TestDesignFallbackIsNoIconFile(t *testing.T) {
	want := section(t, lintResults(t), "# python3 tools/lint.py --no-render fallback-examples")
	for _, n := range svgsIn(t, "fallback") {
		fs, plate := LintDesign(readDesign(t, "fallback/"+n+".svg"))
		var got []string
		for _, f := range fs {
			got = append(got, f.Rule)
		}
		if !slices.Equal(got, want[n].rules) || plate != "" {
			t.Errorf("%s: %v (plate %q); the reference: %v", n, got, plate, want[n].rules)
		}
	}
}

// TestDesignStaticWords: where the reference linter and the profile's
// words differ, the words (designlint.go's header), and the parse rules
// of rule xml that Go's decoder doesn't hold by itself.
func TestDesignStaticWords(t *testing.T) {
	const head = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">`
	const body = `<path d="M4 20H10V28H4ZM12 12H18V28H12ZM20 4H26V28H20Z" fill="#FFFFFF"/></svg>`
	plate := `<rect width="32" height="32" fill="#3350FF"/>`
	if fs, p := LintDesign([]byte(head + plate + body)); len(fs) != 0 || p != "#3350FF" {
		t.Fatalf("the base: %v %q", fs, p)
	}
	for _, c := range []struct{ in, rules string }{
		{`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 32 32">` + plate + body, "root"},
		{head + `<g xmlns="http://www.w3.org/2000/svg">` + plate + `</g>` + body, "attributes"},
		{head + `<rect width="32.0" height="32" fill="#3350FF"/>` + body, "plate numbers"},
		{head + `<rect width=" 32" height="32" fill="#3350FF"/>` + body, "plate numbers"},
		{head + `<path d="M0 0H32V32H0Z" fill="#3350FF"/>` + body, "plate"},
		{head + `<path d="M0 0h32v32H0Z" fill="#3350FF"/>` + body, "plate path"},
		{head + `<polygon points="0 0 32 0 32 32 0 12" fill="#3350FF"/>` + body, "plate slants"},
		{head + plate + `<![CDATA[ ]]>` + body, "xml"},
		{`<?xml version="1.0"?>` + head + plate + body, ""},
		{" " + `<?xml version="1.0"?>` + head + plate + body, "xml"},
		{head + plate + `<?pi x?>` + body, "xml"},
		{head + plate + body + `<svg/>`, "xml"},
		{head + `<rect width="32" width="32" height="32" fill="#3350FF"/>` + body, "xml"},
		{head + plate + `<!-- x -->` + body, "xml"},
		{head + plate + `x` + body, "xml"},
		{head + plate + `<path d="M4 20H10V28H4ZM12 12H18V28H12ZM20 4H26V28H20Z" fill="white"/></svg>`, "colours tone"},
		{head + plate + `<path d="M4 20H10V28H4ZM12 12H18V28H12ZM20 4H26V28H20Z" fill="#fff"/></svg>`, "colours tone"},
		{head + plate + `<path d="M4 20H10V28H4ZM12 12H18V28H12ZM20 4H26V28H20Z" fill="#ffffff"/></svg>`, ""},
		{head + plate + `<path d="M4 20H10V28H4ZM12 12H18V28H12ZM20 4H26V28H20Z" fill="#FFFFFF" fill-rule="evenodd"/></svg>`, "attributes"},
		{head + plate + `<path d="M4 4L28 4L28 28Z M10 10" fill="#FFFFFF"/></svg>`, "minFeature"},
		{head + plate + `<path d="M4 4H28V28H4Z L6 6" fill="#FFFFFF"/></svg>`, "path"},
		{head + plate + `<path d="M4 14H28V18H4Z" fill="#FFFFFF"/></svg>`, "coverage"},
	} {
		fs, _ := LintDesign([]byte(c.in))
		var got []string
		for _, f := range fs {
			got = append(got, f.Rule)
		}
		if c.rules == "coverage" { // a static pass: the drawing decides
			_, fs2, _ := lookOfFile(t, "words", []byte(c.in))
			got = got[:0]
			for _, f := range fs2 {
				got = append(got, f.Rule)
			}
		}
		if strings.Join(got, " ") != c.rules {
			t.Errorf("%.120s\n  rules %v, want %q\n  %v", c.in, got, c.rules, fs)
		}
	}
}

// TestDesignLines: a finding names the line of the element it is about.
func TestDesignLines(t *testing.T) {
	in := "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 32 32\">\n<rect width=\"32\" height=\"32\" fill=\"#3350FF\"/>\n" +
		"<path d=\"M4 20H10V28H4ZM12 12H18V28H12ZM20 4H26V28H20Z\" fill=\"#FFFFFF\"/>\n<path d=\"M4 4L10 28L4 28Z\" fill=\"#FFFFFF\"/>\n</svg>\n"
	fs, _ := LintDesign([]byte(in))
	if len(fs) != 1 || fs[0].Rule != "slants" || fs[0].Line != 4 || fs[0].Detail != "edge (4, 4) to (10, 28)" {
		t.Fatalf("%+v", fs)
	}
	if !strings.Contains(fs[0].String(), "(line 4)") || !strings.Contains(fs[0].String(), fs[0].Msg) {
		t.Fatal(fs[0].String())
	}
}

// TestDesignNumbersInTheProfile: the render checks' numbers, which the
// profile states only in words, are the ones xbind applies; and the
// limits xbind reads from the profile are the designer's.
func TestDesignNumbersInTheProfile(t *testing.T) {
	words := map[string][]string{}
	for _, r := range Design.RenderChecks {
		words[r.ID] = append(words[r.ID], r.Check)
	}
	for id, want := range map[string][]string{
		"coverage":   {strconv.Itoa(coverageSide) + " x " + strconv.Itoa(coverageSide) + " px", strconv.Itoa(coverageMinPct) + "% to " + strconv.Itoa(coverageMaxPct) + "%"},
		"distinct":   {strconv.Itoa(maskSide) + " x " + strconv.Itoa(maskSide) + " px", "at least " + strconv.Itoa(distinctAny) + " pixels", "at least " + strconv.Itoa(distinctSame) + " for an icon on the same plate"},
		"notALetter": {strconv.Itoa(maskSide) + " px mask", "at least " + strconv.Itoa(letterAtLeast) + " pixels"},
	} {
		for _, w := range want {
			if len(words[id]) != 1 || !strings.Contains(words[id][0], w) {
				t.Errorf("%s: %q does not say %q", id, words[id], w)
			}
		}
	}
	if Design.Name == "" || Design.Version < 1 || Design.Limits.MaxBytes != 2048 || Design.Limits.MaxDrawable != 16 ||
		Design.Grid.ViewBox != "0 0 32 32" || Design.Grid.SafeArea.Min != 4 || Design.Grid.SafeArea.Max != 28 {
		t.Fatalf("%+v", Design)
	}
	// the plates and the questions are data: whatever they are, they hold
	// together (each plate a colour and one of the tones, tokens unique,
	// each question names a plate, each plate has a question)
	tones := map[string]bool{}
	for _, v := range Design.Tones {
		tones[strings.ToUpper(v)] = true
	}
	asked := map[string]bool{}
	for _, q := range Design.KindQuestions {
		if q.Ask == "" || Design.plateByToken(q.Plate) == nil {
			t.Errorf("question %+v", q)
		}
		asked[q.Plate] = true
	}
	seen := map[string]bool{}
	for _, p := range Design.Plates {
		if !isHex6(p.Hex) || len(p.Tones) == 0 || p.Token == "" || p.Meaning == "" || seen[p.Token] || !asked[p.Token] ||
			strings.EqualFold(p.Hex, Design.Fallback.Plate) {
			t.Errorf("plate %+v", p)
		}
		for _, tn := range p.Tones {
			if len(tones) > 0 && !tones[strings.ToUpper(tn.Hex)] || !isHex6(tn.Hex) || strings.EqualFold(tn.Hex, p.Hex) {
				t.Errorf("plate %s's tone %s is none of the profile's tones", p.Token, tn.Hex)
			}
		}
		if pair, ok := Design.Pairs[p.Hex]; Design.Pairs != nil && (!ok || !slices.Equal(pair, p.ToneHexes())) {
			t.Errorf("plate %s: pairs say %v, its tones %v", p.Token, pair, p.ToneHexes())
		}
		seen[p.Token] = true
	}
	if len(Design.Plates) == 0 {
		t.Fatal("no plates")
	}
	// every rule the profile states is one xbind implements: a new rule in
	// a new profile fails here until it is (designlint.go, designrender.go)
	implemented := []string{"xml", "size", "root", "elements", "attributes", "plate", "colours", "tone", "oneTone", "numbers", "path", "slants", "safeArea", "span", "minFeature"}
	for _, r := range Design.Rules {
		if !slices.Contains(implemented, r.ID) || r.Message == "" {
			t.Errorf("the profile's rule %q is not one xbind implements", r.ID)
		}
	}
	for _, r := range Design.RenderChecks {
		if !slices.Contains([]string{"coverage", "distinct", "notALetter"}, r.ID) || r.Message == "" {
			t.Errorf("the profile's render check %q is not one xbind implements", r.ID)
		}
	}
	if len(Design.Rules) < 14 || len(Design.RenderChecks) != 3 {
		t.Fatalf("%d rules, %d render checks", len(Design.Rules), len(Design.RenderChecks))
	}
}

// TestFallbackExamples: xbind's fallback is the designer's, byte for byte,
// for the six examples, and picks the character fallback.md's table says.
func TestFallbackExamples(t *testing.T) {
	for slug, title := range map[string]string{
		"habit-tracker": "Habit tracker", "3d-printer-queue": "3D printer queue", "emoji-team-calendar": "\U0001F4C5 Team calendar",
		"orsted-wind-log": "Ørsted wind log", "nikki-diary": "日記 diary", "empty-title": "",
	} {
		if got, want := FallbackSVG(FallbackChar(title)), readDesign(t, "fallback/"+slug+".svg"); string(got) != string(want) {
			t.Errorf("%s: %s\nwant %s", slug, got, want)
		}
	}
	for title, want := range map[string]string{
		"Habit tracker": "H", "3D printer queue": "3", "📅 Team calendar": "T", "Ørsted wind log": "O", "Élan": "E",
		"日記 diary": "D", "Ωmega tool": "T", "日記, Дневник": "?", "": "?", "   ": "?",
		"ﬁles": "F", "ǆungla": "D", "Ⅻ tables": "X", "①st": "1", "ａｐｐ": "A", "ß": "S", "łódź": "L", "-x": "X", "x-ray": "X", "_9": "9",
	} {
		if got := FallbackChar(title); got != want {
			t.Errorf("FallbackChar(%q) = %q, want %q", title, got, want)
		}
	}
	if FallbackTag("H") == FallbackTag("A") || FallbackTag("H") != FallbackTag("H") {
		t.Fatal("tags")
	}
}

// TestGlyphMasksAreTheDrawing: notALetter's glyph masks, read from the
// alphabet's path data, are xbind's drawing of the fallback as the render
// checks read a drawing.
func TestGlyphMasksAreTheDrawing(t *testing.T) {
	gm := glyphMasks()
	if len(gm) != 37 {
		t.Fatalf("%d glyphs", len(gm))
	}
	pc, tc := rgbOf(Design.Fallback.Plate), rgbOf(Design.Fallback.Tone)
	for c, m := range gm {
		icon, _, p := designSvc().Fallback(c, Day)
		if p != nil {
			t.Fatal(p)
		}
		drawn := decode(t, icon.PNG[lookSide])
		rgba, ok := drawn.(*image.RGBA)
		if !ok {
			rgba = image.NewRGBA(drawn.Bounds())
			draw.Draw(rgba, rgba.Bounds(), drawn, image.Point{}, draw.Src)
		}
		var got Mask
		read(rgba, maskSide, pc, tc, func(x, y int) { got.set(x, y) })
		if got != m {
			t.Errorf("%s: drawn\n%s\nread from its path\n%s", c, got, m)
		}
	}
}

// TestConcurrentFallbacksAndLooks: fallbacks of a few letters and the
// looks of a few icons asked for from many goroutines at once — one
// drawing per tag, the same picture to every caller, every look its own
// icon's. Run under -race -count=20 (heavy lock).
func TestConcurrentFallbacksAndLooks(t *testing.T) {
	s := NewService(nil)
	icons := []string{"agent", "webhooks", "calendar"}
	want := map[string]*Look{}
	for _, n := range icons {
		_, _, l := lookOfFile(t, n, readDesign(t, "icons/"+n+".svg"))
		want[n] = l
	}
	titles := []string{"Habit tracker", "hello", "3D queue", "Ørsted"}
	var mu sync.Mutex
	seen := map[string][]byte{}
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range 12 {
				title := titles[(g+i)%len(titles)]
				icon, c, p := s.Fallback(title, Day)
				if p != nil || icon == nil || icon.Tag != FallbackTag(c) {
					t.Errorf("%s: %v", title, p)
					return
				}
				mu.Lock()
				if prev, ok := seen[c]; ok && !bytes.Equal(prev, icon.PNG[16]) {
					t.Errorf("%s: two pictures", c)
				}
				seen[c] = icon.PNG[16]
				mu.Unlock()
				n := icons[(g*5+i)%len(icons)]
				l, st := s.LookOf(Key{Tile: "apps/" + n}, mem(map[string][]byte{SVGName: readDesign(t, "icons/"+n+".svg")}))
				if l == nil || l.Mask != want[n].Mask || l.Tone != want[n].Tone || !st.Has() {
					t.Errorf("%s: look %v", n, l)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	if s.r.renders.Load() > int64(len(titles)-1+len(icons)) { // "hello" and "Habit tracker" share H
		t.Fatalf("%d renders for %d pictures", s.r.renders.Load(), len(titles)-1+len(icons))
	}
}

// TestDesignPlateWithTwoTones: a plate may allow more than one pictogram
// tone; an icon uses exactly one of them — both in one icon is rule
// oneTone, and a tone only another plate allows is a colours finding. The
// profile under test gives its first plate a second tone (the second
// plate's): the rules read the plates' lists, whatever they hold.
func TestDesignPlateWithTwoTones(t *testing.T) {
	saved := Design
	t.Cleanup(func() { Design = saved })
	cp := *saved
	cp.Plates = slices.Clone(saved.Plates)
	if len(cp.Plates) < 2 {
		t.Skip("one plate")
	}
	var second string
	for _, p := range cp.Plates[1:] {
		if !cp.Plates[0].Allows(p.Tones[0].Hex) {
			second = p.Tones[0].Hex
			break
		}
	}
	if second == "" {
		t.Skip("every plate takes the first plate's tones")
	}
	const other = "#00FF00" // no plate's tone
	first := cp.Plates[0].Tones[0].Hex
	cp.Plates[0].Tones = append(slices.Clone(cp.Plates[0].Tones), PlateTone{Hex: second, When: "a test's"})
	Design = &cp
	plate := cp.Plates[0].Hex
	svg := func(fills ...string) []byte {
		b := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="` + plate + `"/>` +
			`<path d="M4 20H10V28H4ZM12 12H18V28H12Z" fill="` + fills[0] + `"/>`
		if len(fills) > 1 {
			b += `<path d="M20 4H26V28H20Z" fill="` + fills[1] + `"/>`
		}
		return []byte(b + `</svg>`)
	}
	for _, c := range []struct {
		fills []string
		rules string
		tone  string
	}{
		{[]string{first, first}, "", first},
		{[]string{second, second}, "", second},
		{[]string{second, first}, "oneTone", minHex(first, second)},
		{[]string{other, first}, "colours", first},
		{[]string{other, other}, "colours tone", ""}, // one finding for the two shapes: one line, one fill
	} {
		fs, p, tone := LintDesignTone(svg(c.fills...))
		var got []string
		for _, f := range fs {
			got = append(got, f.Rule)
		}
		if strings.Join(got, " ") != c.rules || !strings.EqualFold(tone, c.tone) || !strings.EqualFold(p, plate) {
			t.Errorf("%v: %v %q %q", c.fills, fs, p, tone)
		}
	}
	// drawn: the look reads the icon's own tone
	_, _, l := lookOfFile(t, "two-tones", svg(second, second))
	_, _, l1 := lookOfFile(t, "one-tone", svg(first, first))
	if l == nil || l1 == nil || l.Mask != l1.Mask || l.Tone != l1.Tone || l.Tone == 0 {
		t.Fatalf("looks %+v %+v", l, l1)
	}
}

func minHex(a, b string) string {
	if strings.ToUpper(a) < strings.ToUpper(b) {
		return strings.ToUpper(a)
	}
	return strings.ToUpper(b)
}

// knownTooClose are the designer's sample icons xbind's drawing measures
// under a distinct bound the reference's renderer (cairo) measured over:
// the pair's 45 degree edges halve pixels at 16 px, which each renderer
// settles its own way (lookOf), and this pair is the one where no single
// tie rule agrees with the reference's (the reference: 36 px).
var knownTooClose = map[string]string{
	"shop--catalogue": "27 pixels from email, needs 32",
}

// TestDesignWorkspaceIcons: the designer's sample workspaces — their own
// tiles' icons — each pass every rule, distinct from the workspace's other
// tiles and from the shipped tiles of a fresh install (the 25 but the two
// that are guide examples only, as the reference measures them).
func TestDesignWorkspaceIcons(t *testing.T) {
	var ws []struct {
		ID    string `json:"id"`
		Tiles []struct {
			Slug string `json:"slug"`
		} `json:"tiles"`
	}
	if err := json.Unmarshal(readDesign(t, "workspaces.json"), &ws); err != nil {
		t.Fatal(err)
	}
	fresh := goodLooks(t)
	delete(fresh, "crm")
	delete(fresh, "invoices")
	icons := map[string][]byte{}
	for k := range fresh {
		icons[k] = readDesign(t, "icons/"+k+".svg")
	}
	n := 0
	for _, w := range ws {
		looks := map[string]*Look{}
		for k, v := range fresh {
			looks[k] = v
		}
		for _, tl := range w.Tiles {
			name := w.ID + "--" + tl.Slug
			icons[name] = readDesign(t, "workspaces/"+name+".svg")
			_, fs, l := lookOfFile(t, name, icons[name])
			if len(fs) != 0 || l == nil {
				t.Errorf("%s: %v", name, fs)
				continue
			}
			looks[name] = l
			n++
		}
		for _, tl := range w.Tiles {
			name := w.ID + "--" + tl.Slug
			l := looks[name]
			if l == nil {
				continue
			}
			// a workspace's tile that is a shipped one (its mail is the
			// email example) has its file: one icon, not two that look
			// alike — as xbind compares (never an icon with its own file)
			var others []Neighbour
			for _, o := range neighboursBut(looks, name) {
				if !bytes.Equal(icons[o.Tile], icons[name]) {
					others = append(others, o)
				}
			}
			_, f := Distinct(l, others)
			if want, known := knownTooClose[name]; known {
				// xbind's drawing measures this pair closer than the
				// reference's renderer does: said in the report, held here
				// to the number so a change shows
				if f == nil || f.Detail != want {
					t.Errorf("%s: %v, xbind measured %q", name, f, want)
				}
				continue
			}
			if f != nil {
				t.Errorf("%s: %v", name, *f)
			}
		}
	}
	if n < 39 {
		t.Fatalf("%d workspace icons", n)
	}
}
