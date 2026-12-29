// sheet_calc_date.go — the functions for dates and times (D442). A date is
// the number of its day: 1 is the first of January 1900, and 60 the 29th of
// February 1900, which never was but in Lotus 1-2-3. What reaches back to
// before that day has no result, but for the plainest questions.
package main

import (
	"math"
	"slices"
	"strings"
	"time"
)

const realDays = 61 // from here on every day a workbook counts has been one

// serialOf is the number a workbook counts a day by. A month or a day beyond
// the last goes on into the next. false: before its first day, or after the
// year 9999.
func serialOf(y, m, d int, d1904 bool) (int, bool) {
	if y < 0 || y > 9999 || max(m, -m) > 120_000 || max(d, -d) > 4_000_000 {
		return 0, false
	}
	n := int(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Unix()/86400) + 25569 // (which is 1970)
	switch {
	case y == 1900 && m == 2 && d == 29:
		n = 60
	case n < realDays:
		n--
	}
	if d1904 {
		n -= 1462
	}
	return n, n >= 0 && n <= lastDay
}

func (e *calcEval) dayV(y, m, d int) calcVal {
	n, ok := serialOf(y, m, d, e.b.d1904)
	if !ok {
		return errV(errNum)
	}
	return numV(float64(n))
}

// day is argument i as a day. old: one from before March 1900 is all right.
func (e *calcEval) day(in []calcVal, i int, old bool) int {
	n, before := e.num(in, i, 0), 0.0
	if n < 0 || n >= lastDay+1 {
		if e.fault == "" {
			e.fault = errNum
		}
		return 1
	}
	if i < len(in) {
		before = in[i].off
	}
	if n-math.Floor(n) > 1-1e-7 || n-before < math.Floor(n) { // (all but the next one, or perhaps the one before)
		e.lose()
	}
	if !old && !e.b.d1904 && n < realDays {
		e.lose()
	}
	return int(n)
}

// date is a day as a calendar has it.
func (e *calcEval) date(n int) (y, m, d int) {
	y, mon, d, _ := serialDate(n, e.b.d1904)
	return y, int(mon), d
}

func daysOf(y, m int) int { return time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// dayFunc is a function of a day.
func dayFunc(f func(y, m, d int) int) calcFunc {
	return calcFunc{least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
		n := e.day(in, 0, true)
		return numV(float64(f(e.date(n))))
	}}
}

// clockFunc is one of the time of a day, whole seconds.
func clockFunc(f func(secs int) int) calcFunc {
	return calcFunc{least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
		n := e.num(in, 0, 0)
		if n < 0 || n >= lastDay+1 {
			return errV(errNum)
		}
		s := (n - math.Floor(n)) * 86400
		whole := math.Round(s)
		if math.Abs(s-whole) > 0.002 || whole >= 86400 { // (whether it rounds is another question)
			return e.lose()
		}
		return numV(float64(f(int(whole))))
	}}
}

// weekStart is the day a week begins with by the numbers Excel gives those,
// 0 for Sunday; -1: it isn't one of them.
func weekStart(kind int) int {
	switch {
	case kind == 1 || kind == 17:
		return 0
	case kind == 2:
		return 1
	case kind >= 11 && kind <= 16:
		return kind - 10
	}
	return -1
}

func (e *calcEval) weekday(n int) int {
	_, _, _, w := serialDate(n, e.b.d1904)
	return w
}

// monthsOn is a day so many months on, the last of its month if that is
// shorter; end: the last of that month in any case.
func monthsOn(end bool) calcFunc {
	return calcFunc{least: 2, most: 2, args: "ww", do: func(e *calcEval, in []calcVal) calcVal {
		if in[0].kind == vBool || in[1].kind == vBool {
			return e.lose()
		}
		y, m, d := e.date(e.day(in, 0, false))
		by := e.signed(in, 1, 0)
		if math.Abs(by) > 120_000 {
			return errV(errNum)
		}
		k := y*12 + m - 1 + int(by)
		if k < 1900*12 {
			return errV(errNum)
		}
		y, m = k/12, k%12+1
		if last := daysOf(y, m); end || d > last {
			d = last
		}
		v := e.dayV(y, m, d)
		if v.kind == vNumber && !e.b.d1904 && v.n < realDays {
			return e.lose()
		}
		return v
	}}
}

// freeDays reads which days of the week are free: from Sunday on.
func (e *calcEval) freeDays(in []calcVal, i int) (free [7]bool) {
	free[0], free[6] = true, true
	if i >= len(in) {
		return free
	}
	free = [7]bool{}
	if in[i].kind == vText {
		s := in[i].s
		if len(s) != 7 || strings.Trim(s, "01") != "" || s == "1111111" {
			e.lose()
			return free
		}
		for d := range 7 { // (it begins with Monday)
			free[(d+1)%7] = s[d] == '1'
		}
		return free
	}
	switch k := int(e.whole(in, i, 1)); {
	case k >= 1 && k <= 7:
		free[(k+5)%7], free[(k+6)%7] = true, true
	case k >= 11 && k <= 17:
		free[k-11] = true
	default:
		e.fault = errNum
	}
	return free
}

// holidays are the days of a list, each once, in their order.
func (e *calcEval) holidays(in []calcVal, i int) (l []int) {
	if i >= len(in) {
		return nil
	}
	if k := in[i].kind; k != vArea && k != vArray && k != vNumber {
		e.lose()
		return nil
	}
	if in[i].kind == vArea {
		for _, a := range append([]calcArea{in[i].a.at}, in[i].a.more...) {
			e.each(a, func(s *calcSheet, j int32) bool {
				if k := s.d.cells[j].kind; k != cellNumber && s.d.cells[j].v != "" {
					e.lose() // a date as a text may count
				}
				return true
			})
		}
	}
	for _, n := range e.list(in[i : i+1]) {
		l = append(l, int(math.Floor(n)))
	}
	slices.Sort(l)
	return slices.Compact(l)
}

// workdays counts the days from a to b, both of them too, that are neither
// free nor holidays.
func (e *calcEval) workdays(a, b int, free [7]bool, off []int) int {
	week := 0
	for _, f := range free {
		if !f {
			week++
		}
	}
	n := (b - a + 1) / 7 * week
	for d := a + (b-a+1)/7*7; d <= b; d++ {
		if !free[e.weekday(d)] {
			n++
		}
	}
	for _, d := range off {
		if d >= a && d <= b && !free[e.weekday(d)] {
			n--
		}
	}
	return n
}

func calcNetworkdays(week bool) calcFunc {
	args, most := "wwr", 3
	if week {
		args, most = "wwwr", 4
	}
	return calcFunc{least: 2, most: most, args: args, do: func(e *calcEval, in []calcVal) calcVal {
		a, b := e.day(in, 0, false), e.day(in, 1, false)
		free, k := e.freeDays(nil, 0), 2
		if week {
			free, k = e.freeDays(in, 2), 3
		}
		off := e.holidays(in, k)
		if a > b {
			return numV(-float64(e.workdays(b, a, free, off)) + 0)
		}
		return numV(float64(e.workdays(a, b, free, off)))
	}}
}

func calcWorkday(week bool) calcFunc {
	args, most := "wwr", 3
	if week {
		args, most = "wwwr", 4
	}
	return calcFunc{least: 2, most: most, args: args, do: func(e *calcEval, in []calcVal) calcVal {
		d, days := e.day(in, 0, false), e.signed(in, 1, 0)
		if math.Abs(days) > lastDay {
			return errV(errNum)
		}
		by := int(days)
		free, k := e.freeDays(nil, 0), 2
		if week {
			free, k = e.freeDays(in, 2), 3
		}
		off := e.holidays(in, k)
		if e.lost || e.fault != "" {
			return errV("?")
		}
		step := 1
		if by < 0 {
			step = -1
		}
		for by != 0 {
			d += step
			if e.look(1); d < realDays || d > lastDay {
				return errV(errNum)
			}
			if _, holiday := slices.BinarySearch(off, d); !holiday && !free[e.weekday(d)] {
				by -= step
			}
		}
		return numV(float64(d))
	}}
}

// calcDatedif counts whole days, months or years between two days. What is
// left over in days ("md", "yd") Excel gets wrong at times, and says so.
func calcDatedif(e *calcEval, in []calcVal) calcVal {
	a, b := e.day(in, 0, false), e.day(in, 1, false)
	if e.fault == "" && a > b {
		return errV(errNum)
	}
	y1, m1, d1 := e.date(a)
	y2, m2, d2 := e.date(b)
	months := (y2-y1)*12 + m2 - m1
	if d2 < d1 {
		months--
	}
	switch strings.ToLower(e.text(in, 2, "")) {
	case "d":
		return numV(float64(b - a))
	case "m":
		return numV(float64(months))
	case "y":
		return numV(float64(months / 12))
	case "ym":
		return numV(float64(months % 12))
	}
	return e.lose()
}

// days360 counts by months of 30 days, as banks in the United States do;
// european: as others.
func (e *calcEval) days360(a, b int, european bool) int {
	y1, m1, d1 := e.date(a)
	y2, m2, d2 := e.date(b)
	if european {
		d1, d2 = min(d1, 30), min(d2, 30)
	} else {
		if m1 == 2 && d1 == daysOf(y1, m1) || m2 == 2 && d2 == daysOf(y2, m2) {
			e.lose() // the end of February: the two rules there are differ
		}
		if d1 == 31 {
			d1 = 30
		}
		if d2 == 31 && d1 == 30 {
			d2 = 30
		}
	}
	return (y2-y1)*360 + (m2-m1)*30 + d2 - d1
}

func calcYearfrac(e *calcEval, in []calcVal) calcVal {
	a, b, basis := e.day(in, 0, false), e.day(in, 1, false), e.whole(in, 2, 0)
	if e.fault != "" {
		return errV("?")
	}
	a, b = min(a, b), max(a, b)
	switch basis {
	case 0, 4:
		return numV(float64(e.days360(a, b, basis == 4)) / 360)
	case 2:
		return numV(float64(b-a) / 360)
	case 3:
		return numV(float64(b-a) / 365)
	case 1:
		y1, m1, d1 := e.date(a)
		y2, m2, d2 := e.date(b)
		leap := func(y int) bool { return daysOf(y, 2) == 29 }
		year := 0.0
		if y1 == y2 || y2 == y1+1 && (m1 > m2 || m1 == m2 && d1 >= d2) {
			// not more than a year: one of 366 days if the 29th of February is among them
			year = 365
			if y1 == y2 && leap(y1) || leap(y1) && m1 < 3 || leap(y2) && (m2 > 2 || m2 == 2 && d2 == 29) {
				year = 366
			}
		} else {
			for y := y1; y <= y2; y++ {
				if year += 365; leap(y) {
					year++
				}
			}
			year /= float64(y2 - y1 + 1)
		}
		return numV(float64(b-a) / year)
	}
	return errV(errNum)
}

func calcWeeknum(e *calcEval, in []calcVal) calcVal {
	n, kind := e.day(in, 0, false), int(e.whole(in, 1, 1))
	if kind == 21 {
		return numV(float64(e.isoWeek(n)))
	}
	start := weekStart(kind)
	if start < 0 {
		return errV(errNum)
	}
	y, _, _ := e.date(n)
	first, _ := serialOf(y, 1, 1, e.b.d1904)
	return numV(float64((n-first+(e.weekday(first)-start+7)%7)/7 + 1))
}

func (e *calcEval) isoWeek(n int) int {
	y, m, d := e.date(n)
	_, w := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).ISOWeek()
	return w
}

func dateFuncs() {
	addFuncs(map[string]calcFunc{
		"DATE": {least: 3, most: 3, args: "vvv", do: func(e *calcEval, in []calcVal) calcVal {
			y, m, d := e.signed(in, 0, 0), e.signed(in, 1, 1), e.signed(in, 2, 1)
			if y < 0 || y > 9999 {
				return errV(errNum)
			}
			if e.b.d1904 && y < 1904 {
				return e.lose()
			}
			if y < 1900 {
				y += 1900
			}
			if math.Abs(m) > 120_000 || math.Abs(d) > 4_000_000 {
				return errV(errNum)
			}
			v := e.dayV(int(y), int(m), int(d))
			if v.kind == vNumber && !e.b.d1904 && v.n < realDays && (m < 1 || m > 3 || d < 1 || d > 31 || m == 2 && d > 29) {
				return e.lose()
			}
			return v
		}},
		"TIME": {least: 3, most: 3, args: "vvv", do: func(e *calcEval, in []calcVal) calcVal {
			h, m, s := e.signed(in, 0, 0), e.signed(in, 1, 0), e.signed(in, 2, 0)
			if max(h, m, s) > 32767 {
				return e.lose()
			}
			all := h*3600 + m*60 + s
			if all < 0 {
				return errV(errNum)
			}
			return numV(math.Mod(all, 86400) / 86400)
		}},
		"YEAR": dayFunc(func(y, _, _ int) int { return y }), "MONTH": dayFunc(func(_, m, _ int) int { return m }), "DAY": dayFunc(func(_, _, d int) int { return d }),
		"HOUR": clockFunc(func(s int) int { return s / 3600 }), "MINUTE": clockFunc(func(s int) int { return s / 60 % 60 }), "SECOND": clockFunc(func(s int) int { return s % 60 }),
		"WEEKDAY": {least: 1, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			n, kind := e.day(in, 0, true), int(e.whole(in, 1, 1))
			if kind == 3 {
				return numV(float64((e.weekday(n) + 6) % 7))
			}
			start := weekStart(kind)
			if start < 0 {
				return errV(errNum)
			}
			return numV(float64((e.weekday(n)-start+7)%7 + 1))
		}},
		"WEEKNUM": {least: 1, most: 2, args: "ww", do: calcWeeknum},
		"ISOWEEKNUM": {least: 1, most: 1, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
			return numV(float64(e.isoWeek(e.day(in, 0, false))))
		}},
		"EDATE": monthsOn(false), "EOMONTH": monthsOn(true),
		"NETWORKDAYS": calcNetworkdays(false), "NETWORKDAYS.INTL": calcNetworkdays(true),
		"WORKDAY": calcWorkday(false), "WORKDAY.INTL": calcWorkday(true),
		"DATEDIF": {least: 3, most: 3, args: "vvv", do: calcDatedif},
		"DAYS": {least: 2, most: 2, args: "ww", do: func(e *calcEval, in []calcVal) calcVal {
			if a, b := e.num(in, 0, 0), e.num(in, 1, 0); a != math.Trunc(a) || b != math.Trunc(b) {
				return e.lose() // (whether it takes the times with it)
			}
			return numV(float64(e.day(in, 0, false) - e.day(in, 1, false)))
		}},
		"DAYS360": {least: 2, most: 3, args: "vvv", do: func(e *calcEval, in []calcVal) calcVal {
			european := len(in) > 2 && e.truth(in[2])
			return numV(float64(e.days360(e.day(in, 0, false), e.day(in, 1, false), european)))
		}},
		"YEARFRAC": {least: 2, most: 3, args: "www", do: calcYearfrac},
		"DATEVALUE": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			if in[0].kind == vText {
				if n, ok := isoTextSerial(strings.Trim(in[0].s, " "), e.b.d1904); ok && strings.Contains(in[0].s, "-") {
					return numV(math.Floor(n))
				}
				if _, is := textNumber(in[0].s, e.b.d1904); is == noNumberText && in[0].off == 0 {
					return errV(errValue)
				}
			}
			return e.lose()
		}},
		"TIMEVALUE": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			if in[0].kind == vText {
				if n, ok := isoTextSerial(strings.Trim(in[0].s, " "), e.b.d1904); ok && !strings.Contains(in[0].s, "-") {
					return numV(n)
				}
			}
			return e.lose()
		}},
		"TODAY": {args: "v", do: func(e *calcEval, _ []calcVal) calcVal { return numV(math.Floor(e.clock())) }},
		"NOW":   {args: "v", do: func(e *calcEval, _ []calcVal) calcVal { return numV(e.clock()) }},
	})
}
