// sheet_text.go — what the bytes of a file say as text (D442): the XML a
// workbook is made of (sheet_read.go), and a table in a text file
// (sheet_csv.go). Many of them come from programs that never read them back.
// A strict reader stops at the first thing that isn't allowed (a control
// character, half of a letter) and what comes after it is lost, so what isn't
// allowed is left out here, or shown as U+FFFD, and the rest is read.
package main

import (
	"bufio"
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

// --- XML ---------------------------------------------------------------------------

// xmlStream passes a part's XML on as UTF-8, without the characters XML has no
// place for, whether they stand there by themselves or as a number (&#11;).
type xmlStream struct {
	in   *bufio.Reader
	out  []byte // what is left to pass on of the letter just read
	room [utf8.UTFMax]byte
}

var (
	xmlDeclRE = regexp.MustCompile(`^\x{FEFF}?\s*<\?xml\s[^>]*\?>`)
	xmlEncRE  = regexp.MustCompile(`\sencoding\s*=\s*["']([^"']+)["']`)
)

// newXMLStream finds out what r is written in: by its first bytes, or by its
// declaration, which is left out since the rest no longer is what it says.
func newXMLStream(r io.Reader) *xmlStream {
	in := bufio.NewReaderSize(r, 64<<10)
	switch head, _ := in.Peek(2); string(head) {
	case "\xFF\xFE", "<\x00":
		in = decoded(in, "utf-16le")
	case "\xFE\xFF", "\x00<":
		in = decoded(in, "utf-16be")
	}
	head, _ := in.Peek(512)
	if d := xmlDeclRE.Find(head); d != nil {
		label := ""
		if m := xmlEncRE.FindSubmatch(d); m != nil {
			label = string(m[1])
		}
		_, _ = in.Discard(len(d))
		// (what could be read until here isn't UTF-16, whatever it says of itself: .NET's string writers do)
		if e, name := charset.Lookup(label); e != nil && name != "utf-8" && name != "replacement" && !strings.HasPrefix(name, "utf-16") {
			in = decoded(in, label)
		}
	} else if bytes.HasPrefix(head, []byte("\uFEFF")) {
		_, _ = in.Discard(len("\uFEFF"))
	}
	return &xmlStream{in: in}
}

func decoded(in *bufio.Reader, label string) *bufio.Reader {
	r, err := charset.NewReaderLabel(label, in)
	if err != nil {
		return in
	}
	return bufio.NewReaderSize(r, 64<<10)
}

// ReadByte is what the XML decoder reads by.
func (x *xmlStream) ReadByte() (byte, error) {
	for len(x.out) == 0 {
		c, err := x.in.ReadByte()
		switch {
		case err != nil:
			return 0, err
		case c == '&':
			p, _ := x.in.Peek(12)
			if n := noCharacter(p); n > 0 {
				_, _ = x.in.Discard(n)
				continue
			}
			return c, nil
		case c >= ' ' && c < utf8.RuneSelf, c == '\n', c == '\t', c == '\r':
			return c, nil
		case c >= utf8.RuneSelf:
			_ = x.in.UnreadByte()
			r, _, err := x.in.ReadRune() // (U+FFFD for what is no letter)
			if err != nil {
				return 0, err
			}
			if r != 0xFFFE && r != 0xFFFF {
				x.out = utf8.AppendRune(x.room[:0], r)
			}
		}
	}
	c := x.out[0]
	x.out = x.out[1:]
	return c, nil
}

func (x *xmlStream) Read(p []byte) (n int, err error) {
	for n < len(p) {
		if p[n], err = x.ReadByte(); err != nil {
			break
		}
		n++
	}
	if n > 0 {
		return n, nil // (what went wrong is said again by the next read)
	}
	return 0, err
}

// noCharacter is how long the rest of a reference is ("#11;" after its &)
// that means a character XML has no place for; 0: it means another. p is
// what comes after the &.
func noCharacter(p []byte) int {
	end := bytes.IndexByte(p[:min(len(p), 12)], ';')
	if end < 2 || p[0] != '#' {
		return 0
	}
	digits, base := string(p[1:end]), 10
	if digits[0] == 'x' || digits[0] == 'X' {
		digits, base = digits[1:], 16
	}
	n, err := strconv.ParseUint(digits, base, 32)
	if err == nil && (n < ' ' && n != '\n' && n != '\t' && n != '\r' || n == 0xFFFE || n == 0xFFFF) {
		return end + 1
	}
	return 0
}

// xmlText is the XML of a part that is held whole, the same way: nearly
// every part is as it should be, and is taken as it stands.
func xmlText(b []byte) []byte {
	head := b[:min(len(b), 512)]
	d := xmlDeclRE.Find(head)
	m := xmlEncRE.FindSubmatch(d)
	if m == nil || strings.EqualFold(string(m[1]), "utf-8") {
		if rest := bytes.TrimPrefix(b[len(d):], []byte("\uFEFF")); allXML(rest) {
			return rest
		}
	}
	var out bytes.Buffer
	out.Grow(len(b) + bytes.MinRead)
	_, _ = out.ReadFrom(newXMLStream(bytes.NewReader(b)))
	return out.Bytes()
}

// allXML: text in UTF-8, of nothing but characters XML has a place for.
func allXML(b []byte) bool {
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c >= utf8.RuneSelf:
			r, n := utf8.DecodeRune(b[i:])
			if r == utf8.RuneError && n == 1 || r == 0xFFFE || r == 0xFFFF {
				return false
			}
			i += n - 1
		case c == '&' && noCharacter(b[i+1:]) > 0, c < ' ' && c != '\n' && c != '\t' && c != '\r':
			return false
		}
	}
	return true
}

// --- a text file ---------------------------------------------------------------------

// tableText is the content of a text file: UTF-8 or UTF-16, with their marks
// or without, or one of the two code pages Windows programs still write in
// this part of the world. A file that is UTF-8 but for some bytes stays that.
func tableText(data []byte) string {
	text, _ := tableTextOf(data)
	return text
}

// tableTextOf is tableText, and the code page where it was guessed: nothing in
// the file says which one it is, so some letters may be others.
func tableTextOf(data []byte) (text, page string) {
	switch {
	case bytes.HasPrefix(data, []byte("\uFEFF")):
		data = data[len("\uFEFF"):]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return textIn("utf-16le", data[2:]), ""
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return textIn("utf-16be", data[2:]), ""
	default:
		if order := unmarked(data); order != "" {
			return textIn(order, data), ""
		}
	}
	if utf8.Valid(data) {
		return string(data), ""
	}
	letters, broken := 0, 0
	for b := data; len(b) > 0; {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			broken++
		} else if n > 1 {
			letters++
		}
		b = b[n:]
	}
	if letters > broken {
		return strings.ToValidUTF8(string(data), "\uFFFD"), ""
	}
	page = codePage(data)
	return textIn(page, data), page
}

func textIn(label string, data []byte) string {
	e, _ := charset.Lookup(label)
	if len(data) < 1<<20 {
		out, _ := e.NewDecoder().Bytes(data)
		return string(out)
	}
	// (a large one is measured first: a text that grows as it comes takes three times its size)
	size, _ := io.Copy(io.Discard, e.NewDecoder().Reader(bytes.NewReader(data)))
	var b strings.Builder
	b.Grow(int(size))
	_, _ = io.Copy(&b, e.NewDecoder().Reader(bytes.NewReader(data)))
	return b.String()
}

// unmarked tells UTF-16 that doesn't say what it is: what stands between
// cells and ends lines has a zero beside it there, always on the same side.
func unmarked(data []byte) string {
	var little, big, none int
	for i, c := range data[:min(len(data), 16<<10)] {
		if c != ',' && c != ';' && c != '\t' && c != '\n' {
			continue
		}
		switch {
		case i%2 == 0 && i+1 < len(data) && data[i+1] == 0:
			little++
		case i%2 == 1 && data[i-1] == 0:
			big++
		default:
			none++
		}
	}
	switch {
	case little > 9*(big+none):
		return "utf-16le"
	case big > 9*(little+none):
		return "utf-16be"
	}
	return ""
}

// The letters beyond ASCII of the languages the two code pages are written
// for. The same byte is ł in one and ³ in the other, è and č, ø and ř.
var pageLetters = map[string][]string{
	"windows-1252": {"àâçèéêëîïôùûüÿæœ", "äöüßé", "áéíñóúü¿¡ªº", "áâãàçéêíóôõúü", "àèéìíîòóù", "àèéíïòóúüç", "åäöé", "æøåéäö", "ëéïöüè", "áðéíóúýþæö"},
	"windows-1250": {"ąćęłńóśźż", "áčďéěíňóřšťúůýž", "áäčďéíĺľňóôŕšťúýž", "áéíóöőúüű", "čćđšž", "ăâîşţ"},
}

// codePage tells which of the two data is written in: the one that has a
// language whose letters are the most of its letters. First count those that
// are others in each page: ü, é and ó are the same, and Müller may be on a
// Polish list. Where they leave it open the others tell (Ödön Szűcs).
func codePage(data []byte) string {
	letter := func(i int) bool { // (or a byte that is one in either page)
		if i < 0 || i >= len(data) {
			return false
		}
		c := data[i]
		return c|0x20 >= 'a' && c|0x20 <= 'z' || c >= 0xC0 || c >= 0x80 && strings.IndexByte("\x8A\x8C\x8D\x8E\x8F\x9A\x9C\x9D\x9E\x9F\xA3\xA5\xAA\xAF\xB3\xB9\xBA\xBC\xBE\xBF", c) >= 0
	}
	var found [256]int
	signs := 0
	for i, c := range data {
		if c < 0x80 || !letter(i) {
			continue
		}
		// £ ¥ ³ ¹ º ¿ stand beside figures and blanks, the letters in their places within words: but for m³, nº and ¿Qué
		before, after := letter(i-1), letter(i+1)
		if c < 0xC0 && c > 0xA0 && (!before && !after ||
			!after && (c == 0xB3 && data[i-1]|0x20 == 'm' || c == 0xBA && data[i-1]|0x20 == 'n' || i+1 < len(data) && data[i+1] >= '0' && data[i+1] <= '9') ||
			!before && c == 0xBF && data[i+1] >= 'A' && data[i+1] <= 'Z') {
			signs++
			continue
		}
		found[c]++
	}
	west := strings.Join(pageLetters["windows-1252"], "")
	score := func(page string) (tell, all int) {
		for _, letters := range pageLetters[page] {
			n, m := 0, 0
			for c, k := range found {
				l := strings.ToLower(textIn(page, []byte{byte(c)}))
				if k == 0 || !strings.Contains(letters, l) {
					continue
				}
				if m += k; textIn("windows-1250", []byte{byte(c)}) != textIn("windows-1252", []byte{byte(c)}) || !strings.Contains(west, l) { // (š and ž are in both, and in none of the western languages)
					n += k
				}
			}
			if n > tell || n == tell && m > all {
				tell, all = n, m
			}
		}
		return tell, all
	}
	east, eastAll := score("windows-1250")
	if n, m := score("windows-1252"); east > n+signs || east == n+signs && east > 0 && eastAll > m {
		return "windows-1250"
	}
	return "windows-1252"
}
