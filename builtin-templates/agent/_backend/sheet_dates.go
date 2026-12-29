// sheet_dates.go — dates and times as a workbook's number format shows them
// (sheet_format.go, D442), and what the languages a format can name call the
// months and the days.
//
// A workbook has a moment as one number: the days since 1900 (or 1904), and
// how much of the day has passed. A clock is rounded to what it shows, as in
// Excel, but never into the next day: 23:59:59.997 is where many databases
// end a day, a month or a year, and the date beside it would be another.
package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
)

const lastDay = 2958465 // the end of the year 9999

// serialDate is the day a workbook counts as n. The first of January 1900 is
// 1, and 1900 had a 29th of February (60), as Lotus 1-2-3 had it.
func serialDate(n int, d1904 bool) (y int, m time.Month, d, weekday int) {
	if d1904 {
		n += 1462
	}
	weekday = (n + 6) % 7
	switch {
	case n == 0:
		return 1900, 1, 0, weekday
	case n == 60:
		return 1900, 2, 29, weekday
	case n < 60:
		n++
	}
	t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n)
	return t.Year(), t.Month(), t.Day(), weekday
}

// wholeDay is the day v is in. A sum of hours seldom comes to a whole one:
// what is some millionths of a second short of midnight is the day after.
func wholeDay(v float64) float64 { return math.Floor(v + 5e-11) }

var dayHalves = map[string][2]string{"AM": {"AM", "PM"}, "A": {"A", "P"}, "a": {"a", "p"}, "P": {"上午", "下午"}}

func isDay(v float64, d1904 bool) bool {
	return v >= 0 && v < lastDay+1 && !(d1904 && v >= lastDay-1461)
}

func (s *fmtSection) dateText(v float64, d1904 bool) (string, bool) {
	if !isDay(v, d1904) {
		return "", false
	}
	places, clock, elapsed, withDay := 0, false, false, false
	for _, p := range s.parts {
		if p.kind != fpDate {
			continue
		}
		switch p.s[0] {
		case '.', ',':
			places = int(p.s[1] - '0')
		case 'd':
			withDay = withDay || p.s[1] <= '2'
		case 'h', 's', 'A', 'a', 'P':
			clock = true
		case '[':
			elapsed = true
		}
	}
	unit := int64(math.Pow10(places)) // of a second: what is shown of it
	ticks := int64(wholeDay(v)) * 86400 * unit
	switch near := int64(math.Round(v * 86400 * float64(unit))); {
	case elapsed: // (hours that are counted are of no day)
		ticks = near
	case clock:
		ticks = min(near, ticks+86400*unit-1)
	}
	secs := ticks / unit
	frac := ticks % unit
	y, mon, day, wd := serialDate(int(secs/86400), d1904)
	h, mi, sec := int(secs/3600%24), int(secs/60%60), int(secs%60)
	names := namesOf(s.lang)
	two := func(n, w int) string {
		if w >= 2 && n < 10 {
			return "0" + strconv.Itoa(n)
		}
		return strconv.Itoa(n)
	}
	var b strings.Builder
	for i, p := range s.parts {
		if p.kind != fpDate {
			b.WriteString(p.s)
			continue
		}
		n := 0
		if len(p.s) > 1 {
			n = int(p.s[len(p.s)-1] - '0')
		}
		switch p.s[0] {
		case 'y', 'e':
			if n <= 2 && p.s[0] == 'y' {
				b.WriteString(two(y%100, 2))
			} else {
				b.WriteString(strconv.Itoa(y))
			}
		case 'b':
			b.WriteString(strconv.Itoa(y + 543))
		case 'm':
			switch {
			case s.minutes(i):
				b.WriteString(two(mi, n))
			case n <= 2:
				b.WriteString(two(int(mon), n))
			case n == 3:
				b.WriteString(names.mon[mon-1])
			case n == 5:
				b.WriteString(string([]rune(names.month[mon-1])[:1]))
			case withDay:
				b.WriteString(names.beside[mon-1])
			default:
				b.WriteString(names.month[mon-1])
			}
		case 'd':
			switch {
			case n <= 2:
				b.WriteString(two(day, n))
			case n == 3:
				b.WriteString(names.dy[wd])
			default:
				b.WriteString(names.day[wd])
			}
		case 'h':
			if s.ampm {
				b.WriteString(two((h+11)%12+1, n))
			} else {
				b.WriteString(two(h, n))
			}
		case 's':
			b.WriteString(two(sec, n))
		case '.', ',':
			fmt.Fprintf(&b, "%c%0*d", p.s[0], places, frac)
		case 'A', 'a', 'P':
			b.WriteString(dayHalves[p.s][h/12])
		case '[':
			all := map[byte]int64{'h': secs / 3600, 'm': secs / 60, 's': secs}[p.s[1]]
			fmt.Fprintf(&b, "%0*d", n, all)
		}
	}
	return b.String(), true
}

// minutes: the m at i means minutes: an hour comes before it or seconds after.
func (s *fmtSection) minutes(i int) bool {
	for j := i - 1; j >= 0; j-- {
		if p := s.parts[j]; p.kind == fpDate && strings.IndexByte("AaP", p.s[0]) < 0 {
			if p.s[0] == 'h' || strings.HasPrefix(p.s, "[h") {
				return true
			}
			break
		}
	}
	for _, p := range s.parts[i+1:] {
		if p.kind == fpDate {
			return p.s[0] == 's' || strings.HasPrefix(p.s, "[s")
		}
	}
	return false
}

// ofDay: it says a day, a month or a year, and not a time alone.
func (s *fmtSection) ofDay() bool {
	for i, p := range s.parts {
		if p.kind == fpDate && (strings.IndexByte("yebd", p.s[0]) >= 0 || p.s[0] == 'm' && !s.minutes(i)) {
			return true
		}
	}
	return false
}

// (no init: the process that reads documents begins in docproc.go's, before
// those of the files after it)
var exactForms = map[string]*numFormat{
	"day": parseFormat("yyyy-mm-dd"), "time": parseFormat("hh:mm:ss"), "ms": parseFormat("hh:mm:ss.000"),
	"daytime": parseFormat("yyyy-mm-dd hh:mm:ss"), "dayms": parseFormat("yyyy-mm-dd hh:mm:ss.000"),
}

// exactMoment is all there is to say of a moment: its day and its time, where
// it has one, with thousandths where it has some. It stays in its day.
func exactMoment(v float64, d1904 bool) (string, bool) {
	if v < 0 && v > -1 && d1904 {
		text, ok := exactMoment(-v, d1904)
		return "-" + text, ok
	}
	if !isDay(v, d1904) {
		return "", false
	}
	day := wholeDay(v)
	ms := int64(min(max(0, math.Round((v-day)*86400e3)), 86400e3-1))
	form := ""
	if day > 0 {
		form = "day"
	}
	switch {
	case ms%1000 != 0:
		form += "ms"
	case ms > 0 || day == 0:
		form += "time"
	}
	text, _ := exactForms[form].number(day+float64(ms)/86400e3, d1904)
	return text, true
}

// isoSerial is an ISO 8601 date as the number a workbook counts dates by.
func isoSerial(s string, d1904 bool) (string, bool) {
	for _, l := range []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05.999", "2006-01-02T15:04", "2006-01-02"} {
		t, err := time.Parse(l, s)
		if err != nil {
			continue
		}
		from := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		if d1904 {
			from = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		n := t.UTC().Sub(from).Hours() / 24
		if !d1904 && n >= 1 && n < 61 {
			n-- // (before the 29th of February that 1900 didn't have)
		}
		return strconv.FormatFloat(n, 'f', -1, 64), true
	}
	return "", false
}

// --- what the months and days are called --------------------------------------------

type dateNames struct {
	month, mon [12]string // in full, and short
	beside     [12]string // in full, beside the number of a day ("5 marca")
	day, dy    [7]string  // from Sunday on
}

// langNumbers are the languages by the names newer programs give them
// ([$-pl-PL], where older ones write [$-415]), as Windows counts them.
var langNumbers = map[string]uint16{
	"af": 0x436, "ar": 0x401, "az": 0x42C, "be": 0x423, "bg": 0x402, "bs": 0x141A, "ca": 0x403, "cs": 0x405, "cy": 0x452, "da": 0x406, "de": 0x407, "de-at": 0xC07,
	"el": 0x408, "es": 0xC0A, "et": 0x425, "eu": 0x42D, "fa": 0x429, "fi": 0x40B, "fo": 0x438, "fr": 0x40C, "ga": 0x83C, "gl": 0x456, "he": 0x40D, "hi": 0x439, "hr": 0x41A,
	"hu": 0x40E, "hy": 0x42B, "id": 0x421, "is": 0x40F, "it": 0x410, "ja": 0x411, "ka": 0x437, "kk": 0x43F, "ko": 0x412, "lt": 0x427, "lv": 0x426, "mk": 0x42F, "ms": 0x43E,
	"mt": 0x43A, "nb": 0x414, "nl": 0x413, "nn": 0x814, "no": 0x414, "pl": 0x415, "pt": 0x816, "pt-br": 0x416, "ro": 0x418, "ru": 0x419, "sk": 0x41B, "sl": 0x424, "sq": 0x41C,
	"sr": 0x281A, "sr-latn": 0x241A, "sv": 0x41D, "sw": 0x441, "th": 0x41E, "tr": 0x41F, "uk": 0x422, "ur": 0x420, "uz": 0x443, "vi": 0x42A,
	"zh": 0x804, "zh-hant": 0x404, "zh-hk": 0x404, "zh-mo": 0x404, "zh-tw": 0x404,
}

// langOf is the language a format's tag names; 0: English, the computer's own,
// or none that is known.
func langOf(tag string) uint16 {
	tag = strings.ToLower(tag)
	for t := tag; t != ""; {
		if n, ok := langNumbers[t]; ok {
			return n
		}
		i := strings.LastIndexByte(t, '-')
		t = t[:max(i, 0)]
	}
	// (what stands before the last four digits is a calendar and a set of figures)
	n, err := strconv.ParseUint(tag, 16, 64)
	switch n &= 0xFFFF; {
	case err != nil, n == 0xF800, n == 0xF400, n&0x3FF == 9: // F800 and F400: the computer's own long date and time
		return 0
	case n>>10 == 0, n>>10 == 0x3F: // 19 and FC19: Russian, wherever it is spoken
		return uint16(n&0x3FF | 0x400)
	}
	return uint16(n)
}

// monthsBeside are the months beside the number of a day in the languages
// that bend them there: "5 marca", but "marzec 2024".
var monthsBeside = map[uint16]string{
	0x415: "stycznia lutego marca kwietnia maja czerwca lipca sierpnia września października listopada grudnia",
	0x405: "ledna února března dubna května června července srpna září října listopadu prosince",
	0x41B: "januára februára marca apríla mája júna júla augusta septembra októbra novembra decembra",
	0x419: "января февраля марта апреля мая июня июля августа сентября октября ноября декабря",
	0x422: "січня лютого березня квітня травня червня липня серпня вересня жовтня листопада грудня",
	0x423: "студзеня лютага сакавіка красавіка траўня чэрвеня ліпеня жніўня верасня кастрычніка лістапада снежня",
	0x41A: "siječnja veljače ožujka travnja svibnja lipnja srpnja kolovoza rujna listopada studenog prosinca",
	0x427: "sausio vasario kovo balandžio gegužės birželio liepos rugpjūčio rugsėjo spalio lapkričio gruodžio",
	0x408: "Ιανουαρίου Φεβρουαρίου Μαρτίου Απριλίου Μαΐου Ιουνίου Ιουλίου Αυγούστου Σεπτεμβρίου Οκτωβρίου Νοεμβρίου Δεκεμβρίου",
	0x40B: "tammikuuta helmikuuta maaliskuuta huhtikuuta toukokuuta kesäkuuta heinäkuuta elokuuta syyskuuta lokakuuta marraskuuta joulukuuta",
}

var (
	namesMu sync.Mutex
	namesBy = map[uint16]*dateNames{0: englishNames()}
	namesIn *excelize.File // the workbook they are asked of
)

func englishNames() *dateNames {
	n := &dateNames{}
	for i := range 12 {
		n.month[i] = time.Month(i + 1).String()
		n.mon[i] = n.month[i][:3]
	}
	for i := range 7 {
		n.day[i] = time.Weekday(i).String()
		n.dy[i] = n.day[i][:3]
	}
	n.beside = n.month
	return n
}

// namesOf is what a language calls them (English where it isn't known):
// excelize has the names of some two hundred, and says them in a cell. A file
// can name thousands of languages: no more are asked for than there are.
func namesOf(lang uint16) *dateNames {
	namesMu.Lock()
	defer namesMu.Unlock()
	n := namesBy[lang]
	if n == nil {
		if len(namesBy) > 400 {
			return namesBy[0]
		}
		if n = askNames(lang); n == nil {
			if n = askNames(lang&0x3FF | 0x400); n == nil { // (its first country's)
				n = namesBy[0]
			}
		}
		namesBy[lang] = n
	}
	return n
}

func askNames(lang uint16) (n *dateNames) {
	defer func() {
		if recover() != nil {
			n = nil
		}
	}()
	if namesIn == nil {
		namesIn = excelize.NewFile()
	}
	ask := func(letters string, from, step int, to []string) bool {
		code := fmt.Sprintf("[$-%X]%s", lang, letters)
		style, err := namesIn.NewStyle(&excelize.Style{CustomNumFmt: &code})
		if err != nil || namesIn.SetCellStyle("Sheet1", "A1", "A1", style) != nil {
			return false
		}
		for i := range to {
			day := from + i*step
			_ = namesIn.SetCellInt("Sheet1", "A1", int64(day))
			if to[i], err = namesIn.GetCellValue("Sheet1", "A1"); err != nil || to[i] == "" || to[i] == strconv.Itoa(day) {
				return false // (the number itself: a language it doesn't have)
			}
		}
		return true
	}
	n = &dateNames{}
	const january, sunday = 45306, 45298 // the 15th of January 2024, and a Sunday
	if !ask("mmmm", january, 30, n.month[:]) || !ask("mmm", january, 30, n.mon[:]) || !ask("dddd", sunday, 1, n.day[:]) || !ask("ddd", sunday, 1, n.dy[:]) {
		return nil
	}
	switch lang { // (where it has them wrong)
	case 0x40B:
		n.month[0] = "tammikuu"
	case 0x41E:
		copy(n.mon[:], strings.Fields("ม.ค. ก.พ. มี.ค. เม.ย. พ.ค. มิ.ย. ก.ค. ส.ค. ก.ย. ต.ค. พ.ย. ธ.ค."))
	}
	n.beside = n.month
	copy(n.beside[:], strings.Fields(monthsBeside[lang]))
	return n
}
