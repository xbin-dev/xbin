// attach_name.go — the name a file somebody brings gets among the session
// files, where a path has plain letters alone (normReplPath). What isn't one is
// written with them: a letter without its accent, Cyrillic and Greek as they
// are usually spelled out. "październik.pdf" was "pa-dziernik.pdf", and a
// workbook named "Смета.xlsx" was "xlsx", which no list told from the next one.
package main

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

var uploadBadChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeUploadName turns a browser file name into a session-file path the
// store accepts: no directories, no spaces, a sane length.
func sanitizeUploadName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	ext := path.Ext(name)
	named := strings.IndexFunc(strings.TrimSuffix(name, ext), isWordRune) >= 0 // (".profile" is no file without a name)
	name = uploadBadChars.ReplaceAllString(plainLetters(name), "-")
	name = strings.ReplaceAll(name, "-.", ".") // "shot (1).png" → "shot-1.png", not "shot-1-.png"
	if stem := strings.TrimSuffix(name, path.Ext(name)); named && strings.Trim(stem, "-._") == "" {
		name = "file" + path.Ext(name) // (見積書.xlsx: what it is still shows)
	}
	name = strings.Trim(name, "-")
	name = strings.TrimLeft(name, ".") // no dotfiles, no "..": "...x" → "x"
	if len(name) > 100 {
		ext := path.Ext(name)
		if len(ext) > 12 {
			ext = ""
		}
		name = name[:100-len(ext)] + ext
	}
	if name == "" || name == "." {
		name = "upload"
	}
	return name
}

// spelled are the letters that plain ones stand for: each plain spelling and
// then the small letters it is for, of Latin, Cyrillic and Greek ("-": none).
const spelled = "a àáâãäåāăąǎ ae æ c çćĉċč d ðďđ e èéêëēĕėęě g ĝğġģ h ĥħ i ìíîïĩīĭįıǐ ij ĳ j ĵ k ķĸ l ĺļľŀł n ñńņňŉŋ o òóôõöøōŏőǒ oe œ r ŕŗř s śŝşšſș ss ß t ţťŧț th þ u ùúûüũūŭůűųǔ w ŵ y ýÿŷ z źżž " +
	"- ъь a а b б c ћ ch ч d д dj ђ dz џ e еэё f ф g гѓґ i ийії j ј k кќ kh х l л lj љ m м n н nj њ o о p п r р s с sh ш shch щ t т ts ц u уў v в y ы ya я ye є yu ю z зѕ zh ж " +
	"a αά ch χ d δ e εέ f φ g γ i ηιήίϊΐ k κ l λ m μ n ν o οωόώ p π ps ψ r ρ s ςσ t τ th θ v β x ξ y υύϋΰ z ζ"

var plainOf = func() map[rune]string {
	m := map[rune]string{}
	words := strings.Fields(spelled)
	for i := 0; i+1 < len(words); i += 2 {
		for _, r := range words[i+1] {
			m[r] = strings.Trim(words[i], "-")
		}
	}
	return m
}()

// plainLetters is s with its letters spelled in plain ones, as far as there
// is a way to.
func plainLetters(s string) string {
	var b strings.Builder
	for _, r := range s {
		low := unicode.ToLower(r)
		switch p, ok := plainOf[low]; {
		case r < unicode.MaxASCII:
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r): // (an accent that follows its letter, as a Mac writes them)
		case ok && low != r && p != "":
			b.WriteString(strings.ToUpper(p[:1]) + p[1:])
		case ok:
			b.WriteString(p)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
