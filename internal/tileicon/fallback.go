package tileicon

// fallback.go — the picture of a tile with no icon (D369, the designer's
// fallback.md, ported from its reference fallback.py): a concrete-grey
// plate with one white block capital, the first word-initial Latin letter
// or digit of the tile's title, or "?" when there is none. It is a pure
// function of the title: no file of the tile is read for it, and its tag
// is the character's and the profile's, so a new title is a new tag and
// every tile titled alike shares one picture.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"unicode"
)

// foldRun is a run of fallback_fold.go's table.
type foldRun struct {
	lo, hi rune
	base   byte
	step   byte
}

// foldBase is the character r shows when it starts a word: A to Z or 0
// to 9, or 0 for one that shows nothing.
func foldBase(r rune) byte {
	i := sort.Search(len(foldRuns), func(i int) bool { return foldRuns[i].hi >= r })
	if i == len(foldRuns) || foldRuns[i].lo > r {
		return 0
	}
	f := foldRuns[i]
	return f.base + f.step*byte(r-f.lo)
}

// FallbackChar is the one character the fallback shows for title: the
// first character that starts a word (the title's first, or one after a
// character that is neither a letter nor a digit) and whose base is A to
// Z or 0 to 9; "?" when there is none.
func FallbackChar(title string) string {
	prevAlnum := false
	for _, r := range title {
		if b := foldBase(r); !prevAlnum && b != 0 {
			return string(rune(b))
		}
		prevAlnum = unicode.IsLetter(r) || unicode.IsNumber(r)
	}
	return "?"
}

// FallbackSVG is the fallback's file for the character c (one of
// alphabet.json's glyphs; anything else draws "?").
func FallbackSVG(c string) []byte {
	d, ok := DesignAlphabet.Glyphs[c]
	if !ok {
		d = DesignAlphabet.Glyphs["?"]
	}
	return fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">`+
		`<rect width="32" height="32" fill="%s"/><path d="%s" fill="%s"/></svg>`+"\n",
		Design.Fallback.Plate, d, Design.Fallback.Tone)
}

// FallbackTag is the tag of the fallback for the character c: how xbind
// makes icons, the profile's name and version, and the character.
func FallbackTag(c string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00fallback\x00%s\x00%d\x00%s", pipeline, moduleSum[:min(len(moduleSum), 64)], Design.Name, Design.Version, c)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// FallbackName is what an Icon made for a fallback says its file is.
const FallbackName = "fallback"

// Fallback is the fallback for title on ground, made through the same
// pipeline and cache as a tile's own icon (it is drawn once per character
// however many tiles share it), and the character it shows.
func (s *Service) Fallback(title string, ground Ground) (*Icon, string, *Problem) {
	c := FallbackChar(title)
	icon, p := s.makeOnce(FallbackTag(c), ground, SVGName, FallbackSVG(c))
	return icon, c, p
}
