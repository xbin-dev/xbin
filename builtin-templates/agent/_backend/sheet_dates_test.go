package main

import (
	"strings"
	"testing"
)

// A moment is in its day, however near the end of it: a date must not become
// the next day's, month's or year's.
func TestDayOfAMoment(t *testing.T) {
	const night = 45291.99999996528 // 2023-12-31 23:59:59.997
	wantShown(t, []shownCase{
		{"yyyy-mm-dd", night, "2023-12-31"},
		{"mmm-yy", night, "Dec-23"},
		{"yyyy", night, "2023"},
		{"dddd", night, "Sunday"},
		{"yyyy-mm-dd hh:mm:ss", night, "2023-12-31 23:59:59"},
		{"yyyy-mm-dd hh:mm", night, "2023-12-31 23:59"},
		{"h:mm", night, "23:59"},
		{"hh:mm:ss.0", night, "23:59:59.9"},
		{"hh:mm:ss.000", night, "23:59:59.997"},
		{"[h]:mm", 0.99999999, "24:00"}, // hours that are counted are of no day
		{"[h]:mm:ss", 1.99999999, "48:00:00"},
		{"hh:mm:ss", 0.5 + 0.7/86400, "12:00:01"}, // rounded, within the day
		{"hh:mm", 0.5 + 59.7/86400, "12:01"},
		{"yyyy-mm-dd", 45291.99999999999, "2024-01-01"}, // a sum of hours that was to be midnight
	})
}

func TestExactMoment(t *testing.T) {
	for _, c := range []struct {
		v    float64
		want string
	}{
		{45291.99999996528, "2023-12-31 23:59:59.997"},
		{45291.999999995, "2023-12-31 23:59:59.999"},
		{45356.567881944444, "2024-03-05 13:37:45"},
		{45356.0416666666, "2024-03-05 01:00:00"},
		{45356, "2024-03-05"},
		{0.5, "12:00:00"},
		{0, "00:00:00"},
	} {
		if got, ok := exactMoment(c.v, false); got != c.want || !ok {
			t.Errorf("%v: %q, want %q", c.v, got, c.want)
		}
	}
	if _, ok := exactMoment(-1, false); ok {
		t.Error("a day before all days")
	}
	// what the cell holds is told where the date alone is shown
	styles := `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts><font/></fonts><fills><fill/></fills><borders><border/></borders><cellXfs><xf numFmtId="14"/></cellXfs></styleSheet>`
	c := firstCell(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1" s="0"><v>45291.99999996528</v></c></row></sheetData>`}, [2]string{"xl/styles.xml", styles}))
	if c.Text != "2023-12-31" || c.Exact != "2023-12-31 23:59:59.997" {
		t.Errorf("%+v", c)
	}
}

// Where days are counted from 1904 a time may be below zero, which is why
// sheets of working hours do so. Elsewhere it isn't one.
func TestTimeBelowZero(t *testing.T) {
	for _, c := range []struct {
		code  string
		v     float64
		d1904 bool
		want  string
	}{
		{"[h]:mm", -0.0625, true, "-1:30"},
		{"h:mm;@", -0.0625, true, "-1:30"},
		{"[h]:mm;[Red]-[h]:mm", -1.5, true, "-36:00"},
		{"[h]:mm;[Red]([h]:mm)", -1.5, true, "(36:00)"},
		{"[h]:mm", 1.5, true, "36:00"},
		{"[h]:mm", -0.0625, false, tooWide},
		{"[h]:mm;[Red]-[h]:mm", -0.0625, false, tooWide},
		{"yyyy-mm-dd", -1, true, tooWide},
		{"mm", -1, true, tooWide},
		{"mm:ss", -0.0625, true, "-30:00"},
	} {
		if got, _ := parseFormat(c.code).number(c.v, c.d1904); got != c.want {
			t.Errorf("%v by %s (from 1904: %v): %q, want %q", c.v, c.code, c.d1904, got, c.want)
		}
	}
	if got, ok := exactMoment(-0.0625, true); got != "-01:30:00" || !ok {
		t.Errorf("in full: %q", got)
	}
}

func TestMonthsByLanguage(t *testing.T) {
	const day = 45356.5
	wantShown(t, []shownCase{
		// the newer way to name a language is its tag, not its number
		{"[$-de-DE]dddd d mmmm yyyy", day, "Dienstag 5 März 2024"},
		{"[$-de-AT]d. mmmm", 45306, "15. Jänner"},
		{"[$-da-DK]dddd d mmmm", day, "tirsdag 5 marts"},
		{"[$-fr-FR]mmmm yyyy", day, "mars 2024"},
		{"[$-nb-NO]mmmm", day, "mars"},
		{"[$-ja-JP]dddd", day, "火曜日"},
		{"[$-ca-ES]dddd", day, "dimarts"},
		{"[$-af-ZA]dddd", day, "Dinsdag"},
		{"[$-zh-TW]dddd", day, "星期二"},
		{"[$-en-GB]d mmmm", day, "5 March"},
		{"[$-tlh]d mmmm", day, "5 March"}, // one nobody knows
		{"[$-x-sysdate]d mmmm", day, "5 March"},
		{"[$-F800]d mmmm", day, "5 March"},
		{"[$zł-415]mmmm", day, "złmarzec"},
		// the months bend beside a day, and not without one
		{"[$-415]d mmmm yyyy", day, "5 marca 2024"},
		{"[$-pl-PL]d mmmm yyyy", day, "5 marca 2024"},
		{"[$-415]mmmm yyyy", day, "marzec 2024"},
		{"[$-415]dddd, mmmm", day, "wtorek, marzec"},
		{"[$-415]d mmm", day, "5 mar"},
		{"[$-415]mmmmm", day, "m"},
		{"[$-405]d. mmmm", day, "5. března"},
		{"[$-41B]d. mmmm", day, "5. marca"},
		{"[$-419]d mmmm", day, "5 марта"},
		{"[$-FC19]dd mmmm", day, "05 марта"},
		{"[$-19]mmmm", day, "март"},
		{"[$-422]d mmmm", day, "5 березня"},
		{"[$-41A]d. mmmm", day, "5. ožujka"},
		{"[$-427]mmmm d", day, "kovo 5"},
		{"[$-408]d mmmm", day, "5 Μαρτίου"},
		{"[$-40B]d. mmmm", day, "5. maaliskuuta"},
		{"[$-40B]mmmm", 45306, "tammikuu"},
		{"[$-107041E]mmm", 45336, "ก.พ."},
	})
	for lang, bent := range monthsBeside {
		if n := len(strings.Fields(bent)); n != 12 {
			t.Errorf("%X has %d months", lang, n)
		}
	}
}

func TestISODates(t *testing.T) {
	for _, c := range []struct {
		iso   string
		d1904 bool
		want  string
	}{
		{"1900-01-15", false, "15"}, // (1900 had a 29th of February for Excel: the days before it are one less)
		{"1900-01-01", false, "1"},
		{"1900-02-28", false, "59"},
		{"1900-03-01", false, "61"},
		{"1899-12-31T12:00:00", false, "0.5"},
		{"2024-03-05", false, "45356"},
		{"2024-03-05T12:00:00", false, "45356.5"},
		{"1904-01-02", true, "1"},
	} {
		if got, ok := isoSerial(c.iso, c.d1904); got != c.want || !ok {
			t.Errorf("%s: %s, want %s", c.iso, got, c.want)
		}
	}
}
