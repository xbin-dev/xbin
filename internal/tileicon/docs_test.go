package tileicon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"
)

// The icon docs a builder and a coding agent read — docs/tile-icons.md (the
// guide) and docs/tile-icon-brief.md (what a building agent hands the
// sub-agent that draws an icon) — are generated from docs/*.tmpl here and
// the embedded profile: the plates, their colours and meanings, the
// questions that choose one, the numbers, and the worked examples' files
// (the shipped icons) are the profile's and the tiles' own, never typed
// into the docs. Replacing the profile (or a shipped icon) and running
//
//	UPDATE_ICON_DOCS=1 go test ./internal/tileicon -run TestIconDocsFromProfile
//
// replaces them in the docs; without it the test fails on any drift.

type docPlate struct {
	Token, Name, Hex, Meaning string
	// Tone and ToneName: its one tone, or for an example the icon's own;
	// Tones the guide's words for all of them ("paper `#FFFFFF`", and for
	// a plate with several each one's "when"); ToneHexes the brief's.
	Tone, ToneName, Tones, ToneHexes string
	Label                            string // the plate's token, and its name when it has another
	Kind, Lands                      string // what it says, and what lands on it (its meaning, with the categories' examples)
	ToneList                         []PlateTone
	ToneWhen                         string // an example's: when its plate takes the tone it has
	ToneBrief                        string // the brief's: each tone's hex, and its "when" for a plate with several
	N                                int    // the question that gives it
	Ask                              string // that question
}

type docExample struct {
	Title, Steps, SVG string
	Plate             docPlate
}

// the worked examples: shipped tiles, what they are, and how the
// pictogram is drawn — words that hold whatever the plate's colour is
var docExamples = []struct{ dir, title, steps string }{
	{"builtin-tiles/webhooks", "Webhooks: public URLs that outside services POST to, routed to agents", `2. The thing: a hook, the one outsiders hang their requests on. A hook is tall and open, with its weight at
   the bottom.
3. An eye on top (a circle with a plate-coloured circle cut in it), a shank, a U-shaped bowl with 45 degree
   corners and a barbed point, opening to the right so it does not read as the letter J.`},
	{"builtin-tiles/egress-approver", "Egress approver: an outbound firewall where a person approves each new destination", `2. The thing: a shield with an arrow pointing out. Wide at the top, pointed at the bottom.
3. One polygon for the shield (45 degree sides to the point), the arrow cut in the plate colour.`},
	{"builtin-tiles/s3-archiver", "Backups: copies of every tile's data in object storage", `2. The thing: an archive box, its lid, body and handle slot.`},
	{"builtin-tiles/sandbox-terminal", "Sandbox terminal: terminals onto coding sandboxes", `2. The thing: the prompt, a chevron and a cursor bar. A wedge on the left and a bar on the right.
3. The chevron is one polygon whose arms are 6 units across at 45 degrees; the bar sits on the baseline.`},
	{"testdata:invoices", "Invoices: bills sent to customers", `2. The thing: a receipt, tall and narrow with a torn sawtooth foot and three line items cut in the plate
   colour.`},
}

// briefExample is the brief's example: a backup tile, the shipped archiver.
const briefExample = "builtin-tiles/s3-archiver"

func toneName(hex string) string {
	for _, p := range Design.Plates {
		for _, t := range p.Tones {
			if t.Token != "" && strings.EqualFold(t.Hex, hex) {
				return t.Token
			}
		}
	}
	for name, v := range Design.Tones {
		if strings.EqualFold(v, hex) {
			return name
		}
	}
	return hex
}

func docPlateOf(p *Plate) docPlate {
	d := docPlate{Token: p.Token, Name: orWords(p.Name, p.Token), Hex: p.Hex, Meaning: p.Meaning, Tone: p.Tones[0].Hex, ToneName: toneName(p.Tones[0].Hex),
		ToneHexes: strings.Join(p.ToneHexes(), " or ")}
	var words []string
	for _, tn := range p.Tones {
		w := toneName(tn.Hex) + " `" + tn.Hex + "`"
		if tn.When != "" && len(p.Tones) > 1 {
			w += " when " + tn.When
		}
		words = append(words, w)
	}
	d.Tones = strings.Join(words, ", or ")
	d.Kind, d.Lands, d.ToneList = p.Kind, p.Meaning, p.Tones
	if c := docCategories(); c != nil {
		for _, cp := range c.Plates {
			if cp.Token == p.Token && len(cp.Examples) > 0 {
				d.Lands = p.Meaning + ". For example: " + strings.Join(cp.Examples, ", ")
			}
			if cp.Token == p.Token && cp.Subject != "" {
				d.Kind = cp.Subject
			}
		}
	}
	d.Label = p.Token
	if p.Name != "" && !strings.EqualFold(p.Name, p.Token) {
		d.Label = p.Token + ": " + p.Name
	}
	var brief []string
	for _, tn := range p.Tones {
		w := tn.Hex
		if tn.When != "" && len(p.Tones) > 1 {
			w += " (" + tn.When + ")"
		}
		brief = append(brief, w)
	}
	d.ToneBrief = strings.Join(brief, " or ")
	if len(p.Tones) > 1 {
		var ws []string
		for _, tn := range p.Tones {
			ws = append(ws, "a "+toneName(tn.Hex)+" `"+tn.Hex+"` pictogram if "+tn.When)
		}
		d.ToneBrief = "with " + strings.Join(ws, ", or ")
	}
	for i, q := range Design.KindQuestions {
		if q.Plate == p.Token && d.N == 0 {
			d.N, d.Ask = i+1, q.Ask
		}
	}
	return d
}

func shippedExample(t *testing.T, dir, title, steps string) docExample {
	t.Helper()
	file := filepath.Join("..", "..", dir, SVGName)
	if name, ok := strings.CutPrefix(dir, "testdata:"); ok { // an example of the designer's set that is no shipped tile
		file = filepath.Join(designDir, "icons", name+".svg")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	fs, hex, tone := LintDesignTone(b)
	p := Design.PlateOf(hex)
	if len(fs) != 0 || p == nil {
		t.Fatalf("%s: a worked example breaks the profile: %v", dir, fs)
	}
	d := docPlateOf(p)
	d.Tone, d.ToneName = tone, toneName(tone)
	for _, tn := range p.Tones {
		if len(p.Tones) > 1 && strings.EqualFold(tn.Hex, tone) {
			d.ToneWhen = tn.When
		}
	}
	return docExample{Title: title, Steps: steps, SVG: strings.TrimSpace(string(b)), Plate: d}
}

func iconDocData(t *testing.T) map[string]any {
	t.Helper()
	var plates []docPlate
	groups, order := map[string][]string{}, []string{}
	for i := range Design.Plates {
		d := docPlateOf(&Design.Plates[i])
		plates = append(plates, d)
		for _, tn := range Design.Plates[i].Tones {
			name := toneName(tn.Hex)
			if _, ok := groups[name]; !ok {
				order = append(order, name)
			}
			groups[name] = append(groups[name], d.Token)
		}
	}
	var pairs []string
	for _, tn := range order {
		pairs = append(pairs, strings.ToUpper(tn[:1])+tn[1:]+" on "+andList(groups[tn])+".")
	}
	type question struct {
		N          int
		Ask, Plate string
		P          docPlate // the plate it gives
	}
	var qs []question
	for i, q := range Design.KindQuestions {
		qs = append(qs, question{i + 1, q.Ask, q.Plate, docPlateOf(Design.plateByToken(q.Plate))})
	}
	var ex []docExample
	for _, e := range docExamples {
		ex = append(ex, shippedExample(t, e.dir, e.title, e.steps))
	}
	return map[string]any{
		"Name": Design.Name, "Version": Design.Version, "ViewBox": Design.Grid.ViewBox, "Size": Design.Grid.Size,
		"Lo": Design.Grid.SafeArea.Min, "Hi": Design.Grid.SafeArea.Max, "MinTone": Design.Grid.MinTone, "MinCounter": Design.Grid.MinCounter,
		"MaxDrawable": Design.Limits.MaxDrawable, "MaxBytes": Design.Limits.MaxBytes,
		"CoverMin": coverageMinPct, "CoverMax": coverageMaxPct, "DistinctAny": distinctAny, "DistinctSame": distinctSame,
		"FallbackPlate": Design.Fallback.Plate, "Plates": plates, "Questions": qs, "Pairs": strings.Join(pairs, " "),
		"Examples": ex, "BriefExample": shippedExample(t, briefExample, "", ""), "ToneQuestions": Design.ToneQuestions, "Rule": categoriesRule(),
		"HandBack": shippedExample(t, "testdata:invoices", "", ""), "Count": countWord(len(Design.Plates)), "QCount": countWord(len(Design.KindQuestions)),
	}
}

func andList(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// briefMaxLines: the brief is handed to a sub-agent whole, with nothing
// else; it stays short.
const briefMaxLines = 70

func TestIconDocsFromProfile(t *testing.T) {
	data := iconDocData(t)
	for _, d := range []struct{ tmpl, out string }{
		{"docs/tile-icons.md.tmpl", "../../docs/tile-icons.md"},
		{"docs/tile-icon-brief.md.tmpl", "../../docs/tile-icon-brief.md"},
	} {
		tp, err := template.New(filepath.Base(d.tmpl)).Option("missingkey=error").ParseFiles(d.tmpl)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := tp.Execute(&b, data); err != nil {
			t.Fatal(err)
		}
		got := b.Bytes()
		if os.Getenv("UPDATE_ICON_DOCS") != "" {
			if err := os.WriteFile(d.out, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		have, err := os.ReadFile(d.out)
		if err != nil || !bytes.Equal(have, got) {
			t.Errorf("%s is not what %s and the profile make (%v): run UPDATE_ICON_DOCS=1 go test ./internal/tileicon -run TestIconDocsFromProfile", d.out, d.tmpl, err)
		}
		if strings.HasSuffix(d.out, "brief.md") {
			if n := bytes.Count(got, []byte("\n")); n > briefMaxLines {
				t.Errorf("the brief is %d lines: at most %d", n, briefMaxLines)
			}
		}
	}
}

// TestIconDocsNameNoPlate: outside the generated tables and examples, no
// doc, prompt or instruction xbin ships names a plate or quotes a plate's
// meaning — they are the profile's data, and provisional.
func TestIconDocsNameNoPlate(t *testing.T) {
	var words []string
	for _, p := range Design.Plates {
		words = append(words, "**"+p.Token+"**", p.Meaning)
	}
	for _, q := range Design.KindQuestions {
		words = append(words, q.Ask)
	}
	for _, tmpl := range []string{"docs/tile-icons.md.tmpl", "docs/tile-icon-brief.md.tmpl"} {
		b, err := os.ReadFile(tmpl)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range words {
			if bytes.Contains(b, []byte(w)) {
				t.Errorf("%s types %q: take it from the profile", tmpl, w)
			}
		}
		for _, p := range Design.Plates {
			if bytes.Contains(bytes.ToLower(b), []byte(strings.ToLower(p.Hex))) {
				t.Errorf("%s types the plate colour %s: take it from the profile", tmpl, p.Hex)
			}
		}
	}
}

// iconRule is the paragraph every place a coding agent learns how to build
// a tile says, in the same words (D369; the owner: "very clear").
const iconRule = "Every tile has an icon. A tile is not finished without icon.svg at its root. When the tile has none, start with it, before you build: start a sub-agent of your own in the background, which draws while you work — hand it the text of /docs/tile-icon-brief.md, the tile's title and one line on what the tile does. Then check its work with bx icon <tile> until it exits 0, and look at the picture it writes (look-16.png). Only when you have no tool that starts a sub-agent, say so and do the brief yourself as a separate, focused step, first. A sub-agent given another job leaves the icon alone."

// plainWords is text as the rule is compared: no Markdown emphasis or code
// marks, spaces collapsed.
func plainWords(s string) string {
	s = strings.NewReplacer("`", "", "**", "").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// TestIconRuleEverywhere: the rule, word for word, in every place a coding
// agent learns how to build a tile — the docs it starts from, the
// workspace's and the templates' AGENTS.md, xbin Agent's tile prompt, the
// paragraph the workspace agent's plan adds to a new tile's brief, and the
// line xbind's door says at a session's start on a tile without an icon.
// None of them names a plate.
func TestIconRuleEverywhere(t *testing.T) {
	rule := plainWords(iconRule)
	for _, f := range []string{
		"docs/tile-icons.md", "docs/design.md", "docs/elements.md", "docs/getting-started.md",
		"workspace-template/AGENTS.md",
		"builtin-templates/starter/AGENTS.md", "builtin-templates/agent-messaging-bridge/AGENTS.md",
		"builtin-templates/coding-sandbox/AGENTS.md", "builtin-templates/scm-github/AGENTS.md",
		"builtin-templates/agent/_backend/tile_prompt.go", "builtin-templates/agent/_backend/ws_plan_slots.go",
		"internal/server/tileicon.go",
	} {
		b, err := os.ReadFile(filepath.Join("..", "..", f))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plainWords(string(b)), rule) {
			t.Errorf("%s doesn't say the icon rule in its words", f)
		}
		if strings.HasSuffix(f, "tile_prompt.go") && (!bytes.Contains(b, []byte("subagent_spawn with wait:false and the label \"icon\"")) || !bytes.Contains(b, []byte("xbin_docs")) || !bytes.Contains(b, []byte("look-16.png with read"))) {
			t.Errorf("%s doesn't say how xbin Agent spawns the icon's sub-agent", f)
		}
		if f == "docs/tile-icons.md" {
			continue // the guide's tables are generated from the profile
		}
		for _, p := range Design.Plates {
			if bytes.Contains(b, []byte("**"+p.Token+"**")) || bytes.Contains(bytes.ToLower(b), []byte(strings.ToLower(p.Hex))) {
				t.Errorf("%s names the plate %s: the plates are the profile's (docs/tile-icons.md)", f, p.Token)
			}
		}
	}
}

// categories is the designer's categories.json beside the profile, when
// there is one: the plates' subjects and examples and the one rule the
// questions need, for the docs (TestCategoriesAgreeWithProfile holds it to
// the profile, which is what xbind reads).
type categories struct {
	Plates []struct {
		Token    string      `json:"token"`
		Hex      string      `json:"hex"`
		Subject  string      `json:"subject"`
		Meaning  string      `json:"meaning"`
		Tones    []PlateTone `json:"tones"`
		Examples []string    `json:"examples"`
	} `json:"plates"`
	Rule      string `json:"rule"`
	Questions []struct {
		Ask   string `json:"ask"`
		Plate string `json:"plate"`
	} `json:"questions"`
}

func docCategories() *categories {
	b, err := os.ReadFile("categories.json")
	if err != nil {
		return nil
	}
	var c categories
	if json.Unmarshal(b, &c) != nil {
		return nil
	}
	return &c
}

func categoriesRule() string {
	if c := docCategories(); c != nil {
		return c.Rule
	}
	return ""
}

// TestCategoriesAgreeWithProfile: where the designer's categories.json is
// beside the profile, it says what the profile says — the plates, their
// colours, tones and meanings, the questions in their order — so the docs
// it adds examples to never tell another system than the linter holds.
func TestCategoriesAgreeWithProfile(t *testing.T) {
	c := docCategories()
	if c == nil {
		if _, err := os.Stat("categories.json"); err == nil {
			t.Fatal("categories.json is unreadable")
		}
		t.Skip("no categories.json beside the profile")
	}
	if len(c.Plates) != len(Design.Plates) || len(c.Questions) != len(Design.KindQuestions) {
		t.Fatalf("%d plates and %d questions; the profile: %d and %d", len(c.Plates), len(c.Questions), len(Design.Plates), len(Design.KindQuestions))
	}
	for i, cp := range c.Plates {
		p := Design.plateByToken(cp.Token)
		if p == nil || !strings.EqualFold(p.Hex, cp.Hex) || p.Meaning != cp.Meaning || len(p.Tones) != len(cp.Tones) {
			t.Errorf("plate %d %s: %+v; the profile: %+v", i, cp.Token, cp, p)
			continue
		}
		for j, tn := range cp.Tones {
			if !strings.EqualFold(tn.Hex, p.Tones[j].Hex) {
				t.Errorf("plate %s's tone %d: %s; the profile: %s", cp.Token, j, tn.Hex, p.Tones[j].Hex)
			}
		}
	}
	for i, q := range c.Questions {
		if q.Plate != Design.KindQuestions[i].Plate || q.Ask != Design.KindQuestions[i].Ask {
			t.Errorf("question %d: %+v; the profile: %+v", i+1, q, Design.KindQuestions[i])
		}
	}
}

func countWord(n int) string {
	if w := []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}; n < len(w) {
		return w[n]
	}
	return fmt.Sprint(n)
}
