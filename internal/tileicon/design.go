package tileicon

// design.go — the design system's profile, "Section plates" (D369,
// docs/tile-icons.md): the designer's profile.json and alphabet.json,
// embedded as written, are the one source of truth — the linter below
// reads its limits, plates, elements and messages from them, and the
// docs' tables are tested against them.
//
// Safety refuses; design advises. Nothing here ever refuses an icon: an
// icon outside the system (someone's own logo, a PNG of any picture) is
// still drawn and shown. Its findings are what bx icon and
// /tile-icon/check report, so whoever makes an icon can loop until it is
// clean.
//
// The static rules (designlint.go) read the SVG without drawing it; the
// render checks (designrender.go) read xbind's own drawing of it, the PNGs
// it serves.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed profile.json
var profileJSON []byte

//go:embed alphabet.json
var alphabetJSON []byte

// Plate is one of the profile's plates: its colour, the tones its
// pictogram may be drawn in (one per icon), and what it says of a tile.
// The plates, their names, meanings and tones and the questions that
// choose one are the profile's data alone: nothing else in xbind or its
// docs names them (the docs' tables are generated from it:
// TestIconDocsFromProfile).
type Plate struct {
	Token   string `json:"token"`
	Name    string `json:"name,omitempty"`
	Hex     string `json:"hex"`
	Kind    string `json:"kind,omitempty"`
	Meaning string `json:"meaning"`
	// Tones are the pictogram tones the plate allows, the first its usual
	// one: a plate may allow more than one, and an icon uses exactly one
	// of them.
	Tones []PlateTone `json:"tones"`
}

// PlateTone is a tone a plate allows, and when a tile takes it (a plate
// with more than one: which is a design question its guide answers).
type PlateTone struct {
	Token string `json:"token,omitempty"`
	Hex   string `json:"hex"`
	When  string `json:"when,omitempty"`
}

// UnmarshalJSON reads a plate whose tones are given as "tone" (one hex),
// or "tones" (hexes, or {hex, when} objects).
func (p *Plate) UnmarshalJSON(b []byte) error {
	type plain Plate
	var raw struct {
		plain
		Tone  string            `json:"tone"`
		Tones []json.RawMessage `json:"tones"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*p = Plate(raw.plain)
	p.Tones = nil
	if raw.Tone != "" {
		p.Tones = append(p.Tones, PlateTone{Hex: raw.Tone})
	}
	for _, t := range raw.Tones {
		var hex string
		if json.Unmarshal(t, &hex) == nil {
			p.Tones = append(p.Tones, PlateTone{Hex: hex})
			continue
		}
		var o struct {
			Token string `json:"token"`
			Hex   string `json:"hex"`
			When  string `json:"when"`
			Use   string `json:"use"`
		}
		if err := json.Unmarshal(t, &o); err != nil {
			return fmt.Errorf("plate %s: a tone is neither a hex nor {hex, when}: %w", p.Token, err)
		}
		p.Tones = append(p.Tones, PlateTone{Token: o.Token, Hex: o.Hex, When: orWords(o.When, o.Use)})
	}
	return nil
}

func orWords(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Allows reports whether hex is one of the plate's tones.
func (p *Plate) Allows(hex string) bool {
	for _, t := range p.Tones {
		if strings.EqualFold(t.Hex, hex) {
			return true
		}
	}
	return false
}

// ToneHexes are the plate's tones' hexes.
func (p *Plate) ToneHexes() []string {
	var out []string
	for _, t := range p.Tones {
		out = append(out, t.Hex)
	}
	return out
}

// DesignRule is one rule of the profile: what is checked and the one
// sentence that says what to change.
type DesignRule struct {
	ID      string `json:"id"`
	Check   string `json:"check"`
	Message string `json:"message"`
}

// DesignProfile is profile.json.
type DesignProfile struct {
	Name      string `json:"name"`
	Version   int    `json:"version"`
	AppliesTo string `json:"appliesTo"`
	Grid      struct {
		ViewBox  string `json:"viewBox"`
		Size     int    `json:"size"`
		Unit     string `json:"unit"`
		SafeArea struct {
			Min int `json:"min"`
			Max int `json:"max"`
		} `json:"safeArea"`
		Numbers    string `json:"numbers"`
		MinTone    int    `json:"minTone"`
		MinCounter int    `json:"minCounter"`
		Slopes     string `json:"slopes"`
	} `json:"grid"`
	Plates []Plate `json:"plates"`
	// Tones names the tones (a profile may name them on its plates'
	// tones instead); Pairs is each plate's hex → its tones' hexes, when
	// the profile states it (it must agree with the plates').
	Tones         map[string]string   `json:"tones"`
	Pairs         map[string][]string `json:"pairs"`
	KindQuestions []struct {
		Ask   string `json:"ask"`
		Plate string `json:"plate"`
	} `json:"kindQuestions"`
	// ToneQuestions decide the tone on a plate that allows more than one.
	ToneQuestions []struct {
		Plate string `json:"plate"`
		Ask   string `json:"ask"`
		Yes   string `json:"yes"`
		No    string `json:"no"`
	} `json:"toneQuestions"`
	Fallback struct {
		Plate    string `json:"plate"`
		Tone     string `json:"tone"`
		Alphabet string `json:"alphabet"`
		Note     string `json:"note"`
	} `json:"fallback"`
	Elements           map[string][]string `json:"elements"`
	Drawable           []string            `json:"drawable"`
	GeometryAttributes []string            `json:"geometryAttributes"`
	Limits             struct {
		MaxBytes    int `json:"maxBytes"`
		MaxDrawable int `json:"maxDrawable"`
	} `json:"limits"`
	Definitions  map[string]string `json:"definitions"`
	Rules        []DesignRule      `json:"rules"`
	RenderChecks []DesignRule      `json:"renderChecks"`
}

// Alphabet is alphabet.json: the fallback's glyphs, already placed on the
// grid, as path data.
type Alphabet struct {
	Grid     string            `json:"grid"`
	Plate    string            `json:"plate"`
	Tone     string            `json:"tone"`
	PathData string            `json:"pathData"`
	Glyphs   map[string]string `json:"glyphs"`
}

// The render checks' numbers. They are in the profile's words only
// (renderChecks[].check); TestDesignNumbersInTheProfile holds these to
// those words.
const (
	coverageSide   = 32 // coverage is read at 32 px
	maskSide       = 16 // distinct and notALetter at 16 px
	coverageMinPct = 15 // tone pixels, % of the plate, at least
	coverageMaxPct = 55 // and at most
	distinctAny    = 32 // pixels that differ from any other icon
	distinctSame   = 40 // from one on the same plate
	letterAtLeast  = 32 // from every glyph of the fallback's alphabet
)

// Design is the profile every icon.svg is advised by; DesignAlphabet the
// fallback's glyphs.
var (
	Design         = mustDesign()
	DesignAlphabet = mustAlphabet()
)

func mustDesign() *DesignProfile {
	var p DesignProfile
	if err := json.Unmarshal(profileJSON, &p); err != nil {
		panic("tileicon: profile.json: " + err.Error())
	}
	return &p
}

func mustAlphabet() *Alphabet {
	var a Alphabet
	if err := json.Unmarshal(alphabetJSON, &a); err != nil {
		panic("tileicon: alphabet.json: " + err.Error())
	}
	return &a
}

// PlateOf is the plate whose hex is hex (any case), or nil.
func (p *DesignProfile) PlateOf(hex string) *Plate {
	for i := range p.Plates {
		if strings.EqualFold(p.Plates[i].Hex, hex) {
			return &p.Plates[i]
		}
	}
	return nil
}

// plateByToken is the plate named token, or nil.
func (p *DesignProfile) plateByToken(token string) *Plate {
	for i := range p.Plates {
		if p.Plates[i].Token == token {
			return &p.Plates[i]
		}
	}
	return nil
}

// message is the profile's sentence for a rule or render check.
func (p *DesignProfile) message(id string) string {
	for _, rs := range [][]DesignRule{p.Rules, p.RenderChecks} {
		for _, r := range rs {
			if r.ID == id {
				return r.Message
			}
		}
	}
	return id
}

// DesignFinding is one thing the profile says about an icon: the rule, the
// profile's sentence on what to change, what was found and where.
type DesignFinding struct {
	Rule   string `json:"rule"`
	Line   int    `json:"line,omitempty"`
	Detail string `json:"detail,omitempty"`
	Msg    string `json:"message"`
}

func designFinding(rule string, line int, format string, a ...any) DesignFinding {
	return DesignFinding{Rule: rule, Line: line, Detail: fmt.Sprintf(format, a...), Msg: Design.message(rule)}
}
